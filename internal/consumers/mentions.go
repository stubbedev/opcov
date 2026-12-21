package consumers

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	variableSigil = '$'
	nameByteFloor = 0x80
	whitespace    = " \t\r\n\f\v"
)

func isNameByte(b byte) bool {
	return b >= nameByteFloor || b == '_' || ('0' <= b && b <= '9') || ('a' <= b && b <= 'z') || ('A' <= b && b <= 'Z')
}

func isVariable(preceding string) bool {
	sigil, ok := strings.CutSuffix(preceding, string(variableSigil))
	return ok && !strings.HasSuffix(strings.TrimRight(sigil, whitespace), token.TextDoubleColon)
}

func mentions(lowered string, needles map[string]bool) bool {
	for needle := range needles {
		if mentioned(lowered, needle) {
			return true
		}
	}
	return false
}

func mentioned(lowered, needle string) bool {
	boundedStart := isNameByte(needle[0])
	boundedEnd := isNameByte(needle[len(needle)-1])
	for from := 0; ; {
		at := strings.Index(lowered[from:], needle)
		if at < 0 {
			return false
		}
		start := from + at
		end := start + len(needle)
		from = start + 1
		preceding := lowered[:start]
		if boundedStart && (start > 0 && isNameByte(lowered[start-1]) || isVariable(preceding)) {
			continue
		}
		if boundedEnd && end < len(lowered) && isNameByte(lowered[end]) {
			continue
		}
		return true
	}
}
