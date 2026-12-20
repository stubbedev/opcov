package convert

import (
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/oserror"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/stream"
	"github.com/stubbedev/opcov/internal/view"
)

const (
	errConvert = "cannot convert %s to %s: %s"
	errChanged = "cannot convert %s: the report changed while it was read"
	timestamp  = "0"
	complexity = "0"

	cloverName     = "clover"
	cloverDebug    = "Clover"
	coberturaName  = "cobertura"
	coberturaDebug = "Cobertura"
	lcovName       = "lcov"
	lcovDebug      = "Lcov"
	htmlName       = "html"
	htmlDebug      = "Html"
)

type Format uint8

const (
	Clover Format = iota
	Cobertura
	Lcov
	HTML
)

type formatInfo struct {
	name  string
	debug string
	write func(*context, io.Writer) error
}

var formats = [...]formatInfo{
	Clover:    {name: cloverName, debug: cloverDebug, write: writeClover},
	Cobertura: {name: coberturaName, debug: coberturaDebug, write: writeCobertura},
	Lcov:      {name: lcovName, debug: lcovDebug, write: writeLcov},
	HTML:      {name: htmlName, debug: htmlDebug, write: writeHTML},
}

func FormatNames() []string {
	names := make([]string, len(formats))
	for index, info := range formats {
		names[index] = info.name
	}
	return names
}

type Input struct {
	Report  string
	Header  report.Header
	Format  Format
	Version string
}

type context struct {
	Input
	debug string
}

func (c *context) fail(err error) *failure.Failure {
	if input, isInput := errors.AsType[*failure.Failure](err); isInput {
		return input
	}
	return failure.NewFailed(fmt.Sprintf(errConvert, c.Report, c.debug, oserror.Describe(err)))
}

func (c *context) changed() error {
	return failure.NewFailed(fmt.Sprintf(errChanged, c.Report))
}

func each[T any](c *context, work func(int, *view.FileView, report.FileCoverage) (T, error), emit func(T) error) error {
	paths, tests := c.Header.Paths, c.Header.Tests
	return stream.Entries(c.Report, c.Header, stream.SourceFiles,
		func(sequence int, path report.SourcePath, file report.FileCoverage) (T, error) {
			fileView := view.Of(paths, tests, path, file)
			value, err := work(sequence, &fileView, file)
			if err != nil {
				return value, c.fail(err)
			}
			return value, nil
		},
		func(value T) error {
			if err := emit(value); err != nil {
				return c.fail(err)
			}
			return nil
		})
}

func Convert(input Input, out io.Writer) *failure.Failure {
	format := formats[input.Format]
	c := &context{Input: input, debug: format.debug}
	if err := format.write(c, out); err != nil {
		return c.fail(err)
	}
	return nil
}

func ParseFormat(name string) (Format, bool) {
	index := slices.IndexFunc(formats[:], func(info formatInfo) bool { return info.name == name })
	return Format(index), index >= 0
}
