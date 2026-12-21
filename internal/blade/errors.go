package blade

import (
	"errors"
	"fmt"
)

var (
	ErrTooLarge     = errors.New("the template is larger than 4 GiB")
	ErrBacktracking = errors.New("a Blade pattern exceeded its backtracking budget on this template")
	ErrEncoding     = errors.New("the compiled template is not valid UTF-8")
)

type LexerError struct{ Offset int }

func (e *LexerError) Error() string {
	return fmt.Sprintf("the PHP in the template does not lex at byte %d", e.Offset)
}

type MalformedError struct {
	Directive string
	Location  Location
}

func (e *MalformedError) Error() string {
	return fmt.Sprintf("malformed @%s statement at line %d", e.Directive, e.Location.Line)
}

type MissingAliasError struct {
	Alias     string
	Component string
}

func (e *MissingAliasError) Error() string {
	return fmt.Sprintf("unable to locate class or view [%s] for component [%s]", e.Alias, e.Component)
}

type MissingComponentError struct{ Component string }

func (e *MissingComponentError) Error() string {
	return fmt.Sprintf("unable to locate a class or view for component [%s]", e.Component)
}

type ComponentError struct {
	Err      error
	Location Location
}

func (e *ComponentError) Error() string {
	return fmt.Sprintf("%s at line %d", e.Err, e.Location.Line)
}

func (e *ComponentError) Unwrap() error { return e.Err }

type DynamicLivewireComponentError struct{ Location Location }

func (e *DynamicLivewireComponentError) Error() string {
	return fmt.Sprintf("dynamic Livewire component at line %d is missing its component attribute", e.Location.Line)
}

type UnsupportedError struct {
	Directive string
	Location  Location
}

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("@%s at line %d calls an internal BladeCompiler method that fails at compile time", e.Directive, e.Location.Line)
}

type InvalidDirectiveError struct{ Name string }

func (e *InvalidDirectiveError) Error() string {
	return fmt.Sprintf("the directive name [%s] is not valid: directive names must only contain alphanumeric characters and underscores", e.Name)
}

type InvalidViewNameError struct{ Name string }

func (e *InvalidViewNameError) Error() string {
	return fmt.Sprintf("view [%s] has an invalid name", e.Name)
}

type UnknownHintError struct{ Hint string }

func (e *UnknownHintError) Error() string {
	return fmt.Sprintf("no hint path defined for [%s]", e.Hint)
}

type ViewNotFoundError struct{ Name string }

func (e *ViewNotFoundError) Error() string {
	return fmt.Sprintf("view [%s] not found", e.Name)
}
