package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const endingCalls = 4

// outcome tells whether an expression lets control go on after it.
type outcome uint8

const (
	goesOn outcome = iota
	// endsByTag is of a call that only a tag says never returns.
	endsByTag
	endsHere
)

// endingOf tells how a value ends its path. Where the proof rules ask what a tag rests on, a
// tag alone does not end it: PHP goes on when the call returns after all.
func (a *Analyzer) endingOf(e ast.Expr, v valued, s *scope) outcome {
	switch {
	case v.typ.Kind() != types.KindNever || !ends(e):
		return goesOn
	case !a.doubtsTags(), v.native.Kind() == types.KindNever, e.Kind() == ast.KindThrow, e.Kind() == ast.KindExit, a.neverGivesBack(e, s):
		return endsHere
	}
	return endsByTag
}

func (a *Analyzer) endArm(e ast.Expr, v valued, s *scope) {
	switch a.endingOf(e, v, s) {
	case endsHere:
		s.exited = true
	case endsByTag:
		a.leaveDocumented(s, false)
	}
}

func (a *Analyzer) neverGivesBack(call ast.Expr, s *scope) bool {
	var few [fewTargets]declared
	targets, ok := a.madeByCall(call, s, few[:0])
	return ok && a.neverReturn(call, a.src.Text, targets, endingCalls)
}

// neverReturn tells whether the bodies that a call can run show that it never returns.
func (a *Analyzer) neverReturn(call ast.Expr, src string, targets []declared, calls int) bool {
	if calls == 0 || len(targets) == 0 {
		return false
	}
	static, ok := ast.As[ast.StaticCall](call)
	named := ok && !namesLateClass(static, src)
	for _, d := range targets {
		if d.kind != FunctionCall && !named && !runsExactly(d) {
			return false
		}
		if d.member.Native().Kind() == types.KindNever || a.cb.Builtin(d.member.File()) {
			continue
		}
		site, found := a.siteOf(d)
		if !found || mayGiveBack(site.body) || !a.endsWithin(site, ast.Narrow[ast.Block](site.body).Stmts(), calls-1) {
			return false
		}
	}
	return true
}

// mayGiveBack tells whether code returns, or jumps to where it may go on.
func mayGiveBack(body ast.Node) bool {
	found := false
	ast.Walk(body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
			return false
		case ast.KindReturn, ast.KindGoto, ast.KindYield, ast.KindYieldFrom:
			found = true
		}
		return !found && !isDeclaration(n)
	})
	return found
}

func (a *Analyzer) endsWithin(site bodySite, stmts ast.Nodes[ast.Stmt], calls int) bool {
	for _, st := range stmts.All() {
		if a.stmtEnds(site, st, calls) {
			return true
		}
	}
	return false
}

func (a *Analyzer) stmtEnds(site bodySite, st ast.Stmt, calls int) bool {
	if st.IsNil() {
		return false
	}
	switch st.Kind() {
	case ast.KindExprStmt:
		return a.exprEnds(site, ast.Narrow[ast.ExprStmt](st).Expr(), calls)
	case ast.KindBlock:
		return a.endsWithin(site, ast.Narrow[ast.Block](st).Stmts(), calls)
	case ast.KindIf:
		i := ast.Narrow[ast.If](st)
		for _, elseIf := range i.ElseIfs().All() {
			if !a.stmtEnds(site, elseIf.Body(), calls) {
				return false
			}
		}
		return a.stmtEnds(site, i.Then(), calls) && a.stmtEnds(site, i.Else(), calls)
	case ast.KindTry:
		t := ast.Narrow[ast.Try](st)
		if !t.Finally().IsNil() && a.endsWithin(site, t.Finally().Stmts(), calls) {
			return true
		}
		for _, c := range t.Catches().All() {
			if !a.endsWithin(site, c.Body().Stmts(), calls) {
				return false
			}
		}
		return a.endsWithin(site, t.Body().Stmts(), calls)
	}
	return false
}

func (a *Analyzer) exprEnds(site bodySite, e ast.Expr, calls int) bool {
	switch e.Kind() {
	case ast.KindThrow, ast.KindExit:
		return true
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		var few [fewTargets]declared
		targets, ok := a.siteTargets(site, e.Node(), few[:0])
		return ok && a.neverReturn(e, site.src.Text, targets, calls)
	}
	return false
}

// namesLateClass tells whether a static call is on the class that the code runs for.
func namesLateClass(c ast.StaticCall, src string) bool {
	fetch, ok := ast.As[ast.ConstFetch](c.Class())
	return ok && strings.EqualFold(fetch.Name().Span().Text(src), token.TextStatic)
}
