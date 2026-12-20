package report

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
)

const (
	mergeBaseFile       = "merge_base.json"
	mergeHeaderCases    = "merge_header.cases"
	mergeConflictCases  = "merge_conflict.cases"
	emptyLoops          = `"loops":[]`
	loopFormat          = `"loops":[{"id":"l0","site":3,"kind":"PreTest","line":12,"zero":%s,"second":[]}]`
	zeroEmpty           = "[]"
	zeroNull            = "null"
	brokenFrom          = "[0]}"
	brokenTo            = "[1]}"
	futureHeader        = `{"schema":"opcov-report/3"}`
	nameFirst           = "a.json"
	nameSecond          = "b.json"
	nameMissing         = "missing.json"
	namedPrefix         = "b.json: "
	openPrefix          = "missing.json: cannot open"
	wantOpcovMessage    = `refusing to merge: generator.opcov differs: "1.0.0" in a.json but "1.1.0" in b.json`
	conflictPath        = "app/Foo.php"
	referencesTest      = "references test 1"
	opcovFrom           = `"opcov":"1.0.0"`
	opcovTo             = `"opcov":"1.1.0"`
	sha256From          = "e3b0c442"
	sha256To            = "00b0c442"
	maxWorkerOwners     = 8
	checkHeaderMismatch = "a header mismatch"
	checkConflict       = "an entry conflict"
	checkLoopZero       = "the loop's zero list is named"
	checkNoInputs       = "merging nothing is refused"
	checkMessage        = "the message names field, values and inputs"
	checkMergeStreams   = "the streaming merge equals the in-memory merge"
	checkWorkers        = "the workers merge to the serial report"
	checkCommutative    = "merge is commutative"
	checkAssociative    = "merge is associative"
	checkIdempotent     = "merge is idempotent"
)

var workerCounts = []uint8{1, 4, 8}

func mergeVariant(tb testing.TB, from, to string) string {
	tb.Helper()
	return mutate(tb, testdata(tb, mergeBaseFile), from, to)
}

func mergeDocuments(tb testing.TB, documents ...string) error {
	tb.Helper()
	reports := make([]Report, len(documents))
	for index, document := range documents {
		reports[index] = mustRead(tb, document)
	}
	_, err := Merge(reports)
	return err
}

func streamMerge(documents ...string) error {
	return MergeStreams(documents, openString, io.Discard)
}

func assertRefusal(t *testing.T, err StreamMergeError, want bool) {
	t.Helper()
	if err.IsRefusal() != want {
		t.Errorf(errRefusal, err, err.IsRefusal())
	}
}

func TestDifferingGeneratorVersionsAreRefusedNamingFieldAndValues(t *testing.T) {
	err := mergeDocuments(t, testdata(t, mergeBaseFile), mergeVariant(t, opcovFrom, opcovTo))
	mismatch, ok := errors.AsType[*HeaderMismatch](err)
	if !ok || mismatch.Field != HeaderGeneratorOpcov || mismatch.Second != 1 {
		t.Fatalf(errWrongError, checkHeaderMismatch, err, err)
	}
	assertRefusal(t, mismatch, true)
	if got := Describe(mismatch, []string{nameFirst, nameSecond}); got != wantOpcovMessage {
		t.Errorf(errWrongValue, checkMessage, got, wantOpcovMessage)
	}
}

func TestDifferingSettingsAndPathsAreRefused(t *testing.T) {
	for _, c := range casefile.Fixed(t, mergeHeaderCases, 3) {
		err := mergeDocuments(t, testdata(t, mergeBaseFile), mergeVariant(t, c[0], c[1]))
		mismatch, ok := errors.AsType[*HeaderMismatch](err)
		if !ok || mismatch.Field.String() != c[2] {
			t.Errorf(errWrongError, c[2], err, err)
		}
	}
}

func TestDifferingEntriesAreRefusedNamingPathAndSite(t *testing.T) {
	for _, c := range casefile.Fixed(t, mergeConflictCases, 3) {
		err := mergeDocuments(t, testdata(t, mergeBaseFile), mergeVariant(t, c[0], c[1]))
		conflict, ok := errors.AsType[*EntryConflict](err)
		if !ok || conflict.Path.String() != conflictPath || conflict.Site.String() != c[2] {
			t.Fatalf(errWrongError, c[2], err, err)
		}
		if !strings.Contains(err.Error(), conflictPath) {
			t.Errorf(errMessageMissing, err, conflictPath)
		}
	}
}

func TestALoopThatCannotRunZeroTimesInOneInputOnlyIsRefused(t *testing.T) {
	withLoop := func(zero string) string {
		return mergeVariant(t, emptyLoops, fmt.Sprintf(loopFormat, zero))
	}
	err := mergeDocuments(t, withLoop(zeroEmpty), withLoop(zeroNull))
	conflict, ok := errors.AsType[*EntryConflict](err)
	if !ok {
		t.Fatalf(errWrongError, checkLoopZero, err, err)
	}
	if site, isLoop := conflict.Site.(LoopConflict); !isLoop || site.Field != LoopFieldZero {
		t.Errorf(errWrongError, checkLoopZero, conflict.Site, conflict.Site)
	}
}

func TestNoInputsIsAnError(t *testing.T) {
	_, err := Merge(nil)
	if _, ok := errors.AsType[*NoInputsError](err); !ok {
		t.Errorf(errWrongError, checkNoInputs, err, err)
	}
}

func TestStreamingRefusesAnUnknownSchemaVersionNamingTheInput(t *testing.T) {
	failure := asStreamError(t, streamMerge(testdata(t, mergeBaseFile), futureHeader))
	assertRefusal(t, failure, true)
	message := Describe(failure, []string{nameFirst, nameSecond})
	if !strings.HasPrefix(message, namedPrefix) || !strings.Contains(message, futureSchema) {
		t.Errorf(errMessageMissing, message, futureSchema)
	}
}

func TestStreamingReportsInvalidInputWithItsName(t *testing.T) {
	failure := asStreamError(t, streamMerge(testdata(t, mergeBaseFile), mergeVariant(t, brokenFrom, brokenTo)))
	assertRefusal(t, failure, false)
	message := Describe(failure, []string{nameFirst, nameSecond})
	if !strings.HasPrefix(message, namedPrefix) || !strings.Contains(message, referencesTest) {
		t.Errorf(errMessageMissing, message, referencesTest)
	}
}

func TestStreamingRefusesConflictsLikeTheInMemoryMerge(t *testing.T) {
	failure := asStreamError(t, streamMerge(testdata(t, mergeBaseFile), mergeVariant(t, sha256From, sha256To)))
	assertRefusal(t, failure, true)
	message := Describe(failure, []string{nameFirst, nameSecond})
	for _, named := range []string{conflictPath, nameFirst, nameSecond} {
		if !strings.Contains(message, named) {
			t.Errorf(errMessageMissing, message, named)
		}
	}
}

func TestStreamingReportsAnInputThatCannotBeOpened(t *testing.T) {
	inputs := []string{nameMissing}
	err := MergeStreams(inputs, func(string) (io.Reader, error) { return nil, io.ErrUnexpectedEOF }, io.Discard)
	failure := asStreamError(t, err)
	if message := Describe(failure, inputs); !strings.HasPrefix(message, openPrefix) {
		t.Errorf(errMessageMissing, message, openPrefix)
	}
	assertRefusal(t, failure, false)
}

func merged(tb testing.TB, reports ...Report) []byte {
	tb.Helper()
	report, err := Merge(reports)
	if err != nil {
		tb.Fatal(err)
	}
	return encoded(tb, report)
}

func mergedReport(tb testing.TB, reports ...Report) Report {
	tb.Helper()
	report, err := Merge(reports)
	if err != nil {
		tb.Fatal(err)
	}
	return report
}

func streamedMerge(tb testing.TB, reports ...Report) []byte {
	tb.Helper()
	documents := make([][]byte, len(reports))
	for index, report := range reports {
		documents[index] = encoded(tb, report)
	}
	var out bytes.Buffer
	err := MergeStreams(documents, func(document []byte) (io.Reader, error) { return bytes.NewReader(document), nil }, &out)
	if err != nil {
		tb.Fatal(err)
	}
	return out.Bytes()
}

func TestMergeIsCommutative(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		u := g.universe()
		a, b := u.report(t, g.run()), u.report(t, g.run())
		sameBytes(t, checkCommutative, merged(t, a, b), merged(t, b, a))
	})
}

func TestMergeIsAssociative(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		u := g.universe()
		a, b, c := u.report(t, g.run()), u.report(t, g.run()), u.report(t, g.run())
		flat := merged(t, a, b, c)
		sameBytes(t, checkAssociative, merged(t, mergedReport(t, a, b), c), flat)
		sameBytes(t, checkAssociative, merged(t, a, mergedReport(t, b, c)), flat)
	})
}

func TestMergeIsIdempotent(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		u := g.universe()
		a, b := u.report(t, g.run()), u.report(t, g.run())
		sameBytes(t, checkIdempotent, merged(t, a), encoded(t, a))
		sameBytes(t, checkIdempotent, merged(t, a, a), encoded(t, a))
		both := mergedReport(t, a, b)
		sameBytes(t, checkIdempotent, merged(t, both, b), encoded(t, both))
	})
}

func TestStreamingMergeEqualsTheInMemoryMerge(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		u := g.universe()
		reports := make([]Report, g.between(1, maxFiles+1))
		for index := range reports {
			reports[index] = u.report(t, g.run())
		}
		sameBytes(t, checkMergeStreams, streamedMerge(t, reports...), merged(t, reports...))
	})
}

func TestWorkersMergeToTheSerialReport(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		u := g.universe()
		owners := make([]uint8, maxWorkerOwners)
		for index := range owners {
			owners[index] = g.byte()
		}
		files, pattern := g.byte(), g.pattern()
		count := workerCounts[g.random.IntN(len(workerCounts))]
		workers := make([]Report, count)
		for worker := range count {
			var tests uint8
			for position, owner := range owners {
				if owner%count == worker {
					tests |= 1 << position
				}
			}
			workers[worker] = u.report(t, run{tests: tests, files: files, pattern: pattern})
		}
		serial := encoded(t, u.report(t, run{tests: ^uint8(0), files: files, pattern: pattern}))
		sameBytes(t, checkWorkers, merged(t, workers...), serial)
		slices.Reverse(workers)
		sameBytes(t, checkWorkers, streamedMerge(t, workers...), serial)
	})
}
