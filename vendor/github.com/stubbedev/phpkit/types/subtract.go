package types

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const pendingBits = 64

type Cases interface {
	Cases(dst *Arena, enum string) (Type, bool)
	Permitted(dst *Arena, sealed string) (Type, bool)
}

func (c *Checker) Subtract(dst *Arena, from, remove Type, cases Cases) Type {
	if from.IsNil() || remove.IsNil() {
		return dst.Import(from)
	}
	c.enter()
	defer c.leave()
	return dst.keepOrigin(c.subtract(dst, from, remove, cases), from)
}

func (c *Checker) subtract(dst *Arena, from, remove Type, cases Cases) Type {
	if from.a == dst && casesOfOneEnum(from, remove) {
		return dst.casesBesides(from, remove)
	}
	mark := len(dst.parts)
	defer dst.drop(mark)
	for at := range from.NumAtoms() {
		atom := from.Atom(at)
		t := c.subtractAtom(dst, atom, remove, cases)
		dst.parts = append(dst.parts, t)
	}
	if from.narrowsBenevolently() {
		return dst.Benevolent(dst.parts[mark:]...)
	}
	return dst.Union(dst.parts[mark:]...)
}

func (c *Checker) subtractAtom(dst *Arena, x, remove Type, cases Cases) Type {
	if c.contains(remove, x) {
		return dst.Never()
	}
	if parts, n := c.split(x); n > 0 {
		return c.subtractParts(dst, x, parts[:n], remove, cases)
	}
	if x.Kind() == KindIterable {
		parts := c.iterableParts(dst, x)
		if c.contains(remove, parts[0]) || c.contains(remove, parts[1]) {
			return c.subtractParts(dst, x, parts[:], remove, cases)
		}
		return dst.Import(x)
	}
	if x.Kind() == KindTemplate && !freeBound(x.Bound()) {
		return dst.withBound(x, c.subtract(dst, x.Bound(), remove, cases))
	}
	if all, ok := membersOf(dst, x, remove, cases); ok {
		return c.subtract(dst, all, remove, nil)
	}
	return c.minusAll(dst, dst.Import(x), remove)
}

func (c *Checker) subtractParts(dst *Arena, x Type, parts []Type, remove Type, cases Cases) Type {
	mark := len(dst.parts)
	defer dst.drop(mark)
	changed := false
	for _, part := range parts {
		t := c.subtractAtom(dst, part, remove, cases)
		changed = changed || t != dst.Import(part)
		dst.parts = append(dst.parts, t)
	}
	if !changed {
		return dst.Import(x)
	}
	if x.Kind() == KindArrayKey {
		return dst.Benevolent(dst.parts[mark:]...)
	}
	return dst.Union(dst.parts[mark:]...)
}

func (c *Checker) minusAll(dst *Arena, out, remove Type) Type {
	pending := ^uint64(0)
	for {
		changed := false
		for at := range remove.NumAtoms() {
			bit := pendingBit(at)
			if pending&bit == 0 {
				continue
			}
			if next := c.minus(dst, out, remove.Atom(at)); next != out {
				out, changed, pending = next, true, pending&^bit
			}
		}
		if !changed || out.Kind() == KindNever {
			return out
		}
	}
}

func pendingBit(at int) uint64 {
	if at >= pendingBits {
		return 0
	}
	return 1 << at
}

func membersOf(dst *Arena, x, remove Type, cases Cases) (Type, bool) {
	if cases == nil || x.Kind() != KindNamed || x.Len() > 0 {
		return Type{}, false
	}
	for at := range remove.NumAtoms() {
		switch r := remove.Atom(at); r.Kind() {
		case KindEnumCase:
			if strings.EqualFold(r.Class(), x.Class()) {
				return cases.Cases(dst, x.Class())
			}
		case KindNamed:
			if x.Late() != Exact || r.Late() != Exact {
				continue
			}
			if all, ok := cases.Permitted(dst, x.Class()); ok && names(all, r.Class()) {
				return all, true
			}
		}
	}
	return Type{}, false
}

// withBound gives a template whose values are known to hold a narrower bound.
func (a *Arena) withBound(template, bound Type) Type {
	switch {
	case bound.Kind() == KindNever:
		return bound
	case bound == a.Import(template.Bound()):
		return a.Import(template)
	}
	n := *a.Template(template.Name(), template.Owner(), bound).n()
	n.flags |= flagNarrowed
	return a.add(n)
}

func sameTemplate(y, x Type) bool {
	return y.Kind() == KindTemplate && x.Kind() == KindTemplate && y.Name() == x.Name() && y.Owner() == x.Owner()
}

func names(classes Type, class string) bool {
	for at := range classes.NumAtoms() {
		if strings.EqualFold(classes.Atom(at).Class(), class) {
			return true
		}
	}
	return false
}

func (c *Checker) minus(dst *Arena, from, r Type) Type {
	mark := len(dst.parts)
	defer dst.drop(mark)
	for at := range from.NumAtoms() {
		x := from.Atom(at)
		t := c.minusAtom(dst, x, r)
		dst.parts = append(dst.parts, t)
	}
	return dst.Union(dst.parts[mark:]...)
}

var (
	subtractable       = kinds(KindStringLit, KindIntLit, KindEnumCase, KindNamed, KindInt, KindString, KindFloat, KindFloatLit, KindBool, KindTrue, KindFalse, KindArray, KindList, KindShape, KindObject, KindResource, KindIterable, KindCallable, KindClassString, KindClassStringLit, KindScalar, KindNumeric, KindArrayKey)
	objectSubtractable = kinds(KindEnumCase, KindNamed)
)

func (c *Checker) minusAtom(dst *Arena, x, r Type) Type {
	if c.contains(r, x) {
		return dst.Never()
	}
	xk, rk := x.Kind(), r.Kind()
	switch {
	case xk == KindInt && intKinds.has(rk):
		return dst.rangeMinus(x.Range(), r.Range(), dst.rangeOrNever)
	case xk == KindFloat && floatKinds.has(rk):
		rx, ok := x.floatOrdinals()
		if !ok {
			return dst.Import(x)
		}
		rr, ok := r.floatOrdinals()
		if !ok {
			return dst.Import(x)
		}
		return dst.rangeMinus(rx, rr, dst.floatOrdinals)
	case xk == KindString && rk == KindStringLit:
		return dst.prefixedString(stringMinus(x.StringFlags(), r.Literal()), x.typedPrefix(), token.TextNone)
	case xk == KindString && rk == KindString:
		return c.stringComplement(dst, x, r)
	case xk == KindMixed && x.Mixed() == MixedAny && rk == KindNull:
		nonNull := dst.Mixed(MixedNonNull)
		if x.Explicit() {
			nonNull = dst.explicitMixed(MixedNonNull)
		}
		if x.Subtracted().IsNil() {
			return nonNull
		}
		return dst.mixedWithout(nonNull, dst.Import(x.Subtracted()))
	case xk == KindMixed && subtractable.has(rk) && c.inMixed(x.Mixed(), r):
		return dst.mixedWithout(x, dst.subtractedWith(x, r))
	case xk == KindObject && objectSubtractable.has(rk):
		return dst.objectWithout(dst.subtractedWith(x, r))
	case xk == KindShape && !x.NonEmpty() && IsEmptyShape(r):
		spec := dst.Import(x).Spec()
		spec.NonEmpty = true
		return dst.Shape(spec)
	case (xk == KindArray || xk == KindList) && !x.NonEmpty() && IsEmptyShape(r):
		return dst.nonEmptyArray(x)
	case (xk == KindArray || xk == KindList) && r.NonEmpty() && (rk == KindArray || rk == KindList) && c.contains(r, dst.nonEmptyArray(x)):
		return dst.Shape(ShapeSpec{})
	}
	return dst.Import(x)
}

func (a *Arena) subtractedWith(x, r Type) Type {
	removed := a.Import(r)
	if earlier := x.Subtracted(); !earlier.IsNil() {
		removed = a.Union(a.Import(earlier), removed)
	}
	return removed
}

func (c *Checker) stringComplement(dst *Arena, x, r Type) Type {
	var literals [2]string
	n := 0
	switch r.StringFlags() {
	case NonEmpty:
		n = 1
	case NonEmpty | NonFalsy:
		literals[1], n = falsyDigit, 2
	default:
		return dst.Import(x)
	}
	mark := len(dst.parts)
	defer dst.drop(mark)
	for _, literal := range literals[:n] {
		if lit := dst.StringLit(literal); c.contains(x, lit) {
			dst.parts = append(dst.parts, lit)
		}
	}
	if len(dst.parts) == mark {
		return dst.Never()
	}
	return dst.Union(dst.parts[mark:]...)
}

func IsSealedShape(t Type) bool { return t.Kind() == KindShape && !t.Unsealed() }

func IsEmptyShape(t Type) bool { return IsSealedShape(t) && t.Len() == 0 }

func stringMinus(f StringFlags, literal string) StringFlags {
	switch {
	case literal == token.TextNone:
		return f | NonEmpty
	case literal == falsyDigit && f&NonEmpty != 0:
		return f | NonFalsy
	}
	return f
}

func (a *Arena) rangeMinus(x, r Range, build func(Range) Type) Type {
	var below, above Type
	if r.HasMin && (!x.HasMin || x.Min < r.Min) {
		below = build(intersectRanges(x, Range{Max: r.Min - 1, HasMax: true}))
	}
	if r.HasMax && (!x.HasMax || x.Max > r.Max) {
		above = build(intersectRanges(x, Range{Min: r.Max + 1, HasMin: true}))
	}
	if below.IsNil() && above.IsNil() {
		return a.Never()
	}
	return a.Union(below, above)
}

func (c *Checker) iterableParts(dst *Arena, x Type) [2]Type {
	key, value := x.Key(), x.Value()
	traversable := dst.Named(token.TextTraversable, Exact)
	if !key.IsNil() || !value.IsNil() {
		traversable = dst.Named(token.TextTraversable, Exact, c.orMixed(key), c.orMixed(value))
	}
	return [2]Type{dst.Array(c.intersect(dst, c.orMixed(key), c.known.arrayKey), value, MaybeEmpty), traversable}
}

func (c *Checker) orMixed(t Type) Type {
	if t.IsNil() {
		return c.known.mixed
	}
	return t
}
