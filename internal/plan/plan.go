package plan

import (
	"cmp"
	"math"
	"slices"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/report"
)

type Branch uint8

const (
	Target Branch = iota
	Fallthrough
	Table
)

type Origin interface {
	Entered() cfg.BlockID
	origin()
}

type EdgeOrigin struct {
	From   cfg.BlockID
	To     cfg.BlockID
	Branch Branch
}

type FinallyEntry struct {
	Block cfg.BlockID
}

func (o EdgeOrigin) Entered() cfg.BlockID {
	return o.To
}

func (o FinallyEntry) Entered() cfg.BlockID {
	return o.Block
}

func (EdgeOrigin) origin()   {}
func (FinallyEntry) origin() {}

type OutcomeSite struct {
	ID     report.OutcomeID
	Site   cfg.OpIndex
	Kind   kind.EdgeKind
	Line   cfg.Line
	Origin Origin
}

type LoopTest interface {
	Shape() cfg.LoopShape
	BackOutcome() report.OutcomeID
}

type ForeachTest struct {
	Skip report.OutcomeID
	Back report.OutcomeID
	Exit report.OutcomeID
}

type PreTest struct {
	Test    cfg.BlockID
	Back    report.OutcomeID
	Exit    report.OutcomeID
	Entries []cfg.BlockID
}

type PostTest struct {
	Test cfg.BlockID
	Back report.OutcomeID
}

func (ForeachTest) Shape() cfg.LoopShape {
	return cfg.Foreach
}

func (PreTest) Shape() cfg.LoopShape {
	return cfg.PreTest
}

func (PostTest) Shape() cfg.LoopShape {
	return cfg.PostTest
}

func (t ForeachTest) BackOutcome() report.OutcomeID {
	return t.Back
}

func (t PreTest) BackOutcome() report.OutcomeID {
	return t.Back
}

func (t PostTest) BackOutcome() report.OutcomeID {
	return t.Back
}

type LoopSite struct {
	ID     report.LoopID
	Header cfg.BlockID
	Line   cfg.Line
	Test   LoopTest
}

type OpSpan struct {
	Start cfg.OpIndex
	End   cfg.OpIndex
}

func (s OpSpan) Contains(op cfg.OpIndex) bool {
	return s.Start <= op && op < s.End
}

type framelessCall struct {
	fallback  OpSpan
	frameless OpSpan
}

type Plan struct {
	outcomes  []OutcomeSite
	twins     []OutcomeSite
	fallbacks []OpSpan
	loops     []LoopSite
}

func isTable(opcode cfg.Opcode) bool {
	return opcode == cfg.OpcodeMatch || opcode == cfg.OpcodeSwitchLong || opcode == cfg.OpcodeSwitchString
}

func nextBlock(from cfg.BlockID) (cfg.BlockID, bool) {
	return from + 1, from < math.MaxUint32
}

func branch(function *cfg.Function, edge cfg.Edge, opcode cfg.Opcode) Branch {
	if isTable(opcode) {
		return Table
	}
	next, exists := nextBlock(edge.From)
	if opcode == cfg.OpcodeJmp || !exists || edge.To != next {
		return Target
	}
	if len(function.EdgesBetween(edge.From, edge.To)) < 2 {
		return Fallthrough
	}
	if fallthroughKind, found := cfg.OpcodeEdgeKind(opcode, cfg.SuccessorFallthrough); found && fallthroughKind == edge.Kind {
		return Fallthrough
	}
	return Target
}

type incoming []cfg.Edge

func incomingOf(function *cfg.Function) incoming {
	if len(function.Loops()) == 0 {
		return nil
	}
	edges := slices.Clone(function.Edges())
	slices.SortFunc(edges, func(a, b cfg.Edge) int {
		return cmp.Or(cmp.Compare(a.To, b.To), cmp.Compare(a.From, b.From), cmp.Compare(a.Kind, b.Kind))
	})
	return edges
}

func (in incoming) into(to cfg.BlockID) []cfg.Edge {
	first, _ := slices.BinarySearchFunc(in, to, func(edge cfg.Edge, target cfg.BlockID) int {
		return cmp.Compare(edge.To, target)
	})
	last := first
	for last < len(in) && in[last].To == to {
		last++
	}
	return in[first:last]
}

type draft struct {
	site   cfg.OpIndex
	kind   kind.EdgeKind
	line   cfg.Line
	origin Origin
}

type draftShape struct {
	kind   kind.EdgeKind
	branch Branch
	edge   bool
}

func (d draft) shape() draftShape {
	if edge, isEdge := d.origin.(EdgeOrigin); isEdge {
		return draftShape{kind: d.kind, branch: edge.Branch, edge: true}
	}
	return draftShape{kind: d.kind}
}

func (d draft) outcome(id report.OutcomeID) OutcomeSite {
	return OutcomeSite{ID: id, Site: d.site, Kind: d.kind, Line: d.line, Origin: d.origin}
}

func compareDrafts(a, b draft) int {
	return cmp.Or(cmp.Compare(a.site, b.site), cmp.Compare(a.origin.Entered(), b.origin.Entered()), cmp.Compare(a.kind, b.kind))
}

func edgeDraft(function *cfg.Function, edge cfg.Edge) (draft, bool) {
	if !edge.Kind.IsOutcome() {
		return draft{}, false
	}
	block, found := function.Block(edge.From)
	if !found {
		return draft{}, false
	}
	ops := block.Ops()
	terminator := ops[len(ops)-1]
	return draft{
		site:   block.OpEnd(),
		kind:   edge.Kind,
		line:   terminator.Line,
		origin: EdgeOrigin{From: edge.From, To: edge.To, Branch: branch(function, edge, terminator.Opcode)},
	}, true
}

func finallyDraft(block *cfg.Block) (draft, bool) {
	if !block.IsReachable() || !block.Flags().Contains(cfg.BlockFinally) {
		return draft{}, false
	}
	return draft{
		site:   block.OpStart(),
		kind:   kind.FinallyException,
		line:   block.Ops()[0].Line,
		origin: FinallyEntry{Block: block.ID()},
	}, true
}

func findFramelessCall(function *cfg.Function, jump *cfg.Block) (framelessCall, bool) {
	fallbackID, exists := nextBlock(jump.ID())
	if !exists {
		return framelessCall{}, false
	}
	fallback, found := function.Block(fallbackID)
	if !found {
		return framelessCall{}, false
	}
	var frameless *cfg.Block
	for _, edge := range function.EdgesFrom(jump.ID()) {
		if edge.To != fallback.ID() {
			frameless, found = function.Block(edge.To)
			break
		}
	}
	if frameless == nil || !found || frameless.ID() == 0 {
		return framelessCall{}, false
	}
	endJump, found := function.Block(frameless.ID() - 1)
	if !found || endJump.ID() < fallback.ID() {
		return framelessCall{}, false
	}
	if terminator, _ := endJump.Terminator(); terminator != cfg.OpcodeJmp {
		return framelessCall{}, false
	}
	after := function.EdgesFrom(endJump.ID())
	if len(after) != 1 {
		return framelessCall{}, false
	}
	afterBlock, found := function.Block(after[0].To)
	if !found {
		return framelessCall{}, false
	}
	end := afterBlock.OpStart()
	if end <= frameless.OpStart() {
		return framelessCall{}, false
	}
	return framelessCall{
		fallback:  OpSpan{Start: fallback.OpStart(), End: frameless.OpStart()},
		frameless: OpSpan{Start: frameless.OpStart(), End: end},
	}, true
}

func framelessCalls(function *cfg.Function) []framelessCall {
	var calls []framelessCall
	blocks := function.Blocks()
	for index := range blocks {
		block := &blocks[index]
		if terminator, _ := block.Terminator(); terminator != cfg.OpcodeJmpFrameless {
			continue
		}
		if call, found := findFramelessCall(function, block); found {
			calls = append(calls, call)
		}
	}
	return calls
}

func within(drafts []draft, span OpSpan) (int, int) {
	start, _ := slices.BinarySearchFunc(drafts, span.Start, func(d draft, op cfg.OpIndex) int {
		return cmp.Compare(d.site, op)
	})
	end, _ := slices.BinarySearchFunc(drafts, span.End, func(d draft, op cfg.OpIndex) int {
		return cmp.Compare(d.site, op)
	})
	return start, max(end, start)
}

const noTwin = -1

func shapes(drafts []draft) []draftShape {
	found := make([]draftShape, len(drafts))
	for index, d := range drafts {
		found[index] = d.shape()
	}
	return found
}

func twinDrafts(drafts []draft, calls []framelessCall) []int {
	twin := make([]int, len(drafts))
	for index := range twin {
		twin[index] = noTwin
	}
	for _, call := range calls {
		fallbackStart, fallbackEnd := within(drafts, call.fallback)
		framelessStart, framelessEnd := within(drafts, call.frameless)
		if !slices.Equal(shapes(drafts[fallbackStart:fallbackEnd]), shapes(drafts[framelessStart:framelessEnd])) {
			continue
		}
		for offset := range fallbackEnd - fallbackStart {
			twin[fallbackStart+offset] = framelessStart + offset
		}
	}
	return twin
}

func Of(function *cfg.Function) Plan {
	var drafts []draft
	for _, edge := range function.Edges() {
		if found, ok := edgeDraft(function, edge); ok {
			drafts = append(drafts, found)
		}
	}
	blocks := function.Blocks()
	for index := range blocks {
		if found, ok := finallyDraft(&blocks[index]); ok {
			drafts = append(drafts, found)
		}
	}
	slices.SortStableFunc(drafts, compareDrafts)
	calls := framelessCalls(function)
	twin := twinDrafts(drafts, calls)
	ids := make([]report.OutcomeID, len(drafts))
	outcomes := make([]OutcomeSite, 0, len(drafts))
	for index, d := range drafts {
		if twin[index] != noTwin {
			continue
		}
		id := report.OutcomeID(len(outcomes))
		ids[index] = id
		outcomes = append(outcomes, d.outcome(id))
	}
	var twins []OutcomeSite
	for index, d := range drafts {
		if original := twin[index]; original != noTwin && twin[original] == noTwin {
			twins = append(twins, d.outcome(ids[original]))
		}
	}
	fallbacks := make([]OpSpan, len(calls))
	for index, call := range calls {
		fallbacks[index] = call.fallback
	}
	plan := Plan{outcomes: outcomes, twins: twins, fallbacks: fallbacks}
	in := incomingOf(function)
	loops := function.Loops()
	for index := range loops {
		if site, found := plan.loopSite(function, in, &loops[index]); found {
			site.ID = report.LoopID(len(plan.loops))
			plan.loops = append(plan.loops, site)
		}
	}
	return plan
}

func (p *Plan) Outcomes() []OutcomeSite {
	return p.outcomes
}

func (p *Plan) Twins() []OutcomeSite {
	return p.twins
}

func (p *Plan) Fallbacks() []OpSpan {
	return p.fallbacks
}

func (p *Plan) Loops() []LoopSite {
	return p.loops
}

func (p *Plan) Outcome(id report.OutcomeID) (OutcomeSite, bool) {
	if uint64(id) >= uint64(len(p.outcomes)) {
		return OutcomeSite{}, false
	}
	return p.outcomes[id], true
}

func (p *Plan) outcomesFrom(function *cfg.Function, from cfg.BlockID) []OutcomeSite {
	block, found := function.Block(from)
	if !found {
		return nil
	}
	site := block.OpEnd()
	first, _ := slices.BinarySearchFunc(p.outcomes, site, func(outcome OutcomeSite, op cfg.OpIndex) int {
		return cmp.Compare(outcome.Site, op)
	})
	last := first
	for last < len(p.outcomes) && p.outcomes[last].Site == site {
		last++
	}
	return p.outcomes[first:last]
}

func (p *Plan) edgeOutcome(function *cfg.Function, from cfg.BlockID, edgeKind kind.EdgeKind, matches func(cfg.BlockID) bool) (report.OutcomeID, bool) {
	for _, outcome := range p.outcomesFrom(function, from) {
		edge, isEdge := outcome.Origin.(EdgeOrigin)
		if outcome.Kind == edgeKind && isEdge && edge.From == from && matches(edge.To) {
			return outcome.ID, true
		}
	}
	return 0, false
}

func anyTarget(cfg.BlockID) bool {
	return true
}

type members []cfg.BlockID

func (m members) contains(id cfg.BlockID) bool {
	_, found := slices.BinarySearch(m, id)
	return found
}

func (p *Plan) leaves(function *cfg.Function, from cfg.BlockID, loop members) bool {
	for _, outcome := range p.outcomesFrom(function, from) {
		edge, isEdge := outcome.Origin.(EdgeOrigin)
		if outcome.Kind == kind.LoopExit && isEdge && edge.From == from && !loop.contains(edge.To) {
			return true
		}
	}
	return false
}

func (p *Plan) backEdgeTest(function *cfg.Function, loop members) (cfg.BlockID, bool) {
	var test cfg.BlockID
	found := false
	for _, member := range loop {
		for _, outcome := range p.outcomesFrom(function, member) {
			edge, isEdge := outcome.Origin.(EdgeOrigin)
			if !isEdge || outcome.Kind != kind.LoopBack || edge.From != member || !loop.contains(edge.To) || !p.leaves(function, edge.From, loop) {
				continue
			}
			if found && edge.From != test {
				return 0, false
			}
			test, found = edge.From, true
		}
	}
	return test, found
}

func (p *Plan) loopTest(function *cfg.Function, in incoming, header cfg.BlockID, shape cfg.LoopShape, loop members) (LoopTest, bool) {
	switch shape {
	case cfg.Foreach:
		return p.foreachTest(function, in, header)
	case cfg.PreTest:
		return p.preTest(function, in, header, loop)
	case cfg.PostTest:
		return p.postTest(function, header, loop)
	}
	return nil, false
}

func (p *Plan) foreachTest(function *cfg.Function, in incoming, header cfg.BlockID) (LoopTest, bool) {
	enter := slices.IndexFunc(in.into(header), func(edge cfg.Edge) bool { return edge.Kind == kind.LoopEnter })
	if enter < 0 {
		return nil, false
	}
	reset := in.into(header)[enter].From
	skip, foundSkip := p.edgeOutcome(function, reset, kind.LoopSkip, anyTarget)
	back, foundBack := p.edgeOutcome(function, header, kind.LoopBack, anyTarget)
	exit, foundExit := p.edgeOutcome(function, header, kind.LoopExit, anyTarget)
	return ForeachTest{Skip: skip, Back: back, Exit: exit}, foundSkip && foundBack && foundExit
}

func (p *Plan) preTest(function *cfg.Function, in incoming, header cfg.BlockID, loop members) (LoopTest, bool) {
	test, found := p.backEdgeTest(function, loop)
	if !found {
		return nil, false
	}
	var entries []cfg.BlockID
	for _, edge := range in.into(header) {
		if !loop.contains(edge.From) {
			entries = append(entries, edge.From)
		}
	}
	back, foundBack := p.edgeOutcome(function, test, kind.LoopBack, anyTarget)
	exit, foundExit := p.edgeOutcome(function, test, kind.LoopExit, anyTarget)
	return PreTest{Test: test, Back: back, Exit: exit, Entries: entries}, foundBack && foundExit
}

func (p *Plan) postTest(function *cfg.Function, header cfg.BlockID, loop members) (LoopTest, bool) {
	test, found := p.backEdgeTest(function, loop)
	if !found {
		return nil, false
	}
	back, foundBack := p.edgeOutcome(function, test, kind.LoopBack, func(to cfg.BlockID) bool { return to == header })
	return PostTest{Test: test, Back: back}, foundBack
}

func (p *Plan) loopSite(function *cfg.Function, in incoming, loop *cfg.Loop) (LoopSite, bool) {
	header := loop.Header()
	block, found := function.Block(header)
	if !found {
		return LoopSite{}, false
	}
	loopMembers := members(loop.Members())
	slices.Sort(loopMembers)
	test, found := p.loopTest(function, in, header, loop.Kind(), loopMembers)
	if !found {
		return LoopSite{}, false
	}
	return LoopSite{Header: header, Line: block.Ops()[0].Line, Test: test}, true
}
