package ast

import (
	"sort"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/token"
)

// Lines finds the line and column of an offset.
type Lines []uint32

// NewLines finds where each line starts, after \n, \r\n or \r. Lines and columns count from
// 0.
func NewLines(src string) Lines {
	starts := make(Lines, 1, len(src)/32+1)
	for at := 0; ; {
		_, next := token.LineBreak(src[at:])
		if next < 0 {
			return starts
		}
		at += next
		starts = append(starts, uint32(at))
	}
}

// Position gives the column in bytes.
func (l Lines) Position(offset uint32) (line, col int) {
	line = sort.Search(len(l), func(i int) bool { return l[i] > offset }) - 1
	return line, int(offset - l[line])
}

// Offset takes the column in bytes. A place beyond the end of a line gives its end, and
// inside is false when there is no such line or either number is negative.
func (l Lines) Offset(src string, line, col int) (off uint32, inside bool) {
	if line >= len(l) {
		return uint32(len(src)), false
	}
	inside = line >= 0 && col >= 0
	line, col = max(line, 0), max(col, 0)
	return min(l[line]+uint32(col), l.end(src, line)), inside
}

func (l Lines) end(src string, line int) uint32 {
	if line+1 >= len(l) {
		return uint32(len(src))
	}
	end := l[line+1] - 1
	if end > l[line] && src[end] == token.CharNewline && src[end-1] == token.CharCarriageReturn {
		end--
	}
	return end
}

// UTF16Position gives the column in UTF-16 units, as the Language Server Protocol counts by
// default.
func (l Lines) UTF16Position(src string, offset uint32) (line, col int) {
	return l.positionIn(utf16.RuneLen, src, offset)
}

// UTF16Offset is Offset for a column in UTF-16 units.
func (l Lines) UTF16Offset(src string, line, col int) (off uint32, inside bool) {
	return l.offsetIn(utf16.RuneLen, src, line, col)
}

// UTF32Position gives the column in characters. A byte that is no valid UTF-8 is one.
func (l Lines) UTF32Position(src string, offset uint32) (line, col int) {
	return l.positionIn(oneUnit, src, offset)
}

// UTF32Offset is Offset for a column in characters.
func (l Lines) UTF32Offset(src string, line, col int) (off uint32, inside bool) {
	return l.offsetIn(oneUnit, src, line, col)
}

// unitsOf tells how many units an encoding has for a character that is not ASCII, of which each
// has one.
type unitsOf func(rune) int

func oneUnit(rune) int { return 1 }

func (l Lines) positionIn(units unitsOf, src string, offset uint32) (line, col int) {
	line, _ = l.Position(offset)
	return line, units.count(src[l[line]:offset])
}

func (l Lines) offsetIn(units unitsOf, src string, line, col int) (off uint32, inside bool) {
	if line >= len(l) {
		return uint32(len(src)), false
	}
	inside = line >= 0 && col >= 0
	line, col = max(line, 0), max(col, 0)
	text := src[l[line]:l.end(src, line)]
	return l[line] + uint32(units.prefix(text, col)), inside
}

func (of unitsOf) count(s string) int {
	units := 0
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf {
			units++
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		units += of(r)
		i += size
	}
	return units
}

func (of unitsOf) prefix(s string, units int) int {
	i := 0
	for i < len(s) && units > 0 {
		if s[i] < utf8.RuneSelf {
			units--
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		w := of(r)
		if w > units {
			break
		}
		units -= w
		i += size
	}
	return i
}
