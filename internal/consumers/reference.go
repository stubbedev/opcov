package consumers

import (
	"strings"

	"github.com/stubbedev/opcov/internal/target"
)

const (
	constructor = "__construct"
	destructor  = "__destruct"
	newWord     = "new"
	nsSeparator = `\`
)

type Reference interface {
	word() string
	forCopy(user, parent string) Reference
}

type argument struct {
	names   []string
	objects []string
}

type FunctionUse struct {
	Candidates []string
	Argument   argument
}

type ConstantUse struct{ Candidates []string }

type MethodUse struct {
	Member      string
	Receivers   Classes
	Query       Classes
	Dispatch    Dispatch
	ThroughThis bool
	Argument    argument
}

type StaticUse struct {
	Member    string
	Receivers Classes
	Dispatch  Dispatch
	Argument  argument
}

type NewUse struct {
	Classes  Classes
	Dispatch Dispatch
}

type ClassConstantUse struct {
	Member   string
	Classes  Classes
	Dispatch Dispatch
}

type EntryKey struct {
	Name    string
	Literal bool
}

type PropertyUse struct {
	Member    string
	Receivers Classes
	Fetched   Classes
	Dispatch  Dispatch
	Key       EntryKey
}

type PassedUse struct {
	Member    string
	Receivers Classes
	Calling   calling
	Arguments []passed
	Within    string
}

type AnyUse struct {
	Kind      target.Kind
	Receivers Classes
	Dispatch  Dispatch
}

func shortName(name string) string {
	if _, short, ok := strings.CutLast(name, nsSeparator); ok {
		return short
	}
	return name
}

func firstShortName(candidates []string) string {
	if len(candidates) == 0 {
		return ""
	}
	return strings.ToLower(shortName(candidates[0]))
}

func (r FunctionUse) word() string      { return firstShortName(r.Candidates) }
func (r ConstantUse) word() string      { return firstShortName(r.Candidates) }
func (r MethodUse) word() string        { return strings.ToLower(r.Member) }
func (r StaticUse) word() string        { return strings.ToLower(r.Member) }
func (NewUse) word() string             { return newWord }
func (r ClassConstantUse) word() string { return strings.ToLower(r.Member) }
func (r PropertyUse) word() string      { return strings.ToLower(r.Member) }
func (r PassedUse) word() string        { return strings.ToLower(r.Member) }
func (AnyUse) word() string             { return "" }

func (r FunctionUse) forCopy(string, string) Reference { return r }
func (r ConstantUse) forCopy(string, string) Reference { return r }

func (r MethodUse) forCopy(user, parent string) Reference {
	r.Receivers = r.Receivers.forCopy(user, parent)
	r.Query = r.Query.forCopy(user, parent)
	return r
}

func (r StaticUse) forCopy(user, parent string) Reference {
	r.Receivers = r.Receivers.forCopy(user, parent)
	return r
}

func (r NewUse) forCopy(user, parent string) Reference {
	r.Classes = r.Classes.forCopy(user, parent)
	return r
}

func (r ClassConstantUse) forCopy(user, parent string) Reference {
	r.Classes = r.Classes.forCopy(user, parent)
	return r
}

func (r PropertyUse) forCopy(user, parent string) Reference {
	r.Receivers = r.Receivers.forCopy(user, parent)
	return r
}

func (r PassedUse) forCopy(user, parent string) Reference {
	r.Receivers = r.Receivers.forCopy(user, parent)
	arguments := make([]passed, len(r.Arguments))
	for i, argument := range r.Arguments {
		arguments[i] = argument.forCopy(user, parent)
	}
	r.Arguments = arguments
	return r
}

func (r AnyUse) forCopy(user, parent string) Reference {
	r.Receivers = r.Receivers.forCopy(user, parent)
	return r
}
