package serve

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stubbedev/fsd"
)

const watchTimeout = 10 * time.Second

func awaitEvent(t *testing.T, w *watcher, path string) {
	t.Helper()
	expired := time.After(watchTimeout)
	for {
		select {
		case got := <-w.events():
			if got == path {
				return
			}
		case err := <-w.errors():
			t.Fatal(err)
		case <-expired:
			t.Fatalf("no event for %s within %s", path, watchTimeout)
		}
	}
}

func startWatcher(t *testing.T) *watcher {
	t.Helper()
	w, err := newWatcher()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		go func() {
			for range w.events() {
			}
		}()
		if err := w.close(); err != nil {
			t.Error(err)
		}
	})
	return w
}

func TestADirectoryWatchedAgainKeepsTheWiderWatch(t *testing.T) {
	for name, order := range map[string][]bool{
		"recursively last":  {false, true},
		"recursively first": {true, false},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			w := startWatcher(t)
			for _, recursive := range order {
				if err := w.add(root, recursive); err != nil {
					t.Fatal(err)
				}
			}
			added := filepath.Join(root, "added")
			if err := os.Mkdir(added, 0o755); err != nil {
				t.Fatal(err)
			}
			awaitEvent(t, w, added)
			script := filepath.Join(added, "late.php")
			if err := os.WriteFile(script, []byte("<?php\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			awaitEvent(t, w, script)
		})
	}
}

func TestWatchingAFileReportsItsChanges(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "composer.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := startWatcher(t)
	if err := w.add(path, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"name":"app"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitEvent(t, w, path)
}

func TestANonRecursiveDirectoryIgnoresNestedChanges(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	w := startWatcher(t)
	if err := w.add(root, false); err != nil {
		t.Fatal(err)
	}
	direct := filepath.Join(root, "direct.php")
	if err := os.WriteFile(direct, []byte("<?php\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitEvent(t, w, direct)
	nested := filepath.Join(root, "nested", "ignored.php")
	if err := os.WriteFile(nested, []byte("<?php\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	expired := time.After(200 * time.Millisecond)
	for {
		select {
		case got := <-w.events():
			if got == nested {
				t.Fatalf("reported nested path %s", nested)
			}
		case err := <-w.errors():
			t.Fatal(err)
		case <-expired:
			return
		}
	}
}

func TestAnOverflowAsksForARescan(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"overflow":       {errors.Join(errors.New("watch"), fsd.ErrOverflow), true},
		"dropped errors": {&fsd.DroppedErrorsError{Count: 1}, true},
		"other":          {errors.New("watch"), false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := overflowed(tc.err); got != tc.want {
				t.Fatalf("overflowed(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestAPathWithGlobCharactersIsWatchedLiterally(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app[1]{a,b}*?")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	w := startWatcher(t)
	if err := w.add(root, false); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "index.php")
	if err := os.WriteFile(script, []byte("<?php\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitEvent(t, w, script)
}
