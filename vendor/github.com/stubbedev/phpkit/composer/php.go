package composer

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	phpTrue             = "1"
	phpFalse            = "false"
	phpInf              = "INF"
	phpNegInf           = "-INF"
	phpNaN              = "NAN"
	phpNegZero          = "-0"
	phpExponent         = "E"
	phpExponentPlus     = "+"
	phpPointZero        = ".0"
	phpPoint            = "."
	phpTrailingZero     = "0"
	phpPrecision        = 14
	phpSpaces           = `[ \t\n\r\v\f]`
	phpNumericPattern   = `^` + phpSpaces + `*([+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?)(` + phpSpaces + `*)`
	phpFloatSyntaxChars = ".eE"
	floatExponent       = 'e'
	floatFixed          = 'f'
	phpNul              = "\x00"
	phpTrimmed          = token.TextBlanks + string(rune(token.CharNewline)) + string(rune(token.CharCarriageReturn)) + string(rune(token.CharVerticalTab)) + phpNul
)

var phpNumeric = lazyRegexp(phpNumericPattern)

type phpArray interface{ size() int }

type phpCount int

func (n phpCount) size() int { return int(n) }

func phpTrim(s string) string { return strings.Trim(s, phpTrimmed) }

func decodePHP(raw json.RawMessage) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	switch v := v.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, nil
		}
		return parseFloat(v.String())
	case []any:
		return phpCount(len(v)), nil
	case map[string]any:
		return phpCount(len(v)), nil
	}
	return v, nil
}

func parseFloat(s string) (float64, error) {
	f, err := strconv.ParseFloat(s, 64)
	if errors.Is(err, strconv.ErrRange) {
		return f, nil
	}
	return f, err
}

func phpIntKey(key string) bool {
	n, err := strconv.ParseInt(key, 10, 64)
	return err == nil && strconv.FormatInt(n, 10) == key
}

func phpString(v any) (string, bool) {
	switch v := v.(type) {
	case string:
		return v, true
	case bool:
		if v {
			return phpTrue, true
		}
	case int64:
		return strconv.FormatInt(v, 10), true
	case float64:
		return phpFloat(v), true
	case phpArray:
		return token.TextNone, false
	}
	return token.TextNone, true
}

func phpFloat(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return phpInf
	case math.IsInf(f, -1):
		return phpNegInf
	case math.IsNaN(f):
		return phpNaN
	case f == 0 && math.Signbit(f):
		return phpNegZero
	case f == 0:
		return phpTrailingZero
	}
	mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(f, floatExponent, phpPrecision-1, 64), string(rune(floatExponent)))
	exp, _ := strconv.Atoi(exponent)
	if exp >= -4 && exp < phpPrecision {
		return trimFraction(strconv.FormatFloat(f, floatFixed, phpPrecision-1-exp, 64))
	}
	mantissa = trimFraction(mantissa)
	if !strings.Contains(mantissa, phpPoint) {
		mantissa += phpPointZero
	}
	sign := phpExponentPlus
	if exp < 0 {
		sign = string(rune(token.CharMinus))
		exp = -exp
	}
	return mantissa + phpExponent + sign + strconv.Itoa(exp)
}

func trimFraction(s string) string {
	if !strings.Contains(s, phpPoint) {
		return s
	}
	return strings.TrimSuffix(strings.TrimRight(s, phpTrailingZero), phpPoint)
}

func phpTruthyString(s string) bool { return s != token.TextNone && s != phpZero }

func phpBool(v any) bool {
	switch v := v.(type) {
	case string:
		return phpTruthyString(v)
	case bool:
		return v
	case int64:
		return v != 0
	case float64:
		return v != 0
	case phpArray:
		return v.size() > 0
	}
	return false
}

func phpFlag(v any) bool { return v != phpFalse && phpBool(v) }

func phpInt(v any) (int64, bool) {
	switch v := v.(type) {
	case string:
		return phpStringInt(v), true
	case bool:
		if v {
			return 1, true
		}
	case int64:
		return v, true
	case float64:
		if math.IsNaN(v) || v >= -math.MinInt64 || v < math.MinInt64 {
			return 0, false
		}
		return int64(v), true
	case phpArray:
		if v.size() > 0 {
			return 1, true
		}
	}
	return 0, true
}

func phpStringInt(s string) int64 {
	m := phpNumeric().FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	if !strings.ContainsAny(m[1], phpFloatSyntaxChars) {
		if n, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			return n
		}
	}
	f, _ := parseFloat(m[1])
	switch {
	case math.IsInf(f, 0) || math.IsNaN(f):
		return 0
	case f >= -math.MinInt64:
		return math.MaxInt64
	case f < math.MinInt64:
		return math.MinInt64
	}
	return int64(f)
}

func phpNumericString(s string) (float64, bool) {
	m := phpNumeric().FindStringSubmatch(s)
	if m == nil || len(m[0]) != len(s) {
		return 0, false
	}
	f, _ := parseFloat(m[1])
	return f, true
}

func phpMaxZero(v any) any {
	var zero int64
	switch x := v.(type) {
	case int64:
		if x > 0 {
			return x
		}
	case float64:
		if x > 0 || math.IsNaN(x) {
			return x
		}
	case bool:
		if x {
			return x
		}
	case string:
		if f, ok := phpNumericString(x); ok && f > 0 || !ok && x > phpZero {
			return x
		}
	case phpArray:
		return x
	}
	return zero
}
