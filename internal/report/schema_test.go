package report

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	exampleFile          = "example.json"
	rejectedCases        = "schema_rejected.cases"
	parserOnlyCases      = "schema_parser_only.cases"
	acceptedCases        = "schema_accepted.cases"
	encodedCases         = "schema_encoded.cases"
	outcomeKindFragment  = `"CoalesceFallback"`
	functionsFragment    = `"functions":{`
	extraFunction        = `"functions":{"App\\Foo::zed":{"span":null,"outcomes":[],"loops":[]},`
	barKey               = `App\\Foo::bar`
	zedKey               = `App\\Foo::zed`
	trailingObject       = "{}"
	futureDocument       = `{"schema":"opcov-report/3","entirely":"different"}`
	futureSchema         = "opcov-report/3"
	garbageDocument      = `{"schema":"coverage/1"}`
	exampleTests         = 2
	exampleSubjects      = 3
	checkTrailing        = "trailing data"
	checkFunctionOrder   = "functions are written in key order"
	checkFuture          = "an unknown major version"
	checkGarbage         = "an unknown family"
	checkTestsRead       = "both tests are read"
	checkSubjectsRead    = "the bucket is read after the tests"
	checkDuplicateKind   = "a unit outcome kind is listed once"
	errFunctionOrder     = "%s: %s"
	errUnitKindDuplicate = "%s: %v"
)

func mutate(tb testing.TB, document, from, to string) string {
	tb.Helper()
	if !strings.Contains(document, from) {
		tb.Fatalf(errMissingFragment, from)
	}
	return strings.Replace(document, from, to, 1)
}

func roundTrips(t *testing.T, document string) Report {
	t.Helper()
	report := mustRead(t, document)
	sameBytes(t, checkRoundTrip, encoded(t, report), []byte(document))
	return report
}

func assertRejected(t *testing.T, name, document string) {
	t.Helper()
	if _, err := readString(document); err == nil {
		t.Errorf(errNotRejected, name)
	}
}

func TestEveryUnitOutcomeKindIsAccepted(t *testing.T) {
	example := testdata(t, exampleFile)
	seen := make(map[string]bool)
	for _, edge := range unitOutcomeKinds {
		var e strictjson.Encoder
		edge.EncodeJSON(&e)
		name, err := e.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		if seen[string(name)] {
			t.Errorf(errUnitKindDuplicate, checkDuplicateKind, edge)
		}
		seen[string(name)] = true
		mustRead(t, mutate(t, example, outcomeKindFragment, string(name)))
	}
}

func TestTheExampleIsCanonicalAndValid(t *testing.T) {
	report := roundTrips(t, testdata(t, exampleFile))
	if got := len(report.Header().Tests.Tests()); got != exampleTests {
		t.Errorf(errWrongValue, checkTestsRead, got, exampleTests)
	}
	if got := report.Header().Tests.Len(); got != exampleSubjects {
		t.Errorf(errWrongValue, checkSubjectsRead, got, exampleSubjects)
	}
}

func TestNamesAndPathsInCanonicalByteEncodingAreValid(t *testing.T) {
	document := testdata(t, exampleFile)
	for _, c := range casefile.Fixed(t, encodedCases, 2) {
		document = mutate(t, document, c[0], c[1])
	}
	roundTrips(t, document)
}

func TestMutationsAreRejected(t *testing.T) {
	example := testdata(t, exampleFile)
	for _, cases := range []string{rejectedCases, parserOnlyCases} {
		for _, c := range casefile.Fixed(t, cases, 3) {
			assertRejected(t, c[0], mutate(t, example, c[1], c[2]))
		}
	}
	assertRejected(t, checkTrailing, example+trailingObject)
}

func TestEveryVMKindAndKeysInTheEntryFileAreAccepted(t *testing.T) {
	example := testdata(t, exampleFile)
	for _, c := range casefile.Fixed(t, acceptedCases, 2) {
		roundTrips(t, mutate(t, example, c[0], c[1]))
	}
}

func TestFunctionsAreReadInAnyOrderAndWrittenInKeyOrder(t *testing.T) {
	unordered := mutate(t, testdata(t, exampleFile), functionsFragment, extraFunction)
	report := mustRead(t, unordered)
	written := encoded(t, report)
	if bytes.Index(written, []byte(barKey)) > bytes.Index(written, []byte(zedKey)) {
		t.Errorf(errFunctionOrder, checkFunctionOrder, written)
	}
	sameBytes(t, checkRoundTrip, encoded(t, mustRead(t, string(written))), written)
}

func TestUnknownMajorVersionsAreRejectedBeforeAnythingElse(t *testing.T) {
	_, err := readString(futureDocument)
	unsupported, ok := errors.AsType[*UnsupportedSchemaError](err)
	if !ok || unsupported.Found != futureSchema {
		t.Fatalf(errWrongError, checkFuture, err, err)
	}
	for _, named := range []string{futureSchema, SchemaID} {
		if !strings.Contains(err.Error(), named) {
			t.Errorf(errMessageMissing, err, named)
		}
	}
	_, err = readString(garbageDocument)
	if _, ok := errors.AsType[*InvalidSchemaError](err); !ok {
		t.Errorf(errWrongError, checkGarbage, err, err)
	}
}

func TestGeneratedReportsAreCanonicalAndRoundTrip(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		report := g.universe().report(t, g.run())
		first := encoded(t, report)
		sameBytes(t, checkDeterministic, encoded(t, report), first)
		sameBytes(t, checkRoundTrip, encoded(t, mustRead(t, string(first))), first)
	})
}
