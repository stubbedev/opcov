package parser

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

func (p *parser) statements(stop func(token.Kind) bool) ast.Nodes[ast.Stmt] {
	stmts := ast.StartNodes[ast.Stmt](p.b)
	for k := p.peek(); k != eof && k != token.RightBrace && !stop(k) && !p.startsMember(k); k = p.peek() {
		before := p.pos
		if s := p.statement(); !s.IsNil() {
			stmts.Add(s)
		}
		p.ensureProgress(before)
	}
	return stmts.Finish()
}

func (p *parser) startsMember(k token.Kind) bool {
	return p.classBodies > 0 && k.IsVisibility()
}

func (p *parser) block() ast.Block {
	b := p.braced()
	p.innerStatements(b.Stmts())
	return b
}

func (p *parser) braced() ast.Block {
	start := p.start()
	if !p.expect(token.LeftBrace) {
		return ast.Block{}
	}
	stmts := p.statements(noStop)
	p.expect(token.RightBrace)
	return p.b.AddBlock(ast.BlockData{Stmts: stmts, Span: p.span(start)})
}

func (p *parser) endStatement() {
	if p.accept(token.Semicolon) {
		return
	}
	p.unexpected(expectedKind(token.Semicolon))
	if p.onLaterLine() {
		return
	}
	p.skipTo(func(k token.Kind) bool { return k == token.Semicolon || k == token.CloseTag })
	p.accept(token.Semicolon)
}

var haltCompilerEnd = [...]token.Kind{token.LeftParen, token.RightParen, token.Semicolon}

// endHaltCompiler reads up to the rest of the source, which starts early when
// PHP 7.4 has skipped an invalid character: it still counts as one of the three
// tokens that __halt_compiler lexes, and what it displaced starts that rest.
func (p *parser) endHaltCompiler() {
	for i, k := range haltCompilerEnd {
		if p.peek() == token.InlineHTML {
			if !startsWithKinds(p.tok().Text(p.src), haltCompilerEnd[i:], p.version) {
				p.unexpected(expectedKind(k))
			}
			return
		}
		if k == token.Semicolon {
			p.endStatement()
		} else {
			p.expect(k)
		}
	}
}

func startsWithKinds(src string, kinds []token.Kind, version token.Version) bool {
	for _, tok := range lexer.LexCode(src, version) {
		switch {
		case tok.Kind.IsTrivia(), tok.Kind == token.BadCharacter:
		case tok.Kind == kinds[0], kinds[0] == token.Semicolon && tok.Kind == token.CloseTag:
			if kinds = kinds[1:]; len(kinds) == 0 {
				return true
			}
		default:
			return false
		}
	}
	return false
}

func (p *parser) statement() ast.Stmt {
	if !p.incremental() {
		return p.untracedStatement()
	}
	return traced(p, callStatement, (*parser).untracedStatement)
}

func (p *parser) untracedStatement() ast.Stmt {
	start := p.start()
	if !p.enter() {
		return p.b.AddBadStmt(ast.BadStmtData{Span: p.span(start)}).Stmt()
	}
	s := p.statementBody()
	p.depth--
	return s
}

func (p *parser) exprStmt(e ast.Expr, start uint32) ast.Stmt {
	return p.b.AddExprStmt(ast.ExprStmtData{Expr: e, Span: p.span(start)}).Stmt()
}

func (p *parser) optionalExpr() ast.Expr {
	if p.peek() == token.Semicolon || p.peek() == token.CloseTag {
		return ast.Expr{}
	}
	return p.expr()
}

func (p *parser) statementBody() ast.Stmt {
	start, doc := p.start(), p.doc()
	switch k := p.peek(); k {
	case token.CloseTag:
		p.next()
		return ast.Stmt{}
	case token.InlineHTML:
		p.next()
		return p.b.AddInlineHTML(ast.InlineHTMLData{Span: p.span(start)}).Stmt()
	case token.OpenTagWithEcho:
		p.next()
		exprs := p.exprList(token.CloseTag)
		p.endStatement()
		return p.b.AddEcho(ast.EchoData{Exprs: exprs, Span: p.span(start)}).Stmt()
	case token.LeftBrace:
		return p.block().Stmt()
	case token.Semicolon:
		p.next()
		return p.b.AddNop(ast.NopData{Span: p.span(start)}).Stmt()
	case token.If:
		return p.ifStmt()
	case token.While:
		return p.whileStmt()
	case token.Do:
		return p.doWhile()
	case token.For:
		return p.forStmt()
	case token.Foreach:
		return p.foreachStmt()
	case token.Switch:
		return p.switchStmt()
	case token.Break, token.Continue:
		p.next()
		levels := p.optionalExpr()
		p.jumpLevels(k, levels)
		p.endStatement()
		if k == token.Break {
			return p.b.AddBreak(ast.BreakData{Levels: levels, Span: p.span(start)}).Stmt()
		}
		return p.b.AddContinue(ast.ContinueData{Levels: levels, Span: p.span(start)}).Stmt()
	case token.Throw:
		if p.version < token.PHP80 {
			p.next()
			operand := p.expr()
			e := p.b.AddThrow(ast.ThrowData{Operand: operand, Span: p.span(start)}).Expr()
			p.endStatement()
			return p.exprStmt(e, start)
		}
	case token.Return:
		p.next()
		value := p.optionalExpr()
		p.endStatement()
		return p.b.AddReturn(ast.ReturnData{Value: value, Span: p.span(start)}).Stmt()
	case token.Global:
		p.next()
		vars := ast.StartNodes[ast.Expr](p.b)
		vars.Add(p.simpleVariable())
		for p.accept(token.Comma) {
			vars.Add(p.simpleVariable())
		}
		list := vars.Finish()
		p.endStatement()
		return p.b.AddGlobal(ast.GlobalData{Vars: list, Span: p.span(start)}).Stmt()
	case token.Static:
		if p.peekAt(1) == token.Variable {
			return p.staticVars()
		}
	case token.Echo:
		p.next()
		exprs := ast.StartNodes[ast.Expr](p.b)
		exprs.Add(p.expr())
		for p.accept(token.Comma) {
			exprs.Add(p.expr())
		}
		list := exprs.Finish()
		p.endStatement()
		return p.b.AddEcho(ast.EchoData{Exprs: list, Span: p.span(start)}).Stmt()
	case token.Unset:
		p.next()
		p.expect(token.LeftParen)
		vars := p.someExprs()
		p.expect(token.RightParen)
		p.endStatement()
		for _, v := range vars.All() {
			if !p.writable(v) {
				p.errorAt(v.Span(), expectedKind(token.Variable))
				continue
			}
			p.writeTo(v)
			p.readOffsets(v, msgAppendUnset)
			if v.Kind() == ast.KindVariable && ast.VariableName(p.src, ast.Narrow[ast.Variable](v)) == token.TextThis {
				p.errorAt(v.Span(), msgUnsetThis)
			}
		}
		return p.b.AddUnset(ast.UnsetData{Vars: vars, Span: p.span(start)}).Stmt()
	case token.Try:
		return p.tryStmt()
	case token.Goto:
		p.next()
		label := p.identifier()
		p.endStatement()
		p.named++
		return p.b.AddGoto(ast.GotoData{Label: label, Span: p.span(start)}).Stmt()
	case token.Declare:
		return p.declare()
	case token.HaltCompiler:
		p.next()
		p.endHaltCompiler()
		p.pos = len(p.toks)
		return p.b.AddHaltCompiler(ast.HaltCompilerData{Span: p.span(start)}).Stmt()
	case token.Namespace:
		if p.nameTokens() == 0 {
			return p.namespace()
		}
	case token.Use:
		return p.use()
	case token.Const:
		return p.constStmt(start, doc, ast.Nodes[ast.AttributeGroup]{})
	case token.Function:
		if p.isFunctionDecl() {
			return p.functionDecl(start, doc, ast.Nodes[ast.AttributeGroup]{})
		}
	case token.Abstract, token.Final, token.Class:
		return p.classDecl(start, doc, ast.Nodes[ast.AttributeGroup]{})
	case token.Readonly:
		if p.peekAt(1) != token.LeftParen {
			return p.classDecl(start, doc, ast.Nodes[ast.AttributeGroup]{})
		}
	case token.Interface:
		return p.interfaceDecl(start, doc, ast.Nodes[ast.AttributeGroup]{})
	case token.Trait:
		return p.traitDecl(start, doc, ast.Nodes[ast.AttributeGroup]{})
	case token.Enum:
		return p.enumDecl(start, doc, ast.Nodes[ast.AttributeGroup]{})
	case token.Attribute:
		return p.attributedDecl(start)
	case token.Identifier:
		if p.peekAt(1) == token.Colon {
			name := p.identifier()
			p.next()
			p.named++
			return p.b.AddLabel(ast.LabelData{Name: name, Span: p.span(start)}).Stmt()
		}
	case token.VoidCast:
		e := p.voidCast()
		p.endStatement()
		return p.exprStmt(e, start)
	}
	e := p.expr()
	p.endStatement()
	return p.exprStmt(e, start)
}

func (p *parser) isFunctionDecl() bool {
	next := p.peekAt(1)
	if isAmpersand(next) {
		next = p.peekAt(2)
	}
	return next == token.Identifier || next == token.Readonly
}

func (p *parser) attributedDecl(start uint32) ast.Stmt {
	attrsAt := p.pos
	attrs := p.attributes()
	doc := p.docSince(attrsAt)
	switch p.peek() {
	case token.Function:
		if p.isFunctionDecl() {
			return p.functionDecl(start, doc, attrs)
		}
	case token.Abstract, token.Final, token.Class, token.Readonly:
		return p.classDecl(start, doc, attrs)
	case token.Interface:
		return p.interfaceDecl(start, doc, attrs)
	case token.Trait:
		return p.traitDecl(start, doc, attrs)
	case token.Enum:
		return p.enumDecl(start, doc, attrs)
	case token.Const:
		p.requires(token.PHP85, start, featureAttributesOnConsts)
		return p.constStmt(start, doc, attrs)
	}
	if !p.enter() {
		return p.exprStmt(p.badExpr(start), start)
	}
	e := p.operators(p.attributedClosure(start, attrs), bpLowest, start)
	p.depth--
	p.endStatement()
	return p.exprStmt(e, start)
}

func (p *parser) constStmt(start uint32, doc ast.Span, attrs ast.Nodes[ast.AttributeGroup]) ast.Stmt {
	p.next()
	items := p.constItems(p.identifier, inInitializer)
	if n := attrs.Len(); n > 0 && items.Len() > 1 {
		p.errorAt(ast.Span{Start: attrs.At(0).Span().Start, End: attrs.At(n - 1).Span().End}, msgAttributesOnConstList)
	}
	for _, item := range items.All() {
		if text := item.Name().Span().Text(p.src); token.IsSpecialConstant(text) {
			p.errorAt(item.Name().Span(), fmt.Sprintf(msgSpecialConstant, text))
		}
	}
	p.endStatement()
	return p.b.AddConst(ast.ConstData{Attrs: attrs, Doc: doc, Items: items, Span: p.span(start)}).Stmt()
}

func (p *parser) staticVars() ast.Stmt {
	start := p.start()
	p.next()
	vars := ast.StartNodes[ast.StaticVar](p.b)
	for {
		varStart := p.start()
		p.next()
		v := ast.StaticVarData{Var: p.b.AddVariable(ast.VariableData{Span: p.span(varStart)})}
		if p.accept(token.Equals) {
			v.Default = p.expr()
			if p.version < token.PHP83 {
				p.constExpr(v.Default, inInitializer)
			}
		}
		v.Span = p.span(varStart)
		p.named++
		vars.Add(p.b.AddStaticVar(v))
		if !p.accept(token.Comma) || p.peek() != token.Variable {
			break
		}
	}
	list := vars.Finish()
	p.endStatement()
	return p.b.AddStatic(ast.StaticData{Vars: list, Span: p.span(start)}).Stmt()
}

func isAlternativeEnd(ends ...token.Kind) func(token.Kind) bool {
	return func(k token.Kind) bool {
		return slices.Contains(ends, k)
	}
}

func (p *parser) altBody(ends ...token.Kind) ast.Stmt {
	start := p.start()
	p.next()
	stmts := p.statements(isAlternativeEnd(ends...))
	p.innerStatements(stmts)
	return p.b.AddBlock(ast.BlockData{Stmts: stmts, Span: p.span(start)}).Stmt()
}

func (p *parser) closeAlternative(end token.Kind) {
	p.expect(end)
	p.endStatement()
}

func (p *parser) ifStmt() ast.Stmt {
	start := p.start()
	p.next()
	d := ast.IfData{Cond: p.parenthesized()}
	elseIfs := ast.StartNodes[ast.ElseIf](p.b)
	if p.peek() == token.Colon {
		d.Then = p.altBody(token.ElseIf, token.Else, token.EndIf)
		for p.peek() == token.ElseIf {
			elseStart := p.start()
			p.next()
			cond := p.parenthesized()
			if p.peek() != token.Colon {
				p.unexpected(expectedKind(token.Colon))
			}
			body := p.altBody(token.ElseIf, token.Else, token.EndIf)
			elseIfs.Add(p.b.AddElseIf(ast.ElseIfData{Cond: cond, Body: body, Span: p.span(elseStart)}))
		}
		d.ElseIfs = elseIfs.Finish()
		if p.accept(token.Else) {
			if p.peek() != token.Colon {
				p.unexpected(expectedKind(token.Colon))
			}
			d.Else = p.altBody(token.EndIf)
		}
		p.closeAlternative(token.EndIf)
		d.Span = p.span(start)
		return p.b.AddIf(d).Stmt()
	}
	d.Then = p.innerStatement()
	for p.peek() == token.ElseIf {
		elseStart := p.start()
		p.next()
		cond := p.parenthesized()
		body := p.innerStatement()
		elseIfs.Add(p.b.AddElseIf(ast.ElseIfData{Cond: cond, Body: body, Span: p.span(elseStart)}))
	}
	d.ElseIfs = elseIfs.Finish()
	if p.accept(token.Else) {
		d.Else = p.innerStatement()
	}
	d.Span = p.span(start)
	return p.b.AddIf(d).Stmt()
}

func (p *parser) loopBody(end token.Kind) ast.Stmt {
	if p.peek() != token.Colon {
		return p.innerStatement()
	}
	body := p.altBody(end)
	p.closeAlternative(end)
	return body
}

func (p *parser) whileStmt() ast.Stmt {
	start := p.start()
	p.next()
	cond := p.parenthesized()
	body := p.loopBody(token.EndWhile)
	return p.b.AddWhile(ast.WhileData{Cond: cond, Body: body, Span: p.span(start)}).Stmt()
}

func (p *parser) doWhile() ast.Stmt {
	start := p.start()
	p.next()
	body := p.innerStatement()
	p.expect(token.While)
	cond := p.parenthesized()
	p.endStatement()
	return p.b.AddDoWhile(ast.DoWhileData{Body: body, Cond: cond, Span: p.span(start)}).Stmt()
}

func (p *parser) forStmt() ast.Stmt {
	start := p.start()
	p.next()
	var d ast.ForData
	p.expect(token.LeftParen)
	d.Init = p.forExprs(token.Semicolon, true)
	p.expect(token.Semicolon)
	d.Cond = p.forExprs(token.Semicolon, false)
	p.expect(token.Semicolon)
	d.Loop = p.forExprs(token.RightParen, true)
	p.expect(token.RightParen)
	d.Body = p.loopBody(token.EndFor)
	d.Span = p.span(start)
	return p.b.AddFor(d).Stmt()
}

func (p *parser) voidCast() ast.Expr {
	start := p.start()
	p.next()
	operand := p.expr()
	return p.b.AddCast(ast.CastData{Token: token.VoidCast, Operand: operand, Span: p.span(start)}).Expr()
}

func (p *parser) forExprs(end token.Kind, voidLast bool) ast.Nodes[ast.Expr] {
	exprs := ast.StartNodes[ast.Expr](p.b)
	for p.peek() != end && p.peek() != eof {
		void := p.peek() == token.VoidCast
		if void {
			exprs.Add(p.voidCast())
		} else {
			exprs.Add(p.expr())
		}
		if p.accept(token.Comma) {
			continue
		}
		if void && !voidLast {
			p.unexpected(expectedKind(token.Comma))
		}
		break
	}
	return exprs.Finish()
}

func (p *parser) foreachStmt() ast.Stmt {
	start := p.start()
	p.next()
	var d ast.ForeachData
	p.expect(token.LeftParen)
	d.Subject = p.expr()
	p.expect(token.As)
	value, byRef := p.foreachTarget()
	if p.accept(token.DoubleArrow) {
		switch {
		case byRef:
			p.errorAt(value.Span(), msgKeyReference)
		case value.Kind() == ast.KindList:
			p.errorAt(value.Span(), msgKeyPattern)
		}
		d.Key = value
		value, byRef = p.foreachTarget()
	}
	d.Value, d.ByRef = value, byRef
	p.expect(token.RightParen)
	d.Body = p.loopBody(token.EndForeach)
	d.Span = p.span(start)
	return p.b.AddForeach(d).Stmt()
}

func (p *parser) foreachTarget() (ast.Expr, bool) {
	if isAmpersand(p.peek()) {
		p.next()
		target := p.exprBP(bpAssign + 1)
		p.writeTo(target)
		return target, true
	}
	faults := len(p.faults)
	p.listItemAt = p.pos
	target := p.destructure(p.exprBP(bpAssign + 1))
	p.faults = p.faults[:faults]
	if list, ok := ast.As[ast.List](target); ok {
		p.pattern(list)
	}
	p.writeTo(target)
	return target, false
}

func (p *parser) switchStmt() ast.Stmt {
	start := p.start()
	p.next()
	subject := p.parenthesized()
	alternative := p.peek() == token.Colon
	if alternative {
		p.next()
	} else {
		p.expect(token.LeftBrace)
	}
	p.accept(token.Semicolon)
	cases, hasDefault := ast.StartNodes[ast.Case](p.b), false
	for k := p.peek(); k == token.Case || k == token.Default; k = p.peek() {
		caseStart := p.start()
		keyword := p.next()
		var c ast.CaseData
		switch {
		case k == token.Case:
			c.Cond = p.expr()
		case hasDefault:
			p.errorAt(ast.Span{Start: keyword.Start, End: keyword.End}, msgRepeatedDefaultCase)
		default:
			hasDefault = true
		}
		if !p.accept(token.Colon) && !p.accept(token.Semicolon) {
			p.unexpected(expectedKind(token.Colon))
		}
		c.Stmts = p.statements(isAlternativeEnd(token.Case, token.Default, token.EndSwitch))
		p.innerStatements(c.Stmts)
		c.Span = p.span(caseStart)
		cases.Add(p.b.AddCase(c))
	}
	list := cases.Finish()
	if alternative {
		p.closeAlternative(token.EndSwitch)
	} else {
		p.expect(token.RightBrace)
	}
	return p.b.AddSwitch(ast.SwitchData{Subject: subject, Cases: list, Span: p.span(start)}).Stmt()
}

func (p *parser) tryStmt() ast.Stmt {
	start := p.start()
	keyword := p.next()
	d := ast.TryData{Body: p.block()}
	catches := ast.StartNodes[ast.Catch](p.b)
	for p.peek() == token.Catch {
		catches.Add(p.catch())
	}
	d.Catches = catches.Finish()
	if p.accept(token.Finally) {
		d.Finally = p.block()
		p.named++
	}
	if d.Catches.Len() == 0 && d.Finally.IsNil() {
		p.errorAt(ast.Span{Start: keyword.Start, End: keyword.End}, msgTryWithoutCatch)
	}
	d.Span = p.span(start)
	return p.b.AddTry(d).Stmt()
}

func (p *parser) catch() ast.Catch {
	start := p.start()
	p.next()
	p.expect(token.LeftParen)
	types := ast.StartNodes[ast.Name](p.b)
	types.Add(p.catchType())
	for p.accept(token.BitwiseOr) {
		types.Add(p.catchType())
	}
	d := ast.CatchData{Types: types.Finish()}
	if p.peek() == token.Variable {
		varStart := p.start()
		p.next()
		d.Var = p.b.AddVariable(ast.VariableData{Span: p.span(varStart)})
	} else {
		p.requires(token.PHP80, start, featureCatchWithoutVariable)
	}
	p.expect(token.RightParen)
	d.Body = p.block()
	d.Span = p.span(start)
	return p.b.AddCatch(d)
}

func (p *parser) declare() ast.Stmt {
	start := p.start()
	p.next()
	p.expect(token.LeftParen)
	directives := ast.StartNodes[ast.DeclareDirective](p.b)
	directives.Add(p.directive())
	for p.accept(token.Comma) && p.peek() != eof {
		directives.Add(p.directive())
	}
	d := ast.DeclareData{Directives: directives.Finish()}
	p.expect(token.RightParen)
	switch {
	case p.peek() == token.Colon:
		d.Body = p.altBody(token.EndDeclare)
		p.closeAlternative(token.EndDeclare)
	case p.peek() == token.Semicolon || p.peek() == token.CloseTag:
		p.endStatement()
	default:
		d.Body = p.innerStatement()
	}
	d.Span = p.span(start)
	return p.b.AddDeclare(d).Stmt()
}

func (p *parser) directive() ast.DeclareDirective {
	start := p.start()
	name := p.identifier()
	p.expect(token.Equals)
	value := p.expr()
	return p.b.AddDeclareDirective(ast.DeclareDirectiveData{Name: name, Value: value, Span: p.span(start)})
}

func (p *parser) reservedNamespace(name string) bool {
	if p.version < token.PHP80 {
		return token.IsClassFetchWord(name)
	}
	return token.EqualFoldASCII(name, token.Namespace.Text())
}

type namespaceScope struct {
	braced, unbraced, code bool
}

func (p *parser) topStatement(scope *namespaceScope, s ast.Stmt) {
	switch s.Kind() {
	case ast.KindNamespace:
		p.placeNamespace(scope, ast.Narrow[ast.Namespace](s))
	case ast.KindNop, ast.KindHaltCompiler:
	default:
		if scope.braced {
			p.errorAt(s.Span(), msgCodeOutsideNamespace)
		}
		scope.code = scope.code || s.Kind() != ast.KindDeclare
	}
}

func (p *parser) placeNamespace(scope *namespaceScope, ns ast.Namespace) {
	braced := ns.Braced()
	switch {
	case braced && scope.unbraced && !scope.braced, !braced && scope.braced:
		p.errorAt(namespaceKeyword(ns), msgNamespacesMixed)
	case scope.code && (braced && !scope.braced || !braced && !scope.unbraced):
		p.errorAt(namespaceKeyword(ns), msgNamespaceNotFirst)
	}
	if braced {
		for _, s := range ns.Stmts().All() {
			if inner, ok := ast.As[ast.Namespace](s); ok {
				p.errorAt(namespaceKeyword(inner), nestedNamespaceMessage(inner))
			}
		}
	}
	scope.braced = scope.braced || braced
	scope.unbraced = scope.unbraced || !braced
}

func nestedNamespaceMessage(ns ast.Namespace) string {
	if ns.Braced() {
		return msgNamespacesNested
	}
	return msgNamespacesMixed
}

func namespaceKeyword(ns ast.Namespace) ast.Span {
	return keywordSpan(ns.Span().Start, token.Namespace)
}

func keywordSpan(start uint32, k token.Kind) ast.Span {
	return ast.Span{Start: start, End: start + uint32(len(k.Text()))}
}

func (p *parser) namespace() ast.Stmt {
	start := p.start()
	p.next()
	var d ast.NamespaceData
	if p.peek() != token.LeftBrace {
		d.Name = p.namespaceName()
		if text := d.Name.Span().Text(p.src); p.reservedNamespace(text) {
			p.errorAt(d.Name.Span(), fmt.Sprintf(msgReservedClassName, quoted(text), roleNamespace))
		}
	}
	if p.peek() == token.LeftBrace {
		d.Braced = true
		d.Stmts = p.braced().Stmts()
	} else {
		p.endStatement()
	}
	d.Span = p.span(start)
	return p.b.AddNamespace(d).Stmt()
}

func (p *parser) use() ast.Stmt {
	start := p.start()
	p.next()
	d := ast.UseData{Token: token.Use}
	if k := p.peek(); k == token.Function || k == token.Const {
		d.Token = k
		p.next()
	}
	firstStart := p.start()
	first := p.nameOf(isImportableName)
	items := ast.StartNodes[ast.UseItem](p.b)
	if p.accept(token.NamespaceSeparator) {
		d.Prefix = first
		p.expect(token.LeftBrace)
		if p.peek() == token.RightBrace {
			p.unexpected(expectedKind(token.Identifier))
		}
		for p.peek() != token.RightBrace && p.peek() != eof {
			itemStart := p.start()
			kind := d.Token
			if k := p.peek(); d.Token == token.Use && (k == token.Function || k == token.Const) {
				kind = k
				p.next()
			}
			items.Add(p.useItem(itemStart, kind, p.nameOf(isDeclarableName)))
			if !p.accept(token.Comma) {
				break
			}
		}
		p.expect(token.RightBrace)
	} else {
		items.Add(p.useItem(firstStart, d.Token, first))
		for p.accept(token.Comma) {
			itemStart := p.start()
			items.Add(p.useItem(itemStart, d.Token, p.nameOf(isImportableName)))
		}
	}
	d.Items = items.Finish()
	p.endStatement()
	d.Span = p.span(start)
	return p.b.AddUse(d).Stmt()
}

func (p *parser) useItem(start uint32, kind token.Kind, name ast.Name) ast.UseItem {
	d := ast.UseItemData{Token: kind, Name: name}
	if p.accept(token.As) {
		d.Alias = p.identifier()
	}
	if kind == token.Use {
		p.importedName(name, d.Alias)
	}
	d.Span = p.span(start)
	return p.b.AddUseItem(d)
}

func (p *parser) importedName(name ast.Name, alias ast.Identifier) {
	at := name.Span()
	if !alias.IsNil() {
		at = alias.Span()
	}
	text := at.Text(p.src)
	text = text[strings.LastIndexByte(text, token.CharBackslash)+1:]
	if token.IsReservedClassName(text, p.version) {
		p.errorAt(at, fmt.Sprintf(msgReservedClassName, quoted(text), roleImport))
	}
}

func (p *parser) catchType() ast.Name {
	n := p.name()
	p.classReferenceName(n)
	word, single := p.qualifiedWord(n)
	if n.Token() != token.NameFullyQualified && (single || n.Token() == token.Identifier) && token.IsClassFetchWord(word) {
		p.errorAt(n.Span(), msgCaughtClass)
	}
	return n
}

var topLevelKeywords = map[ast.Kind]token.Kind{ast.KindUse: token.Use, ast.KindNamespace: token.Namespace, ast.KindConst: token.Const}

func (p *parser) innerStatement() ast.Stmt {
	s := p.statement()
	p.innerStatementOnly(s)
	return s
}

func (p *parser) innerStatements(stmts ast.Nodes[ast.Stmt]) {
	for _, s := range stmts.All() {
		p.innerStatementOnly(s)
	}
}

func (p *parser) innerStatementOnly(s ast.Stmt) {
	keyword, topLevel := topLevelKeywords[s.Kind()]
	if !topLevel {
		return
	}
	span := keywordSpan(s.Span().Start, keyword)
	p.errorAt(span, msgSyntaxError+quoted(span.Text(p.src)))
}
