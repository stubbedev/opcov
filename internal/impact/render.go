package impact

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	fieldVerdict     = "verdict"
	fieldTests       = "tests"
	fieldClasses     = "classes"
	fieldChanges     = "changes"
	fieldOld         = "old"
	fieldNew         = "new"
	fieldEffect      = "effect"
	fieldFunctions   = "functions"
	fieldOutside     = "outside"
	fieldReason      = "reason"
	fieldFileTests   = "file_tests"
	fieldFileOutside = "file_outside"
	fieldKey         = "key"
	fieldFirst       = "first"
	fieldLast        = "last"
	fieldLines       = "lines"
	fieldOutcomes    = "outcomes"
	fieldCovered     = "covered"
	fieldTotal       = "total"
	verdictBounded   = "bounded"
	verdictUnbounded = "unbounded"

	wholeFileTests   = "  whole file: %d test(s) ran it in the baseline\n"
	wholeFileOutside = "  whole file: ran outside tests in %s\n"
	onlyComments     = "  no function changed: only comments and whitespace\n"
	functionLine     = "  %s (base lines %s-%s): %d/%d lines and %d/%d outcomes covered, reached by %d test(s)\n"
	testLine         = "    %s\n"
	outsideLine      = "    outside tests: %s\n"
	wholeFileLine    = "  deleted or renamed: every test that ran it, %d test(s)\n"
	testClassesLine  = "  test classes: %s\n"
	newFileBare      = "  new file without classes: reachable only from changed code\n"
	newFileLine      = "  new file: %s\n"
	neverLoadedLine  = "  no baseline test loaded it\n"
	ignoredLine      = "  ignored\n"
	unboundedLine    = "  run every test: %s\n"
	verdictEvery     = "impact: run every test, %d change(s) cannot be bounded by the baseline\n"
	verdictRun       = "impact: run %d test(s) and %d test class(es)\n"
	listSeparator    = ", "
	lineEnd          = "\n"

	filterQuoted      = `\^$.|?*+()[]{}/#-`
	filterEscape      = `\`
	filterClass       = "::"
	filterMethodsOpen = "::(?:"
	filterAlternative = "|"
	filterMethodsEnd  = ")(?: |$)"
	filterOpen        = "/^(?:"
	filterClose       = ")/i"
	dataSetSeparators = "# "
)

func encodeStrings(e *strictjson.Encoder, items []string) {
	strictjson.EncodeSlice(e, items, func(e *strictjson.Encoder, item string) { e.String(item) })
}

func encodeBuckets(e *strictjson.Encoder, buckets []report.Bucket) {
	strictjson.EncodeSlice(e, buckets, func(e *strictjson.Encoder, bucket report.Bucket) { report.EncodeSubject(e, bucket) })
}

func encodeOutside(e *strictjson.Encoder, key string, buckets []report.Bucket) {
	if len(buckets) > 0 {
		e.Key(key)
		encodeBuckets(e, buckets)
	}
}

func encodeCoverage(e *strictjson.Encoder, key string, c Coverage) {
	e.Key(key)
	e.BeginObject()
	e.Key(fieldCovered)
	e.Uint(uint64(c.Covered))
	e.Key(fieldTotal)
	e.Uint(uint64(c.Total))
	e.EndObject()
}

func EncodeFunction(e *strictjson.Encoder, f FunctionImpact) {
	e.BeginObject()
	e.Key(fieldKey)
	e.String(f.Key)
	e.Key(fieldFirst)
	e.Uint(uint64(f.First.Get()))
	e.Key(fieldLast)
	e.Uint(uint64(f.Last.Get()))
	encodeCoverage(e, fieldLines, f.Lines)
	encodeCoverage(e, fieldOutcomes, f.Outcomes)
	e.Key(fieldTests)
	encodeStrings(e, f.Tests)
	encodeOutside(e, fieldOutside, f.Outside)
	e.EndObject()
}

func (f FunctionsChanged) encode(e *strictjson.Encoder) {
	e.Key(fieldFunctions)
	strictjson.EncodeSlice(e, f.Functions, EncodeFunction)
}

func (w WholeFile) encode(e *strictjson.Encoder) {
	e.Key(fieldTests)
	encodeStrings(e, w.tests)
	encodeOutside(e, fieldOutside, w.outside)
}

func (t TestClasses) encode(e *strictjson.Encoder) {
	e.Key(fieldClasses)
	encodeStrings(e, t.Classes)
}

func (n NewFile) encode(e *strictjson.Encoder) {
	e.Key(fieldClasses)
	encodeStrings(e, n.Classes)
}

func (NeverLoaded) encode(*strictjson.Encoder) {}
func (Ignored) encode(*strictjson.Encoder)     {}

func (u Unbounded) encode(e *strictjson.Encoder) {
	e.Key(fieldReason)
	e.String(u.Reason.String())
}

func encodePath(e *strictjson.Encoder, key, path string) {
	e.Key(key)
	if path == "" {
		e.Null()
		return
	}
	e.String(path)
}

func encodeChange(e *strictjson.Encoder, c ChangeImpact) {
	e.BeginObject()
	encodePath(e, fieldOld, c.Old)
	encodePath(e, fieldNew, c.New)
	e.Key(fieldEffect)
	e.String(c.Effect.name())
	c.Effect.encode(e)
	if c.WholeFiles {
		e.Key(fieldFileTests)
		encodeStrings(e, c.FileTests)
	}
	encodeOutside(e, fieldFileOutside, c.FileOutside)
	e.EndObject()
}

func RenderJSON(w io.Writer, r *Result) error {
	var e strictjson.Encoder
	e.BeginObject()
	e.Key(fieldVerdict)
	if r.Bounded {
		e.String(verdictBounded)
	} else {
		e.String(verdictUnbounded)
	}
	e.Key(fieldTests)
	encodeStrings(&e, r.Tests)
	e.Key(fieldClasses)
	encodeStrings(&e, r.Classes)
	e.Key(fieldChanges)
	strictjson.EncodeSlice(&e, r.Changes, encodeChange)
	e.EndObject()
	encoded, err := e.Bytes()
	if err != nil {
		return err
	}
	_, err = w.Write(append(encoded, lineEnd...))
	return err
}

func (f FunctionsChanged) render(out *strings.Builder) {
	if len(f.Functions) == 0 {
		out.WriteString(onlyComments)
		return
	}
	for _, function := range f.Functions {
		fmt.Fprintf(out, functionLine, function.Key, function.First, function.Last,
			function.Lines.Covered, function.Lines.Total, function.Outcomes.Covered, function.Outcomes.Total, len(function.Tests))
		for _, test := range function.Tests {
			fmt.Fprintf(out, testLine, test)
		}
		for _, bucket := range function.Outside {
			fmt.Fprintf(out, outsideLine, bucket)
		}
	}
}

func (w WholeFile) render(out *strings.Builder) {
	fmt.Fprintf(out, wholeFileLine, len(w.tests))
	for _, bucket := range w.outside {
		fmt.Fprintf(out, outsideLine, bucket)
	}
}

func (t TestClasses) render(out *strings.Builder) {
	fmt.Fprintf(out, testClassesLine, strings.Join(t.Classes, listSeparator))
}

func (n NewFile) render(out *strings.Builder) {
	if len(n.Classes) == 0 {
		out.WriteString(newFileBare)
		return
	}
	fmt.Fprintf(out, newFileLine, strings.Join(n.Classes, listSeparator))
}

func (NeverLoaded) render(out *strings.Builder) { out.WriteString(neverLoadedLine) }
func (Ignored) render(out *strings.Builder)     { out.WriteString(ignoredLine) }

func (u Unbounded) render(out *strings.Builder) { fmt.Fprintf(out, unboundedLine, u.Reason) }

func RenderText(w io.Writer, r *Result) error {
	var out strings.Builder
	for _, change := range r.Changes {
		out.WriteString(change.Path() + lineEnd)
		change.Effect.render(&out)
		if change.WholeFiles {
			fmt.Fprintf(&out, wholeFileTests, len(change.FileTests))
		}
		for _, bucket := range change.FileOutside {
			fmt.Fprintf(&out, wholeFileOutside, bucket)
		}
	}
	if r.Bounded {
		fmt.Fprintf(&out, verdictRun, len(r.Tests), len(r.Classes))
	} else {
		fmt.Fprintf(&out, verdictEvery, r.unboundedChanges())
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func quoted(name string, out *strings.Builder) {
	for _, c := range name {
		if strings.ContainsRune(filterQuoted, c) {
			out.WriteString(filterEscape)
		}
		out.WriteRune(c)
	}
}

type Filter interface{ isFilter() }

type Expression struct{ Text string }

type Empty struct{}

type Unnamed struct{ Names []string }

func (Expression) isFilter() {}
func (Empty) isFilter()      {}
func (Unnamed) isFilter()    {}

func (r *Result) Filter() Filter {
	unnamed := slices.DeleteFunc(slices.Clone(r.Tests), func(name string) bool { return strings.Contains(name, filterClass) })
	if len(unnamed) > 0 {
		return Unnamed{Names: unnamed}
	}
	methods := map[string][]string{}
	var classes []string
	for _, name := range r.Tests {
		class, rest, _ := strings.Cut(name, filterClass)
		method := rest
		if end := strings.IndexAny(rest, dataSetSeparators); end >= 0 {
			method = rest[:end]
		}
		if _, seen := methods[class]; !seen {
			classes = append(classes, class)
		}
		methods[class] = append(methods[class], method)
	}
	slices.Sort(classes)
	alternatives := make([]string, 0, len(r.Classes)+len(classes))
	for _, class := range r.Classes {
		var alternative strings.Builder
		quoted(class, &alternative)
		alternative.WriteString(filterClass)
		alternatives = append(alternatives, alternative.String())
	}
	for _, class := range classes {
		var alternative strings.Builder
		quoted(class, &alternative)
		alternative.WriteString(filterMethodsOpen)
		names := methods[class]
		slices.Sort(names)
		for i, method := range slices.Compact(names) {
			if i > 0 {
				alternative.WriteString(filterAlternative)
			}
			quoted(method, &alternative)
		}
		alternative.WriteString(filterMethodsEnd)
		alternatives = append(alternatives, alternative.String())
	}
	if len(alternatives) == 0 {
		return Empty{}
	}
	return Expression{Text: filterOpen + strings.Join(alternatives, filterAlternative) + filterClose}
}
