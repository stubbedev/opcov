package syntax_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	goldenFunctionCases = "golden_functions.txt"
	markerCases         = "markers.cases"
	keyCases            = "keys.cases"
	keyListCases        = "key_lists.cases"
	declarationCases    = "declarations.cases"
	markerMarked        = "marked"
	markerStray         = "stray"
	markerClosing       = "closing"
	keySpan             = "span"
	keyText             = "text"
	keyMissing          = "missing"
	claimNonEmpty       = "non-empty"
	closureSelector     = "closure"
	lineFeed            = "\n"
	rootsFile           = "roots.php"
	rootsClosures       = 24
	brokenFile          = "broken.php"
	brokenLine          = 2
	hookFile            = "hook.php"
	latin1File          = "latin1.php"
	latin1Path          = "/srv/\xe9%.php"
	latin1Keys          = "{main}@/srv/%E9%25.php Caf%E9\\%E9t%E9 Caf%E9\\Ma%EFs::r%E9sum%E9 Caf%E9\\Ma%EFs::$%E9::get {closure}@/srv/%E9%25.php:8-8"

	errMarkers        = "%s: markers\n got %q\nwant %q"
	errKeyCase        = "unknown key case %v"
	errSpanOf         = "%s: %s spans %s, want %s"
	errTextOf         = "%s: %s starts with %q, want %q"
	errFound          = "%s: %s exists, want none"
	errNotFoundKey    = "%s: %s: %v, want a not-found error"
	errKeys           = "%s: keys\n got %q\nwant %q"
	errClosures       = "%s: %d closures, want %d"
	errDeclaration    = "%s: %s starts on line %s and is declared on line %s, want %s and %s"
	errNoClosure      = "%s: no closure"
	errParseFailure   = "%s: %v, want a parse error on line %d"
	errErrorPath      = "%s: the error names %s"
	errHookAccepted   = "%s: a hook named `reset` was keyed"
	errHookError      = "%s: %v, want an unknown hook or a parse error"
	errUnmatchedCount = "%d unmatched outcomes, want %d"
)

func TestFixturesProduceTheExpectedFunctionsAndConstructs(t *testing.T) {
	for _, name := range casefile.Strings(t, goldenFunctionCases) {
		file := parseNamed(t, name+scripts.Extension)
		actual := encodeFunctions(t, name, file.Functions())
		goldenPath := filepath.Join(goldenFixtures, name+jsonExtension)
		data, err := os.ReadFile(goldenPath)
		if err != nil {
			t.Fatalf(errRead, goldenPath, err)
		}
		expected := unmarshal(t, goldenPath, data)
		if !sameJSON(actual, expected) {
			t.Errorf(errGoldenJSON, name, marshalIndent(actual), marshalIndent(expected))
		}
	}
}

func claimText(claim syntax.Claim) string {
	if impossible, isImpossible := claim.(syntax.Impossible); isImpossible {
		return impossible.Kind.String()
	}
	return claimNonEmpty
}

func markerRows(file *syntax.SourceFile) [][]string {
	var rows [][]string
	for index := range file.Functions() {
		source := &file.Functions()[index]
		for at := range source.Constructs() {
			construct := &source.Constructs()[at]
			if marker, marked := construct.Marker(); marked {
				rows = append(rows, []string{markerMarked, construct.Span().Start.Line.String(), construct.Kind().String(), claimText(marker.Claim), marker.Reason})
			}
		}
		if reason, marked := source.ClosingMarker(); marked {
			rows = append(rows, []string{markerClosing, source.Key().String(), reason})
		}
	}
	for _, stray := range file.StrayMarkers() {
		rows = append(rows, []string{markerStray, stray.Line.String(), stray.Problem.String()})
	}
	return rows
}

func joinRows(rows [][]string) []string {
	joined := make([]string, len(rows))
	for index, row := range rows {
		joined[index] = strings.Join(row, lineFeed)
	}
	return joined
}

func TestMarkersAcknowledgeTheConstructStartingOnTheirLine(t *testing.T) {
	expected := map[string][][]string{}
	var files []string
	for _, fields := range casefile.Read(t, markerCases) {
		if _, seen := expected[fields[0]]; !seen {
			files = append(files, fields[0])
		}
		expected[fields[0]] = append(expected[fields[0]], fields[1:])
	}
	for _, name := range files {
		got, want := joinRows(markerRows(parseNamed(t, name))), joinRows(expected[name])
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf(errMarkers, name, got, want)
		}
	}
}

func TestFunctionsAreKeyedLikeTheEngine(t *testing.T) {
	files := map[string]*syntax.SourceFile{}
	sources := map[string]string{}
	for _, fields := range casefile.Read(t, keyCases) {
		check, name, key := fields[0], fields[1], fields[2]
		file, parsed := files[name]
		if !parsed {
			sources[name] = readSource(t, name)
			file = parseSource(t, name, sources[name])
			files[name] = file
		}
		switch check {
		case keySpan:
			if span := function(t, file, key).Span().String(); span != fields[3] {
				t.Errorf(errSpanOf, name, key, span, fields[3])
			}
		case keyText:
			if text := textAt(sources[name], function(t, file, key).Span()); !strings.HasPrefix(text, fields[3]) {
				t.Errorf(errTextOf, name, key, text, fields[3])
			}
		case keyMissing:
			if _, err := file.Function(functionKey(t, key)); err == nil {
				t.Errorf(errFound, name, key)
			} else if _, notFound := asError[*syntax.NotFoundError](err); !notFound {
				t.Errorf(errNotFoundKey, name, key, err)
			}
		default:
			t.Fatalf(errKeyCase, fields)
		}
	}
}

func textAt(src string, span syntax.Span) string {
	line := strings.Split(src, lineFeed)[span.Start.Line.Get()-1]
	return line[span.Start.Column-1:]
}

func TestEveryFunctionOfAFileIsKeyedOnce(t *testing.T) {
	for _, fields := range casefile.Read(t, keyListCases) {
		file := parseNamed(t, fields[0])
		keys := make([]cfg.FunctionKey, len(file.Functions()))
		for index := range file.Functions() {
			keys[index] = file.Functions()[index].Key()
		}
		slices.SortFunc(keys, cfg.CompareFunctionKeys)
		got := make([]string, len(keys))
		for index, key := range keys {
			got[index] = key.String()
		}
		if !slices.Equal(got, fields[1:]) {
			t.Errorf(errKeys, fields[0], got, fields[1:])
		}
	}
	closures := 0
	for _, source := range parseNamed(t, rootsFile).Functions() {
		if _, closure := source.Key().(cfg.ClosureKey); closure {
			closures++
		}
	}
	if closures != rootsClosures {
		t.Errorf(errClosures, rootsFile, closures, rootsClosures)
	}
}

func onlyClosure(t *testing.T, name string, file *syntax.SourceFile) *syntax.FunctionSource {
	t.Helper()
	for index := range file.Functions() {
		if _, closure := file.Functions()[index].Key().(cfg.ClosureKey); closure {
			return &file.Functions()[index]
		}
	}
	t.Fatalf(errNoClosure, name)
	return nil
}

func TestADeclarationLineIsTheFirstLineAfterAnyAttributes(t *testing.T) {
	for _, fields := range casefile.Fixed(t, declarationCases, 4) {
		file := parseNamed(t, fields[0])
		var source *syntax.FunctionSource
		if fields[1] == closureSelector {
			source = onlyClosure(t, fields[0], file)
		} else {
			source = function(t, file, fields[1])
		}
		start, declared := source.Span().Start.Line.String(), source.Declaration().String()
		if start != fields[2] || declared != fields[3] {
			t.Errorf(errDeclaration, fields[0], fields[1], start, declared, fields[2], fields[3])
		}
	}
}

func TestParseFailuresNameTheFileAndPosition(t *testing.T) {
	_, err := syntax.Parse(filePath(t, brokenFile), readSource(t, brokenFile))
	failure, isSyntax := asError[*syntax.SyntaxError](err)
	if !isSyntax {
		t.Fatalf(errParseFailure, brokenFile, err, brokenLine)
	}
	if failure.Path.String() != brokenFile {
		t.Errorf(errErrorPath, brokenFile, failure.Path)
	}
	parse, isParse := failure.Kind.(syntax.ParseFailure)
	if !isParse || parse.Position.Line.Get() != brokenLine {
		t.Errorf(errParseFailure, brokenFile, err, brokenLine)
	}
}

func TestUnknownPropertyHooksAreRejected(t *testing.T) {
	_, err := syntax.Parse(filePath(t, hookFile), readSource(t, hookFile))
	if err == nil {
		t.Fatalf(errHookAccepted, hookFile)
	}
	failure, isSyntax := asError[*syntax.SyntaxError](err)
	if !isSyntax {
		t.Fatalf(errHookError, hookFile, err)
	}
	switch failure.Kind.(type) {
	case syntax.UnknownPropertyHook, syntax.ParseFailure:
	default:
		t.Errorf(errHookError, hookFile, err)
	}
}

func TestNamesThatAreNotUTF8AreKeyedInTheCanonicalEncoding(t *testing.T) {
	file := parseSource(t, latin1Path, readSource(t, latin1File))
	got := make([]string, len(file.Functions()))
	for index := range file.Functions() {
		got[index] = file.Functions()[index].Key().String()
	}
	if want := strings.Fields(latin1Keys); !slices.Equal(got, want) {
		t.Errorf(errKeys, latin1File, got, want)
	}
}
