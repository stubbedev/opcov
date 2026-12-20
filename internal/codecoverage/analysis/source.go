package analysis

import (
	"sort"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

const (
	newline        = string(rune(token.CharNewline))
	carriageReturn = string(rune(token.CharCarriageReturn))
	phpTrimmed     = " \t\n\r\x00\x0B"
)

type source struct {
	text   string
	tokens []lexer.Token
	lines  ast.Lines
}

func newSource(text string, version token.Version) source {
	return source{text: text, tokens: lexer.Lex(text, version), lines: ast.NewLines(text)}
}

func (s source) sentinel() int { return len(s.tokens) }

func (s source) kind(t int) token.Kind { return s.tokens[t].Kind }

func (s source) tokenText(t int) string { return s.tokens[t].Text(s.text) }

func (s source) tokenAt(offset uint32) int {
	return sort.Search(len(s.tokens), func(i int) bool { return s.tokens[i].End > offset })
}

func (s source) firstToken(span ast.Span) int { return s.tokenAt(span.Start) }

func (s source) lastToken(span ast.Span) int { return s.tokenAt(span.End - 1) }

func (s source) lineAt(offset uint32) int {
	line, _ := s.lines.Position(offset)
	return line + 1
}

func (s source) tokenLine(t int) int { return s.lineAt(s.tokens[t].Start) }

func (s source) tokenEndLine(t int) int {
	return s.tokenLine(t) + strings.Count(s.tokenText(t), newline)
}

func (s source) startLine(span ast.Span) int { return s.lineAt(span.Start) }

func (s source) endLine(span ast.Span) int { return s.lineAfter(s.lastToken(span)) }

func (s source) lineAfter(t int) int {
	if t+1 < len(s.tokens) {
		return s.tokenLine(t + 1)
	}
	return s.tokenEndLine(t)
}

func (s source) dropped(t int) bool {
	switch s.kind(t) {
	case token.Whitespace, token.OpenTag, token.Comment, token.DocComment, token.BadCharacter:
		return true
	}
	return false
}

func (s source) nextSignificant(t int) int {
	for t < len(s.tokens) && s.dropped(t) {
		t++
	}
	return t
}

func (s source) previousSignificant(t int) int {
	for t--; t >= 0 && s.dropped(t); t-- {
	}
	return t
}

func (s source) commentBefore(t int) (int, bool) {
	for t--; t >= 0 && s.dropped(t); t-- {
		if isComment(s.kind(t)) {
			return t, true
		}
	}
	return 0, false
}

func isComment(k token.Kind) bool { return k == token.Comment || k == token.DocComment }
