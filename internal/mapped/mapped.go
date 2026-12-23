package mapped

import (
	"errors"
	"fmt"
	"os"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

const (
	errMap   = "cannot map %s: %w"
	errUnmap = "cannot unmap %s: %w"
)

// File is a read-only mapping. Each owner closes it, and the last one unmaps it.
type File struct {
	path   string
	data   []byte
	owners atomic.Int32
}

func Open(path string) (mapping *File, err error) {
	file, err := os.Open(path) //nolint:gosec
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	mapping = &File{path: path}
	mapping.owners.Store(1)
	if info.Size() == 0 {
		return mapping, nil
	}
	if mapping.data, err = unix.Mmap(int(file.Fd()), 0, int(info.Size()), unix.PROT_READ, unix.MAP_PRIVATE); err != nil {
		return nil, fmt.Errorf(errMap, path, err)
	}
	return mapping, nil
}

func (f *File) Bytes() []byte { return f.data }

func (f *File) Share() *File {
	if f != nil {
		f.owners.Add(1)
	}
	return f
}

func (f *File) Close() error {
	if f == nil || f.owners.Add(-1) > 0 || f.data == nil {
		return nil
	}
	data := f.data
	f.data = nil
	if err := unix.Munmap(data); err != nil {
		return fmt.Errorf(errUnmap, f.path, err)
	}
	return nil
}
