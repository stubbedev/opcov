package types

import (
	"hash/maphash"
	"slices"
	"sync"

	"github.com/stubbedev/phpkit/internal/nearest"
)

const (
	scannedKeys    = 16
	fewestScans    = 8
	slotsPerKey    = 2
	fewestKeySlots = 64
)

var (
	keySeed  = maphash.MakeSeed()
	keySlots = sync.Pool{New: func() any { return new([]uint32) }}
)

// keyLookup finds the items of a shape by their keys. When several keys are not
// where they are expected, it indexes a shape of many items, since one search
// through all of them costs less than the index does. Release gives it back.
type keyLookup struct {
	shape Type
	slots *[]uint32
	scans int
}

func (l *keyLookup) position(key Type, near int) (int, bool) {
	n := l.shape.Len()
	if near < n && Equal(l.shape.At(near).Key(), key) {
		return near, true
	}
	if n <= scannedKeys || l.slots == nil && l.scans < fewestScans {
		l.scans++
		return keyPosition(l.shape, key, near)
	}
	if l.slots == nil {
		l.index()
	}
	slot := l.slot(key)
	at := (*l.slots)[slot]
	return int(at) - 1, at != 0
}

func (l *keyLookup) item(key Type, near int) (Type, bool) {
	at, ok := l.position(key, near)
	if !ok {
		return Type{}, false
	}
	return l.shape.At(at), true
}

func (l *keyLookup) holds(key Type, near int) bool {
	_, ok := l.position(key, near)
	return ok
}

func (l *keyLookup) release() {
	if l.slots != nil {
		keySlots.Put(l.slots)
		l.slots = nil
	}
}

func (l *keyLookup) index() {
	size := fewestKeySlots
	for size < slotsPerKey*l.shape.Len() {
		size *= 2
	}
	l.slots = keySlots.Get().(*[]uint32)
	*l.slots = slices.Grow((*l.slots)[:0], size)[:size]
	clear(*l.slots)
	for at := range l.shape.Len() {
		if slot := l.slot(l.shape.At(at).Key()); (*l.slots)[slot] == 0 {
			(*l.slots)[slot] = uint32(at + 1)
		}
	}
}

func (l *keyLookup) slot(key Type) int {
	slots := *l.slots
	mask := len(slots) - 1
	for i := int(hashKey(key)) & mask; ; i = (i + 1) & mask {
		if at := slots[i]; at == 0 || Equal(l.shape.At(int(at-1)).Key(), key) {
			return i
		}
	}
}

func hashKey(key Type) uint64 {
	switch key.Kind() {
	case KindIntLit:
		return maphash.Comparable(keySeed, key.IntValue())
	case KindStringLit:
		return maphash.String(keySeed, key.Literal())
	}
	return uint64(key.Kind())
}

func keyPosition(shape, key Type, near int) (int, bool) {
	at := nearest.Index(shape.Len(), near, func(at int) bool { return Equal(shape.At(at).Key(), key) })
	return at, at >= 0
}

func findItem(shape, key Type, near int) (Type, bool) {
	at, ok := keyPosition(shape, key, near)
	if !ok {
		return Type{}, false
	}
	return shape.At(at), true
}
