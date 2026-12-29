package lexer

import "github.com/stubbedev/phpkit/token"

// IsNumeric tells what is_numeric() does of a string.
func IsNumeric(s string) bool {
	s = s[skipNumericSpace(s, 0):]
	number := len(LeadingNumber(s))
	return number > 0 && skipNumericSpace(s, number) == len(s)
}

// LeadingNumber gives the number that s starts with, as (int) and (float) read it.
func LeadingNumber(s string) string {
	i := skipSign(s, 0)
	whole := digitsFrom(s, i)
	i += whole
	fraction := 0
	if i < len(s) && s[i] == token.CharDot {
		fraction = digitsFrom(s, i+1)
		i += 1 + fraction
	}
	if whole == 0 && fraction == 0 {
		return token.TextNone
	}
	if i < len(s) && token.LowerASCII(s[i]) == exponentMarker {
		at := skipSign(s, i+1)
		if exponent := digitsFrom(s, at); exponent > 0 {
			i = at + exponent
		}
	}
	return s[:i]
}

func skipSign(s string, i int) int {
	if i < len(s) && (s[i] == token.CharPlus || s[i] == token.CharMinus) {
		return i + 1
	}
	return i
}

func digitsFrom(s string, i int) int {
	n := 0
	for i+n < len(s) && isDigit(s[i+n]) {
		n++
	}
	return n
}

func TrimNumericSpace(s string) string {
	s = s[skipNumericSpace(s, 0):]
	for len(s) > 0 && IsNumericSpace(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}

func skipNumericSpace(s string, i int) int {
	for i < len(s) && IsNumericSpace(s[i]) {
		i++
	}
	return i
}

func IsNumericSpace(c byte) bool {
	switch c {
	case token.CharSpace, token.CharTab, token.CharNewline, token.CharCarriageReturn, token.CharVerticalTab, token.CharFormFeed:
		return true
	}
	return false
}
