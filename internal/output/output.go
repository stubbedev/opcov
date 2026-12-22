package output

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/oserror"
)

const (
	none             = ""
	separator        = "/"
	currentDirectory = "."
	parentDirectory  = ".."
	temporaryName    = "%s.%s.%d.tmp"
	temporaryFlags   = os.O_WRONLY | os.O_CREATE | os.O_EXCL
	temporaryMode    = fs.FileMode(0o666)
	verbCreate       = "create"
	verbWrite        = "write"
	verbSync         = "sync"
	verbClose        = "close"
	verbRename       = "rename"
	verbRemove       = "remove"
	errStep          = "cannot %s %s: %v"
	errRename        = "cannot %s %s to %s: %v"
	errNoFileName    = "output path %s has no file name"
	errAlsoCleanup   = "%v; also %v"
)

type Step uint8

const (
	Create Step = iota
	Write
	Sync
	Close
	Rename
	Remove
)

func Failure(err error) *failure.Failure {
	if err == nil {
		return nil
	}
	written, isWrite := errors.AsType[*AtomicWriteError](err)
	if !isWrite || written.Cleanup == nil {
		return failure.Of(err)
	}
	content := failure.Of(written.Failure)
	return &failure.Failure{Severity: content.Severity, Message: written.Error()}
}

type IoFailure struct {
	Step   Step
	Path   string
	Target string
	Err    error
}

var stepVerbs = [...]string{
	Create: verbCreate,
	Write:  verbWrite,
	Sync:   verbSync,
	Close:  verbClose,
	Rename: verbRename,
	Remove: verbRemove,
}

func (f *IoFailure) Error() string {
	if f.Step == Rename {
		return fmt.Sprintf(errRename, stepVerbs[f.Step], f.Path, f.Target, oserror.Describe(f.Err))
	}
	return fmt.Sprintf(errStep, stepVerbs[f.Step], f.Path, oserror.Describe(f.Err))
}

func (f *IoFailure) Unwrap() error {
	return f.Err
}

type NoFileNameError struct {
	Target string
}

func (e *NoFileNameError) Error() string {
	return fmt.Sprintf(errNoFileName, e.Target)
}

type AtomicWriteError struct {
	Failure error
	Cleanup *IoFailure
}

func (e *AtomicWriteError) Error() string {
	if e.Cleanup == nil {
		return e.Failure.Error()
	}
	return fmt.Sprintf(errAlsoCleanup, e.Failure, e.Cleanup)
}

func (e *AtomicWriteError) Unwrap() error {
	return e.Failure
}

func WriteAtomically(target string, write func(*bufio.Writer) error) error {
	temporary, named := temporaryPath(target)
	if !named {
		return &AtomicWriteError{Failure: &NoFileNameError{Target: target}}
	}
	failed := func(step Step, err error) *IoFailure {
		return &IoFailure{Step: step, Path: temporary, Target: target, Err: Cause(err)}
	}
	file, err := os.OpenFile(temporary, temporaryFlags, temporaryMode) //nolint:gosec
	if err != nil {
		return &AtomicWriteError{Failure: failed(Create, err)}
	}
	failure := fill(file, write, failed)
	if err := file.Close(); err != nil && failure == nil {
		failure = failed(Close, err)
	}
	if failure == nil {
		if err := os.Rename(temporary, target); err != nil {
			failure = failed(Rename, err)
		}
	}
	if failure == nil {
		return nil
	}
	written := &AtomicWriteError{Failure: failure}
	if err := os.Remove(temporary); err != nil {
		written.Cleanup = failed(Remove, err)
	}
	return written
}

func fill(file *os.File, write func(*bufio.Writer) error, failed func(Step, error) *IoFailure) error {
	buffered := bufio.NewWriter(file)
	if err := write(buffered); err != nil {
		return err
	}
	if err := buffered.Flush(); err != nil {
		return failed(Write, err)
	}
	if err := file.Sync(); err != nil {
		return failed(Sync, err)
	}
	return nil
}

func Cause(err error) error {
	if pathError, ok := errors.AsType[*fs.PathError](err); ok {
		return pathError.Err
	}
	if linkError, ok := errors.AsType[*os.LinkError](err); ok {
		return linkError.Err
	}
	return err
}

func temporaryPath(target string) (string, bool) {
	trimmed := strings.TrimRight(target, separator)
	for strings.HasSuffix(trimmed, separator+currentDirectory) {
		trimmed = strings.TrimRight(strings.TrimSuffix(trimmed, currentDirectory), separator)
	}
	directory, name, nested := strings.CutLast(trimmed, separator)
	if !nested {
		directory, name = none, trimmed
	} else {
		directory += separator
	}
	if len(name) == 0 || name == currentDirectory || name == parentDirectory {
		return none, false
	}
	return fmt.Sprintf(temporaryName, directory, name, os.Getpid()), true
}
