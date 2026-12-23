package paths

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/source"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	testdata      = "../../tests/phpt/paths/fixtures"
	functionsFile = "functions.php"
	functionsJSON = "functions.json"
	manyListed    = 100
)

func read(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(testdata, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func fixture(t *testing.T) (*File, *syntax.SourceFile, report.FileCoverage) {
	t.Helper()
	content := read(t, functionsFile)
	file, err := Read(functionsFile, content)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	recorded, err := report.ReadReport(strings.NewReader(read(t, functionsJSON)))
	if err != nil {
		t.Fatal(err)
	}
	for path, coverage := range recorded.Files() {
		key, err := source.KeyFile(path)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := syntax.Parse(key, content)
		if err != nil {
			t.Fatal(err)
		}
		return file, parsed, coverage
	}
	t.Fatal("the report has no file")
	return nil, nil, report.FileCoverage{}
}

func planned(t *testing.T, name string) *Function {
	t.Helper()
	file, parsed, coverage := fixture(t)
	key, err := cfg.ParseFunctionKey(name)
	if err != nil {
		t.Fatal(err)
	}
	declared, err := parsed.Function(key)
	if err != nil {
		t.Fatal(err)
	}
	function, err := file.Function(declared, coverage.Functions[key])
	if err != nil {
		t.Fatal(err)
	}
	return function
}

func judged100(t *testing.T, name string, impossible Impossible) Coverage {
	t.Helper()
	coverage, err := planned(t, name).Judge(impossible, manyListed)
	if err != nil {
		t.Fatal(err)
	}
	return coverage
}

func kinds(path []report.OutcomeProbe) string {
	names := make([]string, len(path))
	for index, probe := range path {
		names[index] = probe.Kind.Get().String()
	}
	return strings.Join(names, " ")
}

func TestOnlyFeasiblePathsAreCountedAndEveryUntakenOneIsListed(t *testing.T) {
	for _, c := range []struct {
		function string
		taken    int64
		feasible string
		untaken  []string
	}{
		{"unionOfEdges", 2, "4", []string{"IfTrue IfFalse", "IfFalse IfTrue"}},
		{"sameCondition", 2, "2", nil},
		{"impliedByShortCircuit", 1, "3", []string{"Evaluate IfFalse IfTrue", "ShortCircuit IfFalse IfFalse"}},
		{"rewritten", 2, "2", nil},
		{"assignedAnew", 1, "4", []string{"IfTrue IfFalse", "IfFalse IfTrue", "IfFalse IfFalse"}},
		{"assignedInOneBranch", 2, "2", nil},
		{"assignedInEveryBranch", 2, "4", []string{"IfFalse IfTrue IfTrue CoalesceFallback", "IfFalse IfTrue IfFalse CoalesceValue"}},
		{"assignedACondition", 2, "2", nil},
		{"leftThroughFinally", 3, "8", []string{
			"IfTrue IfTrue Finally IfFalse", "IfTrue IfFalse Finally IfTrue", "IfFalse Finally IfFalse", "FinallyException IfTrue", "FinallyException IfFalse",
		}},
		{"matchesTrue", 4, "5", []string{"MatchArm(0) IfFalse"}},
		{"switchesOverLiterals", 4, "4", nil},
		{"switchesOnTrue", 2, "2", nil},
		{"numericStrings", 3, "3", nil},
		{"matchBesideASwitch", 2, "3", []string{"MatchNoArm"}},
		{"referenced", 2, "4", []string{"IfTrue IfTrue", "IfFalse IfFalse"}},
		{"literals", 3, "3", nil},
		{"repeatedLiteral", 2, "4", []string{"MatchArm(0) IfFalse", "MatchArm(1) IfTrue"}},
		{"foldedLiteral", 3, "6", []string{"MatchArm(0) IfTrue", "MatchArm(1) IfFalse", "MatchArm(2) IfTrue"}},
		{"extracts", 2, "4", []string{"IfTrue IfTrue", "IfFalse IfFalse"}},
		{"mutableObject", 1, "4", []string{"IfTrue IfFalse", "IfFalse IfTrue", "IfFalse IfFalse"}},
		{"truthyAndNull", 3, "3", nil},
		{"parameters", 2, "2", nil},
		{"instance", 2, "3", []string{"IfFalse IfTrue"}},
		{"repeatedCall", 1, "4", []string{"IfTrue IfTrue", "IfFalse IfTrue", "IfFalse IfFalse"}},
	} {
		t.Run(c.function, func(t *testing.T) {
			got := judged100(t, c.function, Impossible{})
			if got.Taken != c.taken || got.Feasible.String() != c.feasible || !got.Exact {
				t.Errorf("%d of %s feasible paths taken (exact %t), want %d of %s", got.Taken, got.Feasible, got.Exact, c.taken, c.feasible)
			}
			var untaken []string
			for _, path := range got.Untaken {
				untaken = append(untaken, kinds(path))
			}
			if strings.Join(untaken, "\n") != strings.Join(c.untaken, "\n") {
				t.Errorf("untaken %q, want %q", untaken, c.untaken)
			}
		})
	}
}

func TestALoopProvenNonEmptyHasNoPathThatSkipsIt(t *testing.T) {
	skipping := func(coverage Coverage) int {
		count := 0
		for _, path := range coverage.Untaken {
			if strings.HasPrefix(kinds(path), "LoopExit") {
				count++
			}
		}
		return count
	}
	if count := skipping(judged100(t, "writtenInALoop", Impossible{})); count != 2 {
		t.Errorf("%d untaken paths skip the loop, want 2", count)
	}
	proven := judged100(t, "writtenInALoop", Impossible{NonEmpty: map[report.LoopID]bool{0: true}})
	if count := skipping(proven); count != 0 {
		t.Errorf("%d untaken paths skip a loop that cannot run zero times", count)
	}
}

func TestAnImpossibleOutcomeRemovesItsPaths(t *testing.T) {
	coverage, err := planned(t, "impliedByShortCircuit").Judge(Impossible{Outcomes: map[report.OutcomeID]bool{1: true}}, manyListed)
	if err != nil {
		t.Fatal(err)
	}
	if got := coverage.Feasible.String(); got != "2" {
		t.Errorf("%s feasible paths, want 2", got)
	}
}

func TestATakenPathThatIsRuledOutIsAnError(t *testing.T) {
	_, err := planned(t, "unionOfEdges").Judge(Impossible{Outcomes: map[report.OutcomeID]bool{0: true}}, manyListed)
	if _, contradicted := errors.AsType[*ContradictionError](err); !contradicted {
		t.Errorf("got %v, want a contradiction", err)
	}
}

func TestTheListIsCutAtItsLimit(t *testing.T) {
	coverage, err := planned(t, "mutableObject").Judge(Impossible{}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(coverage.Untaken) != 2 || coverage.Feasible.String() != "4" {
		t.Errorf("%d listed of %s feasible paths, want 2 of 4", len(coverage.Untaken), coverage.Feasible)
	}
}
