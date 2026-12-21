package failure

import (
	"errors"
	"fmt"

	"github.com/stubbedev/opcov/internal/oserror"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	exitClean    = 0
	exitFindings = 1
	exitRefused  = 1
	exitFailed   = 2
	errIO        = "cannot %s %s: %s"
)

type Verdict uint8

const (
	Clean Verdict = iota
	Findings
)

func (v Verdict) ExitCode() int {
	if v == Findings {
		return exitFindings
	}
	return exitClean
}

type Severity uint8

const (
	Refused Severity = iota
	Failed
)

func (s Severity) ExitCode() int {
	if s == Refused {
		return exitRefused
	}
	return exitFailed
}

type Failure struct {
	Severity Severity
	Message  string
}

func (f *Failure) Error() string {
	return f.Message
}

func NewFailed(message string) *Failure {
	return &Failure{Severity: Failed, Message: message}
}

func Of(err error) *Failure {
	if failed, isFailure := errors.AsType[*Failure](err); isFailure {
		return failed
	}
	return NewFailed(err.Error())
}

func NewRefused(message string) *Failure {
	return &Failure{Severity: Refused, Message: message}
}

func Merge(err report.StreamMergeError, names []string) *Failure {
	severity := Failed
	if err.IsRefusal() {
		severity = Refused
	}
	return &Failure{Severity: severity, Message: report.Describe(err, names)}
}

func IO(action, path string, err error) *Failure {
	return NewFailed(fmt.Sprintf(errIO, action, path, oserror.Describe(err)))
}
