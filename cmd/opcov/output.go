package main

import (
	"bufio"
	"errors"

	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/output"
)

const alsoCleanup = "; also "

func writeAtomically(target string, write func(*bufio.Writer) error) *failure.Failure {
	return atomicFailure(output.WriteAtomically(target, write))
}

func writeDirectoryAtomically(target string, files []output.File) *failure.Failure {
	return atomicFailure(output.WriteDirectoryAtomically(target, files))
}

func atomicFailure(err error) *failure.Failure {
	if err == nil {
		return nil
	}
	written := err.(*output.AtomicWriteError) //nolint:errorlint
	content, isContent := errors.AsType[*failure.Failure](written.Failure)
	if !isContent {
		content = failure.NewFailed(written.Failure.Error())
	}
	if written.Cleanup == nil {
		return content
	}
	return &failure.Failure{Severity: content.Severity, Message: content.Message + alsoCleanup + written.Cleanup.Error()}
}
