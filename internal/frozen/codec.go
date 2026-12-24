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
	"sync"
	"unsafe"

	memory "github.com/stubbedev/memory-go"
)

const (
	pointsInside = iota
	namesImplementation
	holdsMap
	markMask = Alignment - 1

	fieldSize      = 4
	relocationSize = fieldSize
	checksumSize   = fieldSize
	trailerSize    = 5 * fieldSize
	checksumChunk  = 1 << 16
	sizeLimit      = 1 << 31

	errShort    = "%w: a value of %d bytes is shorter than its %d byte trailer"
	errExtent   = "%w: a value of %d bytes says it is %d bytes long"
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
	padding    [Alignment]byte
	chunks     = sync.Pool{New: func() any { return new([checksumChunk]byte) }}
)

type trailer struct{ size, relocations, nested, root, checksum uint32 }

func trailerOf(frozen string) trailer {
	at := len(frozen) - trailerSize
	return trailer{
		size:        uint32At(frozen, at),
		relocations: uint32At(frozen, at+fieldSize),
		nested:      uint32At(frozen, at+2*fieldSize),
		root:        uint32At(frozen, at+3*fieldSize),
		checksum:    uint32At(frozen, at+4*fieldSize),
	}
}

func (t trailer) extent() uint64 {
	return uint64(t.size) + relocationSize*uint64(t.relocations) + uint64(t.nested) + trailerSize
}

func uint32At(s string, at int) uint32 {
	return uint32(s[at]) | uint32(s[at+1])<<8 | uint32(s[at+2])<<16 | uint32(s[at+3])<<24
}

func ending(nested string) string {
	return nested[uint64(len(nested))-trailerOf(nested).extent():]
}

func Checksum(crc uint32, s string) uint32 {
	chunk := chunks.Get().(*[checksumChunk]byte)
	defer chunks.Put(chunk)
	for len(s) > 0 {
		n := copy(chunk[:], s)
		crc = crc32.Update(crc, castagnoli, chunk[:n])
		s = s[n:]
	}
	return crc
}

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
	if _, err := fmt.Fprintln(described, runtime.Version(), runtime.GOOS, runtime.GOARCH, trailerSize); err != nil {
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
	out         strings.Builder
	relocations []uint32
	nested      strings.Builder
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
	var word [relocationSize]byte
	for _, relocation := range b.relocations {
		binary.LittleEndian.PutUint32(word[:], relocation)
		_, _ = h.Write(word[:])
	}
	return h.Sum64()
}

func (s *shapes) freezer() *freezer {
	return &freezer{shapes: s, tables: map[string]uint32{}, texts: map[string]uint32{}, blocks: map[uint64]kept{}, seed: maphash.MakeSeed(), placed: map[placement]uint32{}}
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

func (c *Codec[T]) Freeze(value *T) (string, error) {
	f := c.shapes.freezer()
	root, err := f.place(unsafe.Pointer(value), c.root, 1)
	if err != nil {
		return "", err
	}
	return f.finish(root)
}

func (f *freezer) finish(root uint32) (string, error) {
	f.align()
	t := trailer{size: f.at(), relocations: uint32(len(f.relocations)), nested: uint32(f.nested.Len()), root: root}
	extent := uint64(f.out.Len()) + t.extent() - uint64(t.size)
	if extent > sizeLimit {
		return "", fmt.Errorf(errTooLarge, ErrUnsupported, extent)
	}
	f.out.Grow(int(extent) - f.out.Len())
	encoded := make([]byte, 0, max(relocationSize*len(f.relocations), trailerSize))
	for _, relocation := range f.relocations {
		encoded = binary.LittleEndian.AppendUint32(encoded, relocation)
	}
	f.out.Write(encoded)
	f.out.WriteString(f.nested.String())
	encoded = encoded[:0]
	for _, field := range [...]uint32{t.size, t.relocations, t.nested, t.root} {
		encoded = binary.LittleEndian.AppendUint32(encoded, field)
	}
	f.out.Write(encoded)
	f.out.Write(binary.LittleEndian.AppendUint32(encoded[:0], Checksum(0, f.out.String())))
	return f.out.String(), nil
}

func (f *freezer) align() {
	if gap := f.out.Len() % Alignment; gap != 0 {
		f.out.Write(padding[:Alignment-gap])
	}
}

func (f *freezer) at() uint32 { return uint32(f.out.Len()) }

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
	if uint64(f.out.Len())+uint64(size) > sizeLimit {
		return 0, fmt.Errorf(errTooLarge, ErrUnsupported, uint64(f.out.Len())+uint64(size))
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
	f.out.Write(b.bytes)
	for _, relocation := range b.relocations {
		f.relocations = append(f.relocations, at+relocation)
	}
	return at
}

func (f *freezer) holds(known kept, b block) bool {
	if int(known.size) != len(b.bytes) || int(known.count) != len(b.relocations) {
		return false
	}
	start := int(known.at)
	if f.out.String()[start:start+len(b.bytes)] != string(b.bytes) {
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
	f.out.WriteString(value)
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
	apart.spare = f.spare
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
	stored := make([]byte, 0, unsafe.Sizeof(frozenMap{}))
	for _, word := range [...]uint64{uint64(held.number), uint64(count), uint64(keysAt), uint64(valuesAt)} {
		stored = binary.NativeEndian.AppendUint64(stored, word)
	}
	frozen, err := apart.finish(apart.keep(block{bytes: stored}))
	if err != nil {
		return err
	}
	f.spare = apart.spare
	end, ok := f.tables[frozen]
	if !ok {
		f.nested.WriteString(frozen)
		end = uint32(f.nested.Len())
		f.tables[frozen] = end
	}
	b.set(at, uint64(end), holdsMap)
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

func Check(frozen string) error {
	if len(frozen) < trailerSize {
		return fmt.Errorf(errShort, ErrCorrupt, len(frozen), trailerSize)
	}
	t := trailerOf(frozen)
	if t.extent() != uint64(len(frozen)) {
		return fmt.Errorf(errExtent, ErrCorrupt, len(frozen), t.extent())
	}
	if Checksum(0, frozen[:len(frozen)-checksumSize]) != t.checksum {
		return fmt.Errorf(errChecksum, ErrCorrupt)
	}
	return nil
}

func (c *Codec[T]) Thaw(checked string) *T {
	_, root := c.shapes.thaw(checked)
	return (*T)(root)
}

// The collector does not see a map through the block that holds it, so the
// block's cleanup keeps its maps alive. A map lives in a block of its own:
// one pointing back into the block would keep it from ever being collected.
func (s *shapes) thaw(frozen string) (base, root unsafe.Pointer) {
	t := trailerOf(frozen)
	words := make([]uint64, max(t.size, Alignment)/Alignment)
	base = unsafe.Pointer(unsafe.SliceData(words))
	copy(memory.BorrowBytes(words)[:t.size], frozen)
	relocations := frozen[t.size : t.size+relocationSize*t.relocations]
	nested := frozen[len(relocations)+int(t.size):][:t.nested]
	var maps []unsafe.Pointer
	for at := 0; at < len(relocations); at += relocationSize {
		relocation := uint32At(relocations, at)
		word := (*uintptr)(unsafe.Add(base, relocation&^markMask))
		switch relocation & markMask {
		case pointsInside:
			*word += uintptr(base)
		case namesImplementation:
			*word = s.implementations[*word].table
		case holdsMap:
			built := s.table(s.thaw(ending(nested[:*word])))
			maps = append(maps, built)
			*word = uintptr(built)
		}
	}
	if len(maps) > 0 {
		runtime.AddCleanup(unsafe.SliceData(words), func([]unsafe.Pointer) {}, maps)
	}
	return base, unsafe.Add(base, t.root)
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
