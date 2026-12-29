package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgYieldOutside = "yield is used outside of a function"
	msgHiddenReturn = "the returned value cannot be read: the declared return type %s has no Generator"
	msgYieldReturn  = "yield is used in a function that returns %s, not a Generator, an Iterator, a Traversable or an iterable"
	msgGenerator    = "%s declares the return type %s but returns a Generator"
	msgDelegation   = "the delegated generator expects to be sent %s, but %s is sent %s"
)

func (a *Analyzer) hiddenReturn(t types.Type, value ast.Expr) {
	if a.fn.returns.IsNil() || !a.enabled.has(HiddenGeneratorReturn) || !a.generator() || isNull(t) {
		return
	}
	if returns := a.declaredReturn(); !a.anyOf(returns, a.namesGenerator) {
		a.breach(HiddenGeneratorReturn, value.Span(), msgHiddenReturn, returns.Describe())
	}
}

func (a *Analyzer) generatorDeclaration() {
	if a.quiet > 0 || !a.enabled.has(InvalidReturnDeclaration) || a.fn.member == (codex.Member{}) || !a.generator() {
		return
	}
	documented := a.fn.member.DocType()
	if !documented.IsNil() && a.allOf(documented, isArray) && !a.allOf(a.declaredReturn(), isArray) {
		a.breach(InvalidReturnDeclaration, a.returnDeclarationSpan(a.fn.member), msgGenerator, a.declaredSubject(), documented)
	}
}

func (a *Analyzer) namesGenerator(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindTemplate:
		return !atom.Bound().IsNil() && a.anyOf(atom.Bound(), a.namesGenerator)
	case types.KindIntersection:
		for part := range atom.Elems() {
			if a.namesGenerator(part) {
				return true
			}
		}
		return false
	}
	return atom.Kind() == types.KindNamed && (strings.EqualFold(atom.Class(), token.TextGenerator) || a.unknownClass(atom))
}

func (a *Analyzer) yieldPlace(at ast.Span) {
	a.escapes(a.fn.exits, false)
	if !a.enabled.has(MisplacedYield) {
		return
	}
	if a.fn.subject == (subject{}) {
		a.breach(MisplacedYield, at, msgYieldOutside)
		return
	}
	if a.fn.returns.IsNil() {
		return
	}
	returns := a.declaredReturn()
	if isUnknown(returns) {
		return
	}
	if !a.anyOf(returns, a.mayBeGenerator) {
		a.breach(MisplacedYield, at, msgYieldReturn, returns.Describe())
	}
}

// mayBeGenerator tells whether a Generator is one of what a function says to return. PHP compiles
// no function that yields where nothing it returns is one.
func (a *Analyzer) mayBeGenerator(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindIterable, types.KindConditional, types.KindObjectShape:
		return true
	case types.KindObject:
		return a.cb.Version() >= token.PHP80 || a.fn.member.Native().IsNil()
	case types.KindNamed:
		return a.unknownClass(atom) || a.extendedByGenerator(atom.Class())
	}
	return isTemplate(atom) || atom.Kind() == types.KindIntersection || isUnknown(atom)
}

func (a *Analyzer) extendedByGenerator(class string) bool {
	k, ok := a.classNamed(token.TextGenerator)
	return ok && k.Extends(class)
}
