package hostfs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	memory "github.com/stubbedev/memory-go"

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

// OS is the file system of the host as an fs.FS, in which every path has the name that Name
// gives.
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

// ReadFile takes a path of the host and not a name of the fs.FS, as every function here does
// that has abs.
func ReadFile(fsys fs.FS, abs string) ([]byte, error) { return fs.ReadFile(fsys, Name(abs)) }

// ReadString is ReadFile without copying what was read.
func ReadString(fsys fs.FS, abs string) (string, error) {
	data, err := ReadFile(fsys, abs)
	return memory.BorrowString(data), err
}

// IsDir is false when it cannot be told.
func IsDir(fsys fs.FS, abs string) bool {
	info, err := fs.Stat(fsys, Name(abs))
	return err == nil && info.IsDir()
}

// OnVolumeOf cleans a path and gives it the volume of ref where it has none, as \\dir has on
// Windows.
func OnVolumeOf(p, ref string) string {
	if filepath.VolumeName(p) == token.TextNone {
		p = filepath.VolumeName(ref) + p
	}
	return filepath.Clean(p)
}
