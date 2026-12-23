package analyzer

import (
	"math"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionMbCheckEncoding     = "mb_check_encoding"
	functionMbScrub             = "mb_scrub"
	functionMbStrcut            = "mb_strcut"
	functionMbStrimwidth        = "mb_strimwidth"
	functionMbStrlen            = "mb_strlen"
	functionMbStrPad            = "mb_str_pad"
	functionMbStrrichr          = "mb_strrichr"
	functionMbStrwidth          = "mb_strwidth"
	functionMbSubstrCount       = "mb_substr_count"
	functionMbPreferredMimeName = "mb_preferred_mime_name"
	functionMbDetectEncoding    = "mb_detect_encoding"
	functionBaseConvert         = "base_convert"
	functionCalDaysInMonth      = "cal_days_in_month"
	functionCalFromJD           = "cal_from_jd"
	functionCalInfo             = "cal_info"
	functionCalToJD             = "cal_to_jd"
	functionEasterDays          = "easter_days"
	functionGetClassMethods     = "get_class_methods"
	functionGetClassVars        = "get_class_vars"
	functionGetParentClass      = "get_parent_class"
	functionLog                 = "log"
	functionMetaphone           = "metaphone"
	functionStrGetCSV           = "str_getcsv"
	functionStrPad              = "str_pad"
	functionStrRepeat           = "str_repeat"
	functionSubstrCount         = "substr_count"
	functionUnixToJD            = "unixtojd"
	functionIconvStrpos         = "iconv_strpos"

	packCodes         = "aAhHcCsSnvlLNViIqQJPfgGdeExXZ@"
	packRepeats       = "0123456789*"
	unpackSeparator   = "/"
	highestCalendar   = 3
	highestMonth      = 12
	highestCaseMode   = 7
	highestCharMode   = 4
	highestCountMode  = 1
	highestPadMode    = 2
	highestWordFormat = 2
	lowestURLPart     = -1
	highestURLPart    = 7
)

type raisedError struct {
	class string
	safe  safeCall
}

// raisedErrors are the errors PHP raises itself in builtins whose
// documentation does not name them.
var raisedErrors = map[string]raisedError{
	functionMbCheckEncoding: encodes(secondArg),
	functionMbChr:           encodes(secondArg),
	functionMbOrd: raises(func(c thrownCall) bool {
		return c.holds(firstArg, nonEmptyText) && c.absentOr(secondArg, knownEncoding)
	}),
	functionMbConvertCase: raises(func(c thrownCall) bool {
		return c.holds(secondArg, withinInts(0, highestCaseMode)) && c.absentOr(thirdArg, knownEncoding)
	}),
	functionMbLcfirst: encodes(secondArg),
	functionMbUcfirst: encodes(secondArg),
	functionMbLtrim:   encodes(thirdArg),
	functionMbRtrim:   encodes(thirdArg),
	functionMbTrim:    encodes(thirdArg),
	functionMbScrub:   encodes(secondArg),
	functionMbStrcut:  encodes(fourthArg),
	functionMbStrimwidth: raises(func(c thrownCall) bool {
		return c.holds(secondArg, isZeroLit) && c.holds(thirdArg, naturalInt) && c.absentOr(fifthArg, knownEncoding)
	}),
	functionMbStristr:  encodes(fourthArg),
	functionMbStrlen:   encodes(secondArg),
	functionMbStrPad:   raises(func(c thrownCall) bool { return padsText(c) && c.absentOr(fifthArg, knownEncoding) }),
	functionMbStrrchr:  encodes(fourthArg),
	functionMbStrrichr: encodes(fourthArg),
	functionMbStrSplit: raises(func(c thrownCall) bool {
		return c.absentOr(secondArg, positiveInt) && c.absentOr(thirdArg, knownEncoding)
	}),
	functionMbStrstr:     encodes(fourthArg),
	functionMbStrToLower: encodes(secondArg),
	functionMbStrToUpper: encodes(secondArg),
	functionMbStrwidth:   encodes(secondArg),
	functionMbSubstrCount: raises(func(c thrownCall) bool {
		return c.holds(secondArg, nonEmptyText) && c.absentOr(thirdArg, knownEncoding)
	}),
	functionMbSubstr:            encodes(fourthArg),
	functionMbPreferredMimeName: encodes(firstArg),
	functionMbDetectEncoding:    encodes(secondArg),
	functionArrayPad:            raises(func(c thrownCall) bool { return c.holds(secondArg, withinInts(-largestPadding, largestPadding)) }),
	functionCalDaysInMonth:      calendarMonthAt(firstArg),
	functionCalToJD:             calendarMonthAt(firstArg),
	functionGetClassMethods:     {token.TextTypeError, func(c thrownCall) bool { return c.holds(firstArg, objectOrClass) }},
	functionGetClassVars:        {token.TextTypeError, func(c thrownCall) bool { return c.holds(firstArg, isClassString) }},
	functionGetParentClass:      {token.TextTypeError, func(c thrownCall) bool { return c.absentOr(firstArg, objectOrClass) }},
	functionImplode:             {token.TextTypeError, joinsArray},
	functionJoin:                {token.TextTypeError, joinsArray},
	functionJSONEncode:          raises(func(c thrownCall) bool { return c.absentOr(thirdArg, withinInts(1, math.MaxInt32)) }),
	functionLog:                 raises(func(c thrownCall) bool { return c.absentOr(secondArg, positiveNumber) }),
	functionPack:                raises(func(c thrownCall) bool { return c.holds(firstArg, packFormat) }),
	functionUnpack:              raises(func(c thrownCall) bool { return c.holds(firstArg, unpackFormat) && c.absentOr(thirdArg, isZeroLit) }),
	functionStrGetCSV: raises(func(c thrownCall) bool {
		return c.absentOr(secondArg, oneByte) && c.absentOr(thirdArg, oneByte) && c.absentOr(fourthArg, atMostOneByte)
	}),
	functionStrPad:      raises(padsText),
	functionStrReplace:  {token.TextTypeError, replacesAlike},
	functionStrIReplace: {token.TextTypeError, replacesAlike},
	functionPregReplace: {token.TextTypeError, replacesAlike},
	functionPregFilter:  {token.TextTypeError, replacesAlike},
	functionStrtr:       {token.TextTypeError, translates},
	functionSubstrCompare: raises(func(c thrownCall) bool {
		return c.holds(thirdArg, isZeroLit) && c.absentOr(fourthArg, nullOr(naturalInt))
	}),
	functionSubstrCount: raises(func(c thrownCall) bool {
		return c.holds(secondArg, nonEmptyText) && c.absentOr(thirdArg, isZeroLit) && len(c.args) <= fourthArg
	}),
	functionSubstrReplace: {token.TextTypeError, func(c thrownCall) bool {
		return c.holds(firstArg, isArray) || c.holds(thirdArg, notArray) && c.absentOr(fourthArg, notArray)
	}},
	functionIconvStrpos: raises(func(c thrownCall) bool { return c.absentOr(thirdArg, isZeroLit) }),
}

func raises(safe safeCall) raisedError { return raisedError{class: token.TextValueError, safe: safe} }

func encodes(at int) raisedError {
	return raises(func(c thrownCall) bool { return c.absentOr(at, knownEncoding) })
}

func calendarAt(at int) raisedError {
	return raises(func(c thrownCall) bool { return c.holds(at, withinInts(0, highestCalendar)) })
}

func calendarMonthAt(at int) raisedError {
	calendar := calendarAt(at)
	return raises(func(c thrownCall) bool { return calendar.safe(c) && c.holds(at+1, withinInts(1, highestMonth)) })
}

func (a *Analyzer) raised(fn codex.Member, args []argument, at ast.Span) {
	if raised, ok := raisedErrors[fn.Name()]; !ok {
		a.raisedByValue(token.TextNone, fn.Name(), args, at)
	} else if a.reports(codes(UncaughtError)) && !(thrownCall{from: a, args: args}).passes(raised.safe) {
		a.provenCaught(a.arena.Named(raised.class, types.Exact), at)
	}
}

// raisedByValue reports the ValueError of a builtin that does not accept every
// value of its native types.
func (a *Analyzer) raisedByValue(class, name string, args []argument, at ast.Span) {
	if !a.reports(codes(UncaughtError)) {
		return
	}
	accepting, ok := codex.Accepting(class, name)
	if !ok || (thrownCall{from: a, args: args}).passes(func(c thrownCall) bool { return c.accepted(accepting) }) {
		return
	}
	a.provenCaught(a.arena.Named(token.TextValueError, types.Exact), at)
}

func (c thrownCall) accepted(accepting codex.Member) bool {
	at := 0
	for p := range accepting.Params() {
		values := c.from.arena.Import(p.DocType())
		if !values.IsNil() && !c.absentOr(at, func(atom types.Type) bool { return c.from.check.Contains(values, atom) }) {
			return false
		}
		at++
	}
	return true
}

func withinInts(low, high int64) func(types.Type) bool {
	return func(atom types.Type) bool {
		r := extent(atom)
		return isInt(atom) && r.Min >= low && r.Max <= high
	}
}

func nullOr(needed func(types.Type) bool) func(types.Type) bool {
	return func(atom types.Type) bool { return isNull(atom) || needed(atom) }
}

func objectOrClass(atom types.Type) bool { return isObject(atom) || isClassString(atom) }

func notArray(atom types.Type) bool { return isScalar(atom) || isNull(atom) }

func joinsArray(c thrownCall) bool {
	if len(c.args) == secondArg {
		return c.holds(firstArg, isArray)
	}
	return c.holds(firstArg, notArray) && c.holds(secondArg, isArray)
}

func positiveNumber(atom types.Type) bool {
	if r, bounded := atom.FloatRange(); bounded && isFloat(atom) {
		return r.Min > 0
	}
	return positiveInt(atom) || atom.Kind() == types.KindFloatLit && atom.FloatValue() > 0
}

func packFormat(atom types.Type) bool {
	return isTextLiteral(atom) && strings.Trim(atom.Literal(), packCodes+packRepeats) == token.TextNone && !strings.ContainsAny(atom.Literal()[:min(1, len(atom.Literal()))], packRepeats)
}

func unpackFormat(atom types.Type) bool {
	if !isTextLiteral(atom) {
		return false
	}
	for part := range strings.SplitSeq(atom.Literal(), unpackSeparator) {
		if part == token.TextNone || strings.IndexByte(packCodes, part[0]) < 0 {
			return false
		}
	}
	return true
}

func oneByte(atom types.Type) bool { return isTextLiteral(atom) && len(atom.Literal()) == 1 }

func atMostOneByte(atom types.Type) bool { return isTextLiteral(atom) && len(atom.Literal()) <= 1 }

func padsText(c thrownCall) bool {
	return c.absentOr(thirdArg, nonEmptyText) && c.absentOr(fourthArg, withinInts(0, highestPadMode))
}

func replacesAlike(c thrownCall) bool {
	return c.holds(secondArg, notArray) || c.holds(firstArg, isArray)
}

func translates(c thrownCall) bool {
	if len(c.args) == thirdArg {
		return c.holds(secondArg, isArray)
	}
	return c.holds(secondArg, notArray)
}
