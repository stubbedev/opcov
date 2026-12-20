package oserror

import (
	"fmt"
	"io/fs"
	"syscall"
	"unicode"
	"unicode/utf8"
)

const errOS = "%s (os error %d)"

func Describe(err error) string {
	if path, isPath := err.(*fs.PathError); isPath { //nolint:errorlint
		err = path.Err
	}
	errno, isOS := err.(syscall.Errno) //nolint:errorlint
	if !isOS {
		return err.Error()
	}
	detail := errno.Error()
	first, size := utf8.DecodeRuneInString(detail)
	return fmt.Sprintf(errOS, string(unicode.ToUpper(first))+detail[size:], int(errno))
}

type Error struct {
	Err error
}

func (e *Error) Error() string {
	return Describe(e.Err)
}

func (e *Error) Unwrap() error {
	return e.Err
}
