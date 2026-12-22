package index

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
)

const (
	mergeCastsMethod = "mergeCasts"
	withCastsMethod  = "withCasts"
	mixinMethod      = "mixin"
	unread           = ""
)

var (
	recastingMethods = []string{mergeCastsMethod, withCastsMethod}
	replacementWords = append([]string{MethodMacro, mixinMethod}, recastingMethods...)
)

type macro struct{ holder, name string }

type replacements struct {
	casts  bool
	macros []macro
}

func (r *replacements) any() bool { return r.casts || len(r.macros) > 0 }

func (h *Hierarchy) RecastsAtRuntime() bool { return h.bodies.replaces.casts }

func (h *Hierarchy) MayHoldMacro(class, method string) bool {
	return slices.ContainsFunc(h.bodies.replaces.macros, func(m macro) bool {
		return (m.name == unread || strings.EqualFold(m.name, method)) &&
			(m.holder == unread || h.Is(m.holder, class) || h.Is(class, m.holder))
	})
}

func (r *replacements) read(in *bodyReader) {
	src := in.s.Src
	recasts := func(target ast.Expr) {
		fetch, ok := ast.As[ast.PropertyFetch](target)
		r.casts = r.casts || ok && fetch.Name().Span().Text(src) == CastsProperty
	}
	ast.Walk(in.s.Tree.Program().Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			r.call(in, unread, ast.MethodName(src, call.Expr()), call.Args())
		case ast.KindStaticCall:
			call := ast.Narrow[ast.StaticCall](n)
			holder, _ := in.class(call.Class())
			r.call(in, holder, ast.MethodName(src, call.Expr()), call.Args())
		case ast.KindLiteral:
			text, ok := ast.StringValue(ast.Narrow[ast.Literal](n).Expr(), src)
			r.casts = r.casts || ok && recasting(text)
		}
		Rewrites(n, recasts)
		switch n.Kind() {
		case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
			for _, arg := range ast.ArgsOf(n).Args().All() {
				rewrittenBy(arg.Value(), recasts)
			}
		}
		return true
	})
}

func (r *replacements) call(in *bodyReader, holder, method string, args ast.ArgList) {
	switch {
	case recasting(method):
		r.casts = true
	case strings.EqualFold(method, mixinMethod):
		r.macros = append(r.macros, macro{holder: holder, name: unread})
	case strings.EqualFold(method, MethodMacro):
		name := unread
		if args.Args().Len() > 0 {
			name, _ = in.in.Eval(args.Args().At(0).Value()).Text()
		}
		r.macros = append(r.macros, macro{holder: holder, name: strings.Clone(name)})
	}
}

func recasting(method string) bool {
	return slices.ContainsFunc(recastingMethods, func(name string) bool { return strings.EqualFold(name, method) })
}
