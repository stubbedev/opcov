package impact

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/filter"
	"github.com/stubbedev/opcov/internal/gate"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/source"
	"github.com/stubbedev/opcov/internal/stream"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	staleShown       = 10
	testSeparator    = "::"
	pathSeparator    = string(filepath.Separator)
	readVerb         = "read"
	errRebuild       = "cannot rebuild the base version of %s from the diff: %v"
	errStaleBase     = "%s: the diff's base has sha256 %s, the baseline records %s"
	errStaleFile     = "%s: the file has sha256 %s, the baseline records %s, and the diff does not change it"
	errStaleMissing  = "%s: the file does not exist, and the diff does not delete it"
	errStale         = "the baseline %s was not built from the diff's base; diff against the commit the baseline was built from:\n  %s"
	errStaleMore     = "\n  and %d more"
	errNoEffect      = "no effect was decided for the change of %s"
	staleSeparator   = "\n  "
	renamedSeparator = " -> "
)

type Scope uint8

const (
	Functions Scope = iota
	Files
)

type Input struct {
	Report string
	Header report.Header
	Patch  changes.Patch
	Base   string
	Ignore []string
	Scope  Scope
}

func TestClass(name string) (string, bool) {
	class, _, found := strings.Cut(name, testSeparator)
	return strings.ToLower(class), found
}

type version struct {
	file    *syntax.SourceFile
	outline syntax.Outline
}

func parseVersion(path report.SourcePath, content []byte) (version, *failure.Failure) {
	key, err := source.KeyFile(path)
	if err != nil {
		return version{}, failure.NewFailed(err.Error())
	}
	file, outline, err := syntax.ParseOutlined(key, string(content))
	if err != nil {
		return version{}, failure.NewFailed(err.Error())
	}
	return version{file: file, outline: outline}, nil
}

func namedClass(key cfg.FunctionKey) (string, bool) {
	var class cfg.ClassRef
	switch k := key.(type) {
	case cfg.MethodKey:
		class = k.Class
	case cfg.PropertyHookKey:
		class = k.Class
	default:
		return "", false
	}
	named, ok := class.(cfg.NamedClass)
	return named.Name.String(), ok
}

func (v version) classes() []string {
	var classes []string
	for _, function := range v.file.Functions() {
		if class, ok := namedClass(function.Key()); ok {
			classes = append(classes, class)
		}
	}
	slices.Sort(classes)
	return slices.Compact(classes)
}

func (v version) onlyMethods() bool {
	for _, function := range v.file.Functions() {
		if _, named := function.Key().(cfg.NamedFunctionKey); named {
			return false
		}
	}
	return true
}

type measured struct {
	index   int
	old     report.SourcePath
	patch   changes.FilePatch
	baseSha report.Sha256
	base    version
	current *version
}

type plan struct {
	measured map[report.SourcePath]*measured
	touched  map[report.SourcePath]int
	scope    Scope
}

func ignored(ignore []string, base, path string) bool {
	normal := joined(base, path)
	return slices.ContainsFunc(ignore, func(prefix string) bool {
		return normal == prefix || strings.HasPrefix(normal, strings.TrimSuffix(prefix, pathSeparator)+pathSeparator)
	})
}

func joined(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(base, path)
}

type context struct {
	header      report.Header
	base        string
	testClasses map[string]bool
	selection   *filter.Selection
}

func (c *context) isTestFile(versions []version) bool {
	var classes []string
	for _, v := range versions {
		if !v.onlyMethods() {
			return false
		}
		classes = append(classes, v.classes()...)
	}
	return len(classes) > 0 && !slices.ContainsFunc(classes, func(class string) bool { return !c.testClasses[strings.ToLower(class)] })
}

func (c *context) resolve(name string) (*report.SourcePath, bool) {
	if name == "" {
		return nil, true
	}
	path, inside := gate.Resolve(c.header.Paths, c.base, name)
	return &path, inside
}

func classesOf(v *version) []string {
	if v == nil {
		return []string{}
	}
	return v.classes()
}

func (c *context) plan(change changes.FilePatch, index int) (Effect, *measured, *failure.Failure) {
	if change.Binary {
		return Unbounded{Reason: Binary{}}, nil, nil
	}
	for _, name := range []string{change.Old, change.New} {
		if name != "" && !gate.IsPHP(name) {
			return Unbounded{Reason: NotPHP{}}, nil, nil
		}
	}
	old, oldInside := c.resolve(change.Old)
	current, newInside := c.resolve(change.New)
	if !oldInside || !newInside {
		return Unbounded{Reason: OutsideRoot{}}, nil, nil
	}
	var currentBytes []byte
	var currentVersion *version
	if current != nil {
		disk := c.header.Paths.DiskPath(*current)
		content, err := os.ReadFile(disk) //nolint:gosec
		if err != nil {
			return nil, nil, failure.IO(readVerb, disk, err)
		}
		parsed, failed := parseVersion(*current, content)
		if failed != nil {
			return nil, nil, failed
		}
		currentBytes, currentVersion = content, &parsed
	}
	if old == nil {
		return NewFile{Classes: classesOf(currentVersion)}, nil, nil
	}
	baseBytes, err := changes.Original(currentBytes, change.Hunks)
	if err != nil {
		return nil, nil, failure.NewFailed(fmt.Sprintf(errRebuild, old, err))
	}
	baseVersion, failed := parseVersion(*old, baseBytes)
	if failed != nil {
		return nil, nil, failed
	}
	versions := []version{baseVersion}
	if currentVersion != nil {
		versions = append(versions, *currentVersion)
	}
	if c.isTestFile(versions) {
		return TestClasses{Classes: classesOf(currentVersion)}, nil, nil
	}
	return nil, &measured{index: index, old: *old, patch: change, baseSha: report.Digest(baseBytes), base: baseVersion, current: currentVersion}, nil
}

func (c *context) unloaded(path report.SourcePath) (Effect, *failure.Failure) {
	if c.selection == nil {
		selected, failed := gate.Selection(c.header.Settings, c.base)
		if failed != nil {
			return nil, failed
		}
		c.selection = &selected
	}
	if reason, unmeasurable := gate.Unmeasurable(c.header.Settings, *c.selection, c.header.Paths.DiskPath(path)); unmeasurable {
		return Unbounded{Reason: Unmeasured{Reason: reason}}, nil
	}
	return NeverLoaded{}, nil
}

func fileTests(file report.FileCoverage) map[report.TestIndex]bool {
	tests := map[report.TestIndex]bool{}
	for hits := range file.HitSets() {
		for _, index := range hits.Indexes() {
			tests[index] = true
		}
	}
	return tests
}

func measuredEffect(header report.Header, m *measured, file report.FileCoverage) Effect {
	if m.current == nil || m.patch.Old != m.patch.New {
		reached := reachedBy(header.Tests, fileTests(file))
		if outside, found := unattributableAmong(reached.outside); found {
			return Unbounded{Reason: Outside{Outside: outside}}
		}
		return WholeFile(reached)
	}
	if divergence, diverges := m.base.outline.DivergesFrom(m.current.outline); diverges {
		line, known := divergence.There()
		if !known {
			line, known = divergence.Here()
		}
		return Unbounded{Reason: Declarations{Line: line, Known: known}}
	}
	impacts := functionImpacts(header, file, m.base.file, changes.BaseChange(m.patch.Old, m.patch.Hunks))
	for _, function := range impacts {
		if outside, found := unattributableAmong(function.Outside); found {
			return Unbounded{Reason: Outside{Outside: outside, Function: function.Key, Named: true}}
		}
	}
	return FunctionsChanged{Functions: impacts}
}

type checked struct {
	path      report.SourcePath
	index     int
	changed   bool
	effect    Effect
	fileTests *reached
	stale     string
}

func checkEntry(header report.Header, p *plan, path report.SourcePath, file report.FileCoverage) (checked, error) {
	var whole *reached
	if p.scope == Files {
		r := reachedBy(header.Tests, fileTests(file))
		whole = &r
	}
	if m, found := p.measured[path]; found {
		if m.baseSha != file.Sha256 {
			return checked{path: path, stale: fmt.Sprintf(errStaleBase, path, m.baseSha, file.Sha256)}, nil
		}
		return checked{path: path, index: m.index, changed: true, effect: measuredEffect(header, m, file), fileTests: whole}, nil
	}
	if index, found := p.touched[path]; found {
		return checked{path: path, index: index, changed: true, fileTests: whole}, nil
	}
	disk := header.Paths.DiskPath(path)
	content, err := os.ReadFile(disk) //nolint:gosec
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return checked{path: path, stale: fmt.Sprintf(errStaleMissing, path)}, nil
	case err != nil:
		return checked{}, failure.IO(readVerb, disk, err)
	}
	if found := report.Digest(content); found != file.Sha256 {
		return checked{path: path, stale: fmt.Sprintf(errStaleFile, path, found, file.Sha256)}, nil
	}
	return checked{path: path}, nil
}

func StaleFailure(reportPath string, stale []string) *failure.Failure {
	shown := stale[:min(len(stale), staleShown)]
	message := fmt.Sprintf(errStale, reportPath, strings.Join(shown, staleSeparator))
	if more := len(stale) - len(shown); more > 0 {
		message += fmt.Sprintf(errStaleMore, more)
	}
	return failure.NewFailed(message)
}

func asFailure(err error) *failure.Failure {
	if failed, isFailure := errors.AsType[*failure.Failure](err); isFailure {
		return failed
	}
	return failure.NewFailed(err.Error())
}

func Evaluate(input Input) (Result, *failure.Failure) {
	ignore := make([]string, len(input.Ignore))
	for i, path := range input.Ignore {
		ignore[i] = joined(input.Base, path)
	}
	c := &context{header: input.Header, base: input.Base, testClasses: map[string]bool{}}
	for _, test := range input.Header.Tests.Tests() {
		if class, named := TestClass(test); named {
			c.testClasses[class] = true
		}
	}
	p := &plan{measured: map[report.SourcePath]*measured{}, touched: map[report.SourcePath]int{}, scope: input.Scope}
	effects := make([]Effect, len(input.Patch))
	for index, file := range input.Patch {
		names := slices.DeleteFunc([]string{file.Old, file.New}, func(name string) bool { return name == "" })
		for _, name := range names {
			if path, inside := gate.Resolve(input.Header.Paths, input.Base, name); inside {
				if _, seen := p.touched[path]; !seen {
					p.touched[path] = index
				}
			}
		}
		if slices.ContainsFunc(names, func(name string) bool { return ignored(ignore, input.Base, name) }) {
			effects[index] = Ignored{}
			continue
		}
		effect, m, failed := c.plan(file, index)
		if failed != nil {
			return Result{}, failed
		}
		if m != nil {
			p.measured[m.old] = m
			continue
		}
		effects[index] = effect
	}
	var stale []string
	found := map[report.SourcePath]bool{}
	whole := make([]*reached, len(input.Patch))
	err := stream.Entries(input.Report, input.Header, stream.SourceFiles,
		func(_ int, path report.SourcePath, file report.FileCoverage) (checked, error) {
			return checkEntry(input.Header, p, path, file)
		},
		func(entry checked) error {
			switch {
			case entry.stale != "":
				stale = append(stale, entry.stale)
			case entry.changed:
				if entry.effect != nil {
					found[entry.path] = true
					effects[entry.index] = entry.effect
				}
				if entry.fileTests != nil {
					if whole[entry.index] == nil {
						whole[entry.index] = &reached{}
					}
					whole[entry.index].tests = append(whole[entry.index].tests, entry.fileTests.tests...)
					whole[entry.index].outside = append(whole[entry.index].outside, entry.fileTests.outside...)
				}
			}
			return nil
		})
	if err != nil {
		return Result{}, asFailure(err)
	}
	if len(stale) > 0 {
		return Result{}, StaleFailure(input.Report, stale)
	}
	for _, path := range slices.SortedFunc(maps.Keys(p.measured), report.CompareSourcePaths) {
		if found[path] {
			continue
		}
		effect, failed := c.unloaded(path)
		if failed != nil {
			return Result{}, failed
		}
		effects[p.measured[path].index] = effect
	}
	return aggregate(input.Patch, effects, whole)
}
