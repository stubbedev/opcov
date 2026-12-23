package types

import (
	"slices"

	"github.com/stubbedev/phpkit/token"
)

const (
	manyAtoms    = 64
	shapesJoined = 2048
)

var (
	heldLiterals = kinds(KindIntLit, KindStringLit, KindClassStringLit, KindEnumCase)
	meets        = meeting()
)

func meeting() [numKinds]kindSet {
	var met [numKinds]kindSet
	for x := range numKinds {
		met[x] = relations[x].within | relations[x].over | kinds(KindMixed)
		for y := range numKinds {
			if merges[y].has(x) {
				met[x] |= 1 << y
			}
		}
		met[x] &^= 1 << x
	}
	return met
}

// joinedValues tells what a union holds by hash, to add what surely meets
// nothing in it without comparing: two hashes that agree only cost the
// comparison. Classes meet when one extends the other.
type joinedValues struct {
	ids     map[uint64]ID
	classes map[uint64]lineage
	present kindSet
	shapes  int
}

type lineage uint8

const (
	heldClass lineage = 1 << iota
	heldBelow
)

func (a *Arena) insertMany(j joining, ts []Type, held int) {
	joined := joinedValues{ids: a.valueIDs, classes: a.lineages}
	outlines := a.outlines
	a.valueIDs, a.lineages, a.outlines = nil, nil, nil
	if joined.ids == nil {
		joined.ids, joined.classes, outlines = map[uint64]ID{}, map[uint64]lineage{}, map[ID]shapeOutline{}
	}
	j.outlines = outlines
	for _, id := range a.scratch[j.mark:] {
		if heldLiterals.has(a.nodes[id].kind) {
			joined.ids[a.valueHash(id)] = id
		}
		if a.nodes[id].kind == KindNamed {
			joined.meetsClass(a, a.Type(id).Class())
		}
	}
	gathered := a.joinClassStrings(j, ts, held)
	joined.survey(a, j)
	for i, t := range ts {
		if i == held {
			continue
		}
		for at := range t.NumAtoms() {
			x := a.Import(t.Atom(at))
			if gathered && joinsClassString(x) {
				continue
			}
			if joined.takes(a, x) {
				continue
			}
			a.insert(j, x)
			joined.survey(a, j)
			if joined.shapes > shapesJoined {
				a.degradeShapes(j)
				joined.survey(a, j)
			}
		}
	}
	clear(joined.ids)
	clear(joined.classes)
	clear(outlines)
	a.valueIDs, a.lineages, a.outlines = joined.ids, joined.classes, outlines
}

func joinsClassString(t Type) bool {
	return t.Kind() == KindClassString && !HasTemplate(t) && !t.Of().IsNil()
}

// joinClassStrings adds the strings that name classes as one for each filter,
// for they join into one: adding them singly rebuilds it for each.
func (a *Arena) joinClassStrings(j joining, ts []Type, held int) bool {
	var of [numClassFilters + 1][]Type
	gather := func(t Type) bool {
		if !joinsClassString(t) {
			return false
		}
		of[t.Filter()] = append(of[t.Filter()], a.Import(t.Of()))
		return true
	}
	for i, t := range ts {
		if i == held {
			continue
		}
		for at := range t.NumAtoms() {
			gather(t.Atom(at))
		}
	}
	if !slices.ContainsFunc(of[:], func(classes []Type) bool { return len(classes) > 0 }) {
		return false
	}
	kept := a.scratch[:j.mark]
	for _, id := range a.scratch[j.mark:] {
		if !gather(a.Type(id)) {
			kept = append(kept, id)
		}
	}
	a.scratch = kept
	for filter, classes := range of {
		if len(classes) > 0 {
			a.insert(j, a.ClassString(ClassFilter(filter), a.Union(classes...)))
		}
	}
	return true
}

// meetsClass notes the class as held, and tells whether it extends one that is
// held or the other way around.
func (v *joinedValues) meetsClass(a *Arena, class string) bool {
	own := classHash(class)
	meets := v.classes[own] != 0
	v.classes[own] |= heldClass
	for ancestor := range a.normalizer().h.Ancestors(class) {
		h := classHash(ancestor)
		meets = meets || v.classes[h]&heldClass != 0
		v.classes[h] |= heldBelow
	}
	return meets
}

func (v *joinedValues) takes(a *Arena, x Type) bool {
	k := a.nodes[x.id].kind
	if k == KindNamed {
		if v.meetsClass(a, x.Class()) || v.present&meets[k] != 0 {
			return false
		}
		v.present |= 1 << k
		a.scratch = append(a.scratch, x.id)
		return true
	}
	if !heldLiterals.has(k) {
		return false
	}
	h := a.valueHash(x.id)
	id, known := v.ids[h]
	if known {
		return id == x.id
	}
	v.ids[h] = x.id
	if v.present&meets[k] != 0 {
		return false
	}
	v.present |= 1 << k
	a.scratch = append(a.scratch, x.id)
	return true
}

func (v *joinedValues) survey(a *Arena, j joining) {
	v.present, v.shapes = 0, 0
	for _, id := range a.scratch[j.mark:] {
		n := &a.nodes[id]
		v.present |= 1 << n.kind
		if n.kind == KindShape && n.d > 0 && n.flags&flagTemplate == 0 {
			v.shapes++
		}
	}
}

func classHash(class string) uint64 {
	h := uint64(0)
	for _, c := range []byte(class) {
		h = mix(h, uint64(token.LowerASCII(c)))
	}
	return h
}

func (a *Arena) valueHash(id ID) uint64 {
	n := a.nodes[id]
	if n.kind != KindEnumCase && n.kind != KindClassStringLit {
		return uint64(id)
	}
	h := mix(classHash(a.str(n.a, n.b)), uint64(n.kind))
	if n.kind == KindEnumCase {
		h = mix(h, uint64(n.c)|uint64(n.d)<<halfWord)
	}
	return h
}
