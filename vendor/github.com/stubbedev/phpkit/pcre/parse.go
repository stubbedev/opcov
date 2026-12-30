package pcre

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/token"
)

type nodeKind uint8

const (
	kindConcat nodeKind = iota
	kindAlternation
	kindToken
	kindClass
	kindNegatedClass
	kindRange
	kindQuantified
	kindCapturing
	kindNamed
	kindNonCapturing
	kindReset
	kindAssertion
	kindNegatedAssertion
	kindCondition
	kindOptions
)

type tokenKind uint8

const (
	tokenLiteral tokenKind = iota
	tokenCharacter
	tokenCharType
	tokenPosix
	tokenAnchor
	tokenMatchReset
	tokenBackreference
)

const (
	unbounded   = -1
	rangeBounds = 2
)

type repeatMode uint8

const (
	repeatGreedy repeatMode = iota
	repeatLazy
	repeatPossessive
)

// node is a part of a pattern. The value of kindOptions, and of a kindNonCapturing group
// that has some, are the letters of its options.
type node struct {
	kind     nodeKind
	token    tokenKind
	repeat   repeatMode
	value    string
	escaped  bool
	min, max int
	children []int

	lookbehind bool
	atomic     bool
	verb       bool
}

const (
	escapeDigit       = 'd'
	escapeBackref     = 'g'
	escapeNamedRef    = 'k'
	escapeQuote       = 'Q'
	escapeQuoteEnd    = 'E'
	escapeMatchReset  = 'K'
	escapeHex         = 'x'
	escapeOctal       = 'o'
	escapeControl     = 'c'
	escapeProperty    = 'p'
	escapeNotProperty = 'P'
	modifierExtended  = 'x'
	modifierCaseless  = 'i'
	modifierNamedOnly = 'n'
	modifierDupNames  = 'J'
	groupNamedPython  = 'P'
	groupBranchReset  = '|'
	groupAtomic       = '>'
	groupLookahead    = '='
	groupNegLookahead = '!'
	groupComment      = '#'
	verbMark          = "MARK:"
	verbShortMark     = ":"
	charTypes         = "dDwWsShHvVRNXC"
	anchorEscapes     = "bBAzZG"
	characterEscapes  = "aefnrt"
	optionLetters     = "imnsxUXJ-^"
	digitText         = "0"
	escapeCluster     = 'X'
	escapeNewline     = 'R'
	posixKinds        = ":.="
	quantifiers       = "*+?"
	baseOctal         = 8
	bitsOctal         = 9
	LeadingSpace      = token.TextBlanks + "\n\v\f\r"
	knownModifiers    = "imsxADSUuXJnr \n\r"
)

const (
	msgDelimiter   = "the pattern has no delimiters"
	msgModifier    = "the pattern has an unknown modifier"
	msgUnsupported = "the pattern uses a construct whose captures are not modelled"
	msgSyntax      = "the pattern is not valid"
)

var (
	ErrDelimiter   = errors.New(msgDelimiter)
	ErrModifier    = errors.New(msgModifier)
	ErrUnsupported = errors.New(msgUnsupported)
	ErrSyntax      = errors.New(msgSyntax)
)

type parser struct {
	src      string
	at       int
	extended bool
	nodes    []node
	pending  []int
	children []int
}

var parsers = sync.Pool{New: func() any { return &parser{} }}

func newParser(body, modifiers string) *parser {
	p := parsers.Get().(*parser)
	p.src, p.extended = body, strings.IndexByte(modifiers, modifierExtended) >= 0
	return p
}

func (p *parser) release() {
	clear(p.nodes)
	*p = parser{nodes: p.nodes[:0], pending: p.pending[:0], children: p.children[:0]}
	parsers.Put(p)
}

func (p *parser) pattern() (int, error) {
	root, err := p.alternation()
	if err == nil && !p.done() {
		err = ErrSyntax
	}
	return root, err
}

func (p *parser) add(n node) int {
	p.nodes = append(p.nodes, n)
	return len(p.nodes) - 1
}

func (p *parser) push(n node) { p.pending = append(p.pending, p.add(n)) }

func (p *parser) pop() int {
	last := len(p.pending) - 1
	n := p.pending[last]
	p.pending = p.pending[:last]
	return n
}

func (p *parser) childrenFrom(mark int) []int {
	children := p.keep(p.pending[mark:]...)
	p.pending = p.pending[:mark]
	return children
}

func (p *parser) keep(children ...int) []int {
	from := len(p.children)
	p.children = append(p.children, children...)
	return slices.Clip(p.children[from:])
}

func (p *parser) done() bool { return p.at >= len(p.src) }

func (p *parser) peek() byte { return p.src[p.at] }

func (p *parser) skipIgnored() {
	if !p.extended {
		return
	}
	for !p.done() {
		switch p.peek() {
		case token.CharSpace, token.CharTab, token.CharNewline, token.CharCarriageReturn, token.CharFormFeed, token.CharVerticalTab:
			p.at++
		case token.CharHash:
			end := strings.IndexByte(p.src[p.at:], token.CharNewline)
			if end < 0 {
				p.at = len(p.src)
				return
			}
			p.at += end + 1
		default:
			return
		}
	}
}

func (p *parser) alternation() (int, error) {
	mark := len(p.pending)
	for {
		branch, err := p.concat()
		if err != nil {
			return 0, err
		}
		p.pending = append(p.pending, branch)
		p.skipIgnored()
		if p.done() || p.peek() != token.CharVerticalBar {
			break
		}
		p.at++
	}
	if len(p.pending) == mark+1 {
		return p.pop(), nil
	}
	return p.add(node{kind: kindAlternation, children: p.childrenFrom(mark)}), nil
}

func (p *parser) concat() (int, error) {
	mark := len(p.pending)
	for {
		p.skipIgnored()
		if p.done() || p.peek() == token.CharVerticalBar || p.peek() == token.CharRightParen {
			break
		}
		before := len(p.pending)
		if err := p.atom(); err != nil {
			return 0, err
		}
		if len(p.pending) == before {
			if p.quantified() {
				return 0, ErrUnsupported
			}
			continue
		}
		last, err := p.quantifier(p.pop())
		if err != nil {
			return 0, err
		}
		p.pending = append(p.pending, last)
	}
	switch len(p.pending) - mark {
	case 0:
		return p.add(node{kind: kindToken, token: tokenLiteral}), nil
	case 1:
		return p.pop(), nil
	}
	return p.add(node{kind: kindConcat, children: p.childrenFrom(mark)}), nil
}

func (p *parser) quantified() bool {
	p.skipIgnored()
	return !p.done() && (strings.IndexByte(quantifiers, p.peek()) >= 0 || p.peek() == token.CharLeftBrace)
}

func (p *parser) quantifier(atom int) (int, error) {
	if !p.quantified() {
		return atom, nil
	}
	low, high := 0, unbounded
	switch p.peek() {
	case token.CharQuestion:
		high = 1
		p.at++
	case token.CharAsterisk:
		p.at++
	case token.CharPlus:
		low = 1
		p.at++
	case token.CharLeftBrace:
		n, m, size, ok := braces(p.src[p.at:])
		if !ok {
			return atom, nil
		}
		if n > maxRepeat || m > maxRepeat || m != unbounded && m < n {
			return 0, ErrSyntax
		}
		low, high = n, m
		p.at += size
	}
	if p.nodes[atom].matchesNothing() {
		return 0, ErrSyntax
	}
	p.skipIgnored()
	mode := repeatGreedy
	if !p.done() {
		switch p.peek() {
		case token.CharQuestion:
			mode = repeatLazy
			p.at++
		case token.CharPlus:
			mode = repeatPossessive
			p.at++
		}
	}
	return p.add(node{kind: kindQuantified, repeat: mode, min: low, max: high, children: p.keep(atom)}), nil
}

// matchesNothing tells whether the node is one that PCRE lets no quantifier follow, as it takes no text.
func (n node) matchesNothing() bool {
	return n.kind == kindToken && (n.token == tokenAnchor || n.token == tokenMatchReset)
}

func braces(s string) (low, high, size int, ok bool) {
	end := strings.IndexByte(s, token.CharRightBrace)
	if end < 0 {
		return 0, 0, 0, false
	}
	inner := s[1:end]
	first, second, ranged := strings.Cut(inner, string(rune(token.CharComma)))
	low, okLow := number(first)
	if !okLow {
		return 0, 0, 0, false
	}
	high = low
	if ranged {
		high = unbounded
		if second != token.TextNone {
			m, okHigh := number(second)
			if !okHigh {
				return 0, 0, 0, false
			}
			high = m
		}
	}
	return low, high, end + 1, true
}

func number(s string) (int, bool) {
	if s == token.TextNone {
		return 0, false
	}
	n := 0
	for i := range len(s) {
		if !token.IsDigit(s[i]) {
			return 0, false
		}
		n = min(n*10+int(s[i]-token.CharDigitZero), maxRepeat+1)
	}
	return n, true
}

func (p *parser) atom() error {
	switch c := p.peek(); c {
	case token.CharLeftParen:
		return p.group()
	case token.CharLeftBracket:
		return p.class()
	case token.CharBackslash:
		return p.escape(false)
	case token.CharAsterisk, token.CharPlus, token.CharQuestion:
		return ErrSyntax
	case token.CharCaret, token.CharDollar:
		p.at++
		p.push(node{kind: kindToken, token: tokenAnchor, value: p.src[p.at-1 : p.at]})
		return nil
	case token.CharDot:
		p.at++
		p.push(node{kind: kindToken, token: tokenLiteral, value: string(rune(c))})
		return nil
	}
	p.literal()
	return nil
}

func (p *parser) literal() {
	r, size := utf8.DecodeRuneInString(p.src[p.at:])
	if r == utf8.RuneError {
		size = 1
	}
	text := p.src[p.at : p.at+size]
	p.at += size
	p.push(node{kind: kindToken, token: tokenLiteral, value: text})
}

func isOctal(c byte) bool { return c >= token.CharDigitZero && c <= token.CharDigitSeven }

func (p *parser) escape(inClass bool) error {
	start := p.at
	p.at++
	if p.done() {
		return ErrUnsupported
	}
	c := p.peek()
	p.at++
	raw := func() { p.push(node{kind: kindToken, token: tokenCharacter, value: p.src[start:p.at]}) }
	switch {
	case c == escapeQuote && inClass:
		return ErrUnsupported
	case c == escapeQuote:
		end := strings.Index(p.src[p.at:], string([]byte{token.CharBackslash, escapeQuoteEnd}))
		quoted := p.src[p.at:]
		if end >= 0 {
			quoted = p.src[p.at : p.at+end]
			p.at += end + 2
		} else {
			p.at = len(p.src)
		}
		for _, r := range quoted {
			p.push(node{kind: kindToken, token: tokenLiteral, value: string(r), escaped: true})
		}
		return nil
	case strings.IndexByte(charTypes, c) >= 0:
		p.push(node{kind: kindToken, token: tokenCharType, value: p.src[start:p.at]})
		return nil
	case c == escapeProperty || c == escapeNotProperty:
		if !p.done() && p.peek() == token.CharLeftBrace {
			end := strings.IndexByte(p.src[p.at:], token.CharRightBrace)
			if end < 0 {
				return ErrUnsupported
			}
			p.at += end + 1
		} else if !p.done() {
			p.at++
		}
		p.push(node{kind: kindToken, token: tokenCharType, value: p.src[start:p.at]})
		return nil
	case !inClass && strings.IndexByte(anchorEscapes, c) >= 0:
		p.push(node{kind: kindToken, token: tokenAnchor, value: p.src[start+1 : p.at]})
		return nil
	case !inClass && c == escapeMatchReset:
		p.push(node{kind: kindToken, token: tokenMatchReset})
		return nil
	case !inClass && c >= token.CharDigitOne && c <= token.CharDigitNine:
		for !p.done() && token.IsDigit(p.peek()) {
			p.at++
		}
		p.push(node{kind: kindToken, token: tokenBackreference, value: p.src[start+1 : p.at]})
		return nil
	case !inClass && (c == escapeBackref || c == escapeNamedRef):
		if p.done() {
			return ErrUnsupported
		}
		switch open := p.peek(); {
		case c == escapeBackref && (open == token.CharLessThan || open == token.CharSingleQuote):
			return ErrUnsupported
		case open == token.CharLeftBrace || open == token.CharLessThan || open == token.CharSingleQuote:
			end := strings.IndexByte(p.src[p.at+1:], closing(open))
			if end < 0 {
				return ErrUnsupported
			}
			p.at += end + 2
		default:
			if open == token.CharMinus {
				p.at++
			}
			for !p.done() && token.IsDigit(p.peek()) {
				p.at++
			}
		}
		p.push(node{kind: kindToken, token: tokenBackreference})
		return nil
	case c == escapeHex || c == escapeOctal:
		if !p.done() && p.peek() == token.CharLeftBrace {
			end := strings.IndexByte(p.src[p.at:], token.CharRightBrace)
			if end < 0 {
				return ErrUnsupported
			}
			p.at += end + 1
		} else if c == escapeHex {
			for i := 0; i < 2 && !p.done() && isHex(p.peek()); i++ {
				p.at++
			}
		}
		raw()
		return nil
	case c == escapeControl:
		if !p.done() {
			p.at++
		}
		raw()
		return nil
	case isOctal(c):
		for i := 0; i < 2 && !p.done() && isOctal(p.peek()); i++ {
			p.at++
		}
		raw()
		return nil
	case strings.IndexByte(characterEscapes, c) >= 0:
		raw()
		return nil
	}
	p.at = start + 1
	r, size := utf8.DecodeRuneInString(p.src[p.at:])
	if r == utf8.RuneError {
		size = 1
	}
	text := p.src[p.at : p.at+size]
	p.at += size
	p.push(node{kind: kindToken, token: tokenLiteral, value: text, escaped: true})
	return nil
}

func isHex(c byte) bool {
	return token.IsDigit(c) || c >= token.CharLowerA && c <= token.CharLowerF || c >= token.CharUpperA && c <= token.CharUpperF
}

func closing(open byte) byte {
	switch open {
	case token.CharLeftBrace:
		return token.CharRightBrace
	case token.CharLessThan:
		return token.CharGreaterThan
	case token.CharLeftParen:
		return token.CharRightParen
	case token.CharLeftBracket:
		return token.CharRightBracket
	}
	return open
}

func (p *parser) class() error {
	p.at++
	kind := kindClass
	if !p.done() && p.peek() == token.CharCaret {
		kind = kindNegatedClass
		p.at++
	}
	mark := len(p.pending)
	first := true
	for {
		if p.done() {
			return ErrSyntax
		}
		c := p.peek()
		if c == token.CharRightBracket && !first {
			p.at++
			break
		}
		first = false
		if c == token.CharLeftBracket && p.at+1 < len(p.src) && strings.IndexByte(posixKinds, p.src[p.at+1]) >= 0 {
			if end := p.posixEnd(); end >= 0 {
				p.push(node{kind: kindToken, token: tokenPosix, value: p.src[p.at:end]})
				p.at = end
				continue
			}
		}
		if err := p.classItem(); err != nil {
			return err
		}
		if p.at+1 < len(p.src) && p.peek() == token.CharMinus && p.src[p.at+1] != token.CharRightBracket {
			p.at++
			if err := p.classItem(); err != nil {
				return err
			}
			bounds := p.childrenFrom(len(p.pending) - rangeBounds)
			if p.descending(bounds[0], bounds[1]) {
				return ErrSyntax
			}
			p.push(node{kind: kindRange, children: bounds})
		}
	}
	p.push(node{kind: kind, children: p.childrenFrom(mark)})
	return nil
}

func (p *parser) classItem() error {
	if p.peek() == token.CharBackslash {
		return p.escape(true)
	}
	p.literal()
	return nil
}

func (p *parser) descending(lower, upper int) bool {
	from, known := p.nodes[lower].code()
	to, comparable := p.nodes[upper].code()
	return known && comparable && from > to
}

// code gives the code of a character written as itself or in octal.
func (n node) code() (uint64, bool) {
	switch {
	case n.token == tokenLiteral && len(n.value) == 1:
		return uint64(n.value[0]), true
	case n.token == tokenCharacter && isOctal(n.value[1]):
		code, err := strconv.ParseUint(n.value[1:], baseOctal, bitsOctal)
		return code, err == nil
	}
	return 0, false
}

func (p *parser) group() error {
	outer := p.extended
	p.at++
	if p.done() {
		return ErrSyntax
	}
	if p.peek() == token.CharAsterisk {
		end := strings.IndexByte(p.src[p.at:], token.CharRightParen)
		if end < 0 {
			return ErrSyntax
		}
		verb := p.src[p.at+1 : p.at+end]
		if verb != token.TextNone && token.IsLowerASCII(verb[0]) {
			return ErrUnsupported
		}
		p.at += end + 1
		if strings.HasPrefix(verb, verbMark) || strings.HasPrefix(verb, verbShortMark) {
			return ErrUnsupported
		}
		p.push(node{kind: kindOptions, verb: true})
		return nil
	}
	kind := kindCapturing
	name, lookbehind, atomic := token.TextNone, false, false
	if p.peek() == token.CharQuestion {
		p.at++
		if p.done() {
			return ErrSyntax
		}
		switch c := p.peek(); {
		case c == token.CharColon:
			kind = kindNonCapturing
			p.at++
		case c == groupBranchReset:
			kind = kindReset
			p.at++
		case c == groupAtomic:
			kind, atomic = kindNonCapturing, true
			p.at++
		case c == groupLookahead:
			kind = kindAssertion
			p.at++
		case c == groupNegLookahead:
			kind = kindNegatedAssertion
			p.at++
		case c == groupComment:
			end := strings.IndexByte(p.src[p.at:], token.CharRightParen)
			if end < 0 {
				return ErrSyntax
			}
			p.at += end + 1
			return nil
		case c == token.CharLessThan && p.at+1 < len(p.src) && (p.src[p.at+1] == groupLookahead || p.src[p.at+1] == groupNegLookahead):
			kind = kindAssertion
			if p.src[p.at+1] == groupNegLookahead {
				kind = kindNegatedAssertion
			}
			lookbehind = true
			p.at += 2
		case c == token.CharLessThan || c == token.CharSingleQuote || c == groupNamedPython && p.at+1 < len(p.src) && p.src[p.at+1] == token.CharLessThan:
			if c == groupNamedPython {
				p.at++
				c = p.peek()
			}
			end := strings.IndexByte(p.src[p.at+1:], closing(c))
			if end < 0 {
				return ErrSyntax
			}
			name = p.src[p.at+1 : p.at+1+end]
			kind = kindNamed
			p.at += end + 2
		case c == token.CharLeftParen:
			kind = kindCondition
			if p.at+1 < len(p.src) && p.src[p.at+1] == token.CharQuestion {
				return ErrUnsupported
			}
			end := strings.IndexByte(p.src[p.at:], token.CharRightParen)
			if end < 0 {
				return ErrSyntax
			}
			p.at += end + 1
		case strings.IndexByte(optionLetters, c) >= 0:
			enabled, from := true, p.at
			for ; !p.done() && strings.IndexByte(optionLetters, p.peek()) >= 0; p.at++ {
				switch p.peek() {
				case modifierExtended:
					p.extended = enabled
				case token.CharMinus:
					enabled = false
				case token.CharCaret:
					p.extended = false
				}
			}
			if p.done() {
				return ErrSyntax
			}
			name = p.src[from:p.at]
			if p.peek() == token.CharRightParen {
				p.at++
				p.push(node{kind: kindOptions, value: name})
				return nil
			}
			if p.peek() != token.CharColon {
				return ErrSyntax
			}
			kind = kindNonCapturing
			p.at++
		default:
			return ErrUnsupported
		}
	}
	content, err := p.alternation()
	if err != nil {
		return err
	}
	if p.done() || p.peek() != token.CharRightParen {
		return ErrSyntax
	}
	p.at++
	p.extended = outer
	p.push(node{kind: kind, value: name, children: p.keep(content), lookbehind: lookbehind, atomic: atomic})
	return nil
}

// Split takes a pattern apart: what is between its delimiters, and its modifiers.
func Split(pattern string) (body, modifiers string, err error) {
	pattern = strings.TrimLeft(pattern, LeadingSpace)
	if pattern == token.TextNone {
		return token.TextNone, token.TextNone, ErrDelimiter
	}
	open := pattern[0]
	if token.IsDigit(open) || token.IsLetterASCII(open) || open == token.CharBackslash || open == 0 {
		return token.TextNone, token.TextNone, ErrDelimiter
	}
	end := delimiterEnd(pattern[1:], open, closing(open))
	if end < 0 {
		return token.TextNone, token.TextNone, ErrDelimiter
	}
	body, modifiers = pattern[1:end+1], pattern[end+2:]
	if strings.Trim(modifiers, knownModifiers) != token.TextNone {
		return token.TextNone, token.TextNone, ErrModifier
	}
	return body, modifiers, nil
}

func delimiterEnd(s string, open, closed byte) int {
	depth := 1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case token.CharBackslash:
			i++
		case closed:
			if depth--; depth == 0 {
				return i
			}
		case open:
			depth++
		}
	}
	return -1
}
