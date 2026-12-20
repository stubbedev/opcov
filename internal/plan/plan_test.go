package plan_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/cfg/cfgtest"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/plan"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	errOutcomeIsNotPlanned  = "outcome %s is not planned"
	errOutcomeHasIdIds      = "%s: outcome %d has id %s, ids are dense"
	errOutcomeSitsBeforeIts = "%s: outcome %d sits before its predecessor"
	errOneFinallyBlockHas   = "one finally block has %d exception entries"
	errTheExceptionEntryIs  = "the exception entry is %#v, not a finally entry"
	errTheNormalEntryIs     = "the normal entry is no longer an edge outcome"
	errLoopsWant            = "%s: %d loops, want 1"
	errFirstLoopHasId       = "%s: first loop has id %s"
	errShapeWant            = "%s: shape %s, want %s"
	errOutcomeIsWant        = "%s: outcome %s is %s, want %s"
	errEntryJumpsWant       = "%s: %d entry jumps, want 1"
	errLoopsPlannedWant     = "%d loops planned, want %d"
	errLoopIsNotPre         = "loop %d is not a pre-test loop: %#v"
	errLoopTestBlockWant    = "loop %d: test block %s, want %s"
	errLoopEntriesWant      = "loop %d: entries %v, want [%s]"
	errLoopBackOutcomeIs    = "loop %d: back outcome is %s"
	errLoopExitOutcomeIs    = "loop %d: exit outcome is %s"
	errPlanRowsGotNwant     = "plan rows\n got %q\nwant %q"
)

const (
	testdata          = "testdata"
	outcomeOrderCases = "outcome_order.txt"
	loopShapeCases    = "loop_shapes.txt"
	framelessInput    = "frameless_coalesce.json"
	framelessCases    = "frameless_coalesce.txt"
	finallyFixture    = "try_catch_finally"
	planRowOutcome    = "outcome"
	planRowTwin       = "twin"
	planRowFallback   = "fallback"
	siteFormat        = "%s %d %d %s"
	spanFormat        = "%s %d %d"
	rowSeparator      = " "
	manyLoops         = 20_000
	blocksPerLoop     = 3
	manyLoopsKey      = "f"
	manyLoopsFile     = "/app/f.php"
	manyLoopsOpLine   = 3
	manyLoopsStart    = 2
	manyLoopsEnd      = 9
)

func planOf(t *testing.T, name string) plan.Plan {
	t.Helper()
	analysis := cfgtest.ExpectedAnalysis(t, name)
	return plan.Of(&analysis.Function)
}

func outcomeKind(t *testing.T, planned *plan.Plan, id report.OutcomeID) kind.EdgeKind {
	t.Helper()
	outcome, found := planned.Outcome(id)
	if !found {
		t.Fatalf(errOutcomeIsNotPlanned, id)
	}
	return outcome.Kind
}

func TestOutcomeIDsFollowSiteThenSuccessorOrder(t *testing.T) {
	for _, name := range casefile.Strings(t, outcomeOrderCases) {
		planned := planOf(t, name)
		for index, outcome := range planned.Outcomes() {
			if outcome.ID != report.OutcomeID(index) {
				t.Errorf(errOutcomeHasIdIds, name, index, outcome.ID)
			}
			if index > 0 && planned.Outcomes()[index-1].Site > outcome.Site {
				t.Errorf(errOutcomeSitsBeforeIts, name, index)
			}
		}
	}
}

func TestAFinallyBlockHasAnExceptionEntryOutcome(t *testing.T) {
	planned := planOf(t, finallyFixture)
	var entries []plan.OutcomeSite
	normalEntry := false
	for _, outcome := range planned.Outcomes() {
		switch outcome.Kind {
		case kind.FinallyException:
			entries = append(entries, outcome)
		case kind.Finally:
			normalEntry = true
		}
	}
	if len(entries) != 1 {
		t.Fatalf(errOneFinallyBlockHas, len(entries))
	}
	if _, isEntry := entries[0].Origin.(plan.FinallyEntry); !isEntry {
		t.Errorf(errTheExceptionEntryIs, entries[0].Origin)
	}
	if !normalEntry {
		t.Error(errTheNormalEntryIs)
	}
}

func TestLoopsArePlannedWithTheirTests(t *testing.T) {
	for _, row := range casefile.Fixed(t, loopShapeCases, 2) {
		name, shape := row[0], row[1]
		planned := planOf(t, name)
		if len(planned.Loops()) != 1 {
			t.Fatalf(errLoopsWant, name, len(planned.Loops()))
		}
		site := planned.Loops()[0]
		if site.ID != 0 {
			t.Errorf(errFirstLoopHasId, name, site.ID)
		}
		if got := site.Test.Shape().String(); got != shape {
			t.Errorf(errShapeWant, name, got, shape)
		}
		expect := func(id report.OutcomeID, want kind.EdgeKind) {
			if got := outcomeKind(t, &planned, id); got != want {
				t.Errorf(errOutcomeIsWant, name, id, got, want)
			}
		}
		switch test := site.Test.(type) {
		case plan.ForeachTest:
			expect(test.Skip, kind.LoopSkip)
			expect(test.Back, kind.LoopBack)
			expect(test.Exit, kind.LoopExit)
		case plan.PreTest:
			expect(test.Back, kind.LoopBack)
			expect(test.Exit, kind.LoopExit)
			if len(test.Entries) != 1 {
				t.Errorf(errEntryJumpsWant, name, len(test.Entries))
			}
		case plan.PostTest:
			expect(test.Back, kind.LoopBack)
		}
	}
}

func reachableBlock(start bool, successors []cfg.BlockID, opcodes ...cfg.Opcode) cfg.BlockInput {
	line, _ := cfg.NewLine(manyLoopsOpLine)
	flags := cfg.BlockFlags{}.With(cfg.BlockReachable)
	if start {
		flags = flags.With(cfg.BlockStart)
	}
	ops := make([]cfg.Op, len(opcodes))
	for index, opcode := range opcodes {
		ops[index] = cfg.Op{Opcode: opcode, Line: line}
	}
	return cfg.BlockInput{Flags: flags, Ops: ops, Successors: successors}
}

func TestPlanningManyLoopsInOneFunctionStaysLinear(t *testing.T) {
	var blocks []cfg.BlockInput
	for index := range cfg.BlockID(manyLoops) {
		entry := index * blocksPerLoop
		blocks = append(blocks,
			reachableBlock(index == 0, []cfg.BlockID{entry + 2}, cfg.OpcodeJmp),
			reachableBlock(false, []cfg.BlockID{entry + 2}, cfg.OpcodePreDec),
			reachableBlock(false, []cfg.BlockID{entry + 1, entry + 3}, cfg.OpcodeIsSmaller, cfg.OpcodeJmpnz),
		)
	}
	blocks = append(blocks, reachableBlock(false, nil, cfg.OpcodeReturn))
	key, err := cfg.ParseFunctionKey(manyLoopsKey)
	if err != nil {
		t.Fatal(err)
	}
	file, err := cfg.ParseFilePath(manyLoopsFile)
	if err != nil {
		t.Fatal(err)
	}
	start, _ := cfg.NewLine(manyLoopsStart)
	end, _ := cfg.NewLine(manyLoopsEnd)
	analysis, err := cfg.Analyze(cfg.FunctionInput{Key: key, File: file, LineStart: start, LineEnd: end, Blocks: blocks})
	if err != nil {
		t.Fatal(err)
	}
	planned := plan.Of(&analysis.Function)
	if len(planned.Loops()) != manyLoops {
		t.Fatalf(errLoopsPlannedWant, len(planned.Loops()), manyLoops)
	}
	for index, site := range planned.Loops() {
		test, isPreTest := site.Test.(plan.PreTest)
		if !isPreTest {
			t.Fatalf(errLoopIsNotPre, index, site.Test)
		}
		entry := cfg.BlockID(index * blocksPerLoop)
		if test.Test != entry+2 {
			t.Errorf(errLoopTestBlockWant, index, test.Test, entry+2)
		}
		if !slices.Equal(test.Entries, []cfg.BlockID{entry}) {
			t.Errorf(errLoopEntriesWant, index, test.Entries, entry)
		}
		if got := outcomeKind(t, &planned, test.Back); got != kind.LoopBack {
			t.Errorf(errLoopBackOutcomeIs, index, got)
		}
		if got := outcomeKind(t, &planned, test.Exit); got != kind.LoopExit {
			t.Errorf(errLoopExitOutcomeIs, index, got)
		}
	}
}

func TestTheFallbackCopyOfAFramelessCallRecordsIntoTheFramelessOutcomes(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(testdata, framelessInput))
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := cfg.Analyze(cfgtest.DecodeFunctionInput(t, data))
	if err != nil {
		t.Fatal(err)
	}
	planned := plan.Of(&analysis.Function)
	var rows []string
	for _, outcome := range planned.Outcomes() {
		rows = append(rows, fmt.Sprintf(siteFormat, planRowOutcome, outcome.ID, outcome.Site, outcome.Kind))
	}
	for _, twin := range planned.Twins() {
		rows = append(rows, fmt.Sprintf(siteFormat, planRowTwin, twin.ID, twin.Site, twin.Kind))
	}
	for _, span := range planned.Fallbacks() {
		rows = append(rows, fmt.Sprintf(spanFormat, planRowFallback, span.Start, span.End))
	}
	var want []string
	for _, row := range casefile.Read(t, framelessCases) {
		want = append(want, strings.Join(row, rowSeparator))
	}
	if !slices.Equal(rows, want) {
		t.Errorf(errPlanRowsGotNwant, rows, want)
	}
}
