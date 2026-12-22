package snapshot

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/changes"
)

const (
	fileMode   = 0o644
	reportFile = "build/opcov.json"
	keptFile   = "src/Kept.php"
	editedFile = "src/Edited.php"
	goneFile   = "src/Deleted.php"
	addedFile  = "src/Added.php"
	oldEdited  = "<?php\none\ntwo\n"
	newEdited  = "<?php\none\n2\ntwo\n"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), directoryMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), fileMode); err != nil {
		t.Fatal(err)
	}
}

type tree struct {
	root   string
	report string
}

func (tr tree) paths(names ...string) []string {
	paths := make([]string, len(names))
	for index, name := range names {
		paths[index] = filepath.Join(tr.root, name)
	}
	return paths
}

func taken(t *testing.T) tree {
	t.Helper()
	root := t.TempDir()
	tr := tree{root: root, report: filepath.Join(root, reportFile)}
	for name, text := range map[string]string{reportFile: "{}", keptFile: "<?php\nkept\n", editedFile: oldEdited, goneFile: "<?php\ngone\n"} {
		put(t, filepath.Join(root, name), text)
	}
	tr.take(t, keptFile, editedFile, goneFile)
	return tr
}

func (tr tree) take(t *testing.T, names ...string) {
	t.Helper()
	if failed := Take(tr.report, tr.root, tr.paths(names...)); failed != nil {
		t.Fatal(failed)
	}
}

func (tr tree) patch(t *testing.T, names ...string) changes.Patch {
	t.Helper()
	s, exists, failed := Load(tr.report)
	if failed != nil || !exists {
		t.Fatalf("no snapshot: %v", failed)
	}
	patch, failed := s.Patch(tr.root, tr.paths(names...))
	if failed != nil {
		t.Fatal(failed)
	}
	return patch
}

func TestAPatchAgainstTheSnapshotRebuildsEveryOldFile(t *testing.T) {
	tr := taken(t)
	put(t, filepath.Join(tr.root, editedFile), newEdited)
	put(t, filepath.Join(tr.root, addedFile), "<?php\nnew\n")
	if err := os.Remove(filepath.Join(tr.root, goneFile)); err != nil {
		t.Fatal(err)
	}
	patch := tr.patch(t, keptFile, editedFile, addedFile)
	var sides [][2]string
	for _, file := range patch {
		sides = append(sides, [2]string{file.Old, file.New})
	}
	if want := [][2]string{{"", addedFile}, {goneFile, ""}, {editedFile, editedFile}}; !reflect.DeepEqual(sides, want) {
		t.Fatalf("got %v, want %v", sides, want)
	}
	old, err := changes.Original([]byte(newEdited), patch[2].Hunks)
	if err != nil || string(old) != oldEdited {
		t.Errorf("got %q, %v, want %q", old, err, oldEdited)
	}
}

func TestAFileWhoseOldContentIsGoneIsPatchedAsBinary(t *testing.T) {
	tr := taken(t)
	if err := os.RemoveAll(filepath.Join(tr.report+suffix, blobsName)); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(tr.root, editedFile), newEdited)
	if patch := tr.patch(t, keptFile, editedFile, goneFile); len(patch) != 1 || !patch[0].Binary {
		t.Errorf("got %+v", patch)
	}
}

func TestTakingASnapshotDropsTheContentsNoFileHasAnyMore(t *testing.T) {
	tr := taken(t)
	tr.take(t, keptFile)
	blobs, err := os.ReadDir(filepath.Join(tr.report+suffix, blobsName))
	if err != nil || len(blobs) != 1 {
		t.Errorf("got %v, %v", blobs, err)
	}
	if patch := tr.patch(t, keptFile); len(patch) > 0 {
		t.Errorf("an unchanged tree gives %+v", patch)
	}
}

func TestAMissingManifestIsNoSnapshotAndABrokenOneFails(t *testing.T) {
	tr := taken(t)
	if _, exists, failed := Load(filepath.Join(tr.root, "other.json")); exists || failed != nil {
		t.Errorf("got %v, %v", exists, failed)
	}
	manifest := filepath.Join(tr.report+suffix, manifestName)
	put(t, manifest, `{"report":"x"}`)
	if _, _, failed := Load(tr.report); failed == nil || !strings.HasPrefix(failed.Message, manifest+": ") {
		t.Errorf("got %v", failed)
	}
}
