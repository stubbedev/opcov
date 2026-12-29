package types

import (
	"iter"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

type valueKinds uint16

const (
	valueNull valueKinds = 1 << iota
	valueFalse
	valueTrue
	valueInt
	valueFloat
	valueString
	valueArray
	valueObject
	valueResource
	valueBool     = valueFalse | valueTrue
	valueKey      = valueInt | valueString
	valueNumeric  = valueInt | valueFloat | valueString
	valueCallable = valueString | valueArray | valueObject
	valueAny      = valueNull | valueBool | valueNumeric | valueArray | valueObject | valueResource
)

var kindValues = [numKinds]valueKinds{
	KindNever:          0,
	KindVoid:           valueNull,
	KindNull:           valueNull,
	KindBool:           valueBool,
	KindTrue:           valueTrue,
	KindFalse:          valueFalse,
	KindInt:            valueInt,
	KindIntLit:         valueInt,
	KindFloat:          valueFloat,
	KindFloatLit:       valueFloat,
	KindString:         valueString,
	KindStringLit:      valueString,
	KindClassString:    valueString,
	KindClassStringLit: valueString,
	KindScalar:         valueBool | valueNumeric,
	KindNumeric:        valueNumeric,
	KindArrayKey:       valueKey,
	KindResource:       valueResource,
	KindObject:         valueObject,
	KindObjectShape:    valueObject,
	KindNamed:          valueObject,
	KindEnumCase:       valueObject,
	KindArray:          valueArray,
	KindList:           valueArray,
	KindShape:          valueArray,
	KindIterable:       valueArray | valueObject,
}

var classifiedKinds = classified()

func classified() kindSet {
	s := kinds(KindNever)
	for k, v := range kindValues {
		if v != 0 {
			s |= 1 << k
		}
	}
	return s
}

func valuesOf(t Type) valueKinds {
	if t.IsNil() {
		return valueAny
	}
	var held valueKinds
	for atom := range t.Atoms() {
		held |= atomValues(atom)
	}
	return held
}

func atomValues(atom Type) valueKinds {
	switch kind := atom.Kind(); {
	case classifiedKinds.has(kind):
		return kindValues[kind]
	case kind == KindTemplate:
		return valuesOf(atom.Bound())
	case kind == KindCallable && atom.Form() == Closure:
		return valueObject
	case kind == KindCallable:
		return valueCallable
	case kind == KindIntersection:
		held := valueAny
		for part := range atom.Elems() {
			held &= valuesOf(part)
		}
		return held
	}
	return valueAny
}

func (t Type) HoldsNonObjects() bool {
	for atom := range t.Atoms() {
		if values := atomValues(atom); values != 0 && values&valueObject == 0 || atom.Kind() == KindTemplate && atom.Bound().HoldsNonObjects() {
			return true
		}
	}
	return false
}

func disjoint(x, y valueKinds) bool { return x&y == 0 && x != 0 && y != 0 }

func arrayValues(array Type) (keys, values valueKinds) {
	switch array.Kind() {
	case KindList:
		return valueInt, valuesOf(array.Value())
	case KindArray:
		return keyValues(array.Key()), valuesOf(array.Value())
	}
	for item := range array.Elems() {
		keys |= valuesOf(item.Key())
		values |= valuesOf(item.Value())
	}
	if array.Unsealed() {
		keys |= keyValues(array.Key())
		values |= valuesOf(array.Value())
	}
	return keys, values
}

func keyValues(key Type) valueKinds {
	if key.IsNil() {
		return valueKey
	}
	return valuesOf(key)
}

func toldApart(x, y Type) bool {
	xKeys, xValues := arrayValues(x)
	yKeys, yValues := arrayValues(y)
	if disjoint(xKeys, yKeys) || disjoint(xValues, yValues) {
		return true
	}
	if xValues != valueArray || yValues != valueArray {
		return false
	}
	for inner := range valueArrays(x) {
		for other := range valueArrays(y) {
			if !toldApart(inner, other) {
				return false
			}
		}
	}
	return true
}

func valueArrays(array Type) iter.Seq[Type] {
	return func(yield func(Type) bool) {
		arraysIn := func(value Type) bool {
			for atom := range value.Atoms() {
				if arrayKinds.has(atom.Kind()) && !yield(atom) {
					return false
				}
			}
			return true
		}
		if array.Kind() == KindShape {
			for item := range array.Elems() {
				if !arraysIn(item.Value()) {
					return
				}
			}
		}
		if value := array.Value(); !value.IsNil() {
			arraysIn(value)
		}
	}
}

// KeepArraysApart tells Union to keep array{a: 1} and array{b: 2} as two instead of joining
// them.
func (a *Arena) KeepArraysApart(keep bool) { a.apart = keep }

func (a *Arena) KeepSignatures(keep bool) { a.signed = keep }

func (a *Arena) losesSignature(x, y ID) bool {
	signed, other := a.Type(x), a.Type(y)
	if signed.Kind() != KindCallable || !signed.HasSignature() {
		signed, other = other, signed
	}
	return signed.Kind() == KindCallable && signed.HasSignature() && takesAnySignature(other)
}

func takesAnySignature(t Type) bool {
	return t.Kind() == KindCallable && !t.HasSignature() || t.Kind() == KindNamed && strings.EqualFold(t.Class(), token.TextClosure)
}

func (a *Arena) separated(atoms []ID) bool {
	general, arrays := false, 0
	for _, id := range atoms {
		k := a.nodes[id].kind
		general = general || generalArrays.has(k)
		if arrayKinds.has(k) {
			arrays++
		}
	}
	return general && arrays > 1
}

func (a *Arena) rejoined(union node, atoms []ID) Type {
	mark := len(a.parts)
	defer a.drop(mark)
	for _, id := range atoms {
		a.parts = append(a.parts, a.Type(id))
	}
	if union.flags&flagBenevolent != 0 {
		return a.Benevolent(a.parts[mark:]...)
	}
	return a.Union(a.parts[mark:]...)
}
