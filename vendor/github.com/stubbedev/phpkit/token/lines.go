package token

import "strings"

const lineBreaks = string(rune(CharCarriageReturn)) + string(rune(CharNewline))

func IsLineBreak(c byte) bool { return c == CharNewline || c == CharCarriageReturn }

func HasLineBreak(s string) bool { return strings.ContainsAny(s, lineBreaks) }

func LineBreak(s string) (at, next int) {
	at = strings.IndexAny(s, lineBreaks)
	switch {
	case at < 0:
		return -1, -1
	case s[at] == CharCarriageReturn && at+1 < len(s) && s[at+1] == CharNewline:
		return at, at + 2
	}
	return at, at + 1
}

func NumLines(s string) int {
	for n := 1; ; n++ {
		_, next := LineBreak(s)
		if next < 0 {
			return n
		}
		s = s[next:]
	}
}
