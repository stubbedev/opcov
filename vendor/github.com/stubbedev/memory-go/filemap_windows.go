package memory

import (
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

type constMapping struct {
	p       unsafe.Pointer
	size    int
	section uintptr
}

func mapReadOnly(f *os.File, size int) (constMapping, error) {
	section, err := windows.CreateFileMapping(windows.Handle(f.Fd()), nil, windows.PAGE_READONLY, 0, 0, nil)
	if err != nil {
		return constMapping{}, err
	}
	addr, err := windows.MapViewOfFile(section, windows.FILE_MAP_READ, 0, 0, uintptr(size))
	if err != nil {
		return constMapping{}, errors.Join(err, windows.CloseHandle(section))
	}
	return constMapping{p: pointerAt(addr), size: size, section: uintptr(section)}, nil
}

func (m constMapping) unmap() error {
	return errors.Join(windows.UnmapViewOfFile(uintptr(m.p)), windows.CloseHandle(windows.Handle(m.section)))
}

func syncDir(string) error { return nil }
