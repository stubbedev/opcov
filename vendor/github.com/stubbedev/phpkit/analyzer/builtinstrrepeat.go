package analyzer

import (
	"math"
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	repeatedTextArg   = 0
	repeatedTimesArg  = 1
	repeatedTextLimit = 1024
)

func strRepeat(c Call) (types.Type, bool) {
	text, okText := c.arg(repeatedTextArg)
	count, okCount := c.arg(repeatedTimesArg)
	if !okText || !okCount {
		return types.Type{}, false
	}
	times, bounded := intBounds(count)
	if !bounded {
		times = types.Range{}
	}
	if negativeCount(count) {
		return c.refused(c.Arena.Null()), true
	}
	if repeated, ok := repeatedTexts(c.Arena, text, count); ok {
		return repeated, true
	}
	flags, ok := types.StringFlagsOf(text)
	if !ok {
		return types.Type{}, false
	}
	if times.HasMax && times.Max == 0 || allAtoms(text, isEmptyText) {
		return c.Arena.StringLit(token.TextNone), true
	}
	return c.Arena.String(repeatedFlags(text, flags, times)), true
}

func repeatedTexts(ar *types.Arena, text, count types.Type) (types.Type, bool) {
	if text.NumAtoms()*count.NumAtoms() > pairedAtomsLimit || !allAtoms(text, constantText) || !allAtoms(count, isIntLit) || !allAtoms(count, nonNegative) {
		return types.Type{}, false
	}
	var buf [pairedAtomsLimit]types.Type
	texts := buf[:0]
	for atom := range text.Atoms() {
		value, _ := atom.StringValue()
		for times := range count.Atoms() {
			most := int64(math.MaxInt32)
			if value != token.TextNone {
				most = int64(repeatedTextLimit / len(value))
			}
			if times.IntValue() > most {
				return types.Type{}, false
			}
			texts = append(texts, ar.StringLit(strings.Repeat(value, int(times.IntValue()))))
		}
	}
	return ar.Union(texts...), true
}

func repeatedFlags(text types.Type, flags types.StringFlags, times types.Range) types.StringFlags {
	repeated := flags & (types.Literal | types.Lowercase | types.Uppercase)
	if !times.HasMin || times.Min <= 0 {
		return repeated
	}
	repeated |= flags & types.NonEmpty
	if flags&types.NonFalsy != 0 || flags&types.NonEmpty != 0 && times.Min > 1 {
		repeated |= types.NonFalsy
	}
	if allAtoms(text, isDigits) {
		repeated |= types.Numeric
	}
	return repeated
}

func isEmptyText(atom types.Type) bool {
	return atom.Kind() == types.KindStringLit && atom.Literal() == token.TextNone
}

func isDigits(atom types.Type) bool {
	return atom.Kind() == types.KindStringLit && atom.Literal() != token.TextNone && strings.Trim(atom.Literal(), types.DecimalDigits) == token.TextNone
}
