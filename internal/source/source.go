package source

import (
	"fmt"
	"os"

	"github.com/stubbedev/opcov/internal/oserror"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	errRead  = "cannot read source %s: %s"
	errStale = "source %s changed since the report was written: the report records sha256 %s, the file has %s"
)

type ReadError struct {
	Path string
	Err  error
}

func (e *ReadError) Error() string {
	return fmt.Sprintf(errRead, e.Path, oserror.Describe(e.Err))
}

func (e *ReadError) Unwrap() error {
	return e.Err
}

type StaleError struct {
	Path     string
	Recorded report.Sha256
	Found    report.Sha256
}

func (e *StaleError) Error() string {
	return fmt.Sprintf(errStale, e.Path, e.Recorded, e.Found)
}

func ReadVerified(paths report.PathBase, path report.SourcePath, file report.FileCoverage) ([]byte, error) {
	disk := paths.DiskPath(path)
	content, err := os.ReadFile(disk) //nolint:gosec
	if err != nil {
		return nil, &ReadError{Path: disk, Err: err}
	}
	if found := report.Digest(content); found != file.Sha256 {
		return nil, &StaleError{Path: disk, Recorded: file.Sha256, Found: found}
	}
	return content, nil
}
