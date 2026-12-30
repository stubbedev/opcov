package types

import "slices"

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
	classes *lineages
	joins   shapeIndex
	present kindSet
	parted  bool
	shapes  int
}

// insertMany adds the atoms of all but the held type, which has a number, and
// gives the lineages of the classes of the joined one.
func (a *Arena) insertMany(j joining, ts []Type, held int, of ID) *lineages {
	j.outlined = true
	if gathered := a.joinAlikeShapes(j, ts, held); len(gathered) > 0 {
		ts = withoutTypes(ts, gathered)
	}
	joined := joinedValues{ids: a.valueIDs, classes: a.lineages, joins: a.shapeJoins}
	a.valueIDs, a.lineages, a.shapeJoins = nil, nil, shapeIndex{}
	if joined.ids == nil {
		joined.ids, joined.joins = map[uint64]ID{}, newShapeIndex()
	}
	if joined.classes == nil {
		joined.classes = newLineages()
	}
	for _, id := range a.scratch[j.mark:] {
		if heldLiterals.has(a.nodes[id].kind) {
			joined.ids[a.valueHash(id)] = id
		}
	}
	joined.classes.holdAll(a, of, a.scratch[j.mark:])
	a.joinClassStrings(j, ts, held)
	taken := a.joinLacking(j, ts, held)
	joined.survey(a, j)
	for i, t := range ts {
		if i == held {
			continue
		}
		for at := range t.NumAtoms() {
			x := a.Import(t.Atom(at))
			if joinsClassString(x) || taken.has(x.Kind()) && !HasTemplate(x) {
				continue
			}
			if !joined.takes(a, j, x) {
				a.insert(j, x)
				joined.survey(a, j)
			}
			if joined.shapes > shapesJoined {
				a.degradeShapes(j)
				joined.survey(a, j)
			}
		}
	}
	clear(joined.ids)
	joined.joins.reset()
	a.valueIDs, a.shapeJoins = joined.ids, joined.joins
	return joined.classes
}

func joinsClassString(t Type) bool {
	return t.Kind() == KindClassString && !HasTemplate(t) && !t.Of().IsNil()
}

// gather hands every atom to take, and leaves those out of the held ones that it
// takes.
func (a *Arena) gather(j joining, ts []Type, held int, take func(Type) bool) {
	for i, t := range ts {
		if i == held {
			continue
		}
		for at := range t.NumAtoms() {
			take(t.Atom(at))
		}
	}
	kept := a.scratch[:j.mark]
	for _, id := range a.scratch[j.mark:] {
		if !take(a.Type(id)) {
			kept = append(kept, id)
		}
	}
	a.scratch = kept
}

// joinClassStrings adds the strings that name classes as one for each filter,
// for they join into one: adding them singly rebuilds it for each.
func (a *Arena) joinClassStrings(j joining, ts []Type, held int) {
	var of [numClassFilters + 1][]Type
	a.gather(j, ts, held, func(t Type) bool {
		if !joinsClassString(t) {
			return false
		}
		of[t.Filter()] = append(of[t.Filter()], a.Import(t.Of()))
		return true
	})
	for filter, classes := range of {
		if len(classes) > 0 {
			a.insert(j, a.ClassString(ClassFilter(filter), a.Union(classes...)))
		}
	}
}

// lacksMany tells whether t is any object, or any value, but for some types.
func lacksMany(t Type) bool {
	return !HasTemplate(t) && !t.Subtracted().IsNil() && t.Subtracted().NumAtoms() > searchedAtoms &&
		(t.Kind() == KindObject || t.Mixed() == MixedAny || t.Mixed() == MixedNonNull)
}

func (a *Arena) lacking(j joining, ts []Type) Type {
	for _, id := range a.scratch[j.mark:] {
		if t := a.Type(id); lacksMany(t) {
			return t
		}
	}
	for _, t := range ts {
		for at := range t.NumAtoms() {
			if atom := t.Atom(at); lacksMany(atom) {
				return a.Import(atom)
			}
		}
	}
	return Type{}
}

// joinLacking adds what lacks many types and the literals, cases and classes
// that join with it as one: each of them added singly goes through all it lacks.
// It gives the kinds it added.
func (a *Arena) joinLacking(j joining, ts []Type, held int) kindSet {
	whole := a.lacking(j, ts)
	if whole.IsNil() {
		return 0
	}
	joins, join := heldLiterals|kinds(KindNamed), a.mixedBeside
	if whole.Kind() == KindObject {
		joins, join = joins&merges[KindObject], a.objectBeside
	}
	var beside []Type
	a.gather(j, ts, held, func(t Type) bool {
		if !joins.has(t.Kind()) || HasTemplate(t) {
			return t.a == a && t.id == whole.id
		}
		beside = append(beside, a.Import(t))
		return true
	})
	if len(beside) > 0 {
		whole, _ = join(whole, a.UnionExactly(beside...))
	}
	a.insert(j, whole)
	return joins
}

func (v *joinedValues) takes(a *Arena, j joining, x Type) bool {
	k := a.nodes[x.id].kind
	if k == KindShape {
		return v.takesShape(a, j, x)
	}
	if classesOnly(x) {
		v.classes.trace(a.normalizer().h, x)
		related := v.classes.meets()
		v.classes.holdOwn(a.normalizer().h, x)
		if related || v.parted || v.present&meets[KindNamed]&^kinds(KindIntersection, KindNamed) != 0 {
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

func (v *joinedValues) takesShape(a *Arena, j joining, x Type) bool {
	if j.emptyShape || v.present&meets[KindShape] != 0 {
		return false
	}
	for again := true; again; {
		candidates, few := v.joins.candidates(a, x.id)
		if !few || a.nodes[x.id].kind != KindShape {
			a.insert(j, x)
			v.survey(a, j)
			return true
		}
		x, again = v.joinAmong(a, j, candidates, x)
	}
	return true
}

// joinAmong joins the shape with those of the held ones it may join with.
func (v *joinedValues) joinAmong(a *Arena, j joining, candidates []ID, x Type) (Type, bool) {
	among := j
	among.mark = len(a.scratch)
	a.scratch = append(a.scratch, candidates...)
	x, again := a.join(among, x)
	left := a.scratch[among.mark:]
	a.scratch = a.scratch[:among.mark]
	next := 0
	for _, id := range candidates {
		if next < len(left) && left[next] == id {
			next++
			continue
		}
		if kept := slices.Index(left, id); kept >= 0 {
			next = kept + 1
			continue
		}
		at := j.mark + slices.Index(a.scratch[j.mark:], id)
		a.scratch = slices.Delete(a.scratch, at, at+1)
		v.joins.drop(id)
		if a.nodes[id].joinsShapes() {
			v.shapes--
		}
	}
	for _, id := range left {
		if !v.joins.holds(id) {
			a.scratch = append(a.scratch, id)
			v.holds(a, id)
		}
	}
	return x, again
}

func (v *joinedValues) survey(a *Arena, j joining) {
	v.present, v.parted, v.shapes = 0, false, 0
	v.joins.surveys++
	for _, id := range a.scratch[j.mark:] {
		v.holds(a, id)
	}
	v.joins.dropUnsurveyed()
}

func (v *joinedValues) holds(a *Arena, id ID) {
	n := &a.nodes[id]
	v.present |= 1 << n.kind
	v.parted = v.parted || n.kind == KindIntersection && !classesOnly(a.Type(id))
	if n.kind == KindShape && n.d > 0 {
		v.joins.add(a, id)
	}
	if n.joinsShapes() {
		v.shapes++
	}
}

func (n *node) joinsShapes() bool {
	return n.kind == KindShape && n.d > 0 && n.flags&flagTemplate == 0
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
