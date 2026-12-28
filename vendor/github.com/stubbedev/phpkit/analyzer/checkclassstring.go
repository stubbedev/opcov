package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

const (
	testedMemberArg = 1

	msgStringAsClass  = "the string %s names a class without being a class-string"
	msgLiteralAsClass = "%s names a class: compare with ::class instead of a string"
)

func plainText(t types.Type) bool {
	return t.Kind() == types.KindString || t.Kind() == types.KindStringLit
}

func (a *Analyzer) stringAsClass(t types.Type, at ast.Span) {
	if a.reports(codes(StringAsClass)) && !t.IsNil() && a.anyOf(t, plainText) {
		a.breach(StringAsClass, at, msgStringAsClass, t)
	}
}

func (a *Analyzer) literalAsClass(e ast.Expr, own, compared types.Type) {
	if e.Kind() != ast.KindLiteral || own.Kind() != types.KindStringLit || !a.reports(codes(StringAsClass)) || !a.anyOf(compared, isClassString) {
		return
	}
	if k, ok := a.classNamed(own.Literal()); ok && k.Name() == own.Literal() && a.accepts(compared, a.arena.ClassStringLit(k.Name())) != acceptsNone {
		a.breach(StringAsClass, e.Span(), msgLiteralAsClass, own)
	}
}

func (a *Analyzer) memberOfUnknownClass(source types.Type, method string, at ast.Span) {
	if a.infersFromValidParts() && a.enabled.has(MixedMethodCall) && !source.IsNil() && namesUnknownClass(source) {
		a.report(typed(MixedMethodCall, at, method, source))
	}
}

func namesUnknownClass(source types.Type) bool {
	for atom := range source.Atoms() {
		if atomNamesUnknownClass(atom) {
			return true
		}
	}
	return false
}

func atomNamesUnknownClass(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindObject, types.KindObjectShape:
		return true
	case types.KindClassString:
		of := atom.Of()
		return anyObject(of) || isTemplate(of) && anyObject(of.Bound())
	case types.KindTemplate:
		return anyObject(atom.Bound()) || namesUnknownClass(atom.Bound())
	case types.KindIntersection:
		unknown := false
		for part := range atom.Elems() {
			if part.Kind() == types.KindNamed {
				return false
			}
			unknown = unknown || namesUnknownClass(part)
		}
		return unknown
	}
	return false
}

func (a *Analyzer) checksMethodExists(class ast.Expr, method string) bool {
	if class.Kind() == ast.KindName || !a.reports(codes(StringAsClass)) {
		return false
	}
	checked := false
	ast.Walk(a.fn.body, func(n ast.Node) bool {
		if call, ok := ast.As[ast.Call](n); ok && !checked {
			checked = a.methodExistsOn(call, class.Span().Text(a.src.Text), method)
		}
		return !checked
	})
	return checked
}

func (a *Analyzer) methodExistsOn(call ast.Call, class, method string) bool {
	fetch, direct := ast.As[ast.ConstFetch](call.Callee())
	args := call.Args().Args()
	if !direct || args.Len() <= testedMemberArg || args.At(0).Value().Span().Text(a.src.Text) != class {
		return false
	}
	tested, literal := ast.As[ast.Literal](args.At(testedMemberArg).Value())
	fn, _, found := a.function(fetch.Name())
	return literal && found && fn.Name() == functionMethodExists && strings.EqualFold(codex.LiteralType(a.arena, tested, a.src.Text).Literal(), method)
}
