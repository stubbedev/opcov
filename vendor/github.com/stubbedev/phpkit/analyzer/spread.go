package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	reasonNotIterable = "which is not iterable"
	reasonOrder       = "which may have an int key after a string key"
	reasonKeys        = "which may have keys that are neither int nor string"
)

const (
	methodNewInstanceArgs = "newInstanceArgs"

	paramArgs = "args"
)

// unpacksArgs holds what calls something with the arguments in the array $args.
var unpacksArgs = map[builtinMethod]bool{
	{name: functionCallUserFuncArray}:                  true,
	{token.TextReflectionClass, methodNewInstanceArgs}: true,
	{token.TextReflectionFunc, methodInvokeArgs}:       true,
	{token.TextReflectionMethod, methodInvokeArgs}:     true,
}

// autoKeys counts the keys of the items that are given none. They are unordered once an
// item may be in one of several places among the others.
type autoKeys struct {
	least, most   int64
	resumes, used bool
	renumbers     bool
	unordered     bool
}

func (k *autoKeys) taken(key int64) {
	fresh := !k.used
	k.used = true
	if key >= k.most || fresh && k.resumes {
		k.least, k.most = key+1, key+1
	} else if key >= k.least {
		k.least = key + 1
	}
}

// withoutScalars gives what is left of a value where PHP throws for null and scalars, as it
// does to unpack them.
func (a *Analyzer) withoutScalars(t types.Type) types.Type {
	return a.partsToCheck(t, func(atom types.Type) bool { return !scalarOrNull(atom) })
}

type spreadSlot struct {
	key, value types.Type
	present    int
	optional   bool
}

func (a *Analyzer) spreadShape(value types.Type, mark int, keys *autoKeys) bool {
	for atom := range value.Atoms() {
		if atom.Kind() != types.KindShape || atom.Unsealed() {
			return false
		}
	}
	slots := make([]spreadSlot, 0, value.Atom(0).Len())
	for atom := range value.Atoms() {
		slots = a.spreadSlots(atom, slots, keys)
	}
	for _, slot := range slots {
		optional := slot.optional || slot.present < value.NumAtoms()
		if slot.key.IsNil() {
			a.appendItem(slot.value, optional, mark, keys)
			continue
		}
		a.typeBuf = append(a.typeBuf, a.arena.ShapeItem(slot.key, slot.value, optional), slot.key, slot.value)
	}
	return true
}

func (a *Analyzer) spreadSlots(shape types.Type, slots []spreadSlot, keys *autoKeys) []spreadSlot {
	var anyValue types.Type
	required := shape.Len()
	if !shape.KeyOrderKnown() {
		anyValue, required = a.renumberedValues(shape, keys.renumbers)
		keys.unordered = true
	}
	position, last := 0, 0
	for item := range shape.Elems() {
		slot := spreadSlot{key: item.Key(), value: item.Value(), present: 1, optional: item.Optional()}
		var at int
		if keys.renumbers || slot.key.Kind() == types.KindIntLit {
			slot.key = types.Type{}
			if !anyValue.IsNil() {
				slot.value, slot.optional = anyValue, position >= required
			}
			at = slotAt(slots, position)
			position++
		} else {
			at = slices.IndexFunc(slots, func(s spreadSlot) bool { return !s.key.IsNil() && types.Equal(s.key, slot.key) })
		}
		if at < 0 {
			last = len(slots)
			slots = append(slots, slot)
			continue
		}
		keys.unordered, last = keys.unordered || at < last, at
		slots[at].value = a.arena.Union(slots[at].value, slot.value)
		slots[at].present++
		slots[at].optional = slots[at].optional || slot.optional
	}
	return slots
}

func slotAt(slots []spreadSlot, position int) int {
	for i, slot := range slots {
		if !slot.key.IsNil() {
			continue
		}
		if position == 0 {
			return i
		}
		position--
	}
	return -1
}

func (a *Analyzer) renumberedValues(shape types.Type, renumbers bool) (values types.Type, required int) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for item := range shape.Elems() {
		if !renumbers && item.Key().Kind() != types.KindIntLit {
			continue
		}
		a.typeBuf = append(a.typeBuf, item.Value())
		if !item.Optional() {
			required++
		}
	}
	if len(a.typeBuf)-mark < 2 {
		return types.Type{}, required
	}
	return a.arena.Union(a.typeBuf[mark:]...), required
}

func (a *Analyzer) appendItem(value types.Type, optional bool, mark int, keys *autoKeys) {
	open := keys.least < keys.most
	keys.used = true
	for key := keys.least; key < keys.most; key++ {
		keys.unordered = a.mayFill(key, value, optional || key > keys.least, mark) || keys.unordered
	}
	key := a.arena.IntLit(keys.most)
	a.typeBuf = append(a.typeBuf, a.arena.ShapeItem(key, value, optional || open), key, value)
	keys.most++
	if optional {
		return
	}
	if keys.least++; !open {
		keys.least = keys.most
	}
}

// mayFill gives the item of a key what an item without one may be there, and tells whether
// that leaves two places for it.
func (a *Analyzer) mayFill(key int64, value types.Type, optional bool, mark int) (elsewhere bool) {
	behind := len(a.typeBuf) - arrayEntry
	for at := behind; at >= mark; at -= arrayEntry {
		held := a.typeBuf[at+entryKey]
		if held.Kind() != types.KindIntLit || held.IntValue() != key {
			continue
		}
		value = a.arena.Union(a.typeBuf[at+entryValue], value)
		missing := a.typeBuf[at+entryItem].Optional()
		a.typeBuf[at+entryItem] = a.arena.ShapeItem(held, value, optional && missing)
		a.typeBuf[at+entryValue] = value
		return missing && at < behind
	}
	return false
}

func (a *Analyzer) refusesUnpacking(t types.Type) (reason string, refused bool) {
	switch {
	case a.notIterable(t):
		return reasonNotIterable, true
	case a.features&FeatureCheckSpreadKeys != 0 && a.anyOf(a.expand(t), a.keyedOtherwise):
		return reasonKeys, true
	}
	return token.TextNone, false
}

// mixesPositions tells whether an int key may follow a string key in an iterable. PHP
// throws when it unpacks one as arguments.
func (a *Analyzer) mixesPositions(atom types.Type) bool {
	if atom.Kind() != types.KindShape {
		if !a.iterableAtom(atom) {
			return false
		}
		key, _ := a.keyValue(atom)
		return a.mayBeKey(key, a.arena.Int()) && a.mayBeKey(key, a.arena.String(0))
	}
	positioned, named := false, false
	for item := range atom.Elems() {
		if _, text := item.Key().StringValue(); text {
			named = true
			continue
		}
		if named && atom.KeyOrderKnown() {
			return true
		}
		positioned = true
	}
	if atom.Unsealed() {
		positionedRest, namedRest := a.mayBeKey(atom.Key(), a.arena.Int()), a.mayBeKey(atom.Key(), a.arena.String(0))
		return positionedRest && (named || namedRest) || namedRest && positioned && !atom.KeyOrderKnown()
	}
	return positioned && named && !atom.KeyOrderKnown()
}

func (a *Analyzer) mayBeKey(key, kind types.Type) bool {
	return !a.check.Disjoint(a.orMixed(key), kind)
}

func (a *Analyzer) spreadKey(key types.Type) types.Type {
	if a.features&FeatureCheckSpreadKeys == 0 || a.fitsKey(key) {
		return key
	}
	return a.arena.ArrayKey()
}

func (a *Analyzer) fitsKey(key types.Type) bool {
	return a.check.Contains(a.arena.ArrayKey(), a.orMixed(key))
}

func (a *Analyzer) keyedOtherwise(atom types.Type) bool {
	if isArray(atom) || !a.iterableAtom(atom) {
		return false
	}
	key, _ := a.keyValue(atom)
	return !a.fitsKey(key)
}
