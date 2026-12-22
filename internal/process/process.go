package process

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	exitedFormat   = "exit status: %d"
	signaledFormat = "signal: %d (%s)"
	coreDumped     = " (core dumped)"
)

func Describe(state *os.ProcessState) string {
	status := state.Sys().(syscall.WaitStatus)
	if !status.Signaled() {
		return fmt.Sprintf(exitedFormat, status.ExitStatus())
	}
	described := fmt.Sprintf(signaledFormat, int(status.Signal()), unix.SignalName(status.Signal()))
	if status.CoreDump() {
		described += coreDumped
	}
	return described
}

func StartCause(err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return syscall.ENOENT
	}
	return err
}
