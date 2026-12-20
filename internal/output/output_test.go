package output_test

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/output"
)

const (
	targetName       = "out.json"
	absentDirectory  = "absent"
	oldContents      = "old"
	newContents      = "new"
	partialContents  = "partial"
	contentFailure   = "content failed"
	temporaryStart   = ".out.json."
	createMessage    = "cannot create "
	fileMode         = 0o644
	errSetup         = "setting up %s: %v"
	errWrite         = "WriteAtomically(%s) = %v"
	errHolds         = "%s holds %q, want %q"
	noFileNameCases  = "no_file_name.txt"
	errNoFileName    = "WriteAtomically(%q) = %#v, want a missing file name"
	errFailure       = "failure = %#v, want %v"
	errCleanup       = "cleanup = %v, want none"
	errUnexpectedNil = "WriteAtomically(%s) succeeded, want an error"
	errStep          = "failure = %#v, want an I/O failure at step %v"
	errMessage       = "message %q does not start with %q"
	errCause         = "message %q does not end with %q"
	missingCause     = ": No such file or directory (os error 2)"
)

var errContent = errors.New(contentFailure)

func writeString(contents string) func(*bufio.Writer) error {
	return func(out *bufio.Writer) error {
		_, err := out.WriteString(contents)
		return err
	}
}

func seededTarget(t *testing.T) (string, string) {
	t.Helper()
	directory := t.TempDir()
	target := filepath.Join(directory, targetName)
	if err := os.WriteFile(target, []byte(oldContents), fileMode); err != nil {
		t.Fatalf(errSetup, target, err)
	}
	return directory, target
}

func assertState(t *testing.T, directory, target, contents string) {
	t.Helper()
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf(errSetup, target, err)
	}
	if string(data) != contents {
		t.Errorf(errHolds, target, data, contents)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf(errSetup, directory, err)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	if want := []string{targetName}; !slices.Equal(names, want) {
		t.Errorf(errHolds, directory, names, want)
	}
}

func atomicWriteError(t *testing.T, target string, err error) *output.AtomicWriteError {
	t.Helper()
	failed, ok := errors.AsType[*output.AtomicWriteError](err)
	if !ok {
		t.Fatalf(errUnexpectedNil, target)
	}
	return failed
}

func TestASuccessfulWriteReplacesTheTargetAndLeavesNoTemporaryFile(t *testing.T) {
	directory, target := seededTarget(t)
	if err := output.WriteAtomically(target, writeString(newContents)); err != nil {
		t.Fatalf(errWrite, target, err)
	}
	assertState(t, directory, target, newContents)
}

func TestAFailingWriteKeepsTheTargetAndRemovesTheTemporaryFile(t *testing.T) {
	directory, target := seededTarget(t)
	err := output.WriteAtomically(target, func(out *bufio.Writer) error {
		if err := writeString(partialContents)(out); err != nil {
			return err
		}
		return errContent
	})
	failed := atomicWriteError(t, target, err)
	if !errors.Is(failed.Failure, errContent) {
		t.Errorf(errFailure, failed.Failure, errContent)
	}
	if failed.Cleanup != nil {
		t.Errorf(errCleanup, failed.Cleanup)
	}
	assertState(t, directory, target, oldContents)
}

func TestAMissingDirectoryIsReportedWithTheTemporaryPath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), absentDirectory)
	target := filepath.Join(missing, targetName)
	failed := atomicWriteError(t, target, output.WriteAtomically(target, writeString(newContents)))
	if failure, ok := errors.AsType[*output.IoFailure](failed.Failure); !ok || failure.Step != output.Create {
		t.Fatalf(errStep, failed.Failure, output.Create)
	}
	if prefix := createMessage + filepath.Join(missing, temporaryStart); !strings.HasPrefix(failed.Error(), prefix) {
		t.Errorf(errMessage, failed.Error(), prefix)
	}
	if !strings.HasSuffix(failed.Error(), missingCause) {
		t.Errorf(errCause, failed.Error(), missingCause)
	}
}

func TestTargetsWithoutAFileNameAreRejected(t *testing.T) {
	for _, target := range casefile.Strings(t, noFileNameCases) {
		err := output.WriteAtomically(target, writeString(newContents))
		if missing, ok := errors.AsType[*output.NoFileNameError](err); !ok || missing.Target != target {
			t.Errorf(errNoFileName, target, err)
		}
	}
}
