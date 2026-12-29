package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionStristr       = "stristr"
	functionStrchr        = "strchr"
	functionStrrchr       = "strrchr"
	functionMbStristr     = "mb_stristr"
	functionMbStrchr      = "mb_strchr"
	functionMbStrrchr     = "mb_strrchr"
	functionMbConvertCase = "mb_convert_case"
	functionMbConvertKana = "mb_convert_kana"
	functionTrim          = "trim"
	functionLtrim         = "ltrim"
	functionRtrim         = "rtrim"
	functionChop          = "chop"
	functionMbTrim        = "mb_trim"
	functionMbLtrim       = "mb_ltrim"
	functionMbRtrim       = "mb_rtrim"
)

type excerpt uint8

const (
	excerptPart excerpt = iota + 1
	excerptTrimmed
)

var excerptFunctions = map[string]excerpt{
	functionSubstr: excerptPart, functionStrstr: excerptPart, functionStristr: excerptPart, functionStrchr: excerptPart, functionStrrchr: excerptPart,
	functionMbSubstr: excerptPart, functionMbStrstr: excerptPart, functionMbStristr: excerptPart, functionMbStrchr: excerptPart, functionMbStrrchr: excerptPart,
	functionStrToLower: excerptPart, functionStrToUpper: excerptPart, functionUcfirst: excerptPart, functionLcfirst: excerptPart, functionUcwords: excerptPart,
	functionMbStrToLower: excerptPart, functionMbStrToUpper: excerptPart, functionMbUcfirst: excerptPart, functionMbLcfirst: excerptPart,
	functionMbConvertCase: excerptPart, functionMbConvertKana: excerptPart,
	functionTrim: excerptTrimmed, functionLtrim: excerptTrimmed, functionRtrim: excerptTrimmed, functionChop: excerptTrimmed,
	functionMbTrim: excerptTrimmed, functionMbLtrim: excerptTrimmed, functionMbRtrim: excerptTrimmed,
}

// excerpted gives the text that a call returns a part of, or a variation: that of an empty text
// is empty, if the call gives a string at all.
func (a *Analyzer) excerpted(e ast.Expr, s *scope) (text ast.Expr, name string, ok bool) {
	name, args, ok := a.calledFunction(e)
	if !ok || excerptFunctions[name] == 0 || args.Args().Len() == 0 {
		return ast.Expr{}, token.TextNone, false
	}
	text = args.Args().At(0).Value()
	return text, name, a.refinable(text) && a.allOf(a.quietly(text, s).typ, stringLike) && a.allOf(a.quietly(e, s).typ, stringLike)
}

// narrowExcerpt learns from a part of a text that is not empty that the text is not.
func (a *Analyzer) narrowExcerpt(b ast.Binary, s *scope, positive bool) {
	text, _, ok := a.excerpted(b.Left(), s)
	other := b.Right()
	if !ok {
		if text, _, ok = a.excerpted(b.Right(), s); !ok {
			return
		}
		other = b.Left()
	}
	if a.leavesText(other, positive, s) {
		a.refine(text, s, refinement{removed: a.arena.StringLit(token.TextNone)})
	}
}

// narrowCastText learns from a value whose text is not empty that it is none of those that have
// an empty one.
func (a *Analyzer) narrowCastText(b ast.Binary, s *scope, positive bool) {
	text, other := b.Left(), b.Right()
	if text.Kind() != ast.KindCast {
		text, other = other, text
	}
	c, ok := ast.As[ast.Cast](text)
	if !ok || c.Token() != token.StringCast || !a.refinable(c.Operand()) || !a.leavesText(other, positive, s) {
		return
	}
	a.refine(c.Operand(), s, refinement{removed: a.arena.Union(a.arena.StringLit(token.TextNone), a.arena.False(), a.arena.Null())})
}

// leavesText tells whether a text that equals another value, or does not, is not empty.
func (a *Analyzer) leavesText(other ast.Expr, equals bool, s *scope) bool {
	held, empty := a.quietly(other, s).typ, a.arena.StringLit(token.TextNone)
	return equals && a.allOf(held, stringLike) && a.check.Disjoint(held, empty) || !equals && types.Equal(held, empty)
}

func (a *Analyzer) narrowTruthyExcerpt(call ast.Expr, s *scope) {
	text, name, ok := a.excerpted(call, s)
	switch {
	case !ok:
	case name == functionMbConvertKana:
		a.refine(text, s, refinement{removed: a.arena.StringLit(token.TextNone)})
	default:
		a.refine(text, s, refinement{to: a.arena.String(types.NonFalsy)})
	}
}

func (a *Analyzer) forgetful(call ast.Expr, value types.Type, positive bool) bool {
	name, _, ok := a.calledFunction(call)
	if !ok {
		return false
	}
	text, held := value.StringValue()
	empty := held && text == token.TextNone
	switch excerptFunctions[strings.ToLower(name)] {
	case excerptPart:
		return !empty
	case excerptTrimmed:
		return empty && !positive
	}
	return false
}
