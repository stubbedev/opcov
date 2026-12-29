package consteval

import (
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

type digitRange struct{ first, last byte }

var digitRanges = [...]digitRange{
	{token.CharDigitZero, token.CharDigitNine},
	{token.CharLowerA, token.CharLowerZ},
	{token.CharUpperA, token.CharUpperZ},
}

// Increment does what ++ does, and tells whether the result is known.
func Increment(v Value) (Value, bool) {
	switch v.kind {
	case Bool:
		return v, true
	case String:
		if v.text == token.TextNone {
			text, _ := IntValue(1).StringCast()
			return StringValue(text), true
		}
		if !lexer.IsNumeric(v.text) {
			text, ok := incrementText(v.text)
			return StringValue(text), ok
		}
	}
	return Binary(token.Plus, v, IntValue(1))
}

// Decrement does what -- does, and tells whether the result is known.
func Decrement(v Value) (Value, bool) {
	switch v.kind {
	case Bool, Null:
		return v, true
	case String:
		if v.text == token.TextNone {
			return IntValue(-1), true
		}
		if !lexer.IsNumeric(v.text) {
			return v, true
		}
	}
	return Binary(token.Minus, v, IntValue(1))
}

func digitRangeOf(c byte) (digitRange, bool) {
	for _, r := range digitRanges {
		if r.first <= c && c <= r.last {
			return r, true
		}
	}
	return digitRange{}, false
}

func alphanumeric(text string) bool {
	for i := range len(text) {
		if _, ok := digitRangeOf(text[i]); !ok {
			return false
		}
	}
	return true
}

func incrementText(text string) (string, bool) {
	if !alphanumeric(text) {
		return token.TextNone, false
	}
	next := []byte(text)
	for i := len(next) - 1; i >= 0; i-- {
		r, _ := digitRangeOf(next[i])
		if next[i] != r.last {
			next[i]++
			return string(next), true
		}
		next[i] = r.first
	}
	lead := next[0]
	if lead == token.CharDigitZero {
		lead++
	}
	return string(lead) + string(next), true
}
