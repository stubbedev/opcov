package laravel

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	appProperty        = "app"
	appFunction        = "app"
	bindingsProperty   = "bindings"
	singletonsProperty = "singletons"
	containerNeedle    = token.TextObjectOperator + appProperty + token.TextObjectOperator
	helperNeedle       = appFunction + token.TextLeftParen
	bindingsNeedle     = token.TextVariablePrefix + bindingsProperty
	singletonsNeedle   = token.TextVariablePrefix + singletonsProperty
	bindMethod         = "bind"
	bindIfMethod       = "bindIf"
	singletonMethod    = "singleton"
	singletonIfMethod  = "singletonIf"
	scopedMethod       = "scoped"
	scopedIfMethod     = "scopedIf"
	instanceMethod     = "instance"
	extendMethod       = "extend"
	whenMethod         = "when"
	needsMethod        = "needs"
	giveMethod         = "give"
	concreteAt         = 1
)

type bound struct {
	concrete string
	named    bool
	settled  bool
	shared   bool
}

type Binding struct {
	Abstract string
	Concrete string
	Settled  bool
	Shared   bool
	Extended bool
}

type ContextualBinding struct {
	When  string
	Needs string
	Give  string
}

var (
	bindingMethods    = [...]string{bindMethod, bindIfMethod, singletonMethod, singletonIfMethod, scopedMethod, scopedIfMethod, instanceMethod, extendMethod}
	sharingMethods    = [...]string{singletonMethod, singletonIfMethod, scopedMethod, scopedIfMethod, instanceMethod}
	bindingProperties = [...]string{bindingsProperty, singletonsProperty}
	facadeNeedles     = [...]string{facadeAccessor, containerNeedle, helperNeedle, bindingsNeedle, singletonsNeedle}
)

func (app *App) Facades() []string {
	return slices.Sorted(maps.Keys(app.facades))
}

func (app *App) FacadeRootNamed(facade string) (string, bool) {
	root, ok := app.facades[facade]
	return root, ok
}

func (app *App) FacadeRoot(facade codex.Class) (string, bool) {
	if root, ok := app.FacadeRootNamed(facade.Name()); ok {
		return root, true
	}
	for ancestor := range facade.Ancestors() {
		if root, ok := app.FacadeRootNamed(ancestor.Name()); ok {
			return root, true
		}
	}
	return token.TextNone, false
}

func mentionsFacades(src []byte) bool {
	return slices.ContainsFunc(facadeNeedles[:], func(needle string) bool { return bytes.Contains(src, []byte(needle)) })
}

func (app *App) binding(f *phpfile.File, call ast.MethodCall) {
	args := call.Args().Args()
	if args.Len() == 0 || !onContainer(f, call.Object()) || !slices.ContainsFunc(bindingMethods[:], func(m string) bool { return f.Is(call.Name(), m) }) {
		return
	}
	abstract, ok := f.Text(args.At(0).Value())
	if !ok {
		return
	}
	shared := slices.ContainsFunc(sharingMethods[:], func(m string) bool { return f.Is(call.Name(), m) })
	switch {
	case f.Is(call.Name(), extendMethod):
		app.extended[strings.Clone(abstract)] = true
		if args.Len() > concreteAt && !returnsGiven(f, args.At(concreteAt).Value()) {
			app.bind(abstract, bound{shared: app.bound[abstract].shared})
		}
	case args.Len() <= concreteAt:
		app.bind(abstract, bound{concrete: abstract, settled: true, shared: shared})
	default:
		b := app.concreteOf(f, call.Name(), args.At(concreteAt).Value(), abstract)
		b.shared = shared
		app.bind(abstract, b)
	}
}

func (app *App) contextual(f *phpfile.File, call ast.MethodCall) {
	needs, ok := ast.As[ast.MethodCall](call.Object())
	if !ok || !f.Is(call.Name(), giveMethod) || !f.Is(needs.Name(), needsMethod) {
		return
	}
	when, ok := ast.As[ast.MethodCall](needs.Object())
	if !ok || !f.Is(when.Name(), whenMethod) || !onContainer(f, when.Object()) {
		return
	}
	needed, ok := firstText(f, needs.Args())
	if !ok {
		return
	}
	give, _ := firstText(f, call.Args())
	whenArgs := when.Args().Args()
	if whenArgs.Len() == 0 {
		return
	}
	for _, consumer := range consumers(f, whenArgs.At(0).Value()) {
		app.contextuals = append(app.contextuals, ContextualBinding{When: strings.Clone(consumer), Needs: strings.Clone(needed), Give: strings.Clone(give)})
	}
}

func consumers(f *phpfile.File, x ast.Expr) []string {
	if one, ok := f.Text(x); ok {
		return []string{one}
	}
	v, ok := f.Eval(x)
	if !ok || v.Kind() != consteval.Array {
		return nil
	}
	var out []string
	for _, item := range v.Items().All() {
		if class, ok := item.Value.Text(); ok {
			out = append(out, class)
		}
	}
	return out
}

func firstText(f *phpfile.File, list ast.ArgList) (string, bool) {
	args := list.Args()
	if args.Len() == 0 {
		return token.TextNone, false
	}
	return f.Text(args.At(0).Value())
}

func (app *App) Bindings() []Binding {
	abstracts := slices.Sorted(maps.Keys(app.bound))
	for abstract := range app.extended {
		if _, bound := app.bound[abstract]; !bound {
			abstracts = append(abstracts, abstract)
		}
	}
	slices.Sort(abstracts)
	out := make([]Binding, 0, len(abstracts))
	for _, abstract := range abstracts {
		b := app.bound[abstract]
		out = append(out, Binding{Abstract: abstract, Concrete: b.concrete, Settled: b.settled, Shared: b.shared, Extended: app.extended[abstract]})
	}
	return out
}

func (app *App) ContextualBindings() []ContextualBinding { return app.contextuals }

func (app *App) bind(abstract string, b bound) {
	if previous, again := app.bound[abstract]; again {
		b.settled = b.settled && previous.settled && strings.EqualFold(b.concrete, previous.concrete)
		b.shared = b.shared && previous.shared
		if b.concrete == token.TextNone {
			b.concrete, b.named = previous.concrete, previous.named
		}
	}
	b.concrete = strings.Clone(b.concrete)
	app.bound[strings.Clone(abstract)] = b
}

func onContainer(f *phpfile.File, x ast.Expr) bool {
	if fetch, ok := ast.As[ast.PropertyFetch](x); ok {
		return f.IsThis(fetch.Object()) && f.Is(fetch.Name(), appProperty)
	}
	call, ok := ast.As[ast.Call](x)
	if !ok || call.Args().Args().Len() != 0 {
		return false
	}
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	return ok && f.Function(fetch) == appFunction
}

func (app *App) concreteOf(f *phpfile.File, method, x ast.Expr, abstract string) bound {
	switch x.Kind() {
	case ast.KindArrowFunction:
		fn := ast.Narrow[ast.ArrowFunction](x)
		return app.produced(f, fn.Body(), fn.ReturnType(), abstract)
	case ast.KindClosure:
		fn := ast.Narrow[ast.Closure](x)
		returned, _ := onlyReturn(fn.Body())
		return app.produced(f, returned, fn.ReturnType(), abstract)
	}
	if name, ok := f.Text(x); ok && !f.Is(method, instanceMethod) {
		return bound{concrete: name, named: true, settled: true}
	}
	return app.produced(f, x, ast.Type{}, abstract)
}

func (app *App) produced(f *phpfile.File, x ast.Expr, declared ast.Type, abstract string) bound {
	if class := constructed(f, x); class != token.TextNone {
		return bound{concrete: class, settled: true}
	}
	class, ok := f.TypeName(declared)
	if aliased := app.bindings[abstract]; !ok && len(aliased) > 0 {
		class = aliased[0]
	}
	return bound{concrete: class, settled: class != token.TextNone && constructs(f, class)}
}

func constructed(f *phpfile.File, x ast.Expr) string {
	created, ok := ast.As[ast.New](x)
	if !ok {
		return token.TextNone
	}
	return f.ClassName(created.Class())
}

func constructs(f *phpfile.File, class string) bool {
	found := false
	ast.Walk(f.Tree.Program().Node(), func(n ast.Node) bool {
		found = found || n.Kind() == ast.KindNew && strings.EqualFold(constructed(f, ast.Narrow[ast.Expr](n)), class)
		return !found
	})
	return found
}

func returnsGiven(f *phpfile.File, x ast.Expr) bool {
	var params ast.Nodes[ast.Param]
	var returned []ast.Expr
	switch x.Kind() {
	case ast.KindArrowFunction:
		fn := ast.Narrow[ast.ArrowFunction](x)
		params, returned = fn.Params(), append(returned, fn.Body())
	case ast.KindClosure:
		fn := ast.Narrow[ast.Closure](x)
		params = fn.Params()
		codex.WalkOwnCode(fn.Body().Node(), func(n ast.Node) bool {
			if ret, ok := ast.As[ast.Return](n); ok {
				returned = append(returned, ret.Value())
			}
			return n.Kind() != ast.KindClosure && n.Kind() != ast.KindArrowFunction && n.Kind() != ast.KindFunctionDecl
		})
	}
	if params.Len() == 0 || len(returned) == 0 {
		return false
	}
	given := f.Variable(params.At(0).Var())
	return !slices.ContainsFunc(returned, func(value ast.Expr) bool {
		v, ok := ast.As[ast.Variable](value)
		return !ok || f.Variable(v) != given
	})
}

func onlyReturn(body ast.Block) (ast.Expr, bool) {
	stmts := body.Stmts()
	if stmts.Len() != 1 {
		return ast.Expr{}, false
	}
	ret, ok := ast.As[ast.Return](stmts.At(0))
	if !ok || ret.Value().IsNil() {
		return ast.Expr{}, false
	}
	return ret.Value(), true
}

func (app *App) containerDecl(f *phpfile.File, class string, decl symbols.ClassDecl) {
	for _, member := range decl.Members.All() {
		switch member.Kind() {
		case ast.KindMethod:
			m := ast.Narrow[ast.Method](member)
			if !strings.EqualFold(m.Name().Span().Text(f.Src), facadeAccessor) {
				continue
			}
			if accessor, ok := accessorOf(f, m); ok {
				app.accessors[strings.Clone(class)] = accessor
			}
		case ast.KindProperty:
			app.boundProperty(f, ast.Narrow[ast.Property](member))
		}
	}
}

func (app *App) boundProperty(f *phpfile.File, p ast.Property) {
	for _, item := range p.Items().All() {
		bindings, ok := ast.As[ast.Array](item.Default())
		if !ok || !slices.Contains(bindingProperties[:], f.Variable(item.Var())) {
			continue
		}
		shared := f.Variable(item.Var()) == singletonsProperty
		for _, entry := range bindings.Items().All() {
			abstract, okAbstract := f.Text(entry.Key())
			concrete, okConcrete := f.Text(entry.Value())
			if okAbstract && okConcrete {
				app.bind(abstract, bound{concrete: concrete, named: true, settled: true, shared: shared})
			}
		}
	}
}

func accessorOf(f *phpfile.File, m ast.Method) (string, bool) {
	if m.Body().IsNil() {
		return token.TextNone, false
	}
	for _, s := range m.Body().Stmts().All() {
		if ret, ok := ast.As[ast.Return](s); ok {
			accessor, ok := f.Text(ret.Value())
			return strings.Clone(accessor), ok
		}
	}
	return token.TextNone, false
}

func (app *App) resolveFacades(fsys fs.FS, autoload *composer.Autoload) error {
	read := map[string]bool{}
	for _, m := range app.macros {
		if _, scanned := app.accessors[m.class]; scanned || read[m.class] {
			continue
		}
		read[m.class] = true
		accessor, ok, err := facadeAccessorOf(fsys, autoload, m.class)
		if err != nil {
			return err
		}
		if ok {
			app.accessors[m.class] = accessor
		}
	}
	for facade, accessor := range app.accessors {
		if root, ok := app.Concrete(accessor); ok {
			app.facades[facade] = root
		}
	}
	for i, m := range app.macros {
		if root, ok := app.facades[m.class]; ok {
			app.macros[i].class = root
		}
	}
	return nil
}

func (app *App) Concrete(abstract string) (string, bool) {
	class, _, ok := app.resolve(abstract)
	return class, ok
}

func (app *App) resolve(abstract string) (class string, settled, ok bool) {
	settled = true
	for range len(app.bound) + 1 {
		b, isBound := app.bound[abstract]
		settled = settled && (!isBound || b.settled)
		if b.concrete != token.TextNone {
			if !b.named || strings.EqualFold(b.concrete, abstract) {
				return b.concrete, settled, true
			}
			abstract, ok = b.concrete, true
			continue
		}
		if key, aliased := app.keys[abstract]; aliased && !isBound {
			abstract = key
			continue
		}
		if aliased := app.bindings[abstract]; len(aliased) > 0 {
			return aliased[0], settled, true
		}
		return abstract, settled, ok || strings.Contains(abstract, token.TextNamespaceSeparator)
	}
	return token.TextNone, false, false
}

func facadeAccessorOf(fsys fs.FS, autoload *composer.Autoload, class string) (accessor string, ok bool, err error) {
	f, err := phpfile.OpenClass(fsys, autoload, class)
	if errors.Is(err, fs.ErrNotExist) {
		return token.TextNone, false, nil
	}
	if err != nil {
		return token.TextNone, false, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	m, found := f.Method(facadeAccessor)
	if !found {
		return token.TextNone, false, nil
	}
	accessor, ok = accessorOf(f, m)
	return accessor, ok, nil
}
