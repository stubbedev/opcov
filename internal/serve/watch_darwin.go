package serve

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"

	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	vnodeEvents    = unix.NOTE_WRITE | unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_EXTEND
	eventBatch     = 64
	errKqueue      = "cannot start watching files: %w"
	errKqueueAdd   = "cannot watch %s: %w"
	errKqueueRead  = "the file watcher failed: %w"
	errKqueueClose = "cannot stop watching files: %w"
)

type watched struct {
	path      string
	recursive bool
	dir       bool
}

type watcher struct {
	kq     int
	wake   [2]int
	mu     sync.Mutex
	byFD   map[int]watched
	byPath map[string]int
	paths  chan string
	failed chan error
	done   chan struct{}
}

func newWatcher() (*watcher, error) {
	kq, err := unix.Kqueue()
	if err != nil {
		return nil, fmt.Errorf(errKqueue, err)
	}
	w := &watcher{kq: kq, byFD: map[int]watched{}, byPath: map[string]int{}, paths: make(chan string), failed: make(chan error, 1), done: make(chan struct{})}
	if err := unix.Pipe(w.wake[:]); err != nil {
		return nil, errors.Join(fmt.Errorf(errKqueue, err), unix.Close(kq))
	}
	wake := unix.Kevent_t{}
	unix.SetKevent(&wake, w.wake[0], unix.EVFILT_READ, unix.EV_ADD)
	if _, err := unix.Kevent(kq, []unix.Kevent_t{wake}, nil, nil); err != nil {
		return nil, errors.Join(fmt.Errorf(errKqueue, err), unix.Close(kq), unix.Close(w.wake[0]), unix.Close(w.wake[1]))
	}
	go w.read()
	return w, nil
}

func (w *watcher) add(path string, recursive bool) error {
	if err := w.watch(path, watched{path: path, recursive: recursive, dir: true}); err != nil {
		return err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return fmt.Errorf(errKqueueAdd, path, err)
	}
	for _, entry := range entries {
		child := filepath.Join(path, entry.Name())
		switch {
		case entry.IsDir() && recursive:
			err = w.add(child, true)
		case !entry.IsDir() && (!recursive || scripts.IsPHP(child)):
			err = w.watch(child, watched{path: child})
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (w *watcher) watch(path string, entry watched) error {
	if w.widened(path, entry.recursive) {
		return nil
	}
	fd, err := unix.Open(path, unix.O_EVTONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf(errKqueueAdd, path, err)
	}
	event := unix.Kevent_t{}
	unix.SetKevent(&event, fd, unix.EVFILT_VNODE, unix.EV_ADD|unix.EV_CLEAR)
	event.Fflags = vnodeEvents
	if _, err := unix.Kevent(w.kq, []unix.Kevent_t{event}, nil, nil); err != nil {
		return errors.Join(fmt.Errorf(errKqueueAdd, path, err), unix.Close(fd))
	}
	w.mu.Lock()
	w.byFD[fd] = entry
	w.byPath[path] = fd
	w.mu.Unlock()
	return nil
}

func (w *watcher) widened(path string, recursive bool) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	fd, known := w.byPath[path]
	if known {
		entry := w.byFD[fd]
		entry.recursive = entry.recursive || recursive
		w.byFD[fd] = entry
	}
	return known
}

func (w *watcher) forget(fd int, path string) {
	w.mu.Lock()
	delete(w.byFD, fd)
	delete(w.byPath, path)
	w.mu.Unlock()
	if err := unix.Close(fd); err != nil {
		w.notice(fmt.Errorf(errKqueueRead, err))
	}
}

func (w *watcher) read() {
	defer close(w.done)
	defer close(w.paths)
	events := make([]unix.Kevent_t, eventBatch)
	for {
		n, err := unix.Kevent(w.kq, nil, events, nil)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			w.notice(fmt.Errorf(errKqueueRead, err))
			return
		}
		for _, event := range events[:n] {
			fd := int(event.Ident)
			if fd == w.wake[0] {
				return
			}
			w.mu.Lock()
			entry, ok := w.byFD[fd]
			w.mu.Unlock()
			if !ok {
				continue
			}
			if event.Fflags&(unix.NOTE_DELETE|unix.NOTE_RENAME) != 0 {
				w.forget(fd, entry.path)
			}
			if entry.dir && event.Fflags&unix.NOTE_WRITE != 0 {
				w.rescan(entry)
				continue
			}
			w.paths <- entry.path
		}
	}
}

func (w *watcher) rescan(dir watched) {
	entries, err := os.ReadDir(dir.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		w.notice(fmt.Errorf(errKqueueRead, err))
		return
	}
	present := map[string]bool{}
	for _, entry := range entries {
		child := filepath.Join(dir.path, entry.Name())
		present[child] = true
		w.mu.Lock()
		_, known := w.byPath[child]
		w.mu.Unlock()
		if known {
			continue
		}
		switch {
		case entry.IsDir() && dir.recursive:
			err = w.add(child, true)
		case !entry.IsDir() && (!dir.recursive || scripts.IsPHP(child)):
			err = w.watch(child, watched{path: child})
		default:
			continue
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			w.notice(err)
		}
		w.paths <- child
	}
	w.mu.Lock()
	var gone []string
	for path := range w.byPath {
		if filepath.Dir(path) == dir.path && !present[path] {
			gone = append(gone, path)
		}
	}
	w.mu.Unlock()
	for _, path := range gone {
		w.paths <- path
	}
}

func (w *watcher) notice(err error) {
	select {
	case w.failed <- err:
	default:
	}
}

func (w *watcher) events() <-chan string { return w.paths }

func (w *watcher) errors() <-chan error { return w.failed }

func (w *watcher) close() error {
	if _, err := unix.Write(w.wake[1], []byte{0}); err != nil {
		return fmt.Errorf(errKqueueClose, err)
	}
	<-w.done
	w.mu.Lock()
	fds := make([]int, 0, len(w.byFD))
	for fd := range w.byFD {
		fds = append(fds, fd)
	}
	w.mu.Unlock()
	errs := []error{unix.Close(w.kq), unix.Close(w.wake[0]), unix.Close(w.wake[1])}
	for _, fd := range fds {
		errs = append(errs, unix.Close(fd))
	}
	return errors.Join(errs...)
}
