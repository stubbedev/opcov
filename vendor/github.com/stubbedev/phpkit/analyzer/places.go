package analyzer

import (
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

const (
	indexedSteps = 4
	labelEscape  = '\xff'
)

// appendMemberNamed writes the name of a member as one label, so that a name such as
// $ref or a->b is not read as a variable or as a longer path.
func appendMemberNamed(b []byte, name string) []byte {
	if lexer.IsLabel(name) {
		return append(b, name...)
	}
	b = append(b, labelEscape)
	for at := range len(name) {
		if c := name[at]; lexer.IsLabelChar(c) {
			b = append(b, c)
		} else {
			b = append(b, labelEscape, c|utf8.RuneSelf)
		}
	}
	return b
}

// namesMember tells whether a label in a key stands for the member of a name.
func (a *Analyzer) namesMember(label, name string) bool {
	if lexer.IsLabel(name) {
		return label == name
	}
	a.keyBuf = appendMemberNamed(a.keyBuf[:0], name)
	return label == string(a.keyBuf)
}

// eachPlace visits the places a name reads: every variable, static member and
// class in it, and what each of the first steps from there leads to. The rest is
// what the name has behind the place.
func eachPlace(name string, visit func(place, rest string)) {
	eachStep(name, classNameEnd(name, 0), visit)
	for at := 0; at < len(name); at++ {
		switch {
		case name[at] == token.CharDollar:
			if start := at + 1; start < len(name) && lexer.IsLabelChar(name[start]) {
				eachStep(name[start:], labelEnd(name, start)-start, visit)
			}
		case strings.HasPrefix(name[at:], token.TextDoubleColon):
			if start := classNameStart(name, at); start > 0 && start < at && name[start-1] != token.CharDollar {
				eachStep(name[start:], at-start, visit)
			}
			at++
		}
	}
}

// readPlace gives the longest indexed place at the start of a key.
func readPlace(key string) (place string, ok bool) {
	eachStep(key, classNameEnd(key, 0), func(step, _ string) { place, ok = step, true })
	return place, ok
}

func eachStep(name string, end int, visit func(place, rest string)) {
	for steps := 0; end > 0 && steps < indexedSteps; steps++ {
		visit(name[:end], name[end:])
		next := stepEnd(name, end)
		if next == end {
			return
		}
		end = next
	}
}

// nextProperty gives the first property that a path reads and what is behind it. One named
// at run time is given as the prefix of a variable.
func nextProperty(path string) (property, rest string, ok bool) {
	_, rest, ok = strings.Cut(path, pathSeparator)
	if strings.HasPrefix(rest, token.TextVariablePrefix) {
		return token.TextVariablePrefix, rest, ok
	}
	property, rest = splitLabel(rest)
	return property, rest, ok
}

// readsProperty tells whether a path may read a property, or any for no name.
func readsProperty(path, property string) bool {
	for read, rest, more := nextProperty(path); more; read, rest, more = nextProperty(rest) {
		if property == token.TextNone || read == property || read == token.TextVariablePrefix {
			return true
		}
	}
	return false
}

// leadsThrough tells whether a path goes on from another one.
func leadsThrough(path, start string) bool {
	return strings.HasPrefix(path, start) && stepEnd(path, len(start)) > len(start)
}

func labelEnd(name string, at int) int {
	for at < len(name) && lexer.IsLabelChar(name[at]) {
		at++
	}
	return at
}

func classNameEnd(name string, at int) int {
	for at < len(name) && (lexer.IsLabelChar(name[at]) || name[at] == token.CharBackslash) {
		at++
	}
	return at
}

func classNameStart(name string, end int) int {
	for end > 0 && (lexer.IsLabelChar(name[end-1]) || name[end-1] == token.CharBackslash) {
		end--
	}
	return end
}

func stepEnd(name string, at int) int {
	rest := name[at:]
	switch {
	case rest == token.TextNone:
		return at
	case rest[0] == token.CharLeftBracket || rest[0] == token.CharLeftParen:
		return bracketEnd(name, at)
	case strings.HasPrefix(rest, pathSeparator):
		return labelAfter(name, at, at+len(pathSeparator))
	case strings.HasPrefix(rest, token.TextDoubleColon):
		start := at + len(token.TextDoubleColon)
		if strings.HasPrefix(name[start:], token.TextVariablePrefix) {
			start += len(token.TextVariablePrefix)
		}
		return labelAfter(name, at, start)
	}
	return at
}

func labelAfter(name string, at, start int) int {
	if end := labelEnd(name, start); end > start {
		return end
	}
	return at
}

// bracketEnd gives the end of the brackets opened at a position, or that
// position where they are not closed.
func bracketEnd(name string, open int) int {
	depth := 0
	for at := open; at < len(name); at++ {
		switch name[at] {
		case token.CharLeftBracket, token.CharLeftParen:
			depth++
		case token.CharRightBracket, token.CharRightParen:
			if depth--; depth == 0 {
				return at + 1
			}
		case token.CharSingleQuote, token.CharDoubleQuote:
			if at = quoteEnd(name, at); at == len(name) {
				return open
			}
		}
	}
	return open
}

func quoteEnd(name string, open int) int {
	at := open + 1
	for at < len(name) && name[at] != name[open] {
		if name[at] == token.CharBackslash {
			at++
		}
		at++
	}
	return min(at, len(name))
}
