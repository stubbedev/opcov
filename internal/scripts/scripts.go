package scripts

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/token"
)

const (
	BootstrapScript    = "bootstrap/app.php"
	appBasePath        = "APP_BASE_PATH"
	providersFile      = "providers.php"
	laravelDirectory   = ".laravel"
	AppConfig          = "app.php"
	providersKey       = "providers"
	withProviders      = "withproviders"
	configureMethod    = "configure"
	ApplicationClass   = `Illuminate\Foundation\Application`
	ApplicationKey     = "app"
	ServiceProvider    = `Illuminate\Support\ServiceProvider`
	frameworkNamespace = `Illuminate\`
	parserVersion      = token.Latest

	errRead  = "cannot read %s: %w"
	errParse = "cannot parse %s: %w"

	unevaluatedLoad = "line %d loads a file whose path opcov cannot evaluate, so the uses in that file are not searched"
	unevaluatedBase = "line %d sets an application path opcov cannot evaluate, so the scripts are found from Laravel's default paths"

	unevaluatedProvider      = "line %d registers a service provider opcov cannot evaluate, so the bindings it makes are not read"
	unevaluatedWithProviders = "line %d passes service providers opcov cannot evaluate, so the providers it registers are not read"
	unevaluatedConfigured    = "the providers entry is a value opcov cannot evaluate, so the service providers it lists are not read"
	unevaluatedCached        = "the cached app.providers is a value opcov cannot evaluate, so the service providers it lists are not read"
	unevaluatedBootstrap     = "it returns a value opcov cannot evaluate, so the service providers it lists are not read"
)

type Cause uint8

const (
	UnevaluatedLoad Cause = iota
	UnevaluatedApplicationPath
	UnevaluatedProvider
	UnevaluatedWithProviders
	UnevaluatedConfiguredProviders
	UnevaluatedCachedProviders
	UnevaluatedBootstrapProviders
)

var causeMessages = [...]struct {
	text  string
	lined bool
}{
	UnevaluatedLoad:                {unevaluatedLoad, true},
	UnevaluatedApplicationPath:     {unevaluatedBase, true},
	UnevaluatedProvider:            {unevaluatedProvider, true},
	UnevaluatedWithProviders:       {unevaluatedWithProviders, true},
	UnevaluatedConfiguredProviders: {unevaluatedConfigured, false},
	UnevaluatedCachedProviders:     {unevaluatedCached, false},
	UnevaluatedBootstrapProviders:  {unevaluatedBootstrap, false},
}

type Unfollowed struct {
	Path  string
	Line  int
	Cause Cause
}

func (u Unfollowed) Error() string {
	message := causeMessages[u.Cause]
	if !message.lined {
		return message.text
	}
	return fmt.Sprintf(message.text, u.Line)
}

type Application struct {
	base, app, config, bootstrap string
	providers                    string
	unresolved                   []int
	configured                   bool
	builder                      []builderCall
}

type builderCall struct {
	end       uint32
	line      int
	method    string
	providers Location
}

func Conventional(base string) Application {
	return Application{
		base:      base,
		app:       path.Join(base, rootDirectories[rootApp]),
		config:    path.Join(base, rootDirectories[rootConfig]),
		bootstrap: path.Join(base, rootDirectories[rootBootstrap]),
	}
}

func (a Application) directory(root Root) string {
	switch root {
	case rootBase:
		return a.base
	case rootApp:
		return a.app
	case rootConfig:
		return a.config
	case rootBootstrap:
		return a.bootstrap
	}
	return path.Join(a.base, rootDirectories[root])
}

func (a Application) Configures(file string) bool {
	return slices.ContainsFunc([]Root{rootBootstrap, rootConfig}, func(root Root) bool {
		_, inside := hostfs.Within(a.directory(root), file)
		return inside
	})
}

func (a Application) migrations() string {
	return path.Join(a.directory(rootDatabase), migrationsChild)
}

func Parse(files Files, abs string) (Parsed, error) {
	data, err := files.Read(abs)
	if err != nil {
		return Parsed{}, fmt.Errorf(errRead, abs, err)
	}
	src := string(data)
	tree, err := parser.Parse(src, parserVersion)
	if err != nil {
		return Parsed{}, fmt.Errorf(errParse, abs, err)
	}
	return NewParsed(abs, src, sync.OnceValue(func() Syntax { return Syntax{Tree: tree, Names: names.Resolve(tree, src)} })), nil
}

type wiring struct {
	configured    bool
	configureLine int
	base          Location
	config, app   *wired
	providers     []providerSwitch
	builder       []builderCall
}

type wired struct {
	line     int
	location Location
}

type providerSwitch struct {
	end     uint32
	enabled bool
}

func isLiteral(r reader, e ast.Expr, value string) bool {
	fetch, ok := ast.As[ast.ConstFetch](e)
	return ok && strings.EqualFold(r.text(fetch.Name().Node()), value)
}

func readWiring(p Parsed) wiring {
	r := reader{src: p.Src, names: p.Names()}
	lines := ast.NewLines(p.Src)
	line := func(offset uint32) int {
		at, _ := lines.Position(offset)
		return at + 1
	}
	w := wiring{builder: r.chainedCalls(p.Tree().Program().Node(), lines, r.configures)}
	ast.Walk(p.Tree().Program(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindStaticCall:
			call := ast.Narrow[ast.StaticCall](n)
			if !r.configures(call.Expr()) {
				return true
			}
			w.configured, w.configureLine, w.base = true, line(call.Span().End), nil
			if base, ok := r.argument(call.Args(), 0, "basePath"); ok && !isLiteral(r, base, token.TextNull) {
				w.base = r.location(base)
			}
			w.providers = append(w.providers, providerSwitch{end: call.Span().End, enabled: true})
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			name, ok := r.identifier(call.Name())
			if !ok {
				return true
			}
			list := call.Args()
			switch lower(name) {
			case "useconfigpath":
				w.config = r.wired(list, line(call.Span().Start))
			case "useapppath":
				w.app = r.wired(list, line(call.Span().Start))
			case withProviders:
				enabled := true
				if given, ok := r.argument(list, 1, "withBootstrapProviders"); ok && isLiteral(r, given, token.TextFalse) {
					enabled = false
				}
				w.providers = append(w.providers, providerSwitch{end: call.Span().End, enabled: enabled})
			}
		}
		return true
	})
	return w
}

func (r reader) configures(e ast.Expr) bool {
	call, ok := ast.As[ast.StaticCall](e)
	if !ok {
		return false
	}
	name, ok := r.identifier(call.Name())
	return ok && strings.EqualFold(name, configureMethod) && r.isClass(call.Class(), ApplicationClass)
}

func (r reader) chainedCalls(within ast.Node, lines ast.Lines, isRoot func(ast.Expr) bool) []builderCall {
	var calls []builderCall
	ast.Walk(within, func(n ast.Node) bool {
		call, ok := ast.As[ast.MethodCall](n)
		if !ok {
			return true
		}
		root := call.Object()
		for link, chained := ast.As[ast.MethodCall](root); chained; link, chained = ast.As[ast.MethodCall](root) {
			root = link.Object()
		}
		name, named := r.identifier(call.Name())
		if !named || !isRoot(root) {
			return true
		}
		at, _ := lines.Position(call.Name().Span().Start)
		found := builderCall{end: call.Span().End, line: at + 1, method: lower(name), providers: each(nil)}
		if given, ok := r.argument(call.Args(), 0, providersKey); ok && found.method == withProviders {
			found.providers = r.location(given)
		}
		calls = append(calls, found)
		return true
	})
	slices.SortFunc(calls, func(a, b builderCall) int { return cmp.Compare(a.end, b.end) })
	return calls
}

func (r reader) wired(list ast.ArgList, line int) *wired {
	given, ok := r.argument(list, 0, "path")
	if !ok {
		return nil
	}
	return &wired{line: line, location: r.location(given)}
}

func ReadApplication(files Files) (Application, bool, error) {
	bootstrap := path.Join(files.Root(), BootstrapScript)
	p, err := Parse(files, bootstrap)
	if errors.Is(err, fs.ErrNotExist) {
		return Application{}, false, nil
	}
	if err != nil {
		return Application{}, false, err
	}
	w := readWiring(p)
	inferred := files.Root()
	if base, ok := files.Env(appBasePath); ok {
		inferred = normalized(base)
	}
	app := Conventional(inferred)
	directory := path.Join(files.Root(), rootDirectories[rootBootstrap])
	if w.configured && w.base != nil {
		base, ok := newResolver(files, app).single(w.base, directory)
		if ok {
			app = Conventional(base)
		} else {
			app.unresolved = append(app.unresolved, w.configureLine)
		}
	}
	if laravel := path.Join(app.base, laravelDirectory); files.IsDir(laravel) {
		app.bootstrap = laravel
	}
	for _, setting := range []struct {
		wired *wired
		into  *string
	}{{w.config, &app.config}, {w.app, &app.app}} {
		if setting.wired == nil {
			continue
		}
		resolved, ok := newResolver(files, app).single(setting.wired.location, directory)
		if !ok {
			app.unresolved = append(app.unresolved, setting.wired.line)
			continue
		}
		*setting.into = resolved
	}
	last := slices.MaxFunc(append([]providerSwitch{{}}, w.providers...), func(a, b providerSwitch) int { return cmp.Compare(a.end, b.end) })
	if w.configured && last.enabled {
		app.providers = path.Join(app.bootstrap, providersFile)
	}
	app.configured, app.builder = w.configured, w.builder
	return app, true, nil
}

func within(root, abs string) bool {
	relative, err := filepath.Rel(root, abs)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+separator)
}

func filesUnder(files Files, dir string) []string {
	var found []string
	for _, child := range files.Children(dir) {
		switch {
		case files.IsFile(child):
			if IsPHP(child) {
				found = append(found, child)
			}
		case files.IsDir(child):
			found = append(found, filesUnder(files, child)...)
		}
	}
	return found
}

func (a Application) scripts(files Files, r *resolver) []string {
	found := []string{path.Join(files.Root(), BootstrapScript)}
	if a.providers != token.TextNone && files.IsFile(a.providers) {
		found = append(found, a.providers)
	}
	found = append(found, filesUnder(files, a.config)...)
	found = append(found, r.glob(path.Join(a.migrations(), migrationsGlob))...)
	found = slices.DeleteFunc(found, func(script string) bool { return !within(files.Root(), script) })
	slices.Sort(found)
	return slices.Compact(found)
}

func configured(p Parsed, key string) (ast.Expr, bool) {
	returned, ok := p.Tree().ReturnedArray()
	if !ok {
		return ast.Expr{}, false
	}
	for _, item := range returned.Items().All() {
		if item.IsNil() {
			continue
		}
		if name, ok := ast.StringValue(item.Key(), p.Src); ok && name == key {
			return item.Value(), true
		}
	}
	return ast.Expr{}, false
}
