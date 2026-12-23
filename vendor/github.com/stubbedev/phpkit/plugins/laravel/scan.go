package laravel

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	discovery "github.com/stubbedev/phpkit/laravel"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	macroMethod = "macro"
	castsMethod = "casts"
	macroArgs   = 2
)

func (found *Findings) walk(f *phpfile.File, root ast.Node, params map[string]string) {
	ast.Walk(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindStaticCall:
			call := ast.Narrow[ast.StaticCall](n)
			found.macro(f, f.ClassName(call.Class()), call.Name(), call.Args())
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			if v, ok := ast.As[ast.Variable](call.Object()); ok {
				found.macro(f, params[f.Variable(v)], call.Name(), call.Args())
			}
			found.binding(f, call)
			found.contextual(f, call)
			found.migrates = found.migrates || discovery.RegistersMigrations(f, call)
		case ast.KindMethod:
			m := ast.Narrow[ast.Method](n)
			if n.ID() != root.ID() && !m.Body().IsNil() {
				found.walk(f, n, paramClasses(f, m.Params()))
				return false
			}
		}
		if decl, ok := symbols.ClassDeclOf(n); ok {
			if class, ok := f.Declared(decl); ok {
				found.classDecl(f, class, decl)
			}
		}
		return true
	})
}

func paramClasses(f *phpfile.File, params ast.Nodes[ast.Param]) map[string]string {
	var classes map[string]string
	for _, p := range params.All() {
		if class, ok := f.TypeName(p.Type()); ok {
			if classes == nil {
				classes = map[string]string{}
			}
			classes[f.Variable(p.Var())] = class
		}
	}
	return classes
}

func (found *Findings) macro(f *phpfile.File, class string, method ast.Expr, list ast.ArgList) {
	args := list.Args()
	if class == token.TextNone || !f.Is(method, macroMethod) || args.Len() != macroArgs {
		return
	}
	name, named := f.Text(args.At(0).Value())
	if !named {
		return
	}
	var sig types.Type
	switch fn := args.At(macroClosureArg).Value(); fn.Kind() {
	case ast.KindClosure:
		c := ast.Narrow[ast.Closure](fn)
		sig = found.signature(f, c.Params(), c.ReturnType())
	case ast.KindArrowFunction:
		c := ast.Narrow[ast.ArrowFunction](fn)
		sig = found.signature(f, c.Params(), c.ReturnType())
	default:
		sig = found.types().Callable(types.CallableSpec{Form: types.Closure})
	}
	found.macros = append(found.macros, macro{class: strings.Clone(class), name: strings.Clone(name), signature: sig})
}

func (found *Findings) signature(f *phpfile.File, params ast.Nodes[ast.Param], ret ast.Type) types.Type {
	src := codex.Source{Text: f.Src, Names: f.Names}
	spec := types.CallableSpec{Form: types.Closure, Signature: true, Params: make([]types.Type, 0, params.Len())}
	for _, p := range params.All() {
		typ, _ := codex.NativeType(found.types(), p.Type(), src)
		spec.Params = append(spec.Params, found.types().Param(types.ParamSpec{
			Type: typ, Name: f.Variable(p.Var()), ByRef: p.ByRef(), Variadic: p.Variadic(), Optional: !p.Default().IsNil(),
		}))
	}
	spec.Return, _ = codex.NativeType(found.types(), ret, src)
	return found.types().Callable(spec)
}

func (found *Findings) classDecl(f *phpfile.File, class string, decl symbols.ClassDecl) {
	found.containerDecl(f, class, decl)
	found.accessorDecls(f, class, decl)
	if model, ok := discovery.ModelOf(f, decl, found.version); ok {
		found.models = append(found.models, foundModel{strings.ToLower(class), model})
	}
}
