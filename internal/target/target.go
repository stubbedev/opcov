package target

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/stubbedev/opcov/internal/strictjson"
)

type Kind uint8

const (
	Method Kind = iota
	Constant
	Property
	Function
	GlobalConstant
	View
	kindCount
)

const (
	kindSeparator    = " "
	memberSeparator  = "::"
	namespaceMark    = `\`
	pathSeparator    = "/"
	requestName      = "Request"
	targetsField     = "targets"
	withinField      = "within"
	expectTargetText = "a target"
	expectPathText   = "a path"
	errTarget        = "invalid target %q: expected `<kind> <Class>::<member>` for method, constant and property, or `<kind> <name>` for function and global-constant"
)

var kindNames = [kindCount]string{
	Method:         "method",
	Constant:       "constant",
	Property:       "property",
	Function:       "function",
	GlobalConstant: "global-constant",
	View:           "view",
}

func (k Kind) String() string { return kindNames[k] }

func parseKind(name string) (Kind, bool) {
	for k, n := range kindNames {
		if n == name {
			return Kind(k), true
		}
	}
	return 0, false
}

func (k Kind) Global() bool { return k == Function || k == GlobalConstant || k == View }

func (k Kind) Callable() bool { return k == Method || k == Function || k == View }

func (k Kind) MemberKey(member string) string {
	switch k {
	case Method, Function, GlobalConstant:
		return strings.ToLower(member)
	default:
		return member
	}
}

type Unknown uint8

const (
	UnknownReceiver Unknown = iota
	UnknownName
	unknownCount
)

var unknownNames = [unknownCount]string{UnknownReceiver: "receiver", UnknownName: "name"}

var unknownDescriptions = [unknownCount]string{
	UnknownReceiver: "the receiver's type is unknown",
	UnknownName:     "the member's name is not in the source",
}

func (u Unknown) String() string { return unknownNames[u] }

func (u Unknown) Describe() string { return unknownDescriptions[u] }

type Resolution uint8

const (
	Typed Resolution = iota
	Dispatched
	ByName
	UnresolvedReceiver
	UnresolvedName
	resolutionCount
)

var resolutionNames = [resolutionCount]string{
	Typed:              "typed",
	Dispatched:         "dispatched",
	ByName:             "by_name",
	UnresolvedReceiver: "unresolved_receiver",
	UnresolvedName:     "unresolved_name",
}

func (r Resolution) String() string { return resolutionNames[r] }

func Unresolved(u Unknown) Resolution { return UnresolvedReceiver + Resolution(u) }

func (r Resolution) Unknown() (Unknown, bool) {
	if r < UnresolvedReceiver {
		return 0, false
	}
	return Unknown(r - UnresolvedReceiver), true
}

func (r Resolution) ByName() bool { return r == ByName }

const unresolvedField = "unresolved"

func (r Resolution) MarshalJSON() ([]byte, error) {
	if unknown, ok := r.Unknown(); ok {
		return json.Marshal(map[string]string{unresolvedField: unknown.String()})
	}
	return json.Marshal(r.String())
}

func (r Resolution) Max(other Resolution) Resolution { return max(r, other) }

type Target struct {
	Kind   Kind
	Class  string
	Member string
}

type Error struct{ Text string }

func (e *Error) Error() string { return fmt.Sprintf(errTarget, e.Text) }

func Parse(text string) (Target, error) {
	invalid := &Error{Text: text}
	kindText, name, ok := strings.Cut(text, kindSeparator)
	if !ok {
		return Target{}, invalid
	}
	kind, ok := parseKind(kindText)
	if !ok {
		return Target{}, invalid
	}
	name = strings.TrimLeft(name, namespaceMark)
	if kind.Global() {
		if name == "" || (kind != View && strings.Contains(name, memberSeparator)) {
			return Target{}, invalid
		}
		return Target{Kind: kind, Member: name}, nil
	}
	class, member, ok := strings.Cut(name, memberSeparator)
	if !ok || class == "" || member == "" {
		return Target{}, invalid
	}
	return Target{Kind: kind, Class: class, Member: member}, nil
}

func (t Target) String() string {
	if t.Kind.Global() {
		return t.Kind.String() + kindSeparator + t.Member
	}
	return t.Kind.String() + kindSeparator + t.Class + memberSeparator + t.Member
}

func (t Target) Key() string { return t.Kind.MemberKey(t.Member) }

func (t Target) Compare(other Target) int {
	return cmp.Or(cmp.Compare(t.Kind, other.Kind), cmp.Compare(t.Class, other.Class), cmp.Compare(t.Member, other.Member))
}

type Request struct {
	Targets []Target
	Within  []string
}

func DecodeRequest(data []byte) (Request, error) {
	var request Request
	spec := strictjson.Struct{
		Name:        requestName,
		Fields:      []strictjson.Field{{Name: targetsField}, {Name: withinField, Optional: true}},
		DenyUnknown: true,
	}
	err := strictjson.Decode(data, func(d *strictjson.Decoder) error {
		return d.Struct(spec, func(index int) error {
			if spec.Fields[index].Name == withinField {
				return d.Array(expectPathText, func() error {
					path, err := d.String()
					request.Within = append(request.Within, path)
					return err
				})
			}
			return d.Array(expectTargetText, func() error {
				text, err := d.String()
				if err != nil {
					return err
				}
				parsed, err := Parse(text)
				request.Targets = append(request.Targets, parsed)
				return err
			})
		})
	})
	return request, err
}

func (r Request) Searches(path string) bool {
	if len(r.Within) == 0 {
		return true
	}
	for _, root := range r.Within {
		root = strings.TrimRight(root, pathSeparator)
		if path == root || strings.HasPrefix(path, root+pathSeparator) {
			return true
		}
	}
	return false
}
