package analysis

import (
	"slices"

	"github.com/stubbedev/phpkit/token"
)

type deadCodeFinder struct {
	lines lineSet
}

func findDeadLines(nodes []*node) lineSet {
	f := &deadCodeFinder{lines: lineSet{}}
	walkTree(nodes, f.enter, func(*node) {})
	return f.lines
}

func (f *deadCodeFinder) enter(n *node) {
	if n.is(kindFunction, kindIf, kindElse, kindElseIf, kindWhile, kindDo, kindFor, kindForeach, kindCase,
		kindCatch, kindFinally, kindTryCatch, kindClosure, kindClassMethod, kindNamespace, kindDeclare) {
		f.markStatementsAfterTerminator(n.stmts)
	}
	switch {
	case n.kind == kindIf:
		f.handleIf(n)
	case n.is(kindElseIf, kindWhile) && isLiteral(n.cond, token.TextFalse):
		f.markBlock(n.stmts, n)
	case n.kind == kindFor && len(n.conds) > 0 && isLiteral(n.conds[len(n.conds)-1], token.TextFalse):
		f.markBlock(n.stmts, n)
	case n.kind == kindTernary:
		f.handleTernary(n)
	}
}

func isLiteral(n *node, name string) bool {
	return n != nil && n.kind == kindConstFetch && n.name == name
}

func (f *deadCodeFinder) handleIf(n *node) {
	if isLiteral(n.cond, token.TextFalse) {
		f.markBlock(n.stmts, n)
		return
	}
	if !isLiteral(n.cond, token.TextTrue) {
		return
	}
	lastLive := n.cond.end.line
	if len(n.stmts) > 0 {
		lastLive = n.stmts[len(n.stmts)-1].end.line
	}
	for _, elseIf := range n.branches {
		if containsLabel(elseIf.stmts) {
			lastLive = max(lastLive, elseIf.end.line)
			continue
		}
		f.markRange(max(elseIf.start.line, lastLive+1), elseIf.end.line)
	}
	if n.otherwise != nil && !containsLabel(n.otherwise.stmts) {
		f.markRange(max(n.otherwise.start.line, lastLive+1), n.otherwise.end.line)
	}
}

func (f *deadCodeFinder) handleTernary(n *node) {
	if n.start.line == n.end.line {
		return
	}
	if isLiteral(n.cond, token.TextTrue) {
		lastLive := n.cond.end.line
		if n.then != nil {
			lastLive = n.then.end.line
		}
		f.markRange(max(n.otherwise.start.line, lastLive+1), n.otherwise.end.line)
		return
	}
	if isLiteral(n.cond, token.TextFalse) && n.then != nil {
		f.markRange(max(n.then.start.line, n.cond.end.line+1), min(n.then.end.line, n.otherwise.start.line-1))
	}
}

func (f *deadCodeFinder) markStatementsAfterTerminator(stmts []*node) {
	terminated := false
	lastLive := 0
	for _, stmt := range stmts {
		if !terminated {
			if isTerminator(stmt) {
				terminated = true
				lastLive = stmt.end.line
			}
			continue
		}
		if containsLabel([]*node{stmt}) {
			terminated = false
			continue
		}
		if stmt.kind != kindNop {
			f.markRange(max(stmt.start.line, lastLive+1), stmt.end.line)
		}
	}
}

func (f *deadCodeFinder) markBlock(stmts []*node, wrapper *node) {
	if containsLabel(stmts) {
		return
	}
	for _, stmt := range stmts {
		if stmt.kind == kindNop {
			continue
		}
		for line := max(1, stmt.start.line); line <= stmt.end.line; line++ {
			if line != wrapper.start.line && line != wrapper.end.line {
				f.lines.add(line)
			}
		}
	}
}

func (f *deadCodeFinder) markRange(start, end int) {
	f.lines.addRange(max(1, start), end)
}

func isTerminator(stmt *node) bool {
	switch stmt.kind {
	case kindReturn, kindBreak, kindContinue, kindGoto:
		return true
	case kindExpression:
		return expressionTerminates(stmt.operand)
	case kindIf:
		return ifAlwaysTerminates(stmt)
	case kindWhile, kindDo:
		return isLiteral(stmt.cond, token.TextTrue) && infiniteLoopTerminates(stmt.stmts)
	case kindFor:
		return forLoopsForever(stmt) && infiniteLoopTerminates(stmt.stmts)
	case kindSwitch:
		return switchAlwaysTerminates(stmt)
	}
	return false
}

func switchAlwaysTerminates(n *node) bool {
	cases := n.branches
	if len(cases) == 0 || !slices.ContainsFunc(cases, func(c *node) bool { return c.cond == nil }) {
		return false
	}
	if findNode(cases, func(c *node) bool { return c.is(kindBreak, kindContinue) }) {
		return false
	}
	return alwaysTerminates(cases[len(cases)-1].stmts)
}

func expressionTerminates(n *node) bool {
	if n.is(kindThrow, kindExit) {
		return true
	}
	if n.kind != kindMatch {
		return false
	}
	for _, arm := range n.branches {
		if !expressionTerminates(arm.operand) {
			return false
		}
	}
	return true
}

func infiniteLoopTerminates(stmts []*node) bool {
	return !findNode(stmts, func(n *node) bool { return n.is(kindBreak, kindGoto) })
}

func forLoopsForever(n *node) bool {
	return len(n.conds) == 0 || isLiteral(n.conds[len(n.conds)-1], token.TextTrue)
}

func ifAlwaysTerminates(n *node) bool {
	if isLiteral(n.cond, token.TextTrue) {
		return alwaysTerminates(n.stmts) && !containsLabel([]*node{n})
	}
	if n.otherwise == nil || !alwaysTerminates(n.stmts) {
		return false
	}
	for _, elseIf := range n.branches {
		if !alwaysTerminates(elseIf.stmts) {
			return false
		}
	}
	return alwaysTerminates(n.otherwise.stmts) && !containsLabel([]*node{n})
}

func alwaysTerminates(stmts []*node) bool {
	return slices.ContainsFunc(stmts, isTerminator)
}

func containsLabel(nodes []*node) bool {
	return findNode(nodes, func(n *node) bool { return n.kind == kindLabel })
}
