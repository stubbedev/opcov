package convert

import (
	"fmt"
	"sync"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/source"
)

const errIgnored = "cannot find the lines %s ignores: %w"

type exclusion interface {
	apply(path report.SourcePath, file report.FileCoverage) (report.FileCoverage, error)
}

type recorded struct{}

func (recorded) apply(_ report.SourcePath, file report.FileCoverage) (report.FileCoverage, error) {
	return file, nil
}

type lineSet map[cfg.Line]struct{}

func (s lineSet) has(line cfg.Line) bool {
	_, found := s[line]
	return found
}

type annotated struct {
	paths   report.PathBase
	version token.Version
	mutex   sync.Mutex
	found   map[report.SourcePath]lineSet
}

func (a *annotated) apply(path report.SourcePath, file report.FileCoverage) (report.FileCoverage, error) {
	ignored, err := a.ignored(path, file)
	if err != nil {
		return report.FileCoverage{}, err
	}
	return file.ExcludingLines(ignored.has), nil
}

func (a *annotated) ignored(path report.SourcePath, file report.FileCoverage) (lineSet, error) {
	a.mutex.Lock()
	known, cached := a.found[path]
	a.mutex.Unlock()
	if cached {
		return known, nil
	}
	content, err := source.ReadVerified(a.paths, path, file)
	if err != nil {
		return nil, err
	}
	numbers, err := analysis.IgnoredByAnnotations(string(content), a.version)
	if err != nil {
		return nil, fmt.Errorf(errIgnored, a.paths.DiskPath(path), err)
	}
	lines := make(lineSet, len(numbers))
	for _, number := range numbers {
		line, _ := cfg.NewLine(uint32(number))
		lines[line] = struct{}{}
	}
	a.mutex.Lock()
	a.found[path] = lines
	a.mutex.Unlock()
	return lines, nil
}

func exclusionOf(input Input) (exclusion, error) {
	if input.Annotations == analysis.DisregardAnnotations {
		return recorded{}, nil
	}
	version, err := token.ParseVersion(input.Header.Generator.PHP)
	if err != nil {
		return nil, err
	}
	return &annotated{paths: input.Header.Paths, version: version, found: map[report.SourcePath]lineSet{}}, nil
}
