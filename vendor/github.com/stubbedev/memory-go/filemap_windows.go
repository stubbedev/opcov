package memory

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const osMapAlign = 64 << 10

type fileMapping struct {
	p       unsafe.Pointer
	size    int
	section uintptr
}

func osMapFile(fd uintptr, off int64, size int, access mapAccess) (fileMapping, error) {
	protect, view := uint32(windows.PAGE_READONLY), uint32(windows.FILE_MAP_READ)
	switch access {
	case writeShared:
		protect, view = windows.PAGE_READWRITE, windows.FILE_MAP_WRITE
	case writePrivate:
		protect, view = windows.PAGE_WRITECOPY, windows.FILE_MAP_COPY
	}
	section, err := windows.CreateFileMapping(windows.Handle(fd), nil, protect, 0, 0, nil)
	if err != nil {
		return fileMapping{}, err
	}
	addr, err := windows.MapViewOfFile(section, view, uint32(uint64(off)>>32), uint32(off), uintptr(size))
	if err != nil {
		return fileMapping{}, errors.Join(err, windows.CloseHandle(section))
	}
	return fileMapping{p: pointerAt(addr), size: size, section: uintptr(section)}, nil
}

func (m fileMapping) unmap() error {
	return errors.Join(windows.UnmapViewOfFile(uintptr(m.p)), windows.CloseHandle(windows.Handle(m.section)))
}

func syncDir(string) error { return nil }
