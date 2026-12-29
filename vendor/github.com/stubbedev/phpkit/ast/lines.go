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
	line, _ = l.Position(offset)
	return line, utf16Units(src[l[line]:offset])
}

// UTF16Offset is Offset for a column in UTF-16 units.
func (l Lines) UTF16Offset(src string, line, col int) (off uint32, inside bool) {
	if line >= len(l) {
		return uint32(len(src)), false
	}
	inside = line >= 0 && col >= 0
	line, col = max(line, 0), max(col, 0)
	text := src[l[line]:l.end(src, line)]
	return l[line] + uint32(utf16Prefix(text, col)), inside
}

func utf16Units(s string) int {
	units := 0
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf {
			units++
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		units += utf16.RuneLen(r)
		i += size
	}
	return units
}

func utf16Prefix(s string, units int) int {
	i := 0
	for i < len(s) && units > 0 {
		if s[i] < utf8.RuneSelf {
			units--
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		w := utf16.RuneLen(r)
		if w > units {
			break
		}
		units -= w
		i += size
	}
	return i
}
