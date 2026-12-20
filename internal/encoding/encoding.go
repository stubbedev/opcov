package encoding

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/opcov/internal/quote"
)

const (
	Escape          = '%'
	escapedEscape   = "%25"
	upperHex        = "0123456789ABCDEF"
	escapeLength    = 3
	digitZero       = '0'
	digitNine       = '9'
	upperA          = 'A'
	upperF          = 'F'
	lowerA          = 'a'
	lowerF          = 'f'
	letterOffset    = 10
	nibbleBits      = 4
	nibbleMask      = 0x0F
	invalidByteSize = 1
	errNotCanonical = "%s is not in canonical byte encoding: every `%%` must start `%%25` or the `%%XX` escape, in uppercase hex, of a byte that is not part of valid UTF-8"
)

type NotCanonicalError struct {
	Text string
}

func (e *NotCanonicalError) Error() string {
	return fmt.Sprintf(errNotCanonical, quote.Debug(e.Text))
}

func Encode(raw string) string {
	if utf8.ValidString(raw) && strings.IndexByte(raw, Escape) < 0 {
		return raw
	}
	var out strings.Builder
	out.Grow(len(raw) + len(raw)/2)
	for len(raw) > 0 {
		r, size := utf8.DecodeRuneInString(raw)
		switch {
		case r == utf8.RuneError && size == invalidByteSize:
			out.WriteByte(Escape)
			out.WriteByte(upperHex[raw[0]>>nibbleBits])
			out.WriteByte(upperHex[raw[0]&nibbleMask])
		case r == Escape:
			out.WriteString(escapedEscape)
		default:
			out.WriteString(raw[:size])
		}
		raw = raw[size:]
	}
	return out.String()
}

func Unescape(text string) string {
	if strings.IndexByte(text, Escape) < 0 {
		return text
	}
	out := make([]byte, 0, len(text))
	for i := 0; i < len(text); i++ {
		if text[i] == Escape && i+escapeLength <= len(text) {
			high, highOK := hexValue(text[i+1])
			low, lowOK := hexValue(text[i+2])
			if highOK && lowOK {
				out = append(out, high<<nibbleBits|low)
				i += escapeLength - 1
				continue
			}
		}
		out = append(out, text[i])
	}
	return string(out)
}

func hexValue(c byte) (byte, bool) {
	switch {
	case c >= digitZero && c <= digitNine:
		return c - digitZero, true
	case c >= upperA && c <= upperF:
		return c - upperA + letterOffset, true
	case c >= lowerA && c <= lowerF:
		return c - lowerA + letterOffset, true
	}
	return 0, false
}

func Decode(text string) (raw string, err error) {
	if decoded := Unescape(text); Encode(decoded) == text {
		return decoded, nil
	}
	return raw, &NotCanonicalError{Text: text}
}
