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
	builderArg  = 1
)

// place is where a node stands: the class around it and the classes the
// parameters of its method are typed with.
type place struct {
	class  string
	params map[string]string
}

func (p place) called(f *phpfile.File, class ast.Expr) string {
	if token.IsClassFetchWord(class.Span().Text(f.Src)) {
		return p.class
	}
	return f.ClassName(class)
}

// receiver is what a method is called on: an object of the class, or with a
// maker what that method of the class returns.
type receiver struct{ class, maker string }

func (p place) receiver(f *phpfile.File, object ast.Expr) receiver {
	switch object.Kind() {
	case ast.KindVariable:
		if f.IsThis(object) {
			return receiver{class: p.class}
		}
		return receiver{class: p.params[f.Variable(ast.Narrow[ast.Variable](object))]}
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](object)
		if class, maker := p.called(f, call.Class()), f.Identifier(call.Name()); class != token.TextNone && maker != token.TextNone {
			return receiver{class, maker}
		}
	}
	return receiver{}
}

func (found *Findings) walk(f *phpfile.File, root ast.Node, in place) {
	ast.Walk(root, func(n ast.Node) bool {
		found.migrates = found.migrates || discovery.RegistersMigrations(f, n)
		switch n.Kind() {
		case ast.KindStaticCall:
			call := ast.Narrow[ast.StaticCall](n)
			found.methodsAdded(f, in, receiver{class: in.called(f, call.Class())}, call.Name(), call.Args(), 0)
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			to, passed := in.receiver(f, call.Object()), 0
			if strings.EqualFold(to.class, classEloquentBuilder) {
				passed = builderArg
			}
			found.methodsAdded(f, in, to, call.Name(), call.Args(), passed)
			found.binding(f, call)
			found.contextual(f, call)
		case ast.KindAssign:
			found.macrosWritten(f, in, ast.Narrow[ast.Assign](n).Target())
		case ast.KindMethod:
			m := ast.Narrow[ast.Method](n)
			if n.ID() != root.ID() && !m.Body().IsNil() {
				found.walk(f, n, place{class: in.class, params: paramClasses(f, m.Params())})
				return false
			}
		}
		if decl, ok := symbols.ClassDeclOf(n); ok && n.ID() != root.ID() {
			class, named := f.Declared(decl)
			if named {
				found.classDecl(f, class, decl)
			}
			found.ownQuery = found.ownQuery || declaresQuery(f, class, decl)
			found.walk(f, n, place{class: class})
			return false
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

// methodsAdded takes in a call that gives a class a method at run time. The
// first arguments the class passes to the method by itself are no part of its
// signature.
func (found *Findings) methodsAdded(f *phpfile.File, in place, to receiver, method ast.Expr, list ast.ArgList, passed int) {
	args := list.Args()
	switch {
	case f.Is(method, mixinMethod):
		found.addition(in, to, token.TextNone)
	case f.Is(method, hasMacroMethod), f.Is(method, hasGlobalMacroMethod):
		if name, ok := macroName(f, args); ok {
			found.addition(in, to, name)
		}
	case f.Is(method, macroMethod):
		name, named := macroName(f, args)
		if to.class == token.TextNone || to.maker != token.TextNone || !named || args.Len() != macroArgs {
			found.addition(in, to, name)
			return
		}
		found.macros = append(found.macros, macro{class: strings.Clone(to.class), name: strings.Clone(name), signature: found.macroSignature(f, args.At(macroClosureArg).Value(), passed)})
	}
}

func macroName(f *phpfile.File, args ast.Nodes[ast.Arg]) (string, bool) {
	if args.Len() == 0 || args.At(0).Placeholder() {
		return token.TextNone, false
	}
	return f.Text(args.At(0).Value())
}

func (found *Findings) macroSignature(f *phpfile.File, macro ast.Expr, passed int) types.Type {
	switch macro.Kind() {
	case ast.KindClosure:
		c := ast.Narrow[ast.Closure](macro)
		return found.signature(f, c.Params(), passed, c.ReturnType())
	case ast.KindArrowFunction:
		c := ast.Narrow[ast.ArrowFunction](macro)
		return found.signature(f, c.Params(), passed, c.ReturnType())
	}
	return found.types().Callable(types.CallableSpec{Form: types.Closure})
}

func (found *Findings) signature(f *phpfile.File, params ast.Nodes[ast.Param], passed int, ret ast.Type) types.Type {
	src := codex.Source{Text: f.Src, Names: f.Names}
	spec := types.CallableSpec{Form: types.Closure, Signature: true, Params: make([]types.Type, 0, params.Len())}
	for i, p := range params.All() {
		if i < passed {
			continue
		}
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
