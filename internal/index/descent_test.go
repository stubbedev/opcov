package index

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func linkedDescendants(h *Hierarchy) map[string][]string {
	descendants := map[string][]string{}
	for _, name := range h.Classes() {
		class, ok := h.cb.Class(name)
		if !ok {
			continue
		}
		for ancestor := range class.Ancestors() {
			at := strings.ToLower(ancestor.Name())
			descendants[at] = append(descendants[at], name)
		}
	}
	return descendants
}

func assertDescentIsLinked(t *testing.T, root string) (compared int) {
	t.Helper()
	p, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	scans := NewScans(nil)
	x, err := Build(p, scans)
	if err := errors.Join(err, scans.Close()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	}()
	h := x.Hierarchy()
	for _, class := range h.Classes() {
		h.Descendants(class)
	}
	linked := linkedDescendants(h)
	asked := slices.Clone(h.Classes())
	for ancestor := range linked {
		asked = append(asked, ancestor)
	}
	for _, class := range asked {
		got, want := h.Descendants(class), linked[strings.ToLower(class)]
		compared += len(want)
		if !slices.Equal(got, want) {
			t.Errorf("below %s: %q, want %q", class, got, want)
		}
	}
	for _, class := range h.Classes() {
		got, declared := h.Declaration(class)
		want, linked := h.Class(class)
		if declared != linked || linked && got != want.Decl() {
			t.Errorf("%s is declared by %v (%v), want %v (%v)", class, got, declared, want, linked)
		}
	}
	return compared
}

func TestTheClassesBelowAClassAreThoseThatLinkToIt(t *testing.T) {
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
		t.Run(entry.Name(), func(t *testing.T) { compared += assertDescentIsLinked(t, root) })
	}
	if compared == 0 {
		t.Error("no descendant was compared")
	}
}

func TestDescendantsFollowAliasesAndNamesDeclaredTwice(t *testing.T) {
	root := t.TempDir()
	files := emptyAutoload()
	maps.Copy(files, fstest.MapFS{
		RootManifest:        {Data: []byte(`{"autoload":{"classmap":["src/"],"files":["src/alias.php"]}}`)},
		"src/Base.php":      {Data: []byte("<?php\nnamespace App;\nclass Base {}\n")},
		"src/Other.php":     {Data: []byte("<?php\nnamespace App;\nclass Other {}\n")},
		"src/alias.php":     {Data: []byte("<?php\nclass_alias(\\App\\Base::class, 'App\\\\Alias');\n")},
		"src/Child.php":     {Data: []byte("<?php\nnamespace App;\nclass Child extends Alias {}\n")},
		"src/Grand.php":     {Data: []byte("<?php\nnamespace App;\nclass Grand extends CHILD implements \\Countable { function count(): int { return 0; } }\n")},
		"src/Twice.php":     {Data: []byte("<?php\nnamespace App;\nclass Twice extends Base {}\n")},
		"src/TwiceMore.php": {Data: []byte("<?php\nnamespace App;\nif (!class_exists('App\\\\Twice')) { class Twice extends Other {} }\n")},
		"src/Cased.php":     {Data: []byte("<?php\nnamespace App;\nclass TWICE extends Other {}\n")},
		"src/Orphan.php":    {Data: []byte("<?php\nnamespace App;\nclass Orphan extends Missing implements \\IteratorAggregate { function getIterator(): \\Iterator {} }\n")},
		"src/Makes.php":     {Data: []byte("<?php\nnamespace App;\nfunction make() { return new class extends Base {}; }\n")},
		"src/Loop.php":      {Data: []byte("<?php\nnamespace App;\nclass LoopA extends LoopB {}\nclass LoopB extends LoopA {}\n")},
		"src/Suit.php":      {Data: []byte("<?php\nnamespace App;\nenum Suit: string { use Named; case A = 'a'; }\ntrait Named { function __toString(): string { return ''; } }\nclass Says { use Named; }\n")},
	})
	if err := os.CopyFS(root, files); err != nil {
		t.Fatal(err)
	}
	if assertDescentIsLinked(t, root) == 0 {
		t.Error("no descendant was compared")
	}
}
