package memory

import (
	"fmt"
	"unsafe"

	"github.com/stubbedev/memory-go/internal/raw"
)

// BorrowString returns b as a string without copying, for passing a reused
// buffer to code that takes a string, such as a map lookup. The string and every
// substring of it are b itself: they are valid until b is next written, freed or
// unmapped, and reading one after that sees the new bytes or freed memory. Clone
// it with strings.Clone to keep it longer. If b is never written again the string
// is an ordinary one, which keeps b alive.
func BorrowString(b []byte) string { return unsafe.String(unsafe.SliceData(b), len(b)) }

// BorrowStringBytes returns the bytes of s without copying, for passing a string
// to code that only reads a []byte, such as a checksum. They must never be
// written: the bytes of a constant fault, and any other string would change for
// everyone who holds it. They are valid as long as s is.
func BorrowStringBytes(s string) []byte { return raw.TextBytes(s) }

// BorrowBytes returns the memory of elems as bytes, in the byte order of the
// machine, without copying, for bulk copies into and out of a typed slice. Both
// slices are the same memory: writing one changes the other, and the bytes are
// valid as long as elems is. T must be plain data, or BorrowBytes panics naming the
// field that holds Go pointers. Padding inside T is included and its contents are
// unspecified.
func BorrowBytes[T any](elems []T) []byte {
	mustBePlain[T]()
	var zero T
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(elems))), len(elems)*int(unsafe.Sizeof(zero)))
}

// BorrowValueBytes returns the memory of *p as bytes, like BorrowBytes for a single
// value.
func BorrowValueBytes[T any](p *T) []byte {
	mustBePlain[T]()
	return raw.ValueBytes(p)
}

// BorrowSlice returns b as a []T without copying, for reading and writing whole
// elements of a buffer or a mapping, in the byte order of the machine. Both slices
// are the same memory: writing one changes the other, and the elements are valid as
// long as b is. BorrowSlice panics if T holds Go pointers, if len(b) is not a whole
// number of Ts, or if b does not start at an address T may have. Use it where b is
// known to fit, such as pixels in a buffer the program allocated, and BorrowRange
// where the layout comes from a file or another process.
func BorrowSlice[T any](b []byte) []T {
	mustBePlain[T]()
	if !fits[T](b) {
		refuseSlice[T](b)
	}
	return elemsOf[T](b)
}

// BorrowRange returns the n Ts that start off bytes into b without copying, like
// BorrowSlice, for offsets and counts that come from a file or another process. It
// returns an error if they do not lie within b, are not aligned for T, or if T holds
// Go pointers.
func BorrowRange[T any](b []byte, off, n int) ([]T, error) {
	if _, err := byteSize[T](n); err != nil {
		return nil, err
	}
	var zero T
	size := n * int(unsafe.Sizeof(zero))
	if off < 0 || off > len(b) || size > len(b)-off {
		return nil, fmt.Errorf("memory: %d×%T of %d bytes at offset %d do not lie within %d bytes", n, zero, unsafe.Sizeof(zero), off, len(b))
	}
	part := b[off : off+size : off+size]
	if !fits[T](part) {
		return nil, fmt.Errorf("memory: %d×%T at offset %d: %s", n, zero, off, misfit[T](part))
	}
	return elemsOf[T](part), nil
}

func refuseSlice[T any](b []byte) { panic("memory: " + misfit[T](b)) }

func fits[T any](b []byte) bool {
	var zero T
	size := unsafe.Sizeof(zero)
	return size > 0 && uintptr(len(b))%size == 0 &&
		(len(b) == 0 || uintptr(unsafe.Pointer(unsafe.SliceData(b)))%unsafe.Alignof(zero) == 0)
}

func misfit[T any](b []byte) string {
	var zero T
	size := unsafe.Sizeof(zero)
	switch {
	case size == 0:
		return fmt.Sprintf("%d bytes cannot be read as %T, which has no size", len(b), zero)
	case uintptr(len(b))%size != 0:
		return fmt.Sprintf("%d bytes are not a whole number of %T of %d bytes", len(b), zero, size)
	}
	return fmt.Sprintf("bytes at %p are not aligned for %T, which needs a multiple of %d", b, zero, unsafe.Alignof(zero))
}

func elemsOf[T any](b []byte) []T {
	var zero T
	return unsafe.Slice((*T)(unsafe.Pointer(unsafe.SliceData(b))), uintptr(len(b))/unsafe.Sizeof(zero))
}

// OffsetWithin returns where in outer the bytes of inner are, and whether they lie
// wholly inside it, by comparing addresses rather than contents. It tells a slice of
// a mapping or a buffer from a copy. An empty inner lies in nothing.
func OffsetWithin(outer, inner []byte) (int, bool) {
	if len(inner) == 0 {
		return 0, false
	}
	base, at := uintptr(unsafe.Pointer(unsafe.SliceData(outer))), uintptr(unsafe.Pointer(unsafe.SliceData(inner)))
	if at < base || at-base > uintptr(len(outer)) || uintptr(len(inner)) > uintptr(len(outer))-(at-base) {
		return 0, false
	}
	return int(at - base), true
}

func mustBePlain[T any]() {
	if err := checkType[T](); err != nil {
		panic(err.Error())
	}
}

// StringIdentity names a string by where its bytes are rather than by what they
// say, so comparing or hashing one costs the same however long the string is. It
// is comparable and may key a map. Two strings with equal identities are the same
// bytes; strings with different ones may still be equal text. reflect.DeepEqual
// agrees with ==. All empty strings share the zero StringIdentity.
//
// A StringIdentity keeps the bytes of an ordinary Go string alive, so no other
// string can take over its address while it is held. That does not extend to
// strings that borrow memory, from BorrowString, ConstString or String.String:
// their identity means nothing once that memory is written, freed or unmapped.
type StringIdentity struct {
	p unsafe.Pointer
	n int
}

// IdentityOf returns the identity of s.
func IdentityOf(s string) StringIdentity {
	if s == "" {
		return StringIdentity{}
	}
	return StringIdentity{p: unsafe.Pointer(unsafe.StringData(s)), n: len(s)}
}
