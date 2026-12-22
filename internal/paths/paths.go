package paths

import (
	"maps"
	"math/big"

	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/syntax"
)

type Impossible struct {
	Outcomes map[report.OutcomeID]bool
	NonEmpty map[report.LoopID]bool
	Ends     map[uint32]bool
}

type Function struct {
	recorded *report.Paths
	probes   map[report.OutcomeID]report.OutcomeProbe
	loops    map[report.OutcomeID]report.LoopID
	effects  map[report.OutcomeID]effect
	regions  map[report.OutcomeID]uint32
	initial  subjects
}

type Coverage struct {
	Taken    int64
	Feasible *big.Int
	Exact    bool
	Untaken  [][]report.OutcomeProbe
	Gaps     []report.PathGap
}

func (f *File) Function(source *syntax.FunctionSource, coverage report.Function) (*Function, error) {
	function := &Function{
		recorded: coverage.Paths,
		probes:   map[report.OutcomeID]report.OutcomeProbe{},
		loops:    map[report.OutcomeID]report.LoopID{},
		effects:  map[report.OutcomeID]effect{},
		regions:  map[report.OutcomeID]uint32{},
	}
	declared, err := f.declaration(source)
	if err != nil {
		return nil, err
	}
	outcomes := coverage.Outcomes.Items()
	refs := make([]syntax.OutcomeRef, len(outcomes))
	for index, outcome := range outcomes {
		probe := outcome.Probe()
		function.probes[probe.ID] = probe
		refs[index] = syntax.OutcomeRef{Site: probe.Site, Kind: probe.Kind.Get(), Line: probe.Line}
	}
	loopAt := map[uint32]report.LoopID{}
	for _, looped := range coverage.Loops.Items() {
		loopAt[uint32(looped.Probe().Site)] = looped.Probe().ID
	}
	known := newDecisions(newScope(f, declared), declared.node)
	matching := source.MatchOutcomes(refs)
	var asked []judged
	selecting := map[*syntax.Construct][]judged{}
	for index, matched := range matching.Outcomes() {
		id, edge := outcomes[index].Probe().ID, matched.Outcome.Kind
		if edge.IsLoop() {
			if loop, measured := loopAt[uint32(matched.Outcome.Site)]; measured {
				function.loops[id] = loop
			}
		}
		function.effects[id] = effect{iterates: edge.IsLoop()}
		if location, unmatched := matched.Location(); unmatched == nil {
			if construct, found := source.Construct(location); found {
				each := judged{outcome: id, site: matched.Outcome.Site, edge: edge, construct: construct}
				asked = append(asked, each)
				if construct.Kind() == syntax.Match || construct.Kind() == syntax.Switch {
					selecting[construct] = append(selecting[construct], each)
				}
			}
		}
	}
	selected := map[report.OutcomeID][]assertion{}
	for construct, among := range selecting {
		maps.Copy(selected, known.selected(construct, among))
	}
	for _, each := range asked {
		result := function.effects[each.outcome]
		result.asserts = append(selected[each.outcome], known.asserts(each)...)
		var entered region
		entered, result.moves = known.follows(each)
		if entered.ends > 0 && !entered.exits {
			function.regions[each.outcome] = entered.ends
		}
		function.effects[each.outcome] = result
	}
	function.initial = known.conditions.initial
	return function, nil
}

func (f *Function) Ends() []uint32 {
	ends := make([]uint32, 0, len(f.regions))
	for _, end := range f.regions {
		ends = append(ends, end)
	}
	return ends
}

func (f *Function) ruled(impossible Impossible) map[report.OutcomeID]effect {
	effects := make(map[report.OutcomeID]effect, len(f.effects))
	for id, known := range f.effects {
		end, enters := f.regions[id]
		known.dead = impossible.Outcomes[id] || enters && impossible.Ends[end]
		if loop, looped := f.loops[id]; looped && impossible.NonEmpty[loop] {
			switch f.probes[id].Kind.Get() {
			case kind.LoopBack:
				known.enters = int(loop) + 1
			case kind.LoopExit:
				known.requires = int(loop) + 1
			}
		}
		effects[id] = known
	}
	return effects
}

func (f *Function) described(path report.PathKey) []report.OutcomeProbe {
	decisions := make([]report.OutcomeProbe, len(path.Outcomes))
	for index, id := range path.Outcomes {
		decisions[index] = f.probes[id]
	}
	return decisions
}

func (f *Function) Judge(impossible Impossible, limit int) (Coverage, error) {
	coverage := Coverage{Gaps: f.recorded.Gaps()}
	graph, drawn := f.recorded.Graph()
	if !drawn {
		return coverage, nil
	}
	s := newSearch(graph, f.ruled(impossible), f.initial)
	entries := make([]*trie, len(graph.Entries()))
	for index := range entries {
		entries[index] = &trie{}
	}
	for _, path := range f.recorded.Taken() {
		if !s.feasible(path.Key) {
			return Coverage{}, &ContradictionError{Path: path.Key}
		}
		entries[path.Key.Entry].add(path.Key.Outcomes)
		coverage.Taken++
	}
	coverage.Feasible, coverage.Exact = s.total()
	if !coverage.Exact {
		coverage.Feasible = upperBound(graph, s.effects)
	}
	for _, path := range s.untaken(entries, limit) {
		coverage.Untaken = append(coverage.Untaken, f.described(path))
	}
	return coverage, nil
}

func upperBound(graph *report.PathGraph, effects map[report.OutcomeID]effect) *big.Int {
	dead := make(map[report.OutcomeID]effect, len(effects))
	for id, known := range effects {
		dead[id] = effect{dead: known.dead}
	}
	bound, _ := newSearch(graph, dead, nil).total()
	return bound
}
