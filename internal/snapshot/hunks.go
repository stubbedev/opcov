package snapshot

import (
	"bytes"
	"slices"

	"github.com/stubbedev/opcov/internal/changes"
)

const editBudget = 1024

var lineEnd = []byte{'\n'}

type step uint8

const (
	keep step = iota
	remove
	add
)

type frontier struct {
	low    int
	values []int
}

func (f frontier) at(diagonal int) int {
	return f.values[diagonal-f.low]
}

func (f frontier) goesDown(diagonal, depth int) bool {
	return diagonal == -depth || (diagonal != depth && f.at(diagonal-1) < f.at(diagonal+1))
}

func splitLines(source []byte) [][]byte {
	lines := bytes.SplitAfter(source, lineEnd)
	if len(lines[len(lines)-1]) == 0 {
		return lines[:len(lines)-1]
	}
	return lines
}

func shortest(old, new [][]byte) ([]step, bool) {
	limit := min(len(old)+len(new), editBudget)
	reached := frontier{low: -limit - 1, values: make([]int, 2*(limit+1)+1)}
	var trace []frontier
	for depth := range limit + 1 {
		kept := -depth - 1
		trace = append(trace, frontier{low: kept, values: slices.Clone(reached.values[kept-reached.low : depth+2-reached.low])})
		for diagonal := -depth; diagonal <= depth; diagonal += 2 {
			var x int
			if reached.goesDown(diagonal, depth) {
				x = reached.at(diagonal + 1)
			} else {
				x = reached.at(diagonal-1) + 1
			}
			y := x - diagonal
			for x < len(old) && y < len(new) && bytes.Equal(old[x], new[y]) {
				x++
				y++
			}
			reached.values[diagonal-reached.low] = x
			if x >= len(old) && y >= len(new) {
				return backtrack(trace, len(old), len(new)), true
			}
		}
	}
	return nil, false
}

func backtrack(trace []frontier, x, y int) []step {
	var steps []step
	for depth := len(trace) - 1; depth > 0; depth-- {
		diagonal := x - y
		previous, taken := diagonal-1, remove
		if trace[depth].goesDown(diagonal, depth) {
			previous, taken = diagonal+1, add
		}
		startX := trace[depth].at(previous)
		startY := startX - previous
		afterX := startX
		if taken == remove {
			afterX++
		}
		steps = append(steps, slices.Repeat([]step{keep}, x-afterX)...)
		steps = append(steps, taken)
		x, y = startX, startY
	}
	steps = append(steps, slices.Repeat([]step{keep}, x)...)
	slices.Reverse(steps)
	return steps
}

func hunkLine(kind changes.LineKind, line []byte) changes.HunkLine {
	text, terminated := bytes.CutSuffix(line, lineEnd)
	return changes.HunkLine{Kind: kind, Text: text, Unterminated: !terminated}
}

func commonPrefix(old, new [][]byte) int {
	count := 0
	for count < min(len(old), len(new)) && bytes.Equal(old[count], new[count]) {
		count++
	}
	return count
}

func commonSuffix(old, new [][]byte) int {
	count := 0
	for count < min(len(old), len(new)) && bytes.Equal(old[len(old)-1-count], new[len(new)-1-count]) {
		count++
	}
	return count
}

func hunks(oldSource, newSource []byte) []changes.Hunk {
	old, new := splitLines(oldSource), splitLines(newSource)
	prefix := commonPrefix(old, new)
	suffix := commonSuffix(old[prefix:], new[prefix:])
	oldMiddle, newMiddle := old[prefix:len(old)-suffix], new[prefix:len(new)-suffix]
	steps, found := shortest(oldMiddle, newMiddle)
	if !found {
		steps = slices.Concat(slices.Repeat([]step{remove}, len(oldMiddle)), slices.Repeat([]step{add}, len(newMiddle)))
	}
	var all []changes.Hunk
	x, y, open := prefix, prefix, false
	for _, taken := range steps {
		if taken == keep {
			open = false
			x++
			y++
			continue
		}
		if !open {
			open = true
			all = append(all, changes.Hunk{OldFirst: uint32(x + 1), NewFirst: uint32(y + 1)})
		}
		hunk := &all[len(all)-1]
		if taken == remove {
			hunk.Lines = append(hunk.Lines, hunkLine(changes.Removed, old[x]))
			x++
			continue
		}
		hunk.Lines = append(hunk.Lines, hunkLine(changes.Added, new[y]))
		y++
	}
	return all
}
