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
		p.constClass(fetch.Class())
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
		p.constClass(call.Class())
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

func (p *parser) constClass(class ast.Expr) {
	fetch, ok := ast.As[ast.ConstFetch](class)
	switch {
	case class.Kind() == ast.KindBadExpr:
	case !ok:
		p.errorAt(class.Span(), msgDynamicConstClass)
	case fetch.Name().Token() == token.Static:
		p.errorAt(class.Span(), msgStaticInConst)
	}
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
	p.constClass(n.Class())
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
