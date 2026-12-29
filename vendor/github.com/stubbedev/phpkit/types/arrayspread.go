package types

// Item gives the type of the item at key, and mixed where the array does not tell it.
func (a *Arena) Item(array, key Type) Type {
	if array.IsNil() || key.IsNil() {
		return a.Mixed(MixedAny)
	}
	if item, ok := a.offset(array, key); ok {
		return item
	}
	return a.Mixed(MixedAny)
}

// Spread gives the type of [...$array, ...$spread].
func (a *Arena) Spread(array, spread Type) Type {
	if array.IsNil() || spread.IsNil() || !allAtoms(array, isArray) || !allAtoms(spread, isArray) {
		return a.MixedArray(MaybeEmpty)
	}
	if shape, ok := a.spreadShape(array, spread); ok {
		return shape
	}
	keys := len(a.parts)
	defer a.drop(keys)
	for _, t := range [...]Type{array, spread} {
		for atom := range t.Atoms() {
			key, _ := a.arrayParams(atom)
			a.parts = append(a.parts, a.Map(key, a.renumbered))
		}
	}
	key := a.Union(a.parts[keys:]...)
	values := len(a.parts)
	for _, t := range [...]Type{array, spread} {
		for atom := range t.Atoms() {
			_, value := a.arrayParams(atom)
			a.parts = append(a.parts, value)
		}
	}
	value := a.Union(a.parts[values:]...)
	filled := size(allAtoms(array, Type.NonEmpty) || allAtoms(spread, Type.NonEmpty))
	if allAtoms(array, Type.IsList) && allAtoms(spread, Type.IsList) {
		return a.List(value, filled)
	}
	return a.Array(key, value, filled)
}

func (a *Arena) renumbered(key Type) (Type, bool) {
	if intKinds.has(key.Kind()) {
		return a.Int(), true
	}
	return key, true
}

func (a *Arena) spreadShape(array, spread Type) (Type, bool) {
	if !wholeShape(array) || !wholeShape(spread) || array.Len()+spread.Len() > ShapeLimit {
		return Type{}, false
	}
	mark := len(a.parts)
	defer a.drop(mark)
	list, next := true, int64(0)
	for item := range array.Elems() {
		key := item.Key()
		if key.Kind() == KindIntLit {
			if key.IntValue() < 0 {
				return Type{}, false
			}
			list = list && key.IntValue() == next
			next = max(next, key.IntValue()+1)
		} else {
			list = false
		}
		a.parts = append(a.parts, item)
	}
	for item := range spread.Elems() {
		if item.Key().Kind() == KindIntLit {
			a.parts = append(a.parts, a.ShapeItem(a.IntLit(next), item.Value(), false))
			next++
			continue
		}
		list = false
		if at := itemKeyed(a.parts[mark:], item.Key()); at >= 0 {
			a.parts[mark+at] = item
			continue
		}
		a.parts = append(a.parts, item)
	}
	items := a.parts[mark:]
	return a.Shape(ShapeSpec{Items: items, List: list && len(items) > 0}), true
}

func wholeShape(t Type) bool {
	if t.Kind() != KindShape || t.Unsealed() || !t.KeyOrderKnown() {
		return false
	}
	for item := range t.Elems() {
		if item.Optional() || !item.Key().is(literalKeys) {
			return false
		}
	}
	return true
}

func itemKeyed(items []Type, key Type) int {
	for i, item := range items {
		if Equal(item.Key(), key) {
			return i
		}
	}
	return -1
}
