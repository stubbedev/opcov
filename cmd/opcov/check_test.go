package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/snapshot"
)

const (
	nextReport     = "next.json"
	callsLog       = "calls.log"
	testCommand    = "tests.sh"
	checkReport    = "build/opcov.json"
	recordAndWrite = "#!/bin/sh\necho \"$@\" >> calls.log\necho testing\n[ -f next.json ] && cp next.json build/opcov.json\nexit \"$1\"\n"
	labelFilter    = `/^(?:T\\A::(?:one)(?: |$)|T\\B::(?:two)(?: |$))/i`
	unchangedLine  = "check: nothing changed since the last check\n"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == serveName {
		os.Exit(run(os.Args[1:], testVersion, streams{in: os.Stdin, out: os.Stdout, err: os.Stderr}))
	}
	os.Exit(m.Run())
}

type checked struct {
	root   string
	report string
}

func checkedProjectIn(t *testing.T, root string) checked {
	t.Helper()
	isolateRuntime(t)
	for _, directory := range []string{appDir, filepath.Dir(checkReport)} {
		if err := os.MkdirAll(filepath.Join(root, directory), directoryMode); err != nil {
			t.Fatal(err)
		}
	}
	source := baseSource(t)
	writeFile(t, filepath.Join(root, fixtureSource), source)
	composerProject(t, root)
	writeFile(t, filepath.Join(root, testCommand), recordAndWrite)
	writeFile(t, filepath.Join(root, nextReport), fooReport(root, digest([]byte(source)), extras{}))
	return checked{root: root, report: filepath.Join(root, checkReport)}
}

func checkedProject(t *testing.T) checked {
	t.Helper()
	return checkedProjectIn(t, t.TempDir())
}

func testCommandExiting(exit int) []string {
	return []string{"--", "sh", testCommand, strconv.Itoa(exit)}
}

func (c checked) run(exit int, extra ...string) ran {
	args := append([]string{checkName, "--root", c.root, "--report", c.report}, extra...)
	return runOpcov(append(args, testCommandExiting(exit)...)...)
}

func (c checked) runUncovered(exit int) ran {
	return runOpcov(append([]string{checkName, "--root", c.root, "--" + argNoServe}, testCommandExiting(exit)...)...)
}

func committed(t *testing.T) checked {
	t.Helper()
	c := checkedProject(t)
	gitIn(t, c.root, "init", "-q")
	gitIn(t, c.root, "add", "-A")
	gitIn(t, c.root, "commit", "-q", "-m", "base")
	return c
}

func (c checked) calls(t *testing.T) string {
	t.Helper()
	return readFile(t, filepath.Join(c.root, callsLog))
}

func (c checked) edit(t *testing.T, from, to string) {
	t.Helper()
	source := edited(t, from, to)
	writeFile(t, filepath.Join(c.root, fixtureSource), source)
	writeFile(t, filepath.Join(c.root, nextReport), fooReport(c.root, digest([]byte(source)), extras{}))
}

func baselined(t *testing.T) checked {
	t.Helper()
	c := checkedProject(t)
	got := c.run(0, "--no-serve")
	expectCode(t, got, exitOK)
	if want := "check: wrote the baseline " + c.report + " by running every test (no baseline yet)\n"; got.stdout != want {
		t.Errorf("got %q, want %q", got.stdout, want)
	}
	if got.stderr != "testing\n" {
		t.Errorf("the test command writes to standard error, got %q", got.stderr)
	}
	return c
}

func (c checked) expectBaselineKept(t *testing.T, before string) {
	t.Helper()
	if readFile(t, c.report) != before {
		t.Error("the baseline changed")
	}
	if exists(c.report + setAsideSuffix) {
		t.Error("the baseline is still set aside")
	}
}

func TestCheckRunsEveryTestOnceAndThenOnlyOnAChange(t *testing.T) {
	c := baselined(t)
	got := c.run(0, "--no-serve")
	expectCode(t, got, exitOK)
	if got.stdout != unchangedLine {
		t.Errorf("got %q, want %q", got.stdout, unchangedLine)
	}
	if calls := c.calls(t); calls != "0\n" {
		t.Errorf("one run of every test, got %q", calls)
	}
}

func TestCheckRunsTheTestsThatReachTheChangeAndGatesIt(t *testing.T) {
	c := baselined(t)
	c.edit(t, labelLine, labelEdit)
	got := c.run(0, "--no-serve")
	expectCode(t, got, 1)
	expectText(t, got.stdout, "App\\Foo::bar", "check: 1 changed member(s), 0 consumer(s) to depth, 0 by name, 0 untyped use(s); ran the tests matching "+labelFilter+"\n")
	if calls, want := c.calls(t), "0\n0 --filter "+labelFilter+"\n"; calls != want {
		t.Errorf("got the calls %q, want %q", calls, want)
	}
	if exists(c.report + setAsideSuffix) {
		t.Error("the baseline is still set aside")
	}
	if again := c.run(0, "--no-serve"); again.stdout != unchangedLine {
		t.Errorf("the check takes a snapshot, got %q", again.stdout)
	}
}

func TestCheckReportsAChangeNoTestReaches(t *testing.T) {
	c := checkedProject(t)
	next := filepath.Join(c.root, nextReport)
	writeFile(t, next, strings.NewReplacer(`"9":[0,1]`, `"9":[]`, `"10":[0,1]`, `"10":[]`, ":[0]", ":[]", ":[1]", ":[]").Replace(readFile(t, next)))
	expectCode(t, c.run(0, "--no-serve"), exitOK)
	writeFile(t, filepath.Join(c.root, fixtureSource), edited(t, "return $x * 2;", "return $x * 3;"))
	got := c.run(0, "--no-serve")
	expectCode(t, got, 1)
	want := "app/Foo.php:19-22\tmethod App\\Foo::baz\treached by no test\ncheck: 1 changed member(s), 0 consumer(s) to depth, 0 by name, 0 untyped use(s); no test reaches the change\n"
	if got.stdout != want {
		t.Errorf("got\n%s\nwant\n%s", got.stdout, want)
	}
	if calls := c.calls(t); calls != "0\n" {
		t.Errorf("no test runs, got the calls %q", calls)
	}
}

func TestCheckRunsEveryTestWhenTheBaselineCannotBoundTheChange(t *testing.T) {
	c := baselined(t)
	c.edit(t, "    public function baz", "    public const LIMIT = 1;\n\n    public function baz")
	got := c.run(0, "--no-serve")
	expectText(t, got.stdout, "ran every test (the baseline cannot bound app/Foo.php: line 19 changes declarations outside function bodies")
	if calls := c.calls(t); calls != "0\n0\n" {
		t.Errorf("no --filter for every test, got the calls %q", calls)
	}
	if exists(c.report + setAsideSuffix) {
		t.Error("the baseline is still set aside")
	}
}

func TestCheckRebuildsABaselineSomethingElseWrote(t *testing.T) {
	c := baselined(t)
	c.edit(t, labelLine, labelEdit)
	writeFile(t, c.report, readFile(t, c.report)+" ")
	got := c.run(0, "--no-serve")
	expectCode(t, got, exitOK)
	if want := "check: rebuilt the baseline by running every test (the report changed since the last check)\n"; got.stdout != want {
		t.Errorf("got %q, want %q", got.stdout, want)
	}
}

func TestCheckPutsTheBaselineBackWhenTheRunLeavesNoUsableReport(t *testing.T) {
	c := baselined(t)
	before := readFile(t, c.report)
	c.edit(t, labelLine, labelEdit)
	next := filepath.Join(c.root, nextReport)
	partial := readFile(t, next)
	if err := os.Remove(next); err != nil {
		t.Fatal(err)
	}
	got := c.run(0, "--no-serve")
	expectCode(t, got, exitFailed)
	expectText(t, got.stderr, fmt.Sprintf(errNoReport, c.report)+lineEnd)
	c.expectBaselineKept(t, before)
	writeFile(t, next, strings.Replace(partial, digest([]byte(edited(t, labelLine, labelEdit))), digest([]byte(baseSource(t))), 1))
	got = c.run(0, "--no-serve")
	expectCode(t, got, exitFailed)
	expectText(t, got.stderr, "was not built from the working tree:")
	c.expectBaselineKept(t, before)
}

func TestCheckRestoresTheBaselineAnInterruptedCheckLeftAside(t *testing.T) {
	c := baselined(t)
	if err := os.Rename(c.report, c.report+setAsideSuffix); err != nil {
		t.Fatal(err)
	}
	got := c.run(0, "--no-serve")
	expectCode(t, got, exitOK)
	if want := "check: restored the baseline an interrupted check left aside\n" + unchangedLine; got.stdout != want {
		t.Errorf("got %q, want %q", got.stdout, want)
	}
}

func TestAFailingTestCommandFailsTheCheck(t *testing.T) {
	c := checkedProject(t)
	expectCode(t, c.run(1, "--no-serve"), 1)
	c.edit(t, labelLine, labelEdit)
	got := c.run(3, "--no-serve")
	expectCode(t, got, 1)
	expectText(t, got.stdout, "check: the test command failed (exit status: 3)\n")
	missing := runOpcov(checkName, "--root", c.root, "--report", filepath.Join(c.root, "other.json"), "--", "opcov-no-such-command")
	expectCode(t, missing, exitFailed)
	if want := "cannot run opcov-no-such-command: No such file or directory (os error 2)\n"; missing.stderr != want {
		t.Errorf("got %q, want %q", missing.stderr, want)
	}
}

func TestCheckStartsAServerAndLeavesItRunningForTheNextOne(t *testing.T) {
	c := baselined(t)
	if got := runOpcov(serveName, "--root", c.root, "--stop"); got.stdout != notRunningOutput {
		t.Fatalf("a check that runs every test starts no server, got %q", got.stdout)
	}
	c.edit(t, labelLine, labelEdit)
	got := c.run(0)
	stopped := runOpcov(serveName, "--root", c.root, "--stop")
	expectCode(t, got, 1)
	expectText(t, got.stdout, "check: 1 changed member(s)")
	if stopped.stdout != stoppedOutput {
		t.Errorf("the check leaves its server running, --stop wrote %q, %q", stopped.stdout, stopped.stderr)
	}
}

func TestCheckWithoutAReportListsTheChangeRunsEveryTestAndSaysCoverageWasNotChecked(t *testing.T) {
	c := committed(t)
	unchanged := c.runUncovered(0)
	expectCode(t, unchanged, exitOK)
	if unchanged.stdout != headUnchanged+lineEnd {
		t.Errorf("got %q, want %q", unchanged.stdout, headUnchanged+lineEnd)
	}
	if exists(filepath.Join(c.root, callsLog)) {
		t.Error("a check with no change runs no test")
	}
	writeFile(t, filepath.Join(c.root, fixtureSource), edited(t, labelLine, labelEdit))
	got := c.runUncovered(0)
	expectCode(t, got, 1)
	expectText(t, got.stdout, "changed members:\n  app/Foo.php:7-17\tmethod App\\Foo::bar\n")
	if !strings.HasSuffix(got.stdout, uncheckedText+lineEnd) {
		t.Errorf("the check ends by saying coverage was not checked, got %q", got.stdout)
	}
	if got.stderr != "testing\n" {
		t.Errorf("the test command writes to standard error, got %q", got.stderr)
	}
	failing := c.runUncovered(3)
	expectCode(t, failing, 1)
	expectText(t, failing.stdout, fmt.Sprintf(failedLine, "exit status: 3")+uncheckedText+lineEnd)
	if calls := c.calls(t); calls != "0\n3\n" {
		t.Errorf("every test runs, without --filter, got the calls %q", calls)
	}
	if _, taken, failed := snapshot.Load(c.report); failed != nil || taken {
		t.Errorf("a check without a report takes no snapshot, got %v, %v", taken, failed)
	}
	if exists(c.report + setAsideSuffix) {
		t.Error("a check without a report sets no baseline aside")
	}
}

func TestCheckWithoutAReportNeedsGit(t *testing.T) {
	c := checkedProject(t)
	got := c.runUncovered(0)
	expectCode(t, got, exitFailed)
	expectText(t, got.stderr, "HEAD names no commit")
	if exists(filepath.Join(c.root, callsLog)) {
		t.Error("no test runs without a change to check")
	}
}

func TestCheckStopsAtOnceWhenTheServerSocketPathIsTooLong(t *testing.T) {
	c := checkedProjectIn(t, filepath.Join(t.TempDir(), strings.Repeat("p", longDirectory)))
	expectCode(t, c.run(0, "--"+argNoServe), exitOK)
	before := readFile(t, c.report)
	t.Setenv(runtimeVariable, "")
	c.edit(t, labelLine, labelEdit)
	got := c.run(0)
	expectCode(t, got, exitFailed)
	expectText(t, got.stderr, tooLongSocket)
	if calls := c.calls(t); calls != "0\n" {
		t.Errorf("no test runs, got the calls %q", calls)
	}
	c.expectBaselineKept(t, before)
}
