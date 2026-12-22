package source

import (
	"fmt"
	"os"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/oserror"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	errKeyFile = "cannot use %s as a function key file: %v"
	errRead    = "cannot read source %s: %s"
	errStale   = "source %s changed since the report was written: the report records sha256 %s, the file has %s"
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

func KeyFile(path report.SourcePath) (cfg.FilePath, error) {
	key, err := cfg.ParseFilePath(path.String())
	if err != nil {
		return cfg.FilePath{}, fmt.Errorf(errKeyFile, path, err)
	}
	return key, nil
}

func Load(paths report.PathBase, path report.SourcePath, file report.FileCoverage) (*syntax.SourceFile, string, error) {
	content, err := ReadVerified(paths, path, file)
	if err != nil {
		return nil, "", err
	}
	key, err := KeyFile(path)
	if err != nil {
		return nil, "", err
	}
	text := string(content)
	parsed, err := syntax.Parse(key, text)
	return parsed, text, err
}

func NameOutcomes(function *syntax.FunctionSource, coverage report.Function) (report.Function, syntax.Matching, error) {
	outcomes := coverage.Outcomes.Items()
	matching := MatchOutcomes(function, outcomes)
	for index, matched := range matching.Outcomes() {
		named, err := report.NewOutcomeKind(matched.Outcome.Kind)
		if err != nil {
			return report.Function{}, syntax.Matching{}, err
		}
		probe := outcomes[index].Probe()
		probe.Kind = named
		if outcomes[index], err = report.NewOutcome(probe, outcomes[index].Hits()); err != nil {
			return report.Function{}, syntax.Matching{}, err
		}
	}
	named, err := report.NewIDSorted(outcomes)
	coverage.Outcomes = named
	return coverage, matching, err
}

func MatchOutcomes(function *syntax.FunctionSource, outcomes []report.Outcome) syntax.Matching {
	refs := make([]syntax.OutcomeRef, len(outcomes))
	for index, outcome := range outcomes {
		probe := outcome.Probe()
		refs[index] = syntax.OutcomeRef{Site: probe.Site, Kind: probe.Kind.Get(), Line: probe.Line}
	}
	return function.MatchOutcomes(refs)
}
