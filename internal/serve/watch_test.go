package serve

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestADirectoryWatchedAgainKeepsTheWiderWatch(t *testing.T) {
	for name, order := range map[string][]bool{
		"recursively last":  {false, true},
		"recursively first": {true, false},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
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
