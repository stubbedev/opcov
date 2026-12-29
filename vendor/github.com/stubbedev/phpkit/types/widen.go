package types

import (
	"cmp"
	"slices"
	"strings"
)

const (
	unionShapesLimit  = 16
	unionGenericLimit = 16
	arrayCountLimit   = 256

	// itemWeight is what an item of a shape weighs at least, with its key and value.
	itemWeight = 3
)

// Widen gives a Union that stays small, for a value that grows in a loop.
func (a *Arena) Widen(ts ...Type) Type {
	defer a.Relate().Done()
	u := a.capGeneric(a.Union(ts...))
	if !hasArrays(u) {
		return u
	}
	mark := len(a.scratch)
	defer a.truncate(mark)
	a.takeAtoms(a.Import(u))
	if a.withinShapeLimits(a.scratch[mark:]) {
		return u
	}
	alone := len(ts) == 1 && ts[0].a == a
	if alone {
		if capped, ok := a.capped[ts[0].id]; ok {
			return a.Type(capped)
		}
	}
	j := joining{mark: mark, emptyShape: holdsEmptyShape(u), outlined: true}
	a.capGeneralArrays(j, ts)
	a.capShapes(j)
	out := a.unionOf(a.scratch[mark:], u, u)
	if alone {
		if a.capped == nil {
			a.capped = map[ID]ID{}
		}
		a.capped[ts[0].id] = out.id
	}
	return out
}

func (a *Arena) capGeneralArrays(j joining, joined []Type) {
	arrays := a.takeAtomsThat(j, func(t Type) bool { return generalArrays.has(t.Kind()) })
	if len(arrays) == 0 {
		return
	}
	merged := arrays[0]
	for _, array := range arrays[1:] {
		merged = a.mergeArrays(merged, array)
	}
	if !slices.ContainsFunc(joined, func(t Type) bool { return holdsAtom(t, merged) }) {
		merged = a.withArrayValue(merged, a.Widen(merged.Value()))
	}
	a.insert(j, merged)
}

func (a *Arena) capGeneric(u Type) Type {
	if u.NumAtoms() <= unionGenericLimit {
		return u
	}
	generic := 0
	for i := range u.NumAtoms() {
		if isGeneric(u.Atom(i)) {
			generic++
		}
	}
	if generic <= unionGenericLimit {
		return u
	}
	mark := len(a.scratch)
	defer a.truncate(mark)
	a.takeAtoms(a.Import(u))
	j := joining{mark: mark}
	objects := a.takeAtomsThat(j, isGeneric)
	for len(objects) > 0 {
		merged, rest := objects[0], objects[:0]
		for _, object := range objects[1:] {
			if sameGeneric(merged, object) {
				merged = a.mergeArguments(merged, object, a.Widen)
			} else {
				rest = append(rest, object)
			}
		}
		a.insert(j, merged)
		objects = rest
	}
	return a.unionOf(a.scratch[mark:], u, u)
}

func isGeneric(t Type) bool { return t.Kind() == KindNamed && t.Len() > 0 }

func sameGeneric(x, y Type) bool {
	return strings.EqualFold(x.Class(), y.Class()) && x.Late() == y.Late() && x.Len() == y.Len()
}

func hasArrays(t Type) bool {
	for i := range t.NumAtoms() {
		if arrayKinds.has(t.Atom(i).Kind()) {
			return true
		}
	}
	return false
}

func (a *Arena) capShapes(j joining) {
	for _, step := range [...]func(*Arena, joining){(*Arena).mergeSameKeys, (*Arena).foldSharedKeys, (*Arena).degradeShapes} {
		if a.withinShapeLimits(a.scratch[j.mark:]) {
			return
		}
		step(a, j)
	}
}

func (a *Arena) shapeCount(ids []ID) int {
	n := 0
	for _, id := range ids {
		t := a.Type(id)
		if t.Kind() != KindShape {
			continue
		}
		n++
		if t.IsList() {
			n += t.Len() - requiredItems(t)
		}
	}
	return n
}

func (a *Arena) withinShapeLimits(ids []ID) bool {
	if a.shapeCount(ids) > unionShapesLimit {
		return false
	}
	weight, items := 0, 0
	for _, id := range ids {
		weight += int(a.nodes[id].weight)
	}
	if weight <= itemWeight*arrayCountLimit {
		return true
	}
	for _, id := range ids {
		items += a.shapeItems(id)
	}
	return items <= arrayCountLimit
}

// ShapeItems counts the items of the shapes in a type, up to the first that are too
// many to keep.
func (a *Arena) ShapeItems(t Type) int { return a.shapeItems(a.own(t)) }

func (a *Arena) shapeItems(id ID) int {
	t := a.Type(id)
	if t.IsNil() {
		return 0
	}
	heavy := t.n().weight > itemWeight*arrayCountLimit
	if heavy {
		if items, known := a.itemsHeld[id]; known {
			return items
		}
	}
	a.passed++
	items := 0
	if t.Kind() == KindShape {
		items = t.Len()
	}
	for child := range t.children(everyPart) {
		if items > arrayCountLimit {
			break
		}
		items += a.shapeItems(child.id)
	}
	if heavy {
		if a.itemsHeld == nil {
			a.itemsHeld = map[ID]int{}
		}
		a.itemsHeld[id] = items
	}
	return items
}

func (a *Arena) takeAtomsThat(j joining, take func(Type) bool) []Type {
	var taken []Type
	kept := a.scratch[:j.mark]
	for _, id := range a.scratch[j.mark:] {
		if t := a.Type(id); take(t) {
			taken = append(taken, t)
			continue
		}
		kept = append(kept, id)
	}
	a.scratch = kept
	return taken
}

func (a *Arena) restore(j joining, ts ...Type) {
	for _, t := range ts {
		a.insert(j, t)
	}
}

func (a *Arena) mergeSameKeys(j joining) {
	shapes := a.takeAtomsThat(j, func(t Type) bool { return t.Kind() == KindShape })
	slices.SortStableFunc(shapes, compareKeys)
	for len(shapes) > 0 {
		n := 1
		for n < len(shapes) && compareKeys(shapes[0], shapes[n]) == 0 {
			n++
		}
		merged := shapes[0]
		if n > 1 {
			for _, shape := range shapes[1:n] {
				merged = a.mergeShapes(merged, shape)
			}
			merged = a.widenValues(merged)
		}
		a.insert(j, merged)
		shapes = shapes[n:]
	}
}

func (a *Arena) widenValues(shape Type) Type {
	spec := shape.Spec()
	for i, item := range spec.Items {
		spec.Items[i] = a.ShapeItem(item.Key(), a.Widen(item.Value()), item.Optional())
	}
	return a.Shape(spec)
}

func compareKeys(x, y Type) int {
	if c := cmp.Compare(boolOrder(x.IsList()), boolOrder(y.IsList())); c != 0 {
		return c
	}
	if c := cmp.Compare(x.Len(), y.Len()); c != 0 {
		return c
	}
	for at := range x.Len() {
		ix, iy := x.At(at), y.At(at)
		if c := Compare(ix.Key(), iy.Key()); c != 0 {
			return c
		}
		if c := cmp.Compare(boolOrder(ix.Optional()), boolOrder(iy.Optional())); c != 0 {
			return c
		}
	}
	return 0
}

func boolOrder(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (a *Arena) foldSharedKeys(j joining) {
	shapes := a.takeAtomsThat(j, func(t Type) bool { return t.Kind() == KindShape && t.NonEmpty() })
	if len(shapes) == 0 {
		return
	}
	merged, largest := shapes[0], shapes[0].Len()
	for _, shape := range shapes[1:] {
		merged, largest = a.mergeShapes(merged, shape), max(largest, shape.Len())
	}
	merged = a.widenValues(merged)
	mark := len(a.scratch)
	a.scratch = append(a.scratch, a.scratch[j.mark:]...)
	a.scratch = append(a.scratch, merged.id)
	fits := a.withinShapeLimits(a.scratch[mark:])
	a.scratch = a.scratch[:mark]
	if len(shapes) > 1 && requiredItems(merged) == 0 && largest < merged.Len() || !fits {
		a.restore(j, shapes...)
		return
	}
	a.insert(j, merged)
}

func (a *Arena) degradeShapes(j joining) {
	shapes := a.takeAtomsThat(j, func(t Type) bool { return t.Kind() == KindShape && !IsEmptyShape(t) })
	if len(shapes) == 0 {
		return
	}
	var key, value Type
	list := true
	for _, shape := range shapes {
		k, v := a.shapeParams(shape)
		key, value, list = a.Union(key, a.Generalize(k)), a.Widen(value, a.generalScalars(v)), list && shape.IsList()
	}
	degraded := a.Array(key, value, OversizedSize)
	if list {
		degraded = a.CountingLike(a.List(value, OversizedSize), shapes...)
	}
	if slices.ContainsFunc(shapes, func(t Type) bool { return !t.NonEmpty() }) {
		degraded = a.possiblyEmptyArray(degraded)
	}
	a.insert(j, degraded)
}

func (a *Arena) generalScalars(t Type) Type {
	return a.MapWider(t, func(atom Type) (Type, bool) {
		if arrayKinds.has(atom.Kind()) {
			return atom, true
		}
		return a.generalized(atom)
	})
}
