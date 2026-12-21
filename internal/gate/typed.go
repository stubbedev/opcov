package gate

import (
	"slices"

	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/outcomes"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/syntax"
)

type Wanted struct {
	Path  report.SourcePath
	Sites outcomes.Sites
}

type Prover interface {
	Prove(wanted []Wanted) (map[report.SourcePath]outcomes.Outcomes, error)
}

type ruling struct {
	test   outcomes.Test
	always outcomes.Always
}

var ruledOut = map[ruling]kind.EdgeKind{
	{outcomes.If, outcomes.Truthy}:           kind.IfFalse,
	{outcomes.If, outcomes.Falsy}:            kind.IfTrue,
	{outcomes.Ternary, outcomes.Truthy}:      kind.IfFalse,
	{outcomes.Ternary, outcomes.Falsy}:       kind.IfTrue,
	{outcomes.ShortTernary, outcomes.Truthy}: kind.TernaryFallback,
	{outcomes.ShortTernary, outcomes.Falsy}:  kind.TernaryValue,
	{outcomes.And, outcomes.Truthy}:          kind.ShortCircuit,
	{outcomes.Or, outcomes.Falsy}:            kind.ShortCircuit,
	{outcomes.And, outcomes.Falsy}:           kind.Evaluate,
	{outcomes.Or, outcomes.Truthy}:           kind.Evaluate,
	{outcomes.Coalesce, outcomes.NonNull}:    kind.CoalesceFallback,
	{outcomes.Coalesce, outcomes.Null}:       kind.CoalesceValue,
	{outcomes.Nullsafe, outcomes.NonNull}:    kind.NullsafeNull,
	{outcomes.Nullsafe, outcomes.Null}:       kind.NullsafeValue,
}

var typedKinds = func() map[kind.EdgeKind]bool {
	typed := map[kind.EdgeKind]bool{kind.MatchNoArm: true}
	for _, ruled := range ruledOut {
		typed[ruled] = true
	}
	return typed
}()

var branchTests = map[syntax.ConstructKind]outcomes.Test{
	syntax.If:                 outcomes.If,
	syntax.ElseIf:             outcomes.If,
	syntax.Ternary:            outcomes.Ternary,
	syntax.ShortTernary:       outcomes.ShortTernary,
	syntax.And:                outcomes.And,
	syntax.LogicalAnd:         outcomes.And,
	syntax.Or:                 outcomes.Or,
	syntax.LogicalOr:          outcomes.Or,
	syntax.Coalesce:           outcomes.Coalesce,
	syntax.CoalesceAssign:     outcomes.Coalesce,
	syntax.NullsafeProperty:   outcomes.Nullsafe,
	syntax.NullsafeMethodCall: outcomes.Nullsafe,
}

type answered struct {
	loops    map[uint32]outcomes.Iteration
	matches  map[uint32]string
	branches map[outcomes.Branch]outcomes.Decided
	ends     map[uint32]string
}

func answer(proven outcomes.Outcomes) *answered {
	a := &answered{
		loops:    make(map[uint32]outcomes.Iteration, len(proven.Loops)),
		matches:  make(map[uint32]string, len(proven.Matches)),
		branches: make(map[outcomes.Branch]outcomes.Decided, len(proven.Branches)),
		ends:     make(map[uint32]string, len(proven.Ends)),
	}
	for _, typed := range proven.Loops {
		a.loops[typed.Offset] = typed.Iteration
	}
	for _, impossible := range proven.Matches {
		a.matches[impossible.Offset] = impossible.Type
	}
	for _, decided := range proven.Branches {
		a.branches[decided.Branch] = decided
	}
	for _, impossible := range proven.Ends {
		a.ends[impossible.Offset] = impossible.Type
	}
	return a
}

type question interface {
	proof(a *answered, ruled kind.EdgeKind) (TypeProof, bool)
	ask(s *siteSet)
}

type matchQuestion struct {
	offset uint32
}

type branchQuestion struct {
	branch outcomes.Branch
}

func (q matchQuestion) proof(a *answered, _ kind.EdgeKind) (TypeProof, bool) {
	typed, found := a.matches[q.offset]
	return TypeProof{Type: typed, Is: Exhaustive}, found
}

func (q branchQuestion) proof(a *answered, ruled kind.EdgeKind) (TypeProof, bool) {
	decided, found := a.branches[q.branch]
	if !found {
		return TypeProof{}, false
	}
	if rules, decides := ruledOut[ruling{test: q.branch.Test, always: decided.Always}]; !decides || rules != ruled {
		return TypeProof{}, false
	}
	return TypeProof{Type: decided.Type, Is: factOfAlways[decided.Always]}, true
}

func (q matchQuestion) ask(s *siteSet)  { s.matches[q.offset] = true }
func (q branchQuestion) ask(s *siteSet) { s.branches[q.branch] = true }

func questionOf(construct *syntax.Construct, outcome kind.EdgeKind) (question, bool) {
	if !typedKinds[outcome] {
		return nil, false
	}
	if construct.Kind() == syntax.Match {
		return matchQuestion{offset: construct.Offset()}, outcome == kind.MatchNoArm
	}
	test, isBranch := branchTests[construct.Kind()]
	if !isBranch {
		return nil, false
	}
	return branchQuestion{branch: outcomes.Branch{Start: construct.Offset(), End: construct.EndOffset(), Test: test}}, true
}

type siteSet struct {
	loops    map[uint32]bool
	matches  map[uint32]bool
	branches map[outcomes.Branch]bool
	ends     map[uint32]bool
}

func newSiteSet() *siteSet {
	return &siteSet{loops: map[uint32]bool{}, matches: map[uint32]bool{}, branches: map[outcomes.Branch]bool{}, ends: map[uint32]bool{}}
}

func (s *siteSet) empty() bool {
	return len(s.loops) == 0 && len(s.matches) == 0 && len(s.branches) == 0 && len(s.ends) == 0
}

func sortedOffsets(set map[uint32]bool) []uint32 {
	offsets := make([]uint32, 0, len(set))
	for offset := range set {
		offsets = append(offsets, offset)
	}
	slices.Sort(offsets)
	return offsets
}

func (s *siteSet) sites() outcomes.Sites {
	branches := make([]outcomes.Branch, 0, len(s.branches))
	for branch := range s.branches {
		branches = append(branches, branch)
	}
	slices.SortFunc(branches, outcomes.CompareBranches)
	return outcomes.Sites{Loops: sortedOffsets(s.loops), Matches: sortedOffsets(s.matches), Branches: branches, Ends: sortedOffsets(s.ends)}
}
