package types

import (
	"iter"
	"slices"
)

// alikeShapes are shapes that hold the same but in one item, whose values are
// shapes themselves.
type alikeShapes struct {
	first  Type
	at     int
	values []Type
}

// joinAlikeShapes adds shapes that differ in one item alone as one, and gives the
// places of those it added. Added singly, each of them joins all that the item held
// before anew.
func (a *Arena) joinAlikeShapes(j joining, ts []Type, held int) []int {
	if a.exact || j.emptyShape || !a.manyNested(ts) {
		return nil
	}
	alike := map[uint64]int{}
	for _, t := range ts {
		for rest := range a.nestedShapes(t) {
			alike[rest]++
		}
	}
	places := map[uint64]int{}
	var gathered []int
	var groups []alikeShapes
	for i, t := range ts {
		for rest, at := range a.nestedShapes(t) {
			if alike[rest] <= searchedAtoms {
				continue
			}
			shape := a.Import(t)
			place, known := places[rest]
			if !known {
				place = len(groups)
				places[rest] = place
				groups = append(groups, alikeShapes{first: shape, at: at, values: make([]Type, 0, alike[rest])})
			}
			if !a.differIn(groups[place].first, shape, at) {
				continue
			}
			groups[place].values = append(groups[place].values, shape.At(at).Value())
			gathered = append(gathered, i)
			if i == held {
				a.truncate(j.mark)
			}
			break
		}
	}
	for _, g := range groups {
		a.insertAlike(j, g)
	}
	return gathered
}

func withoutTypes(ts []Type, places []int) []Type {
	left := slices.Clone(ts)
	for _, i := range places {
		left[i] = Type{}
	}
	return left
}

func (a *Arena) manyNested(ts []Type) bool {
	nested := 0
	for _, t := range ts {
		if t.IsNil() || t.Kind() != KindShape {
			continue
		}
		for item := range t.Elems() {
			if item.Value().Kind() == KindShape {
				nested++
				break
			}
		}
	}
	return nested > searchedAtoms
}

// nestedShapes gives the places of the shapes that a shape of literal values holds,
// each with a hash of what is beside it.
func (a *Arena) nestedShapes(t Type) iter.Seq2[uint64, int] {
	return func(yield func(uint64, int) bool) {
		if t.IsNil() || t.Kind() != KindShape {
			return
		}
		shape := a.Import(t)
		if !a.outline(shape.id).plain {
			return
		}
		items := a.list(a.nodes[shape.id])
		total := a.signatureOf(items)
		for at, item := range items {
			n := a.nodes[item]
			if a.nodes[n.b].kind == KindShape && !yield(mix(total-a.itemSignature(item), uint64(n.a)), at) {
				return
			}
		}
	}
}

func (a *Arena) differIn(x, y Type, at int) bool {
	xs, ys := x.ids(), y.ids()
	if len(xs) != len(ys) {
		return false
	}
	for i := range xs {
		held, other := a.nodes[xs[i]], a.nodes[ys[i]]
		if held.a != other.a || i != at && a.valuesDiffer(ID(held.b), ID(other.b)) {
			return false
		}
	}
	return true
}

// insertAlike adds the shapes as one. Those of a single item do not join when its
// values stay apart, and need no comparing when nothing else is there.
func (a *Arena) insertAlike(j joining, g alikeShapes) {
	joined := a.Union(g.values...)
	if g.first.Len() > 1 {
		a.insert(j, a.holding(g, joined))
		return
	}
	alone := len(a.scratch) == j.mark && !a.overlapping(joined)
	for atom := range joined.Atoms() {
		if x := a.holding(g, atom); alone {
			a.scratch = append(a.scratch, x.id)
		} else {
			a.insert(j, x)
		}
	}
}

func (a *Arena) holding(g alikeShapes, value Type) Type {
	items := slices.Collect(g.first.Elems())
	items[g.at] = a.ShapeItem(items[g.at].Key(), value, false)
	return a.Shape(g.first.SpecWith(items))
}

// overlapping tells whether atoms that did not join share a value. Shapes of
// literal values never do.
func (a *Arena) overlapping(t Type) bool {
	for i := range t.NumAtoms() {
		x := t.Atom(i)
		if x.Kind() == KindShape && a.outline(x.id).plain {
			continue
		}
		for k := range t.NumAtoms() {
			if k != i && !a.disjoint(x, t.Atom(k)) {
				return true
			}
		}
	}
	return false
}
