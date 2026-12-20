package analysis

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const noToken = -1

type comments struct {
	attached []int
	docs     map[ast.NodeID]int
}

type annotator struct {
	src       source
	positions []int
	next      int
	pos       int
	found     comments
}

func attachComments(tree *ast.File, src source) comments {
	a := &annotator{src: src, found: comments{docs: map[ast.NodeID]int{}}}
	for t := range src.tokens {
		if isComment(src.kind(t)) {
			a.positions = append(a.positions, t)
		}
	}
	a.zeroLengthNop(a.statements(tree.Program().Stmts(), 0))
	return a.found
}

func (a *annotator) enter(start int) int {
	previous := a.pos
	a.pos = start
	if a.next == len(a.positions) || a.positions[a.next] <= previous || a.positions[a.next] >= start {
		return noToken
	}
	doc := a.collect(start, previous)
	for a.next < len(a.positions) && a.positions[a.next] < start {
		a.next++
	}
	return doc
}

func (a *annotator) collect(start, floor int) int {
	doc := noToken
	for t := start - 1; t >= floor; t-- {
		switch a.src.kind(t) {
		case token.DocComment:
			if doc == noToken {
				doc = t
			}
		case token.Comment:
		case token.Whitespace:
			continue
		default:
			return doc
		}
		a.found.attached = append(a.found.attached, t)
	}
	return doc
}

func (a *annotator) node(n ast.Node, children func()) {
	if doc := a.enter(a.src.firstToken(n.Span())); doc != noToken {
		a.found.docs[n.ID()] = doc
	}
	children()
}

func (a *annotator) statements(stmts ast.Nodes[ast.Stmt], openerEnd uint32) int {
	cursor := a.src.tokenAt(openerEnd)
	for _, stmt := range stmts.All() {
		a.closeTags(cursor, a.src.firstToken(stmt.Span()))
		if stmt.Kind() == ast.KindBlock {
			a.node(stmt.Node(), func() { a.block(ast.Narrow[ast.Block](stmt)) })
		} else {
			a.visit(stmt.Node())
		}
		cursor = a.src.lastToken(stmt.Span()) + 1
	}
	for ; cursor < a.src.sentinel(); cursor++ {
		if a.src.kind(cursor) == token.CloseTag {
			a.enter(cursor)
			continue
		}
		if !a.src.dropped(cursor) {
			break
		}
	}
	return cursor
}

func (a *annotator) closeTags(from, to int) {
	for t := from; t < to; t++ {
		if a.src.kind(t) == token.CloseTag {
			a.enter(t)
		}
	}
}

func (a *annotator) zeroLengthNop(terminator int) {
	if c, ok := a.src.commentBefore(terminator); ok {
		a.enter(c + 1)
	}
}

func (a *annotator) block(b ast.Block) {
	a.zeroLengthNop(a.statements(b.Stmts(), b.Span().Start+1))
}

func (a *annotator) body(stmt ast.Stmt) {
	if stmt.IsNil() {
		return
	}
	if b, ok := ast.As[ast.Block](stmt); ok {
		a.block(b)
		return
	}
	a.visit(stmt.Node())
}

func (a *annotator) children(n ast.Node) {
	ast.Children(n, a.visit)
}

func (a *annotator) visit(n ast.Node) {
	switch n.Kind() {
	case ast.KindModifier:
	case ast.KindBlock:
		a.block(ast.Narrow[ast.Block](n))
	case ast.KindArgList:
		a.argList(ast.Narrow[ast.ArgList](n))
	case ast.KindIf:
		a.node(n, func() { a.ifChildren(ast.Narrow[ast.If](n)) })
	case ast.KindTry:
		a.node(n, func() { a.tryChildren(ast.Narrow[ast.Try](n)) })
	case ast.KindNew:
		a.node(n, func() { a.newChildren(ast.Narrow[ast.New](n)) })
	case ast.KindNamespace:
		a.node(n, func() { a.namespaceChildren(ast.Narrow[ast.Namespace](n)) })
	case ast.KindCase:
		a.node(n, func() { a.caseChildren(ast.Narrow[ast.Case](n)) })
	case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
		a.node(n, func() { a.classLike(n) })
	default:
		a.node(n, func() { a.children(n) })
	}
}

func (a *annotator) argList(args ast.ArgList) {
	a.children(args.Node())
	if args.RestPlaceholder() {
		ellipsis := a.src.previousSignificant(a.src.lastToken(args.Span()))
		a.enter(ellipsis)
	}
}

func (a *annotator) ifChildren(stmt ast.If) {
	a.visit(stmt.Cond().Node())
	a.body(stmt.Then())
	for _, elseIf := range stmt.ElseIfs().All() {
		a.visit(elseIf.Node())
	}
	otherwise := stmt.Else()
	if otherwise.IsNil() {
		return
	}
	a.keywordBefore(otherwise.Span())
	a.body(otherwise)
}

func (a *annotator) tryChildren(stmt ast.Try) {
	a.block(stmt.Body())
	for _, c := range stmt.Catches().All() {
		a.visit(c.Node())
	}
	finally := stmt.Finally()
	if finally.IsNil() {
		return
	}
	a.keywordBefore(finally.Span())
	a.block(finally)
}

func (a *annotator) keywordBefore(span ast.Span) {
	a.enter(a.src.previousSignificant(a.src.firstToken(span)))
}

func (a *annotator) newChildren(expr ast.New) {
	class := expr.Anonymous()
	if class.IsNil() {
		a.children(expr.Node())
		return
	}
	a.node(class.Node(), func() { a.classLike(class.Node()) })
	if args := class.Args(); !args.IsNil() {
		a.argList(args)
	}
}

func (a *annotator) classLike(n ast.Node) {
	ast.Children(n, func(child ast.Node) {
		if child.Kind() != ast.KindArgList {
			a.visit(child)
		}
	})
	a.zeroLengthNop(a.src.lastToken(n.Span()))
}

func (a *annotator) namespaceChildren(ns ast.Namespace) {
	if name := ns.Name(); !name.IsNil() {
		a.visit(name.Node())
	}
	if !ns.Braced() {
		return
	}
	keyword := a.src.firstToken(ns.Span())
	if name := ns.Name(); !name.IsNil() {
		keyword = a.src.lastToken(name.Span())
	}
	a.zeroLengthNop(a.statements(ns.Stmts(), a.src.tokens[a.src.nextSignificant(keyword+1)].End))
}

func (a *annotator) caseChildren(c ast.Case) {
	head := a.src.firstToken(c.Span())
	if cond := c.Cond(); !cond.IsNil() {
		a.visit(cond.Node())
		head = a.src.lastToken(cond.Span())
	}
	a.statements(c.Stmts(), a.src.tokens[a.src.nextSignificant(head+1)].End)
}
