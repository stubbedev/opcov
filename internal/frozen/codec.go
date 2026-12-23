package frozen

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"reflect"
	"runtime"
	"unsafe"
)

const (
	pointsInside = iota
	namesImplementation
	holdsMap
	markMask = blockSize - 1

	headerSize     = int(unsafe.Sizeof(header{}))
	relocationSize = 4
	checksumSize   = 4
	sizeLimit      = 1 << 31

	errShort    = "%w: a value of %d bytes ends after %d"
	errChecksum = "%w: the checksum of a value does not match"
	errSkipped  = "%w: %s"
	errUnknown  = "%w: %s holds a %s"
	errTooLarge = "%w: %d bytes are too many"
)

var (
	ErrCorrupt = errors.New("corrupt frozen value")
	ErrSkipped = errors.New("a skipped field is not empty")
	castagnoli = crc32.MakeTable(crc32.Castagnoli)
)

type header struct{ checksum, size, relocations, nested uint32 }

type frozenMap struct{ number, count, keys, values uint64 }

type Codec[T any] struct {
	root        *shape
	shapes      shapes
	fingerprint [sha256.Size]byte
}

func NewCodec[T any](implementations ...any) (*Codec[T], error) {
	described := sha256.New()
	c := &Codec[T]{shapes: shapes{known: map[reflect.Type]*shape{}, numbers: map[dynamic]uint32{}, described: described}}
	for _, value := range implementations {
		c.shapes.concrete = append(c.shapes.concrete, reflect.TypeOf(value))
	}
	if _, err := fmt.Fprintln(described, runtime.Version(), runtime.GOOS, runtime.GOARCH, headerSize); err != nil {
		return nil, err
	}
	root, err := c.shapes.of(reflect.TypeFor[T]())
	if err != nil {
		return nil, err
	}
	c.root = root
	copy(c.fingerprint[:], described.Sum(nil))
	return c, nil
}

func (c *Codec[T]) Fingerprint() []byte { return c.fingerprint[:] }

type freezer struct {
	shapes      *shapes
	bytes       []byte
	relocations []uint32
	nested      []byte
	texts       map[string]uint32
	placed      map[placement]uint32
}

type placement struct {
	at    unsafe.Pointer
	shape *shape
	count int
}

func (s *shapes) freezer() *freezer {
	return &freezer{shapes: s, bytes: make([]byte, headerSize), texts: map[string]uint32{}, placed: map[placement]uint32{}}
}

func (c *Codec[T]) Freeze(value *T) ([]byte, error) {
	f := c.shapes.freezer()
	if _, err := f.place(unsafe.Pointer(value), c.root, 1); err != nil {
		return nil, err
	}
	frozen, err := f.finish()
	if err != nil {
		return nil, err
	}
	binary.NativeEndian.PutUint32(frozen, crc32.Checksum(frozen[checksumSize:], castagnoli))
	return frozen, nil
}

func (f *freezer) finish() ([]byte, error) {
	f.align()
	h := header{size: f.at(), relocations: uint32(len(f.relocations)), nested: uint32(len(f.nested))}
	for _, relocation := range f.relocations {
		f.bytes = binary.NativeEndian.AppendUint32(f.bytes, relocation)
	}
	f.align()
	f.bytes = append(f.bytes, f.nested...)
	if len(f.bytes) > sizeLimit {
		return nil, fmt.Errorf(errTooLarge, ErrUnsupported, len(f.bytes))
	}
	*(*header)(unsafe.Pointer(unsafe.SliceData(f.bytes))) = h
	return f.bytes, nil
}

func (f *freezer) align() {
	for len(f.bytes)%blockSize != 0 {
		f.bytes = append(f.bytes, 0)
	}
}

func (f *freezer) at() uint32 { return uint32(len(f.bytes) - headerSize) }

func (f *freezer) word(at uint32, value uint64) {
	binary.NativeEndian.PutUint64(f.bytes[headerSize+int(at):], value)
}

func (f *freezer) relocate(at uint32, mark uint32) { f.relocations = append(f.relocations, at|mark) }

func (f *freezer) point(at, target uint32) {
	f.word(at, uint64(target))
	f.relocate(at, pointsInside)
}

func (f *freezer) place(from unsafe.Pointer, s *shape, count int) (uint32, error) {
	size := s.size * uintptr(count)
	if size == 0 {
		return 0, nil
	}
	key := placement{at: from, shape: s, count: count}
	if known, ok := f.placed[key]; ok {
		return known, nil
	}
	f.align()
	if uint64(len(f.bytes))+uint64(size) > sizeLimit {
		return 0, fmt.Errorf(errTooLarge, ErrUnsupported, uint64(len(f.bytes))+uint64(size))
	}
	at := f.at()
	f.placed[key] = at
	f.bytes = append(f.bytes, unsafe.Slice((*byte)(from), size)...)
	if len(s.fields) == 0 {
		return at, nil
	}
	for i := range count {
		start := uintptr(i) * s.size
		for _, held := range s.fields {
			if err := f.field(unsafe.Add(from, start+held.offset), &held, at+uint32(start+held.offset)); err != nil {
				return 0, err
			}
		}
	}
	return at, nil
}

func (f *freezer) text(value string) uint32 {
	if known, ok := f.texts[value]; ok {
		return known
	}
	at := f.at()
	f.bytes = append(f.bytes, value...)
	f.texts[value] = at
	return at
}

func (f *freezer) field(from unsafe.Pointer, held *field, at uint32) error {
	switch held.operation {
	case freezesText:
		if value := *(*string)(from); value != "" {
			f.point(at, f.text(value))
		} else {
			f.word(at, 0)
		}
	case freezesSlice:
		value := *(*[]byte)(from)
		if value == nil {
			return nil
		}
		f.word(at+2*uint32(wordSize), uint64(len(value)))
		target, err := f.place(unsafe.Pointer(unsafe.SliceData(value)), held.element, len(value))
		if err != nil {
			return err
		}
		f.point(at, target)
	case freezesPointer:
		value := *(*unsafe.Pointer)(from)
		if value == nil {
			return nil
		}
		target, err := f.place(value, held.element, 1)
		if err != nil {
			return err
		}
		f.point(at, target)
	case freezesInterface:
		return f.dynamic(reflect.NewAt(held.typ, from).Elem(), from, at)
	case freezesNothing:
		if !reflect.NewAt(held.typ, from).Elem().IsZero() {
			return fmt.Errorf(errSkipped, ErrSkipped, held.typ)
		}
	case freezesMap:
		return f.table(reflect.NewAt(held.typ, from).Elem(), held, at)
	}
	return nil
}

func (f *freezer) dynamic(value reflect.Value, from unsafe.Pointer, at uint32) error {
	if value.IsNil() {
		return nil
	}
	number, ok := f.shapes.numbers[dynamic{declared: value.Type(), concrete: value.Elem().Type()}]
	if !ok {
		return fmt.Errorf(errUnknown, ErrUnsupported, value.Type(), value.Elem().Type())
	}
	f.word(at, uint64(number))
	f.relocate(at, namesImplementation)
	target, err := f.place(*(*unsafe.Pointer)(unsafe.Add(from, wordSize)), f.shapes.implementations[number].shape, 1)
	if err != nil {
		return err
	}
	f.point(at+uint32(wordSize), target)
	return nil
}

func (f *freezer) table(value reflect.Value, held *field, at uint32) error {
	if value.IsNil() {
		return nil
	}
	count := value.Len()
	keys := reflect.MakeSlice(reflect.SliceOf(held.key.typ), 0, count)
	values := reflect.MakeSlice(reflect.SliceOf(held.element.typ), 0, count)
	for entries := value.MapRange(); entries.Next(); {
		keys, values = reflect.Append(keys, entries.Key()), reflect.Append(values, entries.Value())
	}
	apart := f.shapes.freezer()
	stored := frozenMap{number: uint64(held.number), count: uint64(count)}
	apart.bytes = append(apart.bytes, make([]byte, unsafe.Sizeof(stored))...)
	keysAt, err := apart.place(keys.UnsafePointer(), held.key, count)
	if err != nil {
		return err
	}
	valuesAt, err := apart.place(values.UnsafePointer(), held.element, count)
	if err != nil {
		return err
	}
	runtime.KeepAlive(keys)
	runtime.KeepAlive(values)
	stored.keys, stored.values = uint64(keysAt), uint64(valuesAt)
	*(*frozenMap)(unsafe.Pointer(unsafe.SliceData(apart.bytes[headerSize:]))) = stored
	frozen, err := apart.finish()
	if err != nil {
		return err
	}
	f.word(at, uint64(len(f.nested)))
	f.relocate(at, holdsMap)
	f.nested = append(f.nested, frozen...)
	return nil
}

func (h header) extent() uint64 {
	return h.nestedAt() + uint64(h.nested)
}

func (h header) nestedAt() uint64 {
	return uint64(headerSize) + uint64(h.size) + (uint64(h.relocations)*relocationSize+blockSize-1)/blockSize*blockSize
}

func Check(frozen []byte) (size int, err error) {
	if len(frozen) < headerSize {
		return 0, fmt.Errorf(errShort, ErrCorrupt, headerSize, len(frozen))
	}
	h := *(*header)(unsafe.Pointer(unsafe.SliceData(frozen)))
	extent := h.extent()
	if extent > uint64(len(frozen)) {
		return 0, fmt.Errorf(errShort, ErrCorrupt, extent, len(frozen))
	}
	if crc32.Checksum(frozen[checksumSize:extent], castagnoli) != h.checksum {
		return 0, fmt.Errorf(errChecksum, ErrCorrupt)
	}
	return int(extent), nil
}

func (c *Codec[T]) Thaw(checked []byte) *T { return (*T)(c.shapes.thaw(checked)) }

// The collector does not see a map through the block that holds it, so the
// block's cleanup keeps its maps alive. A map lives in a block of its own:
// one pointing back into the block would keep it from ever being collected.
func (s *shapes) thaw(frozen []byte) unsafe.Pointer {
	h := *(*header)(unsafe.Pointer(unsafe.SliceData(frozen)))
	words := make([]uint64, max(h.size, blockSize)/blockSize)
	base := unsafe.Pointer(unsafe.SliceData(words))
	copy(unsafe.Slice((*byte)(base), h.size), frozen[headerSize:])
	if h.relocations == 0 {
		return base
	}
	var maps []unsafe.Pointer
	nested := frozen[h.nestedAt():]
	for _, relocation := range unsafe.Slice((*uint32)(unsafe.Pointer(unsafe.SliceData(frozen[headerSize+int(h.size):]))), h.relocations) {
		word := (*uintptr)(unsafe.Add(base, relocation&^markMask))
		switch relocation & markMask {
		case pointsInside:
			*word += uintptr(base)
		case namesImplementation:
			*word = s.implementations[*word].table
		case holdsMap:
			built := s.table(s.thaw(nested[*word:]))
			maps = append(maps, built)
			*word = uintptr(built)
		}
	}
	if len(maps) > 0 {
		runtime.AddCleanup(unsafe.SliceData(words), func([]unsafe.Pointer) {}, maps)
	}
	return base
}

func (s *shapes) table(base unsafe.Pointer) unsafe.Pointer {
	stored := *(*frozenMap)(base)
	held := s.maps[stored.number]
	built := reflect.MakeMapWithSize(held.typ, int(stored.count))
	for i := range uintptr(stored.count) {
		key := reflect.NewAt(held.key.typ, unsafe.Add(base, uintptr(stored.keys)+i*held.key.size)).Elem()
		value := reflect.NewAt(held.element.typ, unsafe.Add(base, uintptr(stored.values)+i*held.element.size)).Elem()
		built.SetMapIndex(key, value)
	}
	return built.UnsafePointer()
}
