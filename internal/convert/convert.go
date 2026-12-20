package convert

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/oserror"
	"github.com/stubbedev/opcov/internal/output"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/stream"
	"github.com/stubbedev/opcov/internal/view"
)

const (
	errConvert = "cannot convert %s to %s: %s"
	errChanged = "cannot convert %s: the report changed while it was read"
	timestamp  = "0"
	complexity = "0"

	cloverName      = "clover"
	cloverDebug     = "Clover"
	coberturaName   = "cobertura"
	coberturaDebug  = "Cobertura"
	lcovName        = "lcov"
	lcovDebug       = "Lcov"
	htmlName        = "html"
	htmlDebug       = "Html"
	textName        = "text"
	textDebug       = "Text"
	crap4jName      = "crap4j"
	crap4jDebug     = "Crap4J"
	openCloverName  = "openclover"
	openCloverDebug = "OpenClover"
	phpunitXMLName  = "phpunit-xml"
	phpunitXMLDebug = "PHPUnit XML"
	jsonlName       = "jsonl"
	jsonlDebug      = "JSONL"
	phpName         = "php"
	phpDebug        = "PHP"
	pathSeparator   = "/"
)

type Format uint8

const (
	Clover Format = iota
	Cobertura
	Lcov
	HTML
	Text
	Crap4J
	OpenClover
	PHPUnitXML
	JSONL
	PHP
)

type target interface {
	emit(c *context, sink Sink) error
}

type fileTarget func(*context, io.Writer) error

func (write fileTarget) emit(c *context, sink Sink) error {
	return sink.WriteFile(func(out *bufio.Writer) error {
		if err := write(c, out); err != nil {
			return c.fail(err)
		}
		return nil
	})
}

type directoryTarget func(*context) ([]output.File, error)

func (render directoryTarget) emit(c *context, sink Sink) error {
	files, err := render(c)
	if err != nil {
		return c.fail(err)
	}
	return sink.WriteDirectory(files)
}

type formatInfo struct {
	name   string
	debug  string
	target target
}

var formats = [...]formatInfo{
	Clover:     {name: cloverName, debug: cloverDebug, target: fileTarget(writeClover)},
	Cobertura:  {name: coberturaName, debug: coberturaDebug, target: fileTarget(writeCobertura)},
	Lcov:       {name: lcovName, debug: lcovDebug, target: fileTarget(writeLcov)},
	HTML:       {name: htmlName, debug: htmlDebug, target: fileTarget(writeHTML)},
	Text:       {name: textName, debug: textDebug, target: fileTarget(writeText)},
	Crap4J:     {name: crap4jName, debug: crap4jDebug, target: fileTarget(writeCrap4J)},
	OpenClover: {name: openCloverName, debug: openCloverDebug, target: fileTarget(writeOpenClover)},
	PHPUnitXML: {name: phpunitXMLName, debug: phpunitXMLDebug, target: directoryTarget(writePHPUnitXML)},
	JSONL:      {name: jsonlName, debug: jsonlDebug, target: directoryTarget(writeJSONL)},
	PHP:        {name: phpName, debug: phpDebug, target: fileTarget(writePHP)},
}

func FormatNames() []string {
	names := make([]string, len(formats))
	for index, info := range formats {
		names[index] = info.name
	}
	return names
}

type Input struct {
	Report       string
	Header       report.Header
	Format       Format
	Version      string
	Filter       Filter
	Annotations  analysis.Annotations
	CodeCoverage CodeCoverageOptions
}

type Filter struct {
	directories []string
}

func NewFilter(directories []string) Filter {
	return Filter{directories: directories}
}

func (f Filter) admits(disk string) bool {
	if len(f.directories) == 0 {
		return true
	}
	return slices.ContainsFunc(f.directories, func(directory string) bool {
		return strings.HasPrefix(disk, strings.TrimSuffix(directory, pathSeparator)+pathSeparator)
	})
}

type context struct {
	Input
	debug    string
	excluded exclusion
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

func entries[T any](c *context, work stream.Process[T], emit func(T) error) error {
	wants := func(path report.SourcePath) bool {
		return stream.SourceFiles(path) && c.Filter.admits(c.Header.Paths.DiskPath(path))
	}
	return stream.Entries(c.Report, c.Header, wants,
		func(sequence int, path report.SourcePath, file report.FileCoverage) (T, error) {
			value, err := work(sequence, path, file)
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

func each[T any](c *context, work func(int, *view.FileView, report.FileCoverage) (T, error), emit func(T) error) error {
	return entries(c,
		func(sequence int, path report.SourcePath, file report.FileCoverage) (T, error) {
			kept, err := c.excluded.apply(path, file)
			if err != nil {
				var zero T
				return zero, err
			}
			fileView := view.Of(c.Header.Paths, c.Header.Tests, path, kept)
			return work(sequence, &fileView, kept)
		},
		emit)
}

func Convert(input Input, sink Sink) *failure.Failure {
	format := formats[input.Format]
	c := &context{Input: input, debug: format.debug}
	excluded, err := exclusionOf(input)
	if err != nil {
		return c.fail(err)
	}
	c.excluded = excluded
	if err := format.target.emit(c, sink); err != nil {
		return c.fail(err)
	}
	return nil
}

func ParseFormat(name string) (Format, bool) {
	index := slices.IndexFunc(formats[:], func(info formatInfo) bool { return info.name == name })
	return Format(index), index >= 0
}
