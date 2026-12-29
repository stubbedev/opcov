package parser

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

type assoc uint8

const (
	left assoc = iota
	right
	nonassoc
)

const (
	bpLowest     = 0
	bpLogicalOr  = 1
	bpLogicalXor = 2
	bpLogicalAnd = 3
	bpPrint      = 4
	bpYield      = 5
	bpAssign     = 7
	bpTernary    = 8
	bpCoalesce   = 9
	bpBoolOr     = 10
	bpBoolAnd    = 11
	bpBitOr      = 12
	bpBitXor     = 13
	bpBitAnd     = 14
	bpEquality   = 15
	bpCompare    = 16
	bpPipe       = 17
	bpConcat     = 18
	bpShift      = 19
	bpAdd        = 20
	bpMul        = 21
	bpNot        = 22
	bpInstanceOf = 23
	bpUnary      = 24
	bpPow        = 25
	bpClone      = 26
)

func infix(k token.Kind, v token.Version) (int, assoc, bool) {
	switch k {
	case token.Or:
		return bpLogicalOr, left, true
	case token.Xor:
		return bpLogicalXor, left, true
	case token.And:
		return bpLogicalAnd, left, true
	case token.Question:
		return bpTernary, left, true
	case token.Coalesce:
		return bpCoalesce, right, true
	case token.BooleanOr:
		return bpBoolOr, left, true
	case token.BooleanAnd:
		return bpBoolAnd, left, true
	case token.BitwiseOr:
		return bpBitOr, left, true
	case token.BitwiseXor:
		return bpBitXor, left, true
	case token.Ampersand, token.AmpersandFollowedByVarOrVararg, token.AmpersandNotFollowedByVarOrVararg:
		return bpBitAnd, left, true
	case token.IsEqual, token.IsNotEqual, token.IsIdentical, token.IsNotIdentical, token.Spaceship:
		return bpEquality, nonassoc, true
	case token.LessThan, token.IsSmallerOrEqual, token.GreaterThan, token.IsGreaterOrEqual:
		return bpCompare, nonassoc, true
	case token.Pipe:
		return bpPipe, left, true
	case token.Dot:
		if v < token.PHP80 {
			return bpAdd, left, true
		}
		return bpConcat, left, true
	case token.ShiftLeft, token.ShiftRight:
		return bpShift, left, true
	case token.Plus, token.Minus:
		return bpAdd, left, true
	case token.Asterisk, token.Slash, token.Percent:
		return bpMul, left, true
	case token.InstanceOf:
		return bpInstanceOf, nonassoc, true
	case token.Pow:
		return bpPow, right, true
	}
	return 0, left, false
}

func isVariable(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindVariable, ast.KindVariableVariable, ast.KindArrayDimFetch, ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		return true
	}
	return isCall(e)
}

func isCall(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return true
	}
	return false
}

func (p *parser) writable(e ast.Expr) bool {
	return isVariable(e) && !e.Parenthesized()
}

func (p *parser) assignable(target ast.Expr, op token.Kind) bool {
	if op != token.Equals {
		return p.writable(target)
	}
	switch target.Kind() {
	case ast.KindList:
		return true
	case ast.KindArray:
		array, _ := ast.As[ast.Array](target)
		return array.Short() && !target.Parenthesized()
	}
	return p.writable(target)
}

func (p *parser) canFollow(e ast.Expr, k token.Kind) bool {
	switch {
	case k == token.Increment || k == token.Decrement:
		return p.writable(e)
	case k == token.LeftBrace && !p.braceOffsets():
		return false
	case k == token.LeftBrace && p.version >= token.PHP80:
		k = token.LeftBracket
	}
	if e.Parenthesized() || isVariable(e) {
		return true
	}
	switch e.Kind() {
	case ast.KindLiteral:
		lit, _ := ast.As[ast.Literal](e)
		return lit.Token() == token.ConstantString
	case ast.KindArray:
		return true
	case ast.KindConstFetch:
		return p.version >= token.PHP80 || k == token.LeftBracket || k == token.LeftParen || k == token.DoubleColon
	case ast.KindClassConstFetch:
		return p.version >= token.PHP80 || k == token.LeftBracket
	case ast.KindInterpolatedString:
		s, _ := ast.As[ast.InterpolatedString](e)
		return s.Token() == token.DoubleQuote && p.version >= token.PHP80
	case ast.KindMagicConst:
		return p.version >= token.PHP80 && (k == token.LeftBracket || k == token.ObjectOperator || k == token.NullsafeObjectOperator)
	case ast.KindNew:
		n, _ := ast.As[ast.New](e)
		return p.version >= token.PHP84 && (!n.Args().IsNil() || !n.Anonymous().IsNil())
	}
	return false
}

func (p *parser) expr() ast.Expr {
	return p.exprBP(bpLowest)
}

func (p *parser) badExpr(start uint32) ast.Expr {
	return p.b.AddBadExpr(ast.BadExprData{Span: p.span(start)}).Expr()
}

func (p *parser) exprBP(min int) ast.Expr {
	start := p.start()
	if !p.enter() {
		return p.badExpr(start)
	}
	e := p.exprBody(min, start)
	p.depth--
	return e
}

func (p *parser) exprBody(min int, start uint32) ast.Expr {
	return p.operators(p.unary(), min, start)
}

func (p *parser) operators(lhs ast.Expr, min int, start uint32) ast.Expr {
	for {
		k := p.peek()
		if k.IsAssignment() && p.assignable(lhs, k) {
			lhs = p.assignment(lhs, start)
			continue
		}
		bp, as, ok := infix(k, p.version)
		if !ok || bp < min {
			return lhs
		}
		p.next()
		switch k {
		case token.Question:
			lhs = p.ternary(lhs, start)
		case token.InstanceOf:
			class := p.classReference()
			lhs = p.b.AddInstanceOf(ast.InstanceOfData{Operand: lhs, Class: class, Span: p.span(start)}).Expr()
		default:
			next := bp + 1
			if as == right {
				next = bp
			}
			rhs := p.exprBP(next)
			if k == token.Pipe && rhs.Kind() == ast.KindArrowFunction && !rhs.Parenthesized() {
				p.errorAt(rhs.Span(), msgPipeArrowFunction)
			}
			if k == token.Coalesce {
				p.readOffsets(lhs, msgAppendRead)
			}
			lhs = p.b.AddBinary(ast.BinaryData{Span: p.span(start), Op: k, Left: lhs, Right: rhs}).Expr()
			if as == nonassoc {
				if nbp, _, ok := infix(p.peek(), p.version); ok && nbp == bp {
					p.unexpected(msgNonAssociative)
				}
			}
		}
	}
}

func (p *parser) ternary(cond ast.Expr, start uint32) ast.Expr {
	var then ast.Expr
	if !p.accept(token.Colon) {
		then = p.expr()
		p.expect(token.Colon)
	}
	els := p.exprBP(bpTernary + 1)
	if shape, nested := nestedTernary(cond, then); nested && p.version >= token.PHP80 {
		p.errorAt(p.span(start), fmt.Sprintf(msgNestedTernary, shape))
	}
	return p.b.AddTernary(ast.TernaryData{Cond: cond, Then: then, Else: els, Span: p.span(start)}).Expr()
}

func nestedTernary(cond, then ast.Expr) (string, bool) {
	inner, ok := ast.As[ast.Ternary](cond)
	if !ok || cond.Parenthesized() {
		return token.TextNone, false
	}
	switch innerShort, outerShort := inner.Then().IsNil(), then.IsNil(); {
	case !innerShort && !outerShort:
		return ternaryNested, true
	case !innerShort:
		return ternaryShortOuter, true
	case !outerShort:
		return ternaryShortInner, true
	}
	return token.TextNone, false
}

func (p *parser) assignment(target ast.Expr, start uint32) ast.Expr {
	op := p.next().Kind
	if op == token.Equals {
		target = p.destructure(target)
	}
	if list, ok := ast.As[ast.List](target); ok {
		p.pattern(list)
	}
	p.writeTo(target)
	if op == token.CoalesceEqual {
		p.readOffsets(target, msgAppendRead)
	}
	if op == token.Equals && isAmpersand(p.peek()) {
		if target.Kind() == ast.KindList {
			p.unexpected(msgReferenceDestructuring)
		}
		p.next()
		value := p.variable()
		p.referTo(value)
		return p.b.AddAssign(ast.AssignData{Op: op, ByRef: true, Target: target, Value: value, Span: p.span(start)}).Expr()
	}
	value := p.exprBP(bpAssign)
	p.referencedBy(target, value)
	return p.b.AddAssign(ast.AssignData{Span: p.span(start), Op: op, Target: target, Value: value}).Expr()
}

func nullsafe(e ast.Expr) bool {
	for {
		switch e.Kind() {
		case ast.KindPropertyFetch:
			fetch := ast.Narrow[ast.PropertyFetch](e)
			if fetch.Nullsafe() {
				return true
			}
			e = fetch.Object()
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](e)
			if call.Nullsafe() {
				return true
			}
			e = call.Object()
		case ast.KindArrayDimFetch:
			e = ast.Narrow[ast.ArrayDimFetch](e).Array()
		case ast.KindStaticPropertyFetch:
			e = ast.Narrow[ast.StaticPropertyFetch](e).Class()
		default:
			return false
		}
	}
}

func (p *parser) nullsafeResult(value ast.Expr) {
	switch value.Kind() {
	case ast.KindPropertyFetch, ast.KindArrayDimFetch, ast.KindStaticPropertyFetch:
		if nullsafe(value) {
			p.errorAt(value.Span(), msgNullsafeReference)
		}
	}
}

func (p *parser) nullsafeResults(body ast.Block) {
	ast.Walk(body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl, ast.KindMethod, ast.KindPropertyHook:
			return false
		case ast.KindReturn:
			p.nullsafeResult(ast.Narrow[ast.Return](n).Value())
		case ast.KindYield:
			if p.version >= token.PHP82 {
				p.nullsafeResult(ast.Narrow[ast.Yield](n).Value())
			}
		case ast.KindYieldFrom:
			p.errorAt(n.Span(), msgYieldFromReference)
		}
		return true
	})
}

func (p *parser) variable() ast.Expr {
	start := p.start()
	e := p.postfix(p.primary(), start)
	if !p.writable(e) {
		p.errorAt(e.Span(), expectedKind(token.Variable))
	}
	return e
}

func isAmpersand(k token.Kind) bool {
	return k == token.Ampersand || k == token.AmpersandFollowedByVarOrVararg || k == token.AmpersandNotFollowedByVarOrVararg
}

func (p *parser) unary() ast.Expr {
	start := p.start()
	k := p.peek()
	switch k {
	case token.Bang:
		p.next()
		return p.unaryOf(k, p.exprBP(bpNot), start)
	case token.Minus, token.Plus, token.Tilde, token.At:
		p.next()
		return p.unaryOf(k, p.exprBP(bpUnary), start)
	case token.Increment, token.Decrement:
		p.next()
		operand := p.variable()
		p.writeTo(operand)
		return p.unaryOf(k, operand, start)
	case token.IntCast, token.FloatCast, token.StringCast, token.ArrayCast, token.ObjectCast, token.BoolCast, token.UnsetCast:
		cast := p.next()
		if p.version >= token.PHP80 && k == token.FloatCast && strings.Contains(strings.ToLower(cast.Text(p.src)), token.TextRealCast) {
			p.errorAt(ast.Span{Start: cast.Start, End: cast.End}, msgRealCastRemoved)
		}
		if p.version >= token.PHP80 && k == token.UnsetCast {
			p.errorAt(ast.Span{Start: cast.Start, End: cast.End}, msgUnsetCastRemoved)
		}
		operand := p.exprBP(bpUnary)
		return p.b.AddCast(ast.CastData{Token: k, Operand: operand, Span: p.span(start)}).Expr()
	case token.Clone:
		return p.clone()
	case token.Print:
		p.next()
		operand := p.exprBP(bpPrint + 1)
		return p.b.AddPrint(ast.PrintData{Operand: operand, Span: p.span(start)}).Expr()
	case token.Yield:
		return p.yield()
	case token.YieldFrom:
		p.next()
		operand := p.exprBP(bpYield + 1)
		return p.b.AddYieldFrom(ast.YieldFromData{Operand: operand, Span: p.span(start)}).Expr()
	case token.Throw:
		p.next()
		operand := p.expr()
		e := p.b.AddThrow(ast.ThrowData{Operand: operand, Span: p.span(start)}).Expr()
		p.requires(token.PHP80, start, featureThrowExpressions)
		return e
	case token.Include, token.IncludeOnce, token.Require, token.RequireOnce:
		p.next()
		operand := p.expr()
		return p.b.AddInclude(ast.IncludeData{Token: k, Operand: operand, Span: p.span(start)}).Expr()
	}
	return p.postfix(p.primary(), start)
}

func (p *parser) unaryOf(op token.Kind, operand ast.Expr, start uint32) ast.Expr {
	return p.b.AddUnary(ast.UnaryData{Op: op, Operand: operand, Span: p.span(start)}).Expr()
}

func (p *parser) clone() ast.Expr {
	start := p.start()
	p.next()
	if p.version < token.PHP85 || p.peek() != token.LeftParen {
		operand := p.exprBP(bpClone)
		return p.b.AddClone(ast.CloneData{Operand: operand, Span: p.span(start)}).Expr()
	}
	parenStart := p.start()
	args := p.args()
	trailingComma := p.toks[p.pos-1].Kind == token.RightParen && p.toks[p.pos-2].Kind == token.Comma
	list := args.Args()
	if list.Len() != 1 || trailingComma || args.RestPlaceholder() {
		return p.b.AddClone(ast.CloneData{Args: args, Span: p.span(start)}).Expr()
	}
	if arg := list.At(0); !arg.Name().IsNil() || arg.Unpack() || arg.Placeholder() {
		return p.b.AddClone(ast.CloneData{Args: args, Span: p.span(start)}).Expr()
	}
	inner := list.At(0).Value()
	p.forgetFrom(parenStart)
	p.b.Parenthesize(inner, args.Span())
	operand := p.operators(p.postfix(inner, parenStart), bpClone, parenStart)
	return p.b.AddClone(ast.CloneData{Operand: operand, Span: p.span(start)}).Expr()
}

func (p *parser) yield() ast.Expr {
	start := p.start()
	p.next()
	if !startsExpr(p.peek()) {
		return p.b.AddYield(ast.YieldData{Span: p.span(start)}).Expr()
	}
	value := p.exprBP(bpYield + 1)
	if p.accept(token.DoubleArrow) {
		key := value
		value = p.exprBP(bpYield + 1)
		return p.b.AddYield(ast.YieldData{Key: key, Value: value, Span: p.span(start)}).Expr()
	}
	return p.b.AddYield(ast.YieldData{Value: value, Span: p.span(start)}).Expr()
}

func startsExpr(k token.Kind) bool {
	switch k {
	case eof, token.Semicolon, token.RightParen, token.RightBracket, token.RightBrace, token.Comma, token.DoubleArrow, token.CloseTag, token.Colon, token.As:
		return false
	}
	_, _, isInfix := infix(k, token.Latest)
	return !isInfix || k == token.Minus || k == token.Plus || isAmpersand(k)
}

func (p *parser) primary() ast.Expr {
	start := p.start()
	k := p.peek()
	if p.atStatementStart() {
		p.unexpected(msgExpected + descExpression)
		return p.badExpr(start)
	}
	switch k {
	case token.Variable:
		p.next()
		return p.b.AddVariable(ast.VariableData{Span: p.span(start)}).Expr()
	case token.Dollar:
		return p.variableVariable()
	case token.IntegerLiteral, token.FloatLiteral:
		if e, ok := lexer.OctalError(p.src, p.next()); ok {
			p.lexical(e)
		}
		return p.literal(k, start)
	case token.ConstantString:
		t := p.next()
		if p.src[t.End-1] == token.CharDoubleQuote {
			p.escapes(t)
		}
		return p.literal(k, start)
	case token.EncapsedAndWhitespace:
		p.unterminatedAt(ast.Span{Start: start, End: start + 1}, lexer.UnterminatedString.Message())
		p.next()
		return p.literal(k, start)
	case token.DoubleQuote, token.Backtick:
		return p.interpolated(k, k)
	case token.StartHeredoc:
		return p.interpolated(token.StartHeredoc, token.EndHeredoc)
	case token.ClassConst, token.DirConst, token.FileConst, token.FunctionConst, token.LineConst,
		token.MethodConst, token.NamespaceConst, token.PropertyConst, token.TraitConst:
		p.next()
		return p.b.AddMagicConst(ast.MagicConstData{Token: k, Span: p.span(start)}).Expr()
	case token.LeftParen:
		p.next()
		inner := p.expr()
		p.expect(token.RightParen)
		p.b.Parenthesize(inner, p.span(start))
		return p.postfix(inner, start)
	case token.LeftBracket:
		return p.array(true)
	case token.Array:
		if p.peekAt(1) == token.LeftParen {
			return p.array(false)
		}
	case token.List:
		return p.list()
	case token.Isset:
		p.next()
		p.expect(token.LeftParen)
		vars := p.someExprs()
		p.expect(token.RightParen)
		for _, v := range vars.All() {
			p.issetOperand(v)
		}
		return p.b.AddIsset(ast.IssetData{Vars: vars, Span: p.span(start)}).Expr()
	case token.Empty:
		p.next()
		operand := p.parenthesized()
		p.readOffsets(operand, msgAppendRead)
		return p.b.AddEmpty(ast.EmptyData{Operand: operand, Span: p.span(start)}).Expr()
	case token.Eval:
		p.next()
		operand := p.parenthesized()
		return p.b.AddEval(ast.EvalData{Operand: operand, Span: p.span(start)}).Expr()
	case token.Exit:
		p.next()
		var args ast.ArgList
		if p.peek() == token.LeftParen {
			args = p.exitArgs()
		}
		return p.b.AddExit(ast.ExitData{Args: args, Span: p.span(start)}).Expr()
	case token.New:
		return p.newExpr()
	case token.Function, token.Fn:
		return p.closure(start, ast.Nodes[ast.AttributeGroup]{}, false)
	case token.Static:
		if next := p.peekAt(1); next == token.Function || next == token.Fn {
			p.next()
			return p.closure(start, ast.Nodes[ast.AttributeGroup]{}, true)
		}
		p.next()
		if p.peek() != token.DoubleColon {
			p.unexpected(expectedKind(token.DoubleColon))
		}
		return p.keywordFetch(start, token.Static)
	case token.Attribute:
		return p.attributedClosure(start, p.attributes())
	case token.Match:
		return p.match()
	case token.Readonly:
		if p.peekAt(1) == token.LeftParen {
			p.next()
			return p.keywordFetch(start, token.Identifier)
		}
	case token.Identifier, token.NameQualified, token.NameFullyQualified, token.NameRelative, token.NamespaceSeparator, token.Namespace:
		if p.nameTokens() > 0 {
			return p.constFetch(start)
		}
	}
	p.unexpected(msgExpected + descExpression)
	if k != eof && k != token.Semicolon && k != token.RightBrace && k != token.RightParen && k != token.CloseTag {
		p.next()
	}
	return p.badExpr(start)
}

func (p *parser) literal(k token.Kind, start uint32) ast.Expr {
	return p.b.AddLiteral(ast.LiteralData{Token: k, Span: p.span(start)}).Expr()
}

func (p *parser) parenthesized() ast.Expr {
	p.expect(token.LeftParen)
	e := p.expr()
	p.expect(token.RightParen)
	return e
}

func (p *parser) variableVariable() ast.Expr {
	start := p.start()
	if !p.enter() {
		return p.badExpr(start)
	}
	e := p.variableVariableBody(start)
	p.depth--
	return e
}

func (p *parser) variableVariableOf(name ast.Expr, start uint32) ast.Expr {
	return p.b.AddVariableVariable(ast.VariableVariableData{Name: name, Span: p.span(start)}).Expr()
}

func (p *parser) variableVariableBody(start uint32) ast.Expr {
	p.next()
	if p.accept(token.LeftBrace) {
		name := p.expr()
		p.expect(token.RightBrace)
		return p.variableVariableOf(name, start)
	}
	if p.peek() == token.Variable || p.peek() == token.Dollar {
		return p.variableVariableOf(p.simpleVariable(), start)
	}
	p.unexpected(expectedKind(token.Variable))
	return p.badExpr(start)
}

func (p *parser) simpleVariable() ast.Expr {
	if p.peek() == token.Dollar {
		return p.variableVariable()
	}
	start := p.start()
	if !p.expect(token.Variable) {
		return p.badExpr(start)
	}
	return p.b.AddVariable(ast.VariableData{Span: p.span(start)}).Expr()
}

func (p *parser) postfix(e ast.Expr, start uint32) ast.Expr {
	for {
		k := p.peek()
		if !p.canFollow(e, k) {
			return e
		}
		switch k {
		case token.LeftBracket:
			p.next()
			var dim ast.Expr
			if p.peek() != token.RightBracket {
				dim = p.expr()
			}
			unclosed := !p.close(token.RightBracket)
			e = p.b.AddArrayDimFetch(ast.ArrayDimFetchData{Array: e, Dim: dim, Unclosed: unclosed, Span: p.span(start)}).Expr()
		case token.LeftBrace:
			e = p.braceOffset(e, start)
		case token.ObjectOperator, token.NullsafeObjectOperator:
			nullsafe := p.next().Kind == token.NullsafeObjectOperator
			name := p.memberAccessName()
			if p.peek() == token.LeftParen {
				e = p.methodCall(e, name, nullsafe, start)
			} else {
				e = p.propertyFetch(e, name, nullsafe, start)
			}
		case token.DoubleColon:
			p.next()
			e = p.staticMember(e, start)
		case token.LeftParen:
			e = p.call(e, start)
		case token.Increment, token.Decrement:
			op := p.next().Kind
			p.writeTo(e)
			e = p.b.AddPostfix(ast.PostfixData{Op: op, Operand: e, Span: p.span(start)}).Expr()
		default:
			return e
		}
	}
}

func (p *parser) propertyFetch(object, name ast.Expr, nullsafe bool, start uint32) ast.Expr {
	return p.b.AddPropertyFetch(ast.PropertyFetchData{Object: object, Name: name, Nullsafe: nullsafe, Span: p.span(start)}).Expr()
}

func (p *parser) braceOffsets() bool {
	return p.version < token.PHP84
}

func (p *parser) braceOffset(e ast.Expr, start uint32) ast.Expr {
	brace := p.next()
	dim := p.expr()
	p.expect(token.RightBrace)
	if p.version >= token.PHP80 {
		p.errorAt(ast.Span{Start: brace.Start, End: p.prevEnd}, msgBraceOffsetRemoved)
	}
	return p.b.AddArrayDimFetch(ast.ArrayDimFetchData{Array: e, Dim: dim, Braced: true, Span: p.span(start)}).Expr()
}

func (p *parser) identifierExpr(start uint32) ast.Expr {
	return p.b.AddIdentifierExpr(ast.IdentifierExprData{Span: p.span(start)}).Expr()
}

func (p *parser) memberAccessName() ast.Expr {
	start := p.start()
	if p.keywordStartsNextStatement() {
		p.unexpected(msgExpected + descMemberName)
		return p.badExpr(start)
	}
	switch p.peek() {
	case token.Identifier:
		p.next()
		return p.identifierExpr(start)
	case token.Variable, token.Dollar:
		return p.simpleVariable()
	case token.LeftBrace:
		p.next()
		name := p.expr()
		p.expect(token.RightBrace)
		return name
	}
	p.unexpected(msgExpected + descMemberName)
	return p.badExpr(start)
}

func (p *parser) staticMember(class ast.Expr, start uint32) ast.Expr {
	nameStart := p.start()
	if fetch, ok := ast.As[ast.ConstFetch](class); ok && p.peek() != token.Class {
		p.classReferenceName(fetch.Name())
	}
	if class.Parenthesized() || class.Kind() == ast.KindArray {
		p.classValue(class)
	}
	if p.keywordStartsNextStatement() || p.classStartsNextStatement() {
		return p.missingClassMember(class, start, nameStart)
	}
	switch k := p.peek(); {
	case k == token.Variable || k == token.Dollar:
		name := p.simpleVariable()
		if p.peek() == token.LeftParen {
			return p.staticCall(class, name, start)
		}
		return p.b.AddStaticPropertyFetch(ast.StaticPropertyFetchData{Class: class, Name: name, Span: p.span(start)}).Expr()
	case k == token.LeftBrace:
		p.next()
		name := p.expr()
		p.expect(token.RightBrace)
		if p.peek() == token.LeftParen {
			return p.staticCall(class, name, start)
		}
		p.requires(token.PHP83, nameStart, featureDynamicConstFetch)
		return p.classConstFetch(class, name, start)
	case k.IsSemiReserved():
		p.next()
		name := p.identifierExpr(nameStart)
		if p.peek() == token.LeftParen {
			return p.staticCall(class, name, start)
		}
		return p.classConstFetch(class, name, start)
	}
	return p.missingClassMember(class, start, nameStart)
}

func (p *parser) classConstFetch(class, name ast.Expr, start uint32) ast.Expr {
	if fetch, ok := ast.As[ast.ConstFetch](class); ok {
		if !token.EqualFoldASCII(name.Span().Text(p.src), token.TextClass) {
			p.relativeClassName(fetch.Name())
		}
	}
	return p.addClassConstFetch(class, name, start)
}

func (p *parser) addClassConstFetch(class, name ast.Expr, start uint32) ast.Expr {
	return p.b.AddClassConstFetch(ast.ClassConstFetchData{Class: class, Name: name, Span: p.span(start)}).Expr()
}

func (p *parser) missingClassMember(class ast.Expr, start, nameStart uint32) ast.Expr {
	p.unexpected(msgExpected + descClassMember)
	return p.addClassConstFetch(class, p.badExpr(nameStart), start)
}

func (p *parser) keywordStartsNextStatement() bool {
	if !p.onLaterLine() {
		return false
	}
	t := p.tok()
	k := t.Kind
	if k == token.Identifier {
		k, _ = token.Keyword(t.Text(p.src))
	}
	if !p.startsStatement(k) {
		return false
	}
	after := p.pos + 1
	if p.peekAt(1) == token.LeftParen {
		after = p.closingParen(after) + 1
		if after == 0 {
			return false
		}
	}
	p.see(after)
	if after < len(p.toks) && p.continuesMember(p.toks[after].Kind) {
		return false
	}
	p.rewrite(p.pos, k)
	return true
}

// classStartsNextStatement reports whether an unfinished `Foo::` is
// followed, on a later line, by a class access that is unfinished too, as
// when `parent::` is typed above `self::`. A later line that finishes its
// own access, `Foo::` then `Bar::baz();`, is one valid expression to PHP,
// `(Foo::Bar)::baz()`, and is read that way.
func (p *parser) classStartsNextStatement() bool {
	if !p.onLaterLine() || p.peek() != token.Identifier || p.peekAt(1) != token.DoubleColon {
		return false
	}
	name := p.pos + 2
	p.see(name)
	if name >= len(p.toks) {
		return true
	}
	gap := p.src[p.toks[name-1].End:p.toks[name].Start]
	return token.HasLineBreak(gap) || !startsMemberName(p.toks[name].Kind)
}

// startsMemberName reports whether k can follow `::` in a finished access:
// a name (keywords included), a variable, `class` or a `{` expression.
func startsMemberName(k token.Kind) bool {
	switch k {
	case token.Identifier, token.Variable, token.Dollar, token.LeftBrace, token.Class:
		return true
	}
	return k.IsSemiReserved()
}

func (p *parser) continuesMember(k token.Kind) bool {
	switch k {
	case token.LeftParen, token.LeftBracket, token.ObjectOperator, token.NullsafeObjectOperator, token.DoubleColon,
		token.Increment, token.Decrement, token.Minus, token.Plus:
		return true
	case token.LeftBrace:
		return p.version < token.PHP80
	}
	return !startsExpr(k) || isAmpersand(k) || k.IsAssignment()
}

func (p *parser) call(callee ast.Expr, start uint32) ast.Expr {
	args := p.args()
	return p.b.AddCall(ast.CallData{Callee: callee, Args: args, Span: p.span(start)}).Expr()
}

func (p *parser) methodCall(object, name ast.Expr, short bool, start uint32) ast.Expr {
	args := p.args()
	p.methodName(name)
	if args.CreatesClosure() && (short || nullsafe(object)) {
		p.errorAt(args.Span(), msgNullsafeCallable)
	}
	return p.b.AddMethodCall(ast.MethodCallData{Object: object, Name: name, Nullsafe: short, Args: args, Span: p.span(start)}).Expr()
}

// methodName reports a constant other than a string that is called as a method.
func (p *parser) methodName(name ast.Expr) {
	switch name.Kind() {
	case ast.KindLiteral:
		if ast.Narrow[ast.Literal](name).Token() == token.ConstantString {
			return
		}
	case ast.KindConstFetch:
		if !token.IsSpecialConstant(name.Span().Text(p.src)) {
			return
		}
	default:
		return
	}
	p.errorAt(name.Span(), msgMethodNameType)
}

func (p *parser) staticCall(class, name ast.Expr, start uint32) ast.Expr {
	args := p.args()
	p.methodName(name)
	if class.Kind() == ast.KindStaticPropertyFetch {
		p.contextual++
	}
	return p.b.AddStaticCall(ast.StaticCallData{Class: class, Name: name, Args: args, Span: p.span(start)}).Expr()
}

func (p *parser) args() ast.ArgList {
	start := p.start()
	p.expect(token.LeftParen)
	args := ast.StartNodes[ast.Arg](p.b)
	rest, named, unpacked := false, false, false
	settled := p.version < token.PHP86
	for p.peek() != token.RightParen && p.peek() != eof {
		argStart := p.start()
		if next := p.peekAt(1); p.peek() == token.Ellipsis && (next == token.RightParen || next == token.Comma) {
			p.next()
			switch {
			case args.Len() == 0 && !rest && next == token.RightParen:
				p.requires(token.PHP81, argStart, featureFirstClassCallables)
			case rest && !settled:
				p.errorAt(p.span(argStart), msgSecondPlaceholder)
				settled = true
			case !rest:
				p.requires(token.PHP86, argStart, featurePartialApplication)
			}
			rest = true
			if !p.accept(token.Comma) {
				break
			}
			continue
		}
		arg := p.arg()
		switch {
		case rest && !settled:
			p.errorAt(arg.Span(), msgPlaceholderNotLast)
			settled = true
		case !arg.Name().IsNil():
			if unpacked && p.version < token.PHP81 {
				p.errorAt(arg.Span(), msgNamedAfterUnpack)
			}
			named = true
		case arg.Unpack():
			if named {
				p.errorAt(arg.Span(), msgUnpackAfterNamed)
			}
			unpacked = true
		case named:
			p.errorAt(arg.Span(), msgPositionalAfterNamed)
		case unpacked:
			p.errorAt(arg.Span(), msgPositionalAfterUnpack)
		}
		args.Add(arg)
		if !p.accept(token.Comma) {
			break
		}
	}
	list := args.Finish()
	unclosed := !p.close(token.RightParen)
	created := p.b.AddArgList(ast.ArgListData{Args: list, RestPlaceholder: rest, Unclosed: unclosed, Span: p.span(start)})
	if unpacked && p.version >= token.PHP86 && created.CreatesClosure() {
		p.errorAt(created.Span(), msgUnpackInPartial)
	}
	return created
}

func (p *parser) arg() ast.Arg {
	if !p.incremental() {
		return p.untracedArg()
	}
	return traced(p, callArg, (*parser).untracedArg)
}

func (p *parser) untracedArg() ast.Arg {
	start := p.start()
	var d ast.ArgData
	switch {
	case p.accept(token.Ellipsis):
		d.Unpack = true
	case p.peek().IsSemiReserved() && p.peekAt(1) == token.Colon:
		d.Name = p.memberName()
		p.next()
		p.requires(token.PHP80, start, featureNamedArguments)
	}
	if !d.Unpack && p.peek() == token.Question {
		if next := p.peekAt(1); next == token.Comma || next == token.RightParen {
			p.next()
			p.requires(token.PHP86, start, featurePartialApplication)
			d.Placeholder = true
			d.Span = p.span(start)
			return p.b.AddArg(d)
		}
	}
	if p.peek() == token.Comma {
		p.unexpected(msgExpected + descExpression)
		d.Value = p.badExpr(p.start())
	} else {
		d.Value = p.expr()
	}
	d.Span = p.span(start)
	return p.b.AddArg(d)
}

func (p *parser) exprList(end token.Kind) ast.Nodes[ast.Expr] {
	exprs := ast.StartNodes[ast.Expr](p.b)
	for p.peek() != end && p.peek() != eof {
		exprs.Add(p.expr())
		if !p.accept(token.Comma) {
			break
		}
	}
	return exprs.Finish()
}

func (p *parser) someExprs() ast.Nodes[ast.Expr] {
	if p.peek() == token.RightParen {
		p.unexpected(msgExpected + descExpression)
	}
	return p.exprList(token.RightParen)
}

func (p *parser) array(short bool) ast.Expr {
	start, faults, target := p.start(), len(p.faults), noTarget
	if short {
		target = p.destructuringTarget()
	}
	end := token.RightBracket
	if !short {
		p.next()
		end = token.RightParen
	}
	p.next()
	items := p.arrayItems(end)
	unclosed := !p.close(end)
	p.settleFaults(faults, target)
	return p.b.AddArray(ast.ArrayData{Short: short, Unclosed: unclosed, Items: items, Span: p.span(start)}).Expr()
}

type arrayFault struct {
	at  ast.Span
	msg string
}

type destructuring uint8

const (
	noTarget destructuring = iota
	assignmentTarget
	listItemTarget
)

func (p *parser) destructuringTarget() destructuring {
	if p.pos == p.listItemAt {
		return listItemTarget
	}
	return assignmentTarget
}

func (p *parser) settleFaults(from int, target destructuring) {
	if len(p.faults) == from {
		return
	}
	switch next := p.peek(); {
	case target != noTarget && next == token.Equals:
	case target == listItemTarget && (next == token.Comma || next == token.RightBracket || next == token.RightParen || next == token.DoubleArrow):
		return
	default:
		p.reportFault(from)
		return
	}
	p.faults = p.faults[:from]
}

func (p *parser) reportFault(from int) {
	if len(p.faults) > from {
		p.errorAt(p.faults[from].at, p.faults[from].msg)
		p.faults = p.faults[:from]
	}
}

func (p *parser) list() ast.Expr {
	start, faults, target := p.start(), len(p.faults), p.destructuringTarget()
	p.next()
	p.expect(token.LeftParen)
	items := p.arrayItems(token.RightParen)
	p.faults = p.faults[:faults]
	p.forgetFrom(start)
	items = p.b.DestructureItems(items)
	p.expect(token.RightParen)
	switch {
	case p.peek() == token.Equals:
	case target == listItemTarget:
		p.outsidePattern(p.span(start), msgListOutsidePattern)
	default:
		p.unexpected(expectedKind(token.Equals))
	}
	return p.b.AddList(ast.ListData{Items: items, Span: p.span(start)}).Expr()
}

func (p *parser) arrayItems(end token.Kind) ast.Nodes[ast.ArrayItem] {
	items := ast.StartNodes[ast.ArrayItem](p.b)
	for p.peek() != end && p.peek() != eof {
		if p.peek() == token.Comma {
			comma := p.next()
			p.outsidePattern(ast.Span{Start: comma.Start, End: comma.End}, msgEmptyArrayElement)
			items.Add(ast.ArrayItem{})
			continue
		}
		items.Add(p.arrayItem())
		if !p.accept(token.Comma) {
			break
		}
	}
	return items.Finish()
}

func (p *parser) arrayItem() ast.ArrayItem {
	if !p.incremental() {
		return p.untracedArrayItem()
	}
	return traced(p, callArrayItem, (*parser).untracedArrayItem)
}

func (p *parser) untracedArrayItem() ast.ArrayItem {
	start := p.start()
	var d ast.ArrayItemData
	switch {
	case p.accept(token.Ellipsis):
		d.Unpack = true
		d.Value = p.expr()
	case isAmpersand(p.peek()):
		d.ByRef, d.Value = true, p.referencedItem()
	default:
		faults := len(p.faults)
		p.listItemAt = p.pos
		d.Value = p.expr()
		if p.accept(token.DoubleArrow) {
			p.reportFault(faults)
			d.Key = d.Value
			if isAmpersand(p.peek()) {
				d.ByRef, d.Value = true, p.referencedItem()
				break
			}
			p.listItemAt = p.pos
			d.Value = p.expr()
		}
	}
	d.Span = p.span(start)
	return p.b.AddArrayItem(d)
}

func (p *parser) referencedItem() ast.Expr {
	p.next()
	value := p.variable()
	switch {
	case isCall(value):
		p.outsidePattern(value.Span(), msgCallReference)
	case nullsafe(value):
		p.outsidePattern(value.Span(), msgNullsafeReference)
	default:
		p.writeTo(value)
	}
	return value
}

func (p *parser) outsidePattern(at ast.Span, msg string) {
	p.faults = append(p.faults, arrayFault{at: at, msg: msg})
}

func (p *parser) newExpr() ast.Expr {
	start := p.start()
	p.next()
	if p.peek() == token.Class || p.peek() == token.Attribute || p.peek() == token.Readonly {
		anonymous := p.anonymousClass()
		if args := anonymous.Args(); !args.IsNil() && args.CreatesClosure() {
			p.errorAt(args.Span(), msgNewCallable)
		}
		return p.b.AddNew(ast.NewData{Anonymous: anonymous, Span: p.span(start)}).Expr()
	}
	class := p.classReference()
	var args ast.ArgList
	if p.peek() == token.LeftParen {
		args = p.args()
		if args.CreatesClosure() {
			p.errorAt(args.Span(), msgNewCallable)
		}
	}
	return p.b.AddNew(ast.NewData{Class: class, Args: args, Span: p.span(start)}).Expr()
}

func (p *parser) classReference() ast.Expr {
	start := p.start()
	var e ast.Expr
	switch k := p.peek(); {
	case p.nameTokens() > 0:
		e = p.constFetch(start)
		p.classReferenceName(ast.Narrow[ast.ConstFetch](e).Name())
	case k == token.Static:
		p.next()
		e = p.keywordFetch(start, token.Static)
	case k == token.LeftParen:
		p.next()
		inner := p.expr()
		p.expect(token.RightParen)
		p.requires(token.PHP80, start, featureExpressionClassName)
		p.b.Parenthesize(inner, p.span(start))
		p.classValue(inner)
		return inner
	default:
		e = p.simpleVariable()
	}
	if e.Kind() == ast.KindConstFetch {
		if next := p.peekAt(1); p.peek() != token.DoubleColon || next != token.Variable && next != token.Dollar {
			return e
		}
	}
	for {
		start := e.Span().Start
		switch p.peek() {
		case token.LeftBracket:
			p.next()
			dim := p.expr()
			p.expect(token.RightBracket)
			e = p.b.AddArrayDimFetch(ast.ArrayDimFetchData{Array: e, Dim: dim, Span: p.span(start)}).Expr()
		case token.LeftBrace:
			if !p.braceOffsets() {
				return e
			}
			e = p.braceOffset(e, start)
		case token.ObjectOperator, token.NullsafeObjectOperator:
			nullsafe := p.next().Kind == token.NullsafeObjectOperator
			e = p.propertyFetch(e, p.memberAccessName(), nullsafe, start)
		case token.DoubleColon:
			p.next()
			name := p.simpleVariable()
			e = p.b.AddStaticPropertyFetch(ast.StaticPropertyFetchData{Class: e, Name: name, Span: p.span(start)}).Expr()
		default:
			return e
		}
	}
}

func (p *parser) attributedClosure(start uint32, attrs ast.Nodes[ast.AttributeGroup]) ast.Expr {
	static := p.accept(token.Static)
	if k := p.peek(); k == token.Function || k == token.Fn {
		return p.closure(start, attrs, static)
	}
	p.unexpected(msgExpected + descClosureAfterAttrs)
	return p.b.AddBadExpr(ast.BadExprData{Span: p.span(start), Attrs: attrs}).Expr()
}

func (p *parser) closure(start uint32, attrs ast.Nodes[ast.AttributeGroup], static bool) ast.Expr {
	arrow := p.next().Kind == token.Fn
	byRef := false
	if isAmpersand(p.peek()) {
		p.next()
		byRef = true
	}
	params := p.params()
	p.noPromotion(params)
	for _, param := range params.All() {
		p.reboundType(param.Type())
	}
	if arrow {
		returnType := p.returnType()
		p.reboundType(returnType)
		if p.isType(returnType, token.TextNever) {
			p.requiresAt(token.PHP82, returnType.Span(), featureNeverArrow)
		}
		p.expect(token.DoubleArrow)
		body := p.expr()
		if byRef {
			p.nullsafeResult(body)
		}
		return p.b.AddArrowFunction(ast.ArrowFunctionData{Attrs: attrs, Static: static, ByRef: byRef, Params: params, ReturnType: returnType, Body: body, Span: p.span(start)}).Expr()
	}
	var uses ast.Nodes[ast.ClosureUse]
	if p.accept(token.Use) {
		uses = p.closureUses()
	}
	returnType := p.returnType()
	p.reboundType(returnType)
	body := p.functionBody(uses)
	if byRef {
		p.nullsafeResults(body)
	}
	return p.b.AddClosure(ast.ClosureData{Attrs: attrs, Static: static, ByRef: byRef, Params: params, Uses: uses, ReturnType: returnType, Body: body, Span: p.span(start)}).Expr()
}

func (p *parser) exitArgs() ast.ArgList {
	args := p.args()
	if p.version >= token.PHP84 {
		return args
	}
	list := args.Args()
	single := list.Len() == 0 || list.Len() == 1 && list.At(0).Name().IsNil() && !list.At(0).Unpack()
	if args.CreatesClosure() || !single || p.toks[p.pos-2].Kind == token.Comma {
		p.requiresAt(token.PHP84, args.Span(), featureExitArguments)
	}
	return args
}

func (p *parser) closureUses() ast.Nodes[ast.ClosureUse] {
	p.expect(token.LeftParen)
	uses := ast.StartNodes[ast.ClosureUse](p.b)
	for p.peek() != token.RightParen && p.peek() != eof {
		useStart := p.start()
		var d ast.ClosureUseData
		if isAmpersand(p.peek()) {
			p.next()
			d.ByRef = true
		}
		varStart := p.start()
		if p.expect(token.Variable) {
			d.Var = p.b.AddVariable(ast.VariableData{Span: p.span(varStart)})
		}
		d.Span = p.span(useStart)
		uses.Add(p.b.AddClosureUse(d))
		if !p.trailingComma(featureTrailingCommaUses) {
			break
		}
	}
	list := uses.Finish()
	p.expect(token.RightParen)
	return list
}

func (p *parser) match() ast.Expr {
	start := p.start()
	p.next()
	subject := p.parenthesized()
	p.expect(token.LeftBrace)
	arms := ast.StartNodes[ast.MatchArm](p.b)
	hasDefault := false
	for p.peek() != token.RightBrace && p.peek() != eof {
		armStart := p.start()
		var conds ast.Nodes[ast.Expr]
		if p.peek() == token.Default {
			keyword := p.next()
			if hasDefault {
				p.errorAt(ast.Span{Start: keyword.Start, End: keyword.End}, msgRepeatedDefaultArm)
			}
			hasDefault = true
			p.accept(token.Comma)
		} else {
			conds = p.exprList(token.DoubleArrow)
		}
		p.expect(token.DoubleArrow)
		body := p.expr()
		arms.Add(p.b.AddMatchArm(ast.MatchArmData{Conds: conds, Body: body, Span: p.span(armStart)}))
		if !p.accept(token.Comma) {
			break
		}
	}
	list := arms.Finish()
	p.expect(token.RightBrace)
	return p.b.AddMatch(ast.MatchData{Subject: subject, Arms: list, Span: p.span(start)}).Expr()
}

func (p *parser) interpolated(open, close token.Kind) ast.Expr {
	start, first := p.start(), p.pos
	opening := p.next()
	escaped := !opening.OpensNowdoc(p.src)
	parts := ast.StartNodes[ast.Expr](p.b)
	for k := p.peek(); k != close && k != eof; k = p.peek() {
		partStart := p.start()
		switch k {
		case token.EncapsedAndWhitespace:
			t := p.next()
			if escaped {
				p.escapes(t)
			}
			parts.Add(p.b.AddStringPart(ast.StringPartData{Span: p.span(partStart)}).Expr())
		case token.Variable:
			parts.Add(p.variableInString())
		case token.CurlyOpen:
			p.next()
			parts.Add(p.expr())
			p.expect(token.RightBrace)
		case token.DollarOpenCurlyBraces:
			p.next()
			parts.Add(p.dollarBraces(partStart))
		default:
			p.unexpected(msgExpected + descStringContent)
			p.next()
		}
	}
	list := parts.Finish()
	if p.peek() == eof {
		p.unterminatedAt(ast.Span{Start: opening.Start, End: opening.End}, lexer.UnterminatedString.Message())
	} else {
		p.expect(close)
		if e, ok := lexer.HeredocError(p.src, p.toks[first:p.pos]); ok {
			p.lexical(e)
		}
	}
	return p.b.AddInterpolatedString(ast.InterpolatedStringData{Token: open, Parts: list, Span: p.span(start)}).Expr()
}

func (p *parser) variableInString() ast.Expr {
	start := p.start()
	p.next()
	e := p.b.AddVariable(ast.VariableData{Span: p.span(start)}).Expr()
	switch p.peek() {
	case token.LeftBracket:
		p.next()
		dimStart := p.start()
		var dim ast.Expr
		switch k := p.peek(); k {
		case token.Identifier, token.NumString:
			p.next()
			dim = p.literal(k, dimStart)
		case token.Minus:
			p.next()
			p.expect(token.NumString)
			dim = p.literal(token.NumString, dimStart)
		case token.Variable:
			p.next()
			dim = p.b.AddVariable(ast.VariableData{Span: p.span(dimStart)}).Expr()
		default:
			p.unexpected(msgExpected + descArrayOffset)
		}
		p.expect(token.RightBracket)
		e = p.b.AddArrayDimFetch(ast.ArrayDimFetchData{Array: e, Dim: dim, Span: p.span(start)}).Expr()
	case token.ObjectOperator, token.NullsafeObjectOperator:
		nullsafe := p.next().Kind == token.NullsafeObjectOperator
		nameStart := p.start()
		p.expect(token.Identifier)
		e = p.propertyFetch(e, p.identifierExpr(nameStart), nullsafe, start)
	}
	return e
}

func (p *parser) dollarBraces(start uint32) ast.Expr {
	if p.peek() == token.StringVarname {
		nameStart := p.start()
		p.next()
		name := p.literal(token.StringVarname, nameStart)
		if p.accept(token.LeftBracket) {
			dim := p.expr()
			p.expect(token.RightBracket)
			p.expect(token.RightBrace)
			array := p.b.AddVariableVariable(ast.VariableVariableData{Name: name, Span: name.Span()}).Expr()
			return p.b.AddArrayDimFetch(ast.ArrayDimFetchData{Array: array, Dim: dim, Span: p.span(start)}).Expr()
		}
		p.expect(token.RightBrace)
		return p.variableVariableOf(name, start)
	}
	name := p.expr()
	p.expect(token.RightBrace)
	return p.variableVariableOf(name, start)
}
