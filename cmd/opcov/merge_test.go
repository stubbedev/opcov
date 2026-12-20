package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	mergeReportStart  = `{"schema":"opcov-report/2","generator":{"opcov":"`
	mergeReportZTS    = `","php":"8.5.12","zts":true,"vm":"HYBRID"},"settings":{"collect_paths":["app"],"exclude_paths":[],"exclude_pattern":null},"paths":{"mode":"relative","root":"/srv/app"},"tests":["`
	mergeReportFiles  = `"],"files":{"app/Foo.php":{"sha256":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855","lines":{"12":`
	mergeReportEnd    = `,"13":[]},"functions":{}}}}` + "\n"
	testA             = "ATest::test_a"
	testB             = "BTest::test_b"
	bothTests         = testA + `","` + testB
	hitFirst          = "[0]"
	hitBoth           = "[0,1]"
	versionOne        = "1.0.0"
	versionOneOne     = "1.1.0"
	firstName         = "a.json"
	secondName        = "b.json"
	outName           = "out.json"
	missingName       = "missing.json"
	temporarySuffix   = ".tmp"
	mergeCommandName  = "merge"
	outputFlag        = "-o"
	versionField      = "generator.opcov"
	quoteMark         = `"`
	exitOK            = 0
	exitRefused       = 1
	exitFailed        = 2
	errExit           = "exit code %d, want %d: %s"
	errMerged         = "merged report:\n%s\nwant:\n%s"
	errLeftover       = "a temporary file is left: %s"
	errMessage        = "%q does not name %q"
	errWritten        = "%s was written"
	errEmpty          = "the usage error is not explained"
	errStderr         = "standard error %q, want %q"
	cannotOpenMissing = ": cannot open: No such file or directory (os error 2)\n"
)

func mergeReport(test, lineHits, version string) string {
	return mergeReportStart + version + mergeReportZTS + test + mergeReportFiles + lineHits + mergeReportEnd
}

func runMerge(args ...string) ran {
	return runOpcov(append([]string{mergeCommandName}, args...)...)
}

func twoReports(t *testing.T, secondVersion string) (string, string, string) {
	t.Helper()
	directory := t.TempDir()
	first, second := filepath.Join(directory, firstName), filepath.Join(directory, secondName)
	writeFile(t, first, mergeReport(testA, hitFirst, versionOne))
	writeFile(t, second, mergeReport(testB, hitFirst, secondVersion))
	return first, second, filepath.Join(directory, outName)
}

func TestMergeWritesTheMergedReportAtomically(t *testing.T) {
	first, second, out := twoReports(t, versionOne)
	got := runMerge(second, first, outputFlag, out)
	if got.code != exitOK {
		t.Fatalf(errExit, got.code, exitOK, got.stderr)
	}
	if merged, want := readFile(t, out), mergeReport(bothTests, hitBoth, versionOne); merged != want {
		t.Errorf(errMerged, merged, want)
	}
	entries, err := os.ReadDir(filepath.Dir(out))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), temporarySuffix) {
			t.Errorf(errLeftover, entry.Name())
		}
	}
}

func TestMergeRefusesMismatchingVersionsWithExitCodeOne(t *testing.T) {
	first, second, out := twoReports(t, versionOneOne)
	got := runMerge(first, second, outputFlag, out)
	if got.code != exitRefused {
		t.Fatalf(errExit, got.code, exitRefused, got.stderr)
	}
	for _, named := range []string{versionField, quoteMark + versionOne + quoteMark, quoteMark + versionOneOne + quoteMark, second} {
		if !strings.Contains(got.stderr, named) {
			t.Errorf(errMessage, got.stderr, named)
		}
	}
	if exists(out) {
		t.Errorf(errWritten, out)
	}
}

func TestMergeReportsAMissingInputWithExitCodeTwo(t *testing.T) {
	directory := t.TempDir()
	missing := filepath.Join(directory, missingName)
	got := runMerge(missing, outputFlag, filepath.Join(directory, outName))
	if got.code != exitFailed {
		t.Fatalf(errExit, got.code, exitFailed, got.stderr)
	}
	if want := missing + cannotOpenMissing; got.stderr != want {
		t.Errorf(errStderr, got.stderr, want)
	}
}

func TestMergeRejectsUsageErrorsWithExitCodeTwo(t *testing.T) {
	got := runMerge()
	if got.code != exitFailed {
		t.Fatalf(errExit, got.code, exitFailed, got.stderr)
	}
	if len(got.stderr) == 0 {
		t.Error(errEmpty)
	}
}
