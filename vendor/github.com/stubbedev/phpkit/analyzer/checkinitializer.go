package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
)

func (a *Analyzer) initializer(e ast.Expr, function string) {
	if e.IsNil() || a.literalInitializer(e) {
		return
	}
	a.outsideBodies(function, func(s *scope) { a.expr(e, s) })
}

func (a *Analyzer) literalInitializer(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindLiteral:
		return true
	case ast.KindConstFetch:
		_, keyword := codex.KeywordConstant(a.arena, e.Span().Text(a.src.Text))
		return keyword
	case ast.KindUnary:
		return ast.Narrow[ast.Unary](e).Operand().Kind() == ast.KindLiteral
	case ast.KindArray:
		items := ast.Narrow[ast.Array](e).Items()
		for _, item := range items.All() {
			if item.IsNil() || item.Unpack() || !literalKeyed(item) || !a.literalInitializer(item.Value()) {
				return false
			}
		}
		return !a.repeatsKeyText(items)
	}
	return false
}

func literalKeyed(item ast.ArrayItem) bool {
	key, literal := ast.As[ast.Literal](item.Key())
	return item.Key().IsNil() || literal && key.Token() != token.FloatLiteral
}

func (a *Analyzer) paramInitializers(params ast.Nodes[ast.Param], function string) {
	for _, p := range params.All() {
		a.initializer(p.Default(), function)
	}
}

func (a *Analyzer) memberInitializers(m ast.Member) {
	switch m.Kind() {
	case ast.KindClassConst:
		for _, item := range ast.Narrow[ast.ClassConst](m).Items().All() {
			a.initializer(item.Value(), token.TextNone)
		}
	case ast.KindEnumCase:
		a.initializer(ast.Narrow[ast.EnumCase](m).Value(), token.TextNone)
	case ast.KindProperty:
		for _, item := range ast.Narrow[ast.Property](m).Items().All() {
			a.initializer(item.Default(), token.TextNone)
		}
	case ast.KindMethod:
		method := ast.Narrow[ast.Method](m)
		a.paramInitializers(method.Params(), method.Name().Span().Text(a.src.Text))
	}
}
