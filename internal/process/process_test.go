package process_test

import (
	"os/exec"
	"testing"

	"github.com/stubbedev/opcov/internal/oserror"
	"github.com/stubbedev/opcov/internal/process"
)

func TestHowAProcessEndedIsDescribedAsRustDescribesIt(t *testing.T) {
	for script, want := range map[string]string{
		"exit 0":     "exit status: 0",
		"exit 3":     "exit status: 3",
		"kill -9 $$": "signal: 9 (SIGKILL)",
	} {
		command := exec.Command("sh", "-c", script)
		_ = command.Run()
		if got := process.Describe(command.ProcessState); got != want {
			t.Errorf("%s: got %q, want %q", script, got, want)
		}
	}
}

func TestACommandThatDoesNotExistIsNoSuchFile(t *testing.T) {
	err := exec.Command("opcov-no-such-command").Run()
	if got, want := oserror.Describe(process.StartCause(err)), "No such file or directory (os error 2)"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
