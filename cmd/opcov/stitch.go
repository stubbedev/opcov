package main

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/filter"
	"github.com/stubbedev/opcov/internal/gate"
	"github.com/stubbedev/opcov/internal/impact"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/stream"
)

const (
	stitchName         = "stitch"
	stitchAbout        = "Lay a run of the tests a change reaches over a baseline report, giving the report of a run of every test"
	argBaseline        = "baseline"
	argPartial         = "partial"
	baselineHelp       = "Baseline report: a run of every test on the commit the diff starts from"
	partialHelp        = "Report of the working tree's run of the tests `opcov impact --whole-files` selects"
	stitchedOutputHelp = "Stitched report to write"
	openVerb           = "open"

	shownItems    = 10
	itemPrefix    = "\n  "
	moreItems     = "\n  and %d more"
	unboundedItem = "%s: %s"
	staleItem     = "%s: the file has sha256 %s, the partial report records %s"
	absentItem    = "%s: the file does not exist"
	errUnbounded  = "cannot stitch: %d change(s) reach tests the baseline cannot name, so only a run of every test measures the branch:%s"
	errNotRerun   = "cannot stitch: %d test(s) that reach the change did not run in %s; run `opcov impact --whole-files --format filter` for the tests to run:%s"
	errOtherTree  = "the partial report %s was not built from the working tree:%s"
)

func stitchCommand() subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  stitchName,
			About: stitchAbout,
			Args: []cli.Arg{
				{ID: argBaseline, Long: argBaseline, ValueName: reportValue, Help: baselineHelp, Required: true},
				{ID: argPartial, Long: argPartial, ValueName: reportValue, Help: partialHelp, Required: true},
				{ID: argDiff, Long: argDiff, ValueName: diffValue, Help: impactDiffHelp, Required: true},
				stripArg(),
				{ID: argBase, Long: argBase, ValueName: rootValue, Help: baseHelp},
				{ID: argIgnore, Long: argIgnore, ValueName: pathValue, Help: ignoreHelp, Multiple: true},
				outputArg(stitchedOutputHelp),
			},
		},
		run: stitchRun,
	}
}

func stitchRun(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
	patch, failed := readPatch(matches, s.in)
	if failed != nil {
		return failure.Clean, failed
	}
	base, failed := gateBase(matches)
	if failed != nil {
		return failure.Clean, failed
	}
	return failure.Clean, stitching{
		baseline: matches.Value(argBaseline),
		partial:  matches.Value(argPartial),
		output:   matches.Value(argOutput),
		base:     base,
		ignore:   matches.Values(argIgnore),
		patch:    patch,
	}.run()
}

type stitching struct {
	baseline string
	partial  string
	output   string
	base     string
	ignore   []string
	patch    changes.Patch
}

func listed(items []string) string {
	shown := items[:min(len(items), shownItems)]
	listing := itemPrefix + strings.Join(shown, itemPrefix)
	if more := len(items) - len(shown); more > 0 {
		listing += fmt.Sprintf(moreItems, more)
	}
	return listing
}

func unboundedChanges(result *impact.Result) []string {
	var described []string
	for _, change := range result.Changes {
		if effect, unbounded := change.Effect.(impact.Unbounded); unbounded {
			described = append(described, fmt.Sprintf(unboundedItem, change.Path(), effect.Reason))
		}
	}
	return described
}

func rerunAll(result *impact.Result, partial string, header report.Header) *failure.Failure {
	ran := map[string]bool{}
	for _, test := range header.Tests.Tests() {
		ran[test] = true
	}
	missing := slices.DeleteFunc(slices.Clone(result.Tests), func(test string) bool { return ran[test] })
	if len(missing) == 0 {
		return nil
	}
	return failure.NewRefused(fmt.Sprintf(errNotRerun, len(missing), partial, listed(missing)))
}

func describeStale(paths report.PathBase, path report.SourcePath, file report.FileCoverage) (string, error) {
	disk := paths.DiskPath(path)
	content, err := os.ReadFile(disk) //nolint:gosec
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf(absentItem, path), nil
	case err != nil:
		return "", failure.IO(readAction, disk, err)
	}
	if found := report.Digest(content); found != file.Sha256 {
		return fmt.Sprintf(staleItem, path, found, file.Sha256), nil
	}
	return "", nil
}

func builtFromDisk(partial string, header report.Header) *failure.Failure {
	var stale []string
	err := stream.Entries(partial, header, stream.SourceFiles,
		func(_ int, path report.SourcePath, file report.FileCoverage) (string, error) {
			return describeStale(header.Paths, path, file)
		},
		func(found string) error {
			if found != "" {
				stale = append(stale, found)
			}
			return nil
		})
	if err != nil {
		return failure.Of(err)
	}
	if len(stale) == 0 {
		return nil
	}
	return failure.NewFailed(fmt.Sprintf(errOtherTree, partial, listed(stale)))
}

type rerun struct {
	tests       map[string]bool
	testClasses map[string]bool
	classes     map[string]bool
}

func rerunOf(result *impact.Result) rerun {
	r := rerun{tests: map[string]bool{}, testClasses: map[string]bool{}, classes: map[string]bool{}}
	for _, test := range result.Tests {
		r.tests[test] = true
		if class, named := impact.TestClass(test); named {
			r.testClasses[class] = true
		}
	}
	for _, class := range result.Classes {
		r.classes[strings.ToLower(class)] = true
	}
	return r
}

func (r rerun) replaces(subject report.Subject) bool {
	bucket, isBucket := subject.(report.Bucket)
	if !isBucket {
		class, named := impact.TestClass(subject.String())
		return r.tests[subject.String()] || (named && r.classes[class])
	}
	class, named := bucket.Class()
	lowered := strings.ToLower(class)
	return !named || r.classes[lowered] || r.testClasses[lowered]
}

func (s stitching) touched(paths report.PathBase) map[string]bool {
	touched := map[string]bool{}
	for _, file := range s.patch {
		for _, name := range []string{file.Old, file.New} {
			if name == "" {
				continue
			}
			if path, inside := gate.Resolve(paths, s.base, name); inside {
				touched[path.String()] = true
			}
		}
	}
	return touched
}

func (s stitching) run() *failure.Failure {
	header, failed := stream.Header(s.baseline)
	if failed != nil {
		return failed
	}
	result, failed := impact.Evaluate(impact.Input{Report: s.baseline, Header: header, Patch: s.patch, Base: s.base, Ignore: s.ignore, Scope: impact.Files})
	if failed != nil {
		return failed
	}
	if unbounded := unboundedChanges(&result); len(unbounded) > 0 {
		return failure.NewRefused(fmt.Sprintf(errUnbounded, len(unbounded), listed(unbounded)))
	}
	partial, failed := stream.Header(s.partial)
	if failed != nil {
		return failed
	}
	if failed := rerunAll(&result, s.partial, partial); failed != nil {
		return failed
	}
	if failed := builtFromDisk(s.partial, partial); failed != nil {
		return failed
	}
	touched := s.touched(header.Paths)
	changed := func(path report.SourcePath) bool {
		if host, isEval := filter.EvalHost(path.String()); isEval {
			return touched[host]
		}
		return touched[path.String()]
	}
	return writeAtomically(s.output, func(out *bufio.Writer) error {
		return s.write(out, rerunOf(&result).replaces, changed)
	})
}

func (s stitching) write(out *bufio.Writer, replaced func(report.Subject) bool, changed func(report.SourcePath) bool) error {
	names := []string{s.baseline, s.partial}
	readers := make([]*bufio.Reader, len(names))
	for index, path := range names {
		file, err := os.Open(path) //nolint:gosec
		if err != nil {
			return failure.IO(openVerb, path, err)
		}
		defer file.Close()
		readers[index] = bufio.NewReader(file)
	}
	if err := report.StitchStreams(readers[0], readers[1], replaced, changed, out); err != nil {
		return failure.Merge(err.(report.StreamMergeError), names) //nolint:errorlint
	}
	return nil
}
