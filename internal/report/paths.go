package report

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	fieldPaths        = "paths"
	fieldGraph        = "graph"
	fieldTaken        = "taken"
	fieldGaps         = "gaps"
	fieldNodes        = "nodes"
	fieldEntries      = "entries"
	fieldEnds         = "ends"
	fieldNext         = "next"
	fieldEntry        = "entry"
	structPathSet     = "RawPaths"
	structPathGraph   = "RawPathGraph"
	structPathNode    = "PathNode"
	structTakenPath   = "RawTakenPath"
	enumPathGap       = "PathGap"
	pathKeyFormat     = "%d:%s"
	pathKeySeparator  = ","
	conflictPathGraph = "path graph of function `%s`"

	errPathWithoutEntry  = "a path graph has no entry"
	errPathUnexplained   = "a function without a path graph names no gap that explains it"
	errPathNodeOrder     = "path node %s leads to %s, which is not a later node of its graph"
	errPathEntryMissing  = "path entry %s is not a node of its graph"
	errPathOutsideGraph  = "taken path %s does not follow its path graph"
	errPathWithoutHits   = "taken path %s names no test that took it"
	expectNextUniqueKeys = "an object of outcomes with unique keys"
)

var (
	pathSetSpec   = strictjson.Struct{Name: structPathSet, Fields: strictjson.Fields(fieldGraph, fieldTaken, fieldGaps), DenyUnknown: true}
	pathGraphSpec = strictjson.Struct{Name: structPathGraph, Fields: strictjson.Fields(fieldNodes, fieldEntries), DenyUnknown: true}
	pathNodeSpec  = strictjson.Struct{Name: structPathNode, Fields: strictjson.Fields(fieldEnds, fieldNext), DenyUnknown: true}
	takenPathSpec = strictjson.Struct{Name: structTakenPath, Fields: strictjson.Fields(fieldEntry, fieldOutcomes, fieldHits), DenyUnknown: true}
)

type NodeID uint32

func (id NodeID) String() string {
	return strconv.FormatUint(uint64(id), decimalBase)
}

type PathNode struct {
	Ends bool
	Next map[OutcomeID]NodeID
}

func (n PathNode) Outcomes() []OutcomeID {
	return slices.Sorted(maps.Keys(n.Next))
}

type PathGraph struct {
	nodes   []PathNode
	entries []NodeID
}

func NewPathGraph(nodes []PathNode, entries []NodeID) (*PathGraph, error) {
	if len(entries) == 0 {
		return nil, &PathWithoutEntryError{}
	}
	for index, node := range nodes {
		from := NodeID(index)
		for _, outcome := range node.Outcomes() {
			if to := node.Next[outcome]; to <= from || int(to) >= len(nodes) {
				return nil, &PathNodeOrderError{From: from, To: to}
			}
		}
	}
	for _, entry := range entries {
		if int(entry) >= len(nodes) {
			return nil, &PathEntryMissingError{Node: entry}
		}
	}
	return &PathGraph{nodes: nodes, entries: entries}, nil
}

func (g *PathGraph) Len() int {
	return len(g.nodes)
}

func (g *PathGraph) Node(id NodeID) PathNode {
	return g.nodes[id]
}

func (g *PathGraph) Entries() []NodeID {
	return slices.Clone(g.entries)
}

func (g *PathGraph) holds(path PathKey) bool {
	if int(path.Entry) >= len(g.entries) {
		return false
	}
	at := g.entries[path.Entry]
	for _, outcome := range path.Outcomes {
		next, leads := g.nodes[at].Next[outcome]
		if !leads {
			return false
		}
		at = next
	}
	return g.nodes[at].Ends
}

type PathKey struct {
	Entry    uint32
	Outcomes []OutcomeID
}

func ComparePathKeys(a, b PathKey) int {
	return cmp.Or(cmp.Compare(a.Entry, b.Entry), slices.Compare(a.Outcomes, b.Outcomes))
}

func (k PathKey) String() string {
	outcomes := make([]string, len(k.Outcomes))
	for index, outcome := range k.Outcomes {
		outcomes[index] = outcome.String()
	}
	return fmt.Sprintf(pathKeyFormat, k.Entry, strings.Join(outcomes, pathKeySeparator))
}

type TakenPath struct {
	Key  PathKey
	Hits HitSet
}

func compareTakenPaths(a, b TakenPath) int {
	return ComparePathKeys(a.Key, b.Key)
}

func (p TakenPath) site(function cfg.FunctionKey) HitSite {
	return PathSite{Function: function, Path: p.Key.String()}
}

type PathGap uint8

const (
	GapAmbiguousOutcomes PathGap = iota
	GapEntryInLoop
	GapGraphTooLarge
	GapIrreducibleLoop
	GapNotRecorded
	GapTooManyActivations
	GapTooManyPaths
	GapUnresolvedOutcome
)

var pathGapNames = []string{
	GapAmbiguousOutcomes:  "ambiguous_outcomes",
	GapEntryInLoop:        "entry_in_loop",
	GapGraphTooLarge:      "graph_too_large",
	GapIrreducibleLoop:    "irreducible_loop",
	GapNotRecorded:        "not_recorded",
	GapTooManyActivations: "too_many_activations",
	GapTooManyPaths:       "too_many_paths",
	GapUnresolvedOutcome:  "unresolved_outcome",
}

func (g PathGap) String() string {
	return pathGapNames[g]
}

type Paths struct {
	graph *PathGraph
	taken []TakenPath
	gaps  []PathGap
}

func NewPaths(graph *PathGraph, taken []TakenPath, gaps []PathGap) (*Paths, error) {
	if err := ensureAscending(gaps, CollectionPathGaps, cmp.Compare[PathGap], PathGap.String); err != nil {
		return nil, err
	}
	err := ensureAscending(taken, CollectionTakenPaths, compareTakenPaths, func(path TakenPath) string { return path.Key.String() })
	if err != nil {
		return nil, err
	}
	if graph == nil && len(gaps) == 0 {
		return nil, &PathUnexplainedError{}
	}
	for _, path := range taken {
		if path.Hits.IsEmpty() {
			return nil, &PathWithoutHitsError{Path: path.Key}
		}
		if graph == nil || !graph.holds(path.Key) {
			return nil, &PathOutsideGraphError{Path: path.Key}
		}
	}
	return &Paths{graph: graph, taken: taken, gaps: gaps}, nil
}

func (p *Paths) Graph() (*PathGraph, bool) {
	return p.graph, p.graph != nil
}

func (p *Paths) Taken() []TakenPath {
	return slices.Clone(p.taken)
}

func (p *Paths) Gaps() []PathGap {
	return slices.Clone(p.gaps)
}

func (p *Paths) withGaps(gaps ...PathGap) *Paths {
	united := slices.Concat(p.gaps, gaps)
	slices.Sort(united)
	return &Paths{graph: p.graph, taken: p.taken, gaps: slices.Compact(united)}
}

func (p *Paths) resolveTests(function cfg.FunctionKey, refs testRefs) (*Paths, *badTestRef) {
	if p == nil {
		return nil, nil
	}
	taken := make([]TakenPath, 0, len(p.taken))
	for _, path := range p.taken {
		hits, bad := path.Hits.resolve(refs, func() HitSite { return path.site(function) })
		if bad != nil {
			return nil, bad
		}
		if !hits.IsEmpty() {
			taken = append(taken, TakenPath{Key: path.Key, Hits: hits})
		}
	}
	return &Paths{graph: p.graph, taken: taken, gaps: p.gaps}, nil
}

func unionPaths(function cfg.FunctionKey, left, right *Paths) (*Paths, *clash) {
	switch {
	case left == nil && right == nil:
		return nil, nil
	case left == nil:
		return right.withGaps(GapNotRecorded), nil
	case right == nil:
		return left.withGaps(GapNotRecorded), nil
	}
	if before, after := render(left.graph, encodePathGraph), render(right.graph, encodePathGraph); before != after {
		return nil, &clash{site: PathGraphConflict{Function: function}, left: before, right: after}
	}
	taken, conflict := mergeSorted(left.taken, right.taken, compareTakenPaths, func(a, b TakenPath) (TakenPath, *clash) {
		return TakenPath{Key: a.Key, Hits: unionHits(a.Hits, b.Hits)}, nil
	})
	if conflict != nil {
		return nil, conflict
	}
	united := left.withGaps(right.gaps...)
	united.taken = taken
	return united, nil
}

type PathSite struct {
	Function cfg.FunctionKey
	Path     string
}

func (PathSite) hitSite() {}

func (s PathSite) String() string {
	return fmt.Sprintf(sitePathFormat, s.Path, s.Function)
}

type PathGraphConflict struct {
	Function cfg.FunctionKey
}

func (PathGraphConflict) conflictSite() {}

func (c PathGraphConflict) String() string {
	return fmt.Sprintf(conflictPathGraph, c.Function)
}

type PathWithoutEntryError struct{}

type PathUnexplainedError struct{}

type PathNodeOrderError struct {
	From NodeID
	To   NodeID
}

type PathEntryMissingError struct {
	Node NodeID
}

type PathOutsideGraphError struct {
	Path PathKey
}

type PathWithoutHitsError struct {
	Path PathKey
}

func (*PathWithoutEntryError) modelError() {}
func (*PathUnexplainedError) modelError()  {}
func (*PathNodeOrderError) modelError()    {}
func (*PathEntryMissingError) modelError() {}
func (*PathOutsideGraphError) modelError() {}
func (*PathWithoutHitsError) modelError()  {}

func (*PathWithoutEntryError) Error() string {
	return errPathWithoutEntry
}

func (*PathUnexplainedError) Error() string {
	return errPathUnexplained
}

func (e *PathNodeOrderError) Error() string {
	return fmt.Sprintf(errPathNodeOrder, e.From, e.To)
}

func (e *PathEntryMissingError) Error() string {
	return fmt.Sprintf(errPathEntryMissing, e.Node)
}

func (e *PathOutsideGraphError) Error() string {
	return fmt.Sprintf(errPathOutsideGraph, e.Path)
}

func (e *PathWithoutHitsError) Error() string {
	return fmt.Sprintf(errPathWithoutHits, e.Path)
}

func encodeNodeID(e *strictjson.Encoder, id NodeID) {
	e.Uint(uint64(id))
}

func decodeNodeID(d *strictjson.Decoder) (NodeID, error) {
	index, err := d.Uint32()
	return NodeID(index), err
}

func encodePathNode(e *strictjson.Encoder, node PathNode) {
	e.BeginObject()
	e.Key(fieldEnds)
	e.Bool(node.Ends)
	e.Key(fieldNext)
	e.BeginObject()
	for _, outcome := range node.Outcomes() {
		e.Key(outcome.String())
		encodeNodeID(e, node.Next[outcome])
	}
	e.EndObject()
	e.EndObject()
}

func decodeNext(d *strictjson.Decoder) (map[OutcomeID]NodeID, error) {
	next := make(map[OutcomeID]NodeID)
	var previous *OutcomeID
	err := d.Object(expectNextUniqueKeys, func(raw string) error {
		outcome, err := ParseOutcomeID(raw)
		if err != nil {
			return d.Custom(err)
		}
		if previous != nil && *previous >= outcome {
			return d.Custom(&NotAscendingError{Collection: CollectionOutcomes, Previous: previous.String(), Next: outcome.String()})
		}
		previous = &outcome
		next[outcome], err = decodeNodeID(d)
		return err
	})
	return next, err
}

func decodePathNode(d *strictjson.Decoder) (PathNode, error) {
	var node PathNode
	err := d.Struct(pathNodeSpec, func(index int) (err error) {
		if index == 0 {
			node.Ends, err = d.Bool()
		} else {
			node.Next, err = decodeNext(d)
		}
		return err
	})
	return node, err
}

func encodePathGraph(e *strictjson.Encoder, graph *PathGraph) {
	if graph == nil {
		e.Null()
		return
	}
	e.BeginObject()
	e.Key(fieldNodes)
	strictjson.EncodeSlice(e, graph.nodes, encodePathNode)
	e.Key(fieldEntries)
	strictjson.EncodeSlice(e, graph.entries, encodeNodeID)
	e.EndObject()
}

func decodePathGraph(d *strictjson.Decoder) (*PathGraph, error) {
	if null, err := d.Null(); err != nil || null {
		return nil, err
	}
	var nodes []PathNode
	var entries []NodeID
	err := d.Struct(pathGraphSpec, func(index int) (err error) {
		if index == 0 {
			nodes, err = strictjson.Slice(d, decodePathNode)
		} else {
			entries, err = strictjson.Slice(d, decodeNodeID)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	graph, err := NewPathGraph(nodes, entries)
	return custom(d, graph, err)
}

func encodeTakenPath(e *strictjson.Encoder, path TakenPath) {
	e.BeginObject()
	e.Key(fieldEntry)
	e.Uint(uint64(path.Key.Entry))
	e.Key(fieldOutcomes)
	strictjson.EncodeSlice(e, path.Key.Outcomes, func(e *strictjson.Encoder, id OutcomeID) { id.EncodeJSON(e) })
	e.Key(fieldHits)
	encodeHits(e, path.Hits)
	e.EndObject()
}

func decodeTakenPath(d *strictjson.Decoder) (TakenPath, error) {
	var path TakenPath
	err := d.Struct(takenPathSpec, func(index int) (err error) {
		switch index {
		case 0:
			path.Key.Entry, err = d.Uint32()
		case 1:
			path.Key.Outcomes, err = strictjson.Slice(d, decodeOutcomeID)
		default:
			path.Hits, err = decodeHits(d)
		}
		return err
	})
	return path, err
}

func decodePathGap(d *strictjson.Decoder) (PathGap, error) {
	gap, err := d.Variant(enumPathGap, pathGapNames)
	return PathGap(gap), err
}

func encodeFunctionPaths(e *strictjson.Encoder, paths *Paths) {
	e.BeginObject()
	e.Key(fieldGraph)
	encodePathGraph(e, paths.graph)
	e.Key(fieldTaken)
	strictjson.EncodeSlice(e, paths.taken, encodeTakenPath)
	e.Key(fieldGaps)
	strictjson.EncodeSlice(e, paths.gaps, func(e *strictjson.Encoder, gap PathGap) { e.String(gap.String()) })
	e.EndObject()
}

func decodeFunctionPaths(d *strictjson.Decoder) (*Paths, error) {
	var graph *PathGraph
	var taken []TakenPath
	var gaps []PathGap
	err := d.Struct(pathSetSpec, func(index int) (err error) {
		switch index {
		case 0:
			graph, err = decodePathGraph(d)
		case 1:
			taken, err = strictjson.Slice(d, decodeTakenPath)
		default:
			gaps, err = strictjson.Slice(d, decodePathGap)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	paths, err := NewPaths(graph, taken, gaps)
	return custom(d, paths, err)
}
