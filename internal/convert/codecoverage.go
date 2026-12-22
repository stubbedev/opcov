package convert

import (
	"bufio"
	"io"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/codecoverage"
	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
	"github.com/stubbedev/opcov/internal/output"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/source"
)

type CodeCoverageOptions struct {
	Deprecated      analysis.Deprecated
	Text            codecoverage.TextOptions
	Crap4JThreshold int
	Source          codecoverage.SourceInclusion
	Targeting       Targeting
	Paths           codecoverage.PathDetail
}

func DefaultCodeCoverageOptions() CodeCoverageOptions {
	return CodeCoverageOptions{
		Text:            codecoverage.TextOptions{Thresholds: codecoverage.DefaultThresholds()},
		Crap4JThreshold: codecoverage.DefaultCrap4JThreshold,
	}
}

func (c *context) analysisOptions() analysis.Options {
	return analysis.Options{Annotations: c.Annotations, Deprecated: c.CodeCoverage.Deprecated, Release: c.release}
}

type loaded struct {
	path      string
	processed *codecoverage.Processed
}

func buildModel(c *context) (*codecoverage.Model, error) {
	version, err := token.ParseVersion(c.Header.Generator.PHP)
	if err != nil {
		return nil, err
	}
	paths := c.Header.Paths
	var processed []codecoverage.Processed
	var disk []string
	options := c.analysisOptions()
	err = entries(c,
		func(_ int, path report.SourcePath, coverage report.FileCoverage) (loaded, error) {
			file := loaded{path: paths.DiskPath(path)}
			if !codecoverage.Reported(coverage) {
				return file, nil
			}
			content, err := source.ReadVerified(paths, path, coverage)
			if err != nil {
				return file, err
			}
			found, err := codecoverage.Process(c.Header.Tests, version, options, file.path, coverage, content, c.CodeCoverage.Paths)
			file.processed = &found
			return file, err
		},
		func(file loaded) error {
			disk = append(disk, file.path)
			if file.processed != nil {
				for _, notice := range file.processed.Data.Notices {
					c.warn(notice)
				}
				processed = append(processed, *file.processed)
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	if c.CodeCoverage.Targeting.enabled() {
		if processed, err = c.attribute(processed, version, options); err != nil {
			return nil, err
		}
	}
	model := codecoverage.NewModel(processed, disk, c.Header.Tests)
	return &model, nil
}

func reportText(render func(*codecoverage.Model, *context) string) func(*context, io.Writer) error {
	return func(c *context, out io.Writer) error {
		model, err := buildModel(c)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, render(model, c))
		return err
	}
}

func reportDirectory(render func(*codecoverage.Model, *context) []codecoverage.Document) func(*context) ([]output.File, error) {
	return func(c *context) ([]output.File, error) {
		model, err := buildModel(c)
		if err != nil {
			return nil, err
		}
		documents := render(model, c)
		files := make([]output.File, len(documents))
		for index, document := range documents {
			files[index] = output.File{Path: document.Path, Content: document.Content}
		}
		return files, nil
	}
}

var (
	writeText = reportText(func(m *codecoverage.Model, c *context) string {
		return codecoverage.Text(m, c.CodeCoverage.Text)
	})
	writeCrap4J = reportText(func(m *codecoverage.Model, c *context) string {
		return codecoverage.Crap4J(m, c.CodeCoverage.Crap4JThreshold)
	})
	writeOpenClover = reportText(func(m *codecoverage.Model, _ *context) string {
		return codecoverage.OpenClover(m)
	})
	writePHP = reportText(func(m *codecoverage.Model, c *context) string {
		return codecoverage.Cov(m, c.Header.Generator)
	})
	writePHP12 = reportText(func(m *codecoverage.Model, c *context) string {
		return codecoverage.Cov12(m, c.analysisOptions(), c.CodeCoverage.Targeting.Unlisted)
	})
	writePHPUnitXML = reportDirectory(func(m *codecoverage.Model, c *context) []codecoverage.Document {
		return codecoverage.PHPUnitXML(m, c.CodeCoverage.Source)
	})
	writeJSONL = reportDirectory(func(m *codecoverage.Model, _ *context) []codecoverage.Document {
		return codecoverage.JSONL(m)
	})
)

type Sink interface {
	Warn(message string)
	WriteFile(write func(*bufio.Writer) error) error
	WriteDirectory(files []output.File) error
}
