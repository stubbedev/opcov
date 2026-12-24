package views

import (
	"fmt"
	"path"
	"strings"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/blade"
	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	viewConfig             = "view"
	livewireConfig         = "livewire"
	pathsKey               = "paths"
	compiledKey            = "compiled"
	componentLocationsKey  = "component_locations"
	componentNamespacesKey = "component_namespaces"
	classNamespaceKey      = "class_namespace"
	viewPathKey            = "view_path"
	defaultClassNamespace  = `App\Livewire`
	livewireProvider       = `Livewire\LivewireServiceProvider`
	applicationClass       = `Illuminate\Foundation\Application`
	vendorViews            = "vendor"
	livewireCache          = "livewire"
	configDirectory        = "config"
	viewsDirectory         = "views"
	componentsDirectory    = "views/components"
	livewireDirectory      = "views/livewire"
	compiledDirectory      = "framework/views"
	configLevelsFramework  = 4
	configLevelsLivewire   = 2
	configPrefix           = "config/"
	configSuffix           = ".php"

	unevaluatedSetting = "`%s` holds a value opcov cannot evaluate, so the templates it names are not searched"
	rejectedDirective  = "Laravel rejects the Blade directive this file registers: %s"
)

type Untyped struct {
	Path  string
	Error string
}

type Settings interface {
	Setting(file, key string) ([]scripts.SettingEntry, bool, error)
}

type Inputs struct {
	Files        scripts.Files
	Settings     Settings
	Application  scripts.Application
	Hooks        Hooks
	Paths        []scripts.ViewPath
	Providers    []string
	AppNamespace string
	Lookup       blade.Lookup
	Kept         map[string]string
}

type keyedPaths struct {
	key   string
	keyed bool
	paths []string
}

type settings struct {
	inputs      *Inputs
	unevaluated []Untyped
}

func (s *settings) packageDefault(class string, levels int, name string) (string, bool) {
	directory, ok := s.inputs.Files.ClassFile(class)
	if !ok {
		return "", false
	}
	for range levels {
		directory = path.Dir(directory)
	}
	return path.Join(directory, configDirectory, name+configSuffix), true
}

func (s *settings) read(name, key string, fallback string, fallbackKnown bool) ([]keyedPaths, bool, error) {
	files := []string{s.inputs.Application.ConfigFile(name)}
	if fallbackKnown {
		files = append(files, fallback)
	}
	for _, file := range files {
		entries, found, err := s.inputs.Settings.Setting(file, key)
		if err != nil {
			return nil, false, err
		}
		if !found {
			continue
		}
		read := make([]keyedPaths, 0, len(entries))
		for _, entry := range entries {
			if !entry.Known {
				s.unevaluated = append(s.unevaluated, Untyped{Path: configPrefix + name + configSuffix, Error: fmt.Sprintf(unevaluatedSetting, key)})
				continue
			}
			read = append(read, keyedPaths{key: entry.Key, keyed: entry.Keyed, paths: entry.Values})
		}
		return read, true, nil
	}
	return nil, false, nil
}

func (s *settings) paths(name, key, fallback string, fallbackKnown bool) ([]string, bool, error) {
	entries, found, err := s.read(name, key, fallback, fallbackKnown)
	var all []string
	for _, entry := range entries {
		all = append(all, entry.paths...)
	}
	return all, found, err
}

func (s *settings) single(name, key, fallback string, fallbackKnown bool) (string, bool, error) {
	all, found, err := s.paths(name, key, fallback, fallbackKnown)
	if err != nil || !found || len(all) == 0 {
		return "", false, err
	}
	return all[0], true, nil
}

func components(inputs *Inputs, views *blade.Views) *blade.Components {
	c := blade.NewComponents(inputs.AppNamespace)
	for _, call := range inputs.Hooks.blade {
		switch call := call.(type) {
		case componentCall:
			c.Component(call.class, call.alias, call.prefix)
		case componentNamespaceCall:
			c.ComponentNamespace(call.namespace, call.prefix)
		case anonymousNamespaceCall:
			c.AnonymousComponentNamespace(call.directory, call.prefix)
		}
	}
	for _, p := range inputs.Paths {
		if p.Registration == scripts.AnonymousComponentsRegistration {
			c.AnonymousComponentPath(views, p.Directory, p.Namespace)
		}
	}
	return c
}

func registersLivewire(providers []string) bool {
	for _, provider := range providers {
		if strings.EqualFold(provider, livewireProvider) {
			return true
		}
	}
	return false
}

func livewire(inputs *Inputs, s *settings, views *blade.Views, c *blade.Components, compiled string) (*blade.Livewire, string, error) {
	if !registersLivewire(inputs.Providers) {
		return nil, "", nil
	}
	resources := inputs.Application.Resources()
	fallback, fallbackKnown := s.packageDefault(livewireProvider, configLevelsLivewire, livewireConfig)
	classNamespace, found, err := s.single(livewireConfig, classNamespaceKey, fallback, fallbackKnown)
	if err != nil {
		return nil, "", err
	}
	if !found {
		classNamespace = defaultClassNamespace
	}
	finder := blade.NewLivewireFinder(classNamespace)
	locations, found, err := s.paths(livewireConfig, componentLocationsKey, fallback, fallbackKnown)
	if err != nil {
		return nil, "", err
	}
	if !found {
		locations = []string{path.Join(resources, componentsDirectory), path.Join(resources, livewireDirectory)}
	}
	for _, location := range locations {
		finder.AddLocation(location, token.TextNone)
		if inputs.Files.IsDir(location) {
			c.AnonymousComponentPath(views, location, token.TextNone)
			views.AddLocation(location)
		}
	}
	namespaces, _, err := s.read(livewireConfig, componentNamespacesKey, fallback, fallbackKnown)
	if err != nil {
		return nil, "", err
	}
	for _, entry := range namespaces {
		if !entry.keyed {
			continue
		}
		for _, location := range entry.paths {
			finder.AddNamespace(entry.key, location, token.TextNone)
			if inputs.Files.IsDir(location) {
				c.AnonymousComponentPath(views, location, entry.key)
				views.AddNamespace(entry.key, location)
			}
		}
	}
	for _, p := range inputs.Paths {
		if p.Registration != scripts.LivewireRegistration {
			continue
		}
		if p.Namespace == "" {
			finder.AddLocation(p.Directory, token.TextNone)
			continue
		}
		finder.AddNamespace(p.Namespace, p.Directory, token.TextNone)
	}
	for _, call := range inputs.Hooks.livewire {
		switch call := call.(type) {
		case livewireComponent:
			finder.AddClassComponent(call.name, call.class)
		case livewireLocation:
			if call.namespace == "" {
				finder.AddLocation(token.TextNone, call.classNamespace)
				continue
			}
			finder.AddNamespace(call.namespace, token.TextNone, call.classNamespace)
		}
	}
	viewPath, found, err := s.single(livewireConfig, viewPathKey, fallback, fallbackKnown)
	if err != nil {
		return nil, "", err
	}
	if !found {
		viewPath = path.Join(resources, livewireDirectory)
	}
	return &blade.Livewire{Finder: finder, Markers: blade.MarkersInjected, Keys: blade.SmartKeysEnabled, Cache: path.Join(compiled, livewireCache)}, viewPath, nil
}

type wired struct {
	environment   *blade.Environment
	livewireViews string
	unevaluated   []Untyped
}

func wire(inputs *Inputs) (wired, error) {
	s := &settings{inputs: inputs}
	fallback, fallbackKnown := s.packageDefault(applicationClass, configLevelsFramework, viewConfig)
	paths, found, err := s.paths(viewConfig, pathsKey, fallback, fallbackKnown)
	if err != nil {
		return wired{}, err
	}
	if !found {
		paths = []string{path.Join(inputs.Application.Resources(), viewsDirectory)}
	}
	compiled, found, err := s.single(viewConfig, compiledKey, fallback, fallbackKnown)
	if err != nil {
		return wired{}, err
	}
	if !found {
		compiled = path.Join(inputs.Application.Storage(), compiledDirectory)
	}
	views := blade.NewViews(paths)
	for _, p := range inputs.Paths {
		switch {
		case p.Registration == scripts.ViewsRegistration && p.Namespace != "":
			for _, base := range paths {
				if published := path.Join(base, vendorViews, p.Namespace); inputs.Files.IsDir(published) {
					views.AddNamespace(p.Namespace, published)
				}
			}
			views.AddNamespace(p.Namespace, p.Directory)
		case p.Registration == scripts.NamespaceRegistration && p.Namespace != "":
			views.AddNamespace(p.Namespace, p.Directory)
		case p.Registration == scripts.LocationRegistration:
			views.AddLocation(p.Directory)
		}
	}
	c := components(inputs, views)
	lw, livewireViews, err := livewire(inputs, s, views, c, compiled)
	if err != nil {
		return wired{}, err
	}
	directives, _ := inputs.Hooks.directives()
	return wired{
		environment: &blade.Environment{
			BasePath:     inputs.Application.Base(),
			Views:        views,
			Components:   c,
			Directives:   directives,
			Echo:         inputs.Hooks.echo(),
			Stringables:  inputs.Hooks.stringables(),
			ShortOpenTag: blade.ShortOpenTagDisabled,
			Livewire:     lw,
		},
		livewireViews: livewireViews,
		unevaluated:   s.unevaluated,
	}, nil
}
