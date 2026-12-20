package main

import (
	"fmt"
	"os"

	"github.com/stubbedev/opcov/internal/failure"
)

const (
	identityFormat = "%s\n%d\n%d"
	executableName = "the opcov executable"
	locateVerb     = "locate"
	inspectVerb    = "inspect"
)

func buildIdentity(version string) ([]byte, *failure.Failure) {
	executable, err := os.Executable()
	if err != nil {
		return nil, failure.IO(locateVerb, executableName, err)
	}
	info, err := os.Stat(executable)
	if err != nil {
		return nil, failure.IO(inspectVerb, executable, err)
	}
	return fmt.Appendf(nil, identityFormat, version, info.Size(), info.ModTime().UnixNano()), nil
}
