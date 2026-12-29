package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// truthyLength is the length from which on every string is truthy: '0' is the only falsy one
// that is not empty.
const truthyLength = 2

type measuredText struct {
	text ast.Expr
	// inBytes tells that a length of zero is the empty string, whatever the encoding.
	inBytes bool
}

func (a *Analyzer) measuredText(e ast.Expr, s *scope) (measuredText, bool) {
	name, args, ok := a.calledFunction(e)
	if !ok || name != functionStrlen && name != functionMbStrlen || args.Args().Len() == 0 {
		return measuredText{}, false
	}
	text := args.Args().At(0).Value()
	if !a.refinable(text) || !a.allOf(a.quietly(text, s).typ, stringLike) {
		return measuredText{}, false
	}
	return measuredText{text: text, inBytes: name == functionStrlen}, true
}

func (a *Analyzer) narrowLength(b ast.Binary, s *scope, truthy bool) {
	op, bound := b.Op(), b.Right()
	measured, ok := a.measuredText(b.Left(), s)
	if !ok {
		op, bound = flipped[op], b.Left()
		if measured, ok = a.measuredText(b.Right(), s); !ok {
			return
		}
	}
	if !truthy {
		op = negated[op]
	}
	n := a.quietly(bound, s).typ
	least, ok := intMin(n)
	if !ok {
		return
	}
	switch op {
	case token.GreaterThan:
		a.refineLength(measured, least+1, s)
	case token.IsGreaterOrEqual:
		a.refineLength(measured, least, s)
	case token.IsIdentical, token.IsEqual:
		if n.Kind() == types.KindIntLit && least == 0 {
			a.refineNoLength(measured, s)
			return
		}
		a.refineLength(measured, least, s)
	case token.IsNotIdentical, token.IsNotEqual:
		if n.Kind() == types.KindIntLit && least == 0 {
			a.refineLength(measured, 1, s)
		}
	case token.LessThan:
		if n.Kind() == types.KindIntLit && least == 1 {
			a.refineNoLength(measured, s)
		}
	case token.IsSmallerOrEqual:
		if n.Kind() == types.KindIntLit && least == 0 {
			a.refineNoLength(measured, s)
		}
	}
}

func (a *Analyzer) refineLength(measured measuredText, least int64, s *scope) {
	switch {
	case least >= truthyLength:
		a.refine(measured.text, s, refinement{to: a.arena.String(types.NonFalsy)})
	case least > 0:
		a.refine(measured.text, s, refinement{removed: a.arena.StringLit(token.TextNone)})
	}
}

func (a *Analyzer) refineNoLength(measured measuredText, s *scope) {
	if measured.inBytes {
		a.refine(measured.text, s, refinement{to: a.arena.StringLit(token.TextNone)})
	}
}
