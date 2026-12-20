package syntax

import (
	"slices"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/plan"
)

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

func (class siteClass) claimsWhole() bool {
	return class == armsSite
}

type site struct {
	class     siteClass
	claim     []lineRange
	construct constructID
	detail    detail
}

func (s *site) claims(class siteClass, line cfg.Line) bool {
	if s.class != class {
		return false
	}
	for _, claimed := range s.claim {
		if claimed.contains(line) {
			return true
		}
	}
	return false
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

func candidates(sites []site, class siteClass, line cfg.Line) []int {
	var found []int
	for index := range sites {
		if sites[index].claims(class, line) {
			found = append(found, index)
		}
	}
	return found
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
		if !fromSource || class.claimsWhole() {
			continue
		}
		key := groupKey{class: class, line: outcome.Line}
		groups[key] = append(groups[key], outcome.Site)
	}
	return groups
}

func assignOrdinals(sites []site, outcomes []OutcomeRef) map[assignmentKey]assignment {
	assigned := map[assignmentKey]assignment{}
	for key, sources := range groupOrdinals(outcomes) {
		slices.Sort(sources)
		sources = slices.Compact(sources)
		found := candidates(sites, key.class, key.line)
		for index, source := range sources {
			result := assignment{unmatched: shortfall(len(sources), len(found))}
			if len(found) == len(sources) {
				result = assignment{site: found[index]}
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

func assignWhole(sites []site, class siteClass, outcome OutcomeRef) assignment {
	found := candidates(sites, class, outcome.Line)
	if len(found) == 1 {
		return assignment{site: found[0]}
	}
	return assignment{unmatched: shortfall(1, len(found))}
}

func newMatching(constructs []Construct, sites []site, outcomes []OutcomeRef) Matching {
	assigned := assignOrdinals(sites, outcomes)
	matched := make([]MatchedOutcome, len(outcomes))
	for index, outcome := range outcomes {
		matched[index] = MatchedOutcome{Outcome: outcome}
		class, fromSource := classOf(outcome.Kind)
		var result assignment
		switch {
		case !fromSource:
			result = assignment{unmatched: NotFromSource{}}
		case class.claimsWhole():
			result = assignWhole(sites, class, outcome)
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
		matched[index].location, matched[index].unmatched = construct.resolve(chosen.detail, outcome.Kind)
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
