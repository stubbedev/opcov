package types

import (
	"math"
	"slices"
)

const (
	fewestGrown     = 32
	fewestGrownKeys = 256
	listItself      = ID(0)
)

// grownShapes lets a shape share its list of items with the shapes that further
// items are added to, so that adding items one by one stores each of them once.
type grownShapes struct {
	lists []grownList
	keys  []grownKey
	held  int
}

// grownList is a list that several shapes start with. The hash is that of all its
// items, placed how many of them have their place as key, sequential how many of
// those are there, repeats that two have the same key, heaviest what the
// heaviest key or value weighs, and room how many more items fit behind them. All
// that is known once the list was read some times or is added to.
type grownList struct {
	indexed    bool
	repeats    bool
	reads      uint8
	heaviest   uint16
	length     uint32
	room       uint32
	placed     uint32
	sequential uint32
	hash       uint64
}

// grownKey tells where in the list from start the item with a key is, and which
// shape was made by adding it. For the list itself it tells which one it is.
type grownKey struct {
	used  bool
	start uint32
	key   ID
	at    uint32
	shape ID
}

func (g *grownShapes) reset() {
	if g.held > 0 {
		clear(g.keys)
	}
	g.lists, g.held = g.lists[:0], 0
}

func (g *grownShapes) find(start uint32, key ID) *grownKey {
	mask := len(g.keys) - 1
	for i := int(mix(uint64(start)<<halfWord|uint64(key), 0)) & mask; ; i = (i + 1) & mask {
		if k := &g.keys[i]; !k.used || k.start == start && k.key == key {
			return k
		}
	}
}

func (g *grownShapes) keep(k grownKey) {
	k.used = true
	if loadDenom*(g.held+1) > loadNumer*len(g.keys) {
		held := g.keys
		g.keys = make([]grownKey, max(fewestGrownKeys, growthFactor*len(held)))
		for _, k := range held {
			if k.used {
				*g.find(k.start, k.key) = k
			}
		}
	}
	at := g.find(k.start, k.key)
	if !at.used {
		g.held++
	}
	*at = k
}

// PartsPassed counts the parts of types gone through since the arena was made, to
// find one item of many, to write another to them, or to count them.
func (a *Arena) PartsPassed() int { return a.passed }

// TypesJoined counts the types that were given to be joined since the arena was made.
func (a *Arena) TypesJoined() int { return a.joinedOf }

// WithItem gives what writing a value to a literal key makes of a shape. An item that
// may have been absent is then in its place or behind all others.
func (a *Arena) WithItem(shape, key, value Type) Type {
	shape = a.Import(shape)
	item := a.ShapeItem(key, value, false)
	if shape.Len() >= fewestGrown && countsFromItems(shape) {
		if grown, ok := a.grownShape(shape, item); ok {
			return grown
		}
	}
	a.passed += shape.Len()
	mark := len(a.parts)
	defer a.drop(mark)
	place, elsewhere := shape.Len(), shape.Unsealed()
	for held := range shape.Elems() {
		if Equal(held.Key(), item.Key()) {
			place = len(a.parts) - mark
			held, elsewhere = item, held.Optional() && place < shape.Len()-1
		}
		a.parts = append(a.parts, held)
	}
	if place == shape.Len() {
		a.parts = append(a.parts, item)
	}
	items := a.parts[mark:]
	moved := elsewhere || !shape.KeyOrderKnown()
	return a.Shape(ShapeSpec{
		Items: items, List: !shape.Unsealed() && (shape.IsList() && listWith(items, place) || !moved && listsAll(items)), UnorderedKeys: moved,
		Unsealed: shape.Unsealed(), RestKey: shape.Key(), RestValue: shape.Value(), NextKey: shape.NextKey(),
	})
}

// listWith tells whether items are a list where the one at a place is there: what
// comes before it has to be there as well.
func listWith(items []Type, place int) bool {
	for i, item := range items {
		if !isPlace(item.Key(), i) || i < place && item.Optional() {
			return false
		}
	}
	return true
}

// listsAll tells whether items in a known order are a list. Those behind one that may be
// absent would have to be absent with it.
func listsAll(items []Type) bool {
	for i, item := range items {
		if !isPlace(item.Key(), i) || item.Optional() && i < len(items)-1 {
			return false
		}
	}
	return true
}

func isPlace(key Type, at int) bool { return key.Kind() == KindIntLit && key.IntValue() == int64(at) }

// grownShape gives a shape with an item more, or as it is where the item changes
// nothing. It leaves to others a shape that has another item of the key, was given
// another item before, or becomes too heavy.
func (a *Arena) grownShape(shape, item Type) (Type, bool) {
	from, last := *shape.n(), *item.n()
	l := a.indexedList(from)
	key := *a.grown.find(from.c, ID(last.a))
	if key.used && key.at < from.d {
		list := !shape.Unsealed() && (shape.IsList() || shape.KeyOrderKnown()) && l.placed >= from.d && key.at <= l.sequential
		return shape, a.lists[from.c+key.at] == item.id && list == shape.IsList() && !l.repeats
	}
	if l.length > from.d {
		return a.Type(key.shape), key.used && key.at == from.d && a.lists[from.c+from.d] == item.id
	}
	weight := int(from.weight) + int(last.weight)
	if weight > maxWeight && max(l.heaviest, a.heaviestPart(last), a.heaviestPart(from)) > shareOfWeight(children(from)+1) {
		return Type{}, false
	}
	n, placed, sequential := from, l.placed, l.sequential
	n.weight, n.d = uint16(min(weight, math.MaxUint16)), from.d+1
	n.flags = from.flags&(flagUnsealed|flagUnorderedKeys) | (from.flags|last.flags)&derivedFlags
	if shape.Unsealed() {
		n.flags |= flagUnorderedKeys
	}
	if placed >= from.d && isPlace(item.Key(), int(from.d)) {
		placed = n.d
		if sequential >= from.d {
			sequential = n.d
			if !shape.Unsealed() && shape.KeyOrderKnown() {
				n.flags |= flagListShape
			}
		}
	}
	a.makeSlots()
	hash := mix(l.hash, uint64(item.id))
	h := hashNode(&n, hash)
	at := a.probe(h, h)
	for ; a.seen[at].id != 0; at = a.probe(h, at+1) {
		if a.extends(a.nodes[a.seen[at].id], n, item.id) {
			return a.Type(a.seen[at].id), true
		}
	}
	l, n.c = a.placeBehind(from, item.id)
	l.length, l.hash, l.heaviest, l.placed, l.sequential = n.d, hash, max(l.heaviest, a.heaviestPart(last)), placed, sequential
	grown := a.settle(at, h, n)
	a.grown.keep(grownKey{start: n.c, key: ID(last.a), at: from.d, shape: grown.id})
	return grown, true
}

// placeBehind puts an item behind the list of a shape, and moves a list that has no
// place there to where as many items again fit.
func (a *Arena) placeBehind(shape node, item ID) (l *grownList, start uint32) {
	l = a.grownList(shape)
	end := shape.c + shape.d
	switch {
	case l.room > 0:
		a.lists[end] = item
		l.room--
		return l, shape.c
	case end == uint32(len(a.lists)):
		a.lists = append(a.lists, item)
		return l, shape.c
	}
	shape.c = uint32(len(a.lists))
	a.lists = append(append(a.lists, a.lists[end-shape.d:end]...), item)
	a.lists = append(a.lists, make([]ID, shape.d)...)
	l = a.indexedList(shape)
	l.room = shape.d
	return l, shape.c
}

// extends tells whether a shape is one whose list has an item more.
func (a *Arena) extends(x, n node, last ID) bool {
	xs, from := a.list(x), a.lists[n.c:n.c+n.d-1]
	x.c, n.c = 0, 0
	return x == n && xs[len(from)] == last && slices.Equal(xs[:len(from)], from)
}

func (a *Arena) heaviestPart(n node) uint16 { return max(a.nodes[n.a].weight, a.nodes[n.b].weight) }

func (a *Arena) grownList(shape node) *grownList {
	if len(a.grown.keys) > 0 {
		if k := a.grown.find(shape.c, listItself); k.used {
			return &a.grown.lists[k.at]
		}
	}
	a.grown.keep(grownKey{start: shape.c, at: uint32(len(a.grown.lists))})
	a.grown.lists = append(a.grown.lists, grownList{})
	return &a.grown.lists[len(a.grown.lists)-1]
}

func (a *Arena) indexedList(shape node) *grownList {
	l := a.grownList(shape)
	if l.indexed {
		return l
	}
	l.indexed, l.length, l.hash = true, shape.d, a.hashList(shape)
	for at, id := range a.list(shape) {
		item := a.Type(id)
		key := item.Key()
		if a.grown.find(shape.c, key.id).used {
			l.repeats = true
		} else {
			a.grown.keep(grownKey{start: shape.c, key: key.id, at: uint32(at)})
		}
		l.heaviest = max(l.heaviest, a.heaviestPart(a.nodes[id]))
		if int(l.placed) == at && isPlace(key, at) {
			l.placed++
			if int(l.sequential) == at && !item.Optional() {
				l.sequential++
			}
		}
	}
	return l
}

// ItemOf finds the item of a shape with a key.
func (a *Arena) ItemOf(shape, key Type) (Type, bool) {
	if key.IsNil() {
		return Type{}, false
	}
	if shape.a != a || shape.Len() < fewestGrown {
		return findItem(shape, key, 0)
	}
	n := *shape.n()
	if l := a.grownList(n); !l.indexed && l.reads < fewestScans {
		l.reads++
		a.passed += shape.Len()
		return findItem(shape, key, 0)
	}
	a.indexedList(n)
	at := a.grown.find(n.c, a.own(key))
	if !at.used || at.at >= n.d {
		return Type{}, false
	}
	return shape.At(int(at.at)), true
}
