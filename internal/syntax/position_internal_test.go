package syntax

import (
	"testing"

	"github.com/stubbedev/phpkit/ast"
)

const errPositionAt = "%q at %d: %d:%d, want %d:%d"

func TestPositionsBreakLinesOnLFCRLFAndLoneCRAndCountBytes(t *testing.T) {
	for _, current := range []struct {
		src    string
		offset uint32
		line   uint32
		column Column
	}{
		{"a\nb\r\nc\rd", 0, 1, 1},
		{"a\nb\r\nc\rd", 2, 2, 1},
		{"a\nb\r\nc\rd", 3, 2, 2},
		{"a\nb\r\nc\rd", 5, 3, 1},
		{"a\nb\r\nc\rd", 7, 4, 1},
		{"a\nb\r\nc\rd", 8, 4, 2},
		{"é = 1;", 3, 1, 4},
	} {
		position := lineIndex{lines: ast.NewLines(current.src)}.position(current.offset)
		if position.Line.Get() != current.line || position.Column != current.column {
			t.Errorf(errPositionAt, current.src, current.offset, position.Line.Get(), position.Column, current.line, current.column)
		}
	}
}

const errNextToken = "%q from %d: %d, want %d"

func TestNextTokenSkipsWhitespaceAndComments(t *testing.T) {
	for _, current := range []struct {
		src      string
		from     uint32
		expected uint32
	}{
		{"$x /* a\n */ // b\n # c\n  ;", 2, 24},
		{"$x #[A]", 2, 3},
		{"$x // c ?>", 2, 8},
		{"$x  ", 2, 4},
	} {
		if found := nextToken(current.src, current.from); found != current.expected {
			t.Errorf(errNextToken, current.src, current.from, found, current.expected)
		}
	}
}
