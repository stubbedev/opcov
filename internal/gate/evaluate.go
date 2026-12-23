package gate

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/filter"
	"github.com/stubbedev/opcov/internal/paths"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/source"
	"github.com/stubbedev/opcov/internal/stream"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	errSelection    = "cannot rebuild the report's file selection relative to %s: %v"
	errNeeded       = "%v; the analyzer's types were needed to decide %s%s"
	neededMore      = " and %d more"
	needOutcome     = "outcome %s %s at %s of %s"
	needLoop        = "loop %s (%s, line %s) of %s"
	needEnd         = "whether line %s of %s can run"
	resolveVerb     = "resolve"
	OutsideRoot     = "outside the report's root"
	NotPHP          = "not a " + scripts.Extension + " file"
	missingFile     = "does not exist"
	patternUnproven = "the report's opcov.exclude_pattern may exclude it, and the gate cannot evaluate PCRE patterns"
	pathSeparator   = string(filepath.Separator)
)

type Input struct {
	Report  string
	Header  report.Header
	Changes []changes.File
	Base    string
	Paths   *PathRule
}

type evaluatedFile struct {
	path      report.SourcePath
	functions []evaluated
}

func (f *evaluatedFile) sites() *siteSet {
	sites := newSiteSet()
	for index := range f.functions {
		function := &f.functions[index]
		for _, candidate := range function.analysed {
			sites.loops[candidate.offset] = true
		}
		for _, candidate := range function.outcomes {
			candidate.question.ask(sites)
		}
		if function.end != nil && function.end.braced {
			sites.ends[function.end.brace] = true
		}
		if function.paths != nil {
			for _, end := range function.paths.Ends() {
				sites.ends[end] = true
			}
		}
	}
	return sites
}

func (f *evaluatedFile) needingTypes() []string {
	var needing []string
	for index := range f.functions {
		function := &f.functions[index]
		for _, candidate := range function.outcomes {
			finding := candidate.finding
			needing = append(needing, fmt.Sprintf(needOutcome, finding.ID, finding.Kind, finding.location(), f.path))
		}
		for _, candidate := range function.analysed {
			looped := candidate.finding
			needing = append(needing, fmt.Sprintf(needLoop, looped.ID, looped.Kind, looped.Line, f.path))
		}
		if function.end != nil && function.end.braced {
			needing = append(needing, fmt.Sprintf(needEnd, function.end.line, f.path))
		}
	}
	return needing
}

func (f *evaluatedFile) finish(typed *answered) FileResult {
	functions := make([]FunctionResult, len(f.functions))
	for index := range f.functions {
		functions[index] = f.functions[index].finish(typed)
	}
	return FileResult{Path: f.path, Functions: functions}
}

func sortedLines(lines map[cfg.Line]report.HitSet) []cfg.Line {
	sorted := make([]cfg.Line, 0, len(lines))
	for line := range lines {
		sorted = append(sorted, line)
	}
	slices.SortFunc(sorted, cfg.CompareLines)
	return sorted
}

type fileContext struct {
	tests      report.TestTable
	coverage   report.FileCoverage
	lines      []cfg.Line
	source     *syntax.SourceFile
	functions  []syntax.FunctionSource
	path       report.SourcePath
	conditions *paths.File
}

func (c *fileContext) evaluate(index int) (evaluated, error) {
	functionSource := &c.functions[index]
	span := functionSource.Span()
	first, last := span.Start.Line.Get(), span.End.Line.Get()
	coverage, inReport := c.coverage.Functions[functionSource.Key()]
	coverage, matching, err := source.NameOutcomes(functionSource, coverage)
	if err != nil {
		return evaluated{}, err
	}
	f := &function{
		tests:    c.tests,
		source:   functionSource,
		matched:  matched{source: functionSource, matching: matching},
		outcomes: coverage.Outcomes.Items(),
		loops:    coverage.Loops.Items(),
		first:    first,
		last:     last,
	}
	result := FunctionResult{Key: functionSource.Key(), Span: span, InReport: inReport}
	start, _ := slices.BinarySearchFunc(c.lines, first, func(line cfg.Line, target uint32) int { return cmp.Compare(line.Get(), target) })
	for _, line := range c.lines[start:] {
		if line.Get() > last {
			break
		}
		if owner, owned := OwnerOfLine(c.functions, line.Get()); !owned || owner != index {
			continue
		}
		hits := c.coverage.Lines[line]
		if hits.IsEmpty() {
			result.UncoveredLines = append(result.UncoveredLines, line)
		}
		result.Lines = append(result.Lines, LineTests{Line: line, Tests: testNames(c.tests, hits), Outside: bucketLabels(c.tests, hits)})
	}
	closing, hasClosing := functionSource.ClosingMarker()
	lastLine, _ := cfg.NewLine(last)
	var end *endCandidate
	if count := len(result.UncoveredLines); count > 0 && result.UncoveredLines[count-1] == lastLine {
		end = &endCandidate{line: lastLine}
		end.brace, end.braced = functionSource.ClosingBrace()
		if hasClosing {
			end.marked = &marked{line: lastLine, reason: closing}
		}
	}
	for _, stray := range c.source.StrayMarkers() {
		if owner, owned := OwnerOfLine(c.functions, stray.Line.Get()); owned && owner == index {
			result.StrayMarkers = append(result.StrayMarkers, strayFinding(stray))
		}
	}
	var measuredFunction measured
	if inReport {
		measuredFunction = f.measure()
		result.OutcomesOutsideTests = f.outcomesOutsideTests()
		result.LoopsOutsideTests = f.loopsOutsideTests()
	}
	result.StrayMarkers = append(result.StrayMarkers, measuredFunction.staleMarkers...)
	if hits, ran := c.coverage.Lines[lastLine]; hasClosing && ran && !hits.IsEmpty() {
		result.StrayMarkers = append(result.StrayMarkers, staleFinding(lastLine, fmt.Sprintf(lineRan, lastLine), subjectLabels(c.tests, hits)))
	}
	result.UnseenOutcomes = measuredFunction.unseenOutcomes
	result.ImpossibleOutcomes = measuredFunction.impossibleOutcomes
	result.LoopsNeverZero = measuredFunction.loopsNeverZero
	result.LoopsNonEmpty = measuredFunction.loopsNonEmpty
	result.LoopsNeverTwice = measuredFunction.loopsNeverTwice
	planned, err := c.planPaths(result, functionSource, coverage)
	if err != nil {
		return evaluated{}, err
	}
	return evaluated{result: result, outcomes: measuredFunction.outcomes, analysed: measuredFunction.analysed, paths: planned, end: end}, nil
}

func evaluateFile(input Input, path report.SourcePath, file report.FileCoverage, changed []changes.File) (result evaluatedFile, err error) {
	header := input.Header
	parsed, src, err := source.Load(header.Paths, path, file)
	if err != nil {
		return evaluatedFile{}, failure.NewFailed(err.Error())
	}
	c := &fileContext{tests: header.Tests, coverage: file, lines: sortedLines(file.Lines), source: parsed, functions: parsed.Functions(), path: path}
	if input.Paths != nil {
		if c.conditions, err = paths.Read(path.String(), src); err != nil {
			return evaluatedFile{}, failure.NewFailed(err.Error())
		}
		defer func() { err = errors.Join(err, c.conditions.Close()) }()
	}
	selected := ChangedFunctions(c.functions, changed)
	functions := make([]evaluated, len(selected))
	for position, index := range selected {
		if functions[position], err = c.evaluate(index); err != nil {
			return evaluatedFile{}, err
		}
	}
	return evaluatedFile{path: path, functions: functions}, nil
}

func joinBase(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(base, path)
}

func Resolve(paths report.PathBase, base, changed string) (report.SourcePath, bool) {
	absolute := joinBase(base, changed)
	relative := absolute
	if root, isRelative := paths.Root(); isRelative {
		inside, found := strings.CutPrefix(absolute, strings.TrimSuffix(root.DiskPath(), pathSeparator)+pathSeparator)
		if !found {
			return report.SourcePath{}, false
		}
		relative = inside
	}
	path, err := report.SourcePathFromBytes(relative)
	return path, err == nil
}

func Canonical(path string) (string, bool, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", false, err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	return resolved, err == nil, err
}

func realpath(base string) filter.Realpath {
	return func(entry string) (string, error) {
		resolved, found, err := Canonical(joinBase(base, entry))
		if err == nil && !found {
			return "", &fs.PathError{Op: resolveVerb, Path: entry, Err: fs.ErrNotExist}
		}
		return resolved, err
	}
}

func Selection(settings report.Settings, base string) (filter.Selection, *failure.Failure) {
	selected, err := filter.SelectionFromEntries(settings.CollectPaths.Items(), settings.ExcludePaths.Items()).Resolve(realpath(base), filter.HostCase())
	if err != nil {
		return filter.Selection{}, failure.NewFailed(fmt.Sprintf(errSelection, base, err))
	}
	return selected, nil
}

func Unmeasurable(settings report.Settings, selected filter.Selection, disk string) (string, bool) {
	if reason, skipped := selected.Decide(filter.ResolvedFile(disk), filter.Unmatched); skipped {
		return reason.String(), true
	}
	if settings.ExcludePattern != nil {
		return patternUnproven, true
	}
	return "", false
}

func changedParts(changed []changes.File) *ChangedParts {
	lines, removed := map[uint32]bool{}, map[uint32]bool{}
	for _, change := range changed {
		if change.Whole {
			return nil
		}
		for _, r := range change.Ranges {
			for line := uint64(r.First); line <= uint64(r.Last); line++ {
				lines[uint32(line)] = true
			}
		}
		for _, deletion := range change.Deletions {
			removed[deletion.Before] = true
		}
	}
	return &ChangedParts{Lines: sortedOffsets(lines), RemovedBefore: sortedOffsets(removed)}
}

type target struct {
	path    report.SourcePath
	changed []changes.File
}

type candidate struct {
	target
	disk string
}

func splitUnloaded(header report.Header, base string, missing []target) ([]UnloadedFile, []Unmeasured, *failure.Failure) {
	var unmeasured []Unmeasured
	var candidates []candidate
	for _, t := range missing {
		if !scripts.IsPHP(t.path.String()) {
			unmeasured = append(unmeasured, Unmeasured{Path: t.path.String(), Reason: NotPHP})
			continue
		}
		disk := header.Paths.DiskPath(t.path)
		resolved, found, err := Canonical(disk)
		if err != nil {
			return nil, nil, failure.IO(resolveVerb, disk, err)
		}
		if !found {
			unmeasured = append(unmeasured, Unmeasured{Path: t.path.String(), Reason: missingFile})
			continue
		}
		candidates = append(candidates, candidate{target: t, disk: resolved})
	}
	if len(candidates) == 0 {
		return nil, unmeasured, nil
	}
	selected, failed := Selection(header.Settings, base)
	if failed != nil {
		return nil, nil, failed
	}
	var unloaded []UnloadedFile
	for _, c := range candidates {
		if reason, unmeasurable := Unmeasurable(header.Settings, selected, c.disk); unmeasurable {
			unmeasured = append(unmeasured, Unmeasured{Path: c.path.String(), Reason: reason})
			continue
		}
		unloaded = append(unloaded, UnloadedFile{Path: c.path, Parts: changedParts(c.changed)})
	}
	return unloaded, unmeasured, nil
}

func targetsOf(input Input) ([]target, []Unmeasured) {
	byPath := map[report.SourcePath][]changes.File{}
	var outside []Unmeasured
	for _, change := range input.Changes {
		path, inside := Resolve(input.Header.Paths, input.Base, change.Path)
		if !inside {
			outside = append(outside, Unmeasured{Path: change.Path, Reason: OutsideRoot})
			continue
		}
		byPath[path] = append(byPath[path], change)
	}
	targets := make([]target, 0, len(byPath))
	for path, changed := range byPath {
		targets = append(targets, target{path: path, changed: changed})
	}
	slices.SortFunc(targets, func(a, b target) int { return report.CompareSourcePaths(a.path, b.path) })
	return targets, outside
}

func typedFiles(files []evaluatedFile, prover Prover) (map[report.SourcePath]*answered, *failure.Failure) {
	var wanted []Wanted
	for index := range files {
		if sites := files[index].sites(); !sites.empty() {
			wanted = append(wanted, Wanted{Path: files[index].path, Sites: sites.sites()})
		}
	}
	typed := map[report.SourcePath]*answered{}
	if len(wanted) == 0 {
		return typed, nil
	}
	proven, err := prover.Prove(wanted)
	if err != nil {
		var needing []string
		for index := range files {
			needing = append(needing, files[index].needingTypes()...)
		}
		if len(needing) == 0 {
			return nil, failure.NewFailed(err.Error())
		}
		more := ""
		if len(needing) > 1 {
			more = fmt.Sprintf(neededMore, len(needing)-1)
		}
		return nil, failure.NewFailed(fmt.Sprintf(errNeeded, err, needing[0], more))
	}
	for path, outcomes := range proven {
		typed[path] = answer(outcomes)
	}
	return typed, nil
}

func Evaluate(input Input, prover Prover) (Result, *failure.Failure) {
	targets, outside := targetsOf(input)
	byPath := make(map[report.SourcePath][]changes.File, len(targets))
	for _, t := range targets {
		byPath[t.path] = t.changed
	}
	var files []evaluatedFile
	err := stream.Entries(input.Report, input.Header,
		func(path report.SourcePath) bool { _, wanted := byPath[path]; return wanted },
		func(_ int, path report.SourcePath, file report.FileCoverage) (evaluatedFile, error) {
			return evaluateFile(input, path, file, byPath[path])
		},
		func(file evaluatedFile) error {
			files = append(files, file)
			return nil
		})
	if err != nil {
		return Result{}, failure.Of(err)
	}
	typed, failed := typedFiles(files, prover)
	if failed != nil {
		return Result{}, failed
	}
	result := Result{Files: make([]FileResult, len(files))}
	measuredPaths := make(map[report.SourcePath]bool, len(files))
	for index := range files {
		result.Files[index] = files[index].finish(typed[files[index].path])
		if input.Paths != nil {
			if failed := files[index].judgePaths(&result.Files[index], typed[files[index].path], *input.Paths); failed != nil {
				return Result{}, failed
			}
		}
		measuredPaths[files[index].path] = true
	}
	var missing []target
	for _, t := range targets {
		if !measuredPaths[t.path] {
			missing = append(missing, t)
		}
	}
	unloaded, unmeasured, failed := splitUnloaded(input.Header, input.Base, missing)
	if failed != nil {
		return Result{}, failed
	}
	result.Unloaded = unloaded
	result.Unmeasured = append(unmeasured, outside...)
	return result, nil
}
