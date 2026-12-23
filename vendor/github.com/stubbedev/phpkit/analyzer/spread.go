package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/types"
)

type autoKeys struct {
	least, most   int64
	resumes, used bool
	renumbers     bool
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
		slots = a.spreadSlots(atom, slots, keys.renumbers)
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

func (a *Analyzer) spreadSlots(shape types.Type, slots []spreadSlot, renumbers bool) []spreadSlot {
	var anyValue types.Type
	required := shape.Len()
	if !shape.KeyOrderKnown() {
		anyValue, required = a.renumberedValues(shape, renumbers)
	}
	position := 0
	for item := range shape.Elems() {
		slot := spreadSlot{key: item.Key(), value: item.Value(), present: 1, optional: item.Optional()}
		var at int
		if renumbers || slot.key.Kind() == types.KindIntLit {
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
			slots = append(slots, slot)
			continue
		}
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
		a.mayFill(key, value, optional || key > keys.least, mark)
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

func (a *Analyzer) mayFill(key int64, value types.Type, optional bool, mark int) {
	for at := len(a.typeBuf) - arrayEntry; at >= mark; at -= arrayEntry {
		held := a.typeBuf[at+entryKey]
		if held.Kind() != types.KindIntLit || held.IntValue() != key {
			continue
		}
		value = a.arena.Union(a.typeBuf[at+entryValue], value)
		a.typeBuf[at+entryItem] = a.arena.ShapeItem(held, value, optional && a.typeBuf[at+entryItem].Optional())
		a.typeBuf[at+entryValue] = value
		return
	}
}
