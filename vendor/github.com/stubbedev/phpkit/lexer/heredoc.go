package lexer

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
)

// UnquoteHeredoc gives the value of a heredoc or nowdoc, from its opening to
// its closing label, and whether it has one without evaluating code.
func UnquoteHeredoc(lit string) (string, bool) {
	opening := strings.IndexAny(lit, token.TextCRLF)
	if opening < 0 {
		return token.TextNone, false
	}
	start, _ := newlineEnd(lit, opening)
	closing := strings.LastIndexAny(lit, token.TextCRLF) + 1
	indent := skipSpaces(lit, closing) - closing
	body := token.TextNone
	if closing > start {
		body = unindented(withoutLastNewline(lit[start:closing]), indent)
	}
	if strings.IndexByte(lit[:opening], token.CharSingleQuote) >= 0 {
		return body, true
	}
	if interpolates(body) {
		return token.TextNone, false
	}
	if strings.IndexByte(body, token.CharBackslash) < 0 {
		return body, true
	}
	var buf [literalBuffer]byte
	out, ok := appendUnescaped(buf[:0], body, 0)
	return string(out), ok
}

func withoutLastNewline(text string) string {
	if before, ok := strings.CutSuffix(text, token.TextCRLF); ok {
		return before
	}
	return text[:len(text)-1]
}

func unindented(text string, indent int) string {
	if indent == 0 {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	for text != token.TextNone {
		text = text[min(indent, skipSpaces(text, 0)):]
		end := len(text)
		if nl := strings.IndexAny(text, token.TextCRLF); nl >= 0 {
			end, _ = newlineEnd(text, nl)
		}
		out.WriteString(text[:end])
		text = text[end:]
	}
	return out.String()
}
