package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// thrownCaptures is what a closure may leave in the variables that it captures by reference
// where it ends by throwing.
type thrownCaptures struct {
	closure ast.Span
	// caller is the variable that alone runs the closure, if that is known.
	caller string
	atOnce bool
	// caught tells that a call that may run it is within a try of the body that made it.
	caught bool
	left   []written
}

// throwing notes what the body has written to the variables where it may throw. One that it has
// not written to holds what the function that made it knows of it.
func (t *thrownCaptures) throwing(a *Analyzer, s *scope) {
	if s.exited {
		return
	}
	for i := range t.left {
		held, ok := s.get(t.left[i].variable)
		if !ok || held.bound == boundByCapture {
			continue
		}
		value := held.each(a.orMixed)
		if t.left[i].typ.IsNil() {
			t.left[i].valued = value
		} else {
			t.left[i].valued = t.left[i].with(value, a.unionOf)
		}
	}
}

func (t *thrownCaptures) begin(c ast.Closure, refs []written) {
	t.closure, t.left = c.Span(), t.left[:0]
	for _, ref := range refs {
		t.left = append(t.left, written{variable: ref.variable})
	}
}

// capturesThrown keeps what a closure may leave by throwing for the calls that may run it.
func (a *Analyzer) capturesThrown(c ast.Closure, t *thrownCaptures) {
	a.flow.leftThrown = slices.DeleteFunc(a.flow.leftThrown, func(held *thrownCaptures) bool { return held.closure == t.closure })
	if !slices.ContainsFunc(t.left, func(w written) bool { return !w.typ.IsNil() }) {
		return
	}
	if a.justCalled(c) {
		t.caller = siteAt(a.fn.closures, c.Span()).name
	}
	a.flow.leftThrown = append(a.flow.leftThrown, t)
}

// leftByThrowing gives the state that an expression leaves where it throws, which is the one given
// unless the expression may run a closure that throws.
func (a *Analyzer) leftByThrowing(e ast.Expr, s *scope) *scope {
	if len(a.flow.leftThrown) == 0 || !a.catching() && a.fn.thrown == nil {
		return s
	}
	left := s
	for _, t := range a.flow.leftThrown {
		if !a.mayRun(e, t) {
			continue
		}
		if left == s {
			left = a.clone(s)
		}
		a.leaveThrown(t, left)
		t.caught = t.caught || a.catching()
	}
	return left
}

func (a *Analyzer) leaveThrown(t *thrownCaptures, s *scope) {
	for _, w := range t.left {
		if held, ok := s.get(w.variable); ok && !w.typ.IsNil() {
			s.renew(w.variable, held.with(w.valued, a.unionOf))
		}
	}
}

func (a *Analyzer) mayRun(e ast.Expr, t *thrownCaptures) bool {
	call, isCall := ast.As[ast.Call](e)
	switch {
	case !isCall && e.Kind() != ast.KindMethodCall && e.Kind() != ast.KindStaticCall && e.Kind() != ast.KindNew:
		return false
	case e.Span().Covers(t.closure):
		return true
	case t.atOnce:
		return false
	case !isCall:
		return t.caller == token.TextNone
	}
	if v, ok := ast.As[ast.Variable](call.Callee()); ok && t.caller != token.TextNone {
		return ast.VariableName(a.src.Text, v) == t.caller
	}
	return t.caller == token.TextNone && !a.callsNothingGiven(call)
}

// callsNothingGiven tells whether a call is one of a builtin function that takes no callable.
func (a *Analyzer) callsNothingGiven(c ast.Call) bool {
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		return false
	}
	fn, _, ok := a.function(fetch.Name())
	return ok && a.cb.Builtin(fn.File()) && !slices.ContainsFunc(a.memberParams(fn), func(p parameter) bool { return a.anyOf(p.typ, isCallable) })
}

// thrownWithin leaves what the closures that are passed may leave by throwing where the
// callee may catch that and return. Only the proof rules ask for it, as nothing tells whether
// the callee did.
func (a *Analyzer) thrownWithin(d declared, args []argument, s *scope) {
	if a.strict&StrictAliases == 0 || len(a.flow.leftThrown) == 0 || !d.ok || a.cb.Builtin(d.member.File()) || d.member.Body(a).Flags()&codex.Catches == 0 {
		return
	}
	for _, t := range a.flow.leftThrown {
		if slices.ContainsFunc(args, func(arg argument) bool {
			return arg.span.Covers(t.closure) || !t.atOnce && t.caller == token.TextNone && a.anyOf(arg.typ, isClosure)
		}) {
			a.leaveThrown(t, s)
		}
	}
}

// startsWithThrown tells whether a captured variable may hold what an earlier run of the closure
// left there by throwing.
func (a *Analyzer) startsWithThrown(site *closureSite, capture int, held types.Type) bool {
	return slices.ContainsFunc(a.flow.leftThrown, func(t *thrownCaptures) bool {
		return t.caught && t.closure == site.span && slices.ContainsFunc(t.left, func(w written) bool {
			return w.variable == site.captures[capture].variable && !w.typ.IsNil() && !held.IsNil() && a.check.Contains(held, w.typ)
		})
	})
}
