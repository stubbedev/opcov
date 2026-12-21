package consumers

import (
	"strings"

	"github.com/stubbedev/opcov/internal/index"
)

func mentions(lowered string, needles map[string]bool) bool {
	for needle := range needles {
		if mentioned(lowered, needle) {
			return true
		}
	}
	return false
}

func mentioned(lowered, needle string) bool {
	boundedStart := index.IsNameByte(needle[0])
	boundedEnd := index.IsNameByte(needle[len(needle)-1])
	for from := 0; ; {
		at := strings.Index(lowered[from:], needle)
		if at < 0 {
			return false
		}
		start := from + at
		end := start + len(needle)
		from = start + 1
		preceding := lowered[:start]
		if boundedStart && (start > 0 && index.IsNameByte(lowered[start-1]) || index.NamesVariable(preceding)) {
			continue
		}
		if boundedEnd && end < len(lowered) && index.IsNameByte(lowered[end]) {
			continue
		}
		return true
	}
}
