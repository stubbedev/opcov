package syntax_test

import (
	stdjson "encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/cfg/cfgtest"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/plan"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	goldenLoopCases  = "golden_loops.cases"
	goldenPattern    = "*.json"
	goldenSource     = "source"
	goldenInput      = "input"
	nameSeparator    = "."
	errNoGoldens     = "no CFG goldens in %s"
	errGoldenMembers = "%s: %v"
	errGoldenSource  = "%s: source: %v"
	errUnmatchedIn   = "%s: %+v unmatched: %s"
	errIncompatible  = "%s: %+v matched a %s"
	errOutside       = "%s: %+v lies outside %s"
	errLoopKinds     = "%s: loop kinds %v, want %v"
	errUnlocatedLoop = "%s: loop %d has no located kind"
)

var compatibleConstructs = map[kind.EdgeKind][]syntax.ConstructKind{
	kind.IfTrue:           {syntax.If, syntax.ElseIf, syntax.Ternary, syntax.Switch},
	kind.IfFalse:          {syntax.If, syntax.ElseIf, syntax.Ternary, syntax.Switch},
	kind.ShortCircuit:     {syntax.And, syntax.Or, syntax.LogicalAnd, syntax.LogicalOr, syntax.Isset},
	kind.Evaluate:         {syntax.And, syntax.Or, syntax.LogicalAnd, syntax.LogicalOr, syntax.Isset},
	kind.CoalesceValue:    {syntax.Coalesce, syntax.CoalesceAssign},
	kind.CoalesceFallback: {syntax.Coalesce, syntax.CoalesceAssign},
	kind.TernaryValue:     {syntax.ShortTernary},
	kind.TernaryFallback:  {syntax.ShortTernary},
	kind.NullsafeNull:     {syntax.NullsafeProperty, syntax.NullsafeMethodCall},
	kind.NullsafeValue:    {syntax.NullsafeProperty, syntax.NullsafeMethodCall},
	kind.MatchNoArm:       {syntax.Match, syntax.Switch},
	kind.SwitchDefault:    {syntax.Switch},
	kind.LoopEnter:        {syntax.Foreach, syntax.For, syntax.While, syntax.DoWhile},
	kind.LoopSkip:         {syntax.Foreach, syntax.For, syntax.While, syntax.DoWhile},
	kind.LoopBack:         {syntax.Foreach, syntax.For, syntax.While, syntax.DoWhile},
	kind.LoopExit:         {syntax.Foreach, syntax.For, syntax.While, syntax.DoWhile},
	kind.Catch:            {syntax.Catch},
	kind.Finally:          {syntax.Finally},
	kind.FinallyException: {syntax.Finally},
}

func compatible(edge kind.EdgeKind, construct syntax.ConstructKind) bool {
	if arm, numbered := edge.Arm(); numbered {
		if edge == kind.MatchArm(arm) {
			return construct == syntax.Match || construct == syntax.Switch
		}
		return construct == syntax.Switch
	}
	return slices.Contains(compatibleConstructs[edge], construct)
}

func expectedLoops(t *testing.T) map[string][]string {
	t.Helper()
	loops := map[string][]string{}
	for _, fields := range casefile.Read(t, goldenLoopCases) {
		loops[fields[0]] = fields[1:]
	}
	return loops
}

func TestEveryOutcomeOfTheCFGGoldensCarriesAConstructAndSpan(t *testing.T) {
	paths, _ := filepath.Glob(filepath.Join(cfgtest.GoldenDirectory(), goldenPattern))
	if len(paths) == 0 {
		t.Fatalf(errNoGoldens, cfgtest.GoldenDirectory())
	}
	loops := expectedLoops(t)
	for _, path := range paths {
		name, _, _ := strings.Cut(filepath.Base(path), nameSeparator)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf(errRead, path, err)
		}
		var members map[string]stdjson.RawMessage
		if err := stdjson.Unmarshal(data, &members); err != nil {
			t.Fatalf(errGoldenMembers, name, err)
		}
		var src string
		if err := stdjson.Unmarshal(members[goldenSource], &src); err != nil {
			t.Fatalf(errGoldenSource, name, err)
		}
		input := cfgtest.DecodeFunctionInput(t, members[goldenInput])
		analysis := cfgtest.DecodeAnalysis(t, members[cfgtest.ExpectedMember])
		file, err := syntax.Parse(input.File, src)
		if err != nil {
			t.Fatalf(errParse, name, err)
		}
		source, err := file.Function(analysis.Function.Key())
		if err != nil {
			t.Fatalf(errLookup, name, err)
		}
		matching := source.MatchOutcomes(syntax.OutcomeRefs(&analysis.Function))
		for _, matched := range matching.Outcomes() {
			location, unmatched := matched.Location()
			switch {
			case unmatched != nil:
				t.Errorf(errUnmatchedIn, name, matched.Outcome, unmatched)
			case !compatible(matched.Outcome.Kind, location.Construct):
				t.Errorf(errIncompatible, name, matched.Outcome, location.Construct)
			case !location.Span.ContainsLine(matched.Outcome.Line):
				t.Errorf(errOutside, name, matched.Outcome, location.Span)
			}
		}
		planned := plan.Of(&analysis.Function)
		var found []string
		for index := range planned.Loops() {
			loop, located := matching.LoopKind(&planned, &planned.Loops()[index])
			if !located {
				t.Fatalf(errUnlocatedLoop, name, index)
			}
			found = append(found, loop.String())
		}
		if !slices.Equal(found, loops[name]) {
			t.Errorf(errLoopKinds, name, found, loops[name])
		}
	}
}
