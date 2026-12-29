package parser

import (
	"fmt"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

type constScope uint8

const (
	inMember constScope = iota
	inInitializer
	inAttribute
)

func (p *parser) constExpr(e ast.Expr, scope constScope) {
	if e.IsNil() {
		return
	}
	switch e.Kind() {
	case ast.KindLiteral, ast.KindMagicConst, ast.KindConstFetch, ast.KindIdentifierExpr, ast.KindStringPart, ast.KindBadExpr:
	case ast.KindInterpolatedString:
		p.constString(ast.Narrow[ast.InterpolatedString](e), scope)
	case ast.KindArray:
		p.constArray(ast.Narrow[ast.Array](e), scope)
	case ast.KindUnary:
		p.constUnary(ast.Narrow[ast.Unary](e), scope)
	case ast.KindBinary:
		p.constBinary(ast.Narrow[ast.Binary](e), scope)
	case ast.KindTernary:
		ternary := ast.Narrow[ast.Ternary](e)
		p.constExpr(ternary.Cond(), scope)
		p.constExpr(ternary.Then(), scope)
		p.constExpr(ternary.Else(), scope)
	case ast.KindArrayDimFetch:
		fetch := ast.Narrow[ast.ArrayDimFetch](e)
		if fetch.Dim().IsNil() {
			p.errorAt(fetch.Span(), msgAppendRead)
		}
		p.constExpr(fetch.Array(), scope)
		p.constExpr(fetch.Dim(), scope)
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](e)
		p.requiresAt(token.PHP82, e.Span(), featureConstPropertyFetch)
		p.constExpr(fetch.Object(), scope)
		p.constExpr(fetch.Name(), scope)
	case ast.KindClassConstFetch:
		fetch := ast.Narrow[ast.ClassConstFetch](e)
		folded := constantsRead
		if token.EqualFoldASCII(fetch.Name().Span().Text(p.src), token.TextClass) {
			folded = literalsJoined
		}
		p.constClass(fetch.Class(), folded)
		p.constExpr(fetch.Name(), scope)
	case ast.KindNew:
		p.constNew(ast.Narrow[ast.New](e), scope)
	case ast.KindCast:
		cast := ast.Narrow[ast.Cast](e)
		p.requiresAt(token.PHP85, e.Span(), featureConstCasts)
		if scope == inMember && cast.Token() == token.ObjectCast {
			p.errorAt(e.Span(), msgObjectCastInMember)
		}
		p.constExpr(cast.Operand(), scope)
	case ast.KindClosure:
		closure := ast.Narrow[ast.Closure](e)
		p.constClosure(e, closure.Static() && closure.Uses().Len() == 0)
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		p.constCallable(e, call.Args(), call.Callee(), scope)
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		p.constClass(call.Class(), literalsJoined)
		p.constCallable(e, call.Args(), call.Name(), scope)
	default:
		p.errorAt(e.Span(), msgNotConstant)
	}
}

func (p *parser) constString(s ast.InterpolatedString, scope constScope) {
	if s.Token() == token.Backtick {
		p.errorAt(s.Span(), msgNotConstant)
		return
	}
	for _, part := range s.Parts().All() {
		p.constExpr(part, scope)
	}
}

func (p *parser) constArray(a ast.Array, scope constScope) {
	for _, item := range a.Items().All() {
		switch {
		case item.IsNil():
		case item.ByRef():
			p.errorAt(item.Span(), msgNotConstant)
		default:
			p.constExpr(item.Key(), scope)
			p.constExpr(item.Value(), scope)
		}
	}
}

func (p *parser) constUnary(u ast.Unary, scope constScope) {
	switch u.Op() {
	case token.Plus, token.Minus, token.Tilde, token.Bang:
		p.constExpr(u.Operand(), scope)
	default:
		p.errorAt(u.Span(), msgNotConstant)
	}
}

func (p *parser) constBinary(b ast.Binary, scope constScope) {
	if b.Op() == token.Pipe {
		p.errorAt(b.Span(), msgNotConstant)
		return
	}
	p.constExpr(b.Left(), scope)
	p.constExpr(b.Right(), scope)
}

// folding is how much of an expression PHP has worked out by the time it asks for
// the name of a class: before a call or ::class, before new, and before any other
// constant.
type folding uint8

const (
	literalsJoined folding = iota
	operatorsApplied
	constantsRead
)

func (p *parser) constClass(class ast.Expr, before folding) {
	fetch, named := ast.As[ast.ConstFetch](class)
	named = named && !class.Parenthesized()
	switch {
	case class.Kind() == ast.KindBadExpr:
	case named && fetch.Name().Token() == token.Static:
		p.errorAt(class.Span(), msgStaticInConst)
	case !named && !p.folds(class, before):
		p.errorAt(class.Span(), msgDynamicConstClass)
	}
}

// folds tells whether PHP knows the value. It reads some constants and not others,
// depending on where they are declared, so constantsRead takes each of them.
func (p *parser) folds(e ast.Expr, by folding) bool {
	if p.compiled(e) != compiledLater {
		return true
	}
	if by == literalsJoined {
		return false
	}
	switch e.Kind() {
	case ast.KindMagicConst:
		return true
	case ast.KindConstFetch:
		return by == constantsRead
	case ast.KindClassConstFetch:
		fetch := ast.Narrow[ast.ClassConstFetch](e)
		class, named := ast.As[ast.ConstFetch](fetch.Class())
		if !named || class.Parenthesized() || class.Name().Token() == token.Static {
			return false
		}
		return by == constantsRead || token.EqualFoldASCII(fetch.Name().Span().Text(p.src), token.TextClass)
	case ast.KindUnary:
		return p.folds(ast.Narrow[ast.Unary](e).Operand(), by)
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return p.folds(b.Left(), by) && (b.Op() == token.Coalesce || p.folds(b.Right(), by))
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		return p.folds(t.Cond(), by) && (t.Then().IsNil() || p.folds(t.Then(), by) || p.folds(t.Else(), by))
	case ast.KindArray:
		for _, item := range ast.Narrow[ast.Array](e).Items().All() {
			if !item.IsNil() && (!p.folds(item.Value(), by) || !item.Key().IsNil() && !p.folds(item.Key(), by)) {
				return false
			}
		}
		return true
	case ast.KindArrayDimFetch:
		fetch := ast.Narrow[ast.ArrayDimFetch](e)
		return !fetch.Dim().IsNil() && p.folds(fetch.Array(), by) && p.folds(fetch.Dim(), by)
	}
	return false
}

func (p *parser) constNew(n ast.New, scope constScope) {
	switch {
	case p.version < token.PHP81:
		p.requiresAt(token.PHP81, n.Span(), featureNewInInitializers)
		return
	case scope == inMember:
		p.errorAt(n.Span(), msgNewInMember)
		return
	case !n.Anonymous().IsNil():
		p.errorAt(n.Span(), msgAnonymousInConst)
		return
	}
	p.constClass(n.Class(), operatorsApplied)
	if n.Args().IsNil() {
		return
	}
	for _, arg := range n.Args().Args().All() {
		if arg.Unpack() {
			p.errorAt(arg.Span(), msgUnpackInConst)
			continue
		}
		p.constExpr(arg.Value(), scope)
	}
}

func (p *parser) constClosure(e ast.Expr, independent bool) {
	if p.version >= token.PHP85 && !independent {
		p.errorAt(e.Span(), msgClosureInConst)
		return
	}
	p.requiresAt(token.PHP85, e.Span(), featureConstClosures)
}

func (p *parser) constCallable(e ast.Expr, args ast.ArgList, name ast.Expr, scope constScope) {
	switch {
	case !args.CreatesClosure() || name.Parenthesized() || name.Kind() != ast.KindConstFetch && name.Kind() != ast.KindIdentifierExpr && name.Kind() != ast.KindLiteral:
		p.errorAt(e.Span(), msgNotConstant)
		return
	case p.version < token.PHP85:
		p.requiresAt(token.PHP85, e.Span(), featureConstClosures)
		return
	}
	for _, arg := range args.Args().All() {
		p.constExpr(arg.Value(), scope)
	}
}

func (p *parser) attributeArgs(args ast.ArgList) {
	if args.CreatesClosure() {
		p.errorAt(args.Span(), msgCallableAttribute)
		return
	}
	for i, arg := range args.Args().All() {
		if arg.Unpack() {
			p.errorAt(arg.Span(), msgUnpackInAttribute)
			continue
		}
		if name := arg.Name(); !name.IsNil() && p.namedBefore(args.Args(), i, name) {
			p.errorAt(name.Span(), fmt.Sprintf(msgRepeatedNamedArgument, name.Span().Text(p.src)))
		}
		p.constExpr(arg.Value(), inAttribute)
	}
}

func (p *parser) namedBefore(args ast.Nodes[ast.Arg], end int, name ast.Identifier) bool {
	for i := range end {
		if other := args.At(i).Name(); !other.IsNil() && other.Span().Text(p.src) == name.Span().Text(p.src) {
			return true
		}
	}
	return false
}

type compiled uint8

const (
	compiledLater compiled = iota
	compiledString
	compiledNumber
	compiledOther
)

func (p *parser) classValue(class ast.Expr) {
	if p.compiled(class) >= compiledNumber {
		p.errorAt(class.Span(), msgValueAsClass)
	}
}

func (p *parser) compiled(e ast.Expr) compiled {
	switch e.Kind() {
	case ast.KindLiteral:
		if ast.Narrow[ast.Literal](e).Token() == token.ConstantString {
			return compiledString
		}
		return compiledNumber
	case ast.KindConstFetch:
		if token.IsSpecialConstant(ast.Narrow[ast.ConstFetch](e).Name().Span().Text(p.src)) {
			return compiledOther
		}
	case ast.KindUnary:
		return p.compiledUnary(ast.Narrow[ast.Unary](e))
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		if b.Op() == token.Dot && p.compiled(b.Left()) == compiledString && p.compiled(b.Right()) == compiledString {
			return compiledString
		}
	case ast.KindArray:
		for _, item := range ast.Narrow[ast.Array](e).Items().All() {
			if item.Unpack() || item.ByRef() || p.compiled(item.Value()) == compiledLater || !item.Key().IsNil() && p.compiled(item.Key()) == compiledLater {
				return compiledLater
			}
		}
		return compiledOther
	}
	return compiledLater
}

func (p *parser) compiledUnary(u ast.Unary) compiled {
	switch operand := p.compiled(u.Operand()); u.Op() {
	case token.Bang:
		if operand != compiledLater {
			return compiledOther
		}
	case token.Plus, token.Minus, token.Tilde:
		if operand == compiledNumber {
			return compiledNumber
		}
	}
	return compiledLater
}
