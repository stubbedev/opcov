package parser

import (
	"cmp"
	"slices"

	"github.com/stubbedev/phpkit/ast"
)

const outside = -1

// region is a stretch of code that others lie within or apart from.
type region struct {
	at    ast.Span
	order int
	outer int
	depth int
}

type regions []region

func (r regions) with(at ast.Span) regions {
	return append(r, region{at: at, order: len(r)})
}

// nest sorts the regions by where they start and finds the one around each.
func (r regions) nest() {
	slices.SortFunc(r, func(x, y region) int { return cmp.Compare(x.at.Start, y.at.Start) })
	for i := range r {
		r[i].outer = r[:i].climb(i-1, r[i].at)
		r[i].depth = r[:i].depth(r[i].outer) + 1
	}
}

// around returns the innermost region around the span, or outside.
func (r regions) around(at ast.Span) int {
	after, _ := slices.BinarySearchFunc(r, at.Start, func(x region, start uint32) int {
		if x.at.Start <= start {
			return -1
		}
		return 1
	})
	return r.climb(after-1, at)
}

func (r regions) climb(from int, at ast.Span) int {
	for from != outside && !surrounds(r[from].at, at) {
		from = r[from].outer
	}
	return from
}

func (r regions) depth(i int) int {
	if i == outside {
		return 0
	}
	return r[i].depth
}

func surrounds(outer, inner ast.Span) bool {
	return outer.Start <= inner.Start && inner.End <= outer.End
}
