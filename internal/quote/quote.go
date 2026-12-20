package quote

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	doubleQuote     = '"'
	backslash       = '\\'
	space           = ' '
	escapedQuote    = `\"`
	escapedSlash    = `\\`
	escapedNul      = `\0`
	escapedTab      = `\t`
	escapedReturn   = `\r`
	escapedNewline  = `\n`
	unicodeOpen     = `\u{`
	unicodeClose    = '}'
	byteOpen        = `\x`
	hexBase         = 16
	byteHexDigits   = 2
	byteHexPadding  = "0"
	quotedOverhead  = 2
	nul             = 0
	tab             = '\t'
	carriageReturn  = '\r'
	newline         = '\n'
	invalidByteSize = 1
)

func Debug(text string) string {
	var out strings.Builder
	out.Grow(len(text) + quotedOverhead)
	out.WriteByte(doubleQuote)
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		if r == utf8.RuneError && size == invalidByteSize {
			out.WriteString(byteOpen)
			digits := strconv.FormatUint(uint64(text[0]), hexBase)
			if len(digits) < byteHexDigits {
				out.WriteString(byteHexPadding)
			}
			out.WriteString(digits)
			text = text[size:]
			continue
		}
		writeRune(&out, r)
		text = text[size:]
	}
	out.WriteByte(doubleQuote)
	return out.String()
}

func writeRune(out *strings.Builder, r rune) {
	switch r {
	case nul:
		out.WriteString(escapedNul)
	case tab:
		out.WriteString(escapedTab)
	case carriageReturn:
		out.WriteString(escapedReturn)
	case newline:
		out.WriteString(escapedNewline)
	case backslash:
		out.WriteString(escapedSlash)
	case doubleQuote:
		out.WriteString(escapedQuote)
	default:
		if graphemeExtend(r) || !printable(r) {
			out.WriteString(unicodeOpen)
			out.WriteString(strconv.FormatUint(uint64(r), hexBase))
			out.WriteByte(unicodeClose)
			return
		}
		out.WriteRune(r)
	}
}

func printable(r rune) bool {
	return r == space || unicode.IsPrint(r)
}

func graphemeExtend(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Other_Grapheme_Extend)
}
