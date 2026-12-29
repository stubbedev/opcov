package types

import (
	"slices"
	"sort"
)

// searchedKinds are those of integers and texts, which a union has in the order
// of their values and apart from each other.
var searchedKinds = literalKeys | intKinds

// sharing gives the first place from another one on of an atom, of n in all, that
// may share a value with x. For an integer or a text it searches among those of a
// large union instead of looking at them all.
func (t Type) sharing(from, n int, x Type) int {
	if n <= searchedAtoms {
		return from
	}
	return t.searched(from, n, x)
}

func (t Type) searched(from, n int, x Type) int {
	if !x.Searched() {
		return from
	}
	for from < n {
		k := t.Atom(from).Kind()
		if !searchedKinds.has(k) {
			return from
		}
		past := t.pastKind(from, k)
		if intKinds.has(k) == intKinds.has(x.Kind()) {
			if at, ok := t.sharingBetween(from, past, x); ok {
				return at
			}
		}
		from = past
	}
	return from
}

func (t Type) sharingBetween(from, past int, x Type) (int, bool) {
	if !intKinds.has(x.Kind()) {
		i, held := sort.Find(past-from, func(i int) int { return Compare(x, t.Atom(from+i)) })
		return from + i, held
	}
	r := x.Range()
	at := from + sort.Search(past-from, func(i int) bool {
		held := t.Atom(from + i).Range()
		return !held.HasMax || !r.HasMin || held.Max >= r.Min
	})
	if at == past {
		return at, false
	}
	held := t.Atom(at).Range()
	return at, !held.HasMin || !r.HasMax || held.Min <= r.Max
}

// Searched tells whether t is an integer or a text, which a large union is searched
// for, so that comparing the two costs less than remembering how it came out.
func (t Type) Searched() bool { return searchedKinds.has(t.Kind()) }

// HasAtom tells whether a type is the atom or a union with it.
func (t Type) HasAtom(atom Type) bool { return !t.IsNil() && holdsAtom(t, atom) }

func holdsAtom(t, atom Type) bool {
	_, held := sort.Find(t.NumAtoms(), func(i int) int { return Compare(atom, t.Atom(i)) })
	return held
}

// holdsAtoms tells whether a union has all atoms of t, a type of the same arena,
// so that joining them gives the union.
func holdsAtoms(union, t Type) bool {
	if t.IsNil() || t.a != union.a || !union.IsUnion() || union.Benevolent() || t.Benevolent() {
		return false
	}
	if !t.IsUnion() {
		return slices.Contains(union.ids(), t.id)
	}
	held := union.ids()
	for _, id := range t.ids() {
		at := slices.Index(held, id)
		if at < 0 {
			return false
		}
		held = held[at+1:]
	}
	return true
}

// pastKind gives the first place from another one on of an atom of a later kind,
// in the order that unions have.
func (t Type) pastKind(from int, k Kind) int {
	return from + sort.Search(t.NumAtoms()-from, func(i int) bool { return t.Atom(from+i).Kind() > k })
}

// kinds gives the kinds of the atoms.
func (t Type) kinds() kindSet {
	var held kindSet
	for at := 0; at < t.NumAtoms(); {
		k := t.Atom(at).Kind()
		held |= 1 << k
		at = t.pastKind(at, k)
	}
	return held
}
