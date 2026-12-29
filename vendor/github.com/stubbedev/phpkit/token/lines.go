package token

import "strings"

const lineBreaks = string(rune(CharCarriageReturn)) + string(rune(CharNewline))

func IsLineBreak(c byte) bool { return c == CharNewline || c == CharCarriageReturn }

func HasLineBreak(s string) bool { return strings.ContainsAny(s, lineBreaks) }

// LineBreak finds the first line break: where it is and where the next line starts. Both are
// -1 when there is none.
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

// NumLines counts what follows the last line break as a line, also when it is empty.
func NumLines(s string) int {
	for n := 1; ; n++ {
		_, next := LineBreak(s)
		if next < 0 {
			return n
		}
		s = s[next:]
	}
}
