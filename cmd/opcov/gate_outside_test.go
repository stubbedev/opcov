package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const (
	outsideSelection = "app/Foo.php:14"
	outsideReport    = `{"schema":"opcov-report/2","generator":{"opcov":"1.0.0","php":"8.5.12","zts":false,"vm":"HYBRID"},"settings":{"collect_paths":["app"],"exclude_paths":[],"exclude_pattern":null},"paths":{"mode":"relative","root":"@ROOT@"},"tests":["T\\A::one",{"bucket":"providers","class":"T\\A"}],"files":{`
	outsideEntry     = `"app/Foo.php":{"sha256":"@SHA@","lines":{"9":[0],"10":[0],"11":[0],"13":[0],"14":[1],"16":[0]},"functions":{"App\\Foo::bar":{"span":null,"outcomes":[{"id":"o1","site":2,"kind":"CoalesceValue","line":9,"span":null,"hits":[0]},{"id":"o2","site":2,"kind":"CoalesceFallback","line":9,"span":null,"hits":[0]},{"id":"o3","site":4,"kind":"IfTrue","line":10,"span":null,"hits":[0]},{"id":"o4","site":4,"kind":"IfFalse","line":10,"span":null,"hits":[0]},{"id":"o5","site":7,"kind":"LoopBack","line":13,"span":null,"hits":[0]},{"id":"o6","site":7,"kind":"LoopExit","line":13,"span":null,"hits":[1]}],"loops":[{"id":"l1","site":7,"kind":"Foreach","line":13,"zero":[1],"second":[1]}]}}}`
)

func gateOutside(t *testing.T, format string) ran {
	t.Helper()
	directory := workspace(t)
	source := readFile(t, filepath.Join(fixtureDir, fixtureSource))
	writeFile(t, filepath.Join(directory, fixtureSource), source)
	reportPath := filepath.Join(directory, reportName)
	writeFile(t, reportPath, strings.NewReplacer(rootToken, directory, shaToken, digest([]byte(source))).Replace(outsideReport+outsideEntry+reportTail))
	got := runGate(t, directory, reportPath, "--files", outsideSelection, formatFlag, format)
	expectCode(t, got, exitOK, format)
	return got
}

func TestGateCountsWhatOnlyABucketRanAndListsItInJSON(t *testing.T) {
	result := gateResult(t, gateOutside(t, formatJSON))
	bar := result.function(fooBar)
	result.expect("the outcome only a bucket took", bar["outcomes_outside_tests"], `[{"id":"o6","kind":"LoopExit","line":13,"span":null,"outside":["data providers of T\\A"]}]`)
	result.expect("the loop counts only a bucket reached", bar["loops_outside_tests"], `[{"id":"l1","kind":"Foreach","line":13,"ran":"zero","outside":["data providers of T\\A"]},{"id":"l1","kind":"Foreach","line":13,"ran":"twice","outside":["data providers of T\\A"]}]`)
	result.expect("each line lists its buckets apart from its tests", lineOf(bar, 14), `{"line":14,"tests":[],"outside":["data providers of T\\A"]}`)
}

func lineOf(function map[string]any, number float64) any {
	for _, line := range function["lines"].([]any) {
		if line.(map[string]any)["line"] == number {
			return line
		}
	}
	return nil
}

func TestGateSaysInTextWhatOnlyABucketRan(t *testing.T) {
	expectText(t, gateOutside(t, "text").stdout,
		"    outcome o6 LoopExit at line 13 was taken only outside tests: data providers of T\\A\n",
		"    loop l1 (Foreach, line 13) ran zero times only outside tests: data providers of T\\A\n",
		"    line 14: outside tests: data providers of T\\A\n",
		"    line 9: T\\A::one\n",
	)
}
