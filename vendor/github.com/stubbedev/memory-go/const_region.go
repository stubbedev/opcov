package memory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"unsafe"
)

// ConstRegion is a region file mapped read-only: the elements a Region wrote,
// readable by any number of processes through the shared page cache and costing
// the Go heap nothing. Writing through it is impossible by its type, and the
// mapping itself is read-only. It sees the elements the file held when opened;
// a writer that later truncates the file makes reading the dropped elements
// fault. Reading it from several goroutines at once is safe.
type ConstRegion[T any] struct {
	base    *T
	n       int
	mapping constMapping
	f       *os.File
}

// OpenConstRegion opens the region file at path read-only, like
// NewConstRegionFile. The ConstRegion owns the file and closes it in Close.
func OpenConstRegion[T any](path string) (*ConstRegion[T], error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("memory: open region: %w", err)
	}
	r, err := NewConstRegionFile[T](f)
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return r, nil
}

// NewConstRegionFile maps f, a region file open for reading, read-only. A file
// written for a different element type returns ErrRegionMismatch, and anything
// that is not a region file, an empty one included, ErrNotRegionFile. On
// success r owns f and closes it in Close; on error f is left open.
func NewConstRegionFile[T any](f *os.File) (*ConstRegion[T], error) {
	size, err := regionFileSize(f)
	if err != nil {
		return nil, err
	}
	h, err := readRegionHeader(f, reflect.TypeFor[T](), size)
	if err != nil {
		return nil, err
	}
	n, err := regionLength(f.Name(), &h, size)
	if err != nil {
		return nil, err
	}
	if _, err := byteSize[T](n); err != nil {
		return nil, err
	}
	var zero T
	mapped := regionHeaderSize + n*int(unsafe.Sizeof(zero))
	m, err := mapReadOnly(f, mapped)
	if err != nil {
		return nil, fmt.Errorf("memory: map %d bytes of %s read-only: %w", mapped, f.Name(), err)
	}
	return &ConstRegion[T]{base: (*T)(unsafe.Add(m.p, regionHeaderSize)), n: n, mapping: m, f: f}, nil
}

// Len returns the number of elements.
func (r *ConstRegion[T]) Len() int { return r.n }

// IndexAt returns the Index of element i. It panics if i is out of range.
func (r *ConstRegion[T]) IndexAt(i int) Index[T] { return indexAt[T](i, r.n-1, r.n) }

// At returns a copy of the element i refers to. It panics if i is nil or past
// the end.
func (r *ConstRegion[T]) At(i Index[T]) T { return *elemAt(r.base, r.n, i) }

// Ref returns a read-only reference to the element i refers to, valid until
// Close. It panics if i is nil or past the end.
func (r *ConstRegion[T]) Ref(i Index[T]) ConstRef[T] { return ConstRef[T]{p: elemAt(r.base, r.n, i)} }

// Elems returns a read-only handle to the elements, valid until Close.
func (r *ConstRegion[T]) Elems() ConstView[T] {
	if r.n == 0 {
		return ConstView[T]{}
	}
	return ConstView[T]{p: r.base, n: r.n}
}

// File returns the file backing r. It stays owned by r.
func (r *ConstRegion[T]) File() *os.File { return r.f }

// Close unmaps r and closes its file, invalidating every reference into it.
// Closing twice does nothing.
func (r *ConstRegion[T]) Close() error {
	if r.f == nil {
		return nil
	}
	var errs []error
	if err := r.mapping.unmap(); err != nil {
		errs = append(errs, fmt.Errorf("memory: unmap %s: %w", r.f.Name(), err))
	}
	if err := r.f.Close(); err != nil {
		errs = append(errs, fmt.Errorf("memory: close region file: %w", err))
	}
	*r = ConstRegion[T]{}
	return errors.Join(errs...)
}
