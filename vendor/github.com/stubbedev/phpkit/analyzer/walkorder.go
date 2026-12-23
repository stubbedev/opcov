package analyzer

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/internal/zendsort"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

type walkedKind uint8

const (
	walkedOther walkedKind = iota
	walkedProperty
	walkedMethod
)

const (
	unranked = -1
	ranking  = -2
)

type walkedStmt struct {
	name        string
	index       int
	rank        int
	kind        walkedKind
	instance    bool
	constructor bool
}

func compareWalked(a, b walkedStmt) int {
	if c := compareWalkedUnstable(a, b); c != 0 {
		return c
	}
	return cmp.Compare(a.index, b.index)
}

func compareWalkedUnstable(a, b walkedStmt) int {
	switch {
	case a.kind == walkedProperty:
		return 1
	case b.kind == walkedProperty:
		return -1
	case a.kind != walkedMethod || b.kind != walkedMethod:
		return 0
	}
	if c := compareBool(a.instance, b.instance); c != 0 {
		return c
	}
	if c := cmp.Compare(a.rank, b.rank); c != 0 {
		return c
	}
	return compareBool(!a.constructor, !b.constructor)
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

func (c *classScan) walkPositions(members ast.Nodes[ast.Member], src string) {
	stmts := slices.Grow(c.ranked, members.Len())
	for i, m := range members.All() {
		s := walkedStmt{index: i, rank: unranked}
		switch m.Kind() {
		case ast.KindProperty:
			s.kind = walkedProperty
		case ast.KindMethod:
			method := ast.Narrow[ast.Method](m)
			_, _, flags := symbols.Modifiers(method.Modifiers())
			s.name = method.Name().Span().Text(src)
			s.kind, s.instance, s.constructor = walkedMethod, flags&symbols.Static == 0, strings.EqualFold(s.name, token.TextConstructor)
		}
		stmts = append(stmts, s)
	}
	c.rankWalked(stmts)
	zendsort.Sort(stmts, compareWalked)
	c.ranked = stmts
	c.positions = slices.Grow(c.positions, len(stmts))[:len(stmts)]
	for at, s := range stmts {
		c.positions[s.index] = at
	}
}

type walkRanking struct {
	class  *classScan
	stmts  []walkedStmt
	places map[string]int
	next   int
}

func (c *classScan) rankWalked(stmts []walkedStmt) {
	r := walkRanking{class: c, stmts: stmts}
	if len(stmts) > scannedNames {
		r.places = placesByName(len(stmts), func(i int) (string, bool) { return stmts[i].name, stmts[i].kind == walkedMethod })
	}
	for _, constructors := range [...]bool{true, false} {
		for i := range stmts {
			if stmts[i].kind != walkedMethod || stmts[i].constructor != constructors {
				continue
			}
			r.method(r.first(stmts[i].name))
			if stmts[i].rank == unranked {
				r.rank(i)
			}
		}
	}
}

func (r *walkRanking) rank(i int) {
	r.stmts[i].rank = r.next
	r.next++
}

func (r *walkRanking) method(i int) {
	if r.stmts[i].rank != unranked {
		return
	}
	r.stmts[i].rank = ranking
	if m, ok := r.class.declaredAt(i); ok {
		for _, call := range m.calls {
			if j := r.first(call.name); j >= 0 {
				r.method(j)
			}
		}
	}
	r.rank(i)
}

func (r *walkRanking) first(name string) int {
	if r.places != nil {
		return placeOf(r.places, name)
	}
	for i, s := range r.stmts {
		if s.kind == walkedMethod && strings.EqualFold(s.name, name) {
			return i
		}
	}
	return -1
}

func placesByName(n int, name func(i int) (string, bool)) map[string]int {
	places := make(map[string]int, n)
	for i := n - 1; i >= 0; i-- {
		if s, ok := name(i); ok {
			places[strings.ToLower(s)] = i
		}
	}
	return places
}

func placeOf(places map[string]int, name string) int {
	if i, ok := places[strings.ToLower(name)]; ok {
		return i
	}
	return -1
}
