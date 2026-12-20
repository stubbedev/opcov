package output

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	directoryMode = fs.FileMode(0o777)
	errNotDir     = "output path %s exists and is not a directory"
)

type File struct {
	Path    string
	Content string
}

type NotDirectoryError struct {
	Target string
}

func (e *NotDirectoryError) Error() string {
	return fmt.Sprintf(errNotDir, e.Target)
}

func WriteDirectoryAtomically(target string, files []File) error {
	temporary, named := temporaryPath(target)
	if !named {
		return &AtomicWriteError{Failure: &NoFileNameError{Target: target}}
	}
	failure := placeDirectory(temporary, target, files)
	if failure == nil {
		return nil
	}
	written := &AtomicWriteError{Failure: failure}
	if err := os.RemoveAll(temporary); err != nil {
		written.Cleanup = &IoFailure{Step: Remove, Path: temporary, Err: cause(err)}
	}
	return written
}

func placeDirectory(temporary, target string, files []File) error {
	failed := func(step Step, path string, err error) *IoFailure {
		return &IoFailure{Step: step, Path: path, Target: target, Err: cause(err)}
	}
	if err := os.Mkdir(temporary, directoryMode); err != nil {
		return failed(Create, temporary, err)
	}
	for _, file := range files {
		if err := writeFile(filepath.Join(temporary, filepath.FromSlash(file.Path)), file.Content, failed); err != nil {
			return err
		}
	}
	err := os.Rename(temporary, target)
	if err == nil {
		return nil
	}
	existing, statErr := os.Lstat(target)
	switch {
	case statErr != nil:
		return failed(Rename, temporary, err)
	case !existing.IsDir():
		return &NotDirectoryError{Target: target}
	}
	if err := exchange(temporary, target); err != nil {
		return failed(Rename, temporary, err)
	}
	if err := os.RemoveAll(temporary); err != nil {
		return failed(Remove, temporary, err)
	}
	return nil
}

func writeFile(path, content string, failed func(Step, string, error) *IoFailure) error {
	if err := os.MkdirAll(filepath.Dir(path), directoryMode); err != nil {
		return failed(Create, filepath.Dir(path), err)
	}
	file, err := os.OpenFile(path, temporaryFlags, temporaryMode) //nolint:gosec
	if err != nil {
		return failed(Create, path, err)
	}
	_, err = file.WriteString(content)
	step := Write
	if err == nil {
		step, err = Sync, file.Sync()
	}
	if closeErr := file.Close(); err == nil && closeErr != nil {
		step, err = Close, closeErr
	}
	if err != nil {
		return failed(step, path, err)
	}
	return nil
}
