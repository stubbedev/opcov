package consumers

import (
	"strings"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	newWord     = "new"
	nsSeparator = `\`
)

type Reference interface {
	words() []string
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
	Held        heldRead
	State       receiverState
	Got         gotten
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
	Supplied supplied
	Prefix   string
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
	Dispatch  Dispatch
	Key       EntryKey
	Called    accessedBy
}

type PassedUse struct {
	Member    string
	Receivers Classes
	Calling   calling
	Origin    Classes
	Arguments []passed
	Open      bool
	Within    string
}

type AnyUse struct {
	Kind      target.Kind
	Receivers Classes
	Dispatch  Dispatch
}

func firstShortName(candidates []string) string {
	if len(candidates) == 0 {
		return ""
	}
	return strings.ToLower(index.ShortName(candidates[0]))
}

func (r FunctionUse) words() []string      { return []string{firstShortName(r.Candidates)} }
func (r ConstantUse) words() []string      { return []string{firstShortName(r.Candidates)} }
func (r MethodUse) words() []string        { return []string{strings.ToLower(r.Member)} }
func (r StaticUse) words() []string        { return []string{strings.ToLower(r.Member)} }
func (NewUse) words() []string             { return []string{newWord} }
func (r ClassConstantUse) words() []string { return []string{strings.ToLower(r.Member)} }
func (r PropertyUse) words() []string      { return []string{strings.ToLower(r.Member)} }
func (r PassedUse) words() []string        { return []string{strings.ToLower(r.Member)} }
func (AnyUse) words() []string             { return []string{""} }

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
	r.Supplied = r.Supplied.forCopy(user, parent)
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
	r.Origin = r.Origin.forCopy(user, parent)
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
