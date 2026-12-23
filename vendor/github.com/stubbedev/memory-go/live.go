package memory

import (
	"fmt"
	"math/bits"
	"unsafe"
)

const (
	liveMinSlots = 256
	liveHashMul  = 0x9e3779b97f4a7c15
)

type liveEntry struct {
	base unsafe.Pointer
	m    liveMapping
}

type liveTable struct {
	slots unsafe.Pointer
	shift uint
	cap   int
	n     int
}

var liveEntrySize = int(unsafe.Sizeof(liveEntry{}))

func (t *liveTable) entries() []liveEntry { return unsafe.Slice((*liveEntry)(t.slots), t.cap) }

func (t *liveTable) home(base unsafe.Pointer) int {
	return int((uint64(uintptr(base)) * liveHashMul) >> t.shift)
}

func (t *liveTable) index(base unsafe.Pointer) int {
	if t.n == 0 {
		return -1
	}
	e, mask := t.entries(), t.cap-1
	for i := t.home(base); ; i = (i + 1) & mask {
		switch e[i].base {
		case base:
			return i
		case nil:
			return -1
		}
	}
}

func (t *liveTable) get(base unsafe.Pointer) (liveMapping, bool) {
	i := t.index(base)
	if i < 0 {
		return liveMapping{}, false
	}
	return t.entries()[i].m, true
}

func (t *liveTable) update(base unsafe.Pointer, m liveMapping) {
	i := t.index(base)
	if i < 0 {
		panic(fmt.Sprintf("memory: update of %#x, which is not live", uintptr(base)))
	}
	t.entries()[i].m = m
}

func (t *liveTable) reserve(n int) error {
	if 4*n <= 3*t.cap {
		return nil
	}
	slots := max(liveMinSlots, t.cap)
	for 4*n > 3*slots {
		slots *= 2
	}
	return t.rehash(slots)
}

func (t *liveTable) rehash(slots int) error {
	p, err := osMap(slots * liveEntrySize)
	if err != nil {
		return fmt.Errorf("map a table of %d live mappings: %w", slots, err)
	}
	old, oldSlots := t.entries(), t.slots
	oldBytes := t.bytes()
	t.slots, t.cap, t.shift, t.n = p, slots, uint(64-bits.TrailingZeros(uint(slots))), 0
	for _, e := range old {
		if e.base != nil {
			t.insert(e.base, e.m)
		}
	}
	if oldSlots == nil {
		return nil
	}
	return osUnmap(oldSlots, oldBytes)
}

func (t *liveTable) insert(base unsafe.Pointer, m liveMapping) {
	if t.n >= t.cap-1 {
		panic(fmt.Sprintf("memory: insert of %#x into a full table of %d live mappings", uintptr(base), t.cap))
	}
	e, mask := t.entries(), t.cap-1
	i := t.home(base)
	for e[i].base != nil {
		i = (i + 1) & mask
	}
	e[i] = liveEntry{base: base, m: m}
	t.n++
}

func (t *liveTable) remove(base unsafe.Pointer) liveMapping {
	i := t.index(base)
	if i < 0 {
		panic(fmt.Sprintf("memory: removal of %#x, which is not live", uintptr(base)))
	}
	e, mask := t.entries(), t.cap-1
	removed := e[i].m
	for j := (i + 1) & mask; e[j].base != nil; j = (j + 1) & mask {
		if h := t.home(e[j].base); (j-h)&mask >= (j-i)&mask {
			e[i] = e[j]
			i = j
		}
	}
	e[i] = liveEntry{}
	t.n--
	return removed
}

func (t *liveTable) bytes() int { return t.cap * liveEntrySize }

func (t *liveTable) all() []liveEntry {
	live := make([]liveEntry, 0, t.n)
	for _, e := range t.entries() {
		if e.base != nil {
			live = append(live, e)
		}
	}
	return live
}

func (t *liveTable) free() error {
	if t.slots == nil {
		return nil
	}
	err := osUnmap(t.slots, t.bytes())
	*t = liveTable{}
	return err
}
