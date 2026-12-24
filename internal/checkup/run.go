package checkup

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/stubbedev/opcov/internal/canonical"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/process"
)

const (
	deadline         = time.Minute
	fileMode         = 0o600
	workspacePattern = "opcov-doctor-*"
	probeName        = "probe.php"
	scriptName       = "doctor.php"
	resultName       = "result.json"
	outputName       = "output.txt"
	defineFlag       = "-d"
	enabledSetting   = "opcov.enabled=1"
	collectSetting   = "opcov.collect_paths="
	replacement      = "\uFFFD"

	createVerb = "create"
	writeVerb  = "write"
	readVerb   = "read"
	removeVerb = "remove"
	runVerb    = "run"
	waitVerb   = "wait for"

	errDeadline   = "%s did not finish the self-test within %d seconds"
	errUnreadable = "cannot read the self-test result %s: %v"
	errNoResult   = "%s exited without writing the self-test result %s; its output was:\n%s"
	errDied       = "%s failed (%s) before writing the self-test result; its output was:\n%s"
)

//go:embed probe.php
var probeSource []byte

//go:embed doctor.php
var selfTestScript []byte

func Run(php, cliVersion string) (Checkup, *failure.Failure) {
	created, err := os.MkdirTemp("", workspacePattern)
	if err != nil {
		return Checkup{}, failure.IO(createVerb, os.TempDir(), err)
	}
	checkup, failed := examine(created, php, cliVersion)
	if err := os.RemoveAll(created); err != nil && failed == nil {
		failed = failure.IO(removeVerb, created, err)
	}
	return checkup, failed
}

func examine(created, php, cliVersion string) (Checkup, *failure.Failure) {
	workspace, err := filepath.EvalSymlinks(created)
	if err != nil {
		return Checkup{}, failure.IO(canonical.Verb, created, err)
	}
	script := filepath.Join(workspace, scriptName)
	for path, content := range map[string][]byte{filepath.Join(workspace, probeName): probeSource, script: selfTestScript} {
		if err := os.WriteFile(path, content, fileMode); err != nil {
			return Checkup{}, failure.IO(writeVerb, path, err)
		}
	}
	result, outputPath := filepath.Join(workspace, resultName), filepath.Join(workspace, outputName)
	state, failed := execute(php, outputPath, defineFlag, enabledSetting, defineFlag, collectSetting+workspace, script, result)
	if failed != nil {
		return Checkup{}, failed
	}
	raw, err := os.ReadFile(outputPath) //nolint:gosec
	if err != nil {
		return Checkup{}, failure.IO(readVerb, outputPath, err)
	}
	startupOutput := strings.ToValidUTF8(string(raw), replacement)
	content, err := os.ReadFile(result)
	switch {
	case errors.Is(err, fs.ErrNotExist) && state.Success():
		return Checkup{}, failure.NewFailed(fmt.Sprintf(errNoResult, php, result, startupOutput))
	case errors.Is(err, fs.ErrNotExist):
		return Checkup{}, failure.NewFailed(fmt.Sprintf(errDied, php, process.Describe(state), startupOutput))
	case err != nil:
		return Checkup{}, failure.IO(readVerb, result, err)
	}
	child, err := parseChild(content)
	if err != nil {
		return Checkup{}, failure.NewFailed(fmt.Sprintf(errUnreadable, result, err))
	}
	return assess(php, cliVersion, &child, startupOutput), nil
}

func execute(php, outputPath string, args ...string) (*os.ProcessState, *failure.Failure) {
	output, err := os.Create(outputPath) //nolint:gosec
	if err != nil {
		return nil, failure.IO(createVerb, outputPath, err)
	}
	defer output.Close()
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	command := exec.CommandContext(ctx, php, args...) //nolint:gosec
	command.Stdout, command.Stderr = output, output
	if err := command.Start(); err != nil {
		return nil, failure.IO(runVerb, php, process.StartCause(err))
	}
	err = command.Wait()
	if ctx.Err() != nil {
		return nil, failure.NewFailed(fmt.Sprintf(errDeadline, php, int(deadline.Seconds())))
	}
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		return nil, failure.IO(waitVerb, php, err)
	}
	return command.ProcessState, nil
}
