package serve

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/stubbedev/fsd"
)

const (
	errWatch    = "cannot start watching files: %w"
	errWatchAdd = "cannot watch %s: %w"
	errOverflow = "the file watcher dropped events; a query still sees the files its diff names"
)

type watcher struct {
	inner    *fsd.Watcher
	paths    chan string
	failed   chan error
	done     chan struct{}
	wg       sync.WaitGroup
	once     sync.Once
	closeErr error
}

func newWatcher() (*watcher, error) {
	inner, err := fsd.New(fsd.WithKinds(fsd.Create, fsd.Modify, fsd.Delete))
	if err != nil {
		return nil, fmt.Errorf(errWatch, err)
	}
	w := &watcher{
		inner:  inner,
		paths:  make(chan string),
		failed: make(chan error, 1),
		done:   make(chan struct{}),
	}
	w.wg.Go(w.forwardEvents)
	w.wg.Go(w.forwardErrors)
	return w, nil
}

func (w *watcher) add(path string, recursive bool) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf(errWatchAdd, path, err)
	}
	pattern := filepath.ToSlash(abs)
	info, err := os.Stat(abs)
	switch {
	case err == nil && info.IsDir() && !recursive:
		pattern = filepath.ToSlash(filepath.Join(abs, "*"))
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf(errWatchAdd, path, err)
	}
	if err := w.inner.Add(pattern); err != nil {
		return fmt.Errorf(errWatchAdd, path, err)
	}
	return nil
}

func (w *watcher) forwardEvents() {
	defer close(w.paths)
	for event := range w.inner.Events() {
		select {
		case w.paths <- event.Path:
		case <-w.done:
			return
		}
	}
}

func (w *watcher) forwardErrors() {
	for err := range w.inner.Errors() {
		err = watchError(err)
		select {
		case w.failed <- err:
		case <-w.done:
			return
		}
	}
}

func watchError(err error) error {
	if errors.Is(err, fsd.ErrOverflow) {
		return errors.New(errOverflow)
	}
	return err
}

func (w *watcher) events() <-chan string { return w.paths }

func (w *watcher) errors() <-chan error { return w.failed }

func (w *watcher) close() error {
	w.once.Do(func() {
		w.closeErr = w.inner.Close()
		close(w.done)
		w.wg.Wait()
	})
	return w.closeErr
}
