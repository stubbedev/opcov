package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"
)

const msgCallbackTakesReference = "argument %s of %s takes parameter #%d by reference, but may be called with a value"

// overfedCallback reports a builtin that is passed to a function as a callback
// and called with more arguments than it takes: PHP throws for builtins, while
// functions written in PHP ignore the rest.
func (a *Analyzer) overfedCallback(c callee, passed Issue) {
	if a.reports(codes(TooManyArguments)) && (a.builtin(c) || a.infersAsPsalm() || a.enabled.has(UncaughtError)) {
		a.overfeeding(passed.types[0], passed.types[1], passed.Span)
	}
}

func (a *Analyzer) overfeeding(wanted, given types.Type, at ast.Span) {
	if a.allOf(wanted, isArray) && a.allOf(given, isArray) {
		_, item := a.keyValue(wanted)
		if _, callbacks := a.keyValue(given); a.anyOf(item, types.Type.HasSignature) {
			a.overfeeding(item, callbacks, at)
		}
		return
	}
	for atom := range given.Atoms() {
		if n, ok := a.sentArity(wanted, atom, at); ok && n.given > n.allowed {
			a.checkArity(n)
		}
	}
}

func (a *Analyzer) referencingCallback(c callee, passed Issue) {
	if !a.enabled.has(CallbackTakesReference) || !a.callsBackWithValues(c) {
		return
	}
	for callback := range passed.types[1].Atoms() {
		if callback.Kind() == types.KindNamed && a.anyOf(passed.types[0], func(wanted types.Type) bool {
			return wanted.Kind() == types.KindNamed && a.check.Contains(wanted, callback)
		}) {
			continue
		}
		for wanted := range passed.types[0].Atoms() {
			if position := a.takenByReference(wanted, callback); position > 0 {
				a.breach(CallbackTakesReference, passed.Span, msgCallbackTakesReference, passed.parameter(), passed.subject, position)
				return
			}
		}
	}
}

func (a *Analyzer) takenByReference(wanted, callback types.Type) (position int) {
	callback, known := a.knownSignature(callback)
	if !known {
		return 0
	}
	for i := range min(sentTo(wanted), callback.Len()) {
		if callback.At(i).ByRef() && !wanted.At(i).ByRef() {
			return i + 1
		}
	}
	return 0
}

func (a *Analyzer) callsBackWithValues(c callee) bool {
	switch {
	case a.builtin(c):
		return c.member.Name() != functionArrayWalk && c.member.Name() != functionArrayWalkRecursive
	case c.class == (codex.Class{}) || c.member.Flags()&symbols.Static != 0 || constructor(c.member):
		return false
	}
	return !runsExactly(declared{member: c.member, class: c.class})
}

func (a *Analyzer) sentArity(wanted, callback types.Type, at ast.Span) (arity, bool) {
	called, ok := a.knownCallee(callback)
	if !ok || !a.cb.Builtin(called.member.File()) {
		return arity{}, false
	}
	given := 0
	for want := range wanted.Atoms() {
		given = max(given, sentTo(want))
	}
	origin := called.origin()
	return arityOf(callee{subject: subject{class: origin.Class, name: origin.Function}, params: a.calleeParams(called)}, given, at), true
}

func (a *Analyzer) fitsCallback(wanted, callback types.Type) bool {
	if n, ok := a.sentArity(wanted, callback, ast.Span{}); ok && n.given > n.allowed {
		return false
	}
	if a.check.Contains(wanted, callback) {
		return true
	}
	called, ok := a.invokedCallee(callback)
	return ok && a.check.Contains(wanted, a.calleeCallable(called, types.CallableSpec{}))
}

func sentTo(callback types.Type) int {
	if callback.Kind() != types.KindCallable || !callback.HasSignature() {
		return 0
	}
	n := 0
	for i := range callback.Len() {
		if p := callback.At(i); !p.Optional() && !p.Variadic() {
			n++
		}
	}
	return n
}
