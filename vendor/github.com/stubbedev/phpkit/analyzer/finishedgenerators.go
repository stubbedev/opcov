package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionIteratorCount = "iterator_count"
	functionIteratorApply = "iterator_apply"
	methodSend            = "send"
	methodThrow           = "throw"
)

var traversingFunctions = map[string]bool{functionIteratorToArray: true, functionIteratorCount: true, functionIteratorApply: true}

// rewound checks that a generator is still at its first yield where PHP rewinds it.
func (a *Analyzer) rewound(e ast.Expr, t types.Type, s *scope) {
	if a.generatorIs(advancedKey, e, t, s) {
		a.noteThrow(a.arena.Named(token.TextException, types.Exact), thrownTagged, e.Span())
	}
}

// traversedOn follows a yield from, which goes on with a generator that has been
// advanced but refuses one that has finished.
func (a *Analyzer) traversedOn(e ast.Expr, t types.Type, s *scope) {
	if a.generatorIs(finishedKey, e, t, s) {
		a.provenCaught(a.arena.Named(token.TextError, types.Exact), e.Span())
	}
	a.finished(e, t, s)
}

func (a *Analyzer) generatorIs(state string, e ast.Expr, t types.Type, s *scope) bool {
	key, ok := a.generatorKey(e, t)
	return ok && !a.peeking() && s.inState(state, key)
}

func (a *Analyzer) finished(e ast.Expr, t types.Type, s *scope) {
	a.advanced(e, t, s)
	a.generatorReached(finishedKey, e, t, s)
}

func (a *Analyzer) advanced(e ast.Expr, t types.Type, s *scope) {
	a.generatorReached(advancedKey, e, t, s)
}

func (a *Analyzer) generatorReached(state string, e ast.Expr, t types.Type, s *scope) {
	key, ok := a.generatorKey(e, t)
	if !ok || a.peeking() {
		return
	}
	class := s.pushAliasesOf(key)
	for _, alias := range class {
		s.enterState(state, alias.key)
	}
	s.popAliasClass(class)
}

// generatorKey names what holds a generator. A call may give another one each time.
func (a *Analyzer) generatorKey(e ast.Expr, t types.Type) (string, bool) {
	if !a.enabled.has(UncaughtError) || t.IsNil() || !a.anyOf(t, func(atom types.Type) bool {
		return atom.Kind() == types.KindNamed && strings.EqualFold(atom.Class(), token.TextGenerator)
	}) {
		return token.TextNone, false
	}
	key, ok := a.stateKey(e)
	return key, ok && !strings.Contains(key, token.TextLeftParen)
}

// traversedWhole follows a traversal that reads every item.
func (a *Analyzer) traversedWhole(e ast.Expr, t types.Type, s *scope) {
	a.rewound(e, t, s)
	a.finished(e, t, s)
}

func (a *Analyzer) generatorsPassed(d declared, args []argument, s *scope) {
	for i, arg := range args {
		if arg.unpack || i == firstArg && d.ok && d.kind == FunctionCall && traversingFunctions[d.member.Name()] && a.cb.Builtin(d.member.File()) {
			a.traversedWhole(arg.value, arg.typ, s)
		}
	}
}

func (a *Analyzer) generatorCalled(object ast.Expr, t types.Type, method string, s *scope) {
	switch {
	case strings.EqualFold(method, methodRewind):
		a.rewound(object, t, s)
	case strings.EqualFold(method, methodNext), strings.EqualFold(method, methodSend), strings.EqualFold(method, methodThrow):
		a.advanced(object, t, s)
	}
}
