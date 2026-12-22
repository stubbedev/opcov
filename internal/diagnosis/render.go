package diagnosis

import (
	"fmt"
	"io"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	missingLine   = "  %s: %s\n"
	outcomeLine   = "  %s %s %s on line %s%s: %s\n"
	excludedNote  = " (excluded from verdicts)"
	uncheckedLine = "doctor: %d eval()'d code entr%s not checked: eval()'d code has no source file to match\n"
	oneEntry      = "y"
	manyEntries   = "ies"
	summaryLine   = "doctor: %d of %d outcome(s) have no source construct\n"
	lineEnd       = "\n"

	fieldOutcomes  = "outcomes"
	fieldUnmatched = "unmatched"
	fieldUnchecked = "unchecked_eval_entries"
	fieldFiles     = "files"
	fieldPath      = "path"
	fieldMissing   = "missing_functions"
	fieldUnfound   = "unmatched_outcomes"
	fieldFunction  = "function"
	fieldReason    = "reason"
	fieldID        = "id"
	fieldKind      = "kind"
	fieldLine      = "line"
	fieldCounts    = "counts_toward_verdict"
)

func RenderText(w io.Writer, d *Diagnosis) error {
	var out strings.Builder
	for _, file := range d.Files {
		out.WriteString(file.Path.String() + lineEnd)
		for _, missing := range file.Missing {
			fmt.Fprintf(&out, missingLine, missing.Function, missing.Reason)
		}
		for _, outcome := range file.Outcomes {
			note := excludedNote
			if outcome.Kind.CountsTowardVerdict() {
				note = ""
			}
			fmt.Fprintf(&out, outcomeLine, outcome.Function, outcome.ID, outcome.Kind, outcome.Line, note, outcome.Reason)
		}
	}
	if d.Unchecked > 0 {
		ending := manyEntries
		if d.Unchecked == 1 {
			ending = oneEntry
		}
		fmt.Fprintf(&out, uncheckedLine, d.Unchecked, ending)
	}
	fmt.Fprintf(&out, summaryLine, d.Unmatched, d.Outcomes)
	_, err := io.WriteString(w, out.String())
	return err
}

func encodeMissing(e *strictjson.Encoder, missing MissingFunction) {
	e.BeginObject()
	e.Key(fieldFunction)
	cfg.EncodeFunctionKey(e, missing.Function)
	e.Key(fieldReason)
	e.String(missing.Reason)
	e.EndObject()
}

func encodeOutcome(e *strictjson.Encoder, outcome UnmatchedOutcome) {
	e.BeginObject()
	e.Key(fieldFunction)
	cfg.EncodeFunctionKey(e, outcome.Function)
	e.Key(fieldID)
	outcome.ID.EncodeJSON(e)
	e.Key(fieldKind)
	outcome.Kind.EncodeJSON(e)
	e.Key(fieldLine)
	outcome.Line.EncodeJSON(e)
	e.Key(fieldCounts)
	e.Bool(outcome.Kind.CountsTowardVerdict())
	e.Key(fieldReason)
	e.String(outcome.Reason)
	e.EndObject()
}

func encodeFile(e *strictjson.Encoder, file File) {
	e.BeginObject()
	e.Key(fieldPath)
	e.String(file.Path.String())
	e.Key(fieldMissing)
	strictjson.EncodeSlice(e, file.Missing, encodeMissing)
	e.Key(fieldUnfound)
	strictjson.EncodeSlice(e, file.Outcomes, encodeOutcome)
	e.EndObject()
}

func RenderJSON(w io.Writer, d *Diagnosis) error {
	var e strictjson.Encoder
	e.BeginObject()
	e.Key(fieldOutcomes)
	e.Uint(uint64(d.Outcomes))
	e.Key(fieldUnmatched)
	e.Uint(uint64(d.Unmatched))
	e.Key(fieldUnchecked)
	e.Uint(uint64(d.Unchecked))
	e.Key(fieldFiles)
	strictjson.EncodeSlice(&e, d.Files, encodeFile)
	e.EndObject()
	encoded, err := e.Bytes()
	if err != nil {
		return err
	}
	_, err = w.Write(append(encoded, lineEnd...))
	return err
}
