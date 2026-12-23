package analyzer

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionDate = "date"
	methodFormat = "format"

	formatDay           = "d"
	formatDayPlain      = "j"
	formatWeekday       = "N"
	formatWeekdayZero   = "w"
	formatMonth         = "m"
	formatMonthPlain    = "n"
	formatMonthLength   = "t"
	formatLeapYear      = "L"
	formatHalfDay       = "h"
	formatHalfDayPlain  = "g"
	formatHour          = "H"
	formatHourPlain     = "G"
	formatSummerTime    = "I"
	formatMicroseconds  = "u"
	formatMilliseconds  = "v"
	formatMeridiem      = "a"
	formatMeridiemUpper = "A"
	formatSuffix        = "S"
	formatDayShort      = "D"
	formatDayName       = "l"
	formatMonthShort    = "M"
	formatMonthName     = "F"

	digitsPlain  = "%d"
	digitsPadded = "%02d"

	fractionSeparator = "."
	noMicroseconds    = "000000"
	noMilliseconds    = "000"
	meridiems         = "am pm"
	meridiemsUpper    = "AM PM"
	daySuffixes       = "st nd rd th"
	dayShorts         = "Mon Tue Wed Thu Fri Sat Sun"
	dayNames          = "Monday Tuesday Wednesday Thursday Friday Saturday Sunday"
	monthShorts       = "Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec"
	monthNames        = "January February March April May June July August September October November December"

	numericFormats  = "djNwzWmntLoYyxXBgGhHisuvIUZ0123456789"
	replacedFormats = "djNwzWmntLoYyxXBgGhHisuvIUZDlSFMaAeTPOpcr\\"
)

type numberedField struct {
	low, high int
	digits    string
}

var (
	numberedFields = map[string]numberedField{
		formatDay:          {1, 31, digitsPadded},
		formatDayPlain:     {1, 31, digitsPlain},
		formatWeekday:      {1, 7, digitsPlain},
		formatWeekdayZero:  {0, 6, digitsPlain},
		formatMonth:        {1, 12, digitsPadded},
		formatMonthPlain:   {1, 12, digitsPlain},
		formatMonthLength:  {28, 31, digitsPlain},
		formatLeapYear:     {0, 1, digitsPlain},
		formatHalfDay:      {1, 12, digitsPadded},
		formatHalfDayPlain: {1, 12, digitsPlain},
		formatHour:         {0, 23, digitsPadded},
		formatHourPlain:    {0, 23, digitsPlain},
		formatSummerTime:   {0, 1, digitsPlain},
	}
	namedFields = map[string]string{
		formatMeridiem:      meridiems,
		formatMeridiemUpper: meridiemsUpper,
		formatSuffix:        daySuffixes,
		formatDayShort:      dayShorts,
		formatDayName:       dayNames,
		formatMonthShort:    monthShorts,
		formatMonthName:     monthNames,
	}
	wholeSecondFields = map[string]string{
		formatMicroseconds: noMicroseconds,
		formatMilliseconds: noMilliseconds,
	}
)

type dateReturning struct{}

func (dateReturning) Callees() []Callee {
	return []Callee{
		{Class: token.TextDateTimeInterface, Name: methodFormat},
		{Class: token.TextDateTimeInterface, Name: methodModify},
	}
}

func (dateReturning) ReturnType(c Call) (types.Type, bool) {
	if strings.EqualFold(c.Callee.Name, methodModify) {
		return modifiedDate(c), true
	}
	return formattedDate(c, func(string) (string, bool) { return token.TextNone, false })
}

func modifiedDate(c Call) types.Type {
	if c.from.cb.Version() >= token.PHP83 {
		return c.from.filter(c.Returns, isObject)
	}
	return c.Arena.Benevolent(c.Returns)
}

func formattedTimestamp(c Call) (types.Type, bool) {
	return formattedDate(c, func(format string) (string, bool) {
		value, ok := wholeSecondFields[format]
		return value, ok
	})
}

func formattedDate(c Call, fixed func(format string) (string, bool)) (types.Type, bool) {
	t, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	var buf [literalBuffer]string
	formats, ok := literalStrings(buf[:0], t)
	if !ok {
		flags, _ := types.StringFlagsOf(t)
		return c.Arena.String(flags & types.NonEmpty), true
	}
	var values []types.Type
	for _, format := range formats {
		if value, ok := fixed(format); ok {
			values = append(values, c.Arena.StringLit(value))
			continue
		}
		values = appendFormatted(values, c.Arena, format)
	}
	return c.Arena.Union(values...), true
}

func appendFormatted(values []types.Type, ar *types.Arena, format string) []types.Type {
	if field, ok := numberedFields[format]; ok {
		for n := field.low; n <= field.high; n++ {
			values = append(values, ar.StringLit(fmt.Sprintf(field.digits, n)))
		}
		return values
	}
	if names, ok := namedFields[format]; ok {
		for name := range strings.FieldsSeq(names) {
			values = append(values, ar.StringLit(name))
		}
		return values
	}
	switch {
	case format == formatMicroseconds, format == formatMilliseconds:
		return append(values, ar.String(types.NonFalsy|types.NonEmpty|types.Numeric))
	case !strings.ContainsAny(format, replacedFormats):
		return append(values, ar.StringLit(format))
	case numericDate(format):
		return append(values, ar.String(types.NonEmpty|types.Numeric))
	}
	return append(values, ar.String(types.NonEmpty|types.NonFalsy))
}

func numericDate(format string) bool {
	whole, fraction, _ := strings.Cut(format, fractionSeparator)
	return strings.Trim(whole, numericFormats) == token.TextNone && strings.Trim(fraction, numericFormats) == token.TextNone
}
