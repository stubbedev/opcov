package serve

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/oserror"
)

const (
	CommandName     = "serve"
	RootFlag        = "root"
	IdleTimeoutFlag = "idle-timeout"

	flagPrefix  = "--"
	spawnedIdle = time.Hour
	startup     = 10 * time.Second
	startupPoll = 20 * time.Millisecond

	errNoBinary  = "cannot find the opcov binary to start opcov serve: %s"
	errStart     = "cannot start opcov serve: %s"
	errNotListen = "opcov serve did not listen on %s within %s"
)

func listening(root string) (bool, *failure.Failure) {
	conn, running, err := dial(root)
	if err != nil {
		return false, failure.NewFailed(err.Error())
	}
	if running {
		_ = conn.Close()
	}
	return running, nil
}

func spawn(root string) *failure.Failure {
	program, err := os.Executable()
	if err != nil {
		return failure.NewFailed(fmt.Sprintf(errNoBinary, oserror.Describe(err)))
	}
	idle := strconv.Itoa(int(spawnedIdle.Seconds()))
	command := exec.Command(program, CommandName, flagPrefix+RootFlag, root, flagPrefix+IdleTimeoutFlag, idle) //nolint:gosec
	if err := command.Start(); err != nil {
		return failure.NewFailed(fmt.Sprintf(errStart, oserror.Describe(err)))
	}
	if err := command.Process.Release(); err != nil {
		return failure.NewFailed(fmt.Sprintf(errStart, oserror.Describe(err)))
	}
	return nil
}

func Ensure(root string) *failure.Failure {
	running, failed := listening(root)
	if failed != nil || running {
		return failed
	}
	if failed := spawn(root); failed != nil {
		return failed
	}
	for deadline := time.Now().Add(startup); time.Now().Before(deadline); time.Sleep(startupPoll) {
		if running, failed := listening(root); failed != nil || running {
			return failed
		}
	}
	socket, err := SocketPath(root)
	if err != nil {
		return failure.NewFailed(err.Error())
	}
	return failure.NewFailed(fmt.Sprintf(errNotListen, socket, startup))
}
