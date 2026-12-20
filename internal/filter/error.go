package filter

import "fmt"

const (
	errMissingListfileName = "%s: `@` must be followed by the path of a listfile"
	errListfileUnreadable  = "%s: cannot read listfile %s: %v"
	errEmptyListfile       = "%s: listfile %s contains no paths"
	errEntryUnresolvable   = "%s: cannot resolve %s: %v"
	errNotCanonical        = "%s: %s resolved to %s, which is not an absolute path without `.` or `..` segments"
)

type FilterError interface {
	error
	filterError()
}

type MissingListfileNameError struct {
	Setting PathSetting
}

type ListfileUnreadableError struct {
	Setting  PathSetting
	Listfile string
	Err      error
}

type EmptyListfileError struct {
	Setting  PathSetting
	Listfile string
}

type EntryUnresolvableError struct {
	Setting PathSetting
	Entry   string
	Err     error
}

type NotCanonicalError struct {
	Setting  PathSetting
	Entry    string
	Resolved string
}

func (MissingListfileNameError) filterError() {}
func (ListfileUnreadableError) filterError()  {}
func (EmptyListfileError) filterError()       {}
func (EntryUnresolvableError) filterError()   {}
func (NotCanonicalError) filterError()        {}

func (e MissingListfileNameError) Error() string {
	return fmt.Sprintf(errMissingListfileName, e.Setting.IniName())
}

func (e ListfileUnreadableError) Error() string {
	return fmt.Sprintf(errListfileUnreadable, e.Setting.IniName(), e.Listfile, e.Err)
}

func (e ListfileUnreadableError) Unwrap() error {
	return e.Err
}

func (e EmptyListfileError) Error() string {
	return fmt.Sprintf(errEmptyListfile, e.Setting.IniName(), e.Listfile)
}

func (e EntryUnresolvableError) Error() string {
	return fmt.Sprintf(errEntryUnresolvable, e.Setting.IniName(), e.Entry, e.Err)
}

func (e EntryUnresolvableError) Unwrap() error {
	return e.Err
}

func (e NotCanonicalError) Error() string {
	return fmt.Sprintf(errNotCanonical, e.Setting.IniName(), e.Entry, e.Resolved)
}
