package analyzer

import "github.com/stubbedev/phpkit/types"

// overfedCallback reports a builtin that is passed to another as a callback
// and called with more arguments than it takes: PHP throws for builtins, while
// functions written in PHP ignore the rest.
func (a *Analyzer) overfedCallback(c callee, passed Issue) {
	if !a.reports(codes(TooManyArguments)) || !a.builtin(c) {
		return
	}
	given := 0
	for want := range passed.types[0].Atoms() {
		given = max(given, sentTo(want))
	}
	for atom := range passed.types[1].Atoms() {
		called, ok := a.knownCallee(atom)
		if !ok || !a.cb.Builtin(called.member.File()) {
			continue
		}
		origin := called.origin()
		if n := arityOf(callee{subject: subject{class: origin.Class, name: origin.Function}, params: a.calleeParams(called)}, given, passed.Span); n.given > n.allowed {
			a.checkArity(n)
		}
	}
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
