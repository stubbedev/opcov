package hostfs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/stubbedev/phpkit/token"
)

const (
	direntBuffer  = 8 << 10
	direntReclen  = int(unsafe.Offsetof(unix.Dirent{}.Reclen))
	direntType    = int(unsafe.Offsetof(unix.Dirent{}.Type))
	direntName    = int(unsafe.Offsetof(unix.Dirent{}.Name))
	openDirectory = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC
	opOpenDir     = "openat"
	opReadDir     = "getdents"
	opStatEntry   = "fstatat"
	nul           = 0
)

var (
	currentDir = []byte(token.TextCurrentDir)
	parentDir  = []byte(token.TextParentDir)
)

type dirEntry struct {
	at, length uint32
	dir        bool
}

type walker struct {
	path    []byte
	dirents []byte
	names   []byte
	entries []dirEntry
	visit   Visit
}

func walkHost(root string, visit Visit) error {
	fd, err := openPath(root, openDirectory)
	if err != nil {
		return visitUnopened(root, visit, err)
	}
	if !visit(root, true) {
		return unix.Close(fd)
	}
	w := walker{path: []byte(root), dirents: make([]byte, direntBuffer), visit: visit}
	return w.walk(fd)
}

func visitUnopened(root string, visit Visit, openErr error) error {
	var st unix.Stat_t
	if err := retryEINTR(func() error { return unix.Stat(root, &st) }); err != nil {
		return &fs.PathError{Op: opStat, Path: root, Err: err}
	}
	dir := st.Mode&unix.S_IFMT == unix.S_IFDIR
	if !visit(root, dir) || !dir {
		return nil
	}
	return &fs.PathError{Op: opOpenDir, Path: root, Err: openErr}
}

func (w *walker) walk(fd int) error {
	firstName, firstEntry := len(w.names), len(w.entries)
	defer func() { w.names, w.entries = w.names[:firstName], w.entries[:firstEntry] }()
	err := w.read(fd)
	if err == nil {
		err = w.descend(fd, w.entries[firstEntry:])
	}
	return errors.Join(err, unix.Close(fd))
}

func (w *walker) read(fd int) error {
	for {
		n, err := retry(func() (int, error) { return unix.Getdents(fd, w.dirents) })
		if err != nil {
			return &fs.PathError{Op: opReadDir, Path: string(w.path), Err: err}
		}
		if n == 0 {
			return nil
		}
		for at := 0; at < n; {
			record := w.dirents[at:]
			at += int(binary.NativeEndian.Uint16(record[direntReclen:]))
			name := record[direntName:]
			name = name[:bytes.IndexByte(name, nul)]
			if bytes.Equal(name, currentDir) || bytes.Equal(name, parentDir) {
				continue
			}
			dir, err := w.isDir(fd, record[direntType], name)
			if err != nil {
				return err
			}
			w.entries = append(w.entries, dirEntry{at: uint32(len(w.names)), length: uint32(len(name)), dir: dir})
			w.names = append(w.names, name...)
			w.names = append(w.names, nul)
		}
	}
}

func (w *walker) isDir(fd int, typ byte, name []byte) (bool, error) {
	if typ != unix.DT_UNKNOWN {
		return typ == unix.DT_DIR, nil
	}
	var st unix.Stat_t
	if err := retryEINTR(func() error { return unix.Fstatat(fd, string(name), &st, unix.AT_SYMLINK_NOFOLLOW) }); err != nil {
		return false, &fs.PathError{Op: opStatEntry, Path: string(appendEntry(w.path, string(name))), Err: err}
	}
	return st.Mode&unix.S_IFMT == unix.S_IFDIR, nil
}

func (w *walker) name(e dirEntry) []byte { return w.names[e.at : e.at+e.length] }

func (w *walker) descend(fd int, entries []dirEntry) error {
	slices.SortFunc(entries, func(a, b dirEntry) int { return bytes.Compare(w.name(a), w.name(b)) })
	dirLength := len(w.path)
	defer func() { w.path = w.path[:dirLength] }()
	for _, e := range entries {
		w.path = appendEntry(w.path[:dirLength], unsafe.String(unsafe.SliceData(w.name(e)), int(e.length))) //nolint:gosec // the name is copied into the path at once
		if !w.visit(unsafe.String(unsafe.SliceData(w.path), len(w.path)), e.dir) || !e.dir {                //nolint:gosec // the path is not changed while visit runs
			continue
		}
		child, err := w.openAt(fd, e)
		if err != nil {
			return &fs.PathError{Op: opOpenDir, Path: string(w.path), Err: err}
		}
		if err := w.walk(child); err != nil {
			return err
		}
	}
	return nil
}

func (w *walker) openAt(fd int, e dirEntry) (int, error) {
	return openat(fd, &w.names[e.at], openDirectory)
}

//nolint:gosec // name is NUL-terminated and not changed during the call.
func openat(dirfd int, name *byte, flags int) (int, error) {
	return retry(func() (int, error) {
		r, _, errno := unix.Syscall6(unix.SYS_OPENAT, uintptr(dirfd), uintptr(unsafe.Pointer(name)), uintptr(flags), 0, 0, 0)
		if errno != 0 {
			return 0, errno
		}
		return int(r), nil
	})
}

func retryEINTR(call func() error) error {
	_, err := retry(func() (int, error) { return 0, call() })
	return err
}

const pathBuffer = 512

func openPath(abs string, flags int) (int, error) {
	if strings.IndexByte(abs, nul) >= 0 {
		return 0, unix.EINVAL
	}
	var buf [pathBuffer]byte
	path := append(append(buf[:0], abs...), nul)
	return openat(unix.AT_FDCWD, &path[0], flags)
}
