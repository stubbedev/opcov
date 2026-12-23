package index

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWhatIsKeptOfEachSourceIsWhatItsTreeHolds(t *testing.T) {
	projects := filepath.Join("..", "..", "testdata", "projects")
	entries, err := os.ReadDir(projects)
	if err != nil {
		t.Fatal(err)
	}
	compared := 0
	for _, entry := range entries {
		root := filepath.Join(projects, entry.Name())
		if _, err := os.Stat(filepath.Join(root, RootManifest)); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		t.Run(entry.Name(), func(t *testing.T) {
			build := func(previous *Cache) Cached {
				p, err := Open(root)
				if err != nil {
					t.Fatal(err)
				}
				scans := NewScans(previous)
				built, err := BuildCached(p, scans)
				if err := errors.Join(err, scans.Close()); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := built.Index.Close(); err != nil {
						t.Error(err)
					}
				})
				return built
			}
			fresh := build(NewCache(nil))
			var encoded bytes.Buffer
			if err := fresh.Cache.Encode(&encoded); err != nil {
				t.Fatal(err)
			}
			cache, err := DecodeCache(encoded.Bytes(), nil)
			if err != nil {
				t.Fatal(err)
			}
			kept := build(cache).Index
			for _, want := range fresh.Index.sources {
				got, ok := kept.Source(want.Path)
				if !ok {
					t.Errorf("%s is missing", want.Path)
					continue
				}
				compared++
				if !reflect.DeepEqual(got.collected(), want.collected()) {
					t.Errorf("%s: kept %+v, want %+v", want.Path, got.collected(), want.collected())
				}
				if got.Tree().NumNodes() != want.Tree().NumNodes() {
					t.Errorf("%s: its tree has %d nodes, want %d", want.Path, got.Tree().NumNodes(), want.Tree().NumNodes())
				}
			}
		})
	}
	if compared == 0 {
		t.Error("no source was compared")
	}
}
