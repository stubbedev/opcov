package syntax

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	constructKindNames = "If ElseIf Ternary ShortTernary Coalesce CoalesceAssign NullsafeProperty NullsafeMethodCall And Or LogicalAnd LogicalOr Isset Foreach For While DoWhile Match Switch Catch Finally"

	fieldKind     = "kind"
	fieldSpan     = "span"
	fieldOutcomes = "outcomes"
	fieldMarker   = "marker"

	unmatchedNotFromSource  = "the outcome is engine-internal and has no source construct"
	unmatchedNoConstruct    = "no source construct of this kind can produce an opcode on this line"
	unmatchedAmbiguous      = "%d opcode(s) of this kind on the line but %d candidate construct(s)"
	unmatchedClaimedOnLines = "the candidate construct is also claimed by an opcode on another line"
	unmatchedKindMismatch   = "a %s construct cannot produce this outcome"
	unmatchedArmOutOfRange  = "arm %d does not exist: the construct has %d arm(s)"
	branchOutcomeCount      = 2
	firstLoopConstruct      = Foreach
)

type ConstructKind uint8

const (
	If ConstructKind = iota
	ElseIf
	Ternary
	ShortTernary
	Coalesce
	CoalesceAssign
	NullsafeProperty
	NullsafeMethodCall
	And
	Or
	LogicalAnd
	LogicalOr
	Isset
	Foreach
	For
	While
	DoWhile
	Match
	Switch
	Catch
	Finally
)

var constructKindNamed = strings.Fields(constructKindNames)

func (k ConstructKind) String() string {
	return constructKindNamed[k]
}

func (k ConstructKind) EncodeJSON(e *strictjson.Encoder) {
	e.String(k.String())
}

func loopConstruct(loop kind.LoopKind) ConstructKind {
	return firstLoopConstruct + ConstructKind(loop)
}

func (k ConstructKind) LoopKind() (kind.LoopKind, bool) {
	if k < Foreach || k > DoWhile {
		return 0, false
	}
	return kind.LoopKind(k - firstLoopConstruct), true
}

var branchOutcomes = [...][branchOutcomeCount]kind.EdgeKind{
	If:                 {kind.IfTrue, kind.IfFalse},
	ElseIf:             {kind.IfTrue, kind.IfFalse},
	Ternary:            {kind.IfTrue, kind.IfFalse},
	ShortTernary:       {kind.TernaryValue, kind.TernaryFallback},
	Coalesce:           {kind.CoalesceValue, kind.CoalesceFallback},
	CoalesceAssign:     {kind.CoalesceValue, kind.CoalesceFallback},
	NullsafeProperty:   {kind.NullsafeValue, kind.NullsafeNull},
	NullsafeMethodCall: {kind.NullsafeValue, kind.NullsafeNull},
	And:                {kind.Evaluate, kind.ShortCircuit},
	Or:                 {kind.Evaluate, kind.ShortCircuit},
	LogicalAnd:         {kind.Evaluate, kind.ShortCircuit},
	LogicalOr:          {kind.Evaluate, kind.ShortCircuit},
	Isset:              {kind.Evaluate, kind.ShortCircuit},
}

var loopOutcomes = [...][]kind.EdgeKind{
	kind.Foreach: {kind.LoopEnter, kind.LoopSkip, kind.LoopBack, kind.LoopExit},
	kind.For:     {kind.LoopBack, kind.LoopExit},
	kind.While:   {kind.LoopBack, kind.LoopExit},
	kind.DoWhile: {kind.LoopBack, kind.LoopExit},
}

type ConstructOutcome struct {
	Kind kind.EdgeKind
	Span Span
}

func (o ConstructOutcome) EncodeJSON(e *strictjson.Encoder) {
	e.BeginObject()
	e.Key(fieldKind)
	o.Kind.EncodeJSON(e)
	e.Key(fieldSpan)
	o.Span.EncodeJSON(e)
	e.EndObject()
}

type Location struct {
	Construct   ConstructKind
	Span        Span
	OutcomeSpan Span
}

type Unmatched interface {
	fmt.Stringer
	unmatched()
}

type NotFromSource struct{}

type NoConstruct struct{}

type Ambiguous struct {
	Sources    int
	Candidates int
}

type ClaimedFromSeveralLines struct{}

type KindMismatch struct {
	Construct ConstructKind
}

type ArmOutOfRange struct {
	Arm  uint32
	Arms int
}

func (NotFromSource) String() string { return unmatchedNotFromSource }

func (NoConstruct) String() string { return unmatchedNoConstruct }

func (u Ambiguous) String() string {
	return fmt.Sprintf(unmatchedAmbiguous, u.Sources, u.Candidates)
}

func (ClaimedFromSeveralLines) String() string { return unmatchedClaimedOnLines }

func (u KindMismatch) String() string {
	return fmt.Sprintf(unmatchedKindMismatch, u.Construct)
}

func (u ArmOutOfRange) String() string {
	return fmt.Sprintf(unmatchedArmOutOfRange, u.Arm, u.Arms)
}

func (NotFromSource) unmatched()           {}
func (NoConstruct) unmatched()             {}
func (Ambiguous) unmatched()               {}
func (ClaimedFromSeveralLines) unmatched() {}
func (KindMismatch) unmatched()            {}
func (ArmOutOfRange) unmatched()           {}

type detailPart uint8

const (
	whole detailPart = iota
	casePart
	catchType
)

type detail struct {
	part  detailPart
	index int
}

var wholeConstruct = detail{part: whole}

type bodyPos int

const bodyAtEnd = bodyPos(math.MaxInt)

type switchSubject uint8

const (
	subjectOther switchSubject = iota
	subjectTrue
	subjectFalse
)

type clause struct {
	span      Span
	isDefault bool
	body      bodyPos
}

type shape interface {
	kind() ConstructKind
	outcomes(c *Construct) []ConstructOutcome
	resolve(c *Construct, at detail, edge kind.EdgeKind) (Location, Unmatched)
}

type branchShape struct {
	branch ConstructKind
}

type loopShape struct {
	loop kind.LoopKind
}

type matchShape struct {
	arms       []Span
	hasDefault bool
}

type switchShape struct {
	subject switchSubject
	clauses []clause
}

type catchShape struct {
	types []Span
}

type finallyShape struct {
	clause Span
}

func (s branchShape) kind() ConstructKind { return s.branch }
func (s loopShape) kind() ConstructKind   { return loopConstruct(s.loop) }
func (matchShape) kind() ConstructKind    { return Match }
func (switchShape) kind() ConstructKind   { return Switch }
func (catchShape) kind() ConstructKind    { return Catch }
func (finallyShape) kind() ConstructKind  { return Finally }

func (s branchShape) outcomes(c *Construct) []ConstructOutcome {
	pair := branchOutcomes[s.branch]
	return []ConstructOutcome{c.plain(pair[0]), c.plain(pair[1])}
}

func (s loopShape) outcomes(c *Construct) []ConstructOutcome {
	kinds := loopOutcomes[s.loop]
	outcomes := make([]ConstructOutcome, len(kinds))
	for index, edge := range kinds {
		outcomes[index] = c.plain(edge)
	}
	return outcomes
}

func (s matchShape) outcomes(c *Construct) []ConstructOutcome {
	outcomes := make([]ConstructOutcome, 0, len(s.arms)+1)
	for arm, span := range s.arms {
		outcomes = append(outcomes, ConstructOutcome{Kind: kind.MatchArm(uint32(arm)), Span: span})
	}
	if !s.hasDefault {
		outcomes = append(outcomes, c.plain(kind.MatchNoArm))
	}
	return outcomes
}

func (s switchShape) outcomes(c *Construct) []ConstructOutcome {
	bodies := s.caseBodies()
	outcomes := make([]ConstructOutcome, 0, len(bodies)+1)
	for index, body := range bodies {
		outcomes = append(outcomes, ConstructOutcome{Kind: kind.SwitchCase(uint32(index)), Span: s.bodySpan(c, body)})
	}
	return append(outcomes, ConstructOutcome{Kind: kind.SwitchDefault, Span: s.defaultSpan(c)})
}

func (s catchShape) outcomes(*Construct) []ConstructOutcome {
	outcomes := make([]ConstructOutcome, len(s.types))
	for index, span := range s.types {
		outcomes[index] = ConstructOutcome{Kind: kind.Catch, Span: span}
	}
	return outcomes
}

func (s finallyShape) outcomes(*Construct) []ConstructOutcome {
	return []ConstructOutcome{{Kind: kind.Finally, Span: s.clause}, {Kind: kind.FinallyException, Span: s.clause}}
}

func (s branchShape) resolve(c *Construct, at detail, edge kind.EdgeKind) (Location, Unmatched) {
	if at.part == whole && slices.Contains(branchOutcomes[s.branch][:], edge) {
		return c.locate(c.span), nil
	}
	return Location{}, c.mismatch()
}

func (s loopShape) resolve(c *Construct, at detail, edge kind.EdgeKind) (Location, Unmatched) {
	if at.part == whole && slices.Contains(loopOutcomes[s.loop], edge) {
		return c.locate(c.span), nil
	}
	return Location{}, c.mismatch()
}

func (s matchShape) resolve(c *Construct, at detail, edge kind.EdgeKind) (Location, Unmatched) {
	if at.part != whole {
		return Location{}, c.mismatch()
	}
	if arm, numbered := edge.Arm(); numbered && edge == kind.MatchArm(arm) {
		span, reason := rank(s.arms, arm)
		if reason != nil {
			return Location{}, reason
		}
		return c.locate(span), nil
	}
	if edge == kind.MatchNoArm && !s.hasDefault {
		return c.locate(c.span), nil
	}
	return Location{}, c.mismatch()
}

func (s switchShape) resolve(c *Construct, at detail, edge kind.EdgeKind) (Location, Unmatched) {
	arm, numbered := edge.Arm()
	switch {
	case at.part == whole && numbered && edge == kind.SwitchCase(arm):
		return s.locateBody(c, s.caseBodies(), arm)
	case at.part == whole && edge == kind.SwitchDefault:
		return c.locate(s.defaultSpan(c)), nil
	case at.part == whole && numbered && edge == kind.MatchArm(arm) && s.subject == subjectTrue:
		return s.locateBody(c, distinctBodies(append(s.nonDefaultBodies(), s.defaultTarget())), arm)
	case at.part == casePart && (edge == kind.IfTrue || edge == kind.IfFalse) && s.subject == subjectFalse && at.index < len(s.clauses):
		return c.locate(s.clauses[at.index].span), nil
	}
	return Location{}, c.mismatch()
}

func (s catchShape) resolve(c *Construct, at detail, edge kind.EdgeKind) (Location, Unmatched) {
	if at.part == catchType && edge == kind.Catch && at.index < len(s.types) {
		return c.locate(s.types[at.index]), nil
	}
	return Location{}, c.mismatch()
}

func (s finallyShape) resolve(c *Construct, at detail, edge kind.EdgeKind) (Location, Unmatched) {
	if at.part == whole && (edge == kind.Finally || edge == kind.FinallyException) {
		return c.locate(s.clause), nil
	}
	return Location{}, c.mismatch()
}

func (s switchShape) locateBody(c *Construct, bodies []bodyPos, arm uint32) (Location, Unmatched) {
	body, reason := rank(bodies, arm)
	if reason != nil {
		return Location{}, reason
	}
	return c.locate(s.bodySpan(c, body)), nil
}

func (s switchShape) nonDefaultBodies() []bodyPos {
	bodies := make([]bodyPos, 0, len(s.clauses)+1)
	for _, clause := range s.clauses {
		if !clause.isDefault {
			bodies = append(bodies, clause.body)
		}
	}
	return bodies
}

func (s switchShape) caseBodies() []bodyPos {
	return distinctBodies(s.nonDefaultBodies())
}

func (s switchShape) defaultTarget() bodyPos {
	for _, clause := range s.clauses {
		if clause.isDefault {
			return clause.body
		}
	}
	return bodyAtEnd
}

func (s switchShape) bodySpan(c *Construct, body bodyPos) Span {
	first, last := -1, -1
	for index, clause := range s.clauses {
		if clause.body != body {
			continue
		}
		if first < 0 {
			first = index
		}
		last = index
	}
	if first < 0 {
		return c.span
	}
	return joinSpans(s.clauses[first].span, s.clauses[last].span)
}

func (s switchShape) defaultSpan(c *Construct) Span {
	for _, clause := range s.clauses {
		if clause.isDefault {
			return clause.span
		}
	}
	return c.span
}

func distinctBodies(bodies []bodyPos) []bodyPos {
	slices.Sort(bodies)
	return slices.Compact(bodies)
}

func rank[T any](items []T, index uint32) (T, Unmatched) {
	if uint64(index) >= uint64(len(items)) {
		var none T
		return none, ArmOutOfRange{Arm: index, Arms: len(items)}
	}
	return items[index], nil
}

type Construct struct {
	span      Span
	offset    uint32
	endOffset uint32
	shape     shape
	marker    *Marker
}

func (c *Construct) Kind() ConstructKind {
	return c.shape.kind()
}

func (c *Construct) Span() Span {
	return c.span
}

func (c *Construct) Offset() uint32 {
	return c.offset
}

func (c *Construct) EndOffset() uint32 {
	return c.endOffset
}

func (c *Construct) Marker() (Marker, bool) {
	if c.marker == nil {
		return Marker{}, false
	}
	return *c.marker, true
}

func (c *Construct) Outcomes() []ConstructOutcome {
	return c.shape.outcomes(c)
}

func (c *Construct) isLoop() bool {
	_, loop := c.Kind().LoopKind()
	return loop
}

func (c *Construct) hasOutcome(edge kind.EdgeKind) bool {
	for _, outcome := range c.Outcomes() {
		if outcome.Kind == edge {
			return true
		}
	}
	return false
}

func (c *Construct) plain(edge kind.EdgeKind) ConstructOutcome {
	return ConstructOutcome{Kind: edge, Span: c.span}
}

func (c *Construct) locate(outcome Span) Location {
	return Location{Construct: c.Kind(), Span: c.span, OutcomeSpan: outcome}
}

func (c *Construct) mismatch() Unmatched {
	return KindMismatch{Construct: c.Kind()}
}

func (c *Construct) resolve(at detail, edge kind.EdgeKind) (Location, Unmatched) {
	return c.shape.resolve(c, at, edge)
}

func (c *Construct) EncodeJSON(e *strictjson.Encoder) {
	e.BeginObject()
	e.Key(fieldKind)
	c.Kind().EncodeJSON(e)
	e.Key(fieldSpan)
	c.span.EncodeJSON(e)
	e.Key(fieldOutcomes)
	strictjson.EncodeSlice(e, c.Outcomes(), func(e *strictjson.Encoder, outcome ConstructOutcome) { outcome.EncodeJSON(e) })
	if c.marker != nil {
		e.Key(fieldMarker)
		c.marker.EncodeJSON(e)
	}
	e.EndObject()
}

type constructID struct {
	span Span
	kind ConstructKind
}

func compareConstructIDs(a, b constructID) int {
	if order := compareSpans(a.span, b.span); order != 0 {
		return order
	}
	return cmp.Compare(a.kind, b.kind)
}

func (c *Construct) id() constructID {
	return constructID{span: c.span, kind: c.Kind()}
}

func find(constructs []Construct, id constructID) (*Construct, bool) {
	index, found := slices.BinarySearchFunc(constructs, id, func(construct Construct, id constructID) int {
		return compareConstructIDs(construct.id(), id)
	})
	if !found {
		return nil, false
	}
	return &constructs[index], true
}
