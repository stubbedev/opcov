package analyzer

import (
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionMbCheckEncoding        = "mb_check_encoding"
	functionMbScrub                = "mb_scrub"
	functionMbStrcut               = "mb_strcut"
	functionMbStrimwidth           = "mb_strimwidth"
	functionMbStrlen               = "mb_strlen"
	functionMbStrPad               = "mb_str_pad"
	functionMbStrrichr             = "mb_strrichr"
	functionMbStrwidth             = "mb_strwidth"
	functionMbSubstrCount          = "mb_substr_count"
	functionMbPreferredMimeName    = "mb_preferred_mime_name"
	functionMbDetectEncoding       = "mb_detect_encoding"
	functionBaseConvert            = "base_convert"
	functionCalDaysInMonth         = "cal_days_in_month"
	functionCalFromJD              = "cal_from_jd"
	functionCalInfo                = "cal_info"
	functionCalToJD                = "cal_to_jd"
	functionEasterDays             = "easter_days"
	functionGetClassMethods        = "get_class_methods"
	functionGetClassVars           = "get_class_vars"
	functionGetParentClass         = "get_parent_class"
	functionLog                    = "log"
	functionMetaphone              = "metaphone"
	functionStrGetCSV              = "str_getcsv"
	functionFgetcsv                = "fgetcsv"
	functionFputcsv                = "fputcsv"
	methodSetCSVControl            = "setCsvControl"
	functionStrPad                 = "str_pad"
	functionStrRepeat              = "str_repeat"
	functionSubstrCount            = "substr_count"
	functionUnixToJD               = "unixtojd"
	functionIconvStrpos            = "iconv_strpos"
	functionForwardStaticCall      = "forward_static_call"
	functionSessionSetCookieParams = "session_set_cookie_params"
	functionForwardStaticCallArray = "forward_static_call_array"
	functionNumfmtCreate           = "numfmt_create"
	functionSocketAddrinfoLookup   = "socket_addrinfo_lookup"
	classNumberFormatter           = "NumberFormatter"
	methodCreate                   = "create"
	classRelayTable                = `Relay\Table`
	methodRecordMetrics            = "recordMetrics"
	statsFieldMarks                = "+~="
	mostStatsFields                = 256

	packCodes           = "aAhHcCsSnvlLNViIqQJPfgGdeExXZ@"
	packRepeats         = "0123456789*"
	unpackSeparator     = "/"
	highestCalendar     = 3
	highestMonth        = 12
	highestCaseMode     = 7
	highestCharMode     = 4
	highestCountMode    = 1
	highestPadMode      = 2
	highestWordFormat   = 2
	localeMarks         = "_-@."
	keywordMarks        = "=;"
	localeLanguageNames = "aa ab ae af ak am an ar as av ay az ba be bg bi bm bn bo br bs ca ce ch co cr cs cu cv cy da de dv " +
		"dz ee el en eo es et eu fa ff fi fj fo fr fy ga gd gl gn gu gv ha he hi ho hr ht hu hy hz ia id ie " +
		"ig ii ik in io is it iu iw ja ji jv jw ka kg ki kj kk kl km kn ko kr ks ku kv kw ky la lb lg li ln " +
		"lo lt lu lv mg mh mi mk ml mn mo mr ms mt my na nb nd ne ng nl nn no nr nv ny oc oj om or os pa pi " +
		"pl ps pt qu rm rn ro ru rw sa sc sd se sg sh si sk sl sm sn so sq sr ss st su sv sw ta te tg th ti " +
		"tk tl tn to tr ts tt tw ty ug uk ur uz ve vi vo wa wo xh yi yo za zh zu"
	addressHintNames = "ai_flags ai_socktype ai_protocol ai_family"
	lowestURLPart    = -1
	highestURLPart   = 7
)

var raisedCodes = codes(UncaughtError, UnprovenCall)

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
	functionStrGetCSV:           controlsCSV(secondArg),
	functionFgetcsv:             controlsCSV(thirdArg),
	functionFputcsv:             controlsCSV(thirdArg),
	functionStrPad:              raises(padsText),
	functionStrReplace:          {token.TextTypeError, replacesAlike},
	functionStrIReplace:         {token.TextTypeError, replacesAlike},
	functionPregReplace:         {token.TextTypeError, replacesAlike},
	functionPregFilter:          {token.TextTypeError, replacesAlike},
	functionStrtr:               {token.TextTypeError, translates},
	functionSubstrCompare: raises(func(c thrownCall) bool {
		return c.holds(thirdArg, isZeroLit) && c.absentOr(fourthArg, nullOr(naturalInt))
	}),
	functionSubstrCount: raises(func(c thrownCall) bool {
		return c.holds(secondArg, nonEmptyText) && c.absentOr(thirdArg, isZeroLit) && len(c.args) <= fourthArg
	}),
	functionSubstrReplace: {token.TextTypeError, func(c thrownCall) bool {
		return c.holds(firstArg, isArray) || c.holds(thirdArg, notArray) && c.absentOr(fourthArg, notArray)
	}},
	functionIconvStrpos:            raises(func(c thrownCall) bool { return c.absentOr(thirdArg, isZeroLit) }),
	functionRandomInt:              raises(ordersBounds),
	functionRand:                   {token.TextArgumentCount, func(c thrownCall) bool { return len(c.args) != secondArg }},
	functionArrayDiffUkey:          comparesWith(functionArrayDiffUkey),
	functionArrayDiffUassoc:        comparesWith(functionArrayDiffUassoc),
	functionArrayUdiff:             comparesWith(functionArrayUdiff),
	functionArrayUdiffAssoc:        comparesWith(functionArrayUdiffAssoc),
	functionArrayUdiffUassoc:       comparesWith(functionArrayUdiffUassoc),
	functionArrayIntersectUkey:     comparesWith(functionArrayIntersectUkey),
	functionArrayIntersectUassoc:   comparesWith(functionArrayIntersectUassoc),
	functionArrayUintersect:        comparesWith(functionArrayUintersect),
	functionArrayUintersectAssoc:   comparesWith(functionArrayUintersectAssoc),
	functionArrayUintersectUassoc:  comparesWith(functionArrayUintersectUassoc),
	functionArrayMultisort:         raises(func(c thrownCall) bool { return len(c.args) == secondArg }),
	functionSscanf:                 raises(scansLiteral),
	functionFscanf:                 raises(scansLiteral),
	functionStrval:                 warns(func(c thrownCall) bool { return c.from.cb.Version() < token.PHP85 || c.holds(firstArg, neverNaN) }),
	functionIntval:                 warns(func(c thrownCall) bool { return c.holds(firstArg, fitsInteger) }),
	functionSessionSetCookieParams: raises(func(c thrownCall) bool { return len(c.args) == secondArg || c.holds(firstArg, isInt) }),
	functionForwardStaticCall:      {token.TextError, func(c thrownCall) bool { return c.from.fn.inClass }},
	functionForwardStaticCallArray: {token.TextError, func(c thrownCall) bool { return c.from.fn.inClass && passesKnownList(c) }},
	token.TextDefine:               {token.TextErrorException, definesFirst},
	functionCallUserFuncArray:      {token.TextError, func(c thrownCall) bool { return passesKnownList(c) && c.holds(firstArg, c.from.knownCallback) }},
	functionNumfmtCreate:           raises(namesLocale),
	functionSocketAddrinfoLookup:   raises(func(c thrownCall) bool { return c.absentOr(thirdArg, addressHints) }),
}

type builtinMethod struct{ class, name string }

var raisedByMethods = map[builtinMethod]raisedError{
	{classSplFileObject, functionFputcsv}:     controlsCSV(secondArg),
	{classSplFileObject, methodSetCSVControl}: controlsCSV(firstArg),
	{classNumberFormatter, methodCreate}:      raises(namesLocale),
	{classRelayTable, methodRecordMetrics}:    raises(recordsMetrics),
}

// recordsMetrics tells whether Relay\Table::recordMetrics() is given a
// retention that is a multiple of the resolution, and fields it can keep.
func recordsMetrics(c thrownCall) bool {
	return c.holds(thirdArg, func(retention types.Type) bool {
		return isIntLit(retention) && c.holds(secondArg, func(resolution types.Type) bool {
			return isIntLit(resolution) && resolution.IntValue() > 0 && retention.IntValue()%resolution.IntValue() == 0
		})
	}) && c.holds(fourthArg, statsFields)
}

func statsFields(atom types.Type) bool {
	if !types.IsSealedShape(atom) || !atom.NonEmpty() || atom.Len() > mostStatsFields {
		return false
	}
	for item := range atom.Elems() {
		if name, ok := item.Key().StringValue(); !ok || name == token.TextNone || strings.IndexByte(statsFieldMarks, name[0]) < 0 {
			return false
		}
	}
	return true
}

// controlsCSV is for the functions that take a separator, an enclosure and an
// escape character from the given argument on.
func controlsCSV(at int) raisedError {
	return raises(func(c thrownCall) bool {
		return c.absentOr(at, oneByte) && c.absentOr(at+1, oneByte) && c.absentOr(at+2, atMostOneByte)
	})
}

// passesKnownList tells whether the arguments of an array are known and have
// no names, so that they can be checked against the callback.
func passesKnownList(c thrownCall) bool {
	return c.holds(secondArg, func(atom types.Type) bool { return types.IsSealedShape(atom) && atom.IsList() })
}

// knownCallback tells whether the parameters of a callback are known.
func (a *Analyzer) knownCallback(atom types.Type) bool {
	return atom.HasSignature() || a.functionName(atom)
}

// namesLocale tells whether ICU takes the first argument for a locale: nothing
// or the two letters of a language, and after them scripts, regions and keywords.
func namesLocale(c thrownCall) bool {
	return c.holds(firstArg, func(atom types.Type) bool {
		if !isTextLiteral(atom) {
			return false
		}
		language, rest := atom.Literal(), token.TextNone
		if end := strings.IndexAny(language, localeMarks); end >= 0 {
			language, rest = language[:end], language[end:]
		}
		return atom.Literal() == token.TextNone || slices.Contains(localeLanguages, token.ToLowerASCII(language)) &&
			!strings.ContainsFunc(rest, func(r rune) bool {
				return !isASCIILetter(r) && !token.IsDigit(byte(r)) && !strings.ContainsRune(localeMarks+keywordMarks, r)
			})
	})
}

var localeLanguages = strings.Fields(localeLanguageNames)

func isASCIILetter(r rune) bool { return r <= unicode.MaxASCII && token.IsLetterASCII(byte(r)) }

var addressHintKeys = strings.Fields(addressHintNames)

func addressHints(atom types.Type) bool {
	if !types.IsSealedShape(atom) {
		return false
	}
	for item := range atom.Elems() {
		if !isTextLiteral(item.Key()) || !slices.Contains(addressHintKeys, item.Key().Literal()) {
			return false
		}
	}
	return true
}

func warns(safe safeCall) raisedError { return raisedError{token.TextErrorException, safe} }

func scansLiteral(c thrownCall) bool { return c.holds(secondArg, isTextLiteral) }

func neverNaN(atom types.Type) bool { return !canBeNaN(atom) }

func fitsInteger(atom types.Type) bool { return !leavesIntegers(atom) }

// comparesWith is for the functions that take arrays and then callbacks.
func comparesWith(function string) raisedError {
	callbacks := len(comparators[function])
	return raisedError{token.TextTypeError, func(c thrownCall) bool {
		arrays := len(c.args) - callbacks
		if arrays < 1 {
			return false
		}
		for i := range c.args {
			if i < arrays && !c.holds(i, isArray) || i >= arrays && !c.from.check.Contains(c.from.arena.Callable(types.CallableSpec{}), c.args[i].typ) {
				return false
			}
		}
		return true
	}}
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
	by := subject{name: fn.Name()}
	if raised, ok := raisedErrors[by.name]; ok {
		a.raisedUnless(raised, by, args, at)
	}
	a.raisedByValue(by, args, at)
}

func (a *Analyzer) raisedUnless(raised raisedError, by subject, args []argument, at ast.Span) {
	if a.reports(raisedCodes) && !(thrownCall{from: a, args: args}).passes(raised.safe) {
		a.raises(a.arena.Named(raised.class, types.Exact), by, at)
	}
}

func (a *Analyzer) raisedByCalled(d declared, args []argument, at ast.Span) {
	switch {
	case !a.cb.Builtin(d.member.File()):
	case d.kind == FunctionCall:
		a.raised(d.member, args, at)
	default:
		a.raisedByMethod(d.look, args, at)
	}
}

func (a *Analyzer) raisedByMethod(look codex.Lookup, args []argument, at ast.Span) {
	by := subject{class: look.Declaring().Name(), name: look.Name()}
	if raised, ok := raisedByMethods[builtinMethod{by.class, by.name}]; ok {
		a.raisedUnless(raised, by, args, at)
	}
	a.raisedByValue(by, args, at)
}

// raisedByValue reports what a builtin raises that does not accept every value
// of its native types.
func (a *Analyzer) raisedByValue(by subject, args []argument, at ast.Span) {
	if !a.reports(raisedCodes) {
		return
	}
	accepting, ok := codex.Accepting(by.class, by.name)
	if !ok || stated(accepting) && (thrownCall{from: a, args: args}).passes(func(c thrownCall) bool { return c.accepted(accepting) }) {
		return
	}
	raised := a.thrownType(accepting)
	if raised.IsNil() {
		raised = a.arena.Named(token.TextValueError, types.Exact)
	}
	a.raises(raised, by, at)
}

func (a *Analyzer) raises(raised types.Type, by subject, at ast.Span) {
	a.explicitThrows++
	if a.anyOf(raised, isWarning) {
		a.unprovenCall(by.String(), at)
	}
	a.provenCaught(raised, at)
}

// definesFirst tells whether a define() cannot find its constant defined
// already: it declares the constant once, outside of any function, or under a
// defined() guard.
func definesFirst(c thrownCall) bool {
	if len(c.args) == 0 || c.args[firstArg].value.IsNil() {
		return false
	}
	name, ok := c.args[firstArg].typ.StringValue()
	if !ok {
		return false
	}
	if known, ok := c.from.cb.Constant(name); ok && c.from.cb.Builtin(known.File()) {
		return false
	}
	return c.from.fn.body.IsNil() && c.from.cb.DefinesFirst(name, c.from.file.Path(), c.args[firstArg].value.Span())
}

// stated tells whether the builtin accepts some values and not only fails for
// reasons its arguments do not show.
func stated(accepting codex.Member) bool {
	for p := range accepting.Params() {
		if !p.DocType().IsNil() || !p.Native().IsNil() {
			return true
		}
	}
	return false
}

// isWarning recognises the class that stands for a warning, which PHP raises
// as one only through an error handler.
func isWarning(raised types.Type) bool { return raised.Class() == token.TextErrorException }

func (c thrownCall) accepted(accepting codex.Member) bool {
	at := 0
	for p := range accepting.Params() {
		if at >= len(c.args) && !p.Native().IsNil() {
			return false
		}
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
