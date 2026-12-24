package frozen

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"hash/maphash"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"unsafe"
)

const (
	pointsInside = iota
	namesImplementation
	holdsMap
	markMask = Alignment - 1

	headerSize     = int(unsafe.Sizeof(header{}))
	relocationSize = 4
	checksumSize   = 4
	sizeLimit      = 1 << 31

	errShort    = "%w: a value of %d bytes ends after %d"
	errChecksum = "%w: the checksum of a value does not match"
	errSkipped  = "%w: %s"
	errUnknown  = "%w: %s holds a %s"
	errTooLarge = "%w: %d bytes are too many"
	errCycle    = "%w: a %s refers to itself"

	unfinished = ^uint32(0)
)

var (
	ErrCorrupt = errors.New("corrupt frozen value")
	ErrSkipped = errors.New("a skipped field is not empty")
	castagnoli = crc32.MakeTable(crc32.Castagnoli)
)

type header struct{ checksum, size, relocations, nested, root, _ uint32 }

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

func MustCodec[T any](implementations ...any) *Codec[T] {
	c, err := NewCodec[T](implementations...)
	if err != nil {
		panic(err)
	}
	return c
}

func (c *Codec[T]) Fingerprint() []byte { return c.fingerprint[:] }

type freezer struct {
	shapes      *shapes
	bytes       []byte
	relocations []uint32
	nested      []byte
	tables      map[string]uint32
	texts       map[string]uint32
	blocks      map[uint64]kept
	seed        maphash.Seed
	placed      map[placement]uint32
	spare       []block
}

type kept struct{ at, size, relocations, count uint32 }

type placement struct {
	at    unsafe.Pointer
	shape *shape
	count int
}

type block struct {
	bytes       []byte
	relocations []uint32
}

func (b *block) set(at uintptr, value uint64, mark uint32) {
	binary.NativeEndian.PutUint64(b.bytes[at:], value)
	b.relocations = append(b.relocations, uint32(at)|mark)
}

func (b *block) hash(seed maphash.Seed) uint64 {
	var h maphash.Hash
	h.SetSeed(seed)
	_, _ = h.Write(b.bytes)
	_, _ = h.Write(unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(b.relocations))), relocationSize*len(b.relocations)))
	return h.Sum64()
}

func (s *shapes) freezer() *freezer {
	return &freezer{shapes: s, bytes: make([]byte, headerSize), tables: map[string]uint32{}, texts: map[string]uint32{}, blocks: map[uint64]kept{}, seed: maphash.MakeSeed(), placed: map[placement]uint32{}}
}

func (f *freezer) borrow(from []byte) block {
	last := len(f.spare) - 1
	if last < 0 {
		return block{bytes: bytes.Clone(from)}
	}
	b := f.spare[last]
	f.spare = f.spare[:last]
	b.bytes = append(b.bytes, from...)
	return b
}

func (f *freezer) release(b block) {
	f.spare = append(f.spare, block{bytes: b.bytes[:0], relocations: b.relocations[:0]})
}

func (c *Codec[T]) Freeze(value *T) ([]byte, error) {
	f := c.shapes.freezer()
	root, err := f.place(unsafe.Pointer(value), c.root, 1)
	if err != nil {
		return nil, err
	}
	frozen, err := f.finish(root)
	if err != nil {
		return nil, err
	}
	binary.NativeEndian.PutUint32(frozen, crc32.Checksum(frozen[checksumSize:], castagnoli))
	return frozen, nil
}

func (f *freezer) finish(root uint32) ([]byte, error) {
	f.align()
	h := header{size: f.at(), relocations: uint32(len(f.relocations)), nested: uint32(len(f.nested)), root: root}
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
	for len(f.bytes)%Alignment != 0 {
		f.bytes = append(f.bytes, 0)
	}
}

func (f *freezer) at() uint32 { return uint32(len(f.bytes) - headerSize) }

func (f *freezer) place(from unsafe.Pointer, s *shape, count int) (uint32, error) {
	size := s.size * uintptr(count)
	if size == 0 {
		return 0, nil
	}
	key := placement{at: from, shape: s, count: count}
	if known, ok := f.placed[key]; ok {
		if known == unfinished {
			return 0, fmt.Errorf(errCycle, ErrUnsupported, s.typ)
		}
		return known, nil
	}
	if uint64(len(f.bytes))+uint64(size) > sizeLimit {
		return 0, fmt.Errorf(errTooLarge, ErrUnsupported, uint64(len(f.bytes))+uint64(size))
	}
	f.placed[key] = unfinished
	b := f.borrow(unsafe.Slice((*byte)(from), size))
	if len(s.fields) > 0 || len(s.gaps) > 0 {
		for start := uintptr(0); start < size; start += s.size {
			for _, unused := range s.gaps {
				clear(b.bytes[start+unused.from : start+unused.to])
			}
			for i := range s.fields {
				held := &s.fields[i]
				if err := f.field(&b, start+held.offset, unsafe.Add(from, start+held.offset), held); err != nil {
					return 0, err
				}
			}
		}
	}
	at := f.keep(b)
	f.release(b)
	f.placed[key] = at
	return at, nil
}

func (f *freezer) keep(b block) uint32 {
	hash := b.hash(f.seed)
	known, ok := f.blocks[hash]
	if ok && f.holds(known, b) {
		return known.at
	}
	f.align()
	at := f.at()
	if !ok {
		f.blocks[hash] = kept{at: at, size: uint32(len(b.bytes)), relocations: uint32(len(f.relocations)), count: uint32(len(b.relocations))}
	}
	f.bytes = append(f.bytes, b.bytes...)
	for _, relocation := range b.relocations {
		f.relocations = append(f.relocations, at+relocation)
	}
	return at
}

func (f *freezer) holds(known kept, b block) bool {
	if int(known.size) != len(b.bytes) || int(known.count) != len(b.relocations) {
		return false
	}
	start := headerSize + int(known.at)
	if !bytes.Equal(f.bytes[start:start+len(b.bytes)], b.bytes) {
		return false
	}
	for i, relocation := range f.relocations[known.relocations : known.relocations+known.count] {
		if relocation != known.at+b.relocations[i] {
			return false
		}
	}
	return true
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

func (f *freezer) field(b *block, at uintptr, from unsafe.Pointer, held *field) error {
	switch held.operation {
	case freezesText:
		if value := *(*string)(from); value != "" {
			b.set(at, uint64(f.text(value)), pointsInside)
		} else {
			clear(b.bytes[at : at+wordSize])
		}
	case freezesSlice:
		value := *(*[]byte)(from)
		if value == nil {
			return nil
		}
		binary.NativeEndian.PutUint64(b.bytes[at+2*wordSize:], uint64(len(value)))
		return f.pointer(b, at, unsafe.Pointer(unsafe.SliceData(value)), held.element, len(value))
	case freezesPointer:
		if value := *(*unsafe.Pointer)(from); value != nil {
			return f.pointer(b, at, value, held.element, 1)
		}
	case freezesInterface:
		return f.dynamic(b, at, from, reflect.NewAt(held.typ, from).Elem())
	case freezesNothing:
		if !reflect.NewAt(held.typ, from).Elem().IsZero() {
			return fmt.Errorf(errSkipped, ErrSkipped, held.typ)
		}
	case freezesMap:
		return f.table(b, at, reflect.NewAt(held.typ, from).Elem(), held)
	}
	return nil
}

func (f *freezer) pointer(b *block, at uintptr, to unsafe.Pointer, s *shape, count int) error {
	target, err := f.place(to, s, count)
	if err != nil {
		return err
	}
	b.set(at, uint64(target), pointsInside)
	return nil
}

func (f *freezer) dynamic(b *block, at uintptr, from unsafe.Pointer, value reflect.Value) error {
	if value.IsNil() {
		return nil
	}
	number, ok := f.shapes.numbers[dynamic{declared: value.Type(), concrete: value.Elem().Type()}]
	if !ok {
		return fmt.Errorf(errUnknown, ErrUnsupported, value.Type(), value.Elem().Type())
	}
	b.set(at, uint64(number), namesImplementation)
	return f.pointer(b, at+wordSize, *(*unsafe.Pointer)(unsafe.Add(from, wordSize)), f.shapes.implementations[number].shape, 1)
}

func (f *freezer) table(b *block, at uintptr, value reflect.Value, held *field) error {
	if value.IsNil() {
		return nil
	}
	count := value.Len()
	keys := reflect.MakeSlice(reflect.SliceOf(held.key.typ), 0, count)
	values := reflect.MakeSlice(reflect.SliceOf(held.element.typ), 0, count)
	for _, key := range sortedKeys(value) {
		keys, values = reflect.Append(keys, key), reflect.Append(values, value.MapIndex(key))
	}
	apart := f.shapes.freezer()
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
	stored := frozenMap{number: uint64(held.number), count: uint64(count), keys: uint64(keysAt), values: uint64(valuesAt)}
	frozen, err := apart.finish(apart.keep(block{bytes: unsafe.Slice((*byte)(unsafe.Pointer(&stored)), unsafe.Sizeof(stored))}))
	if err != nil {
		return err
	}
	known, ok := f.tables[string(frozen)]
	if !ok {
		known = uint32(len(f.nested))
		f.tables[string(frozen)] = known
		f.nested = append(f.nested, frozen...)
	}
	b.set(at, uint64(known), holdsMap)
	return nil
}

func sortedKeys(value reflect.Value) []reflect.Value {
	type written struct {
		key  reflect.Value
		text string
	}
	keys := make([]written, 0, value.Len())
	for _, key := range value.MapKeys() {
		keys = append(keys, written{key: key, text: fmt.Sprintf("%#v", key.Interface())})
	}
	slices.SortFunc(keys, func(a, b written) int { return strings.Compare(a.text, b.text) })
	sorted := make([]reflect.Value, len(keys))
	for i, key := range keys {
		sorted[i] = key.key
	}
	return sorted
}

func Aligned(size int) int { return (size + Alignment - 1) / Alignment * Alignment }

func Padding(size int) []byte { return make([]byte, Aligned(size)-size) }

func (h header) extent() uint64 {
	return h.nestedAt() + uint64(h.nested)
}

func (h header) nestedAt() uint64 {
	return uint64(headerSize) + uint64(h.size) + (uint64(h.relocations)*relocationSize+Alignment-1)/Alignment*Alignment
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

func (c *Codec[T]) Thaw(checked []byte) *T {
	_, root := c.shapes.thaw(checked)
	return (*T)(root)
}

// The collector does not see a map through the block that holds it, so the
// block's cleanup keeps its maps alive. A map lives in a block of its own:
// one pointing back into the block would keep it from ever being collected.
func (s *shapes) thaw(frozen []byte) (base, root unsafe.Pointer) {
	h := *(*header)(unsafe.Pointer(unsafe.SliceData(frozen)))
	words := make([]uint64, max(h.size, Alignment)/Alignment)
	base = unsafe.Pointer(unsafe.SliceData(words))
	copy(unsafe.Slice((*byte)(base), h.size), frozen[headerSize:])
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
	return base, unsafe.Add(base, h.root)
}

func (s *shapes) table(base, record unsafe.Pointer) unsafe.Pointer {
	stored := *(*frozenMap)(record)
	held := s.maps[stored.number]
	built := reflect.MakeMapWithSize(held.typ, int(stored.count))
	for i := range uintptr(stored.count) {
		key := reflect.NewAt(held.key.typ, unsafe.Add(base, uintptr(stored.keys)+i*held.key.size)).Elem()
		value := reflect.NewAt(held.element.typ, unsafe.Add(base, uintptr(stored.values)+i*held.element.size)).Elem()
		built.SetMapIndex(key, value)
	}
	return built.UnsafePointer()
}
