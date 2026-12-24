package memory

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"unsafe"
)

const wordSize = int(unsafe.Sizeof(uint32(0)))

// ConstFile is an existing file of any format, or its first bytes, mapped
// read-only and shared: its bytes are read straight from the page cache, cost the
// Go heap nothing, and follow what other processes write to the file. Reading it
// from several goroutines at once is safe, but Close must not run at the same
// time as a read.
//
// The mapping does not keep the file from shrinking. On Unix, reading a page
// that lies wholly past the new end of the file faults, which ends the process
// unless debug.SetPanicOnFault turns it into a panic, so map only files whose
// writers replace them by renaming, or never cut them below the mapped length.
// Windows refuses to shrink a mapped file.
//
// The file stays open until Close, because on Unix closing any descriptor of a
// file drops every POSIX record lock the process holds on it, including those of
// a database that has the same file open. Close a ConstFile only after that
// database.
type ConstFile struct {
	f       *os.File
	mapping fileMapping
}

// OpenConstFile maps the file at path as long as it is now. An empty file is
// valid and has no bytes.
func OpenConstFile(path string) (*ConstFile, error) {
	return openMapped(path, func(f *os.File) (*ConstFile, error) {
		size, err := mappableSize(f)
		if err != nil {
			return nil, err
		}
		return newConstFile(f, size)
	})
}

// OpenConstFilePrefix maps the first n bytes of the file at path, which may be
// longer and may grow. A shorter file returns an error wrapping
// io.ErrUnexpectedEOF.
func OpenConstFilePrefix(path string, n int) (*ConstFile, error) {
	if _, err := byteSize[byte](n); err != nil {
		return nil, err
	}
	return openMapped(path, func(f *os.File) (*ConstFile, error) {
		size, err := mappedFileSize(f)
		if err != nil {
			return nil, err
		}
		if size < int64(n) {
			return nil, fmt.Errorf("memory: %s: %d bytes is shorter than the %d to map: %w", f.Name(), size, n, io.ErrUnexpectedEOF)
		}
		return newConstFile(f, n)
	})
}

func openMapped[M any](path string, mapped func(*os.File) (*M, error)) (*M, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("memory: %w", err)
	}
	m, err := mapped(f)
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return m, nil
}

func newConstFile(f *os.File, size int) (*ConstFile, error) {
	if size == 0 {
		return &ConstFile{f: f}, nil
	}
	m, err := mapReadOnly(f, size)
	if err != nil {
		return nil, err
	}
	return &ConstFile{f: f, mapping: m}, nil
}

func mapReadOnly(f *os.File, size int) (fileMapping, error) {
	m, err := osMapFile(f.Fd(), 0, size, readShared)
	if err != nil {
		return fileMapping{}, fmt.Errorf("memory: map %d bytes of %s read-only: %w", size, f.Name(), err)
	}
	return m, nil
}

func mappedFileSize(f *os.File) (int64, error) {
	info, err := f.Stat()
	if err != nil {
		return 0, fmt.Errorf("memory: size of file to map: %w", err)
	}
	return info.Size(), nil
}

func mappableSize(f *os.File) (int, error) {
	size, err := mappedFileSize(f)
	if err != nil {
		return 0, err
	}
	if size > math.MaxInt {
		return 0, fmt.Errorf("memory: %s: %d bytes do not fit in the address space: %w", f.Name(), size, ErrTooLarge)
	}
	return int(size), nil
}

// Bytes returns the mapped bytes, valid until Close. Reading them later, through
// this slice or anything borrowed from it, faults or reads whatever was mapped
// there since, and writing them always faults. Bytes that another process is
// writing may be seen half written; read those with LoadUint32. It panics if c is
// closed.
func (c *ConstFile) Bytes() []byte {
	c.checkOpen()
	return unsafe.Slice((*byte)(c.mapping.p), c.mapping.size)
}

// LoadUint32 atomically loads the four bytes at offset off, in the byte order of
// the machine. It is for words that another process or connection stores while c
// is mapped: each is seen whole, and loads happen in program order, so a writer's
// protocol of counters or repeated headers can be followed. Several loads are not
// one snapshot. It panics if off is not a multiple of four, if the word does not
// lie within the mapped bytes, or if c is closed.
func (c *ConstFile) LoadUint32(off int) uint32 {
	if off&(wordSize-1) != 0 || uint(off) >= uint(c.mapping.size&^(wordSize-1)) {
		c.refuseLoad(off)
	}
	return atomic.LoadUint32((*uint32)(unsafe.Add(c.mapping.p, off)))
}

func (c *ConstFile) refuseLoad(off int) {
	c.checkOpen()
	if off%wordSize != 0 {
		panic(fmt.Sprintf("memory: load of a uint32 at offset %d, which is not a multiple of %d", off, wordSize))
	}
	panic(fmt.Sprintf("memory: load of a uint32 at offset %d out of range with length %d", off, c.mapping.size))
}

func (c *ConstFile) checkOpen() {
	if c.f == nil {
		panic("memory: use of a mapped file after it was closed")
	}
}

// Close unmaps the file and closes it, invalidating everything read from it
// without copying. Closing twice does nothing.
func (c *ConstFile) Close() error {
	if c.f == nil {
		return nil
	}
	var errs []error
	if c.mapping.p != nil {
		if err := c.mapping.unmap(); err != nil {
			errs = append(errs, fmt.Errorf("memory: unmap %s: %w", c.f.Name(), err))
		}
	}
	if err := c.f.Close(); err != nil {
		errs = append(errs, fmt.Errorf("memory: close mapped file: %w", err))
	}
	*c = ConstFile{}
	return errors.Join(errs...)
}
