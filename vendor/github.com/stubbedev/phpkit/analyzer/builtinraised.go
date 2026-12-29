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
	functionMbCheckEncoding         = "mb_check_encoding"
	functionMbScrub                 = "mb_scrub"
	functionMbStrcut                = "mb_strcut"
	functionMbStrimwidth            = "mb_strimwidth"
	functionMbStrlen                = "mb_strlen"
	functionMbStrPad                = "mb_str_pad"
	functionMbStrrichr              = "mb_strrichr"
	functionMbStrwidth              = "mb_strwidth"
	functionMbSubstrCount           = "mb_substr_count"
	functionMbPreferredMimeName     = "mb_preferred_mime_name"
	functionMbDetectEncoding        = "mb_detect_encoding"
	functionBaseConvert             = "base_convert"
	functionCalDaysInMonth          = "cal_days_in_month"
	functionCalFromJD               = "cal_from_jd"
	functionCalInfo                 = "cal_info"
	functionCalToJD                 = "cal_to_jd"
	functionEasterDays              = "easter_days"
	functionGetClassMethods         = "get_class_methods"
	functionGetClassVars            = "get_class_vars"
	functionGetParentClass          = "get_parent_class"
	functionLog                     = "log"
	functionMetaphone               = "metaphone"
	functionStrGetCSV               = "str_getcsv"
	functionFgetcsv                 = "fgetcsv"
	functionFputcsv                 = "fputcsv"
	methodSetCSVControl             = "setCsvControl"
	methodSqrt                      = functionSqrt
	functionCurlShareInitPersistent = "curl_share_init_persistent"
	functionGmpRandomRange          = "gmp_random_range"
	functionStrDecrement            = "str_decrement"
	functionStrIncrement            = "str_increment"
	functionStrPad                  = "str_pad"
	functionStrRepeat               = "str_repeat"
	functionSubstrCount             = "substr_count"
	functionUnixToJD                = "unixtojd"
	functionIconvStrpos             = "iconv_strpos"
	functionForwardStaticCall       = "forward_static_call"
	functionSessionSetCookieParams  = "session_set_cookie_params"
	functionForwardStaticCallArray  = "forward_static_call_array"
	functionNumfmtCreate            = "numfmt_create"
	functionSocketAddrinfoLookup    = "socket_addrinfo_lookup"
	functionYamlEmit                = "yaml_emit"
	functionYamlEmitFile            = functionYamlEmit + fileFunctionSuffix
	functionYamlParse               = "yaml_parse"
	functionYamlParseFile           = functionYamlParse + fileFunctionSuffix
	functionYamlParseURL            = functionYamlParse + "_url"
	classNumberFormatter            = "NumberFormatter"
	methodCreate                    = "create"
	methodListIdentifiers           = "listIdentifiers"
	functionTimezoneIdentifiers     = "timezone_identifiers_list"
	classRelayTable                 = `Relay\Table`
	methodRecordMetrics             = "recordMetrics"
	methodAddAttribute              = "addAttribute"
	statsFieldMarks                 = "+~="
	mostStatsFields                 = 256
	statsMarkLength                 = 1
	mostStatsBuckets                = math.MaxUint32

	unpackSeparator     = "/"
	xmlRecover          = 1
	highestCalendar     = 3
	highestMonth        = 12
	timezonesPerCountry = 4096
	countryCodeLength   = 2
	frenchCalendar      = 3
	highestFrenchYear   = 14
	highestYear         = 5879610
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

// raisedBySpread are the errors that a call with a spread argument shows as well, by how many
// arguments there are.
var raisedBySpread = map[subject]builtinThrow{
	{name: functionPack}:   packThrows,
	{name: functionMin}:    soleThrows,
	{name: functionMax}:    soleThrows,
	{name: functionMtRand}: mtRandThrows,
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
	functionCalDaysInMonth:      calendarYearAt(firstArg),
	functionCalToJD:             calendarMonthAt(firstArg),
	functionGetClassMethods:     {token.TextTypeError, func(c thrownCall) bool { return c.holds(firstArg, objectOrClass) }},
	functionGetClassVars:        {token.TextTypeError, func(c thrownCall) bool { return c.holds(firstArg, isClassString) }},
	functionGetParentClass:      {token.TextTypeError, func(c thrownCall) bool { return c.absentOr(firstArg, objectOrClass) }},
	functionImplode:             {token.TextTypeError, joinsArray},
	functionJoin:                {token.TextTypeError, joinsArray},
	functionJSONEncode:          raises(func(c thrownCall) bool { return c.absentOr(thirdArg, withinInts(1, math.MaxInt32)) }),
	functionLog:                 raises(func(c thrownCall) bool { return c.absentOr(secondArg, positiveNumber) }),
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
	functionTimezoneIdentifiers:    raises(namesCountry),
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
	functionSessionSetCookieParams: raises(func(c thrownCall) bool { return len(c.args) == secondArg || c.holds(firstArg, isInt) }),
	functionForwardStaticCall:      {token.TextError, func(c thrownCall) bool { return c.from.fn.inClass }},
	functionForwardStaticCallArray: {token.TextError, func(c thrownCall) bool { return c.from.fn.inClass && passesKnownList(c) }},
	token.TextDefine:               {token.TextErrorException, definesFirst},
	functionCallUserFuncArray:      {token.TextError, func(c thrownCall) bool { return passesKnownList(c) && c.holds(firstArg, c.from.knownCallback) }},
	functionNumfmtCreate:           raises(namesLocale),
	functionFilePutContents:        warnsOutside(secondArg, writtenData),
	functionLoadXMLString:          recoversNothing(thirdArg),
	functionLoadXMLFile:            recoversNothing(thirdArg),
	functionYamlEmit:               warnsOutside(fourthArg, tagCallbacks),
	functionYamlEmitFile:           warnsOutside(fifthArg, tagCallbacks),
	functionYamlParse:              warnsOutside(fourthArg, tagCallbacks),
	functionYamlParseFile:          warnsOutside(fourthArg, tagCallbacks),
	functionYamlParseURL:           warnsOutside(fourthArg, tagCallbacks),
	functionSocketAddrinfoLookup:   raises(func(c thrownCall) bool { return c.absentOr(thirdArg, addressHints) }),
}

type builtinMethod struct{ class, name string }

var raisedByMethods = map[builtinMethod]raisedError{
	{classSplFileObject, functionFputcsv}:     controlsCSV(secondArg),
	{classSplFileObject, methodSetCSVControl}: controlsCSV(firstArg),
	{classNumberFormatter, methodCreate}:      raises(namesLocale),
	{classRelayTable, methodRecordMetrics}:    raises(recordsMetrics),

	{token.TextDateTimeZone, methodListIdentifiers}: raises(namesCountry),

	{token.TextSimpleXMLElement, token.TextConstructor}: recoversNothing(secondArg),
	{token.TextSimpleXMLElement, methodAddAttribute}: warns(func(c thrownCall) bool {
		return c.absentOr(thirdArg, isNull) || c.holds(firstArg, prefixedName)
	}),
}

func namesCountry(c thrownCall) bool {
	return c.absentOr(firstArg, func(group types.Type) bool {
		return isInt(group) && (highestOf(group) < timezonesPerCountry || lowestOf(group) > timezonesPerCountry)
	}) || c.holds(secondArg, func(code types.Type) bool { return isTextLiteral(code) && len(code.Literal()) == countryCodeLength })
}

// recordsMetrics tells whether a series of metrics can be kept as asked: in whole buckets, and
// of now, as a time that is given may lie outside of the retention.
func recordsMetrics(c thrownCall) bool {
	return c.holds(thirdArg, func(retention types.Type) bool {
		return isIntLit(retention) && c.holds(secondArg, func(resolution types.Type) bool {
			return isIntLit(resolution) && resolution.IntValue() > 0 && retention.IntValue()%resolution.IntValue() == 0 &&
				retention.IntValue()/resolution.IntValue() <= mostStatsBuckets
		})
	}) && c.holds(fourthArg, c.statsFields) && c.absentOr(fifthArg, isNull)
}

func (c thrownCall) statsFields(atom types.Type) bool {
	if !types.IsSealedShape(atom) || !atom.NonEmpty() || atom.Len() > mostStatsFields {
		return false
	}
	names := make(map[string]struct{}, atom.Len())
	for item := range atom.Elems() {
		key, ok := item.Key().StringValue()
		if !ok || len(key) <= statsMarkLength || strings.IndexByte(statsFieldMarks, key[0]) < 0 || !c.from.allOf(item.Value(), statsValue) {
			return false
		}
		names[key[statsMarkLength:]] = struct{}{}
	}
	return len(names) == atom.Len()
}

func statsValue(atom types.Type) bool {
	if atom.Kind() != types.KindFloatLit {
		return isNull(atom) || isInt(atom)
	}
	return !math.IsInf(atom.FloatValue(), 0) && !math.IsNaN(atom.FloatValue())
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

func prefixedName(atom types.Type) bool {
	return isTextLiteral(atom) && strings.Contains(atom.Literal(), token.Colon.Text())
}

func warns(safe safeCall) raisedError { return raisedError{token.TextErrorException, safe} }

func warnsOutside(at int, accepted func(ar *types.Arena) types.Type) raisedError {
	return warns(func(c thrownCall) bool {
		return c.absentOr(at, func(atom types.Type) bool { return c.from.check.Contains(accepted(c.from.arena), atom) })
	})
}

func recoversNothing(at int) raisedError {
	return warns(func(c thrownCall) bool {
		return c.absentOr(at, func(atom types.Type) bool { return isIntLit(atom) && atom.IntValue()&xmlRecover == 0 })
	})
}

func writtenData(ar *types.Arena) types.Type {
	item := ar.Union(ar.Scalar(), ar.Null(), ar.Named(token.TextStringable, types.Exact))
	return ar.Union(item, ar.Object(), ar.Resource(types.AnyResource), ar.Array(ar.ArrayKey(), item, types.MaybeEmpty))
}

func tagCallbacks(ar *types.Arena) types.Type {
	return ar.Union(ar.Null(), ar.Array(ar.String(0), ar.Callable(types.CallableSpec{}), types.MaybeEmpty))
}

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

func calendarYearAt(at int) raisedError {
	month := calendarMonthAt(at)
	return raises(func(c thrownCall) bool {
		highest := int64(highestYear)
		if !c.holds(at, withinInts(0, frenchCalendar-1)) {
			highest = highestFrenchYear
		}
		return month.safe(c) && c.holds(at+2, withinInts(1, highest))
	})
}

func (a *Analyzer) raisedByCalled(d declared, args []argument, at ast.Span) {
	switch {
	case !a.cb.Builtin(d.member.File()):
	case d.kind == FunctionCall:
		a.raised(subject{name: d.member.Name()}, a.thrownCall(d.member, args), at)
	default:
		a.raisedByMethod(d.look, args, at)
	}
}

func (a *Analyzer) raisedByMethod(look codex.Lookup, args []argument, at ast.Span) {
	a.raised(calledMethod(look), a.thrownCall(look.Member(), args), at)
}

func calledMethod(look codex.Lookup) subject {
	return subject{class: look.Declaring().Name(), name: look.Name()}
}

func (a *Analyzer) raised(by subject, c thrownCall, at ast.Span) {
	if a.reports(raisedCodes) {
		a.eachRaised(by, c, func(raised types.Type) { a.raises(raised, by, at) })
	} else if a.traces() {
		a.eachRaised(by, c, a.noteLeaving)
	}
}

func raisedBy(by subject) (raisedError, bool) {
	if by.class == token.TextNone {
		raised, ok := raisedErrors[by.name]
		return raised, ok
	}
	raised, ok := raisedByMethods[builtinMethod{by.class, by.name}]
	return raised, ok
}

func (a *Analyzer) eachRaised(by subject, c thrownCall, visit func(types.Type)) {
	if raised, ok := raisedBy(by); ok && !c.passes(raised.safe) {
		visit(c.class(raised.class))
	}
	if throws, ok := raisedBySpread[by]; ok {
		if raised := throws(c); !raised.IsNil() {
			visit(raised)
		}
	}
	if by == (subject{name: functionArrayPush}) && len(c.args) > 0 && (c.args[firstArg].unpack || a.anyOf(c.args[firstArg].typ, a.mayBeCountedOut)) {
		visit(c.class(token.TextError))
	}
	if raised := a.raisedByValue(by, c); !raised.IsNil() {
		visit(raised)
	}
	if handling, ok := codex.NullBytes(by.class, by.name); ok {
		a.thrownForNul(handling, c, visit)
	}
}

func (a *Analyzer) thrownOr(m codex.Member, class string) types.Type {
	if thrown := a.thrownType(m); !thrown.IsNil() {
		return thrown
	}
	return a.arena.Named(class, types.Exact)
}

func (a *Analyzer) raisedByValue(by subject, c thrownCall) types.Type {
	accepting, ok := codex.Accepting(by.class, by.name)
	if !ok || c.meets(accepting) {
		return types.Type{}
	}
	return a.thrownOr(accepting, token.TextValueError)
}

func (a *Analyzer) raises(raised types.Type, by subject, at ast.Span) {
	a.explicitThrows++
	if a.anyOf(raised, isWarning) {
		a.unprovenCall(by, at)
	}
	a.provenCaught(raised, at)
	for atom := range raised.Atoms() {
		if !isWarning(atom) && !a.isError(atom) {
			a.noteThrow(atom, thrownTagged, at)
		}
	}
}

// mtRandThrows takes a call of mt_rand(), which takes both bounds or none.
func mtRandThrows(c thrownCall) types.Type {
	if fewest, most := passedLengths(c.args); fewest > 1 || most == 0 {
		return types.Type{}
	}
	return c.class(token.TextArgumentCount)
}

// soleThrows takes a call of min() or max(), which needs an argument, and an array when there is
// no other.
func soleThrows(c thrownCall) types.Type {
	fewest, most := passedLengths(c.args)
	switch {
	case fewest > 1 || !c.since(token.PHP80) || !c.spread() && c.holds(firstArg, isArray):
		return types.Type{}
	case most == 0:
		return c.class(token.TextArgumentCount)
	}
	return c.class(token.TextTypeError)
}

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
	alone, guarded := c.from.cb.DefinesFirst(name, c.from.file.Path(), c.args[firstArg].value.Span())
	return guarded || alone && c.from.fn.body.IsNil()
}

// stated tells whether the builtin accepts some values and not only fails for
// reasons its arguments do not show.
func (c thrownCall) meets(accepting codex.Member) bool {
	return stated(accepting) && c.passes(func(c thrownCall) bool { return c.accepted(accepting) })
}

func (c thrownCall) withoutRefusals(by subject, declared types.Type) types.Type {
	accepting, ok := codex.Accepting(by.class, by.name)
	if declared.IsNil() || !ok || refusesFurther[builtinMethod{by.class, by.name}] || !statedWholly(accepting) || !c.meets(accepting) {
		return declared
	}
	refusal := c.from.thrownOr(accepting, token.TextValueError)
	left := c.from.filter(declared, func(atom types.Type) bool { return !c.from.check.Contains(refusal, atom) })
	if left.Kind() == types.KindNever {
		return types.Type{}
	}
	return left
}

var refusesFurther = map[builtinMethod]bool{
	{name: functionCurlShareInitPersistent}: true,
	{name: functionGmpRandomRange}:          true,
	{name: functionStrDecrement}:            true,
	{name: functionStrIncrement}:            true,
	{token.TextBcNumber, methodSqrt}:        true,
}

func statedWholly(accepting codex.Member) bool {
	for p := range accepting.Params() {
		if p.DocType().IsNil() {
			return false
		}
	}
	return true
}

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

func (a *Analyzer) fits(values, given types.Type) bool {
	if a.anyOf(values, func(atom types.Type) bool { return atom.Kind() == types.KindCallable }) {
		return a.fitsCallback(values, given)
	}
	return a.check.Contains(values, given)
}

func (c thrownCall) accepted(accepting codex.Member) bool {
	at := 0
	for p := range accepting.Params() {
		if at >= len(c.args) && !p.Native().IsNil() {
			return false
		}
		values := c.from.arena.Import(p.DocType())
		if !values.IsNil() && !c.absentOr(at, func(atom types.Type) bool { return c.from.fits(values, atom) }) {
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
