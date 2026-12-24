package memory

import (
	"errors"
	"fmt"
	"math"
	"unsafe"
)

var (
	errNoBytes        = errors.New("at least one byte is needed")
	errNegativeOffset = errors.New("negative offset")
)

type mapAccess int

const (
	readShared mapAccess = iota
	writeShared
	writePrivate
)

type mappedRange struct {
	file fileMapping
	lead int
	n    int
}

func mapRange(fd uintptr, off int64, n int, access mapAccess) (mappedRange, error) {
	fail := func(err error) (mappedRange, error) {
		return mappedRange{}, fmt.Errorf("memory: map %d bytes at offset %d of descriptor %d: %w", n, off, int(fd), err)
	}
	if n <= 0 {
		return fail(errNoBytes)
	}
	if off < 0 {
		return fail(errNegativeOffset)
	}
	lead := int(off % int64(osMapAlign))
	if n > math.MaxInt-lead || off > math.MaxInt64-int64(n) {
		return fail(ErrTooLarge)
	}
	file, err := osMapFile(fd, off-int64(lead), lead+n, access)
	if err != nil {
		return fail(err)
	}
	return mappedRange{file: file, lead: lead, n: n}, nil
}

func (r *mappedRange) bytes() []byte {
	if r.file.p == nil {
		panic("memory: use of a mapping after it was closed")
	}
	return unsafe.Slice((*byte)(unsafe.Add(r.file.p, r.lead)), r.n)
}

func (r *mappedRange) close() error {
	if r.file.p == nil {
		return nil
	}
	file := r.file
	*r = mappedRange{}
	if err := file.unmap(); err != nil {
		return fmt.Errorf("memory: unmap %d bytes at %#x: %w", file.size, uintptr(file.p), err)
	}
	return nil
}

// ConstMapping is a range of an open file mapped read-only and shared: a file, a
// shared memory object, or a device such as a camera whose buffers are mapped at
// offsets of its descriptor. It differs from ConstFile in that the caller opened the
// descriptor and closes it.
//
// The bytes follow what others write to the file, and fault once the file is cut
// below them, as described at ConstFile. Memory shared with a process that is not
// trusted can therefore change between two reads, or fault, at any time: copy what
// has to be checked before it is used, and read it under debug.SetPanicOnFault.
type ConstMapping struct{ r mappedRange }

// NewConstMapping maps the n bytes at offset off of the file open as fd, which is
// what os.File.Fd returns or a raw descriptor. off need not be a multiple of the
// page size. The range may reach past the end of the file, but only the page that
// holds the end can be read there. fd is used during the call only, so it may be
// closed afterwards; but on Unix closing any descriptor of a file drops every POSIX
// record lock the process holds on it, including those of a database that has the
// same file open.
func NewConstMapping(fd uintptr, off int64, n int) (*ConstMapping, error) {
	r, err := mapRange(fd, off, n, readShared)
	if err != nil {
		return nil, err
	}
	return &ConstMapping{r: r}, nil
}

// Bytes returns the mapped bytes, valid until Close. Writing them always faults. It
// panics if m is closed.
func (m *ConstMapping) Bytes() []byte { return m.r.bytes() }

// Close unmaps the bytes, invalidating everything read from them without copying.
// Closing twice does nothing.
func (m *ConstMapping) Close() error { return m.r.close() }

// Mapping is a range of an open file mapped for reading and writing. See
// ConstMapping for what others writing to the file, or shortening it, does.
type Mapping struct{ r mappedRange }

// NewMapping maps the n bytes at offset off of the file open as fd, shared: a write
// goes to the file and is seen by everyone who maps or reads it. fd must be open for
// reading and writing; otherwise the arguments are those of NewConstMapping.
func NewMapping(fd uintptr, off int64, n int) (*Mapping, error) {
	return newMapping(fd, off, n, writeShared)
}

// NewPrivateMapping maps the n bytes at offset off of the file open as fd, copy on
// write: a write copies the page for this Mapping alone and never reaches the file.
// Whether a page that was not written follows later changes to the file is
// unspecified. fd needs to be open for reading only, so this is also the way to map
// a memory file that another process sealed against writing, which Linux before 6.7
// refuses to map shared. The arguments are those of NewConstMapping.
func NewPrivateMapping(fd uintptr, off int64, n int) (*Mapping, error) {
	return newMapping(fd, off, n, writePrivate)
}

func newMapping(fd uintptr, off int64, n int, access mapAccess) (*Mapping, error) {
	r, err := mapRange(fd, off, n, access)
	if err != nil {
		return nil, err
	}
	return &Mapping{r: r}, nil
}

// Bytes returns the mapped bytes, valid until Close or Resize. It panics if m is
// closed.
func (m *Mapping) Bytes() []byte { return m.r.bytes() }

// Populate makes the n bytes at off of m resident and writable now, in one batch, so
// that first use takes no page faults, like the function Populate. Contents do not
// change; a private mapping copies its pages. It is safe to call while other
// goroutines use the bytes. It panics if the range does not lie within m or if m is
// closed.
func (m *Mapping) Populate(off, n int) error {
	b := m.Bytes()[off : off+n]
	if n == 0 {
		return nil
	}
	return populate(unsafe.Pointer(unsafe.SliceData(b)), n)
}

// Close unmaps the bytes, invalidating everything read from them without copying.
// Closing twice does nothing.
func (m *Mapping) Close() error { return m.r.close() }
