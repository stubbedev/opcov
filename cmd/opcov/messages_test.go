package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

type fullDevice struct{}

func (fullDevice) Write([]byte) (int, error) { return 0, syscall.ENOSPC }

func TestOutputThatCannotBeWrittenFailsTheCommand(t *testing.T) {
	directory, reportPath := project(t, extras{})
	for _, args := range [][]string{
		{gateName, "--report", reportPath, "--base", directory, "--files", fixtureSource},
		{doctorName, "--report", reportPath},
		{consumersName, "--root", consumersProject(t), "--no-serve", "--target", renderTarget},
	} {
		var stderr bytes.Buffer
		code := run(args, testVersion, streams{in: strings.NewReader(""), out: fullDevice{}, err: &stderr})
		if want := "cannot write to standard output: No space left on device (os error 28)\n"; code != exitFailed || stderr.String() != want {
			t.Errorf("%v: exit %d, stderr %q, want %q", args, code, stderr.String(), want)
		}
	}
}

func TestInputsThatCannotBeUsedAreNamedAsTheyWereRead(t *testing.T) {
	directory, reportPath := project(t, extras{})
	got := runOpcov(gateName, "--report", reportPath, "--base", directory, "--files", fixtureSource+":5-2")
	expectCode(t, got, exitFailed)
	expectText(t, got.stderr, "argument line 1: \"5-2\" is not a line range")
	root, working := consumersProject(t), t.TempDir()
	t.Chdir(working)
	got = runOpcov(consumersName, "--root", root, "--no-serve", "--target", renderTarget, "--routes", "missing.json")
	expectCode(t, got, exitFailed)
	expectText(t, got.stderr, "cannot read "+filepath.Join(working, "missing.json")+": No such file or directory (os error 2)\n")
}
