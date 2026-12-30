package discovery

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/token"
)

const (
	Path = "laravel://aliases.php"

	FrameworkPackage = "laravel/framework"
	rootPackage      = "the root package"
	configDir        = "config"
	appConfig        = "app.php"
	aliasesKey       = "aliases"
	ClassFacade      = `Illuminate\Support\Facades\Facade`
	ClassCollection  = `Illuminate\Support\Collection`
	collectFunction  = "collect"
	defaultAliases   = "defaultAliases"
	mergeMethod      = "merge"
	exceptMethod     = "except"
	toArrayMethod    = "toArray"
	allMethod        = "all"
	sourceHeader     = "<?php\n"
	sourceAlias      = "class_alias('%s', '%s');\n"
	escapedBackslash = token.TextNamespaceSeparator + token.TextNamespaceSeparator
	quote            = string(rune(token.CharSingleQuote))
	escapedQuote     = token.TextNamespaceSeparator + quote
	emptyArrayJSON   = "[]"
)

var (
	ErrNotLaravel = errors.New(msgNotLaravel)
	ErrNotClass   = errors.New(msgNotClass)
	errNoAliases  = errors.New(msgNoAliases)

	emptyArray = []byte(emptyArrayJSON)
	quoter     = strings.NewReplacer(token.TextNamespaceSeparator, escapedBackslash, quote, escapedQuote)
)

// Aliases are the classes that short names stand for.
type Aliases map[string]string

func (a Aliases) Source() string {
	var b strings.Builder
	b.WriteString(sourceHeader)
	for _, alias := range slices.Sorted(maps.Keys(a)) {
		fmt.Fprintf(&b, sourceAlias, quoter.Replace(a[alias]), quoter.Replace(alias))
	}
	return b.String()
}

// ConfiguredAliases gives config('app.aliases') alone.
func (r Installation) ConfiguredAliases() (Aliases, error) {
	for _, path := range r.ConfigPaths(appConfig) {
		f, err := phpfile.Open(r.FS, path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		aliases, err := r.configAliases(f)
		if err = errors.Join(err, f.Close()); !errors.Is(err, errNoAliases) {
			return aliases, err
		}
	}
	return Aliases{}, nil
}

func (r Installation) configAliases(f *phpfile.File) (Aliases, error) {
	config, err := f.Returned()
	if err != nil {
		return nil, err
	}
	if value, ok := f.Item(config, aliasesKey); ok {
		return r.aliases(f, value)
	}
	return nil, fmt.Errorf(errIn, f.Name, errNoAliases)
}

func (r Installation) aliases(f *phpfile.File, x ast.Expr) (Aliases, error) {
	switch x.Kind() {
	case ast.KindArray:
		return literal(f, x)
	case ast.KindMethodCall:
		return r.method(f, ast.Narrow[ast.MethodCall](x))
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](x)
		if f.ClassName(call.Class()) == ClassFacade && f.Is(call.Name(), defaultAliases) {
			return r.defaults()
		}
	case ast.KindCall:
		call := ast.Narrow[ast.Call](x)
		if fetch, ok := ast.As[ast.ConstFetch](call.Callee()); ok && f.Function(fetch) == collectFunction {
			return r.argument(f, call.Args(), x)
		}
	case ast.KindNew:
		n := ast.Narrow[ast.New](x)
		if f.ClassName(n.Class()) == ClassCollection {
			return r.argument(f, n.Args(), x)
		}
	}
	return nil, f.NotStatic(x.Node())
}

func (r Installation) method(f *phpfile.File, call ast.MethodCall) (Aliases, error) {
	on, err := r.aliases(f, call.Object())
	if err != nil {
		return nil, err
	}
	switch {
	case f.Is(call.Name(), toArrayMethod), f.Is(call.Name(), allMethod):
		if call.Args().Args().Len() == 0 {
			return on, nil
		}
	case f.Is(call.Name(), mergeMethod):
		added, err := r.argument(f, call.Args(), call.Expr())
		if err != nil {
			return nil, err
		}
		maps.Copy(on, added)
		return on, nil
	case f.Is(call.Name(), exceptMethod):
		return except(f, on, call)
	}
	return nil, f.NotStatic(call.Node())
}

func (r Installation) argument(f *phpfile.File, args ast.ArgList, x ast.Expr) (Aliases, error) {
	list := args.Args()
	if list.Len() != 1 || list.At(0).Unpack() || !list.At(0).Name().IsNil() {
		return nil, f.NotStatic(x.Node())
	}
	return r.aliases(f, list.At(0).Value())
}

func except(f *phpfile.File, on Aliases, call ast.MethodCall) (Aliases, error) {
	list := call.Args().Args()
	if list.Len() != 1 {
		return nil, f.NotStatic(call.Node())
	}
	v, ok := f.Eval(list.At(0).Value())
	if !ok || v.Kind() != consteval.Array {
		return nil, f.NotStatic(call.Node())
	}
	for _, item := range v.Items().All() {
		key, ok := item.Value.Text()
		if !ok {
			return nil, f.NotStatic(call.Node())
		}
		delete(on, key)
	}
	return on, nil
}

func literal(f *phpfile.File, x ast.Expr) (Aliases, error) {
	v, ok := f.Eval(x)
	if !ok || v.Kind() != consteval.Array {
		return nil, f.NotStatic(x.Node())
	}
	aliases := make(Aliases, v.Items().Len())
	for _, item := range v.Items().All() {
		if item.Key.Kind() == consteval.Int {
			continue
		}
		alias, isText := item.Key.Text()
		class, isClass := item.Value.Text()
		if !isText || !isClass {
			return nil, f.NotStatic(x.Node())
		}
		aliases[alias] = lexer.TrimLeadingSeparator(class)
	}
	return aliases, nil
}

func (r Installation) defaults() (Aliases, error) {
	f, err := phpfile.OpenClass(r.FS, r.Autoload, ClassFacade)
	if err != nil {
		return nil, err
	}
	aliases, err := r.defaultsIn(f)
	return aliases, errors.Join(err, f.Close())
}

func (r Installation) defaultsIn(f *phpfile.File) (Aliases, error) {
	m, ok := f.Method(defaultAliases)
	if !ok || m.Body().IsNil() {
		return nil, phpfile.MissingMethod(f.Name, ClassFacade, defaultAliases)
	}
	body := m.Body()
	for _, s := range body.Stmts().All() {
		if ret, ok := ast.As[ast.Return](s); ok {
			return r.aliases(f, ret.Value())
		}
	}
	return nil, f.NotStatic(body.Node())
}
