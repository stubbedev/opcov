package syntax

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/encoding"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	directivePrefix      = "opcov:"
	directiveNonEmpty    = "non-empty"
	directiveImpossible  = "impossible"
	claimNonEmptyName    = "non_empty"
	claimImpossibleName  = "impossible"
	fieldClaim           = "claim"
	fieldReason          = "reason"
	asciiWhitespace      = " \t\n\f\r"
	problemNoReason      = "`opcov: %s` needs a reason after it"
	problemUnknown       = "`opcov: %s` is not a known marker"
	problemNoLoop        = "no loop starts on this line"
	problemSeveralLoops  = "%d loops start on this line, so the marker names none of them"
	problemLoopOutcome   = "%s is a loop outcome: a loop that cannot run zero times takes `opcov: non-empty`"
	problemNoOutcome     = "no construct starting on this line has a %s outcome"
	problemSeveralTarget = "%d constructs starting on this line have a %s outcome, so the marker names none of them"
	problemUnnamed       = "`opcov: impossible` names the outcome it rules out, such as `opcov: impossible IfFalse <reason>`, except on a function's closing line"
)

type Directive uint8

const (
	NonEmptyDirective Directive = iota
	ImpossibleDirective
)

var directives = [...]Directive{NonEmptyDirective, ImpossibleDirective}

var directiveWords = [...]string{NonEmptyDirective: directiveNonEmpty, ImpossibleDirective: directiveImpossible}

func (d Directive) String() string {
	return directiveWords[d]
}

type Claim interface {
	EncodeJSON(e *strictjson.Encoder)
	claim()
}

type NonEmpty struct{}

type Impossible struct {
	Kind kind.EdgeKind
}

func (NonEmpty) EncodeJSON(e *strictjson.Encoder) {
	e.String(claimNonEmptyName)
}

func (c Impossible) EncodeJSON(e *strictjson.Encoder) {
	e.BeginObject()
	e.Key(claimImpossibleName)
	c.Kind.EncodeJSON(e)
	e.EndObject()
}

func (NonEmpty) claim()   {}
func (Impossible) claim() {}

type Marker struct {
	Claim  Claim
	Reason string
}

func (m *Marker) EncodeJSON(e *strictjson.Encoder) {
	e.BeginObject()
	e.Key(fieldClaim)
	m.Claim.EncodeJSON(e)
	e.Key(fieldReason)
	e.String(m.Reason)
	e.EndObject()
}

type MarkerProblem interface {
	fmt.Stringer
	markerProblem()
}

type NoReason struct {
	Directive Directive
}

type UnknownDirective struct {
	Text string
}

type NoLoop struct{}

type SeveralLoops struct {
	Count int
}

type LoopOutcome struct {
	Kind kind.EdgeKind
}

type NoOutcome struct {
	Kind kind.EdgeKind
}

type SeveralOutcomes struct {
	Kind       kind.EdgeKind
	Constructs int
}

type Unnamed struct{}

func (p NoReason) String() string         { return fmt.Sprintf(problemNoReason, p.Directive) }
func (p UnknownDirective) String() string { return fmt.Sprintf(problemUnknown, p.Text) }
func (NoLoop) String() string             { return problemNoLoop }
func (p SeveralLoops) String() string     { return fmt.Sprintf(problemSeveralLoops, p.Count) }
func (p LoopOutcome) String() string      { return fmt.Sprintf(problemLoopOutcome, p.Kind) }
func (p NoOutcome) String() string        { return fmt.Sprintf(problemNoOutcome, p.Kind) }
func (p SeveralOutcomes) String() string {
	return fmt.Sprintf(problemSeveralTarget, p.Constructs, p.Kind)
}
func (Unnamed) String() string { return problemUnnamed }

func (NoReason) markerProblem()         {}
func (UnknownDirective) markerProblem() {}
func (NoLoop) markerProblem()           {}
func (SeveralLoops) markerProblem()     {}
func (LoopOutcome) markerProblem()      {}
func (NoOutcome) markerProblem()        {}
func (SeveralOutcomes) markerProblem()  {}
func (Unnamed) markerProblem()          {}

type StrayMarker struct {
	Line    cfg.Line
	Problem MarkerProblem
}

type request interface {
	attach(functions []FunctionSource, line cfg.Line, reason string) MarkerProblem
}

type nonEmptyRequest struct{}

type outcomeRequest struct {
	kind kind.EdgeKind
}

type closingLineRequest struct{}

type rawMarker struct {
	offset  uint32
	request request
	reason  string
	problem MarkerProblem
}

func isASCIIWhitespace(c byte) bool {
	return strings.IndexByte(asciiWhitespace, c) >= 0
}

func trimASCII(text string) string {
	return strings.Trim(text, asciiWhitespace)
}

func splitWord(text string) (string, string) {
	end := strings.IndexAny(text, asciiWhitespace)
	if end < 0 {
		return text, ""
	}
	return text[:end], text[end:]
}

func directiveOf(rest string) (Directive, string, bool) {
	for _, directive := range directives {
		after, found := strings.CutPrefix(rest, directive.String())
		if found && (after == "" || isASCIIWhitespace(after[0])) {
			return directive, trimASCII(after), true
		}
	}
	return 0, "", false
}

func parseRequest(directive Directive, after string) (request, string, MarkerProblem) {
	if directive == NonEmptyDirective {
		return nonEmptyRequest{}, after, nil
	}
	word, remainder := splitWord(after)
	edge, named := kind.Named(word)
	switch {
	case !named:
		return closingLineRequest{}, after, nil
	case edge.IsLoop():
		return nil, "", LoopOutcome{Kind: edge}
	}
	return outcomeRequest{kind: edge}, trimASCII(remainder), nil
}

func parseMarker(offset uint32, comment string) (rawMarker, bool) {
	body, line := strings.CutPrefix(comment, lineCommentOpen)
	if !line {
		body, line = strings.CutPrefix(comment, hashCommentOpen)
	}
	if !line {
		return rawMarker{}, false
	}
	rest, marked := strings.CutPrefix(trimASCII(body), directivePrefix)
	if !marked {
		return rawMarker{}, false
	}
	rest = trimASCII(rest)
	directive, after, known := directiveOf(rest)
	if !known {
		return rawMarker{offset: offset, problem: UnknownDirective{Text: encoding.Encode(rest)}}, true
	}
	request, reason, problem := parseRequest(directive, after)
	switch {
	case problem != nil:
		return rawMarker{offset: offset, problem: problem}, true
	case reason == "":
		return rawMarker{offset: offset, problem: NoReason{Directive: directive}}, true
	}
	return rawMarker{offset: offset, request: request, reason: encoding.Encode(reason)}, true
}

func markers(src string, version token.Version) []rawMarker {
	if !strings.Contains(src, directivePrefix) {
		return nil
	}
	var found []rawMarker
	for _, tok := range lexer.Lex(src, version) {
		if tok.Kind != token.Comment {
			continue
		}
		if marker, ok := parseMarker(tok.Start, tok.Text(src)); ok {
			found = append(found, marker)
		}
	}
	return found
}
