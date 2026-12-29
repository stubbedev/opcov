package builtins

import (
	"cmp"
	"iter"
	"slices"

	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"
)

type constant struct {
	name     string
	text     string
	integer  int64
	float    float64
	kind     consteval.Kind
	boolean  bool
	from, to token.Version
}

// Constant gives the value of a constant of PHP in a version.
func Constant(v token.Version, name string) (consteval.Value, bool) {
	for c := range constantsNamed(name) {
		if v >= c.from && v <= c.to {
			return c.value(), true
		}
	}
	return consteval.Value{}, false
}

// LaterConstant gives the value of a constant that PHP got only after v.
func LaterConstant(v token.Version, name string) (consteval.Value, bool) {
	for c := range constantsNamed(name) {
		if v < c.from {
			return c.value(), true
		}
	}
	return consteval.Value{}, false
}

func constantsNamed(name string) iter.Seq[constant] {
	return func(yield func(constant) bool) {
		i, _ := slices.BinarySearchFunc(constantTable[:], name, func(c constant, name string) int { return cmp.Compare(c.name, name) })
		for _, c := range constantTable[i:] {
			if c.name != name || !yield(c) {
				return
			}
		}
	}
}

func (c constant) value() consteval.Value {
	switch c.kind {
	case consteval.Int:
		return consteval.IntValue(c.integer)
	case consteval.Float:
		return consteval.FloatValue(c.float)
	case consteval.Bool:
		return consteval.BoolValue(c.boolean)
	}
	return consteval.StringValue(c.text)
}
