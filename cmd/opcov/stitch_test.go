package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	partialName  = "partial.json"
	stitchedName = "stitched.json"
	labelLine    = "$label .= $item;"
	labelEdit    = "$label .= $item . ',';"
	suiteTests   = `["T\\A::one","T\\B::two","T\\C::three"]`
	rerunTests   = `["T\\A::one","T\\B::two"]`
	barCovered   = `{"7":[1,2]}`
	fooCovered   = `{"9":[0,1],"10":[0,1],"14":[1],"21":[]}`
	fooRerun     = `{"9":[0,1],"10":[1],"14":[],"21":[]}`
)

type stitchProject struct {
	directory string
	baseline  string
	diff      string
	base      string
	changed   string
}

func fileEntry(source, lines string) string {
	return `{"sha256":"` + digest([]byte(source)) + `","lines":` + lines + `,"functions":{}}`
}

func reportOfTests(root, tests, files string) string {
	return strings.Replace(strings.ReplaceAll(reportHeader, rootToken, root), rerunTests, tests, 1) + files + reportTail
}

func fileEntries(entries ...string) string { return strings.Join(entries, ",") }

func pathEntry(path, source, lines string) string {
	return `"` + path + `":` + fileEntry(source, lines)
}

func stitchable(t *testing.T, tests, barLines, fooLines, from, to string) stitchProject {
	t.Helper()
	p := stitchProject{directory: workspace(t), base: baseSource(t), changed: edited(t, from, to)}
	writeFile(t, filepath.Join(p.directory, fixtureSource), p.changed)
	writeFile(t, filepath.Join(p.directory, barPath), barSource)
	p.baseline = filepath.Join(p.directory, "baseline.json")
	writeFile(t, p.baseline, reportOfTests(p.directory, tests, fileEntries(pathEntry(barPath, barSource, barLines), pathEntry(fixtureSource, p.base, fooLines))))
	p.diff = filepath.Join(p.directory, changeDiff)
	writeFile(t, p.diff, unified(fixtureSource, &p.base, &p.changed))
	return p
}

func suite(t *testing.T, from, to string) stitchProject {
	t.Helper()
	return stitchable(t, suiteTests, barCovered, fooCovered, from, to)
}

func (p stitchProject) stitch(t *testing.T, tests string, entries ...string) (ran, string) {
	t.Helper()
	partial, stitched := filepath.Join(p.directory, partialName), filepath.Join(p.directory, stitchedName)
	writeFile(t, partial, reportOfTests(p.directory, tests, fileEntries(entries...)))
	return runOpcov(stitchName, "--baseline", p.baseline, "--partial", partial, "--diff", p.diff, "--base", p.directory, "-o", stitched), stitched
}

func (p stitchProject) rerun() []string {
	return []string{pathEntry(barPath, barSource, `{"7":[0]}`), pathEntry(fixtureSource, p.changed, fooRerun)}
}

type stitchedReport struct {
	Tests []any          `json:"tests"`
	Files map[string]any `json:"files"`
}

func readStitched(t *testing.T, got ran, path string) stitchedReport {
	t.Helper()
	expectCode(t, got, exitOK)
	var parsed stitchedReport
	if err := json.Unmarshal([]byte(readFile(t, path)), &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed
}

func (r stitchedReport) expect(t *testing.T, tests string, files map[string]string) {
	t.Helper()
	if want := decoded(t, tests); !reflect.DeepEqual(any(r.Tests), want) {
		t.Errorf("tests: got %v, want %v", r.Tests, want)
	}
	for path, entry := range files {
		if want := decoded(t, entry); !reflect.DeepEqual(r.Files[path], want) {
			t.Errorf("%s: got %v, want %v", path, r.Files[path], want)
		}
	}
}

func expectRefused(t *testing.T, got ran, stitched string, code int, fragments ...string) {
	t.Helper()
	expectCode(t, got, code)
	expectText(t, got.stderr, fragments...)
	if exists(stitched) {
		t.Errorf("a refused stitch wrote %s", stitched)
	}
}

func TestWholeFilesSelectsEveryTestThatRanAChangedFile(t *testing.T) {
	p := suite(t, "return $x * 2;", "return $x * 3;")
	selection := func(extra ...string) (map[string]any, ran) {
		got := runImpactDiff(t, p.directory, p.baseline, readFile(t, p.diff), append(extra, "--format", "json")...)
		expectCode(t, got, exitOK)
		return impactJSON(t, got), got
	}
	functions, got := selection()
	expectJSON(t, "nothing reached baz", functions["tests"], `[]`, got.stdout)
	if _, listed := change(t, functions, 0)["file_tests"]; listed {
		t.Errorf("only --whole-files lists the tests that ran a file:\n%s", got.stdout)
	}
	files, got := selection("--whole-files")
	expectJSON(t, "every test that ran app/Foo.php", files["tests"], rerunTests, got.stdout)
	expectJSON(t, "the tests that ran the file", change(t, files, 0)["file_tests"], rerunTests, got.stdout)
}

func TestTheRerunReplacesItsTestsAndTakesTheChangedFiles(t *testing.T) {
	p := suite(t, labelLine, labelEdit)
	got, stitched := p.stitch(t, rerunTests, p.rerun()...)
	readStitched(t, got, stitched).expect(t, suiteTests, map[string]string{
		fixtureSource: fileEntry(p.changed, fooRerun),
		barPath:       fileEntry(barSource, `{"7":[0,2]}`),
	})
}

func TestARerunWithoutASelectedTestIsRefused(t *testing.T) {
	p := suite(t, labelLine, labelEdit)
	got, stitched := p.stitch(t, `["T\\A::one"]`, pathEntry(fixtureSource, p.changed, `{"9":[0]}`))
	expectRefused(t, got, stitched, 1, "cannot stitch: 1 test(s) that reach the change did not run in ", "\n  T\\B::two")
}

func TestStitchingAnUnboundedChangeIsRefused(t *testing.T) {
	p := suite(t, "    public function baz", "    public const LIMIT = 1;\n\n    public function baz")
	got, stitched := p.stitch(t, rerunTests, p.rerun()...)
	expectRefused(t, got, stitched, 1, "cannot stitch: 1 change(s) reach tests the baseline cannot name", "\n  app/Foo.php: line 19 changes declarations")
}

func TestAPartialReportOfAnotherTreeIsRefused(t *testing.T) {
	p := suite(t, labelLine, labelEdit)
	got, stitched := p.stitch(t, rerunTests, pathEntry(fixtureSource, p.base, `{"9":[0,1]}`))
	expectRefused(t, got, stitched, exitFailed, "was not built from the working tree:\n  app/Foo.php: the file has sha256")
	if err := os.Remove(filepath.Join(p.directory, barPath)); err != nil {
		t.Fatal(err)
	}
	writeFile(t, p.baseline, reportOfTests(p.directory, suiteTests, pathEntry(fixtureSource, p.base, fooCovered)))
	got, stitched = p.stitch(t, rerunTests, p.rerun()...)
	expectRefused(t, got, stitched, exitFailed, "\n  app/Bar.php: the file does not exist")
}

func TestAChangedTestClassDropsItsBaselineTests(t *testing.T) {
	p := suite(t, labelLine, labelEdit)
	renamed := strings.Replace(testClassSource, "function one", "function uno", 1)
	writeFile(t, filepath.Join(p.directory, fixtureSource), p.base)
	put(t, p.directory, "tests/A.php", &renamed)
	writeFile(t, p.diff, unified("tests/A.php", new(testClassSource), &renamed))
	got, stitched := p.stitch(t, `["T\\A::uno"]`, pathEntry(fixtureSource, p.base, `{"9":[0],"10":[],"14":[],"21":[]}`))
	readStitched(t, got, stitched).expect(t, `["T\\A::uno","T\\B::two","T\\C::three"]`, map[string]string{
		fixtureSource: fileEntry(p.base, `{"9":[0,1],"10":[1],"14":[1],"21":[]}`),
		barPath:       fileEntry(barSource, barCovered),
	})
}

func TestStitchingKeepsTheBucketsOfClassesThatDidNotRerun(t *testing.T) {
	const bootstrap, setup = `{"bucket":"bootstrap"}`, `{"bucket":"class_setup","class":"T\\C"}`
	names := strings.Trim(suiteTests, "[]")
	p := stitchable(t, "["+names+","+bootstrap+`,{"bucket":"class_setup","class":"T\\B"},`+setup+"]", `{"7":[0,3,4,5]}`, `{"9":[0,1],"21":[1]}`, "return $x * 2;", "return $x * 3;")
	got, stitched := p.stitch(t, strings.TrimSuffix(rerunTests, "]")+","+bootstrap+"]",
		pathEntry(barPath, barSource, `{"7":[0,2]}`), pathEntry(fixtureSource, p.changed, `{"9":[0,1],"21":[1]}`))
	readStitched(t, got, stitched).expect(t, "["+names+","+bootstrap+","+setup+"]", map[string]string{
		barPath: fileEntry(barSource, `{"7":[0,3,4]}`),
	})
}
