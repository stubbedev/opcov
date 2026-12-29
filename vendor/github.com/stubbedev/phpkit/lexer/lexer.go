package lexer

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/token"
)

// Mode tells whether the source starts outside of PHP code, as a file does, or within it.
type Mode uint8

const (
	ModeFile Mode = iota
	ModeCode
)

// Token is a token and its place in the source.
type Token struct {
	Kind  token.Kind
	Start uint32
	End   uint32
}

// Text gives what src has at the token.
func (t Token) Text(src string) string {
	return src[t.Start:t.End]
}

const (
	haltCompilerTokens = 3
	maxNesting         = 256
)

type lexer struct {
	src            string
	tokens         []Token
	marks          []Checkpoint
	resume         *resumption
	pos            int
	grownAt        int
	grownLen       int
	fastUntil      int
	haltLeft       int
	nesting        int
	version        token.Version
	afterArrow     bool
	halted         bool
	dropWhitespace bool
	marking        bool
}

type scratch struct{ tokens []Token }

var scratches = sync.Pool{New: func() any { return &scratch{} }}

// Lex splits a file into tokens, with white space and comments.
func Lex(src string, version token.Version) []Token { return exactly(AppendLex, src, version) }

// LexCode splits PHP without an opening tag into tokens.
func LexCode(src string, version token.Version) []Token {
	return exactly(AppendLexCode, src, version)
}

func exactly(lex func(dst []Token, src string, version token.Version) []Token, src string, version token.Version) []Token {
	s := scratches.Get().(*scratch)
	defer scratches.Put(s)
	s.tokens = lex(s.tokens[:0], src, version)
	return slices.Clone(s.tokens)
}

const bytesPerToken = 5

func expectedTokens(src string) int { return len(src)/bytesPerToken + 1 }

func (l *lexer) run() []Token {
	for l.pos < len(l.src) {
		l.html()
		l.scripting(false)
	}
	return l.tokens
}

func (l *lexer) emit(kind token.Kind, end int) {
	if len(l.tokens) >= l.fastUntil {
		l.emitSlow(kind, end)
		return
	}
	l.push(kind, end)
}

func (l *lexer) push(kind token.Kind, end int) {
	n := len(l.tokens)
	l.tokens = l.tokens[:n+1]
	t := &l.tokens[n]
	t.Kind, t.Start, t.End = kind, uint32(l.pos), uint32(end)
	l.pos = end
}

func (l *lexer) emitSlow(kind token.Kind, end int) {
	if l.halted {
		return
	}
	if len(l.tokens) == cap(l.tokens) {
		l.grow()
	}
	l.push(kind, end)
	if l.haltLeft == 0 || kind.IsTrivia() || kind == token.OpenTag {
		return
	}
	l.haltLeft--
	if l.haltLeft > 0 {
		return
	}
	if end < len(l.src) {
		l.tokens = append(l.tokens, Token{Kind: token.InlineHTML, Start: uint32(end), End: uint32(len(l.src))})
	}
	l.pos, l.halted = len(l.src), true
}

func (l *lexer) updateFastPath() {
	l.fastUntil = cap(l.tokens)
	if l.halted || l.haltLeft != 0 {
		l.fastUntil = 0
	}
}

const minTokenGrowth = 8

func (l *lexer) grow() {
	n := len(l.tokens)
	expected := (len(l.src) - l.pos) * (n - l.grownLen) / max(l.pos-l.grownAt, 1)
	grown := make([]Token, n, n+max(min(expected+expected/8, n), n/4, minTokenGrowth))
	copy(grown, l.tokens)
	l.tokens, l.grownAt, l.grownLen = grown, l.pos, n
	l.updateFastPath()
}

func (l *lexer) html() {
	src := l.src
	for i := l.pos; i < len(src); {
		j := strings.Index(src[i:], token.TextShortOpenTag)
		if j < 0 {
			break
		}
		at := i + j
		if kind, n := openTag(src[at:]); n > 0 {
			if at > l.pos {
				l.emit(token.InlineHTML, at)
			}
			l.emit(kind, at+n)
			return
		}
		i = at + len(token.TextShortOpenTag)
	}
	if l.pos < len(src) {
		l.emit(token.InlineHTML, len(src))
	}
}

func openTag(s string) (token.Kind, int) {
	if strings.HasPrefix(s, token.TextOpenTagWithEcho) {
		return token.OpenTagWithEcho, len(token.TextOpenTagWithEcho)
	}
	if !token.HasPrefixFold(s, token.TextOpenTag) {
		return token.Invalid, 0
	}
	n := len(token.TextOpenTag)
	if len(s) == n {
		return token.OpenTag, n
	}
	switch s[n] {
	case token.CharSpace, token.CharTab, token.CharNewline:
		return token.OpenTag, n + 1
	case token.CharCarriageReturn:
		end, _ := newlineEnd(s, n)
		return token.OpenTag, end
	}
	return token.Invalid, 0
}

func (l *lexer) scripting(insideBraces bool) {
	depth := 0
	for l.pos < len(l.src) {
		src, start := l.src, l.pos
		c := src[start]
		if isWhitespace(c) {
			end := whitespaceEnd(src, start+1)
			if l.dropWhitespace {
				l.pos = end
			} else {
				l.emit(token.Whitespace, end)
			}
			continue
		}
		arrow := l.afterArrow
		l.afterArrow = false
		commentKeepsArrow := arrow && l.version >= token.PHP82
		if isLabelStart(c) {
			if arrow {
				l.emit(token.Identifier, labelEnd(src, start+1))
			} else {
				l.word()
			}
			continue
		}
		if isDigit(c) {
			l.number()
			continue
		}
		switch c {
		case token.CharQuestion:
			if strings.HasPrefix(src[start:], token.TextCloseTag) {
				l.emit(token.CloseTag, closeTagEnd(src, start+len(token.TextCloseTag)))
				if !insideBraces {
					return
				}
				l.html()
				continue
			}
		case token.CharDollar:
			if start+1 < len(src) && isLabelStart(src[start+1]) {
				l.emit(token.Variable, labelEnd(src, start+2))
				continue
			}
		case token.CharBackslash:
			if start+1 < len(src) && isLabelStart(src[start+1]) && token.NameFullyQualified.In(l.version) {
				l.emit(token.NameFullyQualified, qualifiedEnd(src, labelEnd(src, start+2)))
				continue
			}
		case token.CharDot:
			if start+1 < len(src) && isDigit(src[start+1]) {
				l.number()
				continue
			}
		case token.CharSingleQuote:
			l.singleQuoted(start + 1)
			continue
		case token.CharDoubleQuote:
			l.doubleQuoted(start + 1)
			continue
		case token.CharBacktick:
			l.emit(token.Backtick, start+1)
			l.interpolated(token.CharBacktick, 0, token.TextNone)
			if l.pos < len(l.src) {
				l.emit(token.Backtick, l.pos+1)
			}
			continue
		case token.CharHash:
			if !commentKeepsArrow && strings.HasPrefix(src[start:], token.TextAttribute) && token.Attribute.In(l.version) {
				l.emit(token.Attribute, start+len(token.TextAttribute))
				continue
			}
			l.emit(token.Comment, l.lineCommentEnd(start))
			l.afterArrow = commentKeepsArrow
			continue
		case token.CharSlash:
			if strings.HasPrefix(src[start:], token.TextLineComment) {
				l.emit(token.Comment, l.lineCommentEnd(start))
				l.afterArrow = commentKeepsArrow
				continue
			}
			if strings.HasPrefix(src[start:], token.TextBlockCommentStart) {
				l.blockComment()
				l.afterArrow = commentKeepsArrow
				continue
			}
		case token.CharLeftParen:
			if l.cast() {
				continue
			}
		case token.CharLessThan:
			if strings.HasPrefix(src[start:], token.TextHeredocStart) && l.heredoc() {
				continue
			}
			if strings.HasPrefix(src[start:], token.TextIsNotEqualAlternative) {
				l.emit(token.IsNotEqual, start+len(token.TextIsNotEqualAlternative))
				continue
			}
		case token.CharAmpersand:
			if !strings.HasPrefix(src[start:], token.TextBooleanAnd) && !strings.HasPrefix(src[start:], token.TextAndEqual) {
				l.emit(l.ampersand(), start+1)
				continue
			}
		case token.CharLeftBrace:
			depth++
			l.emit(token.LeftBrace, start+1)
			if l.marking && !insideBraces && l.rejoined() {
				return
			}
			continue
		case token.CharRightBrace:
			l.emit(token.RightBrace, start+1)
			if insideBraces && depth == 0 {
				return
			}
			depth--
			if l.marking && !insideBraces && l.rejoined() {
				return
			}
			continue
		}
		kind, n := token.Punctuator(src[start:], l.version)
		if n == 0 {
			kind, n = token.BadCharacter, 1
		}
		l.emit(kind, start+n)
		l.afterArrow = kind == token.ObjectOperator || kind == token.NullsafeObjectOperator
		if kind == token.Semicolon && l.marking && !insideBraces && l.rejoined() {
			return
		}
	}
}

func (l *lexer) word() {
	src, start := l.src, l.pos
	end := labelEnd(src, start+1)
	if end-start == 1 && token.LowerASCII(src[start]) == binaryStringPrefix && end < len(src) {
		switch {
		case src[end] == token.CharSingleQuote:
			l.singleQuoted(end + 1)
			return
		case src[end] == token.CharDoubleQuote:
			l.doubleQuoted(end + 1)
			return
		case strings.HasPrefix(src[end:], token.TextHeredocStart):
			l.pos = end
			first := len(l.tokens)
			if l.heredoc() {
				l.tokens[first].Start = uint32(start)
				return
			}
			l.pos = start
		}
	}
	if end < len(src) && src[end] == token.CharBackslash && end+1 < len(src) && isLabelStart(src[end+1]) && token.NameQualified.In(l.version) {
		kind := token.NameQualified
		if token.EqualFoldASCII(src[start:end], token.Namespace.Text()) {
			kind = token.NameRelative
		}
		l.emit(kind, qualifiedEnd(src, end))
		return
	}
	kind := keyword(src[start:end])
	if !kind.In(l.version) {
		kind = token.Identifier
	}
	switch kind {
	case token.Enum:
		kind = l.enumKind(end)
	case token.Yield:
		if fromEnd, ok := l.yieldFrom(end); ok {
			l.emit(token.YieldFrom, fromEnd)
			return
		}
	case token.Private, token.Protected, token.Public:
		if len(src)-end >= 5 {
			if set, ok := token.ModifierSet(strings.ToLower(src[start : end+5])); ok && set.In(l.version) {
				l.emit(set, end+5)
				return
			}
		}
	case token.HaltCompiler:
		if l.haltLeft == 0 {
			l.emit(kind, end)
			l.haltLeft = haltCompilerTokens
			l.updateFastPath()
			return
		}
	case token.Readonly:
		if next := l.wordGap(end); l.version == token.PHP81 && next < len(src) && src[next] == token.CharLeftParen {
			kind = token.Identifier
		}
	}
	l.emit(kind, end)
}

func keyword(label string) token.Kind {
	if kind, ok := token.Keyword(label); ok {
		return kind
	}
	if len(label) == len(token.TextEnum) && token.EqualFoldASCII(label, token.TextEnum) {
		return token.Enum
	}
	return token.Identifier
}

func (l *lexer) wordGap(i int) int {
	if l.version < token.PHP83 {
		for i < len(l.src) && isWhitespace(l.src[i]) {
			i++
		}
		return i
	}
	return skipTrivia(l.src, i)
}

func (l *lexer) enumKind(end int) token.Kind {
	next := l.wordGap(end)
	if next == end || next >= len(l.src) || !isLabelStart(l.src[next]) {
		return token.Identifier
	}
	if token.HasPrefixFold(l.src[next:], token.Extends.Text()) || token.HasPrefixFold(l.src[next:], token.Implements.Text()) {
		return token.Identifier
	}
	return token.Enum
}

func (l *lexer) yieldFrom(end int) (int, bool) {
	next := l.wordGap(end)
	if next == end || !token.HasPrefixFold(l.src[next:], token.TextFrom) {
		return 0, false
	}
	end = next + len(token.TextFrom)
	if end < len(l.src) && IsLabelChar(l.src[end]) {
		return 0, false
	}
	return end, true
}

func (l *lexer) ampersand() token.Kind {
	if !token.AmpersandFollowedByVarOrVararg.In(l.version) {
		return token.Ampersand
	}
	next := l.wordGap(l.pos + 1)
	if next < len(l.src) && (l.src[next] == token.CharDollar || strings.HasPrefix(l.src[next:], token.TextEllipsis)) {
		return token.AmpersandFollowedByVarOrVararg
	}
	return token.AmpersandNotFollowedByVarOrVararg
}

func (l *lexer) number() {
	src, start := l.src, l.pos
	if digit, base := l.radixPrefix(start); base != 0 {
		end := digitsEnd(src, start+2, digit)
		l.emit(integerKind(src[start+2:end], base), end)
		return
	}
	end := digitsEnd(src, start, isDigit)
	float := false
	if end < len(src) && src[end] == token.CharDot {
		float = true
		end = digitsEnd(src, end+1, isDigit)
	}
	if end < len(src) && token.LowerASCII(src[end]) == exponentMarker {
		exp := end + 1
		if exp < len(src) && (src[exp] == token.CharPlus || src[exp] == token.CharMinus) {
			exp++
		}
		if exp < len(src) && isDigit(src[exp]) {
			float = true
			end = digitsEnd(src, exp, isDigit)
		}
	}
	if float {
		l.emit(token.FloatLiteral, end)
		return
	}
	text := src[start:end]
	if len(text) > 1 && text[0] == token.CharDigitZero {
		l.emit(integerKind(text[1:], baseOctal), end)
		return
	}
	l.emit(integerKind(text, baseDecimal), end)
}

func (l *lexer) radixPrefix(i int) (func(byte) bool, int) {
	src := l.src
	if len(src)-i <= 2 || src[i] != token.CharDigitZero {
		return nil, 0
	}
	var digit func(byte) bool
	base := 0
	switch token.LowerASCII(src[i+1]) {
	case prefixHex:
		digit, base = isHexDigit, baseHex
	case prefixBinary:
		digit, base = isBinaryDigit, baseBinary
	case prefixOctal:
		if l.version >= token.PHP81 {
			digit, base = isOctalDigit, baseOctal
		}
	}
	if base == 0 || !digit(src[i+2]) {
		return nil, 0
	}
	return digit, base
}

func integerKind(digits string, base int) token.Kind {
	if strings.IndexByte(digits, token.CharUnderscore) >= 0 {
		digits = strings.ReplaceAll(digits, string(token.CharUnderscore), token.TextNone)
	}
	if _, err := strconv.ParseInt(digits, base, 64); errors.Is(err, strconv.ErrRange) {
		return token.FloatLiteral
	}
	return token.IntegerLiteral
}

func digitsEnd(src string, i int, digit func(byte) bool) int {
	start := i
	for i < len(src) {
		if digit(src[i]) {
			i++
			continue
		}
		if src[i] == token.CharUnderscore && i > start && i+1 < len(src) && digit(src[i+1]) {
			i += 2
			continue
		}
		break
	}
	return i
}

func (l *lexer) singleQuoted(i int) {
	src := l.src
	for i < len(src) {
		switch src[i] {
		case token.CharBackslash:
			i += 2
		case token.CharSingleQuote:
			l.emit(token.ConstantString, i+1)
			return
		default:
			i++
		}
	}
	l.emit(token.EncapsedAndWhitespace, len(src))
}

func (l *lexer) doubleQuoted(i int) {
	src := l.src
	for j := i; j < len(src); j++ {
		switch src[j] {
		case token.CharBackslash:
			j++
		case token.CharDoubleQuote:
			l.emit(token.ConstantString, j+1)
			return
		case token.CharDollar, token.CharLeftBrace:
			if startsInterpolation(src, j) {
				l.interpolatedString(i)
				return
			}
		}
	}
	l.emit(token.DoubleQuote, i)
	if l.pos < len(src) {
		l.emit(token.EncapsedAndWhitespace, len(src))
	}
}

func (l *lexer) interpolatedString(bodyStart int) {
	l.emit(token.DoubleQuote, bodyStart)
	l.interpolated(token.CharDoubleQuote, 0, token.TextNone)
	if l.pos < len(l.src) {
		l.emit(token.DoubleQuote, l.pos+1)
	}
}

func (l *lexer) interpolated(terminator byte, bodyStart int, label string) {
	src := l.src
	i := l.pos
	for i < len(src) {
		if label != token.TextNone && (i == bodyStart || src[i-1] == token.CharNewline || src[i-1] == token.CharCarriageReturn) {
			if end, ok := closingLabel(src, i, label); ok {
				l.text(i)
				l.emit(token.EndHeredoc, end)
				return
			}
		}
		c := src[i]
		switch {
		case c == token.CharBackslash:
			i += 2
			continue
		case terminator != 0 && c == terminator:
			l.text(i)
			return
		case c == token.CharDollar && i+1 < len(src) && isLabelStart(src[i+1]):
			l.text(i)
			l.variableInString()
			i = l.pos
			continue
		case c == token.CharDollar && i+1 < len(src) && src[i+1] == token.CharLeftBrace:
			l.text(i)
			l.emit(token.DollarOpenCurlyBraces, i+2)
			if end := labelEndAt(src, l.pos); end > l.pos && end < len(src) && (src[end] == token.CharLeftBracket || src[end] == token.CharRightBrace) {
				l.emit(token.StringVarname, end)
			}
			l.embeddedCode()
			i = l.pos
			continue
		case c == token.CharLeftBrace && i+1 < len(src) && src[i+1] == token.CharDollar:
			l.text(i)
			l.emit(token.CurlyOpen, i+1)
			l.embeddedCode()
			i = l.pos
			continue
		}
		i++
	}
	l.text(min(i, len(src)))
}

func (l *lexer) embeddedCode() {
	if l.nesting == maxNesting {
		if l.pos < len(l.src) {
			l.emit(token.BadCharacter, len(l.src))
		}
		return
	}
	l.nesting++
	l.scripting(true)
	l.nesting--
}

func (l *lexer) text(end int) {
	if end > l.pos {
		l.emit(token.EncapsedAndWhitespace, end)
	}
}

func (l *lexer) variableInString() {
	src := l.src
	l.emit(token.Variable, labelEnd(src, l.pos+2))
	i := l.pos
	switch {
	case i < len(src) && src[i] == token.CharLeftBracket:
		l.emit(token.LeftBracket, i+1)
		l.offsetInString()
	case strings.HasPrefix(src[i:], token.TextObjectOperator) && isLabelStart(at(src, i+len(token.TextObjectOperator))):
		l.emit(token.ObjectOperator, i+len(token.TextObjectOperator))
		l.emit(token.Identifier, labelEnd(src, l.pos+1))
	case strings.HasPrefix(src[i:], token.TextNullsafeObjectOperator) && isLabelStart(at(src, i+len(token.TextNullsafeObjectOperator))) && token.NullsafeObjectOperator.In(l.version):
		l.emit(token.NullsafeObjectOperator, i+len(token.TextNullsafeObjectOperator))
		l.emit(token.Identifier, labelEnd(src, l.pos+1))
	}
}

func (l *lexer) offsetInString() {
	src := l.src
	for l.pos < len(src) {
		i := l.pos
		switch c := src[i]; {
		case c == token.CharRightBracket:
			l.emit(token.RightBracket, i+1)
			return
		case c == token.CharDollar && i+1 < len(src) && isLabelStart(src[i+1]):
			l.emit(token.Variable, labelEnd(src, i+2))
		case isLabelStart(c):
			l.emit(token.Identifier, labelEnd(src, i+1))
		case isDigit(c):
			l.emit(token.NumString, l.offsetNumberEnd(i))
		case c == token.CharMinus || c == token.CharLeftBracket:
			kind, n := token.Punctuator(src[i:i+1], l.version)
			l.emit(kind, i+n)
		default:
			return
		}
	}
}

func (l *lexer) offsetNumberEnd(i int) int {
	if digit, base := l.radixPrefix(i); base != 0 {
		return digitsEnd(l.src, i+2, digit)
	}
	return digitsEnd(l.src, i, isDigit)
}

func (l *lexer) heredoc() bool {
	src := l.src
	i := skipSpaces(src, l.pos+len(token.TextHeredocStart))
	quote := byte(0)
	if i < len(src) && (src[i] == token.CharSingleQuote || src[i] == token.CharDoubleQuote) {
		quote = src[i]
		i++
	}
	if i >= len(src) || !isLabelStart(src[i]) {
		return false
	}
	labelStart := i
	i = labelEnd(src, i+1)
	label := src[labelStart:i]
	if quote != 0 {
		if i >= len(src) || src[i] != quote {
			return false
		}
		i++
	}
	bodyStart, ok := newlineEnd(src, i)
	if !ok {
		return false
	}
	l.emit(token.StartHeredoc, bodyStart)
	if quote == token.CharSingleQuote {
		l.nowdoc(bodyStart, label)
		return true
	}
	l.interpolated(0, bodyStart, label)
	return true
}

func (l *lexer) nowdoc(bodyStart int, label string) {
	src := l.src
	for i := bodyStart; i < len(src); {
		if end, ok := closingLabel(src, i, label); ok {
			l.text(i)
			l.emit(token.EndHeredoc, end)
			return
		}
		nl := strings.IndexAny(src[i:], token.TextCRLF)
		if nl < 0 {
			break
		}
		i, _ = newlineEnd(src, i+nl)
	}
	l.text(len(src))
}

func closingLabel(src string, i int, label string) (int, bool) {
	i = skipSpaces(src, i)
	if !strings.HasPrefix(src[i:], label) {
		return 0, false
	}
	end := i + len(label)
	if end < len(src) && IsLabelChar(src[end]) {
		return 0, false
	}
	return end, true
}

func newlineEnd(src string, i int) (int, bool) {
	switch {
	case strings.HasPrefix(src[i:], token.TextCRLF):
		return i + len(token.TextCRLF), true
	case i < len(src) && (src[i] == token.CharNewline || src[i] == token.CharCarriageReturn):
		return i + 1, true
	}
	return i, false
}

var longestCastName = func() int {
	n := 0
	for name := range castKinds {
		n = max(n, len(name))
	}
	return n
}()

var castKinds = map[string]token.Kind{
	token.TextInt: token.IntCast, token.TextInteger: token.IntCast,
	token.TextBool: token.BoolCast, token.TextBoolean: token.BoolCast,
	token.TextFloat: token.FloatCast, token.TextDouble: token.FloatCast, token.TextRealCast: token.FloatCast,
	token.TextString: token.StringCast, token.TextBinary: token.StringCast,
	token.TextArray: token.ArrayCast, token.TextObject: token.ObjectCast,
	token.TextUnset: token.UnsetCast, token.TextVoid: token.VoidCast,
}

func (l *lexer) cast() bool {
	src := l.src
	i := skipSpaces(src, l.pos+1)
	nameStart := i
	for i < len(src) && isLetter(src[i]) {
		i++
	}
	nameEnd := i
	if nameEnd == nameStart || nameEnd-nameStart > longestCastName {
		return false
	}
	i = skipSpaces(src, i)
	if i >= len(src) || src[i] != token.CharRightParen {
		return false
	}
	kind, ok := castKinds[strings.ToLower(src[nameStart:nameEnd])]
	if !ok || !kind.In(l.version) {
		return false
	}
	l.emit(kind, i+1)
	return true
}

func (l *lexer) blockComment() {
	src, start := l.src, l.pos
	kind := token.Comment
	body := start + len(token.TextBlockCommentStart)
	if at(src, body) == token.CharAsterisk && isWhitespace(at(src, body+1)) {
		kind = token.DocComment
	}
	l.emit(kind, blockCommentEnd(src, body))
}

func (l *lexer) lineCommentEnd(start int) int {
	end := lineCommentEnd(l.src, start)
	if l.version >= token.PHP80 {
		return end
	}
	end, _ = newlineEnd(l.src, end)
	return end
}

func lineCommentEnd(src string, i int) int {
	for ; i < len(src); i++ {
		switch src[i] {
		case token.CharNewline, token.CharCarriageReturn:
			return i
		case token.CharQuestion:
			if strings.HasPrefix(src[i:], token.TextCloseTag) {
				return i
			}
		}
	}
	return i
}

func closeTagEnd(src string, i int) int {
	end, _ := newlineEnd(src, i)
	return end
}

func skipTrivia(src string, i int) int {
	for i < len(src) {
		switch {
		case isWhitespace(src[i]):
			i++
		case src[i] == token.CharHash && !strings.HasPrefix(src[i:], token.TextAttribute) || strings.HasPrefix(src[i:], token.TextLineComment):
			i = lineCommentEnd(src, i)
		case strings.HasPrefix(src[i:], token.TextBlockCommentStart):
			i = blockCommentEnd(src, i+len(token.TextBlockCommentStart))
		default:
			return i
		}
	}
	return i
}

func blockCommentEnd(src string, body int) int {
	for i := body; ; i++ {
		j := strings.IndexByte(src[i:], token.TextBlockCommentEnd[1])
		if j < 0 {
			return len(src)
		}
		i += j
		if i > body && src[i-1] == token.TextBlockCommentEnd[0] {
			return i + 1
		}
	}
}

func at(src string, i int) byte {
	if i >= len(src) {
		return 0
	}
	return src[i]
}

func skipSpaces(src string, i int) int {
	for i < len(src) && (src[i] == token.CharSpace || src[i] == token.CharTab) {
		i++
	}
	return i
}

const (
	spaceRunBytes = 8
	everyByte     = 0x0101010101010101
	spaceRun      = uint64(token.CharSpace) * everyByte
)

func whitespaceEnd(src string, i int) int {
	for i+spaceRunBytes <= len(src) && load64(src, i) == spaceRun {
		i += spaceRunBytes
	}
	for i < len(src) && isWhitespace(src[i]) {
		i++
	}
	return i
}

func load64(s string, i int) uint64 {
	s = s[i : i+spaceRunBytes]
	return uint64(s[0]) | uint64(s[1])<<8 | uint64(s[2])<<16 | uint64(s[3])<<24 |
		uint64(s[4])<<32 | uint64(s[5])<<40 | uint64(s[6])<<48 | uint64(s[7])<<56
}

func labelEnd(src string, i int) int {
	for i < len(src) && IsLabelChar(src[i]) {
		i++
	}
	return i
}

func labelEndAt(src string, i int) int {
	if i >= len(src) || !isLabelStart(src[i]) {
		return i
	}
	return labelEnd(src, i+1)
}

func qualifiedEnd(src string, i int) int {
	for i+1 < len(src) && src[i] == token.CharBackslash && isLabelStart(src[i+1]) {
		i = labelEnd(src, i+2)
	}
	return i
}

type charClass uint8

const (
	classWhitespace charClass = 1 << iota
	classLetter
	classDigit
	classLabelStart
	classLabelChar
)

var charClasses = func() (t [256]charClass) {
	for c := range 256 {
		b := byte(c)
		if b == token.CharSpace || b == token.CharTab || b == token.CharNewline || b == token.CharCarriageReturn {
			t[c] |= classWhitespace
		}
		if token.IsLetterASCII(b) {
			t[c] |= classLetter | classLabelStart | classLabelChar
		}
		if token.IsDigit(b) {
			t[c] |= classDigit | classLabelChar
		}
		if b == token.CharUnderscore || b >= utf8.RuneSelf {
			t[c] |= classLabelStart | classLabelChar
		}
	}
	return t
}()

func isWhitespace(c byte) bool  { return charClasses[c]&classWhitespace != 0 }
func isLetter(c byte) bool      { return charClasses[c]&classLetter != 0 }
func isLabelStart(c byte) bool  { return charClasses[c]&classLabelStart != 0 }
func IsLabelChar(c byte) bool   { return charClasses[c]&classLabelChar != 0 }
func isDigit(c byte) bool       { return charClasses[c]&classDigit != 0 }
func isBinaryDigit(c byte) bool { return c == token.CharDigitZero || c == token.CharDigitOne }
func isOctalDigit(c byte) bool  { return token.CharDigitZero <= c && c <= token.CharDigitSeven }
func isHexDigit(c byte) bool {
	return isDigit(c) || token.CharLowerA <= token.LowerASCII(c) && token.LowerASCII(c) <= token.CharLowerF
}

const (
	binaryStringPrefix = 'b'
	exponentMarker     = token.CharLowerE
	prefixHex          = 'x'
	prefixBinary       = 'b'
	prefixOctal        = 'o'
	baseBinary         = 2
	baseOctal          = 8
	baseDecimal        = 10
	baseHex            = 16
)
