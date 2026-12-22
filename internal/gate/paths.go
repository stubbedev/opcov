package gate

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/paths"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	FullPercent      = 100
	listedPaths      = 20
	fieldPaths       = "paths"
	fieldTaken       = "taken"
	fieldFeasible    = "feasible"
	fieldExact       = "exact"
	fieldThreshold   = "threshold"
	fieldLimit       = "limit"
	fieldHeld        = "held"
	fieldGaps        = "gaps"
	fieldUntaken     = "untaken"
	errNoPaths       = "%s: the report records no paths for %s: run the tests with opcov.path_coverage=1"
	pathsText        = "    paths: %d of %s%s feasible taken (%s%%), %s %d%%"
	atMostText       = "at most "
	belowText        = "below"
	reachedText      = "at least"
	notHeldText      = "not held to"
	overLimitText    = ": over the limit of %s"
	unmeasuredPaths  = "    paths: not measured\n"
	pathGapsText     = "    paths are recorded incompletely: %s\n"
	untakenText      = "    untaken path: %s\n"
	decisionText     = "%s %s at %s"
	decisionsBetween = " -> "
	filedError       = "%s: %s: %w"
	straightText     = "no decision"
	morePathsText    = "    and %s more untaken path(s)\n"
)

type PathRule struct {
	Threshold uint8
	Limit     *big.Int
}

type PathCoverage struct {
	paths.Coverage
	PathRule
}

func (c *PathCoverage) overLimit() bool {
	return c.Limit != nil && c.Feasible != nil && c.Feasible.Cmp(c.Limit) > 0
}

func (c *PathCoverage) below() bool {
	if c == nil || c.overLimit() {
		return false
	}
	if c.Feasible == nil {
		return true
	}
	taken := big.NewInt(c.Taken * FullPercent)
	return taken.Cmp(new(big.Int).Mul(c.Feasible, big.NewInt(int64(c.Threshold)))) < 0
}

func (c *PathCoverage) findings() int {
	if c.below() {
		return 1
	}
	return 0
}

func (c *PathCoverage) percent() string {
	if c.Feasible.Sign() == 0 {
		return big.NewInt(FullPercent).String()
	}
	return new(big.Int).Div(big.NewInt(c.Taken*FullPercent), c.Feasible).String()
}

func (c *fileContext) planPaths(function *evaluated, index int) error {
	if c.conditions == nil || !function.result.InReport {
		return nil
	}
	coverage := c.coverage.Functions[function.result.Key]
	if coverage.Paths == nil {
		if len(function.result.Lines)+len(coverage.Outcomes.Items())+len(coverage.Loops.Items()) == 0 {
			return nil
		}
		return failure.NewFailed(fmt.Sprintf(errNoPaths, c.path, function.result.Key))
	}
	planned, err := c.conditions.Function(&c.functions[index], coverage)
	function.paths = planned
	return err
}

func (e *evaluated) judgePaths(result *FunctionResult, typed *answered, rule PathRule) error {
	if e.paths == nil {
		return nil
	}
	impossible := paths.Impossible{Outcomes: map[report.OutcomeID]bool{}, NonEmpty: map[report.LoopID]bool{}, Ends: map[uint32]bool{}}
	for _, ruled := range result.ImpossibleOutcomes {
		impossible.Outcomes[ruled.Outcome.ID] = true
	}
	for _, looped := range result.LoopsNonEmpty {
		impossible.NonEmpty[looped.Loop.ID] = true
	}
	if typed != nil {
		for end := range typed.ends {
			impossible.Ends[end] = true
		}
	}
	coverage, err := e.paths.Judge(impossible, listedPaths)
	if err != nil {
		return err
	}
	result.Paths = &PathCoverage{Coverage: coverage, PathRule: rule}
	return nil
}

func (f *evaluatedFile) judgePaths(result *FileResult, typed *answered, rule PathRule) *failure.Failure {
	for index := range f.functions {
		if err := f.functions[index].judgePaths(&result.Functions[index], typed, rule); err != nil {
			return failure.NewFailed(fmt.Errorf(filedError, f.path, result.Functions[index].Key, err).Error())
		}
	}
	return nil
}

func probeFinding(probe report.OutcomeProbe) OutcomeFinding {
	return OutcomeFinding{ID: probe.ID, Kind: probe.Kind.Get(), Line: probe.Line, Span: probe.Span}
}

func describePath(path []report.OutcomeProbe) string {
	if len(path) == 0 {
		return straightText
	}
	decisions := make([]string, len(path))
	for index, probe := range path {
		finding := probeFinding(probe)
		decisions[index] = fmt.Sprintf(decisionText, finding.ID, finding.Kind, finding.location())
	}
	return strings.Join(decisions, decisionsBetween)
}

func (c *PathCoverage) renderText(out *strings.Builder) {
	if c == nil {
		return
	}
	if c.Feasible == nil {
		out.WriteString(unmeasuredPaths)
	} else {
		bound, verdict := atMostText, reachedText
		if c.Exact {
			bound = ""
		}
		switch {
		case c.overLimit():
			verdict = notHeldText
		case c.below():
			verdict = belowText
		}
		fmt.Fprintf(out, pathsText, c.Taken, bound, c.Feasible, c.percent(), verdict, c.Threshold)
		if c.overLimit() {
			fmt.Fprintf(out, overLimitText, c.Limit)
		}
		out.WriteString(lineEnd)
	}
	if len(c.Gaps) > 0 {
		gaps := make([]string, len(c.Gaps))
		for index, gap := range c.Gaps {
			gaps[index] = gap.String()
		}
		fmt.Fprintf(out, pathGapsText, strings.Join(gaps, labelSeparator))
	}
	for _, path := range c.Untaken {
		fmt.Fprintf(out, untakenText, describePath(path))
	}
	if more := c.unlisted(); more != nil && more.Sign() > 0 {
		fmt.Fprintf(out, morePathsText, more)
	}
}

func (c *PathCoverage) unlisted() *big.Int {
	if c.Feasible == nil {
		return nil
	}
	return new(big.Int).Sub(c.Feasible, big.NewInt(c.Taken+int64(len(c.Untaken))))
}

func (c *PathCoverage) encode(e *strictjson.Encoder) {
	if c == nil {
		return
	}
	e.Key(fieldPaths)
	e.BeginObject()
	e.Key(fieldTaken)
	e.Uint(uint64(c.Taken))
	e.Key(fieldFeasible)
	if c.Feasible == nil {
		e.Null()
	} else {
		e.String(c.Feasible.String())
	}
	e.Key(fieldExact)
	e.Bool(c.Exact)
	e.Key(fieldThreshold)
	e.Uint(uint64(c.Threshold))
	if c.Limit != nil {
		e.Key(fieldLimit)
		e.String(c.Limit.String())
		e.Key(fieldHeld)
		e.Bool(!c.overLimit())
	}
	encodeList(e, fieldGaps, c.Gaps, func(e *strictjson.Encoder, gap report.PathGap) { e.String(gap.String()) })
	encodeList(e, fieldUntaken, c.Untaken, func(e *strictjson.Encoder, path []report.OutcomeProbe) {
		strictjson.EncodeSlice(e, path, func(e *strictjson.Encoder, probe report.OutcomeProbe) { encodeOutcome(e, probeFinding(probe)) })
	})
	e.EndObject()
}
