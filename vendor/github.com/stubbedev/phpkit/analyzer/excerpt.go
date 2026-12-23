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
