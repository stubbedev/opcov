package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const (
	outsideJumps = -1

	wordExitPoint = "exit point"

	msgOverwrittenExit = "this %s is overwritten by a different one in the finally block"
	msgReturnChanged   = "$%s is returned by reference from %s, and the finally block changes it to %s, declared %s"
	msgOverwritingExit = "this %s overwrites the ones in the try and catch blocks"
)

type exitPoint struct {
	stmt   ast.Stmt
	target int
}

func (a *Analyzer) exitPoint(st ast.Stmt, target int, s *scope) {
	if target == outsideJumps && (st.Kind() != ast.KindExprStmt || ast.Narrow[ast.ExprStmt](st).Expr().Kind() != ast.KindThrow) {
		a.arrive(landing{exit: target}, s)
	}
	if a.flow.finallies > 0 {
		a.flow.leaving = append(a.flow.leaving, exitPoint{st, target})
	}
}

func (a *Analyzer) leaveJumps() {
	kept := a.flow.leaving[:0]
	for _, p := range a.flow.leaving {
		if p.target != len(a.exits) {
			kept = append(kept, p)
		}
	}
	a.flow.leaving = kept
}

func (a *Analyzer) overwrittenExits(from, finally int, always bool) {
	if a.quiet > 0 || !always || from == finally || finally == len(a.flow.leaving) {
		return
	}
	for i, p := range a.flow.leaving[from:] {
		message := msgOverwrittenExit
		if from+i >= finally {
			message = msgOverwritingExit
		}
		a.breach(OverwrittenExitPoint, p.stmt.Span(), message, a.exitWord(p.stmt))
	}
}

func (a *Analyzer) exitWord(st ast.Stmt) string {
	switch st.Kind() {
	case ast.KindReturn:
		return token.TextReturn
	case ast.KindBreak, ast.KindContinue:
		return jumpWord(st)
	case ast.KindExprStmt:
		if ast.Narrow[ast.ExprStmt](st).Expr().Kind() == ast.KindThrow {
			return token.TextThrow
		}
	}
	return wordExitPoint
}
