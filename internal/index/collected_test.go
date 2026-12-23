package index

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
			assertSameFramework(t, "kept", kept, fresh.Index)
			p, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			scans := fresh.Index.Scans()
			again, err := Build(p, scans)
			if err := errors.Join(err, scans.Close()); err != nil {
				t.Fatal(err)
			}
			assertSameFramework(t, "rebuilt", again, fresh.Index)
			if err := again.Close(); err != nil {
				t.Error(err)
			}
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

func assertSameFramework(t *testing.T, how string, x, fresh *Index) {
	t.Helper()
	got, want := x.Hierarchy(), fresh.Hierarchy()
	if !slices.Equal(got.Facades(), want.Facades()) || !reflect.DeepEqual(got.migrations(), want.migrations()) {
		t.Errorf("%s facades %q and migrations %+v, want %q and %+v", how, got.Facades(), got.migrations(), want.Facades(), want.migrations())
	}
	for _, class := range want.Classes() {
		root, rooted := got.FacadeRoot(class)
		wantRoot, wantRooted := want.FacadeRoot(class)
		if root != wantRoot || rooted != wantRooted {
			t.Errorf("%s root of %s is %q, want %q", how, class, root, wantRoot)
		}
	}
}
