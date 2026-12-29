package lexer

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/stubbedev/phpkit/token"
)

const (
	escapeNewline        = 'n'
	escapeTab            = 't'
	escapeCarriageReturn = 'r'
	escapeVerticalTab    = 'v'
	escapeFormFeed       = 'f'
	escapeEscape         = 'e'
	escapeHex            = 'x'
	escapeUnicode        = 'u'
	maxOctalEscapeDigits = 3
	octalDigitBits       = 3
	utf8ThreeByteLead    = 0xE0
	utf8Continuation     = 0x80
	utf8ContinuationMask = 0x3F
	utf8ContinuationBits = 6
)

var doubleQuotedEscapes = map[byte]byte{
	token.CharBackslash:   token.CharBackslash,
	token.CharDoubleQuote: token.CharDoubleQuote,
	token.CharDollar:      token.CharDollar,
	escapeNewline:         token.CharNewline,
	escapeTab:             token.CharTab,
	escapeCarriageReturn:  token.CharCarriageReturn,
	escapeVerticalTab:     token.CharVerticalTab,
	escapeFormFeed:        token.CharFormFeed,
	escapeEscape:          token.CharEscape,
}

const literalBuffer = 64

// Unquote gives the text of a string literal in single or double quotes, and false for one
// that is not constant.
func Unquote(lit string) (string, bool) {
	body, ok := quotedBody(lit)
	if !ok || strings.IndexByte(body, token.CharBackslash) < 0 {
		return body, ok
	}
	var buf [literalBuffer]byte
	out, ok := AppendUnquoted(buf[:0], lit)
	return string(out), ok
}

// AppendUnquoted appends what Unquote gives to dst.
func AppendUnquoted(dst []byte, lit string) ([]byte, bool) {
	body, ok := quotedBody(lit)
	switch {
	case !ok:
		return dst, false
	case lit[0] == token.CharSingleQuote:
		return appendSingleQuoted(dst, body), true
	}
	return appendUnescaped(dst, body, token.CharDoubleQuote)
}

func quotedBody(lit string) (string, bool) {
	if len(lit) < 2 || (lit[0] != token.CharSingleQuote && lit[0] != token.CharDoubleQuote) || lit[len(lit)-1] != lit[0] {
		return token.TextNone, false
	}
	body := lit[1 : len(lit)-1]
	if lit[0] == token.CharDoubleQuote && interpolates(body) {
		return token.TextNone, false
	}
	return body, true
}

func interpolates(body string) bool {
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case token.CharBackslash:
			i++
		case token.CharDollar, token.CharLeftBrace:
			if startsInterpolation(body, i) {
				return true
			}
		}
	}
	return false
}

func startsInterpolation(text string, at int) bool {
	if at+1 >= len(text) {
		return false
	}
	next := text[at+1]
	if text[at] == token.CharLeftBrace {
		return next == token.CharDollar
	}
	return isLabelStart(next) || next == token.CharLeftBrace
}

func UnescapeStringPart(body string) (string, bool) {
	if strings.IndexByte(body, token.CharBackslash) < 0 {
		return body, true
	}
	var buf [literalBuffer]byte
	out, ok := appendUnescaped(buf[:0], body, token.CharDoubleQuote)
	return string(out), ok
}

// appendUnescaped keeps the backslash before a double quote that does not close
// the text, as in a heredoc.
func appendUnescaped(dst []byte, body string, quote byte) ([]byte, bool) {
	start := len(dst)
	dst = slices.Grow(dst, len(body))
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != token.CharBackslash || i+1 == len(body) {
			dst = append(dst, c)
			continue
		}
		next := body[i+1]
		if decoded, ok := doubleQuotedEscapes[next]; ok && (next != token.CharDoubleQuote || quote == next) {
			dst = append(dst, decoded)
			i++
			continue
		}
		n, width, valid := escapedNumber(body[i+1:])
		if !valid {
			return dst[:start], false
		}
		if width > 0 {
			dst = append(dst, n...)
			i += width
			continue
		}
		dst = append(dst, c)
	}
	return dst, true
}

func appendSingleQuoted(dst []byte, body string) []byte {
	dst = slices.Grow(dst, len(body))
	for i := 0; i < len(body); i++ {
		if body[i] == token.CharBackslash && i+1 < len(body) && (body[i+1] == token.CharBackslash || body[i+1] == token.CharSingleQuote) {
			i++
		}
		dst = append(dst, body[i])
	}
	return dst
}

func escapedNumber(s string) (string, int, bool) {
	switch {
	case isOctalDigit(s[0]):
		var v byte
		end := 0
		for end < len(s) && end < maxOctalEscapeDigits && isOctalDigit(s[end]) {
			v = v<<octalDigitBits | (s[end] - token.CharDigitZero)
			end++
		}
		return string([]byte{v}), end, true
	case s[0] == escapeHex && len(s) > 1 && isHexDigit(s[1]):
		end := 2
		if end < len(s) && isHexDigit(s[end]) {
			end++
		}
		v, _ := strconv.ParseUint(s[1:end], baseHex, 8)
		return string([]byte{byte(v)}), end, true
	case s[0] == escapeUnicode && len(s) > 1 && s[1] == token.CharLeftBrace:
		return codepoint(s)
	}
	return token.TextNone, 0, true
}

func codepoint(s string) (string, int, bool) {
	closing := strings.IndexByte(s, token.CharRightBrace)
	if closing < 0 {
		return token.TextNone, 0, false
	}
	v, err := strconv.ParseUint(s[2:closing], baseHex, 32)
	if err != nil || v > unicode.MaxRune {
		return token.TextNone, 0, false
	}
	if utf16.IsSurrogate(rune(v)) {
		return string([]byte{
			utf8ThreeByteLead | byte(v>>(2*utf8ContinuationBits)),
			utf8Continuation | byte(v>>utf8ContinuationBits)&utf8ContinuationMask,
			utf8Continuation | byte(v)&utf8ContinuationMask,
		}), closing + 1, true
	}
	return string(rune(v)), closing + 1, true
}
