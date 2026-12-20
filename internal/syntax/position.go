package syntax

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/ast"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	positionFormat     = "%s:%d"
	spanFormat         = "%s-%s"
	blockCommentOpen   = "/*"
	blockCommentClose  = "*/"
	lineCommentOpen    = "//"
	hashCommentOpen    = "#"
	attributeOpen      = "#["
	closeTag           = "?>"
	newline            = '\n'
	carriageReturn     = '\r'
	space              = ' '
	tab                = '\t'
	blockCommentMarker = len(blockCommentOpen)
)

type Column uint32

type Position struct {
	Line   cfg.Line
	Column Column
}

func (p Position) String() string {
	return fmt.Sprintf(positionFormat, p.Line, p.Column)
}

func comparePositions(a, b Position) int {
	if order := cfg.CompareLines(a.Line, b.Line); order != 0 {
		return order
	}
	return cmp.Compare(a.Column, b.Column)
}

type Span struct {
	Start Position
	End   Position
}

func (s Span) String() string {
	return fmt.Sprintf(spanFormat, s.Start, s.End)
}

func (s Span) ContainsLine(line cfg.Line) bool {
	return cfg.CompareLines(s.Start.Line, line) <= 0 && cfg.CompareLines(line, s.End.Line) <= 0
}

func (s Span) EncodeJSON(e *strictjson.Encoder) {
	e.BeginArray()
	e.Uint(uint64(s.Start.Line.Get()))
	e.Uint(uint64(s.Start.Column))
	e.Uint(uint64(s.End.Line.Get()))
	e.Uint(uint64(s.End.Column))
	e.EndArray()
}

func compareSpans(a, b Span) int {
	if order := comparePositions(a.Start, b.Start); order != 0 {
		return order
	}
	return comparePositions(a.End, b.End)
}

func joinSpans(first, last Span) Span {
	return Span{Start: first.Start, End: last.End}
}

type lineRange struct {
	first cfg.Line
	last  cfg.Line
}

func (r lineRange) contains(line cfg.Line) bool {
	return cfg.CompareLines(r.first, line) <= 0 && cfg.CompareLines(line, r.last) <= 0
}

type lineIndex struct {
	lines ast.Lines
}

func (index lineIndex) line(offset uint32) cfg.Line {
	return index.position(offset).Line
}

func (index lineIndex) position(offset uint32) Position {
	line, column := index.lines.Position(offset)
	number, _ := cfg.NewLine(uint32(line) + 1)
	return Position{Line: number, Column: Column(column + 1)}
}

func (index lineIndex) span(span ast.Span) Span {
	return Span{Start: index.position(span.Start), End: index.position(span.End)}
}

func (index lineIndex) lineSpan(span ast.Span) cfg.LineSpan {
	lines, _ := cfg.NewLineSpan(index.line(span.Start), index.line(span.End))
	return lines
}

func (index lineIndex) lineRange(span ast.Span) lineRange {
	last := span.Start
	if span.End > span.Start {
		last = span.End - 1
	}
	return lineRange{first: index.line(span.Start), last: index.line(last)}
}

var closeTagNewlines = [...]string{"\r\n", "\n", "\r"}

func withoutCloseTagNewline(src string, span ast.Span) ast.Span {
	text := src[span.Start:span.End]
	for _, newline := range closeTagNewlines {
		if strings.HasSuffix(text, closeTag+newline) {
			span.End -= uint32(len(newline))
			return span
		}
	}
	return span
}

func between(first, last ast.Span) ast.Span {
	return ast.Span{Start: first.Start, End: last.End}
}

func whitespaceLength(rest string) int {
	for length := range len(rest) {
		switch rest[length] {
		case space, tab, newline, carriageReturn:
		default:
			return length
		}
	}
	return len(rest)
}

func lineCommentLength(rest string) int {
	end := len(rest)
	if found := strings.IndexByte(rest, newline); found >= 0 {
		end = found
	}
	if found := strings.Index(rest[:end], closeTag); found >= 0 {
		return found
	}
	return end
}

func commentLength(rest string) int {
	if strings.HasPrefix(rest, blockCommentOpen) {
		if found := strings.Index(rest[blockCommentMarker:], blockCommentClose); found >= 0 {
			return found + blockCommentMarker + len(blockCommentClose)
		}
		return len(rest)
	}
	if strings.HasPrefix(rest, lineCommentOpen) || (strings.HasPrefix(rest, hashCommentOpen) && !strings.HasPrefix(rest, attributeOpen)) {
		return lineCommentLength(rest)
	}
	return 0
}

func nextToken(src string, from uint32) uint32 {
	offset := int(from)
	for {
		rest := src[offset:]
		skipped := whitespaceLength(rest)
		if skipped == 0 {
			skipped = commentLength(rest)
		}
		if skipped == 0 {
			return uint32(offset)
		}
		offset += skipped
	}
}
