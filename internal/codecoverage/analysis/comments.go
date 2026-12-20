package analysis

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

type comments struct {
	attached []int
	docs     map[ast.NodeID]int
}

type annotator struct {
	src       source
	positions []int
	next      int
	pos       int
	attached  []int
}

func newAnnotator(src source) *annotator {
	a := &annotator{src: src}
	for t := range src.tokens {
		if isComment(src.kind(t)) {
			a.positions = append(a.positions, t)
		}
	}
	return a
}

func (a *annotator) enter(start int) []int {
	previous := a.pos
	a.pos = start
	if a.next == len(a.positions) || a.positions[a.next] <= previous || a.positions[a.next] >= start {
		return nil
	}
	found := a.collect(start, previous)
	for a.next < len(a.positions) && a.positions[a.next] < start {
		a.next++
	}
	return found
}

func (a *annotator) collect(start, floor int) []int {
	var found []int
	for t := start - 1; t >= floor; t-- {
		kind := a.src.kind(t)
		if kind == token.Whitespace {
			continue
		}
		if !isComment(kind) {
			break
		}
		found = append(found, t)
	}
	slices.Reverse(found)
	a.attached = append(a.attached, found...)
	return found
}

func (a *annotator) doc(found []int) (int, bool) {
	for _, t := range slices.Backward(found) {
		if a.src.kind(t) == token.DocComment {
			return t, true
		}
	}
	return 0, false
}
