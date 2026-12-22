package gate

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	runFormat          = "%d-%d"
	functionHeading    = "  %s (%s %s)\n"
	lineWord           = "line"
	linesWord          = "lines"
	notInReportText    = "    not in the report: only its lines are checked\n"
	uncoveredText      = "    uncovered lines: %s\n"
	unreachableText    = "    line %s cannot run: %s\n"
	unseenText         = "    unseen outcome %s %s at %s\n"
	impossibleText     = "    outcome %s %s at %s cannot be taken: %s\n"
	neverZeroText      = "    loop %s (%s, line %s) never ran zero times"
	iteratesText       = "; it iterates %s, which may be empty"
	nonEmptyText       = "    loop %s (%s, line %s) cannot run zero times: %s\n"
	neverTwiceText     = "    loop %s (%s, line %s) never ran two or more times\n"
	markerText         = "    opcov marker on line %s: %s\n"
	outcomeOutsideText = "    outcome %s %s at %s was taken only outside tests: %s\n"
	loopOutsideText    = "    loop %s (%s, line %s) %s only outside tests: %s\n"
	lineTestsText      = "    line %s: %s\n"
	outsideTestsText   = "outside tests: %s"
	ranSeparator       = "; "
	wholeUnloadedText  = "  never loaded by any test: the whole file\n"
	unloadedText       = "  never loaded by any test: %s\n"
	changedLinesText   = "changed lines %s"
	removedBeforeText  = "lines removed before %s"
	unmeasuredText     = "not in the report: %s (%s)\n"
	cleanText          = "gate: pass, %d changed function(s) checked\n"
	findingsText       = "gate: %d finding(s) in %d changed function(s)"
	unloadedCountText  = " and %d changed file(s) no test loaded"
	lineEnd            = "\n"
	decimalBase        = 10
)

func ranges(lines []uint32) string {
	var parts []string
	for start := 0; start < len(lines); {
		end := start
		for end+1 < len(lines) && lines[end+1] == lines[end]+1 {
			end++
		}
		parts = append(parts, renderRun(lines[start], lines[end]))
		start = end + 1
	}
	return strings.Join(parts, labelSeparator)
}

func renderRun(first, last uint32) string {
	if first == last {
		return strconv.FormatUint(uint64(first), decimalBase)
	}
	return fmt.Sprintf(runFormat, first, last)
}

func numbers(lines []cfg.Line) []uint32 {
	plain := make([]uint32, len(lines))
	for index, line := range lines {
		plain[index] = line.Get()
	}
	return plain
}

func renderFunction(out *strings.Builder, function *FunctionResult) {
	first, last := function.Span.Start.Line.Get(), function.Span.End.Line.Get()
	word := linesWord
	if first == last {
		word = lineWord
	}
	fmt.Fprintf(out, functionHeading, function.Key, word, renderRun(first, last))
	if !function.InReport {
		out.WriteString(notInReportText)
	}
	if len(function.UncoveredLines) > 0 {
		fmt.Fprintf(out, uncoveredText, ranges(numbers(function.UncoveredLines)))
	}
	for _, unreachable := range function.UnreachableLines {
		fmt.Fprintf(out, unreachableText, unreachable.Line, unreachable.Because)
	}
	for _, outcome := range function.UnseenOutcomes {
		fmt.Fprintf(out, unseenText, outcome.ID, outcome.Kind, outcome.location())
	}
	for _, impossible := range function.ImpossibleOutcomes {
		outcome := impossible.Outcome
		fmt.Fprintf(out, impossibleText, outcome.ID, outcome.Kind, outcome.location(), impossible.Because)
	}
	for _, never := range function.LoopsNeverZero {
		looped := never.Loop
		fmt.Fprintf(out, neverZeroText, looped.ID, looped.Kind, looped.Line)
		if never.Iterates != nil {
			fmt.Fprintf(out, iteratesText, *never.Iterates)
		}
		out.WriteString(lineEnd)
	}
	for _, known := range function.LoopsNonEmpty {
		fmt.Fprintf(out, nonEmptyText, known.Loop.ID, known.Loop.Kind, known.Loop.Line, known.Because)
	}
	for _, looped := range function.LoopsNeverTwice {
		fmt.Fprintf(out, neverTwiceText, looped.ID, looped.Kind, looped.Line)
	}
	for _, marker := range function.StrayMarkers {
		fmt.Fprintf(out, markerText, marker.Line, marker.Problem)
	}
	function.Paths.renderText(out)
	renderOutside(out, function)
}

func renderOutside(out *strings.Builder, function *FunctionResult) {
	for _, outside := range function.OutcomesOutsideTests {
		outcome := outside.Outcome
		fmt.Fprintf(out, outcomeOutsideText, outcome.ID, outcome.Kind, outcome.location(), strings.Join(outside.Outside, labelSeparator))
	}
	for _, outside := range function.LoopsOutsideTests {
		looped := outside.Loop
		fmt.Fprintf(out, loopOutsideText, looped.ID, looped.Kind, looped.Line, outside.Ran, strings.Join(outside.Outside, labelSeparator))
	}
	for _, line := range function.Lines {
		var ran []string
		if len(line.Tests) > 0 {
			ran = append(ran, strings.Join(line.Tests, labelSeparator))
		}
		if len(line.Outside) > 0 {
			ran = append(ran, fmt.Sprintf(outsideTestsText, strings.Join(line.Outside, labelSeparator)))
		}
		if len(ran) > 0 {
			fmt.Fprintf(out, lineTestsText, line.Line, strings.Join(ran, ranSeparator))
		}
	}
}

func renderUnloaded(out *strings.Builder, parts *ChangedParts) {
	if parts == nil {
		out.WriteString(wholeUnloadedText)
		return
	}
	var described []string
	if len(parts.Lines) > 0 {
		described = append(described, fmt.Sprintf(changedLinesText, ranges(parts.Lines)))
	}
	if len(parts.RemovedBefore) > 0 {
		described = append(described, fmt.Sprintf(removedBeforeText, ranges(parts.RemovedBefore)))
	}
	fmt.Fprintf(out, unloadedText, strings.Join(described, ranSeparator))
}

func RenderText(w io.Writer, result *Result) error {
	var out strings.Builder
	checked := 0
	for _, file := range result.Files {
		out.WriteString(file.Path.String() + lineEnd)
		for index := range file.Functions {
			renderFunction(&out, &file.Functions[index])
			checked++
		}
	}
	for _, file := range result.Unloaded {
		out.WriteString(file.Path.String() + lineEnd)
		renderUnloaded(&out, file.Parts)
	}
	for _, unmeasured := range result.Unmeasured {
		fmt.Fprintf(&out, unmeasuredText, unmeasured.Path, unmeasured.Reason)
	}
	findings := result.Findings()
	if findings == 0 {
		fmt.Fprintf(&out, cleanText, checked)
	} else {
		fmt.Fprintf(&out, findingsText, findings, checked)
		if len(result.Unloaded) > 0 {
			fmt.Fprintf(&out, unloadedCountText, len(result.Unloaded))
		}
		out.WriteString(lineEnd)
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func encodeLine(e *strictjson.Encoder, line cfg.Line) { e.Uint(uint64(line.Get())) }

func encodeNumber(e *strictjson.Encoder, number uint32) { e.Uint(uint64(number)) }

func encodeString(e *strictjson.Encoder, text string) { e.String(text) }

func encodeOutcome(e *strictjson.Encoder, finding OutcomeFinding) {
	e.BeginObject()
	finding.encodeFields(e)
	e.EndObject()
}

func encodeLoop(e *strictjson.Encoder, finding LoopFinding) {
	e.BeginObject()
	finding.encodeFields(e)
	e.EndObject()
}

func encodeImpossible(e *strictjson.Encoder, impossible ImpossibleOutcome) {
	e.BeginObject()
	impossible.Outcome.encodeFields(e)
	impossible.Because.encodeFields(e)
	e.EndObject()
}

func encodeUnreachable(e *strictjson.Encoder, unreachable UnreachableLine) {
	e.BeginObject()
	e.Key(fieldLine)
	encodeLine(e, unreachable.Line)
	unreachable.Because.encodeFields(e)
	e.EndObject()
}

func encodeNeverZero(e *strictjson.Encoder, never NeverZero) {
	e.BeginObject()
	never.Loop.encodeFields(e)
	if never.Iterates != nil {
		e.Key(fieldIterates)
		e.String(*never.Iterates)
	}
	e.EndObject()
}

func encodeNonEmpty(e *strictjson.Encoder, known NonEmptyLoop) {
	e.BeginObject()
	known.Loop.encodeFields(e)
	e.Key(fieldBecause)
	e.BeginObject()
	known.Because.encodeFields(e)
	e.EndObject()
	e.EndObject()
}

func encodeMarker(e *strictjson.Encoder, marker MarkerFinding) {
	e.BeginObject()
	e.Key(fieldLine)
	encodeLine(e, marker.Line)
	e.Key(fieldProblem)
	e.String(marker.Problem)
	e.EndObject()
}

func encodeOutcomeOutside(e *strictjson.Encoder, outside OutcomeOutside) {
	e.BeginObject()
	outside.Outcome.encodeFields(e)
	e.Key(fieldOutside)
	strictjson.EncodeSlice(e, outside.Outside, encodeString)
	e.EndObject()
}

func encodeLoopOutside(e *strictjson.Encoder, outside LoopOutside) {
	e.BeginObject()
	outside.Loop.encodeFields(e)
	e.Key(fieldRan)
	e.String(ranNames[outside.Ran])
	e.Key(fieldOutside)
	strictjson.EncodeSlice(e, outside.Outside, encodeString)
	e.EndObject()
}

func encodeLineTests(e *strictjson.Encoder, line LineTests) {
	e.BeginObject()
	e.Key(fieldLine)
	encodeLine(e, line.Line)
	e.Key(fieldTests)
	strictjson.EncodeSlice(e, line.Tests, encodeString)
	if len(line.Outside) > 0 {
		e.Key(fieldOutside)
		strictjson.EncodeSlice(e, line.Outside, encodeString)
	}
	e.EndObject()
}

func encodeList[T any](e *strictjson.Encoder, key string, items []T, item func(*strictjson.Encoder, T)) {
	e.Key(key)
	strictjson.EncodeSlice(e, items, item)
}

func encodeFunction(e *strictjson.Encoder, function FunctionResult) {
	e.BeginObject()
	e.Key(fieldKey)
	e.String(function.Key.String())
	e.Key(fieldSpan)
	function.Span.EncodeJSON(e)
	e.Key(fieldInReport)
	e.Bool(function.InReport)
	encodeList(e, fieldUncoveredLines, function.UncoveredLines, encodeLine)
	encodeList(e, fieldUnreachableLines, function.UnreachableLines, encodeUnreachable)
	encodeList(e, fieldUnseenOutcomes, function.UnseenOutcomes, encodeOutcome)
	encodeList(e, fieldImpossible, function.ImpossibleOutcomes, encodeImpossible)
	encodeList(e, fieldLoopsNeverZero, function.LoopsNeverZero, encodeNeverZero)
	encodeList(e, fieldLoopsNonEmpty, function.LoopsNonEmpty, encodeNonEmpty)
	encodeList(e, fieldLoopsNeverTwice, function.LoopsNeverTwice, encodeLoop)
	encodeList(e, fieldStrayMarkers, function.StrayMarkers, encodeMarker)
	if len(function.OutcomesOutsideTests) > 0 {
		encodeList(e, fieldOutcomesOutside, function.OutcomesOutsideTests, encodeOutcomeOutside)
	}
	if len(function.LoopsOutsideTests) > 0 {
		encodeList(e, fieldLoopsOutside, function.LoopsOutsideTests, encodeLoopOutside)
	}
	function.Paths.encode(e)
	encodeList(e, fieldLines, function.Lines, encodeLineTests)
	e.EndObject()
}

func encodeFile(e *strictjson.Encoder, file FileResult) {
	e.BeginObject()
	e.Key(fieldPath)
	e.String(file.Path.String())
	encodeList(e, fieldFunctions, file.Functions, encodeFunction)
	e.EndObject()
}

func encodeUnloaded(e *strictjson.Encoder, file UnloadedFile) {
	e.BeginObject()
	e.Key(fieldPath)
	e.String(file.Path.String())
	e.Key(fieldChanged)
	if file.Parts == nil {
		e.String(wholeFile)
	} else {
		e.BeginObject()
		e.Key(fieldParts)
		e.BeginObject()
		encodeList(e, fieldLines, file.Parts.Lines, encodeNumber)
		encodeList(e, fieldRemoved, file.Parts.RemovedBefore, encodeNumber)
		e.EndObject()
		e.EndObject()
	}
	e.EndObject()
}

func encodeUnmeasured(e *strictjson.Encoder, unmeasured Unmeasured) {
	e.BeginObject()
	e.Key(fieldPath)
	e.String(unmeasured.Path)
	e.Key(fieldReason)
	e.String(unmeasured.Reason)
	e.EndObject()
}

func RenderJSON(w io.Writer, result *Result) error {
	var e strictjson.Encoder
	findings := result.Findings()
	e.BeginObject()
	e.Key(fieldVerdict)
	if findings == 0 {
		e.String(verdictPass)
	} else {
		e.String(verdictFindings)
	}
	e.Key(fieldFindings)
	e.Uint(uint64(findings))
	encodeList(&e, fieldFiles, result.Files, encodeFile)
	encodeList(&e, fieldUnloaded, result.Unloaded, encodeUnloaded)
	encodeList(&e, fieldUnmeasured, result.Unmeasured, encodeUnmeasured)
	e.EndObject()
	encoded, err := e.Bytes()
	if err != nil {
		return err
	}
	_, err = w.Write(append(encoded, lineEnd...))
	return err
}
