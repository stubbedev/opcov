package types

import (
	"cmp"
	"slices"
)

const (
	unionShapesLimit = 16
	arrayCountLimit  = 256
)

func (a *Arena) capShapes(j joining) {
	if a.shapeCount(a.scratch[j.mark:]) <= unionShapesLimit {
		return
	}
	for _, step := range [...]func(*Arena, joining){(*Arena).mergeSameKeys, (*Arena).foldSharedKeys, (*Arena).degradeShapes} {
		step(a, j)
		if a.withinShapeLimits(a.scratch[j.mark:]) {
			return
		}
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
	values := 0
	for _, id := range ids {
		a.Type(id).Walk(func(t Type) bool {
			if t.Kind() == KindShape {
				values += t.Len()
			}
			return values <= arrayCountLimit
		})
	}
	return values <= arrayCountLimit
}

func (a *Arena) takeShapes(j joining, take func(Type) bool) []Type {
	var shapes []Type
	kept := a.scratch[:j.mark]
	for _, id := range a.scratch[j.mark:] {
		if t := a.Type(id); t.Kind() == KindShape && !HasTemplate(t) && take(t) {
			shapes = append(shapes, t)
			continue
		}
		kept = append(kept, id)
	}
	a.scratch = kept
	return shapes
}

func (a *Arena) restore(j joining, ts ...Type) {
	for _, t := range ts {
		a.insert(j, t)
	}
}

func (a *Arena) mergeSameKeys(j joining) {
	shapes := a.takeShapes(j, func(Type) bool { return true })
	slices.SortStableFunc(shapes, compareKeys)
	for len(shapes) > 0 {
		n := 1
		for n < len(shapes) && compareKeys(shapes[0], shapes[n]) == 0 {
			n++
		}
		merged := shapes[0]
		for _, shape := range shapes[1:n] {
			merged = a.mergeShapes(merged, shape)
		}
		a.insert(j, a.widenValues(merged))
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
	shapes := a.takeShapes(j, func(t Type) bool { return requiredItems(t) > 0 })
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
	shapes := a.takeShapes(j, func(t Type) bool { return t.Len() > 0 })
	if len(shapes) == 0 {
		return
	}
	var key, value Type
	list := true
	for _, shape := range shapes {
		k, v := a.arrayParams(a.Generalize(shape))
		key, value, list = a.Union(key, k), a.Widen(value, v), list && shape.IsList()
	}
	if list {
		a.insert(j, a.List(value, OversizedSize))
		return
	}
	a.insert(j, a.Array(key, value, OversizedSize))
}
