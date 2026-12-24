//go:build unix

package memory

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/unix"
)

var osMapAlign = osPageSize

type fileMapping struct {
	p    unsafe.Pointer
	size int
}

func osMapFile(fd uintptr, off int64, size int, access mapAccess) (fileMapping, error) {
	prot, flags := unix.PROT_READ, unix.MAP_SHARED
	if access != readShared {
		prot |= unix.PROT_WRITE
	}
	if access == writePrivate {
		flags = unix.MAP_PRIVATE
	}
	p, err := unix.MmapPtr(int(fd), off, nil, uintptr(size), prot, flags)
	return fileMapping{p: p, size: size}, err
}

func (m fileMapping) unmap() error { return unix.MunmapPtr(m.p, uintptr(m.size)) }

func syncDir(path string) error {
	d, err := os.Open(filepath.Clean(path))
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
