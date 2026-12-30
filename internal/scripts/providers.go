package scripts

import (
	"path"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
)

const (
	appKey               = "app"
	replacementsArgument = "replacements"
	defaultProviders     = "defaultproviders"
	mergeProviders       = "merge"
	replaceProviders     = "replace"
	exceptProviders      = "except"
	providersToArray     = "toarray"
)

type Packages struct {
	Discovered      []string
	Defaults        []string
	FrameworkConfig string
}

type providerLists struct {
	*registering
	files    Files
	app      Application
	packages Packages
}

func registerProviders(files Files, app Application, r *resolver, packages Packages) (*registering, error) {
	l := providerLists{registering: newRegistering(r), files: files, app: app, packages: packages}
	l.enter(Provider{Class: ApplicationClass}, baseProviders, respected)
	if app.configured {
		l.build(l.builderDefaults())
		for _, call := range app.builder {
			l.build([]string{call.method})
		}
	}
	listed, err := l.listed()
	if err != nil {
		return nil, err
	}
	for _, class := range listed {
		l.register(Provider{Class: class})
	}
	l.boot()
	return l.registering, nil
}

func (l providerLists) builderDefaults() []string {
	_, declared, ok := l.resolver.methodOf(ApplicationClass, configureMethod)
	if !ok {
		return nil
	}
	calls := declared.in.reader().chainedCalls(declared.method.Node(), ast.NewLines(declared.in.src), func(root ast.Expr) bool {
		return root.Kind() == ast.KindNew
	})
	methods := make([]string, len(calls))
	for i, call := range calls {
		methods[i] = call.method
	}
	return methods
}

func (l providerLists) listed() ([]string, error) {
	configured, cached, err := l.cached()
	if err != nil {
		return nil, err
	}
	if !cached {
		if configured, err = l.merged(); err != nil {
			return nil, err
		}
	}
	application := func(class string) bool { return !IsFramework(class) }
	return slices.Concat(slices.DeleteFunc(slices.Clone(configured), application), l.packages.Discovered, slices.DeleteFunc(configured, IsFramework)), nil
}

func (a Application) configCache(files Files) string {
	return discovery.ConfigCachePath(a.base, files.Env)
}

func (a Application) EventsCache(files Files) string {
	return discovery.EventsCachePath(a.base, files.Env)
}

func (a Application) DiscoveryCaches(files Files) []string {
	return []string{a.configCache(files), a.EventsCache(files), discovery.PackagesCachePath(files.Root(), files.Env)}
}

func (l providerLists) cached() ([]string, bool, error) {
	var listed []string
	read, err := readParsed(l.files, l.app.configCache(l.files), func(p Parsed) {
		config, _ := consteval.Returned(p.Tree(), p.Src, p.Names())
		app, known := config.Lookup(appKey)
		if providers, ok := app.Lookup(providersKey); ok {
			listed, known = classTexts(providers)
		}
		if !known {
			l.report(p.Abs, 0, UnevaluatedCachedProviders)
		}
	})
	return listed, read, err
}

func classTexts(list consteval.Value) ([]string, bool) {
	if list.Kind() != consteval.Array {
		return nil, false
	}
	classes := make([]string, 0, list.Items().Len())
	for _, item := range list.Items().All() {
		class, ok := item.Value.Text()
		if !ok {
			return nil, false
		}
		classes = append(classes, class)
	}
	return classes, true
}

func (l providerLists) merged() ([]string, error) {
	found, known, err := l.configured(path.Join(l.app.config, AppConfig))
	if err != nil {
		return nil, err
	}
	if !known && l.packages.FrameworkConfig != "" {
		if found, known, err = l.configured(path.Join(l.packages.FrameworkConfig, AppConfig)); err != nil {
			return nil, err
		}
	}
	if !known {
		found = slices.Clone(l.packages.Defaults)
	}
	for _, call := range l.app.builder {
		passed, ok := l.resolver.values(call.providers, frame{directory: path.Dir(path.Join(l.files.Root(), BootstrapScript))})
		if !ok {
			l.report(path.Join(l.files.Root(), BootstrapScript), call.line, UnevaluatedWithProviders)
			continue
		}
		found = append(found, passed...)
	}
	if l.app.providers == "" {
		return found, nil
	}
	bootstrapped, err := l.bootstrapped()
	return append(found, bootstrapped...), err
}

func (l providerLists) configured(file string) ([]string, bool, error) {
	var found []string
	var listed bool
	_, err := readParsed(l.files, file, func(p Parsed) {
		var value ast.Expr
		if value, listed = configured(p, providersKey); !listed {
			return
		}
		list := providerList{src: p.Src, names: p.Names(), resolver: l.resolver, frame: frame{directory: path.Dir(file)}, defaults: l.packages.Defaults}
		var ok bool
		if found, ok = list.providers(value); !ok {
			l.report(file, 0, UnevaluatedConfiguredProviders)
		}
	})
	return found, listed, err
}

func (l providerLists) bootstrapped() ([]string, error) {
	var found []string
	_, err := readParsed(l.files, l.app.providers, func(p Parsed) {
		returned, ok := p.Tree().ReturnedArray()
		if ok {
			list := reader{src: p.Src, names: p.Names()}.location(returned.Expr())
			found, ok = l.resolver.values(list, frame{directory: path.Dir(p.Abs)})
		}
		if !ok {
			l.report(p.Abs, 0, UnevaluatedBootstrapProviders)
		}
	})
	return slices.DeleteFunc(found, func(class string) bool {
		_, exists := l.files.ClassFile(class)
		return !exists
	}), err
}

type providerList struct {
	reader
	resolver *resolver
	frame    frame
	defaults []string
}

func (l providerList) classes(e ast.Expr) ([]string, bool) {
	return l.resolver.values(l.location(e), l.frame)
}

func (l providerList) providers(e ast.Expr) ([]string, bool) {
	call, ok := ast.As[ast.MethodCall](e)
	if !ok {
		return l.classes(e)
	}
	name, ok := l.identifier(call.Name())
	if !ok || lower(name) != providersToArray {
		return nil, false
	}
	return l.collection(call.Object())
}

func (l providerList) collection(e ast.Expr) ([]string, bool) {
	switch e.Kind() {
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		name, ok := l.identifier(call.Name())
		return slices.Clone(l.defaults), ok && lower(name) == defaultProviders && l.isClass(call.Class(), ServiceProvider)
	case ast.KindNew:
		return l.constructed(ast.Narrow[ast.New](e))
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		current, ok := l.collection(call.Object())
		if !ok {
			return nil, false
		}
		return l.adjusted(current, call)
	}
	return nil, false
}

func (l providerList) constructed(created ast.New) ([]string, bool) {
	if !l.isClass(created.Class(), discovery.ClassDefaultProviders) {
		return nil, false
	}
	given, ok := l.argument(created.Args(), 0, providersKey)
	if !ok {
		return slices.Clone(l.defaults), true
	}
	listed, ok := l.classes(given)
	if ok && len(listed) == 0 {
		return slices.Clone(l.defaults), true
	}
	return listed, ok
}

func (l providerList) adjusted(current []string, call ast.MethodCall) ([]string, bool) {
	name, ok := l.identifier(call.Name())
	if !ok {
		return nil, false
	}
	switch lower(name) {
	case mergeProviders:
		merged, ok := l.given(call)
		return append(current, merged...), ok
	case exceptProviders:
		removed, ok := l.given(call)
		return slices.DeleteFunc(current, func(class string) bool { return slices.Contains(removed, class) }), ok
	case replaceProviders:
		return l.replaced(current, call)
	}
	return nil, false
}

func (l providerList) given(call ast.MethodCall) ([]string, bool) {
	given, ok := l.argument(call.Args(), 0, providersKey)
	if !ok {
		return nil, false
	}
	return l.classes(given)
}

func (l providerList) replaced(current []string, call ast.MethodCall) ([]string, bool) {
	given, ok := l.argument(call.Args(), 0, replacementsArgument)
	if !ok {
		return nil, false
	}
	replacements, ok := ast.As[ast.Array](given)
	if !ok {
		return nil, false
	}
	for _, item := range replacements.Items().All() {
		if item.IsNil() || item.Key().IsNil() || item.Unpack() {
			return nil, false
		}
		from, known := l.resolver.oneOf(l.location(item.Key()), l.frame)
		to, replaced := l.resolver.oneOf(l.location(item.Value()), l.frame)
		if !known || !replaced {
			return nil, false
		}
		if at := slices.Index(current, from); at >= 0 {
			current[at] = to
		}
	}
	return current, true
}
