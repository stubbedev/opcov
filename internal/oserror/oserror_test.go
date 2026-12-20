package oserror_test

import (
	"errors"
	"io/fs"
	"syscall"
	"testing"

	"github.com/stubbedev/opcov/internal/oserror"
)

const (
	openOperation   = "open"
	missingPath     = "/missing"
	plainMessage    = "plain failure"
	notFound        = "No such file or directory (os error 2)"
	permission      = "Permission denied (os error 13)"
	errDescribe     = "Describe(%#v) = %q, want %q"
	errWrappedError = "Error{%#v} = %q, want %q"
)

func TestErrorsFromTheOperatingSystemAreDescribedAsRustDescribesThem(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{syscall.ENOENT, notFound},
		{&fs.PathError{Op: openOperation, Path: missingPath, Err: syscall.EACCES}, permission},
		{errors.New(plainMessage), plainMessage},
	}
	for _, each := range cases {
		if got := oserror.Describe(each.err); got != each.want {
			t.Errorf(errDescribe, each.err, got, each.want)
		}
		if got := (&oserror.Error{Err: each.err}).Error(); got != each.want {
			t.Errorf(errWrappedError, each.err, got, each.want)
		}
	}
}
