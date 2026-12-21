package serve

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	contentEvents  = unix.IN_MODIFY | unix.IN_CLOSE_WRITE | unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF
	eventBuffer    = 64 * 1024
	inotifyName    = "inotify"
	errInotify     = "cannot start watching files: %w"
	errInotifyAdd  = "cannot watch %s: %w"
	errInotifyRead = "the file watcher failed: %w"
	errOverflow    = "the file watcher dropped events; a query still sees the files its diff names"
)

type watched struct {
	path      string
	recursive bool
}

type watcher struct {
	file   *os.File
	fd     int
	mu     sync.Mutex
	dirs   map[int32]watched
	paths  chan string
	failed chan error
}

func newWatcher() (*watcher, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, fmt.Errorf(errInotify, err)
	}
	w := &watcher{file: os.NewFile(uintptr(fd), inotifyName), fd: fd, dirs: map[int32]watched{}, paths: make(chan string), failed: make(chan error, 1)}
	go w.read()
	return w, nil
}

func (w *watcher) add(path string, recursive bool) error {
	if !recursive {
		return w.addOne(path, false)
	}
	return filepath.WalkDir(path, func(dir string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		return w.addOne(dir, true)
	})
}

func (w *watcher) addOne(path string, recursive bool) error {
	wd, err := unix.InotifyAddWatch(w.fd, path, contentEvents)
	if err != nil {
		return fmt.Errorf(errInotifyAdd, path, err)
	}
	w.mu.Lock()
	w.dirs[int32(wd)] = watched{path: path, recursive: recursive || w.dirs[int32(wd)].recursive}
	w.mu.Unlock()
	return nil
}

func (w *watcher) read() {
	defer close(w.paths)
	buffer := make([]byte, eventBuffer)
	for {
		n, err := w.file.Read(buffer)
		if err != nil {
			if !errors.Is(err, os.ErrClosed) {
				w.notice(fmt.Errorf(errInotifyRead, err))
			}
			return
		}
		for offset := 0; offset+unix.SizeofInotifyEvent <= n; {
			event := (*unix.InotifyEvent)(unsafe.Pointer(&buffer[offset])) //nolint:gosec
			nameStart := offset + unix.SizeofInotifyEvent
			name := string(trimNul(buffer[nameStart : nameStart+int(event.Len)]))
			offset = nameStart + int(event.Len)
			if event.Mask&unix.IN_Q_OVERFLOW != 0 {
				w.notice(errors.New(errOverflow))
				continue
			}
			w.mu.Lock()
			dir, ok := w.dirs[event.Wd]
			w.mu.Unlock()
			if !ok {
				continue
			}
			path := dir.path
			if name != "" {
				path = filepath.Join(dir.path, name)
			}
			if dir.recursive && event.Mask&unix.IN_ISDIR != 0 && event.Mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 {
				if err := w.add(path, true); err != nil && !errors.Is(err, fs.ErrNotExist) {
					w.notice(err)
				}
			}
			w.paths <- path
		}
	}
}

func trimNul(name []byte) []byte {
	for i, b := range name {
		if b == 0 {
			return name[:i]
		}
	}
	return name
}

func (w *watcher) notice(err error) {
	select {
	case w.failed <- err:
	default:
	}
}

func (w *watcher) events() <-chan string { return w.paths }

func (w *watcher) errors() <-chan error { return w.failed }

func (w *watcher) close() error { return w.file.Close() }
