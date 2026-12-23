//go:build unix

package memory

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/unix"
)

type constMapping struct {
	p    unsafe.Pointer
	size int
}

func mapReadOnly(f *os.File, size int) (constMapping, error) {
	p, err := unix.MmapPtr(int(f.Fd()), 0, nil, uintptr(size), unix.PROT_READ, unix.MAP_SHARED)
	return constMapping{p: p, size: size}, err
}

func (m constMapping) unmap() error { return unix.MunmapPtr(m.p, uintptr(m.size)) }

func syncDir(path string) error {
	d, err := os.Open(filepath.Clean(path))
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
