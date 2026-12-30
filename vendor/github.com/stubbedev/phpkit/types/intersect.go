package types

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

var (
	overlapKinds = kinds(KindObject, KindObjectShape, KindNamed, KindCallable, KindIterable)
	listLike     = arrayKinds | kinds(KindIterable)
	classNames   = kinds(KindStringLit, KindClassStringLit)
	deferred     = unresolved | kinds(KindRecursive)
)

// Intersect gives the type of the values that are both of x and of y, built in dst.
func (c *Checker) Intersect(dst *Arena, x, y Type) Type {
	c.enter()
	defer c.leave()
	t := dst.keepOrigin(dst.keepOrigin(c.intersect(dst, x, y), x), y)
	if x.IsUnion() || y.IsUnion() && x.Kind() == KindIterable {
		return t
	}
	t = dst.keepElementOrigin(t, x)
	for atom := range y.Atoms() {
		t = dst.keepElementOrigin(t, atom)
	}
	return t
}

// Disjoint tells whether no value is of both types, as Intersect giving never
// does, but builds no type for it and stops at the first two atoms that meet.
func (c *Checker) Disjoint(x, y Type) bool {
	c.enter()
	defer c.leave()
	return c.disjoint(x, y)
}

func (c *Checker) disjoint(x, y Type) bool {
	switch {
	case x.IsNil(), y.IsNil():
		return c.intersect(c.scratch, x, y).Kind() == KindNever
	case !x.IsUnion() && !y.IsUnion():
		return !c.meet(x, y)
	case x.a == y.a && casesOfOneEnum(x, y):
		return x.a.sharedCases(x, y).Kind() == KindNever
	case x.NumAtoms() == 1 && x.Kind() != KindNever && holdsAtom(y, x):
		return false
	case x.NumAtoms()*y.NumAtoms() > manyAtoms:
		if x.NumAtoms() > y.NumAtoms() {
			x, y = y, x
		}
		return c.manyDisjoint(x, y)
	}
	for atom := range x.Atoms() {
		if !c.outside(atom, y) {
			return false
		}
	}
	return true
}

// takeLineages takes the buffer for lineages, which comparing some atoms asks
// for once more.
func (c *Checker) takeLineages() *lineages {
	classes := c.classes
	c.classes = nil
	if classes == nil {
		return newLineages()
	}
	return classes
}

func (c *Checker) leaveLineages(classes *lineages) {
	classes.reset()
	c.classes = classes
}

func (c *Checker) outside(atom, t Type) bool {
	n := t.NumAtoms()
	for at := t.sharing(0, n, atom); at < n; at = t.sharing(at+1, n, atom) {
		if c.meet(atom, t.Atom(at)) {
			return false
		}
	}
	return true
}

func (c *Checker) meet(x, y Type) bool {
	switch xk, yk := x.Kind(), y.Kind(); {
	case intKinds.has(xk) && intKinds.has(yk):
		return !intersectRanges(x.Range(), y.Range()).empty()
	case xk == KindEnumCase && yk == KindEnumCase:
		return sameCase(x, y)
	case literalKeys.has(xk) && literalKeys.has(yk):
		return Equal(x, y)
	case xk == KindShape && yk == KindShape:
		return c.shapesMeet(x, y)
	case xk == KindNamed && yk == KindNamed && c.unrelated(x, y):
		return false
	}
	return c.intersectAtoms(c.scratch, x, y).Kind() != KindNever
}

// shapesMeet tells whether Intersect gives a shape for two. One that needs an item
// of no value is still shared with a shape that contains it.
func (c *Checker) shapesMeet(x, y Type) bool {
	return c.allItemsMeet(x, y) || (needsNever(x) || needsNever(y)) && (c.contains(y, x) || c.contains(x, y))
}

func needsNever(shape Type) bool {
	for item := range shape.Elems() {
		if !item.Optional() && item.Value().Kind() == KindNever {
			return true
		}
	}
	return false
}

func (c *Checker) allItemsMeet(x, y Type) bool {
	if !inSameKeyOrder(x, y) {
		return false
	}
	some, met := c.itemsMeet(x, y)
	if !met {
		return false
	}
	some, met = c.othersMeet(y, x, some)
	return met && (some || !x.NonEmpty() && !y.NonEmpty() || x.Unsealed() && y.Unsealed())
}

// itemsMeet tells whether no item keeps the shapes apart, and whether an array of
// both may hold any of the items. Once it may, an item that need not be there is passed: it
// keeps them apart only where the other shape needs it, which othersMeet looks at.
func (c *Checker) itemsMeet(from, other Type) (some, met bool) {
	others := keyLookup{shape: other}
	defer others.release()
	for at := range from.Len() {
		item := from.At(at)
		if some && item.Optional() {
			continue
		}
		match, _ := others.item(item.Key(), at)
		if value, optional := c.facing(item, match, other); !c.disjoint(item.Value(), value) {
			some = true
		} else if !optional {
			return some, false
		}
	}
	return some, true
}

// othersMeet does the same for the items of the other shape that itemsMeet did not look at.
func (c *Checker) othersMeet(from, other Type, some bool) (_, met bool) {
	others := keyLookup{shape: other}
	defer others.release()
	for at := range from.Len() {
		item := from.At(at)
		if some && item.Optional() {
			continue
		}
		match, found := others.item(item.Key(), at)
		if found && (item.Optional() || !match.Optional()) {
			continue
		}
		if value, optional := c.facing(item, match, other); !c.disjoint(value, item.Value()) {
			some = true
		} else if !optional {
			return some, false
		}
	}
	return some, true
}

// facing gives what another shape holds at the key of an item, and whether arrays
// of both shapes may lack it.
func (c *Checker) facing(item, match, other Type) (value Type, optional bool) {
	if !match.IsNil() {
		return match.Value(), item.Optional() && match.Optional()
	}
	if other.Unsealed() {
		if key, rest := c.restParams(other); !c.disjoint(key, item.Key()) {
			return rest, item.Optional()
		}
	}
	return c.scratch.Never(), item.Optional()
}

// manyDisjoint compares a class with those classes of the other type it may
// extend or be extended by, and other atoms with all.
func (c *Checker) manyDisjoint(x, y Type) bool {
	if shareAtom(x, y) {
		return false
	}
	if c.outsideHeld(x, y) {
		return true
	}
	classes := c.takeLineages()
	defer c.leaveLineages(classes)
	related := false
	for atom := range x.Atoms() {
		if onlyRelated(c.h, atom) {
			classes.trace(c.h, atom)
			classes.hold()
			related = true
		} else if !c.outside(atom, y) {
			return false
		}
	}
	if !related {
		return true
	}
	for atom := range y.Atoms() {
		if onlyRelated(c.h, atom) {
			if classes.trace(c.h, atom); !classes.meets() {
				continue
			}
		}
		if !c.outside(atom, x) {
			return false
		}
	}
	return true
}

// outsideHeld tells whether x surely has nothing in common with y, the union that its arena
// joined last and holds the classes of by the same hierarchy.
func (c *Checker) outsideHeld(x, y Type) bool {
	held := y.a.lineages
	if held == nil || held.of != y.id || y.a.hierarchy != c.h {
		return false
	}
	for atom := range x.Atoms() {
		if !onlyRelated(c.h, atom) {
			if !c.outside(atom, y) {
				return false
			}
		} else if held.trace(c.h, atom); held.meets() {
			return false
		}
	}
	for at := 0; at < y.NumAtoms(); at++ {
		if y.Atom(at).Kind() == KindNamed {
			at = y.pastKind(at, KindNamed) - 1
		} else if !c.outside(y.Atom(at), x) {
			return false
		}
	}
	for _, id := range held.shared {
		if !c.outside(y.a.Type(id), x) {
			return false
		}
	}
	return held.of == y.id
}

// shareAtom tells whether two unions have an atom in common, which both keep in the order of
// Compare.
func shareAtom(x, y Type) bool {
	if x.NumAtoms() == 1 {
		return x.Kind() != KindNever && holdsAtom(y, x)
	}
	for i, k := 0, 0; i < x.NumAtoms() && k < y.NumAtoms(); {
		switch order := Compare(x.Atom(i), y.Atom(k)); {
		case order < 0:
			i++
		case order > 0:
			k++
		case x.Atom(i).Kind() != KindNever:
			return true
		default:
			i++
		}
	}
	return false
}

// onlyRelated tells whether t is a class that shares objects with another such
// class only when one extends the other.
func onlyRelated(h Hierarchy, t Type) bool {
	if t.Kind() != KindNamed {
		return false
	}
	of := h.Filter(t.Class())
	return of != InterfaceOnly && of != AnyClass
}

// unrelated tells whether two objects are of classes that no object can have both of.
func (c *Checker) unrelated(x, y Type) bool {
	return !strings.EqualFold(x.Class(), y.Class()) && onlyRelated(c.h, x) && onlyRelated(c.h, y) &&
		!c.h.Extends(x.Class(), y.Class()) && !c.h.Extends(y.Class(), x.Class())
}

func (c *Checker) intersect(dst *Arena, x, y Type) Type {
	switch {
	case x.IsNil():
		return dst.Import(y)
	case y.IsNil(), x.NumAtoms() > 1 && Equal(x, y):
		return dst.Import(x)
	case x.a == dst && hasCase(x, y):
		return y
	case x.a == dst && casesOfOneEnum(x, y):
		return dst.sharedCases(x, y)
	}
	if !c.remembers(x, y) {
		return c.intersectUnions(dst, x, y)
	}
	r := typePair{x: x, y: y, dst: dst, exact: dst.exact, mode: c.mode()}
	if met, ok := c.related.met[r]; ok {
		return met
	}
	met := c.intersectUnions(dst, x, y)
	keepRelated(&c.related.met, r, met)
	return met
}

func (c *Checker) intersectUnions(dst *Arena, x, y Type) Type {
	if shared, ok := dst.sharedInts(x, y); ok {
		return shared
	}
	mark := len(dst.parts)
	defer dst.drop(mark)
	if x.NumAtoms() > searchedAtoms && onlyOf(y, searchedKinds) {
		n := x.NumAtoms()
		for atom := range y.Atoms() {
			for at := x.sharing(0, n, atom); at < n; at = x.sharing(at+1, n, atom) {
				t := c.intersectAtoms(dst, x.Atom(at), atom)
				dst.parts = append(dst.parts, t)
			}
		}
	} else {
		n := y.NumAtoms()
		for atom := range x.Atoms() {
			for at := y.sharing(0, n, atom); at < n; at = y.sharing(at+1, n, atom) {
				t := c.intersectAtoms(dst, atom, y.Atom(at))
				dst.parts = append(dst.parts, t)
			}
		}
	}
	if len(dst.parts) == mark {
		return dst.Never()
	}
	if x.narrowsBenevolently() || y.narrowsBenevolently() {
		return dst.Benevolent(dst.parts[mark:]...)
	}
	return dst.Union(dst.parts[mark:]...)
}

func (c *Checker) intersectAtoms(dst *Arena, x, y Type) Type {
	t := c.intersectKinds(dst, x, y)
	if (x.n().flags|y.n().flags)&flagPrefixed == 0 {
		return t
	}
	return dst.Prefixed(dst.Prefixed(t, x.typedPrefix()), y.typedPrefix())
}

func (c *Checker) intersectKinds(dst *Arena, x, y Type) Type {
	switch {
	case x.Kind() == KindClassString && y.Kind() == KindClassString:
		return c.intersectClassStrings(dst, x, y)
	case falsyMixed(y) && x.Kind() == KindMixed && !falsyMixed(x):
		return c.falsyOfMixed(dst, x)
	case falsyMixed(x) && y.Kind() == KindMixed && !falsyMixed(y):
		return c.falsyOfMixed(dst, y)
	case c.rawOf(x, y):
		return dst.Import(y)
	case c.rawOf(y, x):
		return dst.Import(x)
	case !boundOf(x, y) && c.contains(y, x):
		return dst.Import(x)
	case !boundOf(y, x) && c.contains(x, y):
		return dst.Import(y)
	}
	if parts, n := c.split(x); n > 0 {
		return c.intersectParts(dst, parts[:n], y)
	}
	if parts, n := c.split(y); n > 0 {
		return c.intersectParts(dst, parts[:n], x)
	}
	if x.Kind() == KindIterable && y.Kind() != KindIterable {
		parts := c.splitIterable(dst, x, c.provenKey(dst, x))
		return c.intersectParts(dst, parts[:], y)
	}
	if y.Kind() == KindIterable && x.Kind() != KindIterable {
		parts := c.splitIterable(dst, y, c.provenKey(dst, y))
		return c.intersectParts(dst, parts[:], x)
	}
	if c.boundExcludes(x, y) || c.boundExcludes(y, x) || c.memberExcludes(x, y) || c.memberExcludes(y, x) {
		return dst.Never()
	}
	if narrowsBound(x, y) {
		return dst.withBound(x, c.intersect(dst, x.Bound(), y))
	}
	if narrowsBound(y, x) {
		return dst.withBound(y, c.intersect(dst, y.Bound(), x))
	}
	if deferred.has(x.Kind()) || deferred.has(y.Kind()) {
		return dst.Intersection(x, y)
	}
	if t, ok := c.refine(dst, x, y); ok {
		return t
	}
	if t, ok := c.refine(dst, y, x); ok {
		return t
	}
	if c.overlaps(x, y) {
		return dst.Intersection(x, y)
	}
	return dst.Never()
}

// boundOf tells whether an unknown value meets a known type, which tells more of it than what
// it lacks.
func boundOf(unknown, known Type) bool {
	return unknown.Kind() == KindMixed && known.Kind() != KindMixed
}

func narrowsBound(template, by Type) bool {
	if template.Kind() != KindTemplate || freeBound(template.Bound()) {
		return false
	}
	return by.Kind() == KindMixed || unionBound(template.Bound()) && !deferred.has(by.Kind())
}

func falsyMixed(t Type) bool {
	return t.Kind() == KindMixed && t.Mixed() == MixedFalsy && t.Subtracted().IsNil()
}

func (c *Checker) rawOf(raw, generic Type) bool {
	return raw.Kind() == KindNamed && generic.Kind() == KindNamed && raw.Len() == 0 && generic.Len() > 0 && c.contains(raw, generic)
}

func (c *Checker) boundExcludes(template, other Type) bool {
	bound := template.Bound()
	return !bound.IsNil() && !deferred.has(other.Kind()) && c.disjoint(bound, other)
}

func (c *Checker) memberExcludes(intersection, other Type) bool {
	if intersection.Kind() != KindIntersection || deferred.has(other.Kind()) {
		return false
	}
	for member := range intersection.Elems() {
		if c.disjoint(member, other) {
			return true
		}
	}
	return false
}

func (c *Checker) intersectParts(dst *Arena, parts []Type, y Type) Type {
	mark := len(dst.parts)
	defer dst.drop(mark)
	for _, part := range parts {
		t := c.intersectAtoms(dst, part, y)
		dst.parts = append(dst.parts, t)
	}
	return dst.Union(dst.parts[mark:]...)
}

func (c *Checker) refine(dst *Arena, x, y Type) (Type, bool) {
	xk, yk := x.Kind(), y.Kind()
	switch {
	case xk == KindMixed && !x.Subtracted().IsNil():
		inner, ok := c.refineMixed(dst, x.Mixed(), y)
		if !ok {
			inner = dst.Import(y)
		}
		return c.subtract(dst, inner, x.Subtracted(), nil), true
	case xk == KindMixed:
		return c.refineMixed(dst, x.Mixed(), y)
	case xk == KindObject && !x.Subtracted().IsNil():
		return c.subtract(dst, c.intersect(dst, dst.Object(), y), x.Subtracted(), nil), true
	case xk == KindInt && intKinds.has(yk):
		return dst.rangeOrNever(intersectRanges(x.Range(), y.Range())), true
	case xk == KindFloat && floatKinds.has(yk):
		return dst.intersectFloats(x, y), true
	case xk == KindString && yk == KindString:
		return dst.flaggedString(x.StringFlags() | y.StringFlags()), true
	case xk == KindString && yk == KindStringLit && x.StringFlags()&CallableString != 0:
		if !hasFlags(y.Literal(), x.StringFlags()&^CallableString) || c.h.NamesCallable(y.Literal()) == AlwaysFalsy {
			return dst.Never(), true
		}
		return dst.Import(y), true
	case xk == KindCallable && yk == KindCallable && !x.HasSignature() && !y.HasSignature():
		return dst.Callable(CallableSpec{Form: max(x.Form(), y.Form()), Purity: max(x.Purity(), y.Purity()), Static: x.Static() || y.Static()}), true
	case xk == KindCallable && yk == KindCallable && !y.HasSignature():
		return dst.refineCallable(x, CallableSpec{Form: y.Form(), Purity: y.Purity(), Static: y.Static()}), true
	case xk == KindCallable && yk == KindString:
		if x.Form() == Closure {
			return dst.Never(), true
		}
		return dst.flaggedString(y.StringFlags() | CallableString), true
	case xk == KindCallable && yk == KindStringLit:
		if x.Form() == Closure || isNumericString(y) || c.h.NamesCallable(y.Literal()) == AlwaysFalsy {
			return dst.Never(), true
		}
		return dst.Import(y), true
	case xk == KindCallable && yk == KindNamed && strings.EqualFold(y.Class(), token.TextClosure):
		if !x.HasSignature() {
			return dst.Import(y), true
		}
		return dst.refineCallable(x, CallableSpec{Form: Closure}), true
	case xk == KindClassString && classNames.has(yk):
		if c.namesIn(dst.ClassString(x.Filter(), dst.nameable(x.Of())), y) == AlwaysFalsy {
			return dst.Never(), true
		}
		return dst.Import(y), true
	case xk == KindClassString && yk == KindString:
		if y.StringFlags()&(Numeric|DecimalInt) != 0 {
			return dst.Never(), true
		}
		return dst.Import(x), true
	case xk == KindNamed && yk == KindNamed:
		return c.intersectNamed(dst, x, y)
	case listLike.has(xk) && listLike.has(yk):
		return c.intersectArrays(dst, x, y), true
	}
	return Type{}, false
}

func (a *Arena) refineCallable(signature Type, with CallableSpec) Type {
	with.Form = max(with.Form, signature.Form())
	with.Purity = max(with.Purity, signature.Purity())
	with.Static = with.Static || signature.Static()
	return a.rebuildSignature(a.Import(signature), with, sameParam, sameParam)
}

func (c *Checker) refineMixed(dst *Arena, k MixedKind, y Type) (Type, bool) {
	switch k {
	case MixedTruthy:
		return c.subtract(dst, y, c.known.falsy, nil), true
	case MixedFalsy:
		return c.falsyOf(dst, y), true
	case MixedNonNull:
		return c.subtract(dst, y, c.known.null, nil), true
	}
	return Type{}, false
}

// falsyOfMixed leaves a value that is an object rather than a scalar as it is, since an
// object of some builtin classes is falsy.
func (c *Checker) falsyOfMixed(dst *Arena, m Type) Type {
	if lacked := m.Subtracted(); m.Mixed() != MixedTruthy && !lacked.IsNil() && c.contains(lacked, c.known.scalar) && !c.disjoint(m, c.known.object) {
		return dst.Import(m)
	}
	return c.falsyOf(dst, m)
}

func (c *Checker) falsyOf(dst *Arena, y Type) Type {
	mark := len(dst.parts)
	defer dst.drop(mark)
	for at := range c.known.falsy.NumAtoms() {
		falsy := c.known.falsy.Atom(at)
		if c.contains(y, falsy) {
			dst.parts = append(dst.parts, dst.Import(falsy))
		}
	}
	for atom := range y.Atoms() {
		if atom.Kind() == KindNamed && c.maybeFalsy(atom.Class()) {
			dst.parts = append(dst.parts, dst.Import(atom))
		}
	}
	if len(dst.parts) == mark {
		return dst.Never()
	}
	return dst.Union(dst.parts[mark:]...)
}

func (c *Checker) maybeFalsy(class string) bool {
	return maybeFalsyObject(class) || c.h.Extends(class, token.TextSimpleXMLElement)
}

func (c *Checker) MaybeFalsyObject(class string) bool {
	return c.maybeFalsy(class) || slices.ContainsFunc(falsyObjects[:], func(falsy string) bool { return c.h.Extends(falsy, class) })
}

// nameable gives the objects whose classes a class-string may name: any that a template can stand
// for, and those of the class that static is declared in.
func (a *Arena) nameable(of Type) Type {
	return a.Map(of, func(atom Type) (Type, bool) {
		if atom.Kind() == KindTemplate {
			if freeBound(atom.Bound()) {
				return a.Object(), true
			}
			return a.Import(atom.Bound()), true
		}
		if atom.Kind() != KindNamed || atom.Late() == Exact {
			return Type{}, false
		}
		return a.Named(atom.Class(), Exact), true
	})
}

func intersectRanges(x, y Range) Range {
	r := x
	if y.HasMin && (!r.HasMin || y.Min > r.Min) {
		r.Min, r.HasMin = y.Min, true
	}
	if y.HasMax && (!r.HasMax || y.Max < r.Max) {
		r.Max, r.HasMax = y.Max, true
	}
	return r
}

func (r Range) empty() bool { return r.HasMin && r.HasMax && r.Min > r.Max }

func (a *Arena) rangeOrNever(r Range) Type {
	if r.empty() {
		return a.Never()
	}
	return a.IntRange(r)
}

func (c *Checker) intersectClassStrings(dst *Arena, x, y Type) Type {
	filter := x.Filter()
	switch {
	case filter == AnyClass:
		filter = y.Filter()
	case y.Filter() != AnyClass && y.Filter() != filter:
		return dst.Never()
	}
	of := c.intersect(dst, constrainingOf(x), constrainingOf(y))
	if of.Kind() == KindNever {
		return of
	}
	return dst.ClassString(filter, of)
}

func constrainingOf(classString Type) Type {
	if of := classString.Of(); !isMixed(of) {
		return of
	}
	return Type{}
}

// intersectNamed gives what two types of one class share. An object of exactly that
// class may also be what static or $this stands for, which is often written without the
// arguments of the class.
func (c *Checker) intersectNamed(dst *Arena, x, y Type) (Type, bool) {
	late := x.Late() != y.Late()
	if !strings.EqualFold(x.Class(), y.Class()) || late && !x.Instance() && !y.Instance() {
		return Type{}, false
	}
	if x.Len() < y.Len() {
		x, y = y, x
	}
	if x.Len() != y.Len() && (!late || y.Len() > 0) {
		return Type{}, false
	}
	mark := len(dst.parts)
	defer dst.drop(mark)
	mayGiveNone := c.traverses(x)
	for i := range x.Len() {
		arg := x.At(i)
		if i < y.Len() {
			arg = c.intersect(dst, arg, y.At(i))
		}
		if arg.Kind() == KindNever && !mayGiveNone {
			return dst.Never(), true
		}
		dst.parts = append(dst.parts, dst.Import(arg))
	}
	return dst.named(x.Class(), max(x.Late(), y.Late()), (x.n().flags|y.n().flags)&flagInstance, dst.parts[mark:]), true
}

// traverses tells whether an object gives items one by one, which is of any type of items when it
// gives none.
func (c *Checker) traverses(t Type) bool {
	return strings.EqualFold(t.Class(), token.TextTraversable) || c.h.Extends(t.Class(), token.TextTraversable)
}

func (c *Checker) mayBeCallableArray(callable, array Type) bool {
	if callable.Form() == Closure || !arrayKinds.has(array.Kind()) {
		return false
	}
	if array.Kind() == KindShape {
		return c.intersect(c.scratch, c.known.callableArray, array).Kind() != KindNever
	}
	_, value := c.arrayParams(array)
	return c.intersect(c.scratch, c.known.str, value).Kind() != KindNever
}

func (c *Checker) overlaps(x, y Type) bool {
	xk, yk := x.Kind(), y.Kind()
	switch {
	case isClosure(x) && yk == KindNamed || isClosure(y) && xk == KindNamed:
		return false
	case xk == KindNamed && yk == KindNamed:
		return c.mayShare(x, y)
	case xk == KindNamed:
		return !c.final(x) && overlapKinds.has(yk)
	case yk == KindNamed:
		return !c.final(y) && overlapKinds.has(xk)
	case xk == KindCallable:
		return overlapKinds.has(yk) || c.mayBeCallableArray(x, y)
	case yk == KindCallable:
		return overlapKinds.has(xk) || c.mayBeCallableArray(y, x)
	}
	return overlapKinds.has(xk) && overlapKinds.has(yk)
}

func (c *Checker) descends(x, ancestor Type) bool {
	return !ancestor.Instance() && !strings.EqualFold(x.Class(), ancestor.Class()) && c.h.Extends(x.Class(), ancestor.Class())
}

func isClosure(t Type) bool { return t.Kind() == KindCallable && t.Form() == Closure }

func (c *Checker) mayShare(x, y Type) bool {
	if c.descends(x, y) || c.descends(y, x) {
		return true
	}
	fx, fy := c.h.Filter(x.Class()), c.h.Filter(y.Class())
	switch {
	case fx == InterfaceOnly && fy == InterfaceOnly:
		return true
	case fx == InterfaceOnly:
		return !c.final(y)
	case fy == InterfaceOnly:
		return !c.final(x)
	}
	return fx == AnyClass || fy == AnyClass
}

func (c *Checker) final(t Type) bool { return t.Instance() || c.h.Final(t.Class()) }

func (c *Checker) intersectArrays(dst *Arena, x, y Type) Type {
	xk, yk := x.Kind(), y.Kind()
	switch {
	case xk == KindShape && yk == KindShape:
		return c.intersectShapes(dst, x, y)
	case xk == KindShape:
		return c.shapeWithin(dst, x, y)
	case yk == KindShape:
		return c.shapeWithin(dst, y, x)
	}
	kx, vx := c.iterableParams(x)
	ky, vy := c.iterableParams(y)
	key, value := c.intersectKeys(dst, kx, ky), c.intersect(dst, vx, vy)
	nonEmpty := x.NonEmpty() || y.NonEmpty()
	if xk == KindIterable && yk == KindIterable {
		return dst.Iterable(key, value)
	}
	if key.Kind() == KindNever || value.Kind() == KindNever {
		if nonEmpty {
			return dst.Never()
		}
		return dst.Shape(ShapeSpec{})
	}
	s := size(nonEmpty)
	switch {
	case xk == KindList || yk == KindList:
		return dst.List(value, s)
	}
	return dst.Array(key, value, s)
}

func (c *Checker) intersectKeys(dst *Arena, x, y Type) Type {
	switch {
	case isFreeTemplate(x) && y.Kind() == KindArrayKey:
		return dst.Import(x)
	case isFreeTemplate(y) && x.Kind() == KindArrayKey:
		return dst.Import(y)
	}
	return c.intersect(dst, x, y)
}

func (c *Checker) iterableParams(x Type) (Type, Type) {
	if x.Kind() == KindIterable {
		return x.Key(), x.Value()
	}
	return c.arrayParams(x)
}

func (c *Checker) shapeWithin(dst *Arena, shape, container Type) Type {
	key, value := c.iterableParams(container)
	if container.Kind() == KindList && !shape.IsList() {
		key = c.known.listKey
	}
	mark := len(dst.parts)
	defer dst.drop(mark)
	for item := range shape.Elems() {
		v := c.intersect(dst, item.Value(), value)
		if c.disjoint(key, item.Key()) || v.Kind() == KindNever {
			if !item.Optional() {
				return dst.Never()
			}
			continue
		}
		t := dst.ShapeItem(item.Key(), v, item.Optional())
		dst.parts = append(dst.parts, t)
	}
	spec := ShapeSpec{Items: dst.parts[mark:], List: shape.IsList() || container.Kind() == KindList, Unsealed: shape.Unsealed(), NonEmpty: shape.NonEmpty() || container.NonEmpty(), UnorderedKeys: !shape.KeyOrderKnown(), NextKey: shape.NextKey()}
	if spec.Unsealed && !restless(shape) {
		restKey, restValue := c.restParams(shape)
		spec.RestValue = c.intersect(dst, restValue, value)
		if !spec.List {
			spec.RestKey = c.intersect(dst, restKey, key)
		}
	}
	return dst.Shape(spec)
}

func (c *Checker) intersectShapes(dst *Arena, x, y Type) Type {
	if !inSameKeyOrder(x, y) {
		return dst.Never()
	}
	mark := len(dst.parts)
	defer dst.drop(mark)
	if !c.intersectItems(dst, x, y, true) || !c.intersectItems(dst, y, x, false) {
		return dst.Never()
	}
	items := dst.parts[mark:]
	spec := ShapeSpec{Items: items, List: x.IsList() || y.IsList(), Unsealed: x.Unsealed() && y.Unsealed(), NonEmpty: x.NonEmpty() || y.NonEmpty()}
	switch {
	case x.KeyOrderKnown() && listsKeys(x, items):
	case y.KeyOrderKnown() && listsKeys(y, items):
		inKeyOrder(items, shapeKeys(y))
	default:
		spec.UnorderedKeys = true
	}
	if spec.Unsealed && !restless(x) && !restless(y) {
		kx, vx := c.restParams(x)
		ky, vy := c.restParams(y)
		spec.RestValue = c.intersect(dst, vx, vy)
		if !spec.List {
			spec.RestKey = c.intersect(dst, kx, ky)
		}
	}
	return dst.Shape(spec)
}

func inSameKeyOrder(x, y Type) bool {
	return !x.KeyOrderKnown() || !y.KeyOrderKnown() || sharesKeyOrder(x, y)
}

func (c *Checker) intersectItems(dst *Arena, from, other Type, shared bool) bool {
	others := keyLookup{shape: other}
	defer others.release()
	for at := range from.Len() {
		item := from.At(at)
		match, found := others.item(item.Key(), at)
		if found && !shared {
			continue
		}
		value, optional := c.facing(item, match, other)
		value = c.intersect(dst, item.Value(), value)
		if value.Kind() == KindNever {
			if !optional {
				return false
			}
			continue
		}
		t := dst.ShapeItem(item.Key(), value, optional)
		dst.parts = append(dst.parts, t)
	}
	return true
}

func (a *Arena) intersectFloats(x, y Type) Type {
	rx, ok := x.floatOrdinals()
	if !ok {
		return a.Never()
	}
	ry, ok := y.floatOrdinals()
	if !ok {
		return a.Never()
	}
	return a.floatOrdinals(intersectRanges(rx, ry))
}

func (a *Arena) flaggedString(f StringFlags) Type {
	if f&(Numeric|CallableString) == Numeric|CallableString || f&decimalFlags == decimalFlags {
		return a.Never()
	}
	return a.String(f)
}
