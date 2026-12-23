package analyzer

import (
	"cmp"
	"slices"

	"github.com/stubbedev/phpkit/types"
)

// traitUse holds what the users of a trait gave so far, and the unions already
// made of two types: the users give most nodes and variables the same ones.
type traitUse struct {
	nodes  []recordedNode
	scopes []int
	unions map[idPair]types.ID
}

type idPair struct{ x, y types.ID }

func (in *recorder) enterUser() {
	in.user++
	in.use.scopes = append(in.use.scopes, len(in.scopes))
}

func (in *recorder) leaveUser() {
	in.use.nodes = slices.Grow(in.use.nodes, len(in.nodes)-len(in.use.nodes))[:len(in.nodes)]
	for i, n := range in.nodes {
		in.use.nodes[i] = in.joined(in.use.nodes[i], n)
	}
	clear(in.nodes)
}

func (in *recorder) leaveTrait() {
	copy(in.nodes, in.use.nodes)
	in.joinScopes()
	clear(in.use.nodes)
	clear(in.use.unions)
	in.use.nodes, in.use.scopes, in.user = in.use.nodes[:0], in.use.scopes[:0], 0
}

func (in *recorder) joined(x, y recordedNode) recordedNode {
	fact := x.fact | y.fact
	switch {
	case x.typ == 0:
		x = y
	case y.typ != 0:
		x.typ, x.native = in.union(x.typ, y.typ), in.union(x.native, y.native)
	}
	x.fact = fact
	return x
}

func (in *recorder) union(x, y types.ID) types.ID {
	switch {
	case x == y:
		return x
	case x == 0 || y == 0:
		return 0
	}
	union, known := in.use.unions[idPair{x, y}]
	if !known {
		if in.use.unions == nil {
			in.use.unions = map[idPair]types.ID{}
		}
		union = in.arena.Union(in.typ(x), in.typ(y)).ID()
		in.use.unions[idPair{x, y}] = union
	}
	return union
}

func byStatement(x, y statementScope) int { return cmp.Compare(x.stmt, y.stmt) }

func latestScopes(scopes []statementScope) []statementScope {
	slices.SortStableFunc(scopes, byStatement)
	kept := scopes[:0]
	for i, s := range scopes {
		if i+1 == len(scopes) || scopes[i+1].stmt != s.stmt {
			kept = append(kept, s)
		}
	}
	return kept
}

func (in *recorder) joinScopes() {
	first := in.use.scopes[0]
	end := len(in.scopes)
	joined := latestScopes(in.scopes[first:cmp.Or(in.use.at(1), end)])
	for user := 1; user < len(in.use.scopes); user++ {
		joined = in.joinedScopes(joined, latestScopes(in.scopes[in.use.at(user):cmp.Or(in.use.at(user+1), end)]))
	}
	in.scopes = append(in.scopes[:first], joined...)
}

func (u *traitUse) at(user int) int {
	if user >= len(u.scopes) {
		return 0
	}
	return u.scopes[user]
}

func (in *recorder) joinedScopes(x, y []statementScope) []statementScope {
	out := make([]statementScope, 0, max(len(x), len(y)))
	for len(x) > 0 && len(y) > 0 {
		switch order := byStatement(x[0], y[0]); {
		case order < 0:
			out, x = append(out, x[0]), x[1:]
		case order > 0:
			out, y = append(out, y[0]), y[1:]
		default:
			s := statementScope{stmt: x[0].stmt}
			in.vars, s.vars = in.joinedEntries(in.vars, x[0].vars, y[0].vars, possiblyHeld)
			in.paths, s.paths = in.joinedEntries(in.paths, x[0].paths, y[0].paths, forgotten)
			out, x, y = append(out, s), x[1:], y[1:]
		}
	}
	return append(append(out, x...), y...)
}

func possiblyHeld(e scopeEntry) (scopeEntry, bool) {
	e.named |= possiblyBit
	return e, true
}

func forgotten(e scopeEntry) (scopeEntry, bool) { return e, false }

func (in *recorder) joinedEntries(entries []scopeEntry, x, y entryRange, alone func(scopeEntry) (scopeEntry, bool)) ([]scopeEntry, entryRange) {
	if slices.Equal(entries[x.first:x.last], entries[y.first:y.last]) {
		return entries, x
	}
	first := uint32(len(entries))
	named := func(in entryRange, name uint32) int {
		return slices.IndexFunc(entries[in.first:in.last], func(e scopeEntry) bool { return e.name() == name })
	}
	for i := x.first; i < x.last; i++ {
		held := entries[i]
		if at := named(y, held.name()); at >= 0 {
			other := entries[y.first:y.last][at]
			entries = append(entries, entryOf(held.name(), in.union(held.typ, other.typ), held.possibly() || other.possibly()))
			continue
		}
		if held, ok := alone(held); ok {
			entries = append(entries, held)
		}
	}
	for i := y.first; i < y.last; i++ {
		if named(x, entries[i].name()) >= 0 {
			continue
		}
		if held, ok := alone(entries[i]); ok {
			entries = append(entries, held)
		}
	}
	return entries, entryRange{first: first, last: uint32(len(entries))}
}
