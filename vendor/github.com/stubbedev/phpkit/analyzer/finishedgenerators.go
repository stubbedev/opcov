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

func (a *Analyzer) rewound(e ast.Expr, t types.Type, s *scope) {
	if a.generatorHandled(e, t, rewinds, s) {
		a.noteThrow(a.arena.Named(token.TextException, types.Exact), thrownTagged, e.Span())
	}
}

func (a *Analyzer) traversedOn(e ast.Expr, t types.Type, s *scope) {
	if a.generatorHandled(e, t, delegates|advances|finishes, s) {
		a.provenCaught(a.arena.Named(token.TextError, types.Exact), e.Span())
	}
}

func (a *Analyzer) generatorHandled(e ast.Expr, t types.Type, does handling, s *scope) (past bool) {
	if !a.followsValues() || a.peeking() {
		return false
	}
	key, ok := a.valueHolder(e)
	if !ok {
		return false
	}
	can, depth := a.handleable(t)
	if depth > 0 || can&does == 0 {
		return false
	}
	past = s.met(key, does) != 0
	a.handleValue(key, does.of(can), s)
	return past
}

func (a *Analyzer) finished(e ast.Expr, t types.Type, s *scope) {
	a.generatorHandled(e, t, advances|finishes, s)
}

func (a *Analyzer) traversedWhole(e ast.Expr, t types.Type, s *scope) {
	a.rewound(e, t, s)
	a.finished(e, t, s)
}

func (a *Analyzer) generatorCalled(object ast.Expr, t types.Type, method string, s *scope) {
	if !strings.EqualFold(method, methodGetReturn) {
		a.generatorRan(object, t, s)
	}
	switch {
	case strings.EqualFold(method, methodRewind):
		a.rewound(object, t, s)
	case strings.EqualFold(method, methodNext), strings.EqualFold(method, methodSend), strings.EqualFold(method, methodThrow):
		a.generatorHandled(object, t, advances, s)
	}
}
