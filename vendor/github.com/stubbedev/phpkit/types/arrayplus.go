package types

// ShapeLimit is how wide a shape is made from others before it becomes a plain array.
const ShapeLimit = 256

func KeyedShape(t Type) bool {
	return t.Kind() == KindShape && (!t.Unsealed() || !t.IsList())
}

// ArrayPlus gives the type of l + r for two arrays.
func (c *Checker) ArrayPlus(a *Arena, l, r Type) (Type, bool) {
	if sum, ok := c.ShapePlus(a, l, r); ok {
		return sum, true
	}
	if l.IsNil() || r.IsNil() || !allAtoms(l, isArray) || !allAtoms(r, isArray) {
		return Type{}, false
	}
	return a.MixedArray(size(allAtoms(l, Type.NonEmpty) || allAtoms(r, Type.NonEmpty))), true
}

func isArray(t Type) bool { return arrayKinds.has(t.Kind()) }

// ShapePlus gives the type of l + r for two shapes, with every key.
func (c *Checker) ShapePlus(a *Arena, l, r Type) (Type, bool) {
	if l.IsNil() || r.IsNil() || !allAtoms(l, KeyedShape) || !allAtoms(r, KeyedShape) || l.NumAtoms()+r.NumAtoms() >= ShapeLimit {
		return Type{}, false
	}
	mark := len(a.parts)
	defer a.drop(mark)
	for right := range r.Atoms() {
		for left := range l.Atoms() {
			a.parts = append(a.parts, c.shapePlus(a, left, right))
		}
	}
	return a.Union(a.parts[mark:]...), true
}

func (c *Checker) shapePlus(a *Arena, left, right Type) Type {
	if sum, ok := a.withItemsOf(left, right); ok {
		return sum
	}
	a.passed += left.Len() + right.Len()
	items := make([]Type, 0, left.Len()+right.Len())
	elsewhere := false
	for item := range left.Elems() {
		if item.Optional() {
			if other, ok := a.ItemOf(right, item.Key()); ok {
				item, elsewhere = a.ShapeItem(item.Key(), a.Union(item.Value(), other.Value()), other.Optional()), true
			} else if c.restMayHold(right, item) {
				item, elsewhere = a.orRest(right, item), true
			}
		}
		items = append(items, item)
	}
	for other := range right.Elems() {
		if _, held := a.ItemOf(left, other.Key()); held {
			continue
		}
		if c.restMayHold(left, other) {
			other, elsewhere = a.orRest(left, other), true
		}
		items = append(items, other)
	}
	plus := ShapeSpec{
		Items: items, NonEmpty: left.NonEmpty() || right.NonEmpty(), Unsealed: left.Unsealed() || right.Unsealed(),
		UnorderedKeys: elsewhere || !left.KeyOrderKnown() || !right.KeyOrderKnown() && len(items) > left.Len()+1,
		NextKey:       left.NextKey(),
	}
	switch {
	case !plus.Unsealed:
	case !left.Unsealed():
		plus.RestKey, plus.RestValue = right.Key(), right.Value()
	case !right.Unsealed():
		plus.RestKey, plus.RestValue = left.Key(), left.Value()
	default:
		plus.RestKey, plus.RestValue = a.WithRest(left, right.Key(), right.Value())
	}
	return a.Shape(plus)
}

// withItemsOf writes what the right of two shapes has more to the left one, where
// that is known to be there, and small beside what the left one holds.
func (a *Arena) withItemsOf(left, right Type) (Type, bool) {
	if left.Len() < max(fewestGrown, right.Len()) || left.Unsealed() || right.Unsealed() || !right.KeyOrderKnown() {
		return Type{}, false
	}
	sum := left
	for item := range right.Elems() {
		held, ok := a.ItemOf(left, item.Key())
		switch {
		case ok && !held.Optional():
		case ok || item.Optional():
			return Type{}, false
		default:
			sum = a.WithItem(sum, item.Key(), item.Value())
		}
	}
	return sum, true
}

func (c *Checker) restMayHold(shape, item Type) bool {
	return shape.Unsealed() && (shape.Key().IsNil() || c.MayBeKey(shape.Key(), item.Key()))
}

func (a *Arena) orRest(shape, item Type) Type {
	rest := shape.Value()
	if rest.IsNil() {
		rest = a.Mixed(MixedAny)
	}
	return a.ShapeItem(item.Key(), a.Union(rest, item.Value()), item.Optional())
}

// WithRest gives the key and the value of the unlisted items of a shape after others of a key and
// value were added.
func (a *Arena) WithRest(shape, key, value Type) (restKey, restValue Type) {
	if shape.Value().IsNil() || value.IsNil() {
		return Type{}, Type{}
	}
	return a.Union(shape.Key(), key), a.Union(shape.Value(), value)
}

// MayBeKey tells whether key may be the key of an item with the key itemKey.
func (c *Checker) MayBeKey(key, itemKey Type) bool {
	if key.IsNil() || !allAtoms(key, func(atom Type) bool { return atom.is(literalKeys) }) {
		return !c.Disjoint(key, itemKey)
	}
	for atom := range key.Atoms() {
		if Equal(atom, itemKey) {
			return true
		}
	}
	return false
}
