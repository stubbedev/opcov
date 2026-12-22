package outcomes

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stubbedev/phpkit/analyzer"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
)

const (
	outcomesFixture = "../../crates/opcov-php/tests/fixtures/outcomes"
	projectFixture  = "../../crates/opcov-php/tests/fixtures/project"
	chunksFixture   = "../../crates/opcov-php/tests/fixtures/chunk_callbacks"
	ledgerFixture   = "../../crates/opcov-php/tests/fixtures/chunk_callbacks_custom"
	exportsDir      = "testdata/exports"
	exportsTarget   = "app/Exports"
	ledgerDir       = "testdata/ledger"
	ledgerTarget    = "app/Ledger"
	stubsFixture    = "../../crates/opcov-php/tests/fixtures/stubs"
	stubsDir        = "testdata/stubs"
	stubsTarget     = "app/Overlaid"
	iteratedDir     = "testdata/iterated"
	chunkCases      = "chunks.cases"
	loopsDir        = "testdata/loops"
	loopsTarget     = "app/Loops"
	documentedDir   = "testdata/documented"
	outcomesDir     = "testdata/outcomes"
	outcomesTarget  = "app"
	builderFile     = "Builder.php"
	missingPath     = "app/Missing.php"
	usersPath       = "app/Users.php"
	branchesCases   = "branches.cases"
	matchesCases    = "matches.cases"
	endsCases       = "ends.cases"
	iterationCases  = "iterations.cases"
	waitsCases      = "waits.cases"
	errPassesNow    = "%s passes now: take it off %s"
	declaration     = "function %s("
	matchKeyword    = "match ("
	closingBrace    = "\n    }"
	foreachKeyword  = "foreach ("
	foreachValue    = " as $%s)"
	forCounter      = "for ($%s = "
	foreachLoop     = "foreach"
	nonEmptyAnswer  = "non_empty"
	maybeEmpty      = "maybe_empty"
	maybeSkipped    = "maybe_skipped"
	undecided       = "-"
	yes             = "yes"
	errBuild        = "building the index of %s: %v"
	errProve        = "proving %s: %v"
	errNotIndexed   = "%s is not indexed"
	errFound        = "%q not found"
	errDecided      = "%s %s: decided %v, want %s"
	errAnswer       = "%s: %#v, want %s"
	errMissing      = "an unknown offset gave %v, want a MissingSiteError"
)

var testsByName = map[string]Test{
	"If": If, "Ternary": Ternary, "ShortTernary": ShortTernary, "And": And, "Or": Or, "Coalesce": Coalesce, "Nullsafe": Nullsafe,
}

type runtime func(*index.Index) []analyzer.Extender

type fixture struct {
	once    sync.Once
	root    string
	overlay string
	target  string
	runtime runtime
	prover  *Prover
	err     error
}

var (
	outcomesProject = &fixture{root: outcomesFixture, overlay: outcomesDir, target: outcomesTarget, runtime: withoutExtensions}
	loopsProject    = &fixture{root: projectFixture, overlay: loopsDir, target: loopsTarget, runtime: consumers.Runtime}
	chunksProjects  = map[string]*fixture{
		"exports":    {root: chunksFixture, overlay: exportsDir, target: exportsTarget, runtime: consumers.Runtime},
		"ledger":     {root: ledgerFixture, overlay: ledgerDir, target: ledgerTarget, runtime: consumers.Runtime},
		"stubs":      {root: stubsFixture, overlay: stubsDir, target: stubsTarget, runtime: consumers.Runtime},
		"documented": {root: stubsFixture, overlay: documentedDir, runtime: consumers.Runtime},
		"iterated":   {root: stubsFixture, overlay: iteratedDir, target: stubsTarget, runtime: consumers.Runtime},
	}
)

func withoutExtensions(*index.Index) []analyzer.Extender { return nil }

func (f *fixture) open(tb testing.TB) *Prover {
	tb.Helper()
	f.once.Do(func() { f.prover, f.err = f.build() })
	if f.err != nil {
		tb.Fatalf(errBuild, f.root, f.err)
	}
	return f.prover
}

func (f *fixture) build() (*Prover, error) {
	overlay := map[string]index.Overlaid{}
	files := os.DirFS(f.overlay)
	err := fs.WalkDir(files, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		contents, err := fs.ReadFile(files, path)
		overlay[filepath.Join(f.target, path)] = index.Contents(contents)
		return err
	})
	if err != nil {
		return nil, err
	}
	project, err := index.Open(f.root)
	if err != nil {
		return nil, err
	}
	if project, err = project.Overlaid(overlay); err != nil {
		return nil, err
	}
	x, err := index.Build(project)
	if err != nil {
		return nil, err
	}
	return New(x, f.runtime(x)), nil
}

func (f *fixture) source(tb testing.TB, path string) string {
	tb.Helper()
	overlaid, err := filepath.Rel(f.target, path)
	if err != nil {
		tb.Fatal(err)
	}
	contents, err := os.ReadFile(filepath.Join(f.overlay, overlaid))
	if errors.Is(err, os.ErrNotExist) {
		contents, err = os.ReadFile(filepath.Join(f.root, path))
	}
	if err != nil {
		tb.Fatal(err)
	}
	return string(contents)
}

func find(tb testing.TB, source string, from uint32, needle string) uint32 {
	tb.Helper()
	at := strings.Index(source[from:], needle)
	if at < 0 {
		tb.Fatalf(errFound, needle)
	}
	return from + uint32(at)
}

func declared(tb testing.TB, source, function string) uint32 {
	tb.Helper()
	return find(tb, source, 0, fmt.Sprintf(declaration, function))
}

func waits(tb testing.TB) map[string]string {
	tb.Helper()
	found := map[string]string{}
	for _, c := range casefile.Fixed(tb, waitsCases, 2) {
		found[c[0]] = c[1]
	}
	return found
}

func expect(t *testing.T, waiting map[string]string, name string, passed bool, report func()) {
	t.Helper()
	reason, waits := waiting[name]
	switch {
	case waits && passed:
		t.Errorf(errPassesNow, name, waitsCases)
	case waits:
		t.Skip(reason)
	case !passed:
		report()
	}
}

func prove(tb testing.TB, p *Prover, path string, sites Sites) Outcomes {
	tb.Helper()
	found, indexed, err := p.Outcomes(path, sites)
	if err != nil {
		tb.Fatalf(errProve, path, err)
	}
	if !indexed {
		tb.Fatalf(errNotIndexed, path)
	}
	return found
}

func TestAConditionIsDecidedOnlyWhenItsTypeAndItsTrustProveIt(t *testing.T) {
	p := outcomesProject.open(t)
	waiting := waits(t)
	for _, c := range casefile.Fixed(t, branchesCases, 6) {
		path, function, context, operator, test, want := c[0], c[1], c[2], c[3], testsByName[c[4]], c[5]
		t.Run(path+":"+function+":"+operator, func(t *testing.T) {
			source := outcomesProject.source(t, path)
			start := find(t, source, find(t, source, declared(t, source, function), context), operator)
			branch := Branch{Start: start, End: start + uint32(len(operator)), Test: test}
			found := prove(t, p, path, Sites{Branches: []Branch{branch}})
			got := undecided
			if len(found.Branches) == 1 {
				got = found.Branches[0].Always.String()
			}
			expect(t, waiting, function, got == want, func() { t.Errorf(errDecided, function, operator, found.Branches, want) })
		})
	}
}

func TestAMatchIsExhaustiveOnlyWhenItsArmsCoverItsSubjectsType(t *testing.T) {
	p := outcomesProject.open(t)
	for _, c := range casefile.Fixed(t, matchesCases, 3) {
		path, function, want := c[0], c[1], c[2]
		t.Run(path+":"+function, func(t *testing.T) {
			source := outcomesProject.source(t, path)
			at := find(t, source, declared(t, source, function), matchKeyword)
			found := prove(t, p, path, Sites{Matches: []uint32{at}})
			if got := len(found.Matches) == 1; got != (want == yes) {
				t.Errorf(errDecided, path, function, found.Matches, want)
			}
		})
	}
}

func TestABodyEndingInANeverCallCannotReachItsClosingBrace(t *testing.T) {
	p := outcomesProject.open(t)
	for _, c := range casefile.Fixed(t, endsCases, 3) {
		path, function, want := c[0], c[1], c[2]
		t.Run(path+":"+function, func(t *testing.T) {
			source := outcomesProject.source(t, path)
			at := find(t, source, declared(t, source, function), closingBrace) + uint32(len(closingBrace))
			found := prove(t, p, path, Sites{Ends: []uint32{at}})
			if got := len(found.Ends) == 1; got != (want == yes) {
				t.Errorf(errDecided, path, function, found.Ends, want)
			}
		})
	}
}

func answer(iteration Iteration) string {
	switch found := iteration.(type) {
	case NonEmpty:
		return nonEmptyAnswer
	case MaybeEmpty:
		return maybeEmpty
	case Entered:
		return found.First.String()
	}
	return maybeSkipped
}

func loopAt(tb testing.TB, source, kind, target string) uint32 {
	tb.Helper()
	if kind != foreachLoop {
		return find(tb, source, 0, fmt.Sprintf(forCounter, target))
	}
	end := find(tb, source, 0, fmt.Sprintf(foreachValue, target))
	return uint32(strings.LastIndex(source[:end], foreachKeyword))
}

func TestALoopIsEnteredOnlyWhenItsSubjectOrFirstCheckProvesIt(t *testing.T) {
	p := loopsProject.open(t)
	waiting := waits(t)
	path := filepath.Join(loopsTarget, builderFile)
	source := loopsProject.source(t, path)
	for _, c := range casefile.Fixed(t, iterationCases, 3) {
		kind, target, want := c[0], c[1], c[2]
		t.Run(target, func(t *testing.T) {
			found := prove(t, p, path, Sites{Loops: []uint32{loopAt(t, source, kind, target)}})
			got := found.Loops[0].Iteration
			expect(t, waiting, target, answer(got) == want, func() { t.Errorf(errAnswer, target, got, want) })
		})
	}
}

func TestALoopThatMayBeEmptyNamesNoNonEmptyType(t *testing.T) {
	p := loopsProject.open(t)
	path := filepath.Join(loopsTarget, builderFile)
	source := loopsProject.source(t, path)
	for target, want := range map[string]string{
		"splitLookup":      "list<non-empty-string>",
		"explodedByLookup": "list<lowercase-string>",
		"offsetByLookup":   "list<2>",
		"besidesKey":       "array<'b', 1>",
		"character":        "string",
		"nulled":           "non-empty-list<int>|null",
	} {
		t.Run(target, func(t *testing.T) {
			got := prove(t, p, path, Sites{Loops: []uint32{loopAt(t, source, foreachLoop, target)}}).Loops[0].Iteration
			if found, isEmpty := got.(MaybeEmpty); !isEmpty || found.Type != want {
				t.Errorf(errAnswer, target, got, want)
			}
		})
	}
}

func TestALoopOverTheRowsABuilderChunksIsEnteredOnlyWhileNothingChangesThem(t *testing.T) {
	for _, c := range casefile.Fixed(t, chunkCases, 4) {
		project, path, target, want := chunksProjects[c[0]], c[1], c[2], c[3]
		t.Run(path+":"+target, func(t *testing.T) {
			p := project.open(t)
			source := project.source(t, path)
			got := prove(t, p, path, Sites{Loops: []uint32{loopAt(t, source, foreachLoop, target)}}).Loops[0].Iteration
			if answer(got) != want {
				t.Errorf(errAnswer, target, got, want)
			}
		})
	}
}

func TestAnUnindexedFileIsNotTypedAndAnUnknownSiteIsAnError(t *testing.T) {
	p := outcomesProject.open(t)
	if _, indexed, err := p.Outcomes(missingPath, Sites{}); indexed || err != nil {
		t.Fatalf(errNotIndexed, missingPath)
	}
	_, _, err := p.Outcomes(usersPath, Sites{Matches: []uint32{0}})
	if _, missing := errors.AsType[*MissingSiteError](err); !missing {
		t.Fatalf(errMissing, err)
	}
}
