package types

import "slices"

// unionLists remembers what heavy types were joined to, for when the same ones are joined again.
// They are the types of one arena.
type unionLists struct {
	lists map[uint64]unionList
	ids   []ID
}

// unionList is where the types are that were joined, and what the arena was set to make of them.
type unionList struct {
	from, to uint32
	joined   ID
	settings settings
}

func hashTypes(ts []Type) uint64 {
	h := uint64(0)
	for _, t := range ts {
		h = mix(h, uint64(t.id))
	}
	return h
}

func (u *unionLists) find(ts []Type, as settings) (ID, bool) {
	held, ok := u.lists[hashTypes(ts)]
	if !ok || held.settings != as || !slices.EqualFunc(u.ids[held.from:held.to], ts, func(id ID, t Type) bool { return id == t.id }) {
		return 0, false
	}
	return held.joined, true
}

func (u *unionLists) keep(ts []Type, as settings, joined ID) {
	if u.lists == nil {
		u.lists = map[uint64]unionList{}
	}
	from := len(u.ids)
	for _, t := range ts {
		u.ids = append(u.ids, t.id)
	}
	u.lists[hashTypes(ts)] = unionList{from: uint32(from), to: uint32(len(u.ids)), joined: joined, settings: as}
}

func (u *unionLists) forget() { u.lists, u.ids = emptied(u.lists), u.ids[:0] }

func (a *Arena) ownsAll(ts []Type) bool {
	return !slices.ContainsFunc(ts, func(t Type) bool { return t.a != a })
}
