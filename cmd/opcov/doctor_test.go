package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	unmatchedOutcome = `,{"id":"o8","site":13,"kind":"IfTrue","line":14,"span":null,"hits":[1]}`
	unknownFunction  = `,"App\\Foo::gone":{"span":null,"outcomes":[],"loops":[]}`
	brokenSource     = "<?php\nfunction (\n"
	fakePHPMode      = 0o755
)

func diagnoseWith(reportPath, format string) ran {
	return runOpcov(doctorName, "--report", reportPath, "--format", format)
}

func TestDoctorListsOutcomesWithoutASourceConstruct(t *testing.T) {
	_, reportPath := project(t, extras{outcomes: unmatchedOutcome})
	got := diagnoseWith(reportPath, formatText)
	expectCode(t, got, 1)
	expectText(t, got.stdout,
		"App\\Foo::bar o8 IfTrue on line 14: no source construct of this kind can produce an opcode on this line",
		"App\\Foo::bar o7 Engine on line 16 (excluded from verdicts): the outcome is engine-internal",
		"doctor: 2 of 8 outcome(s) have no source construct")
}

func TestDoctorPassesWhenOnlyExcludedOutcomesAreUnmatched(t *testing.T) {
	_, reportPath := project(t, extras{})
	got := diagnoseWith(reportPath, formatJSON)
	expectCode(t, got, exitOK)
	expectJSON(t, "the diagnosis", decoded(t, got.stdout), `{"outcomes":7,"unmatched":1,"unchecked_eval_entries":0,"files":[{"path":"app/Foo.php","missing_functions":[],"unmatched_outcomes":[`+
		`{"function":"App\\Foo::bar","id":"o7","kind":"Engine","line":16,"counts_toward_verdict":false,"reason":"the outcome is engine-internal and has no source construct"}]}]}`, got.stdout)
}

func TestDoctorCountsEvalEntriesInsteadOfReadingASourceForThem(t *testing.T) {
	_, reportPath := project(t, extras{})
	writeFile(t, reportPath, withEvalEntry(readFile(t, reportPath)))
	got := diagnoseWith(reportPath, formatText)
	expectCode(t, got, exitOK)
	expectText(t, got.stdout, "doctor: 1 eval()'d code entry not checked", "doctor: 1 of 7 outcome(s)")
}

func TestDoctorReportsFunctionsTheSourceDoesNotDeclare(t *testing.T) {
	_, reportPath := project(t, extras{functions: unknownFunction})
	got := diagnoseWith(reportPath, formatText)
	expectCode(t, got, 1)
	expectText(t, got.stdout, "App\\Foo::gone: the source declares no function `App\\Foo::gone`")
}

func TestDoctorFailsOnUnparsableAndStaleSources(t *testing.T) {
	_, reportPath := projectWith(t, brokenSource, extras{})
	got := diagnoseWith(reportPath, formatText)
	expectCode(t, got, exitFailed)
	expectText(t, got.stderr, "cannot parse `app/Foo.php`")
	directory, reportPath := project(t, extras{})
	writeFile(t, filepath.Join(directory, fixtureSource), "<?php\n")
	got = diagnoseWith(reportPath, formatText)
	expectCode(t, got, exitFailed)
	expectText(t, got.stderr, "app/Foo.php changed since the report was written")
}

func TestDoctorReadsEverySourceInParallelAndNamesTheStaleOne(t *testing.T) {
	directory, reportPath := manyReport(t, noBrokenEntry)
	got := diagnoseWith(reportPath, formatText)
	expectCode(t, got, exitOK)
	if want := "doctor: 0 of 0 outcome(s) have no source construct\n"; got.stdout != want {
		t.Errorf("got %q, want %q", got.stdout, want)
	}
	stale := manyPath(manyFiles / 2)
	writeFile(t, filepath.Join(directory, stale), "<?php\n// changed\n")
	got = diagnoseWith(reportPath, formatText)
	expectCode(t, got, exitFailed)
	expectText(t, got.stderr, stale)
}

func fakePHP(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "php")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), fakePHPMode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDoctorRunsTheProbeWithTheGivenPHP(t *testing.T) {
	loaded := `{"loaded":true,"php":"8.5.13","zts":false,"sapi":"cli","ini_file":"/etc/php.ini","scanned_files":null,"version":"` + testVersion + `",` +
		`"probe":{"covered":[4,5],"executable":[4,5,7],"outcomes":1},"status":{"off_reason":null,"off_code":null,"vm_kind":"HYBRID","conflicts":[]}}`
	php := fakePHP(t, `[ "$1 $2 $3" = "-d opcov.enabled=1 -d" ] || exit 9
directory="${4#opcov.collect_paths=}"
[ -f "$directory/probe.php" ] && [ "$5" = "$directory/doctor.php" ] || exit 8
cat > "$6" <<'JSON'
`+loaded+`
JSON
`)
	got := runOpcov(doctorName, "--php", php)
	expectCode(t, got, exitOK)
	want := "opcov doctor: " + php + "\n  PHP 8.5.13 NTS (cli), opcov " + testVersion + ", VM HYBRID\n  php.ini: /etc/php.ini\n  probe self-test: passed\ndoctor: 0 problem(s)\n"
	if got.stdout != want {
		t.Errorf("got\n%s\nwant\n%s", got.stdout, want)
	}
}

func TestDoctorFailsWhenPHPLeavesNoResult(t *testing.T) {
	for _, c := range []struct{ script, message string }{
		{"echo broken; exit 3\n", " failed (exit status: 3) before writing the self-test result; its output was:\nbroken\n"},
		{"echo quiet >&2\n", "result.json; its output was:\nquiet\n"},
		{"echo '{}' > \"$6\"\n", "result.json: missing field `loaded` at line 1 column 2"},
	} {
		got := runOpcov(doctorName, "--php", fakePHP(t, c.script))
		expectCode(t, got, exitFailed)
		expectText(t, got.stderr, c.message)
	}
	missing := filepath.Join(t.TempDir(), "php")
	got := runOpcov(doctorName, "--php", missing)
	expectCode(t, got, exitFailed)
	if want := "cannot run " + missing + ": No such file or directory (os error 2)\n"; got.stderr != want || strings.Contains(got.stdout, doctorName) {
		t.Errorf("got %q, %q, want %q", got.stdout, got.stderr, want)
	}
}
