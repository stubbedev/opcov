package types

import "slices"

// NextKey gives what appending to a sealed shape or a list may add as key, or nil where
// its items tell. PHP keeps counting from the greatest key an array ever had, also when
// that item is gone.
func (t Type) NextKey() Type {
	switch {
	case t.Kind() == KindList && t.has(flagCountsOn):
		return t.a.Int()
	case t.Kind() == KindShape && !t.Unsealed():
		return t.child(t.n().a)
	}
	return Type{}
}

// CountingLike gives a list that may be one of others, whose items may not tell what
// appending to it adds.
func (a *Arena) CountingLike(list Type, others ...Type) Type {
	if !slices.ContainsFunc(others, func(other Type) bool { return !allAtoms(other, countsFromItems) }) {
		return list
	}
	n := *a.Import(list).n()
	n.flags |= flagCountsOn
	return a.add(n)
}

// withNextKeys gives a shape that holds another one with what appending to either adds.
func (a *Arena) withNextKeys(container, x Type) Type {
	if container.Unsealed() || countsFromItems(container) && countsFromItems(x) {
		return container
	}
	spec := container.Spec()
	spec.NextKey = a.NextKeys(container, x)
	return a.Shape(spec)
}

// tellsNextKey tells whether a next key is any news beside the items of a shape.
func tellsNextKey(next Type, items []Type) bool {
	if next.IsNil() {
		return false
	}
	told := int64(0)
	for _, item := range items {
		if key := item.Key(); !item.Optional() && key.Kind() == KindIntLit {
			told = max(told, key.IntValue()+1)
		}
	}
	return !allAtoms(next, func(atom Type) bool {
		return atom.Kind() == KindNull || atom.Kind() == KindIntLit && atom.IntValue() <= told
	})
}

// NextKeys joins the next keys of arrays, null for those whose items tell theirs. It is
// nil where all do.
func (a *Arena) NextKeys(arrays ...Type) Type {
	var next Type
	told := true
	for _, array := range arrays {
		for atom := range array.Atoms() {
			if counted := atom.NextKey(); !counted.IsNil() {
				next, told = a.Union(next, counted), false
				continue
			}
			next = a.Union(next, a.Null())
		}
	}
	if told {
		return Type{}
	}
	return next
}

// countsFromItems tells whether the items of an array tell what appending to it adds.
func countsFromItems(array Type) bool { return array.NextKey().IsNil() }

// EveryKey adds the keys an array may have had to those it has, as what holds only the
// kind of its keys has to tell what comes after them.
func (a *Arena) EveryKey(array, key Type) Type {
	next := a.NextKeys(array)
	if next.IsNil() {
		return key
	}
	return a.Union(key, a.Map(next, func(atom Type) (Type, bool) {
		switch atom.Kind() {
		case KindIntLit:
			return a.IntLit(atom.IntValue() - 1), true
		case KindNull:
			return a.Never(), true
		}
		return atom, true
	}))
}
