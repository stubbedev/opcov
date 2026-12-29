package pcre

import (
	"math/bits"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/token"
)

type opcode uint8

const (
	opMatch opcode = iota
	opChar
	// opSplit goes on at next, or at other when that fails.
	opSplit
	opJump
	// opEnter notes where a round of a loop begins, and opAgain ends the loop after a
	// round that matched nothing.
	opEnter
	opAgain
	opAssert
	// opCut begins what is matched at most one way, and opCommit drops the other ways.
	opCut
	opCommit
	// opLook begins an assertion, whose second slot holds where it began, and opFound ends
	// one that holds. opNever begins one that
	// must not hold, opRefuse ends it.
	opLook
	opFound
	opNever
	opRefuse
	opBack
	opOpen
	opClose
	opGroup
)

const (
	maxInstructions = 4096
	maxSlots        = 256
	asciiChars      = 128
	setWords        = 2
	wordBits        = 64
	slotBits        = 32
	octalBase       = 8
	decimalBase     = 10
	hexBase         = 16

	anchorSubject    = 'A'
	anchorSubjectEnd = 'z'
	anchorLastLine   = 'Z'
	anchorBoundary   = 'b'
	anchorInside     = 'B'
	anchorFirst      = 'G'

	modifierMultiline  = 'm'
	modifierDotAll     = 's'
	modifierDollarOnly = 'D'
	modifierUngreedy   = 'U'
	modifierDuplicates = 'J'

	typeDigit         = 'd'
	typeNotDigit      = 'D'
	typeWord          = 'w'
	typeNotWord       = 'W'
	typeSpace         = 's'
	typeNotSpace      = 'S'
	typeHorizontal    = 'h'
	typeNotHorizontal = 'H'
	typeVertical      = 'v'
	typeNotVertical   = 'V'
	typeNotNewline    = 'N'

	escapeAlarm   = 'a'
	escapeEscape  = 'e'
	escapeForm    = 'f'
	escapeNewLine = 'n'
	escapeReturn  = 'r'
	escapeTab     = 't'

	charAlarm     = 0x07
	charBackspace = 0x08
	charDelete    = 0x7f
	controlBit    = 0x40

	caretText     = string(rune(token.CharCaret))
	bracesText    = string(rune(token.CharLeftBrace)) + string(rune(token.CharRightBrace))
	escapedDigits = "123456789"
)

// charSet is a set of ASCII characters. Others are never part of an input that is built.
type charSet [setWords]uint64

func (s *charSet) add(c byte) {
	if c < asciiChars {
		s[c/wordBits] |= 1 << (c % wordBits)
	}
}

func (s charSet) has(c byte) bool { return c < asciiChars && s[c/wordBits]&(1<<(c%wordBits)) != 0 }

func (s charSet) empty() bool { return s == charSet{} }

// single tells whether the set holds one character, or one letter in both cases.
func (s charSet) single() bool {
	both := charSet{}.with(token.LowerASCII(s.first())).with(token.UpperASCII(s.first()))
	return !s.empty() && s.or(both) == both
}

func (s charSet) first() byte {
	if s[0] != 0 {
		return byte(bits.TrailingZeros64(s[0]))
	}
	return byte(wordBits + bits.TrailingZeros64(s[1]))
}

func (s charSet) with(c byte) charSet {
	s.add(c)
	return s
}

func (s charSet) or(o charSet) charSet { return charSet{s[0] | o[0], s[1] | o[1]} }

func (s charSet) and(o charSet) charSet { return charSet{s[0] & o[0], s[1] & o[1]} }

func (s charSet) not() charSet { return charSet{^s[0], ^s[1]} }

func charsWhere(holds func(byte) bool) charSet {
	var s charSet
	for c := range byte(asciiChars) {
		if holds(c) {
			s.add(c)
		}
	}
	return s
}

func isWord(c byte) bool {
	return token.IsLetterASCII(c) || token.IsDigit(c) || c == token.CharUnderscore
}

func isBlank(c byte) bool { return c == token.CharSpace || c == token.CharTab }

func isVertical(c byte) bool { return c >= token.CharNewline && c <= token.CharCarriageReturn }

func isSpace(c byte) bool { return isVertical(c) || isBlank(c) }

func isGraph(c byte) bool { return c > token.CharSpace && c < charDelete }

func isPunct(c byte) bool { return isGraph(c) && !token.IsLetterASCII(c) && !token.IsDigit(c) }

func isControl(c byte) bool { return c < token.CharSpace || c == charDelete }

var posixClasses = map[string]func(byte) bool{
	posixAlpha: token.IsLetterASCII, posixDigit: token.IsDigit, posixWord: isWord, posixUpper: token.IsUpperASCII, posixLower: token.IsLowerASCII,
	posixSpace: isSpace, posixBlank: isBlank, posixPunct: isPunct, posixCntrl: isControl, posixGraph: isGraph, posixXdigit: isHex,
	posixAlnum: func(c byte) bool { return token.IsLetterASCII(c) || token.IsDigit(c) },
	posixPrint: func(c byte) bool { return isGraph(c) || c == token.CharSpace },
	posixASCII: func(c byte) bool { return c < asciiChars },
}

type instruction struct {
	op          opcode
	anchor      byte
	fold        bool
	next, other int32
	slot        int32
	set         charSet
}

type options struct{ caseless, multiline, dotAll, dollarOnly, ungreedy bool }

// with gives the options that letters such as "i-s" leave.
func (o options) with(letters string) options {
	enabled := true
	for _, c := range []byte(letters) {
		switch c {
		case token.CharMinus:
			enabled = false
		case token.CharCaret:
			o.caseless, o.multiline, o.dotAll = false, false, false
		case modifierCaseless:
			o.caseless = enabled
		case modifierMultiline:
			o.multiline = enabled
		case modifierDotAll:
			o.dotAll = enabled
		case modifierDollarOnly:
			o.dollarOnly = enabled
		case modifierUngreedy:
			o.ungreedy = enabled
		}
	}
	return o
}

type program struct {
	code     []instruction
	slots    int32
	captures int32
	// refers is the highest group that a reference names.
	refers int32
	resets bool
}

// compiler turns a parsed pattern into a program that tries the ways to match in the
// order in which PCRE does. It fails for what it has no instruction for.
type compiler struct {
	*parser
	program
	options
	failed bool
}

func (p *parser) compile(root int, modifiers string) (program, bool) {
	c := compiler{parser: p, options: options{}.with(modifiers)}
	c.compileNode(root)
	c.emit(instruction{op: opMatch})
	unnumbered := c.resets || strings.IndexByte(modifiers, modifierNamedOnly) >= 0 || strings.IndexByte(modifiers, modifierDuplicates) >= 0
	return c.program, !c.failed && c.refers <= c.captures && (c.refers == 0 || !unnumbered)
}

func (c *compiler) emit(i instruction) int32 {
	at := int32(len(c.code))
	if len(c.code) >= maxInstructions {
		c.failed = true
		return 0
	}
	i.next = at + 1
	c.code = append(c.code, i)
	return at
}

func (c *compiler) here() int32 { return int32(len(c.code)) }

func (c *compiler) slot() int32 {
	c.slots++
	c.failed = c.failed || c.slots > maxSlots
	return c.slots - 1
}

func (c *compiler) compileNode(n int) {
	if c.failed {
		return
	}
	switch nd := c.nodes[n]; nd.kind {
	case kindToken:
		c.compileToken(nd)
	case kindClass, kindNegatedClass:
		c.emit(instruction{op: opChar, set: c.classSet(nd)})
	case kindConcat:
		for _, child := range nd.children {
			c.compileNode(child)
		}
	case kindAlternation:
		c.alternatives(nd.children)
	case kindQuantified:
		c.repeated(nd)
	case kindCapturing, kindNamed:
		c.captures++
		group := c.captures
		c.emit(instruction{op: opOpen, slot: group})
		c.scoped(nd)
		c.emit(instruction{op: opClose, slot: group})
	case kindNonCapturing:
		if nd.atomic {
			c.atomic(func() { c.scoped(nd) })
			return
		}
		c.scoped(nd)
	case kindReset:
		c.resets = true
		c.scoped(nd)
	case kindAssertion, kindNegatedAssertion:
		c.looking(nd)
	case kindOptions:
		c.failed = c.failed || nd.verb
		c.options = c.with(nd.value)
	default:
		c.failed = true
	}
}

// scoped compiles what a group holds, whose options end with it.
func (c *compiler) scoped(group node) {
	outer := c.options
	if group.kind == kindNonCapturing {
		c.options = outer.with(group.value)
	}
	c.compileNode(group.children[0])
	c.options = outer
}

func (c *compiler) atomic(body func()) {
	slot := c.slot()
	c.emit(instruction{op: opCut, slot: slot})
	body()
	c.emit(instruction{op: opCommit, slot: slot})
}

func (c *compiler) alternatives(branches []int) {
	var ends []int32
	for i, b := range branches {
		if i == len(branches)-1 {
			c.compileNode(b)
			break
		}
		split := c.emit(instruction{op: opSplit})
		c.compileNode(b)
		ends = append(ends, c.emit(instruction{op: opJump}))
		if c.failed {
			return
		}
		c.code[split].other = c.here()
	}
	for _, end := range ends {
		c.code[end].next = c.here()
	}
}

func (c *compiler) repeated(nd node) {
	if nd.repeat == repeatPossessive {
		c.atomic(func() { c.rounds(nd, false) })
		return
	}
	c.rounds(nd, (nd.repeat == repeatLazy) != c.ungreedy)
}

func (c *compiler) rounds(nd node, lazy bool) {
	captures := c.captures
	round := func() {
		c.captures = captures
		c.compileNode(nd.children[0])
	}
	for i := 0; i < nd.min-1 && !c.failed; i++ {
		round()
	}
	if nd.max != unbounded {
		if nd.min > 0 {
			round()
		}
		var skips []int32
		for i := nd.min; i < nd.max && !c.failed; i++ {
			skips = append(skips, c.emit(instruction{op: opSplit}))
			round()
		}
		c.captures = max(c.captures, captures+c.capturesIn(nd.children[0]))
		if c.failed {
			return
		}
		for _, at := range skips {
			c.choose(at, at+1, c.here(), lazy)
		}
		return
	}
	skip := int32(-1)
	if nd.min == 0 {
		skip = c.emit(instruction{op: opSplit})
	}
	slot := c.slot()
	first := c.emit(instruction{op: opEnter, slot: slot})
	round()
	again := c.emit(instruction{op: opAgain, slot: slot})
	split := c.emit(instruction{op: opSplit})
	if c.failed {
		return
	}
	c.code[again].other = c.here()
	c.choose(split, first, c.here(), lazy)
	if skip >= 0 {
		c.choose(skip, first, c.here(), lazy)
	}
}

func (c *compiler) choose(split, body, after int32, lazy bool) {
	if lazy {
		body, after = after, body
	}
	c.code[split].next, c.code[split].other = body, after
}

func (c *compiler) capturesIn(n int) int32 {
	nd, count := c.nodes[n], int32(0)
	switch nd.kind {
	case kindCapturing, kindNamed:
		count++
	case kindClass, kindNegatedClass, kindToken:
		return 0
	}
	for _, child := range nd.children {
		count += c.capturesIn(child)
	}
	return count
}

func (c *compiler) looking(nd node) {
	begin, end := opLook, opFound
	if nd.kind == kindNegatedAssertion {
		begin, end = opNever, opRefuse
	}
	slot := c.slot()
	c.slot()
	first := c.emit(instruction{op: begin, slot: slot})
	content := nd.children[0]
	if nd.lookbehind {
		c.behind(content)
	} else {
		c.scoped(nd)
	}
	c.emit(instruction{op: end, slot: slot})
	if !c.failed {
		c.code[first].other = c.here()
	}
}

func (c *compiler) behind(content int) {
	branches := []int{content}
	if nd := c.nodes[content]; nd.kind == kindAlternation {
		branches = nd.children
	}
	outer := c.options
	var ends []int32
	for i, b := range branches {
		l := c.length(b)
		if l.unknown || l.min != l.max {
			c.failed = true
			return
		}
		split := int32(-1)
		if i < len(branches)-1 {
			split = c.emit(instruction{op: opSplit})
		}
		c.emit(instruction{op: opBack, slot: int32(l.min)})
		c.compileNode(b)
		if c.failed {
			return
		}
		if split >= 0 {
			ends = append(ends, c.emit(instruction{op: opJump}))
			c.code[split].other = c.here()
		}
	}
	for _, end := range ends {
		c.code[end].next = c.here()
	}
	c.options = outer
}

func (c *compiler) compileToken(nd node) {
	switch nd.token {
	case tokenMatchReset:
	case tokenAnchor:
		c.compileAnchor(nd.value[0])
	case tokenBackreference:
		group, err := strconv.ParseInt(nd.value, decimalBase, slotBits)
		if err != nil {
			c.failed = true
			return
		}
		c.refers = max(c.refers, int32(group))
		c.emit(instruction{op: opGroup, slot: int32(group), fold: c.caseless})
	default:
		if nd.value != token.TextNone {
			c.emit(instruction{op: opChar, set: c.tokenSet(nd, false)})
		}
	}
}

func (c *compiler) compileAnchor(anchor byte) {
	switch anchor {
	case token.CharCaret:
		if !c.multiline {
			anchor = anchorSubject
		}
	case token.CharDollar:
		if !c.multiline {
			anchor = anchorLastLine
			if c.dollarOnly {
				anchor = anchorSubjectEnd
			}
		}
	case anchorFirst:
		anchor = anchorSubject
	}
	c.emit(instruction{op: opAssert, anchor: anchor})
}

func (c *compiler) classSet(nd node) charSet {
	var s charSet
	for _, child := range nd.children {
		item := c.nodes[child]
		if item.kind != kindRange {
			s = s.or(c.tokenSet(item, true))
			continue
		}
		low, okLow := c.character(c.nodes[item.children[0]], true)
		high, okHigh := c.character(c.nodes[item.children[1]], true)
		if !okLow || !okHigh {
			c.failed = true
			return s
		}
		s = s.or(c.folded(charsWhere(func(b byte) bool { return low <= rune(b) && rune(b) <= high })))
	}
	if nd.kind == kindNegatedClass {
		return s.not()
	}
	return s
}

func (c *compiler) folded(s charSet) charSet {
	if !c.caseless {
		return s
	}
	return charsWhere(func(b byte) bool { return s.has(token.LowerASCII(b)) || s.has(token.UpperASCII(b)) })
}

func (c *compiler) tokenSet(nd node, inClass bool) charSet {
	switch nd.token {
	case tokenPosix:
		name := strings.Replace(nd.value, caretText, token.TextNone, 1)
		negated := name != nd.value
		holds, ok := posixClasses[name]
		if !ok {
			c.failed = true
			return charSet{}
		}
		s := c.folded(charsWhere(holds))
		if negated {
			return s.not()
		}
		return s
	case tokenCharType:
		return c.typeSet(nd.value)
	}
	if nd.value == anyChar && !nd.escaped && !inClass {
		if c.dotAll {
			return charSet{}.not()
		}
		return charsWhere(func(b byte) bool { return b != token.CharNewline })
	}
	var s charSet
	r, ok := c.character(nd, inClass)
	c.failed = c.failed || !ok
	if r < asciiChars {
		s.add(byte(r))
	}
	return c.folded(s)
}

func (c *compiler) typeSet(escape string) charSet {
	switch escape[1] {
	case typeDigit:
		return charsWhere(token.IsDigit)
	case typeNotDigit:
		return charsWhere(token.IsDigit).not()
	case typeWord:
		return charsWhere(isWord)
	case typeNotWord:
		return charsWhere(isWord).not()
	case typeSpace:
		return charsWhere(isSpace)
	case typeNotSpace:
		return charsWhere(isSpace).not()
	case typeHorizontal:
		return charsWhere(isBlank)
	case typeNotHorizontal:
		return charsWhere(isBlank).not()
	case typeVertical:
		return charsWhere(isVertical)
	case typeNotVertical:
		return charsWhere(isVertical).not()
	case typeNotNewline:
		return charsWhere(func(b byte) bool { return b != token.CharNewline })
	case escapeProperty, escapeNotProperty:
		return c.propertySet(escape)
	}
	c.failed = true
	return charSet{}
}

func (c *compiler) propertySet(escape string) charSet {
	name, inverted := strings.CutPrefix(strings.Trim(escape[2:], bracesText), caretText)
	table, ok := unicode.Categories[name]
	if !ok {
		table, ok = unicode.Scripts[name]
	}
	if !ok {
		c.failed = true
		return charSet{}
	}
	s := charsWhere(func(b byte) bool { return unicode.Is(table, rune(b)) })
	if inverted != (escape[1] == escapeNotProperty) {
		return s.not()
	}
	return s
}

// character gives the code point that a literal or an escape stands for.
func (c *compiler) character(nd node, inClass bool) (rune, bool) {
	switch {
	case nd.token == tokenLiteral && nd.escaped && inClass && nd.value == string(rune(anchorBoundary)):
		return charBackspace, true
	case nd.token == tokenLiteral && nd.escaped && len(nd.value) == 1 && strings.Contains(escapedDigits, nd.value):
		return 0, false
	case nd.token == tokenLiteral && len(nd.value) == 1:
		return rune(nd.value[0]), true
	case nd.token == tokenLiteral:
		r, _ := utf8.DecodeRuneInString(nd.value)
		return r, true
	case nd.token != tokenCharacter || len(nd.value) < 2:
		return 0, false
	}
	switch digits := strings.Trim(nd.value[2:], bracesText); nd.value[1] {
	case escapeAlarm:
		return charAlarm, true
	case escapeEscape:
		return token.CharEscape, true
	case escapeForm:
		return token.CharFormFeed, true
	case escapeNewLine:
		return token.CharNewline, true
	case escapeReturn:
		return token.CharCarriageReturn, true
	case escapeTab:
		return token.CharTab, true
	case escapeControl:
		if digits == token.TextNone {
			return 0, false
		}
		return rune(token.UpperASCII(digits[0]) ^ controlBit), true
	case escapeHex:
		return codePoint(digits, hexBase)
	case escapeOctal:
		return codePoint(digits, octalBase)
	case token.CharDigitZero:
		return codePoint(digits, octalBase)
	}
	return 0, false
}

func codePoint(digits string, base int) (rune, bool) {
	if digits == token.TextNone {
		return 0, true
	}
	n, err := strconv.ParseInt(digits, base, slotBits)
	return rune(n), err == nil
}
