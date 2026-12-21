package graph

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	version      = 1
	scriptPrefix = "script "
	scriptKind   = "script"
	errUnknown   = "the use search returned a use of %q, which names no member it searched for"
)

type NodeID struct {
	member target.Target
	script string
}

func memberNode(t target.Target) NodeID { return NodeID{member: t} }

func scriptNode(path string) NodeID { return NodeID{script: path} }

func (id NodeID) isScript() bool { return id.script != "" }

func (id NodeID) String() string {
	if id.isScript() {
		return scriptPrefix + id.script
	}
	return id.member.String()
}

func (id NodeID) kind() string {
	if id.isScript() {
		return scriptKind
	}
	return id.member.Kind.String()
}

func (id NodeID) MarshalJSON() ([]byte, error) { return json.Marshal(id.String()) }

func (id NodeID) compare(other NodeID) int {
	if id.isScript() != other.isScript() {
		if id.isScript() {
			return 1
		}
		return -1
	}
	return cmp.Or(id.member.Compare(other.member), cmp.Compare(id.script, other.script))
}

type Location struct {
	Path  string `json:"path"`
	First uint32 `json:"first"`
	Last  uint32 `json:"last"`
}

func locationOf(m index.Member) Location { return Location{Path: m.Path, First: m.First, Last: m.Last} }

type Site struct {
	Path string `json:"path"`
	Line uint32 `json:"line"`
}

func compareSites(a, b Site) int {
	return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line))
}

type edgeKey struct {
	from, to NodeID
	via      string
}

func compareEdgeKeys(a, b edgeKey) int {
	return cmp.Or(a.from.compare(b.from), a.to.compare(b.to), cmp.Compare(a.via, b.via))
}

type calls struct {
	sites         map[Site]bool
	inChangedCode bool
	resolution    target.Resolution
}

func (c *calls) listed() []Site {
	if c == nil {
		return []Site{}
	}
	return slices.SortedFunc(maps.Keys(c.sites), compareSites)
}

type reached struct {
	location Location
	depth    uint32
}

type label struct {
	from NodeID
	used string
}

type Revision struct {
	Index    *index.Index
	Searcher *consumers.Searcher
	Changes  []changes.File
}

type Error struct{ Used string }

func (e *Error) Error() string { return fmt.Sprintf(errUnknown, e.Used) }

type frontier struct {
	searched map[string]NodeID
	pending  []target.Target
}

func (f *frontier) search(t target.Target, id NodeID) {
	name := t.String()
	if _, ok := f.searched[name]; ok {
		return
	}
	f.searched[name] = id
	f.pending = append(f.pending, t)
}

type side struct {
	revision       Revision
	hunks          map[NodeID]consumers.Hunks
	lines          consumers.ChangedLines
	keys           map[NodeID]consumers.Keys
	paths          map[string]bool
	files          map[string]index.Members
	declared       map[NodeID]Location
	reached        map[NodeID]reached
	touched        map[NodeID]bool
	edges          map[edgeKey]*calls
	untyped        []consumers.Untyped
	unresolvedUses map[consumers.UnresolvedUse]bool
	chains         *consumers.Chains
	labels         map[label]edgeKey
	resolved       map[string]consumers.Chained
}

func newSide(r Revision) *side {
	return &side{
		revision:       r,
		hunks:          map[NodeID]consumers.Hunks{},
		lines:          consumers.ChangedLines{},
		keys:           map[NodeID]consumers.Keys{},
		paths:          map[string]bool{},
		files:          map[string]index.Members{},
		declared:       map[NodeID]Location{},
		reached:        map[NodeID]reached{},
		touched:        map[NodeID]bool{},
		edges:          map[edgeKey]*calls{},
		unresolvedUses: map[consumers.UnresolvedUse]bool{},
		chains:         r.Searcher.Chains(),
		labels:         map[label]edgeKey{},
	}
}

func (s *side) membersOf(path string) index.Members {
	if members, ok := s.files[path]; ok {
		return members
	}
	var members index.Members
	if source, ok := s.revision.Index.Source(path); ok {
		members = source.Members()
	}
	s.files[path] = members
	return members
}

func (s *side) seed(change changes.File, f *frontier) {
	s.paths[change.Path] = true
	members := s.membersOf(change.Path)
	var callables []index.Member
	for _, m := range members.Found {
		if m.Target.Kind.Callable() {
			callables = append(callables, m)
		}
		id := memberNode(m.Target)
		s.declared[id] = locationOf(m)
		if !consumers.Touches(change, m) {
			continue
		}
		s.touched[id] = true
		hunks := consumers.Within(change, m)
		if entries, ok := members.Entries[m.Target]; ok {
			s.keys[id] = hunks.Keys(m, entries)
		}
		s.hunks[id] = hunks
		s.lines[m.Target.String()] = hunks.Lines()
		if _, ok := s.reached[id]; !ok {
			s.reached[id] = reached{location: locationOf(m), depth: 0}
		}
		f.search(m.Target, id)
	}
	source, ok := s.revision.Index.Source(change.Path)
	if !ok {
		return
	}
	if outside := consumers.Outside(change, callables, source.LineCount()); !outside.Empty() {
		s.hunks[scriptNode(change.Path)] = outside
	}
}

func (s *side) reach(from NodeID, owner *index.Member, site Site, depth uint32) {
	existing, ok := s.reached[from]
	switch {
	case !ok && owner != nil:
		s.reached[from] = reached{location: locationOf(*owner), depth: depth}
	case !ok:
		s.reached[from] = reached{location: Location{Path: site.Path, First: site.Line, Last: site.Line}, depth: depth}
	case owner == nil:
		existing.location.First = min(existing.location.First, site.Line)
		existing.location.Last = max(existing.location.Last, site.Line)
		s.reached[from] = existing
	}
}

func (s *side) follow(use consumers.Use, depth uint32, f *frontier) error {
	used, via := consumers.SplitVia(use.Target)
	to, ok := f.searched[used]
	if !ok {
		return &Error{Used: use.Target}
	}
	if keys, ok := s.keys[to]; ok && !keys.Admits(use.Key) {
		return nil
	}
	enclosing, owned := index.Innermost(s.membersOf(use.Path).Found, use.Line)
	inChangedCode := s.paths[use.Path]
	var owner *index.Member
	if owned {
		inChangedCode = s.touched[memberNode(enclosing.Target)]
		attributed := consumers.Attributed(enclosing, via)
		owner = &attributed
	}
	if reason, ok := use.Resolution.Unknown(); ok {
		unresolved := consumers.UnresolvedUse{Path: use.Path, Line: use.Line, Target: use.Target, Reason: reason}
		if owner != nil {
			unresolved.Member = owner.Target.String()
		}
		s.unresolvedUses[unresolved] = true
		return nil
	}
	from := scriptNode(use.Path)
	if owner != nil {
		from = memberNode(owner.Target)
	}
	key := edgeKey{from: from, to: to, via: via}
	s.chains.Link(from.String(), to.String(), use, depth)
	s.labels[label{from: from, used: use.Target}] = key
	site := Site{Path: use.Path, Line: use.Line}
	s.reach(from, owner, site, depth)
	if owner != nil {
		f.search(owner.Target, from)
	}
	found, ok := s.edges[key]
	if !ok {
		found = &calls{sites: map[Site]bool{}, inChangedCode: inChangedCode, resolution: use.Resolution}
		s.edges[key] = found
	}
	found.sites[site] = true
	found.inChangedCode = found.inChangedCode || inChangedCode
	found.resolution = min(found.resolution, use.Resolution)
	return nil
}

func (s *side) absorb(request target.Request, depth uint32, f *frontier) error {
	search := s.revision.Searcher.ChangedUses(request, s.lines)
	s.untyped = append(s.untyped, search.Untyped...)
	for _, use := range search.Uses {
		if err := s.follow(use, depth, f); err != nil {
			return err
		}
	}
	return nil
}

func (s *side) admitted() map[edgeKey]bool {
	admitted := map[edgeKey]bool{}
	for l, key := range s.labels {
		if chained, ok := s.resolved[l.from.String()]; ok && slices.Contains(chained.Uses, l.used) {
			admitted[key] = true
		}
	}
	return admitted
}

func (s *side) unresolvedOf(f *frontier, roots map[NodeID]bool) []consumers.UnresolvedUse {
	kept := map[consumers.UnresolvedUse]bool{}
	for unresolved := range s.unresolvedUses {
		used, _ := consumers.SplitVia(unresolved.Target)
		if id, ok := f.searched[used]; ok && roots[id] {
			kept[unresolved] = true
		}
	}
	return consumers.SortedUnresolved(kept)
}

func (s *side) location(id NodeID) *Location {
	if r, ok := s.reached[id]; ok {
		return &r.location
	}
	if declared, ok := s.declared[id]; ok {
		return &declared
	}
	return nil
}

type Sides[T any] struct {
	Base T `json:"base"`
	Head T `json:"head"`
}

type NodeChange uint8

const (
	Added NodeChange = iota
	Removed
	SignatureChanged
	BodyChanged
	FormattingChanged
	Unchanged
	nodeChangeCount
)

var nodeChangeNames = [nodeChangeCount]string{
	Added:             "added",
	Removed:           "removed",
	SignatureChanged:  "signature_changed",
	BodyChanged:       "body_changed",
	FormattingChanged: "formatting_changed",
	Unchanged:         "unchanged",
}

func (c NodeChange) MarshalJSON() ([]byte, error) { return json.Marshal(nodeChangeNames[c]) }

type EdgeChange uint8

const (
	EdgeAdded EdgeChange = iota
	EdgeRemoved
	Kept
	NowResolves
	NoLongerResolves
	edgeChangeCount
)

var edgeChangeNames = [edgeChangeCount]string{
	EdgeAdded:        "added",
	EdgeRemoved:      "removed",
	Kept:             "kept",
	NowResolves:      "now_resolves",
	NoLongerResolves: "no_longer_resolves",
}

func (c EdgeChange) MarshalJSON() ([]byte, error) { return json.Marshal(edgeChangeNames[c]) }

type Node struct {
	ID         NodeID                  `json:"id"`
	Kind       string                  `json:"kind"`
	Change     NodeChange              `json:"change"`
	Resolution target.Resolution       `json:"resolution"`
	Depth      uint32                  `json:"depth"`
	Entries    []consumers.EntryPoint  `json:"entries"`
	Impact     *Impact                 `json:"impact"`
	Coverage   NodeCoverage            `json:"coverage"`
	Changed    Sides[*consumers.Hunks] `json:"changed"`
	Base       *Location               `json:"base"`
	Head       *Location               `json:"head"`
}

type Edge struct {
	From       NodeID            `json:"from"`
	To         NodeID            `json:"to"`
	Via        *string           `json:"via"`
	Change     EdgeChange        `json:"change"`
	Resolution target.Resolution `json:"resolution"`
	Base       []Site            `json:"base"`
	Head       []Site            `json:"head"`
}

type Graph struct {
	Version        int                              `json:"version"`
	Depth          uint32                           `json:"depth"`
	Risks          Risks                            `json:"risks"`
	Nodes          []Node                           `json:"nodes"`
	Edges          []Edge                           `json:"edges"`
	Untyped        Sides[[]consumers.Untyped]       `json:"untyped"`
	UnresolvedUses Sides[[]consumers.UnresolvedUse] `json:"unresolved_uses"`
	Unresolved     Sides[[]consumers.Untyped]       `json:"unresolved"`
	Index          Sides[index.Stats]               `json:"index"`
}

type merge struct {
	base, head    *side
	modifications map[NodeID]index.MemberChange
}

func (m *merge) inDiff(path string) bool { return m.base.paths[path] || m.head.paths[path] }

func (m *merge) modified(id NodeID) NodeChange {
	switch m.modifications[id] {
	case index.BodyChange:
		return BodyChanged
	case index.FormattingChange:
		return FormattingChanged
	default:
		return SignatureChanged
	}
}

func (m *merge) change(id NodeID) NodeChange {
	if id.isScript() {
		inBase, inHead := m.base.paths[id.script], m.head.paths[id.script]
		switch {
		case inBase && inHead:
			return BodyChanged
		case inHead:
			return Added
		case inBase:
			return Removed
		default:
			return Unchanged
		}
	}
	inBase, inHead := m.base.touched[id], m.head.touched[id]
	_, declaredInBase := m.base.declared[id]
	_, declaredInHead := m.head.declared[id]
	switch {
	case inBase && inHead, inHead && declaredInBase, inBase && declaredInHead:
		return m.modified(id)
	case inHead:
		return Added
	case inBase:
		return Removed
	default:
		return Unchanged
	}
}

func (m *merge) locations(id NodeID) (*Location, *Location) {
	base, head := m.base.location(id), m.head.location(id)
	same := func(other *Location) *Location {
		if other == nil || id.isScript() || m.inDiff(other.Path) {
			return nil
		}
		return other
	}
	switch {
	case base == nil:
		return same(head), head
	case head == nil:
		return base, same(base)
	default:
		return base, head
	}
}

func (m *merge) depth(id NodeID) uint32 {
	depth, found := uint32(0), false
	for _, s := range []*side{m.base, m.head} {
		if r, ok := s.reached[id]; ok && (!found || r.depth < depth) {
			depth, found = r.depth, true
		}
	}
	return depth
}

func (m *merge) resolution(id NodeID) (target.Resolution, bool) {
	if m.depth(id) == 0 {
		return target.Typed, true
	}
	resolution, found := target.Resolution(0), false
	for _, s := range []*side{m.base, m.head} {
		if chained, ok := s.resolved[id.String()]; ok && (!found || chained.Resolution < resolution) {
			resolution, found = chained.Resolution, true
		}
	}
	return resolution, found
}

func optionalHunks(hunks map[NodeID]consumers.Hunks, id NodeID) *consumers.Hunks {
	if h, ok := hunks[id]; ok {
		return &h
	}
	return nil
}

func (m *merge) nodes() []Node {
	ids := map[NodeID]bool{}
	for _, s := range []*side{m.base, m.head} {
		for id := range s.reached {
			ids[id] = true
		}
	}
	nodes := make([]Node, 0, len(ids))
	for id := range ids {
		resolution, ok := m.resolution(id)
		if !ok {
			continue
		}
		base, head := m.locations(id)
		nodes = append(nodes, Node{
			ID:         id,
			Kind:       id.kind(),
			Change:     m.change(id),
			Resolution: resolution,
			Depth:      m.depth(id),
			Changed:    Sides[*consumers.Hunks]{Base: optionalHunks(m.base.hunks, id), Head: optionalHunks(m.head.hunks, id)},
			Base:       base,
			Head:       head,
		})
	}
	slices.SortFunc(nodes, func(a, b Node) int { return cmp.Or(cmp.Compare(a.Depth, b.Depth), a.ID.compare(b.ID)) })
	return nodes
}

func edgeChange(base, head *calls) EdgeChange {
	switch {
	case base != nil && head != nil:
		return Kept
	case base == nil && !head.inChangedCode:
		return NowResolves
	case base == nil:
		return EdgeAdded
	case !base.inChangedCode:
		return NoLongerResolves
	default:
		return EdgeRemoved
	}
}

func admittedCalls(s *side, admitted map[edgeKey]bool, key edgeKey) *calls {
	if !admitted[key] {
		return nil
	}
	return s.edges[key]
}

func (m *merge) edges() []Edge {
	keys := slices.Collect(maps.Keys(m.base.edges))
	for key := range m.head.edges {
		if _, ok := m.base.edges[key]; !ok {
			keys = append(keys, key)
		}
	}
	slices.SortFunc(keys, compareEdgeKeys)
	baseAdmitted, headAdmitted := m.base.admitted(), m.head.admitted()
	edges := make([]Edge, 0, len(keys))
	for _, key := range keys {
		base, head := admittedCalls(m.base, baseAdmitted, key), admittedCalls(m.head, headAdmitted, key)
		if base == nil && head == nil {
			continue
		}
		resolution := target.ByName
		for _, c := range []*calls{base, head} {
			if c != nil {
				resolution = min(resolution, c.resolution)
			}
		}
		edges = append(edges, Edge{
			From:       key.from,
			To:         key.to,
			Via:        consumers.Optional(key.via),
			Change:     edgeChange(base, head),
			Resolution: resolution,
			Base:       base.listed(),
			Head:       head.listed(),
		})
	}
	return edges
}

func changedPaths(base, head Revision) []string {
	paths := map[string]bool{}
	for _, r := range []Revision{base, head} {
		for _, change := range r.Changes {
			paths[change.Path] = true
		}
	}
	return slices.Sorted(maps.Keys(paths))
}

func modifications(base, head Revision, baseSide, headSide *side) map[NodeID]index.MemberChange {
	paths := changedPaths(base, head)
	before, after := base.Index.Signatures(paths), head.Index.Signatures(paths)
	modified := map[NodeID]index.MemberChange{}
	for _, touched := range []map[NodeID]bool{baseSide.touched, headSide.touched} {
		for id := range touched {
			_, inBase := baseSide.declared[id]
			_, inHead := headSide.declared[id]
			if id.isScript() || !inBase || !inHead {
				continue
			}
			modified[id] = before.Change(after, id.member)
		}
	}
	return modified
}

func entriesOf(id NodeID, base, head Revision, listed routes.Table) []consumers.EntryPoint {
	if id.isScript() {
		if _, ok := head.Index.Source(id.script); ok {
			return head.Searcher.ScriptEntries(id.script)
		}
		return base.Searcher.ScriptEntries(id.script)
	}
	if _, ok := head.Index.Hierarchy().Lookup(target.Method, id.member.Class, id.member.Member); ok {
		return head.Searcher.MemberEntries(id.member, listed)
	}
	return base.Searcher.MemberEntries(id.member, listed)
}

func Walk(base, head Revision, listed routes.Table, within []string, depth uint32) (Graph, error) {
	f := &frontier{searched: map[string]NodeID{}}
	sides := []*side{newSide(base), newSide(head)}
	for _, s := range sides {
		for _, change := range s.revision.Changes {
			s.seed(change, f)
		}
	}
	roots := map[NodeID]bool{}
	for _, s := range sides {
		for id, r := range s.reached {
			if r.depth == 0 {
				roots[id] = true
			}
		}
	}
	for _, s := range sides {
		for root := range roots {
			s.chains.Root(root.String())
		}
	}
	for level := uint32(1); level <= depth && len(f.pending) > 0; level++ {
		request := target.Request{Targets: f.pending, Within: within}
		f.pending = nil
		for _, s := range sides {
			if err := s.absorb(request, level, f); err != nil {
				return Graph{}, err
			}
		}
	}
	for _, s := range sides {
		s.resolved = s.chains.Resolve()
	}
	baseSide, headSide := sides[0], sides[1]
	m := merge{base: baseSide, head: headSide, modifications: modifications(base, head, baseSide, headSide)}
	edges := m.edges()
	nodes := m.nodes()
	for i := range nodes {
		nodes[i].Entries = entriesOf(nodes[i].ID, base, head, listed)
	}
	for i, impact := range impacts(nodes, edges) {
		nodes[i].Impact = impact
	}
	return Graph{
		Version:        version,
		Depth:          depth,
		Risks:          risksOf(nodes, edges, headSide.unresolvedOf(f, roots), listed.Broken()),
		Nodes:          nodes,
		Edges:          edges,
		Untyped:        Sides[[]consumers.Untyped]{Base: consumers.SortedUntyped(baseSide.untyped), Head: consumers.SortedUntyped(headSide.untyped)},
		UnresolvedUses: Sides[[]consumers.UnresolvedUse]{Base: consumers.SortedUnresolved(baseSide.unresolvedUses), Head: consumers.SortedUnresolved(headSide.unresolvedUses)},
		Unresolved:     Sides[[]consumers.Untyped]{Base: consumers.Unfollowed(base.Index.Unfollowed()), Head: consumers.Unfollowed(head.Index.Unfollowed())},
		Index:          Sides[index.Stats]{Base: base.Index.Stats(), Head: head.Index.Stats()},
	}, nil
}
