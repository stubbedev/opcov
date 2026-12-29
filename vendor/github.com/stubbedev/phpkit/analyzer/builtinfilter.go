package analyzer

import (
	"regexp"
	"slices"
	"strconv"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionFilterVar         = "filter_var"
	filterDefault             = "FILTER_DEFAULT"
	filterValidateBoolean     = "FILTER_VALIDATE_BOOLEAN"
	filterValidateInt         = "FILTER_VALIDATE_INT"
	filterValidateFloat       = "FILTER_VALIDATE_FLOAT"
	filterValidateDomain      = "FILTER_VALIDATE_DOMAIN"
	filterValidateEmail       = "FILTER_VALIDATE_EMAIL"
	filterValidateIP          = "FILTER_VALIDATE_IP"
	filterValidateMAC         = "FILTER_VALIDATE_MAC"
	filterValidateRegexp      = "FILTER_VALIDATE_REGEXP"
	filterValidateURL         = "FILTER_VALIDATE_URL"
	filterUnsafeRaw           = "FILTER_UNSAFE_RAW"
	filterSanitizeEmail       = "FILTER_SANITIZE_EMAIL"
	filterSanitizeEncoded     = "FILTER_SANITIZE_ENCODED"
	filterSanitizeNumberFloat = "FILTER_SANITIZE_NUMBER_FLOAT"
	filterSanitizeNumberInt   = "FILTER_SANITIZE_NUMBER_INT"
	filterSanitizeSpecial     = "FILTER_SANITIZE_SPECIAL_CHARS"
	filterSanitizeString      = "FILTER_SANITIZE_STRING"
	filterSanitizeURL         = "FILTER_SANITIZE_URL"
	filterSanitizeQuotes      = "FILTER_SANITIZE_MAGIC_QUOTES"
	filterSanitizeSlashes     = "FILTER_SANITIZE_ADD_SLASHES"
	filterNullOnFailure       = "FILTER_NULL_ON_FAILURE"
	filterThrowOnFailure      = "FILTER_THROW_ON_FAILURE"
	filterRequireArray        = "FILTER_REQUIRE_ARRAY"
	filterForceArray          = "FILTER_FORCE_ARRAY"
	filterRequireScalar       = "FILTER_REQUIRE_SCALAR"
	filterAllowFraction       = "FILTER_FLAG_ALLOW_FRACTION"
	filterAllowThousand       = "FILTER_FLAG_ALLOW_THOUSAND"
	filterAllowScientific     = "FILTER_FLAG_ALLOW_SCIENTIFIC"
	filterNoEncodeQuotes      = "FILTER_FLAG_NO_ENCODE_QUOTES"
	filterEmptyStringNull     = "FILTER_FLAG_EMPTY_STRING_NULL"
	filterEncodeLow           = "FILTER_FLAG_ENCODE_LOW"
	filterEncodeHigh          = "FILTER_FLAG_ENCODE_HIGH"
	filterEncodeAmp           = "FILTER_FLAG_ENCODE_AMP"
	filterEmailUnicode        = "FILTER_FLAG_EMAIL_UNICODE"
	filterIPv4                = "FILTER_FLAG_IPV4"
	filterIPv6                = "FILTER_FLAG_IPV6"
	filterNoPrivateRange      = "FILTER_FLAG_NO_PRIV_RANGE"
	filterNoReservedRange     = "FILTER_FLAG_NO_RES_RANGE"
	filterGlobalRange         = "FILTER_FLAG_GLOBAL_RANGE"
	filterPathRequired        = "FILTER_FLAG_PATH_REQUIRED"
	filterQueryRequired       = "FILTER_FLAG_QUERY_REQUIRED"
	filterSchemeRequired      = "FILTER_FLAG_SCHEME_REQUIRED"
	filterHostRequired        = "FILTER_FLAG_HOST_REQUIRED"
	filterHostname            = "FILTER_FLAG_HOSTNAME"
	filterSanitizeFullSpecial = "FILTER_SANITIZE_FULL_SPECIAL_CHARS"
	filterFlagsKey            = "flags"
	filterOptionDecimal       = "decimal"
	filterOptionMinimum       = "min_range"
	filterOptionMaximum       = "max_range"
	filterOptionRegexp        = "regexp"
	filterAllowOctal          = "FILTER_FLAG_ALLOW_OCTAL"
	filterAllowHex            = "FILTER_FLAG_ALLOW_HEX"
	filterStripLow            = "FILTER_FLAG_STRIP_LOW"
	filterStripHigh           = "FILTER_FLAG_STRIP_HIGH"
	filterStripBacktick       = "FILTER_FLAG_STRIP_BACKTICK"
	filterValidationMask      = 0x100
	filterFilterArg           = 1
	filterFlagsArg            = 2
	filterDecimalPattern      = `\A[+-]?(?:0|[1-9][0-9]*)\z`
)

var filterDecimal = regexp.MustCompile(filterDecimalPattern)

type filterResult struct {
	filter  string
	build   func(*types.Arena) types.Type
	flags   []string
	options []string
}

var (
	filterCommonFlags  = []string{filterRequireScalar, filterRequireArray, filterForceArray, filterThrowOnFailure}
	filterStripFlags   = []string{filterStripLow, filterStripHigh, filterStripBacktick, filterEncodeHigh}
	filterRangeOptions = []string{filterOptionMinimum, filterOptionMaximum}
	filterRawFlags     = append([]string{filterEmptyStringNull, filterEncodeLow, filterEncodeAmp}, filterStripFlags...)
)

var filterResults = [...]filterResult{
	{filterUnsafeRaw, plainString, filterRawFlags, nil},
	{filterSanitizeEmail, plainString, nil, nil},
	{filterSanitizeEncoded, plainString, append([]string{filterEncodeLow}, filterStripFlags...), nil},
	{filterSanitizeNumberFloat, plainString, []string{filterAllowFraction, filterAllowThousand, filterAllowScientific}, nil},
	{filterSanitizeNumberInt, plainString, nil, nil},
	{filterSanitizeSpecial, plainString, filterStripFlags, nil},
	{filterSanitizeFullSpecial, nil, []string{filterNoEncodeQuotes}, nil},
	{filterSanitizeString, plainString, append([]string{filterNoEncodeQuotes}, filterRawFlags...), nil},
	{filterSanitizeURL, plainString, nil, nil},
	{filterSanitizeQuotes, plainString, nil, nil},
	{filterSanitizeSlashes, plainString, nil, nil},
	{filterValidateBoolean, (*types.Arena).Bool, nil, nil},
	{filterValidateDomain, plainString, []string{filterHostname}, nil},
	{filterValidateEmail, nonFalsyString, []string{filterEmailUnicode}, nil},
	{filterValidateFloat, (*types.Arena).Float, []string{filterAllowThousand}, append([]string{filterOptionDecimal}, filterRangeOptions...)},
	{filterValidateInt, (*types.Arena).Int, []string{filterAllowOctal, filterAllowHex}, filterRangeOptions},
	{filterValidateIP, nonFalsyString, []string{filterIPv4, filterIPv6, filterNoPrivateRange, filterNoReservedRange, filterGlobalRange}, nil},
	{filterValidateMAC, nonFalsyString, nil, nil},
	{filterValidateRegexp, plainString, nil, []string{filterOptionRegexp}},
	{filterValidateURL, nonFalsyString, []string{filterPathRequired, filterQueryRequired, filterSchemeRequired, filterHostRequired}, nil},
}

func plainString(ar *types.Arena) types.Type { return ar.String(0) }

func nonFalsyString(ar *types.Arena) types.Type { return ar.String(types.NonFalsy) }

type filtering struct {
	call    Call
	filter  int64
	flags   int64
	failure types.Type
}

func filterVar(c Call) (types.Type, bool) {
	if len(c.args) == 0 || c.args[0].unpack {
		return types.Type{}, false
	}
	f := filtering{call: c}
	var ok bool
	if f.filter, ok = c.filterArg(filterFilterArg, filterDefault); !ok {
		return types.Type{}, true
	}
	if f.flags, ok = c.filterArg(filterFlagsArg, token.TextNone); !ok || f.has(filterRequireArray) || f.has(filterForceArray) {
		return types.Type{}, true
	}
	f.failure = c.Arena.False()
	if f.has(filterNullOnFailure) {
		f.failure = c.Arena.Null()
	}
	return f.result(c.Args[0])
}

func (c Call) filterArg(i int, missing string) (int64, bool) {
	if i < len(c.Args) {
		return c.intArg(i)
	}
	if missing == token.TextNone {
		return 0, true
	}
	return c.from.intConstant(missing)
}

func (a *Analyzer) intConstant(name string) (int64, bool) {
	k, ok := a.constantSeen(name)
	if !ok || k.Type().Kind() != types.KindIntLit {
		return 0, false
	}
	return k.Type().IntValue(), true
}

func (f filtering) is(name string) bool {
	v, ok := f.call.from.intConstant(name)
	return ok && v == f.filter
}

func (f filtering) has(name string) bool {
	v, ok := f.call.from.intConstant(name)
	return ok && f.flags&v == v
}

func (f filtering) known() (filterResult, bool) {
	i := slices.IndexFunc(filterResults[:], func(r filterResult) bool { return f.is(r.filter) })
	if i < 0 {
		return filterResult{}, false
	}
	return filterResults[i], true
}

func (f filtering) validates() bool { return f.filter&filterValidationMask != 0 }

func (f filtering) sanitizes() bool {
	switch {
	case f.validates():
		return false
	case f.is(filterDefault):
		return f.has(filterStripLow) || f.has(filterStripHigh) || f.has(filterStripBacktick)
	}
	return true
}

func (f filtering) result(in types.Type) (types.Type, bool) {
	from, ar := f.call.from, f.call.Arena
	t, exact := f.exact(in)
	if !exact {
		known, ok := f.known()
		if !ok || known.build == nil {
			return types.Type{}, true
		}
		t = known.build(ar)
	}
	if from.allOf(in, nonEmptyString) && from.allOf(t, isString) && !f.sanitizes() {
		flags := types.NonEmpty
		if from.allOf(in, nonFalsyText) {
			flags = types.NonFalsy
		}
		t = from.check.Intersect(ar, t, ar.String(flags))
	}
	if (!exact || !types.Equal(in, t) && from.check.Contains(in, t)) && !from.check.Contains(f.failure, t) {
		t = ar.Union(t, f.failure)
	}
	return t, true
}

func (f filtering) exact(in types.Type) (types.Type, bool) {
	from, ar := f.call.from, f.call.Arena
	all := func(p func(types.Type) bool) bool { return from.allOf(in, p) }
	switch {
	case all(func(t types.Type) bool { return isArray(t) || isObject(t) || t.Kind() == types.KindResource }):
		return f.failure, true
	case f.is(filterValidateBoolean):
		switch {
		case all(isBoolean):
			return in, true
		case all(isNull):
			return f.failure, true
		}
	case f.is(filterValidateFloat):
		switch {
		case all(isFloat):
			return in, true
		case all(isInt):
			return ar.Float(), true
		case all(isFalseOrNull):
			return f.failure, true
		}
	case f.is(filterValidateInt):
		switch {
		case all(isInt):
			return in, true
		case all(func(t types.Type) bool { return t.Kind() == types.KindTrue }):
			return ar.IntLit(1), true
		case all(isFalseOrNull):
			return f.failure, true
		case in.Kind() == types.KindStringLit && !f.has(filterAllowOctal) && !f.has(filterAllowHex):
			if !filterDecimal.MatchString(in.Literal()) {
				return f.failure, true
			}
			n, err := strconv.ParseInt(in.Literal(), 10, 64)
			if err != nil {
				return f.failure, true
			}
			return ar.IntLit(n), true
		}
	case f.is(filterDefault):
		switch {
		case all(isString) && !f.sanitizes():
			return in, true
		case all(func(t types.Type) bool { return isBoolean(t) || isNumber(t) || isNull(t) }):
			return ar.String(0), true
		}
	}
	return types.Type{}, false
}

func isFalseAtom(t types.Type) bool { return t.Kind() == types.KindFalse }

func isFalseOrNull(t types.Type) bool { return isFalseAtom(t) || isNull(t) }

func isPresent(t types.Type) bool { return !isFalseOrNull(t) }

func nonFalsyText(t types.Type) bool { return isString(t) && types.Truthiness(t) == types.AlwaysTruthy }
