package types

import "github.com/stubbedev/phpkit/token"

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

type joinedValues struct {
	ids     map[uint64]ID
	present kindSet
	shapes  int
}

func (a *Arena) insertMany(j joining, ts []Type, held int) {
	joined := joinedValues{ids: a.valueIDs}
	outlines := a.outlines
	a.valueIDs, a.outlines = nil, nil
	if joined.ids == nil {
		joined.ids, outlines = map[uint64]ID{}, map[ID]shapeOutline{}
	}
	j.outlines = outlines
	for _, id := range a.scratch[j.mark:] {
		if heldLiterals.has(a.nodes[id].kind) {
			joined.ids[a.valueHash(id)] = id
		}
	}
	joined.survey(a, j)
	for i, t := range ts {
		if i == held {
			continue
		}
		for at := range t.NumAtoms() {
			x := a.Import(t.Atom(at))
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
	clear(outlines)
	a.valueIDs, a.outlines = joined.ids, outlines
}

func (v *joinedValues) takes(a *Arena, x Type) bool {
	k := a.nodes[x.id].kind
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

func (a *Arena) valueHash(id ID) uint64 {
	n := a.nodes[id]
	if n.kind != KindEnumCase && n.kind != KindClassStringLit {
		return uint64(id)
	}
	h := mix(0, uint64(n.kind))
	for _, c := range []byte(a.str(n.a, n.b)) {
		h = mix(h, uint64(token.LowerASCII(c)))
	}
	if n.kind == KindEnumCase {
		h = mix(h, uint64(n.c)|uint64(n.d)<<halfWord)
	}
	return h
}
