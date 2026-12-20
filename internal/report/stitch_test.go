package report

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

const (
	stitchHeadFile     = "stitch_head.json"
	stitchBodyFormat   = `"tests":%s,"files":{%s}}`
	stitchEntryFormat  = `"app/Foo.php":{"sha256":"%s","lines":{"12":%s},"functions":{}}`
	twoTests           = `["T::a","T::b"]`
	oneTest            = `["T::a"]`
	noTests            = "[]"
	bothHit            = "[0,1]"
	firstHit           = "[0]"
	shaA               = "a"
	shaB               = "b"
	stitchedPath       = "app/Foo.php"
	phpFrom            = `"php":"8.5.12"`
	phpTo              = `"php":"8.5.13"`
	baselineName       = "baseline.json"
	partialName        = "partial.json"
	wantStaleMessage   = "refusing to stitch app/Foo.php: it changed, but T::b ran it in baseline.json and is not rerun in partial.json"
	checkStaleMessage  = "the message names the file, the test and both reports"
	checkOtherHash     = "the partial run measured another version of an unchanged file"
	checkStitchHeaders = "differing headers are refused naming the field"
)

func stitchDocument(tb testing.TB, tests string, files string) string {
	tb.Helper()
	return testdata(tb, stitchHeadFile) + fmt.Sprintf(stitchBodyFormat, tests, files)
}

func stitchFile(sha, lines string) string {
	return fmt.Sprintf(stitchEntryFormat, strings.Repeat(sha, sha256HexLength), lines)
}

func never[T any](T) bool {
	return false
}

func stitched(tb testing.TB, baseline, partial Report, replaced uint8, changed map[SourcePath]bool) ([]byte, error) {
	tb.Helper()
	names := baseline.Header().Tests.Subjects()
	isReplaced := func(name Subject) bool {
		for position, known := range names {
			if known == name {
				return bit(replaced, position)
			}
		}
		return false
	}
	var out bytes.Buffer
	err := StitchStreams(bytes.NewReader(encoded(tb, baseline)), bytes.NewReader(encoded(tb, partial)), isReplaced, func(path SourcePath) bool { return changed[path] }, &out)
	return out.Bytes(), err
}

func changedFiles(tb testing.TB, report Report, mask uint8) (Report, map[SourcePath]bool) {
	tb.Helper()
	paths := make(map[SourcePath]bool)
	files := make(map[SourcePath]FileCoverage)
	position := 0
	for path, file := range report.Files() {
		if bit(mask, position) {
			file.Sha256[0] ^= 1
			paths[path] = true
		}
		files[path] = file
		position++
	}
	changed, err := NewReport(report.Header(), files)
	if err != nil {
		tb.Fatal(err)
	}
	return changed, paths
}

func reached(report Report, paths map[SourcePath]bool) uint8 {
	var mask uint8
	for path, file := range report.Files() {
		if !paths[path] {
			continue
		}
		for hits := range file.HitSets() {
			for _, index := range hits.indexes {
				mask |= 1 << index
			}
		}
	}
	return mask
}

func TestARerunOverAStaleBaselineGivesTheFullRun(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		u := g.universe()
		rerun, removed, files, pattern := g.byte(), g.byte(), g.byte(), g.pattern()
		stale := g.run()
		baseline := mergedReport(t,
			u.report(t, run{tests: ^rerun, files: files, pattern: pattern}),
			u.report(t, run{tests: rerun, files: files, pattern: stale.pattern}),
		)
		partial := u.report(t, run{tests: rerun, files: files, pattern: pattern})
		full := u.report(t, run{tests: ^removed | rerun, files: files, pattern: pattern})
		result, err := stitched(t, baseline, partial, removed, nil)
		if err != nil {
			t.Fatal(err)
		}
		sameBytes(t, checkStitched, result, encoded(t, full))
	})
}

func TestChangedFilesTakeTheRerunOnceEveryTestThatRanThemReruns(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		u := g.universe()
		changes, extra, pattern := g.byte(), g.byte(), g.pattern()
		baseline := u.report(t, run{tests: ^uint8(0), files: ^uint8(0), pattern: pattern})
		full, paths := changedFiles(t, baseline, changes)
		needed := reached(baseline, paths)
		partial, _ := changedFiles(t, u.report(t, run{tests: extra | needed, files: ^uint8(0), pattern: pattern}), changes)
		result, err := stitched(t, baseline, partial, 0, paths)
		if err != nil {
			t.Fatal(err)
		}
		sameBytes(t, checkStitched, result, encoded(t, full))
		if needed&^extra == 0 {
			return
		}
		short, _ := changedFiles(t, u.report(t, run{tests: extra &^ needed, files: ^uint8(0), pattern: pattern}), changes)
		_, err = stitched(t, baseline, short, 0, paths)
		if _, ok := errors.AsType[*StaleEntry](err); !ok {
			t.Errorf(errWrongError, checkStale, err, err)
		}
	})
}

func TestAStaleChangedFileIsRefusedNamingFileTestAndReports(t *testing.T) {
	baseline := stitchDocument(t, twoTests, stitchFile(shaA, bothHit))
	partial := stitchDocument(t, oneTest, stitchFile(shaB, firstHit))
	changed := mustPath(t, stitchedPath)
	err := StitchStreams(strings.NewReader(baseline), strings.NewReader(partial), never[Subject], func(path SourcePath) bool { return path == changed }, io.Discard)
	failure := asStreamError(t, err)
	if got := Describe(failure, []string{baselineName, partialName}); got != wantStaleMessage {
		t.Errorf(errWrongValue, checkStaleMessage, got, wantStaleMessage)
	}
	assertRefusal(t, failure, true)
}

func TestAnUnchangedFileWithAnotherHashIsRefused(t *testing.T) {
	baseline := stitchDocument(t, twoTests, stitchFile(shaA, bothHit))
	partial := stitchDocument(t, oneTest, stitchFile(shaB, firstHit))
	err := StitchStreams(strings.NewReader(baseline), strings.NewReader(partial), never[Subject], never[SourcePath], io.Discard)
	if _, ok := errors.AsType[*EntryConflict](err); !ok {
		t.Errorf(errWrongError, checkOtherHash, err, err)
	}
}

func TestDifferingStitchHeadersAreRefused(t *testing.T) {
	var empty string
	baseline := stitchDocument(t, noTests, empty)
	partial := strings.Replace(baseline, phpFrom, phpTo, 1)
	err := StitchStreams(strings.NewReader(baseline), strings.NewReader(partial), never[Subject], never[SourcePath], io.Discard)
	mismatch, ok := errors.AsType[*HeaderMismatch](err)
	if !ok || mismatch.Field != HeaderGeneratorPHP {
		t.Errorf(errWrongError, checkStitchHeaders, err, err)
	}
}
