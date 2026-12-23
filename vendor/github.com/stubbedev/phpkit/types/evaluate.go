package types

import (
	"slices"

	"github.com/stubbedev/phpkit/token"
)

func (a *Arena) Generalize(t Type) Type { return a.Map(t, a.generalized) }

func (a *Arena) generalized(atom Type) (Type, bool) {
	switch atom.Kind() {
	case KindIntLit:
		return a.Int(), true
	case KindFloatLit:
		return a.Float(), true
	case KindStringLit:
		return a.String(0), true
	case KindTrue, KindFalse:
		return a.Bool(), true
	case KindShape:
		key, value := a.shapeParams(atom)
		s := size(atom.NonEmpty())
		if atom.IsList() {
			return a.List(a.Generalize(value), s), true
		}
		return a.Array(a.Generalize(key), a.Generalize(value), s), true
	}
	return Type{}, false
}

func (a *Arena) GeneralizeInferred(template, value Type) Type {
	bound := template.Bound()
	scalar := !bound.IsNil() && within(bound, scalarKinds)
	switch {
	case scalar && within(value, scalarKinds) && bound.Kind() == KindArrayKey:
		return a.GeneralizeLessSpecific(value)
	case !scalar && within(value, constantKinds):
		return a.GeneralizeTemplateArgument(value)
	}
	return value
}

func within(t Type, of kindSet) bool {
	for at := range t.NumAtoms() {
		if !t.Atom(at).is(of) {
			return false
		}
	}
	return true
}

func (a *Arena) GeneralizeTemplateArgument(t Type) Type {
	return a.Map(t, a.generalizedTemplateArgument)
}

func (a *Arena) generalizedTemplateArgument(atom Type) (Type, bool) {
	switch atom.Kind() {
	case KindInt:
		return a.Int(), true
	case KindClassStringLit:
		return a.String(0), true
	case KindShape:
		mark := len(a.parts)
		defer a.drop(mark)
		for item := range atom.Elems() {
			a.parts = append(a.parts, a.ShapeItem(item.Key(), a.GeneralizeTemplateArgument(item.Value()), item.Optional()))
		}
		spec := atom.SpecWith(a.parts[mark:])
		spec.UnorderedKeys = true
		if spec.Unsealed {
			spec.RestKey, spec.RestValue = a.GeneralizeTemplateArgument(spec.RestKey), a.GeneralizeTemplateArgument(spec.RestValue)
		}
		return a.Shape(spec), true
	}
	return a.generalized(atom)
}

func (a *Arena) GeneralizeLessSpecific(t Type) Type { return a.Map(t, a.generalizedLessSpecific) }

func (a *Arena) generalizedLessSpecific(atom Type) (Type, bool) {
	switch atom.Kind() {
	case KindInt:
		return a.Int(), true
	case KindString:
		return a.String(0), true
	}
	return a.generalized(atom)
}

func (a *Arena) GeneralizeSpecific(t Type) Type { return a.Map(t, a.generalizedSpecific) }

func (a *Arena) generalizedSpecific(atom Type) (Type, bool) {
	if atom.Kind() != KindStringLit {
		return a.generalized(atom)
	}
	if atom.Literal() == token.TextNone {
		return a.String(Literal), true
	}
	return a.String(literalFlags(atom.Literal()) &^ decimalFlags), true
}

func (a *Arena) Evaluate(t Type) Type { return a.Map(t, a.evaluated) }

func (a *Arena) evaluated(atom Type) (Type, bool) {
	if atom.Kind() != KindOperator {
		return Type{}, false
	}
	mark := len(a.parts)
	defer a.drop(mark)
	for arg := range atom.Elems() {
		t := a.Evaluate(arg)
		a.parts = append(a.parts, t)
	}
	args := a.parts[mark:]
	if t, ok := a.operate(atom.Operator(), args); ok {
		return t, true
	}
	return a.Operator(atom.Operator(), args...), true
}

func (a *Arena) operate(op Operator, args []Type) (Type, bool) {
	switch {
	case (op == KeyOf || op == ValueOf) && len(args) == 1:
		return a.project(op, args[0])
	case op == IntMask:
		return a.intMask(args)
	case op == IntMaskOf && len(args) == 1:
		return a.intMask(args)
	case op == OffsetOf && len(args) == offsetArgs:
		return a.offset(args[0], args[1])
	case op == New && len(args) == 1:
		return a.instantiated(args[0])
	case op.Binary() && len(args) == binaryArgs:
		return a.Binary(op, args[0], args[1])
	}
	return Type{}, false
}

const (
	offsetArgs = 2
	binaryArgs = 2
)

func (a *Arena) project(op Operator, of Type) (Type, bool) {
	mark := len(a.parts)
	defer a.drop(mark)
	for at := range of.NumAtoms() {
		atom := of.Atom(at)
		if !arrayKinds.has(atom.Kind()) {
			return Type{}, false
		}
		key, value := a.arrayParams(atom)
		if op == KeyOf {
			a.parts = append(a.parts, key)
		} else {
			a.parts = append(a.parts, value)
		}
	}
	return a.Union(a.parts[mark:]...), len(a.parts) > mark
}

func (a *Arena) intMask(args []Type) (Type, bool) {
	var masks [maxLiterals + 1]int64
	n, low, high := 1, int64(0), int64(0)
	for _, arg := range args {
		for at := range arg.NumAtoms() {
			bit := arg.Atom(at)
			if bit.Kind() != KindIntLit {
				return Type{}, false
			}
			v := bit.IntValue()
			if v < 0 {
				low = min(low, v)
			} else {
				high |= v
			}
			for i := range n {
				if m := masks[i] | v; n < len(masks) && !slices.Contains(masks[:n], m) {
					masks[n] = m
					n++
				}
			}
		}
	}
	if n == len(masks) || int64(n) == high-low+1 {
		return a.IntRange(Range{Min: low, HasMin: true, Max: high, HasMax: true}), true
	}
	mark := len(a.parts)
	defer a.drop(mark)
	for _, m := range masks[:n] {
		a.parts = append(a.parts, a.IntLit(m))
	}
	return a.Union(a.parts[mark:]...), true
}

func (a *Arena) offset(container, key Type) (Type, bool) {
	mark := len(a.parts)
	defer a.drop(mark)
	for at := range container.NumAtoms() {
		atom := container.Atom(at)
		for j := range key.NumAtoms() {
			k := key.Atom(j)
			t, ok := a.offsetAtom(atom, k)
			if !ok {
				return Type{}, false
			}
			a.parts = append(a.parts, t)
		}
	}
	return a.Union(a.parts[mark:]...), len(a.parts) > mark
}

func (a *Arena) offsetAtom(container, key Type) (Type, bool) {
	switch container.Kind() {
	case KindArray, KindList:
		return container.Value(), true
	case KindShape:
		k := a.CastKey(key)
		if k.Kind() != KindIntLit && k.Kind() != KindStringLit {
			return Type{}, false
		}
		if item, ok := findItem(container, k, 0); ok {
			return item.Value(), true
		}
		_, rest := a.restParams(container)
		return rest, !rest.IsNil()
	}
	return Type{}, false
}

func (a *Arena) instantiated(of Type) (Type, bool) {
	mark := len(a.parts)
	defer a.drop(mark)
	for at := range of.NumAtoms() {
		switch atom := of.Atom(at); atom.Kind() {
		case KindNamed:
			a.parts = append(a.parts, a.Import(atom))
		case KindClassStringLit:
			a.parts = append(a.parts, a.Named(atom.Class(), Exact))
		case KindClassString:
			if atom.Of().IsNil() {
				return Type{}, false
			}
			a.parts = append(a.parts, a.Import(atom.Of()))
		default:
			return Type{}, false
		}
	}
	return a.Union(a.parts[mark:]...), true
}
