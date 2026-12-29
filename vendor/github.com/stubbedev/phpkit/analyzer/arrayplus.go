package analyzer

import "github.com/stubbedev/phpkit/types"

func itemized(t types.Type) bool { return types.KeyedShape(t) && t.Len() > 0 }

func (a *Analyzer) arrayPlus(l, r types.Type) types.Type {
	ar := a.arena
	if a.features&FeatureSealShapes != 0 && a.allOf(l, itemized) && !a.allOf(r, types.KeyedShape) {
		rest := types.ShapeSpec{Unsealed: true}
		rest.RestKey, rest.RestValue = a.keyValue(r)
		r = ar.Shape(rest)
	}
	if l.Kind() == types.KindList && a.allOf(r, itemized) {
		if plus, ok := a.check.ShapePlus(ar, a.openList(l), r); ok {
			return a.listedIf(plus, a.allOf(r, types.Type.IsList))
		}
	}
	if plus, ok := a.check.ShapePlus(ar, l, r); ok {
		return plus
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

func (a *Analyzer) listedIf(array types.Type, lists bool) types.Type {
	if !lists {
		return array
	}
	return a.arena.Map(array, func(atom types.Type) (types.Type, bool) {
		spec := atom.Spec()
		spec.List = true
		return a.arena.Shape(spec), true
	})
}

// openList gives a list as a shape of its first item, which a non-empty one has, and any
// number of further items.
func (a *Analyzer) openList(list types.Type) types.Type {
	ar := a.arena
	key, value := a.keyValue(list)
	open := types.ShapeSpec{Unsealed: true, RestKey: key, RestValue: value}
	if nonEmptyArray(list) {
		open.Items = []types.Type{ar.ShapeItem(ar.IntLit(0), value, false)}
	}
	return ar.Shape(open)
}

func (a *Analyzer) partlyArrayPlus(l, r types.Type) types.Type {
	if a.allOf(l, isArray) || a.allOf(r, isArray) {
		return a.arena.MixedArray(sizeOf(a.allOf(l, nonEmptyArray) || a.allOf(r, nonEmptyArray)))
	}
	return types.Type{}
}

func (a *Analyzer) mixedArrayPlus(other types.Type) types.Type {
	if a.allOf(other, isArray) {
		return a.arena.MixedArray(sizeOf(a.allOf(other, nonEmptyArray)))
	}
	return types.Type{}
}
