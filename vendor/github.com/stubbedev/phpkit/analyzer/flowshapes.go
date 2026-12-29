package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/types"
)

const generalizedDepthLimit = 2

func (a *Analyzer) bothShaped(before, after types.Type) bool {
	return a.anyOf(before, types.IsSealedShape) && a.anyOf(after, types.IsSealedShape) && !a.anyOf(before, generalArray)
}

func unshaped(t types.Type) bool { return !types.IsSealedShape(t) }

func (a *Analyzer) widenedShapes(before, after types.Type, depth int) types.Type {
	grown := a.grownShapes(a.filter(before, types.IsSealedShape), a.filter(after, types.IsSealedShape), depth)
	was, now := a.filter(before, unshaped), a.filter(after, unshaped)
	switch {
	case now.Kind() == types.KindNever:
		return a.arena.Union(grown, was)
	case was.Kind() == types.KindNever, types.Equal(was, now):
		return a.arena.Union(grown, now)
	}
	return a.arena.Union(grown, a.widenedAt(was, a.arena.Union(was, now), depth))
}

func (a *Analyzer) grownShapes(before, after types.Type, depth int) types.Type {
	empties := splitsEmptyShape(before) && splitsEmptyShape(after)
	if !empties || !a.anyOf(before, types.IsEmptyShape) && !a.anyOf(after, types.IsEmptyShape) {
		return a.grownKeys(before, after, depth)
	}
	filled := func(atom types.Type) bool { return !types.IsEmptyShape(atom) }
	empty := a.arena.Shape(types.ShapeSpec{NextKey: a.grownNextKey(a.filter(before, types.IsEmptyShape), a.filter(after, types.IsEmptyShape))})
	return a.arena.Union(a.grownKeys(a.filter(before, filled), a.filter(after, filled), depth), empty)
}

// grownNextKey gives the next key of shapes that a loop goes on changing.
func (a *Analyzer) grownNextKey(before, after types.Type) types.Type {
	was, now := a.arena.NextKeys(before), a.arena.NextKeys(after)
	if was.IsNil() && now.IsNil() || !was.IsNil() && !now.IsNil() && types.Equal(was, now) {
		return was
	}
	return a.arena.Union(a.arena.Int(), a.arena.Null())
}

func splitsEmptyShape(shapes types.Type) bool {
	filled := false
	for atom := range shapes.Atoms() {
		if !atom.NonEmpty() && !types.IsEmptyShape(atom) {
			return false
		}
		filled = filled || atom.NonEmpty()
	}
	return filled
}

func (a *Analyzer) grownKeys(before, after types.Type, depth int) types.Type {
	was, _ := a.keyValue(before)
	now, _ := a.keyValue(after)
	sameKeys := types.Equal(was, now) && fewestItems(after) >= fewestItems(before)
	all := shapePair{before, after}
	mark := len(a.shapePairs)
	defer func() { a.shapePairs = a.shapePairs[:mark] }()
	switch {
	case a.pairShapes(before, after):
		grown := types.Type{}
		for i := range len(a.shapePairs) - mark {
			pair := a.shapePairs[mark+i]
			if sameKeys {
				grown = a.arena.Union(grown, a.grownItems(pair, all, depth))
			} else {
				grown = a.arena.Union(grown, a.generalized(pair, depth))
			}
		}
		return grown
	case sameKeys:
		return a.grownItems(all, all, depth)
	}
	return a.grownArray(a.arena.Union(before, after))
}

func (a *Analyzer) grownArray(shapes types.Type) types.Type {
	key, value := a.keyValue(shapes)
	size := types.MaybeEmpty
	if a.allOf(shapes, types.Type.NonEmpty) {
		size = types.NonEmptySize
	}
	if a.allOf(shapes, types.Type.IsList) {
		return a.arena.CountingLike(a.arena.List(value, size), shapes)
	}
	return a.arena.Array(a.arena.EveryKey(shapes, key), value, size)
}

type shapePair struct{ before, after types.Type }

func (a *Analyzer) pairShapes(before, after types.Type) bool {
	n := before.NumAtoms()
	if n < 2 || n != after.NumAtoms() {
		return false
	}
	mark := len(a.shapePairs)
	for shape := range before.Atoms() {
		partner, ok := a.partnerShape(shape, after, mark)
		if !ok {
			a.shapePairs = a.shapePairs[:mark]
			return false
		}
		a.shapePairs = append(a.shapePairs, shapePair{shape, partner})
	}
	return true
}

func (a *Analyzer) partnerShape(shape, among types.Type, mark int) (types.Type, bool) {
	var alike, holding types.Type
	similar, holders := 0, 0
	for other := range among.Atoms() {
		if !a.sameRequiredKeys(shape, other) || slices.ContainsFunc(a.shapePairs[mark:], func(p shapePair) bool { return p.after == other }) {
			continue
		}
		alike = other
		similar++
		if a.check.Contains(other, shape) {
			holding = other
			holders++
		}
	}
	if similar > 1 {
		return holding, holders == 1
	}
	return alike, similar == 1
}

func (a *Analyzer) sameRequiredKeys(x, y types.Type) bool {
	if requiredItems(x) != requiredItems(y) {
		return false
	}
	for item := range x.Elems() {
		if item.Optional() {
			continue
		}
		if other, ok := a.arena.ItemOf(y, item.Key()); !ok || other.Optional() {
			return false
		}
	}
	return true
}

func fewestItems(shapes types.Type) int {
	fewest := requiredItems(shapes.Atom(0))
	for shape := range shapes.Atoms() {
		fewest = min(fewest, requiredItems(shape))
	}
	return fewest
}

func (a *Analyzer) grownItems(pair, all shapePair, depth int) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, shapes := range [...]types.Type{pair.before, pair.after} {
		for shape := range shapes.Atoms() {
			for item := range shape.Elems() {
				if !slices.ContainsFunc(a.typeBuf[mark:], func(grown types.Type) bool { return types.Equal(grown.Key(), item.Key()) }) {
					a.typeBuf = append(a.typeBuf, a.grownItem(item.Key(), pair, all, depth))
				}
			}
		}
	}
	return a.arena.Shape(types.ShapeSpec{
		Items:         a.typeBuf[mark:],
		List:          a.allOf(pair.before, types.Type.IsList) && a.allOf(pair.after, types.Type.IsList),
		UnorderedKeys: !sameKeyOrder(pair.before, pair.after),
		NextKey:       a.grownNextKey(pair.before, pair.after),
	})
}

func (a *Analyzer) grownItem(key types.Type, pair, all shapePair, depth int) types.Type {
	was, wasHeld := a.heldItem(pair.before, key)
	now, nowHeld := a.heldItem(pair.after, key)
	optional := wasHeld != present || nowHeld != present
	switch {
	case wasHeld == absent:
		return a.arena.ShapeItem(key, now, optional)
	case nowHeld == absent:
		return a.arena.ShapeItem(key, was, optional)
	}
	allWas, _ := a.heldItem(all.before, key)
	allNow, _ := a.heldItem(all.after, key)
	if x, y := a.arrayDepth(allWas), a.arrayDepth(allNow); x != y && max(x, y)+depth > generalizedDepthLimit {
		return a.arena.ShapeItem(key, a.arena.Mixed(types.MixedAny), optional)
	}
	return a.arena.ShapeItem(key, a.generalized(shapePair{was, now}, depth+1), optional)
}

func (a *Analyzer) heldItem(shapes, key types.Type) (types.Type, presence) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	held := present
	for shape := range shapes.Atoms() {
		item, ok := a.arena.ItemOf(shape, key)
		if ok {
			a.typeBuf = append(a.typeBuf, item.Value())
		}
		if !ok || item.Optional() {
			held = maybePresent
		}
	}
	if len(a.typeBuf) == mark {
		return types.Type{}, absent
	}
	return a.arena.Union(a.typeBuf[mark:]...), held
}

func (a *Analyzer) generalized(pair shapePair, depth int) types.Type {
	if types.Equal(pair.before, pair.after) {
		return pair.before
	}
	if a.bothShaped(pair.before, pair.after) {
		return a.widenedShapes(pair.before, pair.after, depth)
	}
	return a.widenedAt(pair.before, a.arena.Union(pair.before, pair.after), depth)
}

func (a *Analyzer) widenedAt(before, after types.Type, depth int) types.Type {
	switch {
	case a.bothShaped(before, after):
		return a.widenedShapes(before, after, depth)
	case isOpenShape(before) && isOpenShape(after) && a.sameOpenKeys(before, after):
		return a.grownOpenShape(before, after, depth)
	case a.anyOf(before, generalArray) && a.anyOf(after, isArray):
		return a.widenedArrays(before, after, depth)
	case a.anyOf(after, generalArray), a.anyOf(after, isArray) && !a.anyOf(before, isArray):
		return a.besides(a.filter(after, isArray), before, after)
	}
	return a.widenedAtoms(before, after)
}

func isOpenShape(t types.Type) bool { return t.Kind() == types.KindShape && t.Unsealed() }

func (a *Analyzer) sameOpenKeys(x, y types.Type) bool {
	if x.Len() != y.Len() || !sameOrNone(x.Key(), y.Key()) || !sameOrNone(x.Value(), y.Value()) {
		return false
	}
	for item := range x.Elems() {
		if _, ok := a.arena.ItemOf(y, item.Key()); !ok {
			return false
		}
	}
	return true
}

func sameOrNone(x, y types.Type) bool {
	if x.IsNil() || y.IsNil() {
		return x.IsNil() && y.IsNil()
	}
	return types.Equal(x, y)
}

func (a *Analyzer) grownOpenShape(before, after types.Type, depth int) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	pair := shapePair{before, after}
	for item := range after.Elems() {
		a.typeBuf = append(a.typeBuf, a.grownItem(item.Key(), pair, pair, depth))
	}
	return a.arena.Shape(after.SpecWith(a.typeBuf[mark:]))
}

func (a *Analyzer) besides(arrays, before, after types.Type) types.Type {
	notArray := func(t types.Type) bool { return !isArray(t) }
	rest := a.filter(after, notArray)
	if rest.Kind() == types.KindNever {
		return arrays
	}
	return a.arena.Union(arrays, a.widenedAtoms(a.filter(before, notArray), rest))
}

func (a *Analyzer) widenedArrays(before, after types.Type, depth int) types.Type {
	was, now := a.filter(before, isArray), a.filter(after, isArray)
	key, value := a.keyValue(was)
	nowKey, nowValue := a.keyValue(now)
	if a.allOf(value, generalArray) && a.allOf(nowValue, generalArray) {
		if x, y := a.arrayDepth(value), a.arrayDepth(nowValue); x != y && max(x, y)+depth > generalizedDepthLimit {
			value, nowValue = a.arena.Mixed(types.MixedAny), a.arena.Mixed(types.MixedAny)
		}
	}
	value = a.generalized(shapePair{value, nowValue}, depth+1)
	size := types.MaybeEmpty
	if a.allOf(was, types.Type.NonEmpty) && a.allOf(now, types.Type.NonEmpty) {
		size = types.NonEmptySize
	}
	grown := a.arena.Array(a.generalized(shapePair{key, nowKey}, depth+1), value, size)
	if a.allOf(was, types.Type.IsList) && a.allOf(now, types.Type.IsList) {
		grown = a.arena.List(value, size)
	}
	return a.besides(grown, before, after)
}

func (a *Analyzer) arrayDepth(t types.Type) int {
	switch {
	case !a.anyOf(t, isArray):
		return 0
	case !a.allOf(t, isArray):
		return 1
	}
	a.arrayLevels++
	if depth, known := a.arrayDepths[t]; known {
		return depth
	}
	_, value := a.keyValue(t)
	depth := 1 + a.arrayDepth(value)
	a.arrayDepths[t] = depth
	return depth
}

func sameKeyOrder(x, y types.Type) bool {
	if x.IsUnion() || y.IsUnion() || !x.KeyOrderKnown() || !y.KeyOrderKnown() || x.Len() != y.Len() {
		return false
	}
	for i := range x.Len() {
		if !types.Equal(x.At(i).Key(), y.At(i).Key()) {
			return false
		}
	}
	return true
}
