package hostfs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"unsafe"

	"github.com/stubbedev/phpkit/token"
)

const (
	UNCPrefix       = `\\`
	opOpen          = "open"
	opRead          = "read"
	opReadDirectory = "readdir"
	opStat          = "stat"
	opLstat         = "lstat"
	opReadLink      = "readlink"
	errReading      = "reading %s: %w"
	errListing      = "listing %s: %w"
)

type host struct{}

func ReadError(name string, err error) error { return fmt.Errorf(errReading, name, err) }

func ListError(dir string, err error) error { return fmt.Errorf(errListing, dir, err) }

func OS() fs.FS { return host{} }

func (host) Open(name string) (fs.File, error) {
	abs, err := absOf(opOpen, name)
	if err != nil {
		return nil, err
	}
	return os.Open(abs) //nolint:gosec // opening any host path is what this file system is for
}

func (host) ReadFile(name string) ([]byte, error) {
	abs, err := absOf(opRead, name)
	if err != nil {
		return nil, err
	}
	return readFile(abs)
}

func (host) ReadDir(name string) ([]fs.DirEntry, error) {
	abs, err := absOf(opReadDirectory, name)
	if err != nil {
		return nil, err
	}
	return os.ReadDir(abs)
}

func (host) Stat(name string) (fs.FileInfo, error) {
	abs, err := absOf(opStat, name)
	if err != nil {
		return nil, err
	}
	return os.Stat(abs)
}

func (host) Lstat(name string) (fs.FileInfo, error) {
	abs, err := absOf(opLstat, name)
	if err != nil {
		return nil, err
	}
	return os.Lstat(abs)
}

func (host) ReadLink(name string) (string, error) {
	abs, err := absOf(opReadLink, name)
	if err != nil {
		return token.TextNone, err
	}
	return os.Readlink(abs)
}

func absOf(op, name string) (string, error) {
	if !fs.ValidPath(name) {
		return token.TextNone, &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	return Abs(name), nil
}

func ReadFile(fsys fs.FS, abs string) ([]byte, error) { return fs.ReadFile(fsys, Name(abs)) }

func ReadString(fsys fs.FS, abs string) (string, error) {
	data, err := ReadFile(fsys, abs)
	return unsafe.String(unsafe.SliceData(data), len(data)), err //nolint:gosec // fs.ReadFile gives the caller its own copy, so the string takes it over unchanged
}

func IsDir(fsys fs.FS, abs string) bool {
	info, err := fs.Stat(fsys, Name(abs))
	return err == nil && info.IsDir()
}

func OnVolumeOf(p, ref string) string {
	if filepath.VolumeName(p) == token.TextNone {
		p = filepath.VolumeName(ref) + p
	}
	return filepath.Clean(p)
}
