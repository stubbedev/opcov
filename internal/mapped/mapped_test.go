package mapped_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stubbedev/opcov/internal/mapped"
)

func TestAMappedFileHoldsItsBytesUntilClosed(t *testing.T) {
	for _, contents := range []string{"", "some bytes"} {
		path := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := mapped.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(f.Bytes()); got != contents {
			t.Errorf("Bytes = %q, want %q", got, contents)
		}
		other := f.Share()
		if err := other.Close(); err != nil {
			t.Errorf("Close = %v", err)
		}
		if got := string(f.Bytes()); got != contents {
			t.Errorf("Bytes = %q after another owner closed, want %q", got, contents)
		}
		for range 2 {
			if err := f.Close(); err != nil {
				t.Errorf("Close = %v", err)
			}
		}
		if f.Bytes() != nil {
			t.Error("a closed file still has bytes")
		}
	}
	if _, err := mapped.Open(filepath.Join(t.TempDir(), "none")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Open of a missing file = %v, want %v", err, fs.ErrNotExist)
	}
}
