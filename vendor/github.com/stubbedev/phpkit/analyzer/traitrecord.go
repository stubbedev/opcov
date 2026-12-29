package analyzer

import (
	"cmp"
	"slices"

	"github.com/stubbedev/phpkit/types"
)

// traitUse holds what the users of a trait gave: the nodes as the first of them
// gave them, what the others gave otherwise, and the unions already made of two
// types, as the users give most variables the same ones.
type traitUse struct {
	nodes  []recordedNode
	others []otherNode
	given  map[otherNode]struct{}
	types  []types.Type
	scopes []int
	unions map[idPair]types.ID
}

type otherNode struct {
	at          uint32
	typ, native types.ID
}

type idPair struct{ x, y types.ID }

func (in *recorder) enterUser() {
	in.user++
	in.use.scopes = append(in.use.scopes, len(in.scopes))
}

func (in *recorder) leaveUser() {
	in.use.nodes = slices.Grow(in.use.nodes, len(in.nodes)-len(in.use.nodes))[:len(in.nodes)]
	for i, n := range in.nodes {
		held := &in.use.nodes[i]
		fact := held.fact | n.fact
		switch {
		case held.typ == 0:
			*held = n
		case n.typ != 0 && (n.typ != held.typ || n.native != held.native):
			in.use.gives(otherNode{at: uint32(i), typ: n.typ, native: n.native})
		}
		held.fact = fact
	}
	clear(in.nodes)
}

func (u *traitUse) gives(n otherNode) {
	if _, known := u.given[n]; known {
		return
	}
	if u.given == nil {
		u.given = map[otherNode]struct{}{}
	}
	u.given[n] = struct{}{}
	u.others = append(u.others, n)
}

func (in *recorder) leaveTrait() {
	in.joinNodes()
	copy(in.nodes, in.use.nodes)
	in.joinScopes()
	clear(in.use.nodes)
	clear(in.use.unions)
	clear(in.use.given)
	in.use.nodes, in.use.others, in.use.scopes, in.user = in.use.nodes[:0], in.use.others[:0], in.use.scopes[:0], 0
}

func (in *recorder) joinNodes() {
	others := in.use.others
	slices.SortStableFunc(others, func(x, y otherNode) int { return cmp.Compare(x.at, y.at) })
	for len(others) > 0 {
		at := others[0].at
		end := slices.IndexFunc(others, func(n otherNode) bool { return n.at != at })
		if end < 0 {
			end = len(others)
		}
		held := &in.use.nodes[at]
		undocumented := held.typ == held.native && !slices.ContainsFunc(others[:end], func(n otherNode) bool { return n.typ != n.native })
		held.typ = in.unionOf(held.typ, others[:end], func(n otherNode) types.ID { return n.typ })
		if undocumented {
			held.native = held.typ
		} else {
			held.native = in.unionOf(held.native, others[:end], func(n otherNode) types.ID { return n.native })
		}
		others = others[end:]
	}
}

func (in *recorder) unionOf(first types.ID, others []otherNode, of func(otherNode) types.ID) types.ID {
	given := append(in.use.types[:0], in.typ(first))
	for _, n := range others {
		id := of(n)
		if first == 0 || id == 0 {
			return 0
		}
		if id != first {
			given = append(given, in.typ(id))
		}
	}
	in.use.types = given
	return in.widened(given).ID()
}

func (in *recorder) widened(given []types.Type) types.Type {
	for len(given) > 1 {
		half := given[:0]
		for pair := range slices.Chunk(given, 2) {
			joined := pair[0]
			if len(pair) == 2 {
				joined = in.arena.Widen(pair...)
			}
			half = append(half, joined)
		}
		given = half
	}
	return given[0]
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
		union = in.arena.Widen(in.typ(x), in.typ(y)).ID()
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

// joinScopes joins neighbours until one is left: joining each user to all before
// it would build the union of a variable anew for every user.
func (in *recorder) joinScopes() {
	first := in.use.scopes[0]
	end := len(in.scopes)
	joined := make([][]statementScope, len(in.use.scopes))
	for user := range joined {
		joined[user] = latestScopes(in.scopes[in.use.at(user):cmp.Or(in.use.at(user+1), end)])
	}
	for len(joined) > 1 {
		half := joined[:0]
		for pair := range slices.Chunk(joined, 2) {
			if len(pair) == 2 {
				pair[0] = in.joinedScopes(pair[0], pair[1])
			}
			half = append(half, pair[0])
		}
		joined = half
	}
	in.scopes = append(in.scopes[:first], joined[0]...)
	in.leavesBody(first)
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
