package gate

import (
	"fmt"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/outcomes"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/strictjson"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	fieldID         = "id"
	fieldKind       = "kind"
	fieldLine       = "line"
	fieldSpan       = "span"
	fieldBy         = "by"
	fieldType       = "type"
	fieldIs         = "is"
	fieldReason     = "reason"
	fieldFirst      = "first"
	fieldLeft       = "left"
	fieldComparison = "comparison"
	fieldRight      = "right"
	fieldIterates   = "iterates"
	fieldBecause    = "because"
	fieldTests      = "tests"
	fieldOutside    = "outside"
	fieldRan        = "ran"
	fieldProblem    = "problem"
	fieldPath       = "path"
	fieldChanged    = "changed"
	fieldParts      = "parts"
	fieldLines      = "lines"
	fieldRemoved    = "removed_before"
	fieldFunctions  = "functions"
	fieldKey        = "key"
	fieldInReport   = "in_report"
	fieldVerdict    = "verdict"
	fieldFindings   = "findings"
	fieldFiles      = "files"
	fieldUnloaded   = "unloaded"
	fieldUnmeasured = "unmeasured"

	fieldUncoveredLines    = "uncovered_lines"
	fieldUnreachableLines  = "unreachable_lines"
	fieldUnseenOutcomes    = "unseen_outcomes"
	fieldImpossible        = "impossible_outcomes"
	fieldLoopsNeverZero    = "loops_never_zero"
	fieldLoopsNonEmpty     = "loops_non_empty"
	fieldLoopsNeverTwice   = "loops_never_twice"
	fieldStrayMarkers      = "stray_markers"
	fieldOutcomesOutside   = "outcomes_outside_tests"
	fieldLoopsOutside      = "loops_outside_tests"
	byType                 = "type"
	byMarker               = "marker"
	byBounds               = "bounds"
	verdictPass            = "pass"
	verdictFindings        = "findings"
	wholeFile              = "whole_file"
	lineLocation           = "line %d"
	markedFormat           = "marked %s: %s"
	endedByType            = "the statement before it has type %s"
	iteratesFormat         = "it iterates %s"
	boundsFormat           = "its first check always holds: %s"
	redundantFormat        = "the marker is redundant: %s: %s"
	staleFormat            = "the marker is stale: %s in %s"
	labelSeparator         = ", "
	ranZeroText            = "ran zero times"
	ranTwiceText           = "ran two or more times"
	ranZeroName            = "zero"
	ranTwiceName           = "twice"
	exhaustiveName         = "exhaustive"
	exhaustiveReason       = "every value of its subject's type %s has an arm"
	truthyReason           = "its operand has type %s, which is always truthy"
	falsyReason            = "its operand has type %s, which is always falsy"
	nonNullReason          = "its operand has type %s, which is never null"
	nullReason             = "its operand has type %s, which is always null"
	outcomeCannotBeTaken   = "outcome %s %s cannot be taken"
	loopCannotRunZeroTimes = "loop %s cannot run zero times"
	lineCannotRun          = "line %s cannot run"
	outcomeWasTaken        = "outcome %s %s was taken"
	loopRanZeroTimes       = "loop %s ran zero times"
	lineRan                = "line %s ran"
)

type OutcomeFinding struct {
	ID   report.OutcomeID
	Kind kind.EdgeKind
	Line cfg.Line
	Span *report.Span
}

func findingOf(outcome report.Outcome) OutcomeFinding {
	probe := outcome.Probe()
	return OutcomeFinding{ID: probe.ID, Kind: probe.Kind.Get(), Line: probe.Line, Span: probe.Span}
}

func (f OutcomeFinding) location() string {
	if f.Span == nil {
		return fmt.Sprintf(lineLocation, f.Line.Get())
	}
	return f.Span.String()
}

func (f OutcomeFinding) encodeFields(e *strictjson.Encoder) {
	e.Key(fieldID)
	f.ID.EncodeJSON(e)
	e.Key(fieldKind)
	f.Kind.EncodeJSON(e)
	e.Key(fieldLine)
	e.Uint(uint64(f.Line.Get()))
	e.Key(fieldSpan)
	if f.Span == nil {
		e.Null()
		return
	}
	report.EncodeSpan(e, *f.Span)
}

type Fact uint8

const (
	Exhaustive Fact = iota
	Truthy
	Falsy
	NonNull
	Null
)

var factOfAlways = [...]Fact{outcomes.Truthy: Truthy, outcomes.Falsy: Falsy, outcomes.NonNull: NonNull, outcomes.Null: Null}

var factNames = [...]string{Exhaustive: exhaustiveName, Truthy: outcomes.Truthy.String(), Falsy: outcomes.Falsy.String(), NonNull: outcomes.NonNull.String(), Null: outcomes.Null.String()}

var factReasons = [...]string{Exhaustive: exhaustiveReason, Truthy: truthyReason, Falsy: falsyReason, NonNull: nonNullReason, Null: nullReason}

func (f Fact) String() string { return factNames[f] }

type reason interface {
	fmt.Stringer
	encodeFields(e *strictjson.Encoder)
}

type Proof interface {
	reason
	proof()
}

type Ended interface {
	reason
	ended()
}

type NonEmpty interface {
	reason
	nonEmpty()
}

type TypeProof struct {
	Type string
	Is   Fact
}

type EndedByType struct {
	Type string
}

type IteratesType struct {
	Type string
}

type FirstCheck struct {
	First outcomes.Check
}

type MarkedImpossible struct {
	Reason string
}

type MarkedNonEmpty struct {
	Reason string
}

func (p TypeProof) String() string    { return fmt.Sprintf(factReasons[p.Is], p.Type) }
func (p EndedByType) String() string  { return fmt.Sprintf(endedByType, p.Type) }
func (p IteratesType) String() string { return fmt.Sprintf(iteratesFormat, p.Type) }
func (p FirstCheck) String() string   { return fmt.Sprintf(boundsFormat, p.First) }
func (p MarkedImpossible) String() string {
	return fmt.Sprintf(markedFormat, syntax.ImpossibleDirective, p.Reason)
}

func (p MarkedNonEmpty) String() string {
	return fmt.Sprintf(markedFormat, syntax.NonEmptyDirective, p.Reason)
}

func encodeBy(e *strictjson.Encoder, by, key, value string) {
	e.Key(fieldBy)
	e.String(by)
	e.Key(key)
	e.String(value)
}

func (p TypeProof) encodeFields(e *strictjson.Encoder) {
	encodeBy(e, byType, fieldType, p.Type)
	e.Key(fieldIs)
	e.String(p.Is.String())
}

func (p EndedByType) encodeFields(e *strictjson.Encoder)  { encodeBy(e, byType, fieldType, p.Type) }
func (p IteratesType) encodeFields(e *strictjson.Encoder) { encodeBy(e, byType, fieldType, p.Type) }
func (p MarkedImpossible) encodeFields(e *strictjson.Encoder) {
	encodeBy(e, byMarker, fieldReason, p.Reason)
}

func (p MarkedNonEmpty) encodeFields(e *strictjson.Encoder) {
	encodeBy(e, byMarker, fieldReason, p.Reason)
}

func (p FirstCheck) encodeFields(e *strictjson.Encoder) {
	e.Key(fieldBy)
	e.String(byBounds)
	e.Key(fieldFirst)
	e.BeginObject()
	e.Key(fieldLeft)
	e.Int(p.First.Left)
	e.Key(fieldComparison)
	e.String(p.First.Comparison.String())
	e.Key(fieldRight)
	e.Int(p.First.Right)
	e.EndObject()
}

func (TypeProof) proof()         {}
func (MarkedImpossible) proof()  {}
func (EndedByType) ended()       {}
func (MarkedImpossible) ended()  {}
func (IteratesType) nonEmpty()   {}
func (FirstCheck) nonEmpty()     {}
func (MarkedNonEmpty) nonEmpty() {}

type ImpossibleOutcome struct {
	Outcome OutcomeFinding
	Because Proof
}

type UnreachableLine struct {
	Line    cfg.Line
	Because Ended
}

type LoopFinding struct {
	ID   report.LoopID
	Kind cfg.LoopShape
	Line cfg.Line
}

func loopFindingOf(looped report.Loop) LoopFinding {
	probe := looped.Probe()
	return LoopFinding{ID: probe.ID, Kind: probe.Kind.Get(), Line: probe.Line}
}

func (f LoopFinding) encodeFields(e *strictjson.Encoder) {
	e.Key(fieldID)
	f.ID.EncodeJSON(e)
	e.Key(fieldKind)
	f.Kind.EncodeJSON(e)
	e.Key(fieldLine)
	e.Uint(uint64(f.Line.Get()))
}

type NeverZero struct {
	Loop     LoopFinding
	Iterates *string
}

type NonEmptyLoop struct {
	Loop    LoopFinding
	Because NonEmpty
}

type LineTests struct {
	Line    cfg.Line
	Tests   []string
	Outside []string
}

type OutcomeOutside struct {
	Outcome OutcomeFinding
	Outside []string
}

type Ran uint8

const (
	RanZero Ran = iota
	RanTwice
)

var ranNames = [...]string{RanZero: ranZeroName, RanTwice: ranTwiceName}

var ranTexts = [...]string{RanZero: ranZeroText, RanTwice: ranTwiceText}

func (r Ran) String() string { return ranTexts[r] }

type LoopOutside struct {
	Loop    LoopFinding
	Ran     Ran
	Outside []string
}

type MarkerFinding struct {
	Line    cfg.Line
	Problem string
}

func strayFinding(marker syntax.StrayMarker) MarkerFinding {
	return MarkerFinding{Line: marker.Line, Problem: marker.Problem.String()}
}

func redundantFinding(line cfg.Line, subject string, proven fmt.Stringer) MarkerFinding {
	return MarkerFinding{Line: line, Problem: fmt.Sprintf(redundantFormat, subject, proven)}
}

func staleFinding(line cfg.Line, happened string, subjects []string) MarkerFinding {
	return MarkerFinding{Line: line, Problem: fmt.Sprintf(staleFormat, happened, strings.Join(subjects, labelSeparator))}
}

type FunctionResult struct {
	Key                  cfg.FunctionKey
	Span                 syntax.Span
	InReport             bool
	UncoveredLines       []cfg.Line
	UnreachableLines     []UnreachableLine
	UnseenOutcomes       []OutcomeFinding
	ImpossibleOutcomes   []ImpossibleOutcome
	LoopsNeverZero       []NeverZero
	LoopsNonEmpty        []NonEmptyLoop
	LoopsNeverTwice      []LoopFinding
	StrayMarkers         []MarkerFinding
	OutcomesOutsideTests []OutcomeOutside
	LoopsOutsideTests    []LoopOutside
	Lines                []LineTests
	Paths                *PathCoverage
}

func (f *FunctionResult) findings() int {
	return len(f.UncoveredLines) + len(f.UnseenOutcomes) + len(f.LoopsNeverZero) + len(f.LoopsNeverTwice) + len(f.StrayMarkers) + f.Paths.findings()
}

type FileResult struct {
	Path      report.SourcePath
	Functions []FunctionResult
}

type ChangedParts struct {
	Lines         []uint32
	RemovedBefore []uint32
}

type UnloadedFile struct {
	Path  report.SourcePath
	Parts *ChangedParts
}

type Unmeasured struct {
	Path   string
	Reason string
}

type Result struct {
	Files      []FileResult
	Unloaded   []UnloadedFile
	Unmeasured []Unmeasured
}

func (r *Result) Findings() int {
	total := len(r.Unloaded)
	for _, file := range r.Files {
		for index := range file.Functions {
			total += file.Functions[index].findings()
		}
	}
	return total
}

func (r *Result) Verdict() failure.Verdict {
	if r.Findings() == 0 {
		return failure.Clean
	}
	return failure.Findings
}
