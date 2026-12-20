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
}

func DefaultCodeCoverageOptions() CodeCoverageOptions {
	return CodeCoverageOptions{
		Text:            codecoverage.TextOptions{Thresholds: codecoverage.DefaultThresholds()},
		Crap4JThreshold: codecoverage.DefaultCrap4JThreshold,
	}
}

func buildModel(c *context) (*codecoverage.Model, error) {
	version, err := token.ParseVersion(c.Header.Generator.PHP)
	if err != nil {
		return nil, err
	}
	paths := c.Header.Paths
	var processed []codecoverage.Processed
	options := analysis.Options{Annotations: c.Annotations, Deprecated: c.CodeCoverage.Deprecated}
	err = entries(c,
		func(_ int, path report.SourcePath, coverage report.FileCoverage) (*codecoverage.Processed, error) {
			if !codecoverage.Reported(coverage) {
				return nil, nil
			}
			content, err := source.ReadVerified(paths, path, coverage)
			if err != nil {
				return nil, err
			}
			found, err := codecoverage.Process(c.Header.Tests, version, options, paths.DiskPath(path), coverage, content)
			return &found, err
		},
		func(found *codecoverage.Processed) error {
			if found != nil {
				processed = append(processed, *found)
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	model := codecoverage.NewModel(processed, c.Header.Tests)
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
	writePHPUnitXML = reportDirectory(func(m *codecoverage.Model, c *context) []codecoverage.Document {
		return codecoverage.PHPUnitXML(m, c.CodeCoverage.Source)
	})
	writeJSONL = reportDirectory(func(m *codecoverage.Model, _ *context) []codecoverage.Document {
		return codecoverage.JSONL(m)
	})
)

type Sink interface {
	WriteFile(write func(*bufio.Writer) error) error
	WriteDirectory(files []output.File) error
}
