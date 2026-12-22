package impact

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/gate"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/strictjson"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	effectFunctions   = "functions"
	effectWholeFile   = "whole_file"
	effectTestClasses = "test_classes"
	effectNewFile     = "new_file"
	effectNeverLoaded = "never_loaded"
	effectIgnored     = "ignored"
	effectUnbounded   = "unbounded"

	whenBootstrap    = "while the test runner bootstrapped, so every test may depend on it"
	whenBetweenTests = "between tests, outside every test and bucket, so the test it depends on is unknown"
	ranFunction      = "%s ran %s"
	ranFile          = "the file ran %s"
	declarationsAt   = "line %s changes declarations outside function bodies, whose readers coverage cannot tell"
	declarations     = "declarations outside function bodies changed, whose readers coverage cannot tell"
	binaryFile       = "a binary file"
	unmeasuredFile   = "neither a test class nor measured code (%s), so the tests that reach it are unknown"
)

type Coverage struct {
	Covered int
	Total   int
}

func coverageOf(hits []report.HitSet) Coverage {
	covered := 0
	for _, h := range hits {
		if !h.IsEmpty() {
			covered++
		}
	}
	return Coverage{Covered: covered, Total: len(hits)}
}

type FunctionImpact struct {
	Key      string
	First    cfg.Line
	Last     cfg.Line
	Lines    Coverage
	Outcomes Coverage
	Tests    []string
	Outside  []report.Bucket
}

type reached struct {
	tests   []string
	outside []report.Bucket
}

func reachedBy(tests report.TestTable, indexes map[report.TestIndex]bool) reached {
	var r reached
	for _, index := range slices.Sorted(maps.Keys(indexes)) {
		subject, found := tests.Subject(index)
		if !found {
			continue
		}
		if bucket, isBucket := subject.(report.Bucket); isBucket {
			r.outside = append(r.outside, bucket)
			continue
		}
		r.tests = append(r.tests, subject.String())
	}
	return r
}

func bucketClasses(buckets []report.Bucket) []string {
	var classes []string
	for _, bucket := range buckets {
		if class, named := bucket.Class(); named {
			classes = append(classes, class)
		}
	}
	return classes
}

type unattributable uint8

const (
	bootstrapped unattributable = iota
	betweenTests
)

func (u unattributable) when() string {
	if u == bootstrapped {
		return whenBootstrap
	}
	return whenBetweenTests
}

func unattributableAmong(outside []report.Bucket) (unattributable, bool) {
	for _, bucket := range outside {
		switch bucket.Kind() {
		case report.BucketBootstrap:
			return bootstrapped, true
		case report.BucketBetweenTests:
			return betweenTests, true
		case report.BucketProviders, report.BucketClassSetup:
		}
	}
	return 0, false
}

type Reason interface {
	fmt.Stringer
	isReason()
}

type Outside struct {
	Outside  unattributable
	Function string
	Named    bool
}

type Declarations struct {
	Line  cfg.Line
	Known bool
}

type (
	Binary      struct{}
	NotPHP      struct{}
	OutsideRoot struct{}
	Unmeasured  struct{ Reason string }
)

func (o Outside) String() string {
	if o.Named {
		return fmt.Sprintf(ranFunction, o.Function, o.Outside.when())
	}
	return fmt.Sprintf(ranFile, o.Outside.when())
}

func (d Declarations) String() string {
	if d.Known {
		return fmt.Sprintf(declarationsAt, d.Line)
	}
	return declarations
}

func (Binary) String() string       { return binaryFile }
func (NotPHP) String() string       { return gate.NotPHP }
func (OutsideRoot) String() string  { return gate.OutsideRoot }
func (u Unmeasured) String() string { return fmt.Sprintf(unmeasuredFile, u.Reason) }
func (Outside) isReason()           {}
func (Declarations) isReason()      {}
func (Binary) isReason()            {}
func (NotPHP) isReason()            {}
func (OutsideRoot) isReason()       {}
func (Unmeasured) isReason()        {}

type selection struct {
	tests     map[string]bool
	classes   map[string]bool
	unbounded bool
}

type Effect interface {
	name() string
	encode(e *strictjson.Encoder)
	render(out *strings.Builder)
	choose(s *selection)
}

type FunctionsChanged struct{ Functions []FunctionImpact }

type WholeFile reached

type TestClasses struct{ Classes []string }

type NewFile struct{ Classes []string }

type NeverLoaded struct{}

type Ignored struct{}

type Unbounded struct{ Reason Reason }

func (FunctionsChanged) name() string { return effectFunctions }
func (WholeFile) name() string        { return effectWholeFile }
func (TestClasses) name() string      { return effectTestClasses }
func (NewFile) name() string          { return effectNewFile }
func (NeverLoaded) name() string      { return effectNeverLoaded }
func (Ignored) name() string          { return effectIgnored }
func (Unbounded) name() string        { return effectUnbounded }

func (f FunctionsChanged) choose(s *selection) {
	for _, function := range f.Functions {
		s.addTests(function.Tests)
		s.addClasses(bucketClasses(function.Outside))
	}
}

func (w WholeFile) choose(s *selection) {
	s.addTests(w.tests)
	s.addClasses(bucketClasses(w.outside))
}

func (t TestClasses) choose(s *selection) { s.addClasses(t.Classes) }
func (n NewFile) choose(s *selection)     { s.addClasses(n.Classes) }
func (NeverLoaded) choose(*selection)     {}
func (Ignored) choose(*selection)         {}
func (Unbounded) choose(s *selection)     { s.unbounded = true }

func (s *selection) addTests(tests []string) {
	for _, test := range tests {
		s.tests[test] = true
	}
}

func (s *selection) addClasses(classes []string) {
	for _, class := range classes {
		s.classes[class] = true
	}
}

type ChangeImpact struct {
	Old         string
	New         string
	Effect      Effect
	FileTests   []string
	WholeFiles  bool
	FileOutside []report.Bucket
}

func (c ChangeImpact) Path() string {
	switch {
	case c.Old != "" && c.New != "" && c.Old != c.New:
		return c.Old + renamedSeparator + c.New
	case c.New != "":
		return c.New
	}
	return c.Old
}

type Result struct {
	Bounded bool
	Tests   []string
	Classes []string
	Changes []ChangeImpact
	touched map[string]int
}

func (r *Result) Touches(path string) bool {
	_, touched := r.touched[path]
	return touched
}

func (r *Result) Verdict() failure.Verdict {
	if r.Bounded {
		return failure.Clean
	}
	return failure.Findings
}

func (r *Result) unboundedChanges() int {
	count := 0
	for _, change := range r.Changes {
		if _, unbounded := change.Effect.(Unbounded); unbounded {
			count++
		}
	}
	return count
}

func aggregate(patch changes.Patch, effects []Effect, whole []*reached, touched map[string]int) (Result, *failure.Failure) {
	s := &selection{tests: map[string]bool{}, classes: map[string]bool{}}
	result := Result{Changes: make([]ChangeImpact, 0, len(effects)), touched: touched}
	for index, file := range patch {
		effect := effects[index]
		if effect == nil {
			return Result{}, failure.NewFailed(fmt.Sprintf(errNoEffect, cmp.Or(file.New, file.Old)))
		}
		effect.choose(s)
		change := ChangeImpact{Old: file.Old, New: file.New, Effect: effect}
		if r := whole[index]; r != nil {
			s.addClasses(bucketClasses(r.outside))
			change.WholeFiles = true
			change.FileTests = sortedUnique(r.tests, strings.Compare)
			s.addTests(change.FileTests)
			change.FileOutside = sortedUnique(r.outside, func(a, b report.Bucket) int { return report.CompareSubjects(a, b) })
		}
		result.Changes = append(result.Changes, change)
	}
	lowered := map[string]bool{}
	for class := range s.classes {
		lowered[strings.ToLower(class)] = true
	}
	for test := range s.tests {
		if class, named := TestClass(test); named && lowered[class] {
			delete(s.tests, test)
		}
	}
	result.Bounded = !s.unbounded
	result.Tests = slices.Sorted(maps.Keys(s.tests))
	result.Classes = slices.Sorted(maps.Keys(s.classes))
	return result, nil
}

func sortedUnique[T any](items []T, compare func(a, b T) int) []T {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, compare)
	return slices.CompactFunc(sorted, func(a, b T) bool { return compare(a, b) == 0 })
}

func FunctionCoverage(tests report.TestTable, file report.FileCoverage, functions []syntax.FunctionSource, index int) FunctionImpact {
	function := &functions[index]
	span := function.Span()
	first, last := span.Start.Line, span.End.Line
	var owned []report.HitSet
	for _, line := range slices.SortedFunc(maps.Keys(file.Lines), cfg.CompareLines) {
		if line.Get() < first.Get() || line.Get() > last.Get() {
			continue
		}
		if owner, found := gate.OwnerOfLine(functions, line.Get()); found && owner == index {
			owned = append(owned, file.Lines[line])
		}
	}
	measuredFunction, inReport := file.Functions[function.Key()]
	var outcomes []report.HitSet
	if inReport {
		for _, outcome := range measuredFunction.Outcomes.Items() {
			if outcome.Probe().Kind.Get().CountsTowardVerdict() {
				outcomes = append(outcomes, outcome.Hits())
			}
		}
	}
	indexes := map[report.TestIndex]bool{}
	add := func(hits report.HitSet) {
		for _, i := range hits.Indexes() {
			indexes[i] = true
		}
	}
	for _, hits := range slices.Concat(owned, outcomes) {
		add(hits)
	}
	if inReport {
		for _, looped := range measuredFunction.Loops.Items() {
			add(looped.Second())
			if zero, measured := looped.Zero(); measured {
				add(zero)
			}
		}
	}
	r := reachedBy(tests, indexes)
	return FunctionImpact{
		Key: function.Key().String(), First: first, Last: last,
		Lines: coverageOf(owned), Outcomes: coverageOf(outcomes), Tests: r.tests, Outside: r.outside,
	}
}

func functionImpacts(header report.Header, file report.FileCoverage, base *syntax.SourceFile, change changes.File) []FunctionImpact {
	functions := base.Functions()
	var impacts []FunctionImpact
	for _, index := range gate.ChangedFunctions(functions, []changes.File{change}) {
		if _, main := functions[index].Key().(cfg.MainKey); main {
			continue
		}
		impacts = append(impacts, FunctionCoverage(header.Tests, file, functions, index))
	}
	return impacts
}
