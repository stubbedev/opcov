package gate

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/outcomes"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/syntax"
)

type marked struct {
	line   cfg.Line
	reason string
}

type outcomeCandidate struct {
	finding  OutcomeFinding
	question question
	marked   *marked
}

type analysedCandidate struct {
	finding LoopFinding
	offset  uint32
	marked  *marked
}

type endCandidate struct {
	line   cfg.Line
	offset uint32
	marked *marked
}

type evaluated struct {
	result   FunctionResult
	outcomes []outcomeCandidate
	analysed []analysedCandidate
	end      *endCandidate
}

type measured struct {
	unseenOutcomes     []OutcomeFinding
	impossibleOutcomes []ImpossibleOutcome
	outcomes           []outcomeCandidate
	loopsNeverZero     []NeverZero
	loopsNonEmpty      []NonEmptyLoop
	analysed           []analysedCandidate
	loopsNeverTwice    []LoopFinding
	staleMarkers       []MarkerFinding
}

type function struct {
	tests    report.TestTable
	source   *syntax.FunctionSource
	outcomes []report.Outcome
	loops    []report.Loop
	first    uint32
	last     uint32
}

func (f *function) within(line cfg.Line) bool {
	return lineWithin(f.first, line.Get(), f.last)
}

func testNames(tests report.TestTable, hits report.HitSet) []string {
	var names []string
	for _, index := range hits.Indexes() {
		if name, isTest := tests.Test(index); isTest {
			names = append(names, name)
		}
	}
	return names
}

func bucketLabels(tests report.TestTable, hits report.HitSet) []string {
	var labels []string
	for _, index := range hits.Indexes() {
		subject, _ := tests.Subject(index)
		if bucket, isBucket := subject.(report.Bucket); isBucket {
			labels = append(labels, bucket.String())
		}
	}
	return labels
}

func subjectLabels(tests report.TestTable, hits report.HitSet) []string {
	labels := make([]string, 0, len(hits.Indexes()))
	for _, index := range hits.Indexes() {
		if subject, found := tests.Subject(index); found {
			labels = append(labels, subject.String())
		}
	}
	return labels
}

func outsideOnly(tests report.TestTable, hits report.HitSet) ([]string, bool) {
	if hits.IsEmpty() || len(testNames(tests, hits)) > 0 {
		return nil, false
	}
	return bucketLabels(tests, hits), true
}

func neverZero(looped report.Loop) bool {
	zero, measured := looped.Zero()
	return measured && zero.IsEmpty()
}

func (f *function) outcomesOutsideTests() []OutcomeOutside {
	var outside []OutcomeOutside
	for _, outcome := range f.outcomes {
		probe := outcome.Probe()
		if !probe.Kind.Get().CountsTowardVerdict() || !f.within(probe.Line) {
			continue
		}
		if buckets, only := outsideOnly(f.tests, outcome.Hits()); only {
			outside = append(outside, OutcomeOutside{Outcome: findingOf(outcome), Outside: buckets})
		}
	}
	return outside
}

func (f *function) loopsOutsideTests() []LoopOutside {
	var outside []LoopOutside
	for _, looped := range f.loops {
		if !f.within(looped.Probe().Line) {
			continue
		}
		if zero, measured := looped.Zero(); measured {
			if buckets, only := outsideOnly(f.tests, zero); only {
				outside = append(outside, LoopOutside{Loop: loopFindingOf(looped), Ran: RanZero, Outside: buckets})
			}
		}
		if buckets, only := outsideOnly(f.tests, looped.Second()); only {
			outside = append(outside, LoopOutside{Loop: loopFindingOf(looped), Ran: RanTwice, Outside: buckets})
		}
	}
	return outside
}

func (f *function) unseenOutcomes() []report.Outcome {
	taken := map[uint32]bool{}
	for _, outcome := range f.outcomes {
		if arm, isArm := matchArm(outcome); isArm && !outcome.Hits().IsEmpty() {
			taken[arm] = true
		}
	}
	reported := map[uint32]bool{}
	var unseen []report.Outcome
	for _, outcome := range f.outcomes {
		if arm, isArm := matchArm(outcome); isArm {
			if taken[arm] || reported[arm] {
				continue
			}
			reported[arm] = true
		}
		probe := outcome.Probe()
		if outcome.Hits().IsEmpty() && probe.Kind.Get().CountsTowardVerdict() && f.within(probe.Line) {
			unseen = append(unseen, outcome)
		}
	}
	return unseen
}

func matchArm(outcome report.Outcome) (uint32, bool) {
	edge := outcome.Probe().Kind.Get()
	if edge.Name() != kind.MatchNoArm.Name() && edge.Name() != kind.MatchArm(0).Name() {
		return 0, false
	}
	return edge.Arm()
}

func markedBy(construct *syntax.Construct, claim syntax.Claim) *marked {
	marker, found := construct.Marker()
	if !found || marker.Claim != claim {
		return nil
	}
	return &marked{line: construct.Span().Start.Line, reason: marker.Reason}
}

type matched struct {
	source   *syntax.FunctionSource
	matching syntax.Matching
}

func (m *matched) construct(site cfg.OpIndex, edge kind.EdgeKind) (*syntax.Construct, bool) {
	location, unmatched, found := m.matching.Location(site, edge)
	if !found || unmatched != nil {
		return nil, false
	}
	return m.source.Construct(location)
}

func (f *function) matched() *matched {
	refs := make([]syntax.OutcomeRef, len(f.outcomes))
	for index, outcome := range f.outcomes {
		probe := outcome.Probe()
		refs[index] = syntax.OutcomeRef{Site: probe.Site, Kind: probe.Kind.Get(), Line: probe.Line}
	}
	return &matched{source: f.source, matching: f.source.MatchOutcomes(refs)}
}

func (f *function) staleOutcomeMarkers(m *matched) []MarkerFinding {
	stale := map[uint32]MarkerFinding{}
	for _, outcome := range f.outcomes {
		probe := outcome.Probe()
		if outcome.Hits().IsEmpty() || !f.within(probe.Line) {
			continue
		}
		edge := probe.Kind.Get()
		construct, found := m.construct(probe.Site, edge)
		if !found {
			continue
		}
		mark := markedBy(construct, syntax.Impossible{Kind: edge})
		if mark == nil {
			continue
		}
		if _, recorded := stale[construct.Offset()]; !recorded {
			stale[construct.Offset()] = staleFinding(mark.line, fmt.Sprintf(outcomeWasTaken, probe.ID, edge), subjectLabels(f.tests, outcome.Hits()))
		}
	}
	findings := make([]MarkerFinding, 0, len(stale))
	for _, offset := range sortedOffsets(keysOf(stale)) {
		findings = append(findings, stale[offset])
	}
	return findings
}

func keysOf[V any](m map[uint32]V) map[uint32]bool {
	keys := make(map[uint32]bool, len(m))
	for key := range m {
		keys[key] = true
	}
	return keys
}

func (f *function) staleMarkers(m *matched, loops []report.Loop) []MarkerFinding {
	stale := f.staleOutcomeMarkers(m)
	for _, looped := range loops {
		zero, measured := looped.Zero()
		if !measured || zero.IsEmpty() {
			continue
		}
		probe := looped.Probe()
		construct, found := m.construct(probe.Site, kind.LoopBack)
		if !found {
			continue
		}
		if mark := markedBy(construct, syntax.NonEmpty{}); mark != nil {
			stale = append(stale, staleFinding(mark.line, fmt.Sprintf(loopRanZeroTimes, probe.ID), subjectLabels(f.tests, zero)))
		}
	}
	return stale
}

func hasMarker(source *syntax.FunctionSource) bool {
	return slices.ContainsFunc(source.Constructs(), func(construct syntax.Construct) bool {
		_, found := construct.Marker()
		return found
	})
}

func (f *function) measure() measured {
	unseen := f.unseenOutcomes()
	var loops []report.Loop
	for _, looped := range f.loops {
		if f.within(looped.Probe().Line) {
			loops = append(loops, looped)
		}
	}
	var result measured
	marks := hasMarker(f.source)
	needsMatching := marks ||
		slices.ContainsFunc(unseen, func(outcome report.Outcome) bool { return typedKinds[outcome.Probe().Kind.Get()] }) ||
		slices.ContainsFunc(loops, neverZero)
	var m *matched
	if needsMatching {
		m = f.matched()
	}
	if marks {
		result.staleMarkers = f.staleMarkers(m, loops)
	}
	for _, outcome := range unseen {
		result.addOutcome(m, outcome)
	}
	for _, looped := range loops {
		finding := loopFindingOf(looped)
		if neverZero(looped) {
			result.addNeverZero(m, looped, finding)
		}
		if looped.Second().IsEmpty() {
			result.loopsNeverTwice = append(result.loopsNeverTwice, finding)
		}
	}
	return result
}

func (r *measured) addOutcome(m *matched, outcome report.Outcome) {
	finding := findingOf(outcome)
	var asked question
	var mark *marked
	if m != nil {
		if construct, found := m.construct(outcome.Probe().Site, finding.Kind); found {
			mark = markedBy(construct, syntax.Impossible{Kind: finding.Kind})
			asked, _ = questionOf(construct, finding.Kind)
		}
	}
	switch {
	case asked != nil:
		r.outcomes = append(r.outcomes, outcomeCandidate{finding: finding, question: asked, marked: mark})
	case mark != nil:
		r.impossibleOutcomes = append(r.impossibleOutcomes, ImpossibleOutcome{Outcome: finding, Because: MarkedImpossible{Reason: mark.reason}})
	default:
		r.unseenOutcomes = append(r.unseenOutcomes, finding)
	}
}

func (r *measured) addNeverZero(m *matched, looped report.Loop, finding LoopFinding) {
	var construct *syntax.Construct
	if m != nil {
		construct, _ = m.construct(looped.Probe().Site, kind.LoopBack)
	}
	var mark *marked
	if construct != nil {
		mark = markedBy(construct, syntax.NonEmpty{})
	}
	switch {
	case construct != nil && (construct.Kind() == syntax.Foreach || construct.Kind() == syntax.For):
		r.analysed = append(r.analysed, analysedCandidate{finding: finding, offset: construct.Offset(), marked: mark})
	case mark != nil:
		r.loopsNonEmpty = append(r.loopsNonEmpty, NonEmptyLoop{Loop: finding, Because: MarkedNonEmpty{Reason: mark.reason}})
	default:
		r.loopsNeverZero = append(r.loopsNeverZero, NeverZero{Loop: finding})
	}
}

func settle[P fmt.Stringer](proven P, isProven bool, mark *marked, subject string, markers *[]MarkerFinding, byMarker func(string) P) (P, bool) {
	if isProven {
		if mark != nil {
			*markers = append(*markers, redundantFinding(mark.line, subject, proven))
		}
		return proven, true
	}
	if mark != nil {
		return byMarker(mark.reason), true
	}
	return proven, false
}

func iterationProof(iteration outcomes.Iteration) (NonEmpty, bool) {
	switch typed := iteration.(type) {
	case outcomes.NonEmpty:
		return IteratesType{Type: typed.Type}, true
	case outcomes.Entered:
		return FirstCheck{First: typed.First}, true
	}
	return nil, false
}

func maybeEmptyType(iteration outcomes.Iteration) *string {
	if empty, isEmpty := iteration.(outcomes.MaybeEmpty); isEmpty && empty.Typed {
		return &empty.Type
	}
	return nil
}

func (e *evaluated) finish(typed *answered) FunctionResult {
	result := e.result
	for _, candidate := range e.analysed {
		var iteration outcomes.Iteration
		if typed != nil {
			iteration = typed.loops[candidate.offset]
		}
		proven, isProven := iterationProof(iteration)
		subject := fmt.Sprintf(loopCannotRunZeroTimes, candidate.finding.ID)
		because, settled := settle(proven, isProven, candidate.marked, subject, &result.StrayMarkers, func(reason string) NonEmpty { return MarkedNonEmpty{Reason: reason} })
		if settled {
			result.LoopsNonEmpty = append(result.LoopsNonEmpty, NonEmptyLoop{Loop: candidate.finding, Because: because})
			continue
		}
		result.LoopsNeverZero = append(result.LoopsNeverZero, NeverZero{Loop: candidate.finding, Iterates: maybeEmptyType(iteration)})
	}
	for _, candidate := range e.outcomes {
		var proven Proof
		isProven := false
		if typed != nil {
			proven, isProven = candidate.question.proof(typed, candidate.finding.Kind)
		}
		subject := fmt.Sprintf(outcomeCannotBeTaken, candidate.finding.ID, candidate.finding.Kind)
		because, settled := settle(proven, isProven, candidate.marked, subject, &result.StrayMarkers, func(reason string) Proof { return MarkedImpossible{Reason: reason} })
		if settled {
			result.ImpossibleOutcomes = append(result.ImpossibleOutcomes, ImpossibleOutcome{Outcome: candidate.finding, Because: because})
			continue
		}
		result.UnseenOutcomes = append(result.UnseenOutcomes, candidate.finding)
	}
	if e.end != nil {
		e.end.settle(&result, typed)
	}
	slices.SortStableFunc(result.LoopsNeverZero, func(a, b NeverZero) int { return cmp.Compare(a.Loop.ID, b.Loop.ID) })
	slices.SortStableFunc(result.LoopsNonEmpty, func(a, b NonEmptyLoop) int { return cmp.Compare(a.Loop.ID, b.Loop.ID) })
	slices.SortStableFunc(result.ImpossibleOutcomes, func(a, b ImpossibleOutcome) int { return cmp.Compare(a.Outcome.ID, b.Outcome.ID) })
	slices.SortStableFunc(result.UnseenOutcomes, func(a, b OutcomeFinding) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortStableFunc(result.StrayMarkers, func(a, b MarkerFinding) int { return cfg.CompareLines(a.Line, b.Line) })
	return result
}

func (c *endCandidate) settle(result *FunctionResult, typed *answered) {
	var proven Ended
	isProven := false
	if typed != nil {
		var never string
		never, isProven = typed.ends[c.offset]
		proven = EndedByType{Type: never}
	}
	subject := fmt.Sprintf(lineCannotRun, c.line)
	because, settled := settle(proven, isProven, c.marked, subject, &result.StrayMarkers, func(reason string) Ended { return MarkedImpossible{Reason: reason} })
	if !settled {
		return
	}
	result.UncoveredLines = slices.DeleteFunc(result.UncoveredLines, func(line cfg.Line) bool { return line == c.line })
	result.UnreachableLines = append(result.UnreachableLines, UnreachableLine{Line: c.line, Because: because})
}
