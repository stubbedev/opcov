package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	gateReport        = "report.json"
	laravelFixture    = "../../crates/opcov-php/tests/fixtures/foreign_keys"
	composerDirectory = "vendor/composer"
	appAutoload       = `<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'App\\' => array($baseDir . '/app'),
);
`
	noFiles         = "<?php\n\nreturn array();\n"
	noPackages      = `{"packages": [], "dev": true, "dev-package-names": []}`
	freshSource     = "<?php\n\nfunction fresh(): int\n{\n    return 1;\n}\n"
	errGateCode     = "gate %q exits %d, want %d\nstdout: %s\nstderr: %s"
	errGateJSON     = "%s:\ngot  %s\nwant %s\nstdout: %s"
	errGateContains = "%q not in:\n%s"
)

func runGate(t *testing.T, directory, reportPath string, args ...string) ran {
	t.Helper()
	return runOpcov(append([]string{"gate", "--report", reportPath, "--base", directory}, args...)...)
}

func expectCode(t *testing.T, got ran, code int, args ...string) {
	t.Helper()
	if got.code != code {
		t.Fatalf(errGateCode, args, got.code, code, got.stdout, got.stderr)
	}
}

func expectText(t *testing.T, text string, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if !strings.Contains(text, line) {
			t.Errorf(errGateContains, line, text)
		}
	}
}

func decoded(t *testing.T, text string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("decoding %s: %v", text, err)
	}
	return value
}

type gateJSON struct {
	t      *testing.T
	stdout string
	value  map[string]any
}

func gateResult(t *testing.T, got ran) gateJSON {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal([]byte(got.stdout), &value); err != nil {
		t.Fatalf("gate wrote no JSON object (%v), exit %d\nstdout: %s\nstderr: %s", err, got.code, got.stdout, got.stderr)
	}
	return gateJSON{t: t, stdout: got.stdout, value: value}
}

func (g gateJSON) expect(what string, got any, want string) {
	g.t.Helper()
	if !reflect.DeepEqual(got, decoded(g.t, want)) {
		encoded, _ := json.Marshal(got)
		g.t.Errorf(errGateJSON, what, encoded, want, g.stdout)
	}
}

func (g gateJSON) functions() []map[string]any {
	var all []map[string]any
	for _, file := range g.value["files"].([]any) {
		for _, function := range file.(map[string]any)["functions"].([]any) {
			all = append(all, function.(map[string]any))
		}
	}
	return all
}

func (g gateJSON) keys() []string {
	var keys []string
	for _, function := range g.functions() {
		keys = append(keys, function["key"].(string))
	}
	return keys
}

func (g gateJSON) function(key string) map[string]any {
	g.t.Helper()
	for _, function := range g.functions() {
		if function["key"] == key {
			return function
		}
	}
	g.t.Fatalf("no function %s in %s", key, g.stdout)
	return nil
}

func expectKeys(t *testing.T, g gateJSON, want ...string) {
	t.Helper()
	if got := g.keys(); !reflect.DeepEqual(got, want) && (len(got) != 0 || len(want) != 0) {
		t.Errorf("functions %q, want %q", got, want)
	}
}

func gateProject(t *testing.T) (string, string) {
	t.Helper()
	return project(t, extras{})
}

func writeIn(t *testing.T, directory, relative, content string) {
	t.Helper()
	path := filepath.Join(directory, relative)
	if err := os.MkdirAll(filepath.Dir(path), directoryMode); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, content)
}

func editReport(t *testing.T, reportPath, from, to string) {
	t.Helper()
	text := readFile(t, reportPath)
	if !strings.Contains(text, from) {
		t.Fatalf("the report does not hold %s", from)
	}
	writeFile(t, reportPath, strings.Replace(text, from, to, 1))
}

func TestGateReportsUncoveredLinesOfAChangedFunction(t *testing.T) {
	directory, reportPath := gateProject(t)
	got := runGate(t, directory, reportPath, "--files", "app/Foo.php:21")
	expectCode(t, got, 1)
	expectText(t, got.stdout, "  App\\Foo::baz (lines 19-22)\n", "    uncovered lines: 21\n", "gate: 1 finding(s) in 1 changed function(s)")
}

func TestGateReportsUnseenOutcomesAndLoopFindingsWithTheTestsPerLine(t *testing.T) {
	directory, reportPath := gateProject(t)
	got := runGate(t, directory, reportPath, "--files", "app/Foo.php:14", "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	expectKeys(t, result, `App\Foo::bar`)
	bar := result.function(`App\Foo::bar`)
	result.expect("verdict", result.value["verdict"], `"findings"`)
	result.expect("span from the source", bar["span"], `[7,5,17,6]`)
	result.expect("every line ran", bar["uncovered_lines"], `[]`)
	result.expect("the engine outcome o7 does not count toward verdicts", bar["unseen_outcomes"], `[{"id":"o6","kind":"LoopExit","line":13,"span":null}]`)
	result.expect("the loop never ran zero times", bar["loops_never_zero"], `[{"id":"l1","kind":"Foreach","line":13}]`)
	result.expect("the loop never ran twice", bar["loops_never_twice"], `[{"id":"l1","kind":"Foreach","line":13}]`)
	result.expect("each line lists the tests that ran it", bar["lines"].([]any)[0], `{"line":9,"tests":["T\\A::one","T\\B::two"]}`)
	result.expect("three findings", result.value["findings"], `3`)
}

func TestGatePassesACoveredFunctionAndChecksItsClosures(t *testing.T) {
	directory, reportPath := gateProject(t)
	got := runGate(t, directory, reportPath, "--files", "app/Foo.php:28", "--format", "json")
	expectCode(t, got, 0)
	result := gateResult(t, got)
	result.expect("verdict", result.value["verdict"], `"pass"`)
	expectKeys(t, result, `App\helper`, "{closure}@app/Foo.php:27-27")
}

func TestGateChecksOnlyTheClosureAChangeIsInside(t *testing.T) {
	directory, reportPath := gateProject(t)
	got := runGate(t, directory, reportPath, "--files", "app/Foo.php:27", "--format", "json")
	expectCode(t, got, 0)
	expectKeys(t, gateResult(t, got), "{closure}@app/Foo.php:27-27")
}

func TestGateChecksEveryFunctionOfABarePath(t *testing.T) {
	directory, reportPath := gateProject(t)
	got := runGate(t, directory, reportPath, "--files", "app/Foo.php", "--format", "json")
	expectCode(t, got, 1)
	expectKeys(t, gateResult(t, got), "{main}@app/Foo.php", `App\Foo::bar`, `App\Foo::baz`, `App\helper`, "{closure}@app/Foo.php:27-27")
}

func TestGateCountsAChangedFileNoTestLoaded(t *testing.T) {
	directory, reportPath := gateProject(t)
	writeIn(t, directory, "app/New.php", freshSource)
	got := runGate(t, directory, reportPath, "--files", "app/New.php:3-5,1")
	expectCode(t, got, 1)
	expectText(t, got.stdout, "app/New.php\n  never loaded by any test: changed lines 1, 3-5\n", "gate: 1 finding(s) in 0 changed function(s) and 1 changed file(s) no test loaded\n")
	got = runGate(t, directory, reportPath, "--files", "app/New.php", "app/Foo.php:28", "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	result.expect("verdict", result.value["verdict"], `"findings"`)
	result.expect("one finding per unloaded file", result.value["findings"], `1`)
	result.expect("a bare path changes the whole file", result.value["unloaded"], `[{"path":"app/New.php","changed":"whole_file"}]`)
	expectKeys(t, result, `App\helper`, "{closure}@app/Foo.php:27-27")
	result.expect("unmeasured", result.value["unmeasured"], `[]`)
}

func TestGateListsTheChangedAndRemovedLinesOfADiffOfAFileNoTestLoaded(t *testing.T) {
	directory, reportPath := gateProject(t)
	writeIn(t, directory, "app/New.php", freshSource)
	patch := filepath.Join(directory, "change.diff")
	writeFile(t, patch, "--- a/app/New.php\n+++ b/app/New.php\n@@ -5 +5 @@\n-    return 2;\n+    return 1;\n@@ -7,2 +6,0 @@\n-\n-function gone() {}\n")
	got := runGate(t, directory, reportPath, "--diff", patch, "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	result.expect("changed lines and the gaps of removed lines", result.value["unloaded"], `[{"path":"app/New.php","changed":{"parts":{"lines":[5],"removed_before":[7]}}}]`)
}

func TestGateListsChangedFilesThatCannotBeMeasuredWithoutFailing(t *testing.T) {
	directory, reportPath := gateProject(t)
	writeIn(t, directory, "tests/FooTest.php", freshSource)
	writeIn(t, directory, "app/Generated/Proxy.php", freshSource)
	editReport(t, reportPath, `"exclude_paths":[]`, `"exclude_paths":["app/Generated"]`)
	got := runGate(t, directory, reportPath, "--files", "README.md", "../outside.php", "app/Gone.php", "tests/FooTest.php", "app/Generated/Proxy.php")
	expectCode(t, got, 0)
	expectText(t, got.stdout,
		"not in the report: README.md (not a .php file)\n",
		"not in the report: ../outside.php (outside the report's root)\n",
		"not in the report: app/Gone.php (does not exist)\n",
		"not in the report: tests/FooTest.php (not in opcov.collect_paths)\n",
		"not in the report: app/Generated/Proxy.php (excluded by opcov.exclude_paths entry ",
		"gate: pass, 0 changed function(s) checked")
}

func TestGateDoesNotGuessWhatAnExcludePatternSelects(t *testing.T) {
	directory, reportPath := gateProject(t)
	writeIn(t, directory, "app/New.php", freshSource)
	editReport(t, reportPath, `"exclude_pattern":null`, `"exclude_pattern":"~/New~"`)
	got := runGate(t, directory, reportPath, "--files", "app/New.php", "--format", "json")
	expectCode(t, got, 0)
	result := gateResult(t, got)
	result.expect("no finding", result.value["unloaded"], `[]`)
	result.expect("the pattern is named as the reason", result.value["unmeasured"], `[{"path":"app/New.php","reason":"the report's opcov.exclude_pattern may exclude it, and the gate cannot evaluate PCRE patterns"}]`)
}

func TestGateRefusesACollectPathThatNoLongerResolves(t *testing.T) {
	directory, reportPath := gateProject(t)
	writeIn(t, directory, "app/New.php", freshSource)
	editReport(t, reportPath, `"collect_paths":["app"]`, `"collect_paths":["src"]`)
	got := runGate(t, directory, reportPath, "--files", "app/New.php")
	expectCode(t, got, 2)
	expectText(t, got.stderr, "cannot rebuild the report's file selection relative to", "src")
}

func TestGateReadsEntriesFromListFilesAndStandardInput(t *testing.T) {
	directory, reportPath := gateProject(t)
	list := filepath.Join(directory, "changed.txt")
	writeFile(t, list, "app/Foo.php:21\n\nREADME.md\n")
	got := runOpcovWith("app/Foo.php:9-10,28\n", "gate", "--report", reportPath, "--base", directory, "--format", "json", "--files", "@"+list, "@-")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	expectKeys(t, result, `App\Foo::bar`, `App\Foo::baz`, `App\helper`, "{closure}@app/Foo.php:27-27")
	result.expect("unmeasured", result.value["unmeasured"], `[{"path":"README.md","reason":"not a .php file"}]`)
}

func TestGateFailsOnASourceThatChangedOrIsMissing(t *testing.T) {
	directory, reportPath := gateProject(t)
	writeFile(t, filepath.Join(directory, fixtureSource), "<?php\n// edited\n")
	got := runGate(t, directory, reportPath, "--files", "app/Foo.php:21")
	expectCode(t, got, 2)
	expectText(t, got.stderr, "changed since the report was written", "app/Foo.php")
	if err := os.Remove(filepath.Join(directory, fixtureSource)); err != nil {
		t.Fatal(err)
	}
	got = runGate(t, directory, reportPath, "--files", "app/Foo.php:21")
	expectCode(t, got, 2)
	expectText(t, got.stderr, "cannot read source")
}

func TestGateRejectsBadInput(t *testing.T) {
	directory, reportPath := gateProject(t)
	got := runGate(t, directory, reportPath, "--files", "app/Foo.php:5-3")
	expectCode(t, got, 2)
	expectText(t, got.stderr, `"5-3" is not a line range`)
	for _, args := range [][]string{
		{"--files", "a", "--diff", "x.diff"},
		{},
	} {
		expectCode(t, runGate(t, directory, reportPath, args...), 2, args...)
	}
	expectCode(t, runGate(t, directory, filepath.Join(directory, "missing.json"), "--files", "app/Foo.php"), 2)
}

func sourceEntry(path, source, lines, functions string) string {
	return fmt.Sprintf(`"%s":{"sha256":"%s","lines":{%s},"functions":{%s}}`, path, digest([]byte(source)), lines, functions)
}

type gateSource struct {
	path      string
	source    string
	functions string
}

func sourcesProject(t *testing.T, sources ...gateSource) (string, string) {
	t.Helper()
	directory := workspace(t)
	sources = slices.SortedFunc(slices.Values(sources), func(a, b gateSource) int { return strings.Compare(a.path, b.path) })
	entries := make([]string, len(sources))
	for index, s := range sources {
		writeIn(t, directory, s.path, s.source)
		entries[index] = sourceEntry(s.path, s.source, "", s.functions)
	}
	reportPath := filepath.Join(directory, gateReport)
	writeFile(t, reportPath, reportOf(directory, strings.Join(entries, ",")))
	return directory, reportPath
}

func linesProject(t *testing.T, path, source, lines, functions string) (string, string) {
	t.Helper()
	directory := workspace(t)
	writeIn(t, directory, path, source)
	reportPath := filepath.Join(directory, gateReport)
	writeFile(t, reportPath, reportOf(directory, sourceEntry(path, source, lines, functions)))
	return directory, reportPath
}

func composerProject(t *testing.T, directory string) {
	t.Helper()
	copyProject(t, filepath.Join(laravelFixture, composerDirectory), filepath.Join(directory, composerDirectory))
	writeIn(t, directory, "composer.json", readFile(t, filepath.Join(laravelFixture, "composer.json")))
	writeIn(t, directory, filepath.Join(composerDirectory, "autoload_psr4.php"), appAutoload)
	writeIn(t, directory, filepath.Join(composerDirectory, "autoload_files.php"), noFiles)
	writeIn(t, directory, filepath.Join(composerDirectory, "installed.json"), noPackages)
}

func laravelProject(t *testing.T, directory string) {
	t.Helper()
	for _, part := range []string{"vendor", "bootstrap", "composer.json"} {
		copyProject(t, filepath.Join(laravelFixture, part), filepath.Join(directory, part))
	}
}

func typedProject(t *testing.T, sources ...gateSource) (string, string) {
	t.Helper()
	directory, reportPath := sourcesProject(t, sources...)
	composerProject(t, directory)
	return directory, reportPath
}
