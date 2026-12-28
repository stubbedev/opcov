package analyzer

import (
	"cmp"
	"math/bits"
	"slices"
	"strings"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/types"
)

type Result struct {
	issues     []Issue
	inspection *inspection
}

func (r Result) Issues() []Issue { return r.issues }

type Variable struct {
	Name     string
	Type     types.Type
	Possibly bool
}

type statementScope struct {
	stmt        ast.NodeID
	vars, paths entryRange
}

type entryRange struct{ first, last uint32 }

type inspection struct {
	tree    *ast.File
	arena   *types.Arena
	types   nodeTypes
	natives []nativeType
	facts   []factedNode
	scopes  []statementScope
	names   []types.TextRef
	vars    []scopeEntry
	paths   []scopeEntry
	calls   []callRange
	callees []calleeRef
}

type calleeRef struct{ class, name types.TextRef }

const nodesPerWord = 32

type typedNodes struct{ typed, before uint32 }

type nodeTypes struct {
	words []typedNodes
	ids   []types.ID
}

func (t *nodeTypes) add(n ast.NodeID, typ types.ID) {
	if n%nodesPerWord == 0 {
		t.words = append(t.words, typedNodes{before: uint32(len(t.ids))})
	}
	if typ != 0 {
		t.words[n/nodesPerWord].typed |= 1 << (n % nodesPerWord)
		t.ids = append(t.ids, typ)
	}
}

func (t *nodeTypes) at(n ast.NodeID) types.ID {
	if int(n/nodesPerWord) >= len(t.words) {
		return 0
	}
	w, bit := t.words[n/nodesPerWord], uint32(1)<<(n%nodesPerWord)
	if w.typed&bit == 0 {
		return 0
	}
	return t.ids[w.before+uint32(bits.OnesCount32(w.typed&(bit-1)))]
}

type nativeType struct {
	node ast.NodeID
	typ  types.ID
}

type factedNode struct {
	node ast.NodeID
	fact nodeFact
}

const (
	possiblyBit    = 1
	entryNameShift = 1
)

type scopeEntry struct {
	named uint32
	typ   types.ID
}

func entryOf(name uint32, typ types.ID, possibly bool) scopeEntry {
	e := scopeEntry{named: name << entryNameShift, typ: typ}
	if possibly {
		e.named |= possiblyBit
	}
	return e
}

func (e scopeEntry) name() uint32 { return e.named >> entryNameShift }

func (e scopeEntry) possibly() bool { return e.named&possiblyBit != 0 }

type recordedNode struct {
	typ, native types.ID
	fact        nodeFact
}

type recorder struct {
	inspection
	nodes   []recordedNode
	imports types.Importer
	nameIDs map[string]uint32
	sites   []resolution
	places  []int32
	passes  uint32
	user    uint32
	use     traitUse
	staged  *types.Arena
	texts   []issueTexts
	held    []variable
}

type issueTexts struct{ name, class, subject types.TextRef }

func (in *recorder) begin(tree *ast.File, from, dst *types.Arena) {
	to := dst
	if dst.Empty() {
		to = in.staged
	}
	in.tree, in.arena = tree, to
	in.nodes = slices.Grow(in.nodes[:0], tree.NumNodes())[:tree.NumNodes()]
	clear(in.nodes)
	in.imports.Reset(from, to)
}

func (in *recorder) finish(issues []Issue, dst *types.Arena) Result {
	in.finishScopes()
	in.finishCalls()
	in.finishNodes()
	issues = slices.Clone(issues)
	for i := range issues {
		in.keepIssue(&issues[i])
	}
	if in.arena != dst {
		dst.Adopt(in.arena)
		in.arena = dst
	}
	for i := range issues {
		in.bindIssue(&issues[i], in.texts[i])
	}
	return Result{issues: issues, inspection: in.packed()}
}

func (in *inspection) packed() *inspection {
	kept := &inspection{tree: in.tree, arena: in.arena}
	rest := packed.Block(in.size())
	rest = packed.Move(&kept.types.words, rest, in.types.words)
	rest = packed.Move(&kept.types.ids, rest, in.types.ids)
	rest = packed.Move(&kept.natives, rest, in.natives)
	rest = packed.Move(&kept.facts, rest, in.facts)
	rest = packed.Move(&kept.scopes, rest, in.scopes)
	rest = packed.Move(&kept.names, rest, in.names)
	rest = packed.Move(&kept.vars, rest, in.vars)
	rest = packed.Move(&kept.paths, rest, in.paths)
	rest = packed.Move(&kept.calls, rest, in.calls)
	packed.Move(&kept.callees, rest, in.callees)
	return kept
}

func (in *inspection) size() int {
	return len(memory.BorrowBytes(in.types.words)) + len(memory.BorrowBytes(in.types.ids)) + len(memory.BorrowBytes(in.natives)) + len(memory.BorrowBytes(in.facts)) +
		len(memory.BorrowBytes(in.scopes)) + len(memory.BorrowBytes(in.names)) + len(memory.BorrowBytes(in.vars)) + len(memory.BorrowBytes(in.paths)) +
		len(memory.BorrowBytes(in.calls)) + len(memory.BorrowBytes(in.callees))
}

func (in *recorder) finishNodes() {
	for i, n := range in.nodes {
		in.types.add(ast.NodeID(i), n.typ)
		if n.native != n.typ {
			in.natives = append(in.natives, nativeType{node: ast.NodeID(i), typ: n.native})
		}
		if fact := n.fact &^ factEvaluated; fact != 0 {
			in.facts = append(in.facts, factedNode{node: ast.NodeID(i), fact: fact})
		}
	}
}

func (in *recorder) release() {
	clear(in.sites)
	clear(in.nameIDs)
	in.imports.Reset(nil, nil)
	in.staged.Reset()
	in.nodes, in.texts = packed.Emptied(in.nodes), in.texts[:0]
	in.inspection = inspection{types: nodeTypes{words: in.types.words[:0], ids: in.types.ids[:0]}, natives: in.natives[:0], facts: in.facts[:0], scopes: in.scopes[:0], names: in.names[:0], vars: in.vars[:0], paths: in.paths[:0], calls: in.calls[:0], callees: in.callees[:0]}
	in.sites, in.passes = in.sites[:0], 0
}

func (in *recorder) keepIssue(i *Issue) {
	in.texts = append(in.texts, issueTexts{name: in.arena.Intern(i.name), class: in.arena.Intern(i.subject.class), subject: in.arena.Intern(i.subject.name)})
	i.subject.value = in.imports.Import(i.subject.value)
	for t := range i.types {
		i.types[t] = in.imports.Import(i.types[t])
	}
}

func (in *recorder) bindIssue(i *Issue, texts issueTexts) {
	i.name = in.arena.TextAt(texts.name)
	i.subject = subject{class: in.arena.TextAt(texts.class), name: in.arena.TextAt(texts.subject), value: in.typ(i.subject.value.ID())}
	for t := range i.types {
		i.types[t] = in.typ(i.types[t].ID())
	}
}

type calleeSite struct {
	node ast.NodeID
	pass uint32
	user uint32
}

type calleeFrame struct {
	site    calleeSite
	sources nativeSources
}

type resolution struct {
	site   calleeSite
	callee Callee
}

type callRange struct {
	node        ast.NodeID
	first, last uint32
}

func (a *Analyzer) enterCallee(n ast.NodeID) calleeFrame {
	outer := calleeFrame{site: a.calleeSite, sources: a.enterSources()}
	if a.rec != nil {
		a.rec.passes++
		a.calleeSite = calleeSite{node: n, pass: a.rec.passes, user: a.rec.user}
		a.rec.sites = append(a.rec.sites, resolution{site: a.calleeSite})
	}
	return outer
}

func (a *Analyzer) leaveCallee(outer calleeFrame) {
	a.calleeSite = outer.site
	a.leaveSources(outer.sources)
}

func (a *Analyzer) noteCallee(c Callee) {
	a.sources.resolved++
	if a.rec != nil {
		a.rec.sites = append(a.rec.sites, resolution{site: a.calleeSite, callee: c})
	}
}

func (in *recorder) finishCalls() {
	slices.SortStableFunc(in.sites, func(x, y resolution) int {
		return cmp.Or(cmp.Compare(x.site.node, y.site.node), cmp.Compare(x.site.pass, y.site.pass))
	})
	for end := len(in.sites); end > 0; {
		node := in.sites[end-1].site.node
		first := uint32(len(in.callees))
		for end > 0 && in.sites[end-1].site.node == node {
			latest := in.sites[end-1].site
			start := end - 1
			for start > 0 && in.sites[start-1].site == latest {
				start--
			}
			in.addCallees(in.sites[start:end], first)
			for end = start; end > 0 && in.sites[end-1].site.node == node && in.sites[end-1].site.user == latest.user; end-- {
			}
		}
		if last := uint32(len(in.callees)); last > first {
			in.calls = append(in.calls, callRange{node: node, first: first, last: last})
		}
	}
	slices.Reverse(in.calls)
}

func (in *recorder) addCallees(sites []resolution, first uint32) {
	for _, r := range sites {
		if r.callee != (Callee{}) && !slices.ContainsFunc(in.callees[first:], func(c calleeRef) bool { return in.callee(c) == r.callee }) {
			in.callees = append(in.callees, calleeRef{class: in.arena.Intern(r.callee.Class), name: in.arena.Intern(r.callee.Name)})
		}
	}
}

type nodeFact uint8

const (
	factOffsetExists nodeFact = 1 << iota
	factOffsetMissable
	factEnforced
	factDocumented
	factEvaluated
)

func (in *recorder) entered(n ast.NodeID) {
	if fact := &in.nodes[n].fact; *fact&factEvaluated == 0 {
		*fact = factEvaluated
	}
}

func (in *recorder) evaluated(e ast.Expr, t valued) {
	in.entered(e.ID())
	in.expr(e, t)
}

func (in *recorder) reevaluated(e ast.Expr, t valued) {
	if in.nodes[e.ID()].fact&factEvaluated == 0 {
		in.expr(e, t)
	}
}

func (in *recorder) expr(e ast.Expr, t valued) {
	n := &in.nodes[e.ID()]
	n.typ = in.imports.Import(t.typ).ID()
	switch {
	case t.certain():
		n.native = n.typ
	case t.native.IsNil():
		n.native = in.arena.Mixed(types.MixedAny).ID()
	default:
		n.native = in.imports.Import(t.native).ID()
	}
}

func (a *Analyzer) noteFact(e ast.Expr, yes, no nodeFact, holds bool) {
	if a.quiet == 0 {
		a.rec.entered(e.ID())
	} else if a.rec.nodes[e.ID()].fact&factEvaluated != 0 {
		return
	}
	a.rec.note(e.ID(), yes, no, holds)
}

func (in *recorder) note(n ast.NodeID, yes, no nodeFact, holds bool) {
	if holds {
		in.nodes[n].fact |= yes
		return
	}
	in.nodes[n].fact |= no
}

func (r Result) holds(n ast.NodeID, yes, no nodeFact) bool {
	if r.inspection == nil {
		return false
	}
	facts := r.inspection.facts
	i, ok := slices.BinarySearchFunc(facts, n, func(f factedNode, id ast.NodeID) int { return cmp.Compare(f.node, id) })
	if !ok {
		return false
	}
	f := facts[i].fact
	return f&yes != 0 && f&no == 0
}

func (r Result) OffsetExists(n ast.NodeID) bool {
	return r.holds(n, factOffsetExists, factOffsetMissable)
}

func (r Result) Enforced(n ast.NodeID) bool { return r.holds(n, factEnforced, factDocumented) }

func (in *recorder) stmt(st ast.Stmt, s *scope) {
	var vars, paths entryRange
	if n := len(in.scopes); n > 0 {
		vars, paths = in.scopes[n-1].vars, in.scopes[n-1].paths
	}
	in.vars, vars = in.recordEntries(in.vars, vars, s.vars, inspectedLocal)
	held := s.vars
	if len(s.setters) > 0 {
		in.held = s.appendHeldPaths(in.held[:0])
		held = in.held
	}
	in.paths, paths = in.recordEntries(in.paths, paths, held, inspectedPath)
	in.scopes = append(in.scopes, statementScope{stmt: st.ID(), vars: vars, paths: paths})
}

func inspectedLocal(v variable) bool { return !v.path }

func inspectedPath(v variable) bool {
	return v.path && v.name != extractedKey && v.name != bufferKey && !strings.HasPrefix(v.name, referenceWrittenKey) && !survivesJoin(v.name) && !isConstantKey(v.name) && !isExclusionKey(v.name)
}

func (in *recorder) recordEntries(entries []scopeEntry, previous entryRange, vars []variable, keep func(variable) bool) ([]scopeEntry, entryRange) {
	end := uint32(len(entries))
	first, shared := end, uint32(0)
	if previous.last == end {
		first = previous.first
	}
	for _, v := range vars {
		if !keep(v) {
			continue
		}
		item := entryOf(in.name(v.name), in.imports.Import(v.typ).ID(), v.maybe)
		if first+shared < end {
			if entries[first+shared] == item {
				shared++
				continue
			}
			entries = append(entries, entries[first:first+shared]...)
			first, end = end, end+shared
		}
		entries = append(entries, item)
	}
	last := uint32(len(entries))
	if first+shared < end {
		last = first + shared
	}
	return entries, entryRange{first: first, last: last}
}

func (in *recorder) name(name string) uint32 {
	if id, ok := in.nameIDs[name]; ok {
		return id
	}
	if in.nameIDs == nil {
		in.nameIDs = map[string]uint32{}
	}
	id := uint32(len(in.names))
	in.names, in.nameIDs[name] = append(in.names, in.arena.Intern(name)), id
	return id
}

func (in *recorder) finishScopes() {
	in.scopes = latestScopes(in.scopes)
	in.vars = in.reachable(in.vars, func(s *statementScope) *entryRange { return &s.vars })
	in.paths = in.reachable(in.paths, func(s *statementScope) *entryRange { return &s.paths })
}

func (in *recorder) reachable(entries []scopeEntry, span func(*statementScope) *entryRange) []scopeEntry {
	in.places = slices.Grow(in.places[:0], len(entries)+1)[:len(entries)+1]
	clear(in.places)
	for i := range in.scopes {
		r := span(&in.scopes[i])
		in.places[r.first]++
		in.places[r.last]--
	}
	kept, covering := entries[:0], int32(0)
	for at, e := range entries {
		covering += in.places[at]
		in.places[at] = int32(len(kept))
		if covering > 0 {
			kept = append(kept, e)
		}
	}
	in.places[len(entries)] = int32(len(kept))
	for i := range in.scopes {
		r := span(&in.scopes[i])
		r.first, r.last = uint32(in.places[r.first]), uint32(in.places[r.last])
	}
	return kept
}

func (r Result) Callees(n ast.NodeID) []Callee {
	if r.inspection == nil {
		return nil
	}
	calls := r.inspection.calls
	i, ok := slices.BinarySearchFunc(calls, n, func(c callRange, id ast.NodeID) int { return cmp.Compare(c.node, id) })
	if !ok {
		return nil
	}
	callees := make([]Callee, 0, calls[i].last-calls[i].first)
	for _, c := range r.inspection.callees[calls[i].first:calls[i].last] {
		callees = append(callees, r.inspection.callee(c))
	}
	return callees
}

func (in *inspection) callee(c calleeRef) Callee {
	return Callee{Class: in.arena.TextAt(c.class), Name: in.arena.TextAt(c.name)}
}

func (r Result) TypeOf(n ast.NodeID) types.Type {
	if r.inspection == nil {
		return types.Type{}
	}
	return r.inspection.typeOf(n)
}

func (r Result) NativeTypeOf(n ast.NodeID) types.Type {
	if r.inspection == nil {
		return types.Type{}
	}
	natives := r.inspection.natives
	i, ok := slices.BinarySearchFunc(natives, n, func(t nativeType, id ast.NodeID) int { return cmp.Compare(t.node, id) })
	if !ok {
		return r.inspection.typeOf(n)
	}
	return r.inspection.typ(natives[i].typ)
}

func (in *inspection) typeOf(n ast.NodeID) types.Type {
	return in.typ(in.types.at(n))
}

func (in *inspection) typ(id types.ID) types.Type {
	if id == 0 {
		return types.Type{}
	}
	return in.arena.Type(id)
}

func (r Result) TypeAt(offset uint32) (ast.Node, types.Type) {
	var found ast.Node
	var t types.Type
	r.innermost(offset, func(n ast.Node) {
		if typ := r.TypeOf(n.ID()); !typ.IsNil() {
			found, t = n, typ
		}
	})
	return found, t
}

func (r Result) Variables(stmt ast.NodeID) ([]Variable, bool) {
	s, ok := r.scope(stmt)
	if !ok {
		return nil, false
	}
	return r.inspection.variables(r.inspection.vars, s.vars), true
}

func (r Result) Paths(stmt ast.NodeID) ([]Variable, bool) {
	s, ok := r.scope(stmt)
	if !ok {
		return nil, false
	}
	return r.inspection.variables(r.inspection.paths, s.paths), true
}

func (r Result) scope(stmt ast.NodeID) (statementScope, bool) {
	if r.inspection == nil {
		return statementScope{}, false
	}
	scopes := r.inspection.scopes
	i, ok := slices.BinarySearchFunc(scopes, stmt, func(s statementScope, id ast.NodeID) int { return cmp.Compare(s.stmt, id) })
	if !ok {
		return statementScope{}, false
	}
	return scopes[i], true
}

func (in *inspection) variables(entries []scopeEntry, span entryRange) []Variable {
	vars := make([]Variable, 0, span.last-span.first)
	for _, e := range entries[span.first:span.last] {
		vars = append(vars, Variable{Name: in.arena.TextAt(in.names[e.name()]), Type: in.typ(e.typ), Possibly: e.possibly()})
	}
	return vars
}

func (r Result) VariablesAt(offset uint32) []Variable {
	var at statementScope
	r.innermost(offset, func(n ast.Node) {
		if s, ok := r.scope(n.ID()); ok {
			at = s
		}
	})
	if r.inspection == nil {
		return nil
	}
	return r.inspection.variables(r.inspection.vars, at.vars)
}

func (r Result) innermost(offset uint32, visit func(ast.Node)) {
	if r.inspection == nil {
		return
	}
	ast.Walk(r.inspection.tree.Program(), func(n ast.Node) bool {
		span := n.Span()
		if offset < span.Start || offset >= span.End {
			return false
		}
		visit(n)
		return true
	})
}
