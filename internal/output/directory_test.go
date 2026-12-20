package output_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stubbedev/opcov/internal/output"
)

const (
	reportDirectory = "report"
	staleFile       = "stale.xml"
	indexFile       = "index.xml"
	nestedFile      = "src/Foo.php.xml"
	nestedContents  = "nested"
	errWriteDir     = "WriteDirectoryAtomically(%s) = %v"
	errNotDirectory = "WriteDirectoryAtomically(%s) = %v, want a NotDirectoryError"
)

var reportFiles = []output.File{{Path: indexFile, Content: newContents}, {Path: nestedFile, Content: nestedContents}}

func listing(t *testing.T, root string) []string {
	t.Helper()
	var names []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(root, path)
		names = append(names, filepath.ToSlash(relative))
		return err
	})
	if err != nil {
		t.Fatalf(errSetup, root, err)
	}
	return names
}

func TestADirectoryWriteCreatesOrReplacesTheWholeDirectory(t *testing.T) {
	for _, seeded := range []bool{false, true} {
		parent := t.TempDir()
		target := filepath.Join(parent, reportDirectory)
		if seeded {
			if err := os.MkdirAll(target, 0o755); err != nil {
				t.Fatalf(errSetup, target, err)
			}
			if err := os.WriteFile(filepath.Join(target, staleFile), []byte(oldContents), fileMode); err != nil {
				t.Fatalf(errSetup, target, err)
			}
		}
		if err := output.WriteDirectoryAtomically(target, reportFiles); err != nil {
			t.Fatalf(errWriteDir, target, err)
		}
		if got, want := listing(t, target), []string{indexFile, nestedFile}; !slices.Equal(got, want) {
			t.Errorf(errHolds, target, got, want)
		}
		if got, want := listing(t, parent), []string{reportDirectory + "/" + indexFile, reportDirectory + "/" + nestedFile}; !slices.Equal(got, want) {
			t.Errorf(errHolds, parent, got, want)
		}
		if data, _ := os.ReadFile(filepath.Join(target, filepath.FromSlash(nestedFile))); string(data) != nestedContents {
			t.Errorf(errHolds, nestedFile, data, nestedContents)
		}
	}
}

func TestADirectoryWriteRefusesAFileAtTheTargetAndKeepsIt(t *testing.T) {
	directory, target := seededTarget(t)
	err := output.WriteDirectoryAtomically(target, reportFiles)
	if _, ok := errors.AsType[*output.NotDirectoryError](err); !ok {
		t.Fatalf(errNotDirectory, target, err)
	}
	assertState(t, directory, target, oldContents)
}
