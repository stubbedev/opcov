package main

import (
	"bufio"
	"errors"

	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/output"
)

const alsoCleanup = "; also "

func writeAtomically(target string, write func(*bufio.Writer) error) *failure.Failure {
	err := output.WriteAtomically(target, write)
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
