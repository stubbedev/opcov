package changes

import (
	"bytes"
	"fmt"
)

const (
	errOutOfOrder = "the hunk at line %d overlaps or precedes the hunk before it"
	errPastEnd    = "the hunk at line %d lies past the end of the file"
	errMismatch   = "line %d differs from the diff's context or added line"
	errOldStart   = "a hunk starts at old line %d, but the lines before it make it old line %d"
	ErrRebuild    = "cannot rebuild the base version of %s from the diff: %v"
)

func matchesLine(present []byte, line HunkLine) bool {
	body, terminated := bytes.CutSuffix(present, []byte{lineFeed})
	return terminated != line.Unterminated && bytes.Equal(body, line.Text)
}

func Original(current []byte, hunks []Hunk) ([]byte, error) {
	lines := bytes.SplitAfter(current, []byte{lineFeed})
	if len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	old := make([]byte, 0, len(current))
	oldLines, cursor := 0, 0
	for _, hunk := range hunks {
		start := int(hunk.NewFirst) - 1
		if start < cursor {
			return nil, fmt.Errorf(errOutOfOrder, hunk.NewFirst)
		}
		if start > len(lines) {
			return nil, fmt.Errorf(errPastEnd, hunk.NewFirst)
		}
		for _, line := range lines[cursor:start] {
			old = append(old, line...)
		}
		oldLines += start - cursor
		cursor = start
		if expected := uint32(oldLines + 1); hunk.OldFirst != expected {
			return nil, fmt.Errorf(errOldStart, hunk.OldFirst, expected)
		}
		for _, line := range hunk.Lines {
			if line.Kind == Removed {
				old = append(old, line.Text...)
				if !line.Unterminated {
					old = append(old, lineFeed)
				}
				oldLines++
				continue
			}
			if cursor >= len(lines) || !matchesLine(lines[cursor], line) {
				return nil, fmt.Errorf(errMismatch, cursor+1)
			}
			if line.Kind == Context {
				old = append(old, lines[cursor]...)
				oldLines++
			}
			cursor++
		}
	}
	for _, line := range lines[cursor:] {
		old = append(old, line...)
	}
	return old, nil
}
