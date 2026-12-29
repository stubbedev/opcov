package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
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
	if a.infersAsPsalm() && a.enabled.has(MixedMethodCall) && !source.IsNil() && namesUnknownClass(source) {
		a.report(typed(MixedMethodCall, at, method, source))
	}
}

// memberOfAnyObject reports a static member of what may be any object, or the class of any, in
// which nothing promises it. Psalm says so of every method, by memberOfUnknownClass.
func (a *Analyzer) memberOfAnyObject(kind accessKind, source types.Type, name string, at ast.Span) {
	if a.infersAsPsalm() || source.IsNil() || !a.allOf(source, namesAnyObject) || !a.readsMissingProperty() {
		return
	}
	if source.Kind() != types.KindClassString && a.strict&StrictMaybes == 0 {
		return
	}
	class := source
	if class.Kind() == types.KindClassString {
		class = class.Of()
	}
	owner := token.TextObject
	if isTemplate(class) {
		owner = class.Name()
	}
	a.report(member(accessCodesOf[kind].missing, at, owner, name))
}

// namesAnyObject tells of an object and of the name of a class that nothing but that is known
// of. A plain class-string is taken for the class it is meant to be.
func namesAnyObject(atom types.Type) bool {
	if atom.Kind() == types.KindClassString {
		atom = atom.Of()
	}
	if !atom.IsNil() && isTemplate(atom) {
		atom = atom.Bound()
	}
	return !atom.IsNil() && plainObject(atom)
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
	if a.fn.found.tested == nil {
		a.fn.found.tested = a.methodsTested(a.fn.body)
	}
	return a.fn.found.tested[testedMethod{class: class.Span().Text(a.src.Text), folded: strings.ToLower(method)}]
}

// testedMethod is a method that a body asks method_exists() about, with the class as it is written.
type testedMethod struct {
	class, folded string
}

func (a *Analyzer) methodsTested(body ast.Block) map[testedMethod]bool {
	a.searches(body.Node())
	tested := map[testedMethod]bool{}
	ast.Walk(body, func(n ast.Node) bool {
		if call, ok := ast.As[ast.Call](n); ok {
			if m, ok := a.methodTested(call); ok {
				tested[m] = true
			}
		}
		return true
	})
	return tested
}

func (a *Analyzer) methodTested(call ast.Call) (testedMethod, bool) {
	fetch, direct := ast.As[ast.ConstFetch](call.Callee())
	args := call.Args().Args()
	if !direct || args.Len() <= testedMemberArg {
		return testedMethod{}, false
	}
	method, literal := ast.As[ast.Literal](args.At(testedMemberArg).Value())
	if fn, _, found := a.function(fetch.Name()); !literal || !found || fn.Name() != functionMethodExists {
		return testedMethod{}, false
	}
	return testedMethod{class: args.At(0).Value().Span().Text(a.src.Text), folded: strings.ToLower(codex.LiteralType(a.arena, method, a.src.Text).Literal())}, true
}
