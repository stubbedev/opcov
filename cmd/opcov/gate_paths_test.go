package main

import (
	"strings"
	"testing"
)

const guardSource = `<?php

namespace App;

final class Guard
{
    public function check(bool $a, bool $b): int
    {
        if ($a) {
            $this->fail();
        }
        return $b ? 1 : 2;
    }

    private function fail(): never
    {
        throw new \LogicException();
    }
}
`

const (
	guardPath       = "app/Guard.php"
	guardOutcomes   = `"span":null,"outcomes":[{"id":"o0","site":2,"kind":"IfTrue","line":9,"span":null,"hits":[]},{"id":"o1","site":2,"kind":"IfFalse","line":9,"span":null,"hits":[0]},{"id":"o2","site":5,"kind":"IfTrue","line":12,"span":null,"hits":[0]},{"id":"o3","site":5,"kind":"IfFalse","line":12,"span":null,"hits":[1]}],"loops":[]`
	guardGraph      = `"graph":{"nodes":[{"ends":false,"next":{"o0":1,"o1":1}},{"ends":false,"next":{"o2":2,"o3":2}},{"ends":true,"next":{}}],"entries":[0]}`
	guardTaken      = `"taken":[{"entry":0,"outcomes":["o1","o2"],"hits":[0]}]`
	checkRange      = guardPath + ":7-13"
	pathsOption     = "--paths"
	pathLimitOption = "--path-limit"
)

func guardProject(t *testing.T, paths string) (string, string) {
	t.Helper()
	return typedProject(t, gateSource{guardPath, guardSource, `"App\\Guard::check":{` + guardOutcomes + paths + `}`})
}

func recordedPaths(graph, taken, gaps string) string {
	return `,"paths":{` + graph + `,` + taken + `,"gaps":[` + gaps + `]}`
}

func TestGateHoldsChangedFunctionsToAShareOfTheirFeasiblePaths(t *testing.T) {
	directory, reportPath := guardProject(t, recordedPaths(guardGraph, guardTaken, ""))
	const measured = "paths: 1 of 2 feasible taken (50%), "
	untaken := "untaken path: o1 IfFalse at line 9 -> o3 IfFalse at line 12"
	for _, c := range []struct {
		percent string
		verdict string
		found   string
	}{
		{"50", "at least 50%", "gate: 1 finding(s)"},
		{"51", "below 51%", "gate: 2 finding(s)"},
	} {
		got := runGate(t, directory, reportPath, "--files", checkRange, pathsOption, c.percent)
		expectText(t, got.stdout, measured+c.verdict, untaken, c.found)
	}
}

func TestGateWritesPathsAsJSON(t *testing.T) {
	directory, reportPath := guardProject(t, recordedPaths(guardGraph, guardTaken, `"too_many_activations"`))
	got := runGate(t, directory, reportPath, "--files", checkRange, pathsOption, "100", "--format", "json")
	result := gateResult(t, got)
	function := result.value["files"].([]any)[0].(map[string]any)["functions"].([]any)[0].(map[string]any)
	result.expect("paths", function["paths"], `{"taken":1,"feasible":"2","exact":true,"threshold":100,"gaps":["too_many_activations"],"untaken":[[{"id":"o1","kind":"IfFalse","line":9,"span":null},{"id":"o3","kind":"IfFalse","line":12,"span":null}]]}`)
}

func TestGateFindsAFunctionWhosePathsCouldNotBeDrawn(t *testing.T) {
	directory, reportPath := guardProject(t, recordedPaths(`"graph":null`, `"taken":[]`, `"irreducible_loop"`))
	got := runGate(t, directory, reportPath, "--files", checkRange, pathsOption, "1")
	expectCode(t, got, 1)
	expectText(t, got.stdout, "paths: not measured", "paths are recorded incompletely: irreducible_loop", "gate: 2 finding(s)")
}

func TestGateNamesAFunctionOverThePathLimitWithoutHoldingItToTheThreshold(t *testing.T) {
	directory, reportPath := guardProject(t, recordedPaths(guardGraph, guardTaken, ""))
	for _, c := range []struct {
		limit string
		text  string
		found string
		json  string
	}{
		{"1", "paths: 1 of 2 feasible taken (50%), not held to 100%: over the limit of 1", "gate: 1 finding(s)", `"feasible":"2","exact":true,"threshold":100,"limit":"1","held":false`},
		{"2", "paths: 1 of 2 feasible taken (50%), below 100%", "gate: 2 finding(s)", `"feasible":"2","exact":true,"threshold":100,"limit":"2","held":true`},
	} {
		arguments := []string{"--files", checkRange, pathsOption, "100", pathLimitOption, c.limit}
		expectText(t, runGate(t, directory, reportPath, arguments...).stdout, c.text, "untaken path: o1 IfFalse at line 9 -> o3 IfFalse at line 12", c.found)
		expectText(t, runGate(t, directory, reportPath, append(arguments, "--format", "json")...).stdout, c.json)
	}
}

func TestGateRefusesAPathLimitItCannotApply(t *testing.T) {
	directory, reportPath := guardProject(t, recordedPaths(guardGraph, guardTaken, ""))
	for _, c := range []struct {
		arguments []string
		message   string
	}{
		{[]string{pathsOption, "100", pathLimitOption, "0"}, "--path-limit takes a number of paths from 1, not 0"},
		{[]string{pathLimitOption, "5"}, "--paths <PERCENT>"},
	} {
		got := runGate(t, directory, reportPath, append([]string{"--files", checkRange}, c.arguments...)...)
		expectCode(t, got, 2, c.arguments...)
		expectText(t, got.stderr, c.message)
	}
}

func TestGateIgnoresPathsUnlessAsked(t *testing.T) {
	directory, reportPath := guardProject(t, recordedPaths(guardGraph, guardTaken, ""))
	got := runGate(t, directory, reportPath, "--files", checkRange)
	if strings.Contains(got.stdout, "path:") || strings.Contains(got.stdout, "paths:") {
		t.Errorf("paths are reported without %s:\n%s", pathsOption, got.stdout)
	}
}

func TestGateRefusesAPathThresholdItCannotApply(t *testing.T) {
	directory, reportPath := guardProject(t, "")
	for _, c := range []struct{ percent, message string }{
		{"0", "--paths takes a percentage from 1 to 100, not 0"},
		{"101", "--paths takes a percentage from 1 to 100, not 101"},
		{"100", "run the tests with opcov.path_coverage=1"},
	} {
		got := runGate(t, directory, reportPath, "--files", checkRange, pathsOption, c.percent)
		expectCode(t, got, 2, c.percent)
		expectText(t, got.stderr, c.message)
	}
}
