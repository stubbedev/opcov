package types

import (
	"cmp"
	"slices"

	"github.com/stubbedev/phpkit/internal/nearest"
)

func ordersKeys(shape Type) bool { return shape.KeyOrderKnown() && shape.Len() > 1 && !shape.IsList() }

func sharesKeyOrder(x, y Type) bool {
	if !x.KeyOrderKnown() || !y.KeyOrderKnown() {
		return false
	}
	if x.IsList() && y.IsList() {
		return true
	}
	last := -1
	for item := range x.Elems() {
		at, ok := keyPosition(y, item.Key(), last+1)
		if !ok {
			continue
		}
		if at < last {
			return false
		}
		last = at
	}
	return true
}

func keyPosition(shape, key Type, near int) (int, bool) {
	at := nearest.Index(shape.Len(), near, func(at int) bool { return Equal(shape.At(at).Key(), key) })
	return at, at >= 0
}

func listsKeys(shape Type, items []Type) bool {
	near := 0
	for _, item := range items {
		at, ok := keyPosition(shape, item.Key(), near)
		if !ok {
			return false
		}
		near = at + 1
	}
	return true
}

func interleavedKeys(x, y Type) []Type {
	keys := make([]Type, 0, x.Len()+y.Len())
	for i, j := 0, 0; i < x.Len() || j < y.Len(); {
		if i < x.Len() {
			if key := x.At(i).Key(); !holdsKey(y, key, j) {
				keys, i = append(keys, key), i+1
				continue
			}
		}
		if j < y.Len() {
			if key := y.At(j).Key(); !holdsKey(x, key, i) {
				keys, j = append(keys, key), j+1
				continue
			}
		}
		keys, i, j = append(keys, x.At(i).Key()), i+1, j+1
	}
	return keys
}

func holdsKey(shape, key Type, near int) bool {
	_, ok := keyPosition(shape, key, near)
	return ok
}

type orderedItem struct {
	item Type
	at   int
}

func inKeyOrder(items, keys []Type) {
	if followsKeys(items, keys) {
		return
	}
	order := make([]orderedItem, len(items))
	near := 0
	for i, item := range items {
		at := keyIn(keys, item.Key(), near)
		order[i], near = orderedItem{item, at}, at+1
	}
	slices.SortStableFunc(order, func(p, q orderedItem) int { return cmp.Compare(p.at, q.at) })
	for i, o := range order {
		items[i] = o.item
	}
}

func followsKeys(items, keys []Type) bool {
	next := 0
	for _, item := range items {
		at := keyIn(keys, item.Key(), next)
		if at < next {
			return false
		}
		next = at + 1
	}
	return true
}

func keyIn(keys []Type, key Type, near int) int {
	return nearest.Index(len(keys), near, func(at int) bool { return Equal(keys[at], key) })
}

func shapeKeys(shape Type) []Type {
	keys := make([]Type, 0, shape.Len())
	for item := range shape.Elems() {
		keys = append(keys, item.Key())
	}
	return keys
}
