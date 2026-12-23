package analyzer

import (
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionExec                    = "exec"
	functionHashHmac                = "hash_hmac"
	functionJSONValidate            = "json_validate"
	functionSleep                   = "sleep"
	functionWordwrap                = "wordwrap"
	functionGetImageSize            = "getimagesize"
	functionSplAutoloadRegister     = "spl_autoload_register"
	functionGraphemeStrSplit        = "grapheme_str_split"
	functionCurlMultiSelect         = "curl_multi_select"
	functionDateCreateFromFormat    = "date_create_from_format"
	functionDateImmutableFromFormat = "date_create_immutable_from_format"
	methodCreateFromFormat          = "createFromFormat"

	checksumAlgorithmNames = "adler32 crc32 crc32b crc32c fnv132 fnv1a32 fnv164 fnv1a64 joaat xxh32 xxh64 xxh3 xxh128 murmur3a murmur3c murmur3f"
	strongAlgorithmNames   = "md5 sha1 sha224 sha256 sha384 sha512/224 sha512/256 sha512 sha3-224 sha3-256 sha3-384 sha3-512 ripemd128 ripemd160 whirlpool"
	encodingNames          = "utf-8 utf8 ascii us-ascii iso-8859-1 iso-8859-15 windows-1252 utf-16 utf-16le utf-16be utf-32 utf-32le utf-32be ucs-2 8bit 7bit"
	largestArray           = 1<<30 - 1
	largestPadding         = 1 << 20
	nulByte                = "\x00"
	cookieNameEnds         = "=,; \t\r\n\v\f\x00"
)

const (
	firstArg = iota
	secondArg
	thirdArg
	fourthArg
	fifthArg
)

var (
	checksumAlgorithms = strings.Fields(checksumAlgorithmNames)
	strongAlgorithms   = strings.Fields(strongAlgorithmNames)
	knownEncodings     = strings.Fields(encodingNames)
)

type safeCall func(c thrownCall) bool

// safeCalls tells when a builtin whose documentation names an error cannot
// throw it.
var safeCalls = map[string]safeCall{
	functionStrpos:     fromStart,
	functionStrrpos:    fromStart,
	functionStripos:    fromStart,
	functionStrripos:   fromStart,
	functionMbStrpos:   fromStart,
	functionMbStrrpos:  fromStart,
	functionMbStripos:  fromStart,
	functionMbStrripos: fromStart,
	functionHash:       hashes(checksumAlgorithms, strongAlgorithms),
	functionHashHmac:   hashes(strongAlgorithms),
	functionHashInit: func(c thrownCall) bool {
		return len(c.args) == secondArg && hashes(checksumAlgorithms, strongAlgorithms)(c)
	},
	functionJSONValidate:        func(c thrownCall) bool { return len(c.args) <= thirdArg && c.absentOr(secondArg, positiveInt) },
	functionMin:                 ofNonEmpty,
	functionMax:                 ofNonEmpty,
	functionArrayFill:           func(c thrownCall) bool { return c.holds(secondArg, withinInts(0, largestArray)) },
	functionRange:               shortRange,
	functionArrayRand:           func(c thrownCall) bool { return c.holds(firstArg, nonEmptyArray) && c.absentOr(secondArg, isOneLit) },
	functionArrayChunk:          func(c thrownCall) bool { return c.holds(secondArg, positiveInt) },
	functionStrSplit:            func(c thrownCall) bool { return c.absentOr(secondArg, positiveInt) },
	functionGraphemeStrSplit:    func(c thrownCall) bool { return c.absentOr(secondArg, positiveInt) },
	functionSleep:               func(c thrownCall) bool { return c.holds(firstArg, naturalInt) },
	functionSetCookie:           func(c thrownCall) bool { return c.holds(firstArg, cookieName) && len(c.args) <= thirdArg },
	functionWordwrap:            wrapsWords,
	functionExec:                func(c thrownCall) bool { return c.holds(firstArg, namesFile) },
	functionGetImageSize:        func(c thrownCall) bool { return c.holds(firstArg, namesFile) },
	functionSplAutoloadRegister: func(thrownCall) bool { return true },
	functionMtRand:              ordersBounds,
	functionGetClass:            func(c thrownCall) bool { return len(c.args) > 0 && c.holds(firstArg, isObject) },
	functionGetCalledClass:      func(c thrownCall) bool { return c.from.fn.inClass },
	functionConstant:            func(c thrownCall) bool { return len(c.args) > 0 && c.from.namesConstants(c.args[firstArg].typ) },
	functionMbConvertEncoding: func(c thrownCall) bool {
		return c.holds(secondArg, knownEncoding) && c.absentOr(thirdArg, knownEncoding)
	},
	functionCurlMultiSelect:         func(c thrownCall) bool { return len(c.args) < thirdArg },
	functionSettype:                 func(c thrownCall) bool { return c.holds(secondArg, castName) },
	functionDateCreateFromFormat:    parsesText,
	functionDateImmutableFromFormat: parsesText,
}

var safeMemberCalls = map[signatureKey]safeCall{
	{token.TextDateTime, methodCreateFromFormat}:          parsesText,
	{token.TextDateTimeImmutable, methodCreateFromFormat}: parsesText,
}

func (c thrownCall) passes(safe safeCall) bool { return safe != nil && !c.spread() && safe(c) }

func (c thrownCall) holds(i int, needed func(types.Type) bool) bool {
	return i < len(c.args) && !isUnknown(c.args[i].typ) && c.from.allOf(c.from.expand(c.args[i].typ), needed)
}

func (c thrownCall) absentOr(i int, needed func(types.Type) bool) bool {
	return i >= len(c.args) || c.holds(i, needed)
}

func fromStart(c thrownCall) bool {
	return c.absentOr(thirdArg, isZeroLit) && c.absentOr(fourthArg, knownEncoding)
}

func hashes(known ...[]string) safeCall {
	return func(c thrownCall) bool {
		return c.holds(firstArg, func(atom types.Type) bool {
			return isTextLiteral(atom) && slices.ContainsFunc(known, func(names []string) bool { return slices.Contains(names, strings.ToLower(atom.Literal())) })
		})
	}
}

func knownEncoding(atom types.Type) bool {
	return isNull(atom) || isTextLiteral(atom) && slices.Contains(knownEncodings, strings.ToLower(atom.Literal()))
}

func ofNonEmpty(c thrownCall) bool { return len(c.args) > 1 || c.holds(firstArg, nonEmptyArray) }

func naturalInt(atom types.Type) bool {
	r, ok := intBounds(atom)
	return ok && r.HasMin && r.Min >= 0
}

func cookieName(atom types.Type) bool {
	return isTextLiteral(atom) && atom.Literal() != token.TextNone && !strings.ContainsAny(atom.Literal(), cookieNameEnds)
}

func wrapsWords(c thrownCall) bool {
	return c.absentOr(thirdArg, nonEmptyText) && (c.absentOr(fourthArg, isFalseAtom) || c.holds(secondArg, func(atom types.Type) bool { return isInt(atom) && nonZero(atom) }))
}

func nonEmptyText(atom types.Type) bool {
	return isTextLiteral(atom) && atom.Literal() != token.TextNone || atom.Kind() == types.KindString && atom.StringFlags()&types.NonEmpty != 0
}

func namesFile(atom types.Type) bool { return withoutNul(atom) && nonEmptyText(atom) }

func withoutNul(atom types.Type) bool {
	switch {
	case isTextLiteral(atom):
		return !strings.Contains(atom.Literal(), nulByte)
	case atom.Kind() == types.KindString:
		return numericString(atom)
	}
	return isNumber(atom)
}

func parsesText(c thrownCall) bool { return c.holds(secondArg, withoutNul) }

func castName(atom types.Type) bool {
	_, ok := settypeCasts[strings.ToLower(atom.Literal())]
	return isTextLiteral(atom) && ok
}

func shortRange(c thrownCall) bool {
	if len(c.args) != thirdArg || !c.holds(firstArg, isInt) || !c.holds(secondArg, isInt) {
		return false
	}
	start, end := c.args[firstArg].typ, c.args[secondArg].typ
	lowest, highest := min(lowestOf(start), lowestOf(end)), max(highestOf(start), highestOf(end))
	return uint64(highest)-uint64(lowest) < largestArray
}

func ordersBounds(c thrownCall) bool {
	return len(c.args) == thirdArg && c.holds(firstArg, isInt) && c.holds(secondArg, isInt) && highestOf(c.args[firstArg].typ) <= lowestOf(c.args[secondArg].typ)
}

func highestOf(t types.Type) int64 {
	highest := int64(math.MinInt64)
	for atom := range t.Atoms() {
		highest = max(highest, extent(atom).Max)
	}
	return highest
}

func lowestOf(t types.Type) int64 {
	lowest := int64(math.MaxInt64)
	for atom := range t.Atoms() {
		lowest = min(lowest, extent(atom).Min)
	}
	return lowest
}

func (a *Analyzer) namesConstants(names types.Type) bool {
	return !isUnknown(names) && a.allOf(names, func(atom types.Type) bool {
		if !isTextLiteral(atom) {
			return false
		}
		_, ok := a.constantValue(strings.TrimPrefix(atom.Literal(), token.TextNamespaceSeparator))
		return ok
	})
}

func safeMemberCall(look codex.Lookup) safeCall {
	return safeMemberCalls[signatureKey{look.Declaring().Name(), look.Name()}]
}
