package index

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
)

const (
	mergeCastsMethod = "mergeCasts"
	withCastsMethod  = "withCasts"
	macroMethod      = "macro"
	mixinMethod      = "mixin"
	unread           = ""
)

var (
	recastingMethods = []string{mergeCastsMethod, withCastsMethod}
	replacementWords = append([]string{macroMethod, mixinMethod}, recastingMethods...)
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
		r.casts = r.casts || slices.ContainsFunc(written(n), func(target ast.Expr) bool { return holdsCasts(target, src) })
		return true
	})
}

func (r *replacements) call(in *bodyReader, holder, method string, args ast.ArgList) {
	switch {
	case recasting(method):
		r.casts = true
	case strings.EqualFold(method, mixinMethod):
		r.macros = append(r.macros, macro{holder: holder, name: unread})
	case strings.EqualFold(method, macroMethod):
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

func written(n ast.Node) []ast.Expr {
	switch n.Kind() {
	case ast.KindAssign:
		assign := ast.Narrow[ast.Assign](n)
		if assign.ByRef() {
			return []ast.Expr{assign.Target(), assign.Value()}
		}
		return []ast.Expr{assign.Target()}
	case ast.KindUnset:
		vars := ast.Narrow[ast.Unset](n).Vars()
		removed := make([]ast.Expr, 0, vars.Len())
		for _, target := range vars.All() {
			removed = append(removed, target)
		}
		return removed
	case ast.KindForeach:
		loop := ast.Narrow[ast.Foreach](n)
		if loop.ByRef() {
			return []ast.Expr{loop.Key(), loop.Value(), loop.Subject()}
		}
		return []ast.Expr{loop.Key(), loop.Value()}
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			return []ast.Expr{item.Value()}
		}
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
		args := ast.ArgsOf(n).Args()
		passed := make([]ast.Expr, 0, args.Len())
		for _, arg := range args.All() {
			passed = append(passed, arg.Value())
		}
		return passed
	}
	return nil
}

func holdsCasts(e ast.Expr, src string) bool {
	if e.IsNil() {
		return false
	}
	switch e.Kind() {
	case ast.KindArrayDimFetch:
		return holdsCasts(ast.Narrow[ast.ArrayDimFetch](e).Array(), src)
	case ast.KindPropertyFetch:
		return ast.Narrow[ast.PropertyFetch](e).Name().Span().Text(src) == CastsProperty
	case ast.KindArray:
		return anyHoldsCasts(ast.Narrow[ast.Array](e).Items(), src)
	case ast.KindList:
		return anyHoldsCasts(ast.Narrow[ast.List](e).Items(), src)
	}
	return false
}

func anyHoldsCasts(items ast.Nodes[ast.ArrayItem], src string) bool {
	for _, item := range items.All() {
		if !item.IsNil() && holdsCasts(item.Value(), src) {
			return true
		}
	}
	return false
}
