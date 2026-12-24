package index

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stubbedev/phpkit/hostfs"

	"github.com/stubbedev/opcov/internal/canonical/canonicaltest"
)

const (
	cacheName    = "index.cache"
	vendoredBase = "vendor/lib/Base.php"
	baseSource   = "<?php\nnamespace Lib;\nclass Base extends One {}\n"
)

type recording struct {
	fs.FS
	read *[]string
}

func (r recording) ReadFile(name string) ([]byte, error) {
	*r.read = append(*r.read, hostfs.Abs(name))
	return fs.ReadFile(r.FS, name)
}

func (r recording) Stat(name string) (fs.FileInfo, error) { return fs.Stat(r.FS, name) }

func emptyAutoload() fstest.MapFS {
	generated := fstest.MapFS{"vendor/composer/installed.json": {Data: []byte(`{"packages":[]}`)}}
	for _, name := range []string{"real", "files", "namespaces", "psr4", "classmap"} {
		generated["vendor/composer/autoload_"+name+".php"] = &fstest.MapFile{Data: []byte("<?php\nreturn [];\n")}
	}
	return generated
}

func TestAnUnchangedVendorFileIsNotReadAndAnEditedOneIs(t *testing.T) {
	root := canonicaltest.TempDir(t)
	put := func(name, text string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, file := range emptyAutoload() {
		put(name, string(file.Data))
	}
	put("vendor/composer/autoload_classmap.php", "<?php\nreturn ['Lib\\\\Base' => dirname(__DIR__) . '/lib/Base.php'];\n")
	put(RootManifest, `{"autoload":{"classmap":["src/"]}}`)
	put("src/Uses.php", "<?php\nnamespace App;\nclass Uses extends \\Lib\\Base {}\n")
	put(vendoredBase, baseSource)
	project, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	var written string
	build := func() (parent string, read []string, changed bool) {
		previous := NewCache(nil)
		if written != "" {
			if previous, err = ReadCache(written, nil); err != nil {
				t.Fatal(err)
			}
		}
		scans := NewScans(previous)
		scans.snapshot.taken = time.Now().Add(time.Hour)
		scans.snapshot.live.FS = recording{FS: scans.snapshot.live.FS, read: &read}
		before := written
		x, err := BuildCached(project, scans, SaveTo(t, &written))
		if err != nil {
			t.Fatal(err)
		}
		class, _ := x.Hierarchy().Class(`Lib\Base`)
		parent = class.Decl().Parent()
		if err := errors.Join(x.Close(), scans.Close()); err != nil {
			t.Fatal(err)
		}
		return parent, read, written != before
	}
	vendored := filepath.Join(root, vendoredBase)
	if parent, read, changed := build(); parent != `Lib\One` || !slices.Contains(read, vendored) || !changed {
		t.Fatalf("the first build: parent %q, read %q, changed %v", parent, read, changed)
	}
	if parent, read, changed := build(); parent != `Lib\One` || slices.Contains(read, vendored) || changed {
		t.Errorf("a build of the same tree: parent %q, read %q, changed %v; want %s left unread", parent, read, changed, vendoredBase)
	}
	info, err := os.Stat(vendored)
	if err != nil {
		t.Fatal(err)
	}
	put(vendoredBase, strings.Replace(baseSource, "One", "Two", 1))
	if err := os.Chtimes(vendored, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if parent, _, changed := build(); parent != `Lib\Two` || !changed {
		t.Errorf("after an edit that keeps the size and the modification time: parent %q, changed %v; want the edited parent", parent, changed)
	}
}

func TestAFileChangedJustNowHasNoStateToTrust(t *testing.T) {
	path := filepath.Join(t.TempDir(), "New.php")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if newSnapshot().state(path).settled() {
		t.Error("a file written within the clock's resolution can change again unnoticed")
	}
}

func SaveTo(t *testing.T, written *string) func(*Cache) error {
	return func(c *Cache) error {
		*written = filepath.Join(t.TempDir(), cacheName)
		return c.Write(*written)
	}
}
