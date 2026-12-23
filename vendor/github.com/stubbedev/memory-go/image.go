package memory

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"unsafe"
)

const (
	imageMagic      = "memgoimg"
	imageVersion    = 1
	imageKindSize   = 32
	imageAlign      = 64
	imageHeaderSize = int(unsafe.Sizeof(imageHeader{}))
	imageEntrySize  = int(unsafe.Sizeof(imageEntry{}))
)

var (
	// ErrNotImageFile reports a file that does not hold an Image: wrong magic,
	// format version or byte order, or a section table or section that does not
	// fit in the file.
	ErrNotImageFile = errors.New("not an image file")
	// ErrImageMismatch reports an image of another kind than the one asked for,
	// or a section read as a type other than the one it was written with.
	ErrImageMismatch = errors.New("image holds something else")
)

type imageHeader struct {
	magic    [8]byte
	order    uint32
	version  uint32
	kind     [imageKindSize]byte
	sections uint32
	_        uint32
	table    uint64
}

type imageEntry struct {
	elem   elemStamp
	count  uint64
	offset uint64
}

type imageSection struct {
	elem elemStamp
	p    unsafe.Pointer
	n    int
	size int
}

func (s *imageSection) bytes() []byte { return unsafe.Slice((*byte)(s.p), s.size) }

// ImageBuilder collects the sections of an Image in memory from an allocator.
// Free releases them if the Image is never built. It is not safe for
// concurrent use.
type ImageBuilder struct {
	alloc    Allocator
	kind     string
	sections []imageSection
}

// NewImageBuilder returns an empty ImageBuilder for an Image of the given kind,
// a name of at most 32 bytes that OpenImage checks, such as "hashmap.Frozen".
func NewImageBuilder(a Allocator, kind string) (*ImageBuilder, error) {
	if len(kind) > imageKindSize {
		return nil, fmt.Errorf("memory: image kind %q is longer than %d bytes: %w", kind, imageKindSize, ErrTooLarge)
	}
	return &ImageBuilder{alloc: a, kind: kind}, nil
}

// MakeSection adds a section of n zeroed Ts to b and returns it to fill. T
// must be plain data, holding no memory handles either, since their addresses
// mean nothing once written to a file; otherwise the error wraps
// ErrHoldsPointers. The elements must not be written once b is built.
func MakeSection[T any](b *ImageBuilder, n int) ([]T, error) {
	t := reflect.TypeFor[T]()
	if err := pointerVerdict(t, noHandles); err != nil {
		return nil, err
	}
	size, err := byteSize[T](n)
	if err != nil {
		return nil, err
	}
	p, err := b.alloc.alloc(size, alignOf[T](), zeroed)
	if err != nil {
		return nil, fmt.Errorf("memory: allocate image section of %d×%s: %w", n, t, err)
	}
	b.sections = append(b.sections, imageSection{elem: stampOf(t), p: p, n: n, size: size})
	return unsafe.Slice((*T)(p), n), nil
}

// Build returns the Image holding b's sections. b must not be used afterwards.
func (b *ImageBuilder) Build() *Image {
	img := &Image{kind: b.kind, sections: b.sections, alloc: b.alloc}
	*b = ImageBuilder{}
	return img
}

// Free releases b's sections. b must not be used afterwards.
func (b *ImageBuilder) Free() error {
	err := freeSections(b.alloc, b.sections)
	*b = ImageBuilder{}
	return err
}

func freeSections(a Allocator, sections []imageSection) error {
	errs := make([]error, 0, len(sections))
	for _, s := range sections {
		errs = append(errs, a.free(s.p, s.size))
	}
	return errors.Join(errs...)
}

// Image is an immutable sequence of typed sections of plain data, held either in
// memory from an ImageBuilder or in a file mapped read-only by OpenImage. The
// frozen containers keep their contents in one, so they can be written to a
// file and mapped back without decoding. Reading it from several goroutines at
// once is safe.
type Image struct {
	kind     string
	sections []imageSection
	alloc    Allocator
	mapping  constMapping
}

// Kind returns the kind the Image was built with.
func (img *Image) Kind() string { return img.kind }

// Len returns the number of sections.
func (img *Image) Len() int { return len(img.sections) }

// Section returns section i of img as Ts, valid until img is closed. A section
// written with a type of another size, alignment or layout returns
// ErrImageMismatch, as does i out of range.
func Section[T any](img *Image, i int) (ConstView[T], error) {
	if i < 0 || i >= len(img.sections) {
		return ConstView[T]{}, fmt.Errorf("memory: %s image: section %d of %d: %w", img.kind, i, len(img.sections), ErrImageMismatch)
	}
	t := reflect.TypeFor[T]()
	s := &img.sections[i]
	want := stampOf(t)
	if d := s.elem.differs(t, &want); d != "" {
		return ConstView[T]{}, fmt.Errorf("memory: %s image: section %d %s: %w", img.kind, i, d, ErrImageMismatch)
	}
	if s.n == 0 {
		return ConstView[T]{}, nil
	}
	return ConstView[T]{p: (*T)(s.p), n: s.n}, nil
}

// Close releases img, invalidating every view of its sections. Closing twice
// does nothing.
func (img *Image) Close() error {
	var err error
	switch {
	case img.alloc != nil:
		err = freeSections(img.alloc, img.sections)
	case img.mapping.p != nil:
		if uerr := img.mapping.unmap(); uerr != nil {
			err = fmt.Errorf("memory: unmap %s image: %w", img.kind, uerr)
		}
	}
	*img = Image{}
	return err
}

func (img *Image) header() imageHeader {
	h := imageHeader{order: regionOrder, version: imageVersion, sections: uint32(len(img.sections))}
	copy(h.magic[:], imageMagic)
	copy(h.kind[:], img.kind)
	return h
}

// WriteFile writes img to path atomically: to a temporary file in the same
// directory, synced to stable storage, then renamed over path. A crash leaves
// either the old file or the new one.
func (img *Image) WriteFile(path string) error {
	path = filepath.Clean(path)
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("memory: write image: %w", err)
	}
	if err := img.writeTo(f); err != nil {
		return errors.Join(fmt.Errorf("memory: write image to %s: %w", f.Name(), err), f.Close(), os.Remove(f.Name()))
	}
	if err := f.Close(); err != nil {
		return errors.Join(fmt.Errorf("memory: close image file: %w", err), os.Remove(f.Name()))
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return errors.Join(fmt.Errorf("memory: write image: %w", err), os.Remove(f.Name()))
	}
	if err := syncDir(filepath.Dir(path)); err != nil {
		return fmt.Errorf("memory: sync directory of %s: %w", path, err)
	}
	return nil
}

func (img *Image) writeTo(f *os.File) error {
	entries := make([]imageEntry, len(img.sections))
	offset := int64(imageHeaderSize)
	for i := range img.sections {
		s := &img.sections[i]
		offset = alignUp(offset, imageAlign)
		entries[i] = imageEntry{elem: s.elem, count: uint64(s.n), offset: uint64(offset)}
		if s.n > 0 {
			if _, err := f.WriteAt(s.bytes(), offset); err != nil {
				return err
			}
			offset += int64(s.size)
		}
	}
	h := img.header()
	h.table = uint64(alignUp(offset, imageAlign))
	if len(entries) > 0 {
		table := unsafe.Slice((*byte)(unsafe.Pointer(&entries[0])), len(entries)*imageEntrySize)
		if _, err := f.WriteAt(table, int64(h.table)); err != nil {
			return err
		}
	}
	if _, err := f.WriteAt(unsafe.Slice((*byte)(unsafe.Pointer(&h)), imageHeaderSize), 0); err != nil {
		return err
	}
	return f.Sync()
}

// OpenImage maps the image file at path read-only, so its sections are read
// straight from the page cache, shared by every process mapping it, and cost
// the Go heap nothing. A file of another kind returns ErrImageMismatch, and
// anything that is not an image file ErrNotImageFile. The file's structure is
// checked; the contents of its sections are trusted.
func OpenImage(path, kind string) (*Image, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("memory: open image: %w", err)
	}
	defer f.Close()
	size, err := regionFileSize(f)
	if err != nil {
		return nil, err
	}
	var h imageHeader
	if size < int64(imageHeaderSize) {
		return nil, fmt.Errorf("memory: %s: %d bytes is shorter than an image header: %w", f.Name(), size, ErrNotImageFile)
	}
	if _, err := io.ReadFull(f, unsafe.Slice((*byte)(unsafe.Pointer(&h)), imageHeaderSize)); err != nil {
		return nil, fmt.Errorf("memory: read image header: %w", err)
	}
	if err := h.match(f.Name(), kind, size); err != nil {
		return nil, err
	}
	m, err := mapReadOnly(f, int(size))
	if err != nil {
		return nil, fmt.Errorf("memory: map %d bytes of %s read-only: %w", size, f.Name(), err)
	}
	sections, err := mappedSections(f.Name(), m, &h)
	if err != nil {
		return nil, errors.Join(err, m.unmap())
	}
	return &Image{kind: kind, sections: sections, mapping: m}, nil
}

func (h *imageHeader) match(name, kind string, size int64) error {
	var want imageHeader
	copy(want.magic[:], imageMagic)
	copy(want.kind[:], kind)
	switch {
	case h.magic != want.magic:
		return fmt.Errorf("memory: %s: magic %q, want %q: %w", name, h.magic[:], imageMagic, ErrNotImageFile)
	case h.order != regionOrder:
		return fmt.Errorf("memory: %s: written with the other byte order: %w", name, ErrNotImageFile)
	case h.version != imageVersion:
		return fmt.Errorf("memory: %s: format version %d, want %d: %w", name, h.version, imageVersion, ErrNotImageFile)
	case h.kind != want.kind:
		return fmt.Errorf("memory: %s: holds a %q image, want %q: %w", name, kindName(h.kind), kind, ErrImageMismatch)
	case size > math.MaxInt:
		return fmt.Errorf("memory: %s: %d bytes do not fit in the address space: %w", name, size, ErrTooLarge)
	case h.table > uint64(size) || uint64(h.sections) > (uint64(size)-h.table)/uint64(imageEntrySize):
		return fmt.Errorf("memory: %s: section table of %d entries at %d overruns the file's %d bytes: %w", name, h.sections, h.table, size, ErrNotImageFile)
	}
	return nil
}

func kindName(k [imageKindSize]byte) string { return string(bytes.TrimRight(k[:], "\x00")) }

func mappedSections(name string, m constMapping, h *imageHeader) ([]imageSection, error) {
	size := uint64(m.size)
	sections := make([]imageSection, h.sections)
	for i := range sections {
		e := (*imageEntry)(unsafe.Add(m.p, int(h.table)+i*imageEntrySize))
		elemSize := max(e.elem.size, 1)
		if e.offset%imageAlign != 0 || e.offset > size || e.count > (size-e.offset)/elemSize {
			return nil, fmt.Errorf("memory: %s: section %d of %d×%d bytes at %d overruns the file's %d bytes: %w", name, i, e.count, e.elem.size, e.offset, size, ErrNotImageFile)
		}
		sections[i] = imageSection{
			elem: e.elem,
			p:    unsafe.Add(m.p, int(e.offset)),
			n:    int(e.count),
			size: int(e.count * e.elem.size),
		}
	}
	return sections, nil
}
