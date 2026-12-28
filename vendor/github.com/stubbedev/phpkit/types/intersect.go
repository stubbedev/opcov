package types

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
)

var (
	overlapKinds = kinds(KindObject, KindObjectShape, KindNamed, KindCallable, KindIterable)
	listLike     = arrayKinds | kinds(KindIterable)
	classNames   = kinds(KindStringLit, KindClassStringLit)
	deferred     = unresolved | kinds(KindRecursive)
)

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

func (c *Checker) intersect(dst *Arena, x, y Type) Type {
	switch {
	case x.IsNil():
		return dst.Import(y)
	case y.IsNil(), x.NumAtoms() > 1 && Equal(x, y):
		return dst.Import(x)
	case x.a == dst && casesOfOneEnum(x, y):
		return dst.sharedCases(x, y)
	}
	if !c.remembers() {
		return c.intersectUnions(dst, x, y)
	}
	r := typePair{x: x, y: y, dst: dst, mode: c.mode()}
	if met, ok := c.related.met[r]; ok {
		return met
	}
	met := c.intersectUnions(dst, x, y)
	if c.related.met == nil {
		c.related.met = map[typePair]Type{}
	}
	c.related.met[r] = met
	return met
}

func (c *Checker) intersectUnions(dst *Arena, x, y Type) Type {
	mark := len(dst.parts)
	defer dst.drop(mark)
	for i := range x.NumAtoms() {
		for j := range y.NumAtoms() {
			t := c.intersectAtoms(dst, x.Atom(i), y.Atom(j))
			dst.parts = append(dst.parts, t)
		}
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
		return c.falsyOf(dst, x)
	case falsyMixed(x) && y.Kind() == KindMixed && !falsyMixed(y):
		return c.falsyOf(dst, y)
	case c.rawOf(x, y):
		return dst.Import(y)
	case c.rawOf(y, x):
		return dst.Import(x)
	case c.contains(y, x):
		return dst.Import(x)
	case c.contains(x, y):
		return dst.Import(y)
	}
	if parts, n := c.split(x); n > 0 {
		return c.intersectParts(dst, parts[:n], y)
	}
	if parts, n := c.split(y); n > 0 {
		return c.intersectParts(dst, parts[:n], x)
	}
	if x.Kind() == KindIterable && y.Kind() != KindIterable {
		parts := c.iterableParts(dst, x)
		return c.intersectParts(dst, parts[:], y)
	}
	if y.Kind() == KindIterable && x.Kind() != KindIterable {
		parts := c.iterableParts(dst, y)
		return c.intersectParts(dst, parts[:], x)
	}
	if c.boundExcludes(dst, x, y) || c.boundExcludes(dst, y, x) || c.memberExcludes(dst, x, y) || c.memberExcludes(dst, y, x) {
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

func (c *Checker) boundExcludes(dst *Arena, template, other Type) bool {
	bound := template.Bound()
	return !bound.IsNil() && !deferred.has(other.Kind()) && c.intersect(dst, bound, other).Kind() == KindNever
}

func (c *Checker) memberExcludes(dst *Arena, intersection, other Type) bool {
	if intersection.Kind() != KindIntersection || deferred.has(other.Kind()) {
		return false
	}
	for member := range intersection.Elems() {
		if c.intersect(dst, member, other).Kind() == KindNever {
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
		return dst.Callable(CallableSpec{Form: max(x.Form(), y.Form()), Pure: x.Pure() || y.Pure(), Static: x.Static() || y.Static()}), true
	case xk == KindCallable && yk == KindCallable && !y.HasSignature():
		return dst.refineCallable(x, CallableSpec{Form: y.Form(), Pure: y.Pure(), Static: y.Static()}), true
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
		if !c.contains(dst.ClassString(x.Filter(), c.anyLate(dst, x.Of())), y) {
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
	with.Pure = with.Pure || signature.Pure()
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

func (c *Checker) falsyOf(dst *Arena, y Type) Type {
	mark := len(dst.parts)
	defer dst.drop(mark)
	for at := range c.known.falsy.NumAtoms() {
		falsy := c.known.falsy.Atom(at)
		if c.contains(y, falsy) {
			dst.parts = append(dst.parts, dst.Import(falsy))
		}
	}
	if len(dst.parts) == mark {
		return dst.Never()
	}
	return dst.Union(dst.parts[mark:]...)
}

func (c *Checker) anyLate(dst *Arena, of Type) Type {
	return dst.Map(of, func(atom Type) (Type, bool) {
		if atom.Kind() != KindNamed || atom.Late() == Exact {
			return Type{}, false
		}
		return dst.Named(atom.Class(), Exact), true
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

func (a *Arena) rangeOrNever(r Range) Type {
	if r.HasMin && r.HasMax && r.Min > r.Max {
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

func (c *Checker) intersectNamed(dst *Arena, x, y Type) (Type, bool) {
	if !strings.EqualFold(x.Class(), y.Class()) || x.Len() != y.Len() || x.Late() != y.Late() {
		return Type{}, false
	}
	mark := len(dst.parts)
	defer dst.drop(mark)
	for i := range x.Len() {
		arg := c.intersect(dst, x.At(i), y.At(i))
		if arg.Kind() == KindNever {
			return arg, true
		}
		dst.parts = append(dst.parts, arg)
	}
	return dst.named(x.Class(), x.Late(), (x.n().flags|y.n().flags)&flagInstance, dst.parts[mark:]), true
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
		return overlapKinds.has(yk) || arrayKinds.has(yk) && x.Form() != Closure
	case yk == KindCallable:
		return overlapKinds.has(xk) || arrayKinds.has(xk) && y.Form() != Closure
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
	key, value := c.intersect(dst, kx, ky), c.intersect(dst, vx, vy)
	nonEmpty := x.NonEmpty() || y.NonEmpty()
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
	case xk == KindArray || yk == KindArray:
		return dst.Array(key, value, s)
	}
	return dst.Iterable(key, value)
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
		if !c.contains(key, item.Key()) || v.Kind() == KindNever {
			if !item.Optional() {
				return dst.Never()
			}
			continue
		}
		t := dst.ShapeItem(item.Key(), v, item.Optional())
		dst.parts = append(dst.parts, t)
	}
	spec := ShapeSpec{Items: dst.parts[mark:], List: shape.IsList() || container.Kind() == KindList, Unsealed: shape.Unsealed(), NonEmpty: shape.NonEmpty() || container.NonEmpty(), UnorderedKeys: !shape.KeyOrderKnown()}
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
	if x.KeyOrderKnown() && y.KeyOrderKnown() && !sharesKeyOrder(x, y) {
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

func (c *Checker) intersectItems(dst *Arena, from, other Type, shared bool) bool {
	for at := range from.Len() {
		item := from.At(at)
		match, found := findItem(other, item.Key(), at)
		if found && !shared {
			continue
		}
		value, optional := item.Value(), item.Optional()
		switch {
		case found:
			value, optional = c.intersect(dst, value, match.Value()), optional && match.Optional()
		case other.Unsealed():
			restKey, restValue := c.restParams(other)
			if !c.contains(restKey, item.Key()) {
				value = dst.Never()
				break
			}
			value = c.intersect(dst, value, restValue)
		default:
			value = dst.Never()
		}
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
