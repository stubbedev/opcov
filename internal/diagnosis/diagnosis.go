package diagnosis

import (
	"maps"
	"slices"
	"sync/atomic"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/source"
	"github.com/stubbedev/opcov/internal/stream"
	"github.com/stubbedev/opcov/internal/syntax"
)

type UnmatchedOutcome struct {
	Function cfg.FunctionKey
	ID       report.OutcomeID
	Kind     kind.EdgeKind
	Line     cfg.Line
	Reason   string
}

type MissingFunction struct {
	Function cfg.FunctionKey
	Reason   string
}

type File struct {
	Path     report.SourcePath
	Missing  []MissingFunction
	Outcomes []UnmatchedOutcome
}

type Diagnosis struct {
	Outcomes  int
	Unmatched int
	Unchecked int
	Files     []File
}

func (f File) blocks() bool {
	return len(f.Missing) > 0 || slices.ContainsFunc(f.Outcomes, func(outcome UnmatchedOutcome) bool { return outcome.Kind.CountsTowardVerdict() })
}

func (d *Diagnosis) Verdict() failure.Verdict {
	if slices.ContainsFunc(d.Files, File.blocks) {
		return failure.Findings
	}
	return failure.Clean
}

type diagnosed struct {
	file     File
	outcomes int
}

func parse(paths report.PathBase, path report.SourcePath, file report.FileCoverage) (*syntax.SourceFile, error) {
	content, err := source.ReadVerified(paths, path, file)
	if err != nil {
		return nil, err
	}
	key, err := source.KeyFile(path)
	if err != nil {
		return nil, err
	}
	return syntax.Parse(key, string(content))
}

func diagnose(path report.SourcePath, coverage report.FileCoverage, parsed *syntax.SourceFile) diagnosed {
	found := diagnosed{file: File{Path: path}}
	for _, key := range slices.SortedFunc(maps.Keys(coverage.Functions), cfg.CompareFunctionKeys) {
		outcomes := coverage.Functions[key].Outcomes.Items()
		found.outcomes += len(outcomes)
		located, err := parsed.Function(key)
		if err != nil {
			found.file.Missing = append(found.file.Missing, MissingFunction{Function: key, Reason: err.Error()})
			continue
		}
		refs := make([]syntax.OutcomeRef, len(outcomes))
		for index, outcome := range outcomes {
			probe := outcome.Probe()
			refs[index] = syntax.OutcomeRef{Site: probe.Site, Kind: probe.Kind.Get(), Line: probe.Line}
		}
		matching := located.MatchOutcomes(refs)
		for index, matched := range matching.Outcomes() {
			if _, reason := matched.Location(); reason != nil {
				found.file.Outcomes = append(found.file.Outcomes, UnmatchedOutcome{
					Function: key, ID: outcomes[index].Probe().ID, Kind: matched.Outcome.Kind, Line: matched.Outcome.Line, Reason: reason.String(),
				})
			}
		}
	}
	return found
}

func Of(reportPath string) (Diagnosis, *failure.Failure) {
	var d Diagnosis
	header, failed := stream.Header(reportPath)
	if failed != nil {
		return d, failed
	}
	var unchecked atomic.Int64
	err := stream.Entries(reportPath, header,
		func(path report.SourcePath) bool {
			checked := stream.SourceFiles(path)
			if !checked {
				unchecked.Add(1)
			}
			return checked
		},
		func(_ int, path report.SourcePath, file report.FileCoverage) (diagnosed, error) {
			parsed, err := parse(header.Paths, path, file)
			if err != nil {
				return diagnosed{}, failure.NewFailed(err.Error())
			}
			return diagnose(path, file, parsed), nil
		},
		func(found diagnosed) error {
			d.Outcomes += found.outcomes
			d.Unmatched += len(found.file.Outcomes)
			if len(found.file.Missing) > 0 || len(found.file.Outcomes) > 0 {
				d.Files = append(d.Files, found.file)
			}
			return nil
		})
	if err != nil {
		return d, failure.Of(err)
	}
	d.Unchecked = int(unchecked.Load())
	return d, nil
}
