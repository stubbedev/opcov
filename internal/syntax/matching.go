package syntax

import (
	"math/bits"
	"slices"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/plan"
)

const maxWeighedCandidates = 12

type siteClass uint8

const (
	conditionSite siteClass = iota
	shortCircuitSite
	coalesceSite
	shortTernarySite
	nullsafeSite
	loopEntrySite
	loopTestSite
	catchSite
	finallySite
	finallyEntrySite
	armsSite
)

func classOf(edge kind.EdgeKind) (siteClass, bool) {
	if _, numbered := edge.Arm(); numbered {
		return armsSite, true
	}
	switch edge {
	case kind.IfTrue, kind.IfFalse:
		return conditionSite, true
	case kind.ShortCircuit, kind.Evaluate:
		return shortCircuitSite, true
	case kind.CoalesceValue, kind.CoalesceFallback:
		return coalesceSite, true
	case kind.TernaryValue, kind.TernaryFallback:
		return shortTernarySite, true
	case kind.NullsafeNull, kind.NullsafeValue:
		return nullsafeSite, true
	case kind.MatchNoArm, kind.SwitchDefault:
		return armsSite, true
	case kind.LoopEnter, kind.LoopSkip:
		return loopEntrySite, true
	case kind.LoopBack, kind.LoopExit:
		return loopTestSite, true
	case kind.Catch:
		return catchSite, true
	case kind.Finally:
		return finallySite, true
	case kind.FinallyException:
		return finallyEntrySite, true
	}
	return 0, false
}

func (class siteClass) testsArms() bool {
	return class == armsSite
}

type claim struct {
	lines    lineRange
	presence presence
}

type site struct {
	class     siteClass
	claims    []claim
	edges     []kind.EdgeKind
	construct constructID
	detail    detail
	operand   constructID
}

func (s *site) claimed(line cfg.Line) (presence, bool) {
	for _, claimed := range s.claims {
		if claimed.lines.contains(line) {
			return claimed.presence, true
		}
	}
	return 0, false
}

func (s *site) claimsOnly(line cfg.Line) bool {
	return len(s.claims) == 1 && s.claims[0].lines == lineRange{first: line, last: line}
}

type OutcomeRef struct {
	Site cfg.OpIndex
	Kind kind.EdgeKind
	Line cfg.Line
}

func OutcomeRefs(function *cfg.Function) []OutcomeRef {
	planned := plan.Of(function)
	outcomes := planned.Outcomes()
	refs := make([]OutcomeRef, len(outcomes))
	for index, outcome := range outcomes {
		refs[index] = OutcomeRef{Site: outcome.Site, Kind: outcome.Kind, Line: outcome.Line}
	}
	return refs
}

type MatchedOutcome struct {
	Outcome   OutcomeRef
	location  Location
	unmatched Unmatched
}

func (m MatchedOutcome) Location() (Location, Unmatched) {
	return m.location, m.unmatched
}

type Matching struct {
	outcomes []MatchedOutcome
}

type assignmentKey struct {
	class siteClass
	line  cfg.Line
	site  cfg.OpIndex
}

type assignment struct {
	site      int
	unmatched Unmatched
}

type groupKey struct {
	class siteClass
	line  cfg.Line
}

type candidate struct {
	site     int
	presence presence
}

func candidates(sites []site, class siteClass, line cfg.Line) []candidate {
	var found []candidate
	for index := range sites {
		if sites[index].class != class {
			continue
		}
		if present, claims := sites[index].claimed(line); claims {
			found = append(found, candidate{site: index, presence: present})
		}
	}
	return found
}

func present(found []candidate, sources int) ([]candidate, bool) {
	for _, limit := range presences {
		reached := slices.DeleteFunc(slices.Clone(found), func(c candidate) bool { return c.presence > limit })
		if len(reached) == sources {
			return reached, true
		}
	}
	return nil, false
}

func onlyConsistent(sites []site, found []candidate, line cfg.Line, sources int) ([]candidate, bool) {
	found = slices.DeleteFunc(slices.Clone(found), func(c candidate) bool { return c.presence == optimizedAway })
	elsewhere := func(c candidate) bool { return !sites[c.site].claimsOnly(line) }
	if len(found) > maxWeighedCandidates || slices.ContainsFunc(found, elsewhere) {
		return nil, false
	}
	var only []candidate
	for chosen := range uint(1) << len(found) {
		if bits.OnesCount(chosen) != sources || !consistent(sites, found, chosen) {
			continue
		}
		if only != nil {
			return nil, false
		}
		for index, each := range found {
			if chosen>>index&1 == 1 {
				only = append(only, each)
			}
		}
	}
	return only, only != nil
}

func consistent(sites []site, found []candidate, chosen uint) bool {
	for outer, each := range found {
		if chosen>>outer&1 == 1 {
			continue
		}
		absent := &sites[each.site]
		if each.presence == emitted {
			return false
		}
		for inner, other := range found {
			if chosen>>inner&1 == 1 && absent.operand == sites[other.site].construct {
				return false
			}
		}
	}
	return true
}

func shortfall(sources, found int) Unmatched {
	if found == 0 {
		return NoConstruct{}
	}
	return Ambiguous{Sources: sources, Candidates: found}
}

func groupOrdinals(outcomes []OutcomeRef) map[groupKey][]cfg.OpIndex {
	groups := map[groupKey][]cfg.OpIndex{}
	for _, outcome := range outcomes {
		class, fromSource := classOf(outcome.Kind)
		if !fromSource || class.testsArms() {
			continue
		}
		key := groupKey{class: class, line: outcome.Line}
		groups[key] = append(groups[key], outcome.Site)
	}
	return groups
}

func repeatedLoops(sites []site, groups map[groupKey][]cfg.OpIndex) map[constructID]bool {
	repeated := map[constructID]bool{}
	for key := range groups {
		if key.class != loopTestSite {
			continue
		}
		for _, found := range candidates(sites, key.class, key.line) {
			repeated[sites[found.site].construct] = true
		}
	}
	return repeated
}

func assignOrdinals(sites []site, outcomes []OutcomeRef) map[assignmentKey]assignment {
	assigned := map[assignmentKey]assignment{}
	groups := groupOrdinals(outcomes)
	repeated := repeatedLoops(sites, groups)
	for key, sources := range groups {
		slices.Sort(sources)
		sources = slices.Compact(sources)
		found := slices.DeleteFunc(candidates(sites, key.class, key.line), func(c candidate) bool {
			return sites[c.site].detail.part == unrepeatedTest && repeated[sites[c.site].construct]
		})
		reached, settled := present(found, len(sources))
		if !settled {
			reached, settled = onlyConsistent(sites, found, key.line, len(sources))
		}
		for index, source := range sources {
			result := assignment{unmatched: shortfall(len(sources), len(found))}
			if settled {
				result = assignment{site: reached[index].site}
			}
			assigned[assignmentKey{class: key.class, line: key.line, site: source}] = result
		}
	}
	uses := map[int]int{}
	for _, result := range assigned {
		if result.unmatched == nil {
			uses[result.site]++
		}
	}
	for key, result := range assigned {
		if result.unmatched == nil && uses[result.site] > 1 {
			assigned[key] = assignment{unmatched: ClaimedFromSeveralLines{}}
		}
	}
	return assigned
}

type armKey struct {
	edge kind.EdgeKind
	line cfg.Line
}

func (s *site) tests(edge kind.EdgeKind) bool {
	return s.edges == nil || slices.Contains(s.edges, edge)
}

func (s *site) testsOnce() bool {
	return s.edges != nil || len(s.claims) == 1
}

func assignArms(sites []site, outcomes []OutcomeRef) map[OutcomeRef]assignment {
	groups := map[armKey][]cfg.OpIndex{}
	for _, outcome := range outcomes {
		if class, fromSource := classOf(outcome.Kind); fromSource && class.testsArms() {
			key := armKey{edge: outcome.Kind, line: outcome.Line}
			groups[key] = append(groups[key], outcome.Site)
		}
	}
	assigned := map[OutcomeRef]assignment{}
	for key, sources := range groups {
		slices.Sort(sources)
		sources = slices.Compact(sources)
		claiming := candidates(sites, armsSite, key.line)
		found := slices.DeleteFunc(slices.Clone(claiming), func(c candidate) bool { return !sites[c.site].tests(key.edge) })
		if len(found) == 0 {
			found = claiming
		}
		for index, source := range sources {
			assigned[OutcomeRef{Site: source, Kind: key.edge, Line: key.line}] = assignArm(sites, found, index, len(sources))
		}
	}
	return assigned
}

func assignArm(sites []site, found []candidate, index, sources int) assignment {
	reached, settled := present(found, sources)
	if settled && !slices.ContainsFunc(reached, func(c candidate) bool { return !sites[c.site].testsOnce() }) {
		return assignment{site: reached[index].site}
	}
	otherConstruct := func(c candidate) bool { return sites[c.site].construct != sites[found[0].site].construct }
	if len(found) > 0 && !slices.ContainsFunc(found, otherConstruct) {
		return assignment{site: found[0].site}
	}
	return assignment{unmatched: shortfall(sources, len(found))}
}

func newMatching(constructs []Construct, sites []site, outcomes []OutcomeRef) Matching {
	assigned := assignOrdinals(sites, outcomes)
	arms := assignArms(sites, outcomes)
	matched := make([]MatchedOutcome, len(outcomes))
	for index, outcome := range outcomes {
		matched[index] = MatchedOutcome{Outcome: outcome}
		class, fromSource := classOf(outcome.Kind)
		var result assignment
		switch {
		case !fromSource:
			result = assignment{unmatched: NotFromSource{}}
		case class.testsArms():
			result = arms[outcome]
		default:
			var found bool
			result, found = assigned[assignmentKey{class: class, line: outcome.Line, site: outcome.Site}]
			if !found {
				result = assignment{unmatched: NoConstruct{}}
			}
		}
		if result.unmatched != nil {
			matched[index].unmatched = result.unmatched
			continue
		}
		chosen := &sites[result.site]
		construct, found := find(constructs, chosen.construct)
		if !found {
			matched[index].unmatched = NoConstruct{}
			continue
		}
		if !chosen.tests(outcome.Kind) {
			matched[index].unmatched = construct.mismatch()
			continue
		}
		location, reason := construct.resolve(chosen.detail, outcome.Kind)
		if reason != nil {
			matched[index].unmatched = reason
			continue
		}
		matched[index].location = location
		matched[index].Outcome.Kind = location.Outcome
	}
	return Matching{outcomes: matched}
}

func (m *Matching) Outcomes() []MatchedOutcome {
	return m.outcomes
}

func (m *Matching) Unmatched() []MatchedOutcome {
	var unmatched []MatchedOutcome
	for _, outcome := range m.outcomes {
		if outcome.unmatched != nil {
			unmatched = append(unmatched, outcome)
		}
	}
	return unmatched
}

func (m *Matching) Location(site cfg.OpIndex, edge kind.EdgeKind) (Location, Unmatched, bool) {
	for _, matched := range m.outcomes {
		if matched.Outcome.Site == site && matched.Outcome.Kind == edge {
			return matched.location, matched.unmatched, true
		}
	}
	return Location{}, nil, false
}

func (m *Matching) LoopKind(planned *plan.Plan, loop *plan.LoopSite) (kind.LoopKind, bool) {
	back, found := planned.Outcome(loop.Test.BackOutcome())
	if !found {
		return 0, false
	}
	location, unmatched, found := m.Location(back.Site, kind.LoopBack)
	if !found || unmatched != nil {
		return 0, false
	}
	return location.Construct.LoopKind()
}
