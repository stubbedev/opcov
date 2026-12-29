package types

import (
	"math"
	"slices"
	"sort"
)

// neverInts are kinds that hold no integer and accept none.
var neverInts = stringKinds | arrayKinds | boolKinds | kinds(KindEnumCase, KindNamed, KindNull)

func onlyOf(t Type, held kindSet) bool { return t.kinds()&^held == 0 }

// intsBesides takes integers out of others. The atoms of a union are apart from
// each other, and so is what is left of them, which is only put in order.
func (a *Arena) intsBesides(from, remove Type) (Type, bool) {
	if from.narrowsBenevolently() || !onlyOf(from, intKinds) || !onlyOf(remove, intKinds|neverInts) {
		return Type{}, false
	}
	a.removed = a.removed[:0]
	for atom := range remove.Atoms() {
		if intKinds.has(atom.Kind()) {
			a.removed = append(a.removed, atom.Range())
		}
	}
	slices.SortFunc(a.removed, compareMins)
	mark := len(a.scratch)
	defer a.truncate(mark)
	for atom := range from.Atoms() {
		a.leaveInts(atom)
	}
	return a.intsFrom(mark), true
}

// sharedInts gives the integers in both types, which are apart like those that
// intsBesides leaves.
func (a *Arena) sharedInts(x, y Type) (Type, bool) {
	if x.narrowsBenevolently() || y.narrowsBenevolently() || !onlyOf(x, intKinds) || !onlyOf(y, intKinds) {
		return Type{}, false
	}
	if x.NumAtoms() > y.NumAtoms() {
		x, y = y, x
	}
	mark := len(a.scratch)
	defer a.truncate(mark)
	if x.NumAtoms() > searchedAtoms {
		xs, ys := x.pastKind(0, KindInt), y.pastKind(0, KindInt)
		for _, of := range [...][2]int{{0, xs}, {xs, x.NumAtoms()}} {
			for _, with := range [...][2]int{{0, ys}, {ys, y.NumAtoms()}} {
				a.shareInOrder(x, y, of, with)
			}
		}
		return a.intsFrom(mark), true
	}
	n := y.NumAtoms()
	for atom := range x.Atoms() {
		for at := y.sharing(0, n, atom); at < n; at = y.sharing(at+1, n, atom) {
			a.shareInts(atom, y.Atom(at).Range())
		}
	}
	return a.intsFrom(mark), true
}

func (a *Arena) shareInts(atom Type, with Range) {
	if shared := intersectRanges(atom.Range(), with); !shared.empty() {
		a.keepInts(atom, shared)
	}
}

// shareInOrder adds the integers that atoms of x and of y share, of which each
// has either only ranges or only literals between the places given.
func (a *Arena) shareInOrder(x, y Type, of, with [2]int) {
	for i, j := of[0], with[0]; i < of[1] && j < with[1]; {
		r, other := x.Atom(i).Range(), y.Atom(j).Range()
		a.shareInts(x.Atom(i), other)
		if compareBound(r.HasMax, r.Max, other.HasMax, other.Max, 1) < 0 {
			i++
		} else {
			j++
		}
	}
}

// intsFrom joins the integers from the mark on, which are apart from each other.
func (a *Arena) intsFrom(mark int) Type {
	if ids := a.scratch[mark:]; !a.exact && a.count(ids, KindIntLit) > maxLiterals {
		a.widenInts(mark)
	}
	switch ids := a.scratch[mark:]; len(ids) {
	case 0:
		return a.Never()
	case 1:
		return a.Type(ids[0])
	default:
		a.arrange(ids)
		return a.withIDs(node{kind: KindUnion}, ids)
	}
}

func compareMins(x, y Range) int { return compareBound(x.HasMin, x.Min, y.HasMin, y.Min, -1) }

func (a *Arena) count(ids []ID, k Kind) int {
	n := 0
	for _, id := range ids {
		if a.nodes[id].kind == k {
			n++
		}
	}
	return n
}

// widenInts puts the range of the literals from the mark on in their place, and
// joins it with the ranges it meets.
func (a *Arena) widenInts(mark int) {
	ids := a.scratch[mark:]
	slices.SortFunc(ids, func(x, y ID) int { return compareMins(a.Type(x).Range(), a.Type(y).Range()) })
	wide, kept := a.literalRange(mark).Range(), a.scratch[:mark]
	for _, id := range ids {
		if a.nodes[id].kind == KindIntLit {
			continue
		}
		if joined, ok := mergeRanges(wide, a.Type(id).Range()); ok {
			wide = joined
		} else {
			kept = append(kept, id)
		}
	}
	a.scratch = append(kept, a.IntRange(wide).id)
}

// leaveInts adds to the scratch what the removed integers leave of a range or a
// literal.
func (a *Arena) leaveInts(atom Type) {
	left := atom.Range()
	first := sort.Search(len(a.removed), func(i int) bool {
		r := a.removed[i]
		return !r.HasMax || !left.HasMin || r.Max >= left.Min
	})
	for _, r := range a.removed[first:] {
		if r.HasMin && left.HasMax && r.Min > left.Max {
			break
		}
		if r.HasMin && r.Min > math.MinInt64 && (!left.HasMin || left.Min < r.Min) {
			below := left
			below.Max, below.HasMax = r.Min-1, true
			a.keepInts(atom, below)
		}
		if !r.HasMax || r.Max == math.MaxInt64 || left.HasMax && left.Max <= r.Max {
			return
		}
		left.Min, left.HasMin = r.Max+1, true
	}
	a.keepInts(atom, left)
}

func (a *Arena) keepInts(atom Type, left Range) {
	var id ID
	if left == atom.Range() {
		id = a.own(atom)
	} else {
		id = a.IntRange(left).id
	}
	a.scratch = append(a.scratch, id)
}

const boundFlags = flagHasMin | flagHasMax

// rangesHold tells whether t is nothing but ranges of integers, one of which has
// the integer x, so that joining them gives t.
func rangesHold(t, x Type) bool {
	if x.IsNil() || x.Kind() != KindIntLit || t.n().flags&^boundFlags != 0 {
		return false
	}
	held := false
	for at := range t.NumAtoms() {
		atom := t.Atom(at)
		if atom.Kind() != KindInt || atom.n().flags&^boundFlags != 0 {
			return false
		}
		held = held || rangeContains(atom.Range(), x.Range())
	}
	return held
}

// Absorbs tells whether a type contains another and is what joining the two gives.
func (c *Checker) Absorbs(a *Arena, t, x Type) bool {
	if Equal(t, x) {
		return true
	}
	if t.Kind() == KindStringLit && x.Kind() == KindStringLit {
		return false
	}
	var outer, inner [searchedAtoms]Range
	if in, ok := x.plainInts(inner[:0]); ok {
		if of, ok := t.plainInts(outer[:0]); ok {
			return rangesWithin(of, in)
		}
	}
	return c.Contains(t, x) && Equal(a.Union(t, x), t)
}

func rangesWithin(outer, inner []Range) bool {
	for _, x := range inner {
		if !slices.ContainsFunc(outer, func(r Range) bool { return rangeContains(r, x) }) {
			return false
		}
	}
	return true
}

// plainInts adds the ranges of a type to those it is given, for a type that is
// nothing but a few integers.
func (t Type) plainInts(ranges []Range) ([]Range, bool) {
	n := t.n()
	if n.kind != KindUnion {
		return t.plainInt(ranges)
	}
	ids := t.a.list(*n)
	if n.flags&flagBenevolent != 0 || len(ids) > cap(ranges) {
		return nil, false
	}
	for _, id := range ids {
		var ok bool
		if ranges, ok = t.a.Type(id).plainInt(ranges); !ok {
			return nil, false
		}
	}
	return ranges, true
}

func (t Type) plainInt(ranges []Range) ([]Range, bool) {
	if n := t.n(); !intKinds.has(n.kind) || n.flags&^boundFlags != 0 {
		return nil, false
	}
	return append(ranges, t.Range()), true
}
