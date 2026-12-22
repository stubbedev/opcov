package main

import (
	"bufio"

	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/output"
)

func writeAtomically(target string, write func(*bufio.Writer) error) *failure.Failure {
	return output.Failure(output.WriteAtomically(target, write))
}

func writeDirectoryAtomically(target string, files []output.File) *failure.Failure {
	return output.Failure(output.WriteDirectoryAtomically(target, files))
}
