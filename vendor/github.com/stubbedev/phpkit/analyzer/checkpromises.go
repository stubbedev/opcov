package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgUnprovenAssertion = "nothing shows that %s is %s where %s returns, as @phpstan-%s of %s says: it is %s"
	msgImpliedAssertion  = "nothing shows that %s is %s where %s returns, as @phpstan-%s of %s says without an = before the type: it is %s"
	msgImpliedDenial     = "nothing shows that %s is not %s where %s returns, as @phpstan-%s of %s says without an = before the type: it is %s"
	msgUnprovenDenial    = "nothing shows that %s is not %s where %s returns, as @phpstan-%s of %s says: it is %s"
)

// promise is an assertion that a body has to show, its own or one of a method that it overrides,
// with the parameter under the name that it has here.
type promise struct {
	path    assertedPath
	typ     types.Type
	kind    codex.AssertKind
	negated bool
	byRef   bool
	implied bool
	by      subject
}

// otherwise gives what an assertion about one result says of the other one, where it applies to
// that.
func (p promise) otherwise() promise {
	p.negated, p.implied = !p.negated, true
	if p.kind == codex.AssertsIfTrue {
		p.kind = codex.AssertsIfFalse
	} else {
		p.kind = codex.AssertsIfTrue
	}
	return p
}

// written gives the kind that the tag of the assertion has.
func (p promise) written() codex.AssertKind {
	if p.implied {
		return p.otherwise().kind
	}
	return p.kind
}

// promises gives what the assertions of a method or a function, and of those a method overrides,
// say of its arguments once it returned.
func (a *Analyzer) methodPromises(look codex.Lookup, by subject) []promise {
	m := look.Member()
	found := a.promises(m, by, func(t types.Type) types.Type { return look.InClass(a.arena, t) })
	if !a.enabled.has(UnprovenAssertion) || constructor(m) {
		return found
	}
	for above := range look.Overridden() {
		found = a.promised(found, m, above.Member(), subject{class: above.Declaring().Name(), name: above.Name()}, func(t types.Type) types.Type { return above.InClass(a.arena, t) })
	}
	return slices.DeleteFunc(found, func(p promise) bool { return p.implied && a.overriddenByDenied(p, look) })
}

func (a *Analyzer) promises(m codex.Member, by subject, declared func(types.Type) types.Type) []promise {
	if !a.enabled.has(UnprovenAssertion) {
		return nil
	}
	return a.promised(nil, m, m, by, declared)
}

func (a *Analyzer) promised(found []promise, m, promising codex.Member, by subject, declared func(types.Type) types.Type) []promise {
	for assertion := range promising.Assertions() {
		p := promise{path: pathAsserted(assertion), typ: a.expand(declared(assertion.Type())), kind: assertion.Kind(), negated: assertion.Negated(), by: by}
		if p.path.target != token.TextThis {
			at, ok := paramPosition(promising, p.path.target)
			if !ok || at >= m.NumParams() {
				continue
			}
			p.path.target, p.byRef = m.Param(at).Name(), m.Param(at).Flags()&symbols.ByRef != 0
		}
		if a.unresolvableType(p.typ) {
			continue
		}
		found = append(found, p)
		if other := p.otherwise(); p.kind != codex.Asserts {
			if _, applies := a.applying(promising, assertion, other.kind); applies {
				found = append(found, other)
			}
		}
	}
	return found
}

// overriddenByDenied tells whether an assertion denies classes for $this that each have a method
// of their own in place of the one whose body is read, so that a call on them never runs it.
func (a *Analyzer) overriddenByDenied(p promise, look codex.Lookup) bool {
	return p.negated && p.path == assertedPath{target: token.TextThis} && a.allOf(p.typ, func(atom types.Type) bool {
		if atom.Kind() != types.KindNamed {
			return false
		}
		k, ok := a.classNamed(atom.Class())
		if !ok || !k.Extends(look.Declaring().Name()) {
			return false
		}
		own, ok := k.Method(look.Name())
		return ok && own.Member() != look.Member()
	})
}

// provenPromises reports the assertions that nothing shows where the body returns a value, or
// none.
func (a *Analyzer) provenPromises(value ast.Expr, t types.Type, at ast.Span, s *scope) {
	if len(a.fn.promises) == 0 || a.inClosure() || s.dead > 0 || !a.reports(codes(UnprovenAssertion)) {
		return
	}
	for _, p := range a.fn.promises {
		if p.kind == codex.Asserts {
			a.provenPromise(p, at, s)
			continue
		}
		truthy := p.kind == codex.AssertsIfTrue
		if never := types.Truthiness(t); truthy && never == types.AlwaysFalsy || !truthy && never == types.AlwaysTruthy {
			continue
		}
		left := a.clone(s)
		if !value.IsNil() {
			a.quiet++
			a.narrow(value, left, truthy)
			a.quiet--
		}
		if !left.exited && !a.contradicted(p, value, truthy, s) {
			a.provenPromise(p, at, left)
		}
		a.release(left)
	}
}

// contradicted tells whether a body returns the other result for each value that an implied
// assertion denies.
func (a *Analyzer) contradicted(p promise, value ast.Expr, truthy bool, s *scope) bool {
	if !p.implied || !p.negated || value.IsNil() {
		return false
	}
	held, passed := a.promisedHeld(p, s)
	if !passed {
		return false
	}
	denied := a.clone(s)
	defer a.release(denied)
	a.assumePromised(p, a.narrowTo(held, p.typ), denied)
	other := types.AlwaysTruthy
	if truthy {
		other = types.AlwaysFalsy
	}
	return types.Truthiness(a.quietly(value, denied).typ) == other
}

func (a *Analyzer) assumePromised(p promise, t types.Type, s *scope) {
	if p.path.member != token.TextNone {
		s.narrowPath(a.memberKey(p.path.target, p.path.access()), documented(t))
	} else if i := s.find(p.path.target); i >= 0 {
		s.learn(i, documented(t))
	}
}

func (a *Analyzer) provenPromise(p promise, at ast.Span, s *scope) {
	held, passed := a.promisedHeld(p, s)
	if passed && !a.generator() && a.keepsPromise(p, held, s) {
		return
	}
	message := msgUnprovenAssertion
	switch {
	case p.implied && p.negated:
		message = msgImpliedDenial
	case p.implied:
		message = msgImpliedAssertion
	case p.negated:
		message = msgUnprovenDenial
	}
	a.breach(UnprovenAssertion, at, message, p.path, p.typ, a.fn.subject, conditionalAssertTags[p.written()], p.by, held)
}

func (a *Analyzer) keepsPromise(p promise, held types.Type, s *scope) bool {
	switch {
	case held.Kind() == types.KindNever:
		return true
	case p.negated:
		return a.check.Disjoint(p.typ, held)
	case a.anyOf(p.typ, isConditional):
		return a.returnsInEveryCase(p.typ, held, s)
	}
	return !isUnknown(held) && a.check.Contains(p.typ, held)
}

// promisedHeld gives what is held at the place that a promise names, and whether that is still
// what the caller passed.
func (a *Analyzer) promisedHeld(p promise, s *scope) (types.Type, bool) {
	on, ok := s.get(p.path.target)
	passed := ok && (p.byRef || p.path.target == token.TextThis || on.bound.passed() || !a.writesVariable(a.fn.body.Node(), p.path.target))
	if p.path.member == token.TextNone {
		return a.orMixed(on.typ), passed
	}
	x := p.path.access()
	if held, known := s.get(a.memberKey(p.path.target, x)); known && !held.typ.IsNil() {
		return held.typ, passed
	}
	member, _ := a.assertedMember(a.orMixed(on.typ), x)
	held := a.orMixed(a.expand(member))
	if !p.path.call {
		return held, passed
	}
	if read, ok := a.plainReadOf(a.methodDeclared(MethodCall, a.orMixed(on.typ), p.path.member, a.fn.body.Span())); ok {
		held = a.plainlyHeldAt(p.path.target, read, held, s)
	}
	return held, passed
}
