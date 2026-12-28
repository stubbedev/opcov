package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionDateIntervalFormat = "date_interval_format"

	intervalPlain        = "ymdhisf"
	intervalPadded       = "YMDHIS"
	intervalMicroseconds = 'F'
	intervalDays         = 'a'
	intervalSign         = 'R'
	intervalNegated      = 'r'

	zeroPlain      = "0"
	zeroPadded     = "00"
	sampleNumber   = "17"
	sampleNegative = "-1"
	unknownDays    = "(unknown)"
	positiveSign   = string(rune(token.CharPlus))
	negativeSign   = string(rune(token.CharMinus))

	intervalDaysProperty = dateUnitDays
)

type sampledInterval struct {
	plain, padded, microseconds, days, sign, negated string
}

var sampledIntervals = [...]sampledInterval{
	{zeroPlain, zeroPadded, noMicroseconds, zeroPlain, positiveSign, token.TextNone},
	{sampleNumber, sampleNumber, noMicroseconds, sampleNumber, negativeSign, negativeSign},
	{zeroPlain, zeroPadded, noMicroseconds, zeroPlain, negativeSign, negativeSign},
	{sampleNegative, sampleNegative, sampleNegative, unknownDays, positiveSign, token.TextNone},
}

type intervalReturning struct{}

func (intervalReturning) Callees() []Callee {
	return []Callee{{Class: token.TextDateInterval, Name: methodFormat}}
}

func (intervalReturning) ReturnType(c Call) (types.Type, bool) {
	return formattedInterval(c, c.Receiver, 0)
}

func formattedIntervalArgument(c Call) (types.Type, bool) {
	if len(c.Args) == 0 {
		return types.Type{}, false
	}
	return formattedInterval(c, c.Args[0], 1)
}

func formattedInterval(c Call, interval types.Type, format int) (types.Type, bool) {
	t, ok := c.arg(format)
	if !ok {
		return types.Type{}, false
	}
	var buf [literalBuffer]string
	formats, ok := literalStrings(buf[:0], t)
	if !ok {
		return types.Type{}, false
	}
	days := shapeProperty(interval, intervalDaysProperty)
	counted := !days.IsNil() && c.from.allOf(days, isInt)
	var typeBuf [literalBuffer]types.Type
	values := typeBuf[:0]
	for _, format := range formats {
		values = append(values, intervalText(c.Arena, format, counted))
	}
	return c.Arena.Union(values...), true
}

func intervalText(ar *types.Arena, format string, counted bool) types.Type {
	var texts [len(sampledIntervals)]types.Type
	for i, interval := range sampledIntervals {
		if counted && interval.days == unknownDays {
			interval.days = sampleNumber
		}
		texts[i] = ar.StringLit(interval.format(format))
	}
	if !slices.ContainsFunc(texts[:], func(t types.Type) bool { return !types.Equal(t, texts[0]) }) {
		return texts[0]
	}
	flags, _ := types.StringFlagsOf(ar.Union(texts[:]...))
	return ar.String(flags &^ types.Literal)
}

func (i sampledInterval) format(format string) string {
	var b strings.Builder
	for {
		literal, rest, converts := strings.Cut(format, token.TextPercent)
		b.WriteString(literal)
		if !converts || rest == token.TextNone {
			return b.String()
		}
		b.WriteString(i.converted(rest[:1]))
		format = rest[1:]
	}
}

func (i sampledInterval) converted(specifier string) string {
	switch c := specifier[0]; {
	case strings.IndexByte(intervalPlain, c) >= 0:
		return i.plain
	case strings.IndexByte(intervalPadded, c) >= 0:
		return i.padded
	case c == intervalMicroseconds:
		return i.microseconds
	case c == intervalDays:
		return i.days
	case c == intervalSign:
		return i.sign
	case c == intervalNegated:
		return i.negated
	case c == token.CharPercent:
		return token.TextPercent
	}
	return token.TextPercent + specifier
}
