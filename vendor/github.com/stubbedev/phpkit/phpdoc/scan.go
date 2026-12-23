package phpdoc

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

type tokKind uint8

const (
	tokEnd tokKind = iota
	tokIdent
	tokVariable
	tokInt
	tokFloat
	tokString
	tokPipe
	tokAmp
	tokQuestion
	tokLess
	tokGreater
	tokComma
	tokColon
	tokDoubleColon
	tokLeftParen
	tokRightParen
	tokLeftBracket
	tokRightBracket
	tokLeftBrace
	tokRightBrace
	tokEquals
	tokStar
	tokEllipsis
	tokBang
	tokArrow
	tokDoubleArrow
	tokOther
)

var punctuators = [...]struct {
	char byte
	kind tokKind
}{
	{token.CharVerticalBar, tokPipe},
	{token.CharAmpersand, tokAmp},
	{token.CharQuestion, tokQuestion},
	{token.CharLessThan, tokLess},
	{token.CharGreaterThan, tokGreater},
	{token.CharComma, tokComma},
	{token.CharColon, tokColon},
	{token.CharLeftParen, tokLeftParen},
	{token.CharRightParen, tokRightParen},
	{token.CharLeftBracket, tokLeftBracket},
	{token.CharRightBracket, tokRightBracket},
	{token.CharLeftBrace, tokLeftBrace},
	{token.CharRightBrace, tokRightBrace},
	{token.CharEquals, tokEquals},
	{token.CharAsterisk, tokStar},
	{token.CharBang, tokBang},
}

var punctuation = func() (table [256]tokKind) {
	for _, p := range punctuators {
		table[p.char] = p.kind
	}
	return table
}()

var tokTexts = func() (texts [tokOther + 1]string) {
	for _, p := range punctuators {
		texts[p.kind] = string(rune(p.char))
	}
	texts[tokDoubleColon], texts[tokEllipsis] = token.TextDoubleColon, token.TextEllipsis
	texts[tokArrow], texts[tokDoubleArrow] = token.TextObjectOperator, token.TextDoubleArrow
	return texts
}()

type tok struct {
	kind  tokKind
	span  ast.Span
	space bool
	line  bool
}

func isIdentStart(c byte) bool {
	return token.IsLetterASCII(c) || c == token.CharUnderscore || c == token.CharBackslash || c >= utf8Start
}

func isIdentPart(c byte) bool { return isIdentStart(c) || token.IsDigit(c) }

func isHorizontalSpace(c byte) bool { return c == token.CharSpace || c == token.CharTab }

func isSpace(c byte) bool {
	return isHorizontalSpace(c) || c == token.CharNewline || c == token.CharCarriageReturn
}

type scanner struct {
	src string
	at  int
	end int
}

func (s *scanner) skipSpace() (space, line bool) {
	start, lineStart := s.at, false
	for s.at < s.end {
		c := s.src[s.at]
		switch {
		case token.IsLineBreak(c):
			lineStart, line = true, true
		case isSpace(c):
		case c == token.CharAsterisk && lineStart:
			lineStart = false
		case c == token.CharSlash && s.peekByte(1) == token.CharSlash && s.at > 0 && isSpace(s.src[s.at-1]):
			rest := s.src[s.at:s.end]
			if brk, _ := token.LineBreak(rest); brk >= 0 {
				rest = rest[:brk]
			}
			s.at += len(rest) - 1
		default:
			return s.at > start, line
		}
		s.at++
	}
	return s.at > start, line
}

func (s *scanner) next() tok {
	space, line := s.skipSpace()
	start := s.at
	if s.at >= s.end {
		return tok{kind: tokEnd, span: s.span(start), space: space, line: line}
	}
	kind := s.scan()
	return tok{kind: kind, span: s.span(start), space: space, line: line}
}

func (s *scanner) span(start int) ast.Span { return ast.Span{Start: uint32(start), End: uint32(s.at)} }

func (s *scanner) peekByte(offset int) byte {
	if s.at+offset >= s.end {
		return 0
	}
	return s.src[s.at+offset]
}

func (s *scanner) scan() tokKind {
	c := s.src[s.at]
	switch {
	case isIdentStart(c):
		s.ident()
		return tokIdent
	case c == token.CharDollar && isIdentStart(s.peekByte(1)) && s.peekByte(1) != token.CharBackslash:
		s.at++
		s.ident()
		return tokVariable
	case token.IsDigit(c), (c == token.CharMinus || c == token.CharPlus || c == token.CharDot) && token.IsDigit(s.peekByte(1)):
		return s.number()
	case c == token.CharSingleQuote || c == token.CharDoubleQuote:
		s.quoted(c)
		return tokString
	case c == token.CharDot && s.peekByte(1) == token.CharDot && s.peekByte(2) == token.CharDot:
		s.at += len(token.TextEllipsis)
		return tokEllipsis
	case c == token.CharColon && s.peekByte(1) == token.CharColon:
		s.at += len(token.TextDoubleColon)
		return tokDoubleColon
	case c == token.CharMinus && s.peekByte(1) == token.CharGreaterThan:
		s.at += len(token.TextObjectOperator)
		return tokArrow
	case c == token.CharEquals && s.peekByte(1) == token.CharGreaterThan:
		s.at += len(token.TextDoubleArrow)
		return tokDoubleArrow
	}
	s.at++
	if k := punctuation[c]; k != tokEnd {
		return k
	}
	return tokOther
}

func (s *scanner) ident() {
	for s.at < s.end {
		c := s.src[s.at]
		if c == token.CharMinus && isIdentPart(s.peekByte(1)) && s.peekByte(1) != token.CharBackslash {
			s.at++
			continue
		}
		if !isIdentPart(c) {
			return
		}
		s.at++
	}
}

func (s *scanner) number() tokKind {
	if c := s.src[s.at]; c == token.CharMinus || c == token.CharPlus {
		s.at++
	}
	kind, decimal := tokInt, true
	for s.at < s.end {
		c := s.src[s.at]
		switch {
		case token.IsDigit(c) || c == token.CharUnderscore:
		case decimal && token.LowerASCII(c) == token.CharLowerE && s.exponentFollows():
			kind = tokFloat
			if !token.IsDigit(s.peekByte(1)) {
				s.at++
			}
		case isIdentPart(c) && c != token.CharBackslash:
			decimal = false
		case c == token.CharDot && token.IsDigit(s.peekByte(1)):
			kind = tokFloat
		default:
			return kind
		}
		s.at++
	}
	return kind
}

func (s *scanner) exponentFollows() bool {
	switch c := s.peekByte(1); c {
	case token.CharMinus, token.CharPlus:
		return token.IsDigit(s.peekByte(2))
	default:
		return token.IsDigit(c)
	}
}

func (s *scanner) quoted(quote byte) {
	s.at++
	for s.at < s.end {
		c := s.src[s.at]
		s.at++
		switch c {
		case token.CharBackslash:
			s.at = min(s.at+1, s.end)
		case quote:
			return
		}
	}
}
