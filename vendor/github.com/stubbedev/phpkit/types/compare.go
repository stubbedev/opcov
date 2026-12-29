package types

import (
	"cmp"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

var interned = kinds(KindIntLit, KindStringLit, KindClassStringLit)

// Equal tells whether two types, of any arenas, are built the same.
func Equal(x, y Type) bool {
	if idsTell(x, y) {
		return x.id == y.id
	}
	return Compare(x, y) == 0
}

// idsTell tells whether two types are equal only when they have the same ID, as those
// of one arena are unless they hold something that Compare leaves out or finds equal
// to something else.
func idsTell(x, y Type) bool {
	return x.a == y.a && (x.id == y.id || (x.n().flags|y.n().flags)&alikeFlags == 0)
}

// Compare orders types, of any arenas, the same way in each run.
func Compare(x, y Type) int {
	if x.a == y.a && x.id == y.id {
		return 0
	}
	nx, ny := x.n(), y.n()
	if c := cmp.Compare(nx.kind, ny.kind); c != 0 {
		return c
	}
	if c := compareValues(x, y); c != 0 {
		return c
	}
	if c := cmp.Compare(nx.aux, ny.aux); c != 0 {
		return c
	}
	if c := cmp.Compare(nx.flags&^derivedFlags, ny.flags&^derivedFlags); c != 0 {
		return c
	}
	f := layouts[nx.kind]
	if f.has(textAB) {
		if c := strings.Compare(x.text(), y.text()); c != 0 {
			return c
		}
	}
	if f.has(textCD) {
		if c := strings.Compare(x.second(), y.second()); c != 0 {
			return c
		}
	}
	for _, field := range [...]struct {
		has  fields
		x, y uint32
	}{{typeA, nx.a, ny.a}, {typeB, nx.b, ny.b}, {typeE, nx.e, ny.e}} {
		if !f.has(field.has) {
			continue
		}
		if c := Compare(x.child(field.x), y.child(field.y)); c != 0 {
			return c
		}
	}
	if !f.has(listCD) {
		return 0
	}
	xs, ys := x.ids(), y.ids()
	for i := range min(len(xs), len(ys)) {
		if c := Compare(Type{x.a, xs[i]}, Type{y.a, ys[i]}); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(xs), len(ys))
}

func compareValues(x, y Type) int {
	switch x.Kind() {
	case KindIntLit:
		return cmp.Compare(x.IntValue(), y.IntValue())
	case KindInt, KindFloat:
		rx, ry := x.bounds(), y.bounds()
		if c := compareBound(rx.HasMin, rx.Min, ry.HasMin, ry.Min, -1); c != 0 {
			return c
		}
		return compareBound(rx.HasMax, rx.Max, ry.HasMax, ry.Max, 1)
	case KindFloatLit:
		return cmp.Compare(x.FloatValue(), y.FloatValue())
	case KindString:
		return cmp.Compare(x.StringFlags(), y.StringFlags())
	case KindRecursion:
		return cmp.Compare(x.Level(), y.Level())
	}
	return 0
}

func compareBound(hasX bool, x int64, hasY bool, y int64, open int) int {
	switch {
	case hasX && hasY:
		return cmp.Compare(x, y)
	case hasX == hasY:
		return 0
	case hasX:
		return -open
	}
	return open
}

// Truth is yes, no or not known.
type Truth uint8

const (
	MaybeTruthy Truth = iota
	AlwaysTruthy
	AlwaysFalsy
)

// Truthiness tells whether every, no or some value of the type is true in a condition.
func Truthiness(t Type) Truth {
	result, first := MaybeTruthy, true
	for at := range t.NumAtoms() {
		atom := t.Atom(at)
		if atom.Kind() == KindNever {
			continue
		}
		truth := atomTruth(atom)
		if first {
			result, first = truth, false
			continue
		}
		if truth != result {
			return MaybeTruthy
		}
	}
	return result
}

var (
	alwaysTruthy = kinds(KindTrue, KindClassString, KindClassStringLit, KindResource, KindObject, KindObjectShape, KindEnumCase, KindCallable)
	alwaysFalsy  = kinds(KindNull, KindVoid, KindFalse)
)

func atomTruth(t Type) Truth {
	k := t.Kind()
	switch {
	case alwaysTruthy.has(k):
		return AlwaysTruthy
	case alwaysFalsy.has(k):
		return AlwaysFalsy
	}
	switch k {
	case KindNamed:
		if !maybeFalsyObject(t.Class()) {
			return AlwaysTruthy
		}
	case KindMixed:
		return [...]Truth{MixedAny: MaybeTruthy, MixedNonNull: MaybeTruthy, MixedTruthy: AlwaysTruthy, MixedFalsy: AlwaysFalsy}[t.Mixed()]
	case KindScalar:
		if t.Truthy() {
			return AlwaysTruthy
		}
	case KindIntLit, KindInt:
		return rangeTruth(t.Range())
	case KindFloatLit:
		return truthOf(t.FloatValue() != 0)
	case KindFloat:
		if r, ok := t.floatOrdinals(); ok {
			return rangeTruth(r)
		}
	case KindRecursive:
		return Truthiness(t.Body())
	case KindStringLit:
		v := t.Literal()
		return truthOf(v != token.TextNone && v != falsyDigit)
	case KindString:
		if t.StringFlags()&NonFalsy != 0 {
			return AlwaysTruthy
		}
	case KindArray, KindList, KindShape:
		if t.NonEmpty() {
			return AlwaysTruthy
		}
		if k == KindShape && t.Len() == 0 && !t.Unsealed() {
			return AlwaysFalsy
		}
	case KindIntersection:
		for at := range t.Len() {
			part := t.At(at)
			if truth := atomTruth(part); truth != MaybeTruthy {
				return truth
			}
		}
	}
	return MaybeTruthy
}

var falsyObjects = [...]string{token.TextSimpleXMLElement, token.TextSimpleXMLIterator, token.TextGMP, token.TextBcNumber}

func maybeFalsyObject(class string) bool {
	for _, falsy := range falsyObjects {
		if token.EqualFoldASCII(class, falsy) {
			return true
		}
	}
	return false
}

func truthOf(truthy bool) Truth {
	if truthy {
		return AlwaysTruthy
	}
	return AlwaysFalsy
}

func rangeTruth(r Range) Truth {
	switch {
	case r.HasMin && r.HasMax && r.Min == 0 && r.Max == 0:
		return AlwaysFalsy
	case r.HasMin && r.Min > 0, r.HasMax && r.Max < 0:
		return AlwaysTruthy
	}
	return MaybeTruthy
}
