package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	testClassSource = "<?php\n\nnamespace T;\n\nclass A\n{\n    public function one(): void\n    {\n    }\n}\n"
	helperSource    = "<?php\n\nnamespace T;\n\nclass Helper\n{\n    public function make(): int\n    {\n        return 1;\n    }\n}\n"
	changeDiff      = "change.diff"
	noNewline       = "\n\\ No newline at end of file\n"
	errImpactJSON   = "%s: got %v, want %v\nstdout: %s"
)

type fileChange struct {
	path string
	old  *string
	new  *string
}

func diffLine(out *strings.Builder, sign byte, line string) {
	out.WriteByte(sign)
	if body, terminated := strings.CutSuffix(line, lineEnd); terminated {
		out.WriteString(body + lineEnd)
		return
	}
	out.WriteString(line + noNewline)
}

func unified(path string, old, new *string) string {
	before, after := splitLines(old), splitLines(new)
	prefix := 0
	for prefix < len(before) && prefix < len(after) && before[prefix] == after[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(before)-prefix && suffix < len(after)-prefix && before[len(before)-1-suffix] == after[len(after)-1-suffix] {
		suffix++
	}
	removed, added := before[prefix:len(before)-suffix], after[prefix:len(after)-suffix]
	start := func(count int) int {
		if count == 0 {
			return prefix
		}
		return prefix + 1
	}
	minus, plus := "/dev/null", "/dev/null"
	if old != nil {
		minus = "a/" + path
	}
	if new != nil {
		plus = "b/" + path
	}
	var out strings.Builder
	fmt.Fprintf(&out, "diff --git a/%s b/%s\n", path, path)
	if old == nil {
		out.WriteString("new file mode 100644\n")
	}
	if new == nil {
		out.WriteString("deleted file mode 100644\n")
	}
	fmt.Fprintf(&out, "--- %s\n+++ %s\n", minus, plus)
	if len(removed) == 0 && len(added) == 0 {
		return out.String()
	}
	fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", start(len(removed)), len(removed), start(len(added)), len(added))
	for _, line := range removed {
		diffLine(&out, '-', line)
	}
	for _, line := range added {
		diffLine(&out, '+', line)
	}
	return out.String()
}

func splitLines(s *string) []string {
	if s == nil || *s == "" {
		return nil
	}
	lines := strings.SplitAfter(*s, lineEnd)
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func put(t *testing.T, directory, path string, content *string) {
	t.Helper()
	target := filepath.Join(directory, path)
	if content == nil {
		if err := os.Remove(target); err != nil {
			t.Fatalf(errSetup, target, err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(target), directoryMode); err != nil {
		t.Fatalf(errSetup, target, err)
	}
	writeFile(t, target, *content)
}

func runImpactDiff(t *testing.T, directory, reportPath, diff string, extra ...string) ran {
	t.Helper()
	patch := filepath.Join(directory, changeDiff)
	writeFile(t, patch, diff)
	return runOpcov(append([]string{"impact", "--report", reportPath, "--base", directory, "--diff", patch}, extra...)...)
}

func runImpact(t *testing.T, setup map[string]string, changed []fileChange, extra ...string) ran {
	t.Helper()
	directory, reportPath := project(t, extras{})
	for path, content := range setup {
		put(t, directory, path, &content)
	}
	var diff strings.Builder
	for _, change := range changed {
		put(t, directory, change.path, change.new)
		diff.WriteString(unified(change.path, change.old, change.new))
	}
	return runImpactDiff(t, directory, reportPath, diff.String(), extra...)
}

func baseSource(t *testing.T) string {
	t.Helper()
	return readFile(t, filepath.Join(fixtureDir, fixtureSource))
}

func edited(t *testing.T, from, to string) string {
	t.Helper()
	source := baseSource(t)
	if !strings.Contains(source, from) {
		t.Fatalf("the fixture does not contain %q", from)
	}
	return strings.Replace(source, from, to, 1)
}

func fooChange(base, changed string) fileChange {
	return fileChange{path: fixtureSource, old: new(base), new: new(changed)}
}

func impactJSON(t *testing.T, got ran) map[string]any {
	t.Helper()
	value, ok := decoded(t, got.stdout).(map[string]any)
	if !ok {
		t.Fatalf("impact wrote no JSON object: %s%s", got.stdout, got.stderr)
	}
	return value
}

func expectJSON(t *testing.T, what string, got any, want string, stdout string) {
	t.Helper()
	if expected := decoded(t, want); !reflect.DeepEqual(got, expected) {
		t.Errorf(errImpactJSON, what, got, expected, stdout)
	}
}

func change(t *testing.T, result map[string]any, index int) map[string]any {
	t.Helper()
	changed, ok := result["changes"].([]any)[index].(map[string]any)
	if !ok {
		t.Fatalf("change %d is no object: %v", index, result["changes"])
	}
	return changed
}

func TestABodyChangeSelectsTheTestsThatReachedTheFunction(t *testing.T) {
	changed := edited(t, "$label .= $item;", "$label .= $item . ',';")
	got := runImpact(t, nil, []fileChange{fooChange(baseSource(t), changed)}, "--format", "json")
	expectCode(t, got, 0)
	result := impactJSON(t, got)
	expectJSON(t, "verdict", result["verdict"], `"bounded"`, got.stdout)
	expectJSON(t, "tests", result["tests"], `["T\\A::one","T\\B::two"]`, got.stdout)
	function := change(t, result, 0)["functions"].([]any)[0].(map[string]any)
	expectJSON(t, "the changed function", function["key"], `"App\\Foo::bar"`, got.stdout)
	expectJSON(t, "lines", function["lines"], `{"covered":6,"total":6}`, got.stdout)
	expectJSON(t, "outcomes", function["outcomes"], `{"covered":5,"total":6}`, got.stdout)
}

func TestAnUncoveredFunctionSelectsNoTest(t *testing.T) {
	changed := edited(t, "return $x * 2;", "return $x * 3;")
	got := runImpact(t, nil, []fileChange{fooChange(baseSource(t), changed)})
	expectCode(t, got, 0)
	expectText(t, got.stdout, "  App\\Foo::baz (base lines 19-22): 0/1 lines and 0/0 outcomes covered, reached by 0 test(s)\n")
	if !strings.HasSuffix(got.stdout, "impact: run 0 test(s) and 0 test class(es)\n") {
		t.Errorf("verdict line missing:\n%s", got.stdout)
	}
	filter := runImpact(t, nil, []fileChange{fooChange(baseSource(t), changed)}, "--format", "filter")
	expectCode(t, filter, 0)
	if filter.stdout != "" {
		t.Errorf("no test to run, got %q", filter.stdout)
	}
}

func TestAClosureChangeSelectsOnlyTheClosure(t *testing.T) {
	changed := edited(t, "$y + 1;", "$y + 2;")
	got := runImpact(t, nil, []fileChange{fooChange(baseSource(t), changed)}, "--format", "json")
	result := impactJSON(t, got)
	var keys []any
	for _, function := range change(t, result, 0)["functions"].([]any) {
		keys = append(keys, function.(map[string]any)["key"])
	}
	expectJSON(t, "helper itself did not change", keys, `["{closure}@app/Foo.php:27-27"]`, got.stdout)
	expectJSON(t, "line 27", result["tests"], `["T\\B::two"]`, got.stdout)
}

func TestTheFilterNamesEverySelectedMethod(t *testing.T) {
	changed := edited(t, "$label .= $item;", "$label .= $item . ',';")
	got := runImpact(t, nil, []fileChange{fooChange(baseSource(t), changed)}, "--format", "filter")
	expectCode(t, got, 0)
	if want := "/^(?:T\\\\A::(?:one)(?: |$)|T\\\\B::(?:two)(?: |$))/i\n"; got.stdout != want {
		t.Errorf("one alternative per class: got %q, want %q", got.stdout, want)
	}
}

func TestCommentsOutsideFunctionsSelectNothing(t *testing.T) {
	changed := edited(t, "namespace App;\n", "namespace App;\n\n// the foo\n")
	got := runImpact(t, nil, []fileChange{fooChange(baseSource(t), changed)})
	expectCode(t, got, 0)
	expectText(t, got.stdout, "  no function changed: only comments and whitespace\n")
}

func TestAnAddedMethodCannotBeBounded(t *testing.T) {
	changed := edited(t, "    public function baz", "    public function qux(): int\n    {\n        return 0;\n    }\n\n    public function baz")
	got := runImpact(t, nil, []fileChange{fooChange(baseSource(t), changed)})
	expectCode(t, got, 1)
	expectText(t, got.stdout, "  run every test: line 19 changes declarations outside function bodies")
	if !strings.HasSuffix(got.stdout, "impact: run every test, 1 change(s) cannot be bounded by the baseline\n") {
		t.Errorf("verdict line missing:\n%s", got.stdout)
	}
	filter := runImpact(t, nil, []fileChange{fooChange(baseSource(t), changed)}, "--format", "filter")
	expectCode(t, filter, 1)
	if filter.stdout != "" {
		t.Errorf("no filter for an unbounded change, got %q", filter.stdout)
	}
	expectText(t, filter.stderr, "run every test")
}

func TestNonPHPChangesAreUnboundedUnlessIgnored(t *testing.T) {
	setup := map[string]string{"README.md": "one\n"}
	readme := []fileChange{{path: "README.md", old: new("one\n"), new: new("two\n")}}
	got := runImpact(t, setup, readme)
	expectCode(t, got, 1)
	expectText(t, got.stdout, "README.md\n  run every test: not a .php file\n")
	ignoredRun := runImpact(t, setup, readme, "--ignore", "README.md")
	expectCode(t, ignoredRun, 0)
	expectText(t, ignoredRun.stdout, "README.md\n  ignored\n")
}

func TestTestClassesRunWholeAndNewFilesRunTheirClasses(t *testing.T) {
	changed := strings.Replace(testClassSource, "    {\n    }", "    {\n        self::assertTrue(true);\n    }", 1)
	newTest := strings.Replace(testClassSource, "class A", "class C", 1)
	setup := map[string]string{"tests/AT.php": testClassSource}
	got := runImpact(t, setup, []fileChange{
		{path: "tests/AT.php", old: new(testClassSource), new: new(changed)},
		{path: "tests/CT.php", new: new(newTest)},
	}, "--format", "json")
	expectCode(t, got, 0)
	result := impactJSON(t, got)
	expectJSON(t, "classes", result["classes"], `["T\\A","T\\C"]`, got.stdout)
	expectJSON(t, "a test class", change(t, result, 0)["effect"], `"test_classes"`, got.stdout)
	expectJSON(t, "a new file", change(t, result, 1)["effect"], `"new_file"`, got.stdout)
	filter := runImpact(t, setup, []fileChange{{path: "tests/AT.php", old: new(testClassSource), new: new(changed)}}, "--format", "filter")
	if want := "/^(?:T\\\\A::)/i\n"; filter.stdout != want {
		t.Errorf("the whole class: got %q, want %q", filter.stdout, want)
	}
}

func TestAChangedHelperOutsideTheMeasuredCodeIsUnbounded(t *testing.T) {
	changed := strings.Replace(helperSource, "return 1;", "return 2;", 1)
	got := runImpact(t, map[string]string{"tests/Helper.php": helperSource},
		[]fileChange{{path: "tests/Helper.php", old: new(helperSource), new: new(changed)}})
	expectCode(t, got, 1)
	expectText(t, got.stdout, "tests/Helper.php\n  run every test: neither a test class nor measured code")
}

func TestAMeasuredFileNoTestLoadedSelectsNothing(t *testing.T) {
	other := strings.Replace(helperSource, "namespace T;", "namespace App;", 1)
	changed := strings.Replace(other, "return 1;", "return 2;", 1)
	got := runImpact(t, map[string]string{"app/Other.php": other},
		[]fileChange{{path: "app/Other.php", old: new(other), new: new(changed)}})
	expectCode(t, got, 0)
	expectText(t, got.stdout, "app/Other.php\n  no baseline test loaded it\n")
}

func TestADeletedFileSelectsEveryTestThatRanIt(t *testing.T) {
	got := runImpact(t, nil, []fileChange{{path: fixtureSource, old: new(baseSource(t))}}, "--format", "json")
	expectCode(t, got, 0)
	result := impactJSON(t, got)
	expectJSON(t, "deleted", change(t, result, 0)["effect"], `"whole_file"`, got.stdout)
	expectJSON(t, "tests", result["tests"], `["T\\A::one","T\\B::two"]`, got.stdout)
}

func TestABaselineOfAnotherCommitIsRefused(t *testing.T) {
	editedBase := edited(t, "return $x * 2;", "return $x * 4;")
	changed := edited(t, "return $x * 2;", "return $x * 3;")
	got := runImpact(t, nil, []fileChange{fooChange(editedBase, changed)})
	expectCode(t, got, 2)
	expectText(t, got.stderr, "was not built from the diff's base", "app/Foo.php: the diff's base has sha256")
	drifted := runImpact(t, map[string]string{fixtureSource: changed, "README.md": "one\n"},
		[]fileChange{{path: "README.md", old: new("one\n"), new: new("two\n")}}, "--ignore", "README.md")
	expectCode(t, drifted, 2)
	expectText(t, drifted.stderr, "app/Foo.php: the file has sha256")
}

func TestADiffThatDoesNotMatchTheTreeIsRefused(t *testing.T) {
	base := baseSource(t)
	changed := edited(t, "return $x * 2;", "return $x * 3;")
	directory, reportPath := project(t, extras{})
	writeFile(t, filepath.Join(directory, fixtureSource), edited(t, "return $x * 2;", "return $x * 5;"))
	got := runImpactDiff(t, directory, reportPath, unified(fixtureSource, &base, &changed))
	expectCode(t, got, 2)
	expectText(t, got.stderr, "cannot rebuild the base version of app/Foo.php from the diff: line 21 differs")
}

func TestABinaryChangeIsUnboundedUnlessIgnored(t *testing.T) {
	diff := "diff --git a/docs/logo.png b/docs/logo.png\nindex 1111111..2222222 100644\nBinary files a/docs/logo.png and b/docs/logo.png differ\n"
	directory, reportPath := project(t, extras{})
	got := runImpactDiff(t, directory, reportPath, diff)
	expectCode(t, got, 1)
	expectText(t, got.stdout, "docs/logo.png\n  run every test: a binary file\n")
	expectCode(t, runImpactDiff(t, directory, reportPath, diff, "--ignore", "docs"), 0)
}

func TestARenamedMeasuredFileSelectsEveryTestThatRanIt(t *testing.T) {
	diff := "diff --git a/app/Foo.php b/app/Bar.php\nsimilarity index 100%\nrename from app/Foo.php\nrename to app/Bar.php\n"
	directory, reportPath := project(t, extras{})
	if err := os.Rename(filepath.Join(directory, fixtureSource), filepath.Join(directory, "app/Bar.php")); err != nil {
		t.Fatal(err)
	}
	got := runImpactDiff(t, directory, reportPath, diff, "--format", "json")
	expectCode(t, got, 0)
	result := impactJSON(t, got)
	renamed := change(t, result, 0)
	expectJSON(t, "old path", renamed["old"], `"app/Foo.php"`, got.stdout)
	expectJSON(t, "new path", renamed["new"], `"app/Bar.php"`, got.stdout)
	expectJSON(t, "renamed", renamed["effect"], `"whole_file"`, got.stdout)
	expectJSON(t, "tests", result["tests"], `["T\\A::one","T\\B::two"]`, got.stdout)
}

const (
	barPath   = "app/Bar.php"
	barSource = "<?php\n\nnamespace App;\n\nfunction bar(): int\n{\n    return 1;\n}\n"
)

func bucketsBaseline(t *testing.T, tests, fooLines string) (string, string, string) {
	t.Helper()
	directory := workspace(t)
	base := baseSource(t)
	changed := strings.Replace(base, "return $x * 2;", "return $x * 3;", 1)
	writeFile(t, filepath.Join(directory, fixtureSource), changed)
	writeFile(t, filepath.Join(directory, barPath), barSource)
	entry := func(source, lines string) string {
		return fmt.Sprintf(`{"sha256":%q,"lines":%s,"functions":{}}`, digest([]byte(source)), lines)
	}
	document := fmt.Sprintf(`{"schema":"opcov-report/2","generator":{"opcov":"1.0.0","php":"8.5.12","zts":false,"vm":"HYBRID"},"settings":{"collect_paths":["app"],"exclude_paths":[],"exclude_pattern":null},"paths":{"mode":"relative","root":%q},"tests":%s,"files":{%q:%s,%q:%s}}`,
		directory, tests, barPath, entry(barSource, "{}"), fixtureSource, entry(base, fooLines))
	baseline := filepath.Join(directory, "baseline.json")
	writeFile(t, baseline, document)
	return directory, baseline, unified(fixtureSource, &base, &changed)
}

func TestAFunctionAClassSetupRanSelectsItsTestClass(t *testing.T) {
	directory, baseline, diff := bucketsBaseline(t, `["T\\A::one","T\\B::two",{"bucket":"class_setup","class":"T\\C"}]`, `{"9":[0,1],"21":[2]}`)
	got := runImpactDiff(t, directory, baseline, diff, "--format", "json")
	expectCode(t, got, 0)
	result := impactJSON(t, got)
	expectJSON(t, "no test entered baz", result["tests"], `[]`, got.stdout)
	expectJSON(t, "the class whose setup ran it", result["classes"], `["T\\C"]`, got.stdout)
	function := change(t, result, 0)["functions"].([]any)[0].(map[string]any)
	expectJSON(t, "the bucket", function["outside"], `[{"bucket":"class_setup","class":"T\\C"}]`, got.stdout)
	filter := runImpactDiff(t, directory, baseline, diff, "--format", "filter")
	expectCode(t, filter, 0)
	if want := "/^(?:T\\\\C::)/i\n"; filter.stdout != want {
		t.Errorf("the whole class reruns: got %q, want %q", filter.stdout, want)
	}
}

func TestAFunctionRunOutsideEveryTestCannotBeBounded(t *testing.T) {
	for _, c := range []struct {
		name   string
		bucket string
		reason string
	}{
		{"the bootstrap", `{"bucket":"bootstrap"}`, "  run every test: App\\Foo::baz ran while the test runner bootstrapped, so every test may depend on it\n"},
		{"between tests", `{"bucket":"between_tests"}`, "  run every test: App\\Foo::baz ran between tests, outside every test and bucket, so the test it depends on is unknown\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			directory, baseline, diff := bucketsBaseline(t, `["T\\A::one",`+c.bucket+`]`, `{"9":[0],"21":[1]}`)
			got := runImpactDiff(t, directory, baseline, diff)
			expectCode(t, got, 1)
			expectText(t, got.stdout, c.reason)
		})
	}
}
