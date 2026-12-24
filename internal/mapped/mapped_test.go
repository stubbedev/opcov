package mapped_test

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/opcov/internal/mapped"
)

const kind = "mapped test"

func TestAWrittenImageHoldsItsSectionsUntilTheLastOwnerCloses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image")
	if err := mapped.Write(path, kind, []string{"some", " ", "bytes"}, nil, []string{"", "more"}); err != nil {
		t.Fatal(err)
	}
	f, err := mapped.Open(path, kind)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"some bytes", "", "more"}
	other := f.Share()
	if err := other.Close(); err != nil {
		t.Errorf("Close = %v", err)
	}
	if got, err := f.Sections(len(want)); err != nil || !slices.Equal(got, want) {
		t.Errorf("Sections = %q, %v after another owner closed, want %q", got, err, want)
	}
	if _, err := f.Sections(len(want) + 1); !errors.Is(err, memory.ErrNotImageFile) {
		t.Errorf("Sections of too many = %v, want %v", err, memory.ErrNotImageFile)
	}
	for range 2 {
		if err := f.Close(); err != nil {
			t.Errorf("Close = %v", err)
		}
	}
	if _, err := f.Sections(len(want)); err == nil {
		t.Error("a closed image still has sections")
	}
	if _, err := mapped.Open(path, "another kind"); !errors.Is(err, memory.ErrImageMismatch) {
		t.Errorf("Open as another kind = %v, want %v", err, memory.ErrImageMismatch)
	}
	if _, err := mapped.Open(filepath.Join(t.TempDir(), "none"), kind); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Open of a missing file = %v, want %v", err, fs.ErrNotExist)
	}
}
