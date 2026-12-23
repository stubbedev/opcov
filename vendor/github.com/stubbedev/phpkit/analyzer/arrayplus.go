package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/types"
)

const shapePlusLimit = 256

func keyedShape(t types.Type) bool {
	return t.Kind() == types.KindShape && (!t.Unsealed() || !t.IsList())
}

func itemized(t types.Type) bool { return keyedShape(t) && t.Len() > 0 }

func (a *Analyzer) arrayPlus(l, r types.Type) types.Type {
	ar := a.arena
	if a.features&FeatureSealShapes != 0 && a.allOf(l, itemized) && !a.allOf(r, keyedShape) {
		rest := types.ShapeSpec{Unsealed: true}
		rest.RestKey, rest.RestValue = a.keyValue(r)
		r = ar.Shape(rest)
	}
	if a.allOf(l, keyedShape) && a.allOf(r, keyedShape) && l.NumAtoms()+r.NumAtoms() < shapePlusLimit {
		mark := len(a.typeBuf)
		defer func() { a.typeBuf = a.typeBuf[:mark] }()
		for right := range r.Atoms() {
			for left := range l.Atoms() {
				a.typeBuf = append(a.typeBuf, a.shapePlus(left, right))
			}
		}
		return ar.Union(a.typeBuf[mark:]...)
	}
	kl, vl := a.keyValue(l)
	kr, vr := a.keyValue(r)
	size := types.MaybeEmpty
	if a.allOf(l, nonEmptyArray) || a.allOf(r, nonEmptyArray) {
		size = types.NonEmptySize
	}
	if a.allOf(l, types.Type.IsList) && a.allOf(r, types.Type.IsList) {
		return ar.List(ar.Union(vl, vr), size)
	}
	return ar.Array(ar.Union(kl, kr), ar.Union(vl, vr), size)
}

func addable(atom types.Type) bool {
	return isArray(atom) || isNumber(atom) || isBoolean(atom) || isString(atom)
}

func (a *Analyzer) partlyArrayPlus(l, r types.Type) types.Type {
	if a.allOf(l, isArray) || a.allOf(r, isArray) {
		size := types.MaybeEmpty
		if a.allOf(l, nonEmptyArray) || a.allOf(r, nonEmptyArray) {
			size = types.NonEmptySize
		}
		return a.arena.MixedArray(size)
	}
	if !a.allOf(l, addable) || !a.allOf(r, addable) {
		return a.arena.Mixed(types.MixedAny)
	}
	return a.arena.Union(l, r)
}

func (a *Analyzer) mixedArrayPlus(other types.Type) types.Type {
	switch {
	case a.allOf(other, isArray):
		return a.arena.MixedArray(sizeOf(a.allOf(other, nonEmptyArray)))
	case a.allOf(other, addable):
		return other
	}
	return types.Type{}
}

func (a *Analyzer) shapePlus(left, right types.Type) types.Type {
	ar := a.arena
	spec := left.Spec()
	items := slices.Clone(spec.Items)
	rightItems := slices.Collect(right.Elems())
	for i, item := range items {
		if !item.Optional() {
			continue
		}
		at := slices.IndexFunc(rightItems, func(other types.Type) bool { return types.Equal(other.Key(), item.Key()) })
		if at < 0 {
			items[i] = a.orRest(right, item)
			continue
		}
		other := rightItems[at]
		items[i] = ar.ShapeItem(item.Key(), ar.Union(item.Value(), other.Value()), other.Optional())
	}
	for _, other := range rightItems {
		if !slices.ContainsFunc(spec.Items, func(item types.Type) bool { return types.Equal(item.Key(), other.Key()) }) {
			items = append(items, a.orRest(left, other))
		}
	}
	plus := types.ShapeSpec{Items: items, NonEmpty: left.NonEmpty() || right.NonEmpty(), Unsealed: left.Unsealed() || right.Unsealed()}
	switch {
	case !left.Unsealed():
		plus.RestKey, plus.RestValue = right.Key(), right.Value()
	case !right.Unsealed():
		plus.RestKey, plus.RestValue = left.Key(), left.Value()
	default:
		plus.RestKey, plus.RestValue = a.withRest(left, right.Key(), right.Value())
	}
	return ar.Shape(plus)
}

func (a *Analyzer) orRest(shape, item types.Type) types.Type {
	if !shape.Unsealed() || !a.unsetsKey(a.orArrayKey(shape.Key()), item.Key()) {
		return item
	}
	return a.arena.ShapeItem(item.Key(), a.arena.Union(a.orMixed(shape.Value()), item.Value()), item.Optional())
}

func (a *Analyzer) withRest(shape, key, value types.Type) (types.Type, types.Type) {
	if shape.Value().IsNil() || value.IsNil() {
		return types.Type{}, types.Type{}
	}
	return a.arena.Union(shape.Key(), key), a.arena.Union(shape.Value(), value)
}
