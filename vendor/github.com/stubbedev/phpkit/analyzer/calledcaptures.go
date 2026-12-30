package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
)

// calledCaptures are the variables that a closure called where it is written captures by
// reference and that the arguments of the call write. The code of the closure is read before
// those, but runs behind them.
type calledCaptures struct{ before, behind []madeCapture }

// capturesOfCall lets the captures hold what the arguments leave in them, for the closure to be
// read with.
func (a *Analyzer) capturesOfCall(c ast.Call, s *scope) (captures calledCaptures) {
	closure, ok := ast.As[ast.Closure](c.Callee())
	if !ok || c.Args().Args().Len() == 0 || !capturesByReference(closure) {
		return captures
	}
	var given laterWrites
	for _, arg := range c.Args().Args().All() {
		a.gatherWrites(arg.Value().Node(), &given)
	}
	for _, use := range closure.Uses().All() {
		name := ast.VariableName(a.src.Text, use.Var())
		if use.ByRef() && (given.open || slices.Contains(given.written, name) || slices.Contains(given.passed, name)) {
			captures.before = append(captures.before, heldNow(name, s))
		}
	}
	if len(captures.before) == 0 {
		return captures
	}
	behind := a.clone(s)
	a.quiet++
	a.args(c.Args(), behind)
	a.quiet--
	captures.behind = captures.in(behind)
	a.release(behind)
	a.holdAgain(captures.behind, s)
	return captures
}

// closureRead lets the captures hold what they held before the call, for the arguments to be
// read with.
func (a *Analyzer) closureRead(captures *calledCaptures, s *scope) {
	captures.behind = captures.in(s)
	a.holdAgain(captures.before, s)
}

func (c calledCaptures) in(s *scope) []madeCapture {
	now := make([]madeCapture, len(c.before))
	for i, capture := range c.before {
		now[i] = heldNow(capture.name, s)
	}
	return now
}

func capturesByReference(c ast.Closure) bool {
	for _, use := range c.Uses().All() {
		if use.ByRef() {
			return true
		}
	}
	return false
}

func heldNow(name string, s *scope) madeCapture {
	v, held := s.get(name)
	v.name = name
	return madeCapture{variable: v, held: held}
}

func (a *Analyzer) holdAgain(captures []madeCapture, s *scope) {
	for _, capture := range captures {
		if !capture.held {
			a.unsetName(capture.name, s)
			continue
		}
		s.set(capture.name, capture.valued)
		if capture.maybe {
			s.possibly(capture.name)
		}
	}
}
