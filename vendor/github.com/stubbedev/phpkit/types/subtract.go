package types

import (
	"math"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const pendingBits = 64

// Cases gives the cases of an enum and the classes that a sealed one permits.
type Cases interface {
	Cases(dst *Arena, enum string) (Type, bool)
	Permitted(dst *Arena, sealed string) (Type, bool)
}

// Subtract gives what is left of a type without the values of remove, built in dst. The cases
// of enums come from cases.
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
	if left, ok := dst.intsBesides(from, remove); ok {
		return left
	}
	mark := len(dst.parts)
	defer dst.drop(mark)
	if min(from.NumAtoms(), remove.NumAtoms()) > searchedAtoms {
		c.subtractMany(dst, from, remove, cases)
	} else {
		for atom := range from.Atoms() {
			dst.parts = append(dst.parts, c.subtractAtom(dst, atom, remove, cases))
		}
	}
	if from.narrowsBenevolently() {
		return dst.Benevolent(dst.parts[mark:]...)
	}
	return dst.Union(dst.parts[mark:]...)
}

// subtractMany adds what is left of each atom to the parts. From a class are
// taken only those classes it may extend or be extended by, and other atoms.
func (c *Checker) subtractMany(dst *Arena, from, remove Type, cases Cases) {
	classes := c.takeLineages()
	defer c.leaveLineages(classes)
	mark := len(dst.parts)
	for atom := range remove.Atoms() {
		if classesOnly(atom) {
			classes.trace(c.h, atom)
			classes.hold()
		} else {
			dst.parts = append(dst.parts, dst.Import(atom))
		}
	}
	others := dst.Union(dst.parts[mark:]...)
	dst.parts = dst.parts[:mark]
	for atom := range from.Atoms() {
		taken := remove
		if classesOnly(atom) && !permitting(dst, atom, cases) {
			if classes.trace(c.h, atom); !classes.meets() {
				taken = others
			}
		}
		left := dst.Import(atom)
		if !taken.IsNil() {
			left = c.subtractAtom(dst, atom, taken, cases)
		}
		dst.parts = append(dst.parts, left)
	}
}

// permitting tells whether a class names those that may extend it.
func permitting(dst *Arena, class Type, cases Cases) bool {
	if cases == nil || class.Kind() != KindNamed {
		return false
	}
	_, ok := cases.Permitted(dst, class.Class())
	return ok
}

func (c *Checker) subtractAtom(dst *Arena, x, remove Type, cases Cases) Type {
	if c.contains(remove, x) {
		return dst.Never()
	}
	if equalOnly.has(x.Kind()) {
		return dst.Import(x)
	}
	if parts, n := c.split(x); n > 0 {
		return c.subtractParts(dst, x, parts[:n], remove, cases)
	}
	if x.Kind() == KindIterable {
		parts := c.IterableParts(dst, x)
		if c.contains(remove, parts[0]) || c.contains(remove, parts[1]) {
			return c.subtractParts(dst, x, parts[:], remove, cases)
		}
		return dst.Import(x)
	}
	if dst.joins && x.Kind() == KindCallable && x.Form() != Closure && !x.HasSignature() {
		parts := dst.callableParts()
		return c.subtractParts(dst, x, parts[:], remove, cases)
	}
	if x.Kind() == KindTemplate && !freeBound(x.Bound()) {
		return dst.withBound(x, c.subtract(dst, x.Bound(), remove, cases))
	}
	if all, ok := membersOf(dst, x, remove, cases); ok {
		return c.subtract(dst, all, remove, nil)
	}
	return c.minusAll(dst, dst.Import(x), remove)
}

func (a *Arena) callableParts() [3]Type {
	return [...]Type{a.String(CallableString), a.callableArray(), a.callableObject()}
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
	if subtractingKinds.has(out.Kind()) {
		if out, remove = c.lackingAll(dst, out, remove); remove.IsNil() {
			return out
		}
	}
	pending := ^uint64(0)
	for {
		changed := false
		for at := range remove.NumAtoms() {
			if at < pendingBits && pending&(1<<at) == 0 {
				continue
			}
			if next := c.minus(dst, out, remove.Atom(at)); next != out {
				out, changed, pending = next, true, pending&^(1<<at)
			}
		}
		if !changed || out.Kind() == KindNever {
			return out
		}
	}
}

// lackingAll takes out of mixed or of any object at once what they can lack,
// and gives what is left to take out, if anything.
func (c *Checker) lackingAll(dst *Arena, x, remove Type) (Type, Type) {
	mark := len(dst.parts)
	defer dst.drop(mark)
	for r := range remove.Atoms() {
		if c.mayLack(x, r) {
			dst.parts = append(dst.parts, r)
		}
	}
	lacked := dst.parts[mark:]
	if len(lacked) < 2 {
		return x, remove
	}
	out := c.lacking(dst, x, dst.UnionExactly(lacked...))
	others := len(dst.parts)
	for r := range remove.Atoms() {
		if !c.mayLack(x, r) {
			dst.parts = append(dst.parts, r)
		}
	}
	return out, dst.UnionExactly(dst.parts[others:]...)
}

func (c *Checker) mayLack(x, r Type) bool {
	if x.Kind() == KindObject {
		return objectSubtractable.has(r.Kind())
	}
	if x.Kind() != KindMixed || !subtractable.has(r.Kind()) {
		return false
	}
	return c.inMixed(x.Mixed(), r) || x.Mixed() == MixedTruthy && atomTruth(r) == MaybeTruthy
}

func (c *Checker) lacking(dst *Arena, x, r Type) Type {
	if x.Kind() == KindObject {
		return dst.objectWithout(dst.subtractedWith(x, r))
	}
	subtracted := dst.subtractedWith(x, r)
	if c.exhausted(dst.Never(), subtracted, x.Mixed()) {
		return dst.Never()
	}
	return dst.knowing(dst.mixedWithout(x, subtracted), c.subtract(dst, x.KnownParts(), r, nil))
}

// exhausted tells whether each kind of value that mixed holds is in one of two types.
func (c *Checker) exhausted(container, subtracted Type, k MixedKind) bool {
	for _, kind := range [...]Kind{KindObject, KindResource} {
		if !holdsKind(subtracted, kind) && !holdsKind(container, kind) && !holdsKind(container, KindMixed) {
			return false
		}
	}
	outer := c.accepting
	c.accepting = false
	defer func() { c.accepting = outer }()
	for _, kind := range [...]Type{c.known.object, c.known.anyArray, c.known.scalar, c.known.resource, c.known.closedResource} {
		if !c.contains(subtracted, kind) && !c.contains(container, kind) {
			return false
		}
	}
	return k == MixedNonNull || k == MixedTruthy || c.contains(container, c.known.null) || c.contains(subtracted, c.known.null)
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
	case c.mayLack(x, r):
		return c.lacking(dst, x, r)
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
	return a.exactly(func() Type { return a.Union(x.Subtracted(), r) })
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

// IsSealedShape tells of a shape that has no items but those it lists.
func IsSealedShape(t Type) bool { return t.Kind() == KindShape && !t.Unsealed() }

// IsEmptyShape tells of the type of [].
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
	if r.HasMin && r.Min > math.MinInt64 && (!x.HasMin || x.Min < r.Min) {
		below = build(intersectRanges(x, Range{Max: r.Min - 1, HasMax: true}))
	}
	if r.HasMax && r.Max < math.MaxInt64 && (!x.HasMax || x.Max > r.Max) {
		above = build(intersectRanges(x, Range{Min: r.Max + 1, HasMin: true}))
	}
	if below.IsNil() && above.IsNil() {
		return a.Never()
	}
	return a.Union(below, above)
}

func (c *Checker) IterableParts(dst *Arena, x Type) [2]Type {
	return c.splitIterable(dst, x, c.assumedKey(dst, x))
}

func (c *Checker) assumedKey(dst *Arena, iterable Type) Type {
	return c.intersect(dst, c.orMixed(iterable.Key()), c.known.arrayKey)
}

func (c *Checker) provenKey(dst *Arena, iterable Type) Type {
	if key := iterable.Key(); isFreeTemplate(key) {
		return key
	}
	return c.assumedKey(dst, iterable)
}

func (c *Checker) splitIterable(dst *Arena, x, arrayKey Type) [2]Type {
	key, value := x.Key(), x.Value()
	traversable := dst.Named(token.TextTraversable, Exact)
	if !key.IsNil() || !value.IsNil() {
		traversable = dst.Named(token.TextTraversable, Exact, c.orMixed(key), c.orMixed(value))
	}
	return [2]Type{dst.Array(arrayKey, value, MaybeEmpty), traversable}
}

func (c *Checker) orMixed(t Type) Type {
	if t.IsNil() {
		return c.known.mixed
	}
	return t
}
