package laravel

import (
	"bytes"
	"errors"
	"io/fs"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/hostfs"
	discovery "github.com/stubbedev/phpkit/laravel"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/plugins"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	authConfig     = "auth.php"
	defaultsKey    = "defaults"
	guardKey       = "guard"
	guardsKey      = "guards"
	providersKey   = "providers"
	providerKey    = "provider"
	driverKey      = "driver"
	modelKey       = "model"
	sessionDriver  = "session"
	coreAliases    = "registerCoreContainerAliases"
	facadeAccessor = "getFacadeAccessor"
	macroNeedle    = macroMethod + token.TextLeftParen
	castsNeedle    = castsMethod + token.TextLeftParen
)

type guard struct {
	model    string
	stateful bool
}

type macro struct {
	class     string
	name      string
	signature types.Type
}

type App struct {
	guards       map[string]guard
	defaultGuard string
	bindings     map[string][]string
	macros       []macro
	facades      map[string]string
	accessors    map[string]string
	keys         map[string]string
	bound        map[string]bound
	extended     map[string]bool
	contextuals  []ContextualBinding
	models       map[string]discovery.Model
	attributes   map[extension.Member]accessor
	loading      migrationSources
	migrations   discovery.Migrations
	version      token.Version
	installed    discovery.Installation
	options      Option
}

func Discover(p plugins.Project, options ...Option) (*App, error) {
	return DiscoverHeld(p, func(string) (*Findings, bool) { return nil, false }, options...)
}

// DiscoverHeld discovers like Discover and reads only the sources whose
// findings the caller does not hold.
func DiscoverHeld(p plugins.Project, held Held, options ...Option) (*App, error) {
	fsys, autoload := p.Host.FS, p.Autoload
	installed, err := discovery.Project{FS: fsys, Autoload: autoload, Env: p.Host.Environ.Lookup, Packages: p.Packages}.Installation()
	if err != nil {
		return nil, err
	}
	app := &App{
		guards: map[string]guard{}, bindings: map[string][]string{}, facades: map[string]string{},
		accessors: map[string]string{}, keys: map[string]string{}, bound: map[string]bound{}, extended: map[string]bool{},
		models: map[string]discovery.Model{}, attributes: map[extension.Member]accessor{}, version: p.Version, installed: installed, loading: migrationsOf(p),
	}
	for _, option := range options {
		app.options |= option
	}
	if err := app.readAuth(fsys); err != nil {
		return nil, err
	}
	if err := app.readBindings(fsys, autoload); err != nil {
		return nil, err
	}
	if err := app.scan(hostfs.NewReader(fsys), p.Sources, held); err != nil {
		return nil, err
	}
	if err := app.resolveFacades(fsys, autoload); err != nil {
		return nil, err
	}
	providers, err := app.installed.Providers()
	if err != nil {
		return nil, err
	}
	if err := app.loading.loadedBy(fsys, autoload, providers); err != nil {
		return nil, err
	}
	if app.migrations, err = app.loading.read(fsys); err != nil {
		return nil, err
	}
	return app, nil
}

func (app *App) guardOf(name string) (guard, bool) {
	g, ok := app.guards[name]
	return g, ok
}

func (app *App) defaultGuardOf() (guard, bool) { return app.guardOf(app.defaultGuard) }

func (app *App) readAuth(fsys fs.FS) error {
	for _, path := range app.installed.ConfigPaths(authConfig) {
		f, err := phpfile.Open(fsys, path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		return errors.Join(app.auth(f), f.Close())
	}
	return nil
}

func (app *App) auth(f *phpfile.File) error {
	root, err := f.Returned()
	if err != nil {
		return err
	}
	if defaults, ok := f.ArrayItem(root, defaultsKey); ok {
		name, _ := f.TextItem(defaults, guardKey)
		app.defaultGuard = strings.Clone(name)
	}
	providers, _ := f.ArrayItem(root, providersKey)
	guards, ok := f.ArrayItem(root, guardsKey)
	if !ok {
		return nil
	}
	for _, item := range guards.Items().All() {
		name, ok := f.Text(item.Key())
		config, isArray := ast.As[ast.Array](item.Value())
		if !ok || !isArray {
			continue
		}
		driver, _ := f.TextItem(config, driverKey)
		g := guard{stateful: driver == sessionDriver}
		if provider, ok := f.TextItem(config, providerKey); ok {
			if p, ok := f.ArrayItem(providers, provider); ok {
				model, _ := f.TextItem(p, modelKey)
				g.model = strings.Clone(model)
			}
		}
		app.guards[strings.Clone(name)] = g
	}
	return nil
}

func (app *App) readBindings(fsys fs.FS, autoload *composer.Autoload) error {
	f, err := phpfile.OpenClass(fsys, autoload, classApplication)
	if err != nil {
		return err
	}
	return errors.Join(app.coreAliases(f), f.Close())
}

func (app *App) coreAliases(f *phpfile.File) error {
	m, ok := f.Method(coreAliases)
	if !ok || m.Body().IsNil() {
		return phpfile.MissingMethod(f.Name, classApplication, coreAliases)
	}
	var aliases ast.Array
	ast.Walk(m.Body().Node(), func(n ast.Node) bool {
		if a, ok := ast.As[ast.Array](n); ok && aliases.IsNil() {
			aliases = a
		}
		return aliases.IsNil()
	})
	for _, item := range aliases.Items().All() {
		name, ok := f.Text(item.Key())
		classes, isList := f.Eval(item.Value())
		if !ok || !isList {
			continue
		}
		key := strings.Clone(name)
		for _, c := range classes.Items().All() {
			if class, ok := c.Value.Text(); ok {
				class = strings.Clone(class)
				app.bindings[key] = append(app.bindings[key], class)
				app.keys[class] = key
			}
		}
	}
	return nil
}

var modelNeedles = func() [][]byte {
	needles := make([][]byte, 0, int(discovery.NumModelFields)+int(discovery.NumRelationKinds))
	for f := range discovery.NumModelFields {
		needle := f.Name()
		if !f.Constant() {
			needle = token.TextVariablePrefix + needle
		}
		needles = append(needles, []byte(needle))
	}
	for k := range discovery.NumRelationKinds {
		needles = append(needles, []byte(k.String()+token.TextLeftParen))
	}
	return needles
}()

func (app *App) Model(class string) (discovery.Model, bool) {
	m, ok := app.models[strings.ToLower(class)]
	return m, ok
}

// Reads reports whether Discover reads a source with this text.
func Reads(src []byte) bool {
	if bytes.Contains(src, []byte(macroNeedle)) || bytes.Contains(src, []byte(castsNeedle)) || bytes.Contains(src, []byte(attributeNeedle)) || mentionsFacades(src) {
		return true
	}
	if discovery.MentionsMigrations(src) {
		return true
	}
	for _, needle := range modelNeedles {
		if bytes.Contains(src, needle) {
			return true
		}
	}
	return false
}
