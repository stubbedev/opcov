package consteval

import (
	"math"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

const (
	arrayText       = "Array"
	negativeInfText = string(rune(token.CharMinus)) + token.TextInf
	falseZero       = "0"
	exponentMark    = "e"
	exponentText    = "E"
	fractionZero    = ".0"
	floatFormat     = 'g'
	exponentFormat  = 'e'
	floatBits       = 64
	floatPrecision  = 14
	intWrap         = 1 << 64
)

// UnknownValue stands for whatever could not be evaluated.
func UnknownValue() Value { return Value{kind: Unknown} }

// StringCast converts as (string) does, and tells whether the result is known.
func (v Value) StringCast() (string, bool) {
	if v.kind == Array {
		return arrayText, true
	}
	return v.concatText()
}

// BoolCast converts as (bool) does, and tells whether the result is known.
func (v Value) BoolCast() (bool, bool) {
	switch v.kind {
	case Null:
		return false, true
	case Bool, Int:
		return v.num != 0, true
	case Float:
		f, _ := v.Float()
		return f != 0, true
	case String:
		return v.text != token.TextNone && v.text != falseZero, true
	case Array:
		if len(v.items) == 0 && v.partial {
			return false, false
		}
		return len(v.items) > 0, true
	}
	return false, false
}

func boolOrUnknown(b, known bool) Value {
	if !known {
		return UnknownValue()
	}
	return BoolValue(b)
}

func (v Value) scalar() bool {
	switch v.kind {
	case Null, Bool, Int, Float, String:
		return true
	}
	return false
}

func floatText(f float64) string {
	switch {
	case math.IsNaN(f):
		return token.TextNan
	case math.IsInf(f, 1):
		return token.TextInf
	case math.IsInf(f, -1):
		return negativeInfText
	}
	formatted := strconv.FormatFloat(f, floatFormat, floatPrecision, floatBits)
	mantissa, exponent, scientific := strings.Cut(formatted, exponentMark)
	if !scientific {
		return formatted
	}
	if tieRoundsDown(f) {
		mantissa, _, _ = strings.Cut(strconv.FormatFloat(f, exponentFormat, floatPrecision-1, floatBits), exponentMark)
	}
	if !strings.Contains(mantissa, token.TextCurrentDir) {
		mantissa += fractionZero
	}
	return mantissa + exponentText + exponent[:1] + strings.TrimLeft(exponent[1:], falseZero)
}

func tieRoundsDown(f float64) bool {
	abs := math.Abs(f)
	if abs < math.Pow10(floatPrecision) || abs >= math.Pow10(floatPrecision+1) || abs != math.Trunc(abs) {
		return false
	}
	whole := int64(abs)
	return whole%decimal == decimal/2 && whole/decimal%2 == 0
}

func (v Value) number() Value {
	switch v.kind {
	case Bool:
		return IntValue(v.num)
	case Int, Float:
		return v
	case String:
		lead := lexer.LeadingNumber(strings.TrimLeft(v.text, token.TextSpaces))
		if n, err := strconv.ParseInt(lead, decimal, floatBits); err == nil {
			return IntValue(n)
		}
		f, _ := strconv.ParseFloat(lead, floatBits)
		return FloatValue(f)
	}
	return IntValue(0)
}

// FloatCast converts a value that is known as (float) does.
func (v Value) FloatCast() float64 {
	n := v.number()
	if n.kind == Int {
		return float64(n.num)
	}
	f, _ := n.Float()
	return f
}

// IntCast converts a value that is known as (int) does.
func (v Value) IntCast() int64 {
	n := v.number()
	if n.kind == Int {
		return n.num
	}
	f, _ := n.Float()
	switch {
	case math.IsNaN(f) || math.IsInf(f, 0):
		return 0
	case f >= math.MinInt64 && f < math.MaxInt64:
		return int64(f)
	case v.kind == String && f > 0:
		return math.MaxInt64
	case v.kind == String:
		return math.MinInt64
	}
	wrapped := math.Mod(f, intWrap)
	if wrapped < 0 {
		wrapped += intWrap
	}
	if wrapped >= -math.MinInt64 {
		wrapped -= intWrap
	}
	return int64(wrapped)
}

func (v Value) arithmetic() (Value, bool) {
	if !v.scalar() {
		return Value{}, false
	}
	if v.kind == String && lexer.LeadingNumber(strings.TrimLeft(v.text, token.TextSpaces)) == token.TextNone {
		return Value{}, false
	}
	return v.number(), true
}

// NumericString gives the number that a numeric string is in arithmetic.
func NumericString(s string) (Value, bool) {
	if !lexer.IsNumeric(s) {
		return Value{}, false
	}
	return StringValue(s).number(), true
}

func castToArray(v Value) Value {
	switch v.kind {
	case Unknown:
		return v
	case Null:
		return listValue()
	case Array:
		return v
	}
	return listValue(v)
}
