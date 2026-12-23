package mapped

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

const (
	errMap   = "cannot map %s: %w"
	errUnmap = "cannot unmap %s: %w"
)

type File struct {
	path string
	data []byte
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
	if info.Size() == 0 {
		return mapping, nil
	}
	if mapping.data, err = unix.Mmap(int(file.Fd()), 0, int(info.Size()), unix.PROT_READ, unix.MAP_PRIVATE); err != nil {
		return nil, fmt.Errorf(errMap, path, err)
	}
	return mapping, nil
}

func (f *File) Bytes() []byte { return f.data }

func (f *File) Close() error {
	if f == nil || f.data == nil {
		return nil
	}
	data := f.data
	f.data = nil
	if err := unix.Munmap(data); err != nil {
		return fmt.Errorf(errUnmap, f.path, err)
	}
	return nil
}
