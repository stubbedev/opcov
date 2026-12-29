package types

import (
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	conditionSubject = iota
	conditionTarget
	conditionThen
	conditionElse
	conditionParts
)

type Size uint8

const (
	MaybeEmpty Size = iota
	NonEmptySize
	OversizedSize
)

// Range is a range of integers, both ends included. HasMin and HasMax tell whether it has these.
type Range struct {
	Min, Max       int64
	HasMin, HasMax bool
}

type FloatRange struct {
	Min, Max float64
}

// ShapeSpec describes a shape. The next key is what appending to a sealed one may add,
// each literal at least that where its items have greater keys, and null where they
// alone tell. It is nil where they do.
type ShapeSpec struct {
	Items         []Type
	List          bool
	Unsealed      bool
	NonEmpty      bool
	UnorderedKeys bool
	RestKey       Type
	RestValue     Type
	NextKey       Type
}

type ParamSpec struct {
	Type     Type
	Default  Type
	Name     string
	ByRef    bool
	Variadic bool
	Optional bool
}

// CallableSpec describes a callable to make. Signature tells that its parameters are known.
type CallableSpec struct {
	Form      CallableForm
	Purity    Purity
	Static    bool
	Signature bool
	NoDiscard bool
	Templates []Type
	Params    []Type
	Return    Type
	Origin    CallableOrigin
}

type ConditionalSpec struct {
	Subject, Target, Then, Else Type
	Negated                     bool
}

func lo(v uint64) uint32 { return uint32(v) }
func hi(v uint64) uint32 { return uint32(v >> 32) }

func join(lo, hi uint32) uint64 { return uint64(lo) | uint64(hi)<<32 }

func (a *Arena) simple(k Kind) Type { return a.add(node{kind: k}) }

func (a *Arena) Never() Type    { return a.simple(KindNever) }
func (a *Arena) Void() Type     { return a.simple(KindVoid) }
func (a *Arena) Null() Type     { return a.simple(KindNull) }
func (a *Arena) Bool() Type     { return a.simple(KindBool) }
func (a *Arena) True() Type     { return a.simple(KindTrue) }
func (a *Arena) False() Type    { return a.simple(KindFalse) }
func (a *Arena) Float() Type    { return a.simple(KindFloat) }
func (a *Arena) Numeric() Type  { return a.simple(KindNumeric) }
func (a *Arena) ArrayKey() Type { return a.simple(KindArrayKey) }
func (a *Arena) Object() Type   { return a.simple(KindObject) }
func (a *Arena) Int() Type      { return a.simple(KindInt) }

// Mixed gives mixed without the values that k leaves out.
func (a *Arena) Mixed(k MixedKind) Type { return a.add(node{kind: KindMixed, aux: uint8(k)}) }

// ExplicitMixed gives the mixed that a docblock spells out.
func (a *Arena) ExplicitMixed() Type { return a.explicitMixed(MixedAny) }

// UnresolvedMixed gives the mixed that stands for a class or type that was not found.
func (a *Arena) UnresolvedMixed() Type { return a.add(node{kind: KindMixed, flags: flagUnresolved}) }

// UntoldMixed gives the mixed that stands for a value which code that is not known may have
// written.
func (a *Arena) UntoldMixed() Type { return a.add(node{kind: KindMixed, flags: flagUntold}) }

func (a *Arena) explicitMixed(k MixedKind) Type {
	return a.add(node{kind: KindMixed, aux: uint8(k), flags: flagExplicit})
}

func (a *Arena) mixedWithout(m, subtracted Type) Type {
	return a.add(node{kind: KindMixed, aux: uint8(m.Mixed()), flags: m.n().flags & mixedOrigin, a: a.lacked(subtracted), e: a.knownParts(m)})
}

func (a *Arena) objectWithout(subtracted Type) Type {
	return a.add(node{kind: KindObject, a: a.lacked(subtracted)})
}

func (a *Arena) mixedBesides(m, other Type) Type {
	origin := m.n().flags & other.n().flags & flagExplicit
	switch {
	case m.Untold() || other.Untold():
		origin = flagUntold
	case m.Unresolved() || other.Unresolved():
		origin = flagUnresolved
	}
	origin |= (m.n().flags | other.n().flags) & joinedOrigin
	return a.add(node{kind: KindMixed, aux: uint8(m.Mixed()), flags: origin, a: m.n().a, e: a.knownParts(m, other)})
}

func (a *Arena) WithOrigin(t, source Type) Type {
	return a.add(node{kind: KindMixed, aux: uint8(t.Mixed()), flags: joinedIn(t.Mixed(), source.n().flags&mixedOrigin|t.n().flags&joinedOrigin), a: t.n().a, e: a.knownParts(source)})
}

func (a *Arena) keepOrigin(t, source Type) Type {
	switch {
	case source.Kind() != KindMixed || t.Kind() != KindMixed:
		return t
	case t.n().flags&mixedOrigin == 0:
		return a.WithOrigin(t, source)
	case t.Joined():
		return a.joinedMixed(t, source.n().flags&joinedOrigin, t)
	}
	return a.joinedMixed(t, source.n().flags&joinedOrigin, source)
}

func (a *Arena) keepElementOrigin(t, source Type) Type {
	if !elementKinds.has(t.Kind()) || !elementKinds.has(source.Kind()) || !source.Value().Explicit() && !source.Value().Joined() {
		return t
	}
	value := a.keepOrigin(t.Value(), source.Value())
	if value == t.Value() {
		return t
	}
	n := *t.n()
	n.b = uint32(a.own(value))
	return a.add(n)
}

func (a *Arena) Scalar() Type { return a.simple(KindScalar) }

func (a *Arena) NonEmptyScalar() Type { return a.add(node{kind: KindScalar, flags: flagTruthy}) }

func (a *Arena) BoolLit(v bool) Type {
	if v {
		return a.True()
	}
	return a.False()
}

func (a *Arena) IntLit(v int64) Type {
	u := uint64(v)
	return a.add(node{kind: KindIntLit, a: lo(u), b: hi(u)})
}

// IntRange gives int<min, max>, and a literal for a single number.
func (a *Arena) IntRange(r Range) Type {
	if r.HasMin && r.HasMax && r.Min == r.Max {
		return a.IntLit(r.Min)
	}
	return a.add(rangeNode(KindInt, r))
}

func rangeNode(k Kind, r Range) node {
	n := node{kind: k}
	if r.HasMin {
		u := uint64(r.Min)
		n.flags |= flagHasMin
		n.a, n.b = lo(u), hi(u)
	}
	if r.HasMax {
		u := uint64(r.Max)
		n.flags |= flagHasMax
		n.c, n.d = lo(u), hi(u)
	}
	return n
}

func (a *Arena) FloatRange(r FloatRange) Type {
	if r.Min == r.Max {
		return a.FloatLit(r.Max)
	}
	return a.floatOrdinals(Range{Min: floatOrdinal(r.Min), Max: floatOrdinal(r.Max), HasMin: true, HasMax: true})
}

func (a *Arena) floatOrdinals(r Range) Type {
	switch {
	case r.Min > r.Max:
		return a.Never()
	case r.Min == r.Max:
		return a.FloatLit(ordinalFloat(r.Min))
	}
	return a.add(rangeNode(KindFloat, r))
}

func floatOrdinal(v float64) int64 {
	if v == 0 {
		return 0
	}
	bits := int64(math.Float64bits(v))
	if bits >= 0 {
		return bits
	}
	return -(bits & math.MaxInt64)
}

func ordinalFloat(o int64) float64 {
	if o < 0 {
		return -math.Float64frombits(uint64(-o))
	}
	return math.Float64frombits(uint64(o))
}

func (a *Arena) FloatLit(v float64) Type {
	u := math.Float64bits(v)
	return a.add(node{kind: KindFloatLit, a: lo(u), b: hi(u)})
}

// String gives the strings that have all of the flags.
func (a *Arena) String(f StringFlags) Type {
	return a.add(node{kind: KindString, a: uint32(normalFlags(f))})
}

func normalFlags(f StringFlags) StringFlags {
	if f&DecimalInt != 0 {
		f |= Numeric | Lowercase | Uppercase
	}
	if f&(NonFalsy|Numeric|CallableString) != 0 {
		f |= NonEmpty
	}
	return f
}

func (a *Arena) textNode(k Kind, parts ...string) node {
	n := node{kind: k}
	n.a, n.b = a.intern(parts...)
	return n
}

// StringLit gives the literal string that the parts make together.
func (a *Arena) StringLit(parts ...string) Type { return a.add(a.textNode(KindStringLit, parts...)) }

// ClassString gives class-string<of>, for the kinds of classes that f takes.
func (a *Arena) ClassString(f ClassFilter, of Type) Type {
	return a.add(node{kind: KindClassString, aux: uint8(f), a: uint32(a.own(of))})
}

func (a *Arena) ClassStringLit(class string) Type {
	return a.add(a.textNode(KindClassStringLit, class))
}

func (a *Arena) Resource(s ResourceState) Type { return a.add(node{kind: KindResource, aux: uint8(s)}) }

func (a *Arena) Class(class string) Type {
	if strings.EqualFold(class, token.TextClosure) {
		return a.Callable(CallableSpec{Form: Closure})
	}
	return a.Named(class, Exact)
}

// Named gives an object of a class or one that extends it, with the arguments for its
// templates. Late is for self, static and parent.
func (a *Arena) Named(class string, late Late, args ...Type) Type {
	return a.named(class, late, 0, args)
}

func (a *Arena) StaticOwnTemplates(class string, templates ...Type) Type {
	return a.named(class, Static, flagOwnTemplates, templates)
}

// Instance gives an object of just this class, as new makes.
func (a *Arena) Instance(class string, args ...Type) Type {
	return a.named(class, Exact, flagInstance, args)
}

func (a *Arena) named(class string, late Late, f flag, args []Type) Type {
	n := a.textNode(KindNamed, class)
	n.aux, n.flags = uint8(late), f
	return a.withList(n, args)
}

func (a *Arena) WithClass(named Type, class string) Type {
	mark := len(a.parts)
	defer a.drop(mark)
	for arg := range named.Elems() {
		a.parts = append(a.parts, a.Import(arg))
	}
	return a.named(class, named.Late(), named.n().flags, a.parts[mark:])
}

func (a *Arena) WithoutInstances(t Type) Type { return a.Map(t, a.withoutInstance) }

func (a *Arena) withoutInstance(atom Type) (Type, bool) {
	if atom.Kind() != KindNamed || !atom.Instance() {
		return Type{}, false
	}
	mark := len(a.parts)
	defer a.drop(mark)
	for arg := range atom.Elems() {
		a.parts = append(a.parts, a.WithoutInstances(arg))
	}
	return a.Named(atom.Class(), atom.Late(), a.parts[mark:]...), true
}

func (a *Arena) pair(k Kind, first, second string) node {
	n := a.textNode(k, first)
	n.c, n.d = a.intern(second)
	return n
}

// EnumCase gives the object of one case.
func (a *Arena) EnumCase(class, name string) Type { return a.add(a.pair(KindEnumCase, class, name)) }

// ClassConst gives the type of a constant that is looked up later. The pattern may end in *.
func (a *Arena) ClassConst(class string, late Late, pattern string) Type {
	n := a.pair(KindClassConst, class, pattern)
	n.aux = uint8(late)
	return a.add(n)
}

func (a *Arena) FallbackConstant(name string) Type {
	n := a.pair(KindClassConst, token.TextNone, name)
	n.flags = flagFallback
	return a.add(n)
}

// Alias gives the type that class declares as @phpstan-type name, looked up later.
func (a *Arena) Alias(class, name string) Type { return a.add(a.pair(KindAlias, class, name)) }

func (a *Arena) AppliedAlias(alias Type, args ...Type) Type {
	return a.withList(node{kind: KindAppliedAlias, e: uint32(a.own(alias))}, args)
}

// Template gives a template of owner, the class or function that declares it.
func (a *Arena) Template(name, owner string, bound Type) Type {
	n := a.pair(KindTemplate, name, owner)
	n.e = uint32(a.own(bound))
	return a.add(n)
}

// ParamRef gives $name in a type, which stands for the argument.
func (a *Arena) ParamRef(name string) Type { return a.add(a.textNode(KindParamRef, name)) }

// Intersection gives the type of a value that has all of the parts, as they are.
// Checker.Intersect simplifies them.
func (a *Arena) Intersection(parts ...Type) Type {
	return a.withList(node{kind: KindIntersection}, parts)
}

func (a *Arena) docIntersection(parts ...Type) Type {
	if !slices.ContainsFunc(parts, func(t Type) bool { return !refinableStrings.has(t.Kind()) }) {
		folded := parts[0]
		for _, part := range parts[1:] {
			folded = a.normalizer().Intersect(a, folded, part)
		}
		return folded
	}
	return a.Intersection(parts...)
}

func sizeFlag(s Size) flag {
	switch s {
	case NonEmptySize:
		return flagNonEmpty
	case OversizedSize:
		return flagNonEmpty | flagOversized
	}
	return 0
}

// CallableArray is what an array that can be called holds: a class or an
// object, and the name of a method.
func (a *Arena) CallableArray() Type {
	target := a.Union(a.ClassString(AnyClass, Type{}), a.Object())
	return a.Shape(ShapeSpec{List: true, Items: []Type{a.ShapeItem(a.IntLit(0), target, false), a.ShapeItem(a.IntLit(1), a.String(NonFalsy), false)}})
}

// Array gives array<key, value>.
func (a *Arena) Array(key, value Type, s Size) Type {
	return a.add(node{kind: KindArray, flags: sizeFlag(s), a: uint32(a.own(key)), b: uint32(a.own(value))})
}

func (a *Arena) MixedArray(s Size) Type { return a.Array(a.ArrayKey(), a.Mixed(MixedAny), s) }

// List gives list<value>.
func (a *Arena) List(value Type, s Size) Type {
	return a.add(node{kind: KindList, flags: sizeFlag(s), b: uint32(a.own(value))})
}

func (a *Arena) nonEmptyArray(array Type) Type {
	n := *a.Import(array).n()
	n.flags |= flagNonEmpty
	return a.add(n)
}

func (a *Arena) possiblyEmptyArray(array Type) Type {
	n := *a.Import(array).n()
	n.flags &^= flagNonEmpty
	return a.add(n)
}

func (a *Arena) withArrayValue(array, value Type) Type {
	n := *a.Import(array).n()
	n.b = uint32(a.own(value))
	return a.add(n)
}

func (a *Arena) BoundedList(key, value Type, s Size) Type {
	return a.add(node{kind: KindList, flags: sizeFlag(s), a: a.listBound(key), b: uint32(a.own(value))})
}

func (a *Arena) Unbounded(t Type) Type {
	return a.MapWider(t, func(atom Type) (Type, bool) {
		if atom.KeyBound().IsNil() {
			return Type{}, false
		}
		n := *a.Import(atom).n()
		n.a = 0
		return a.add(n), true
	})
}

func (a *Arena) listBound(key Type) uint32 {
	if key.IsNil() || !key.is(intKinds) {
		return 0
	}
	if r := key.Range(); !r.HasMin || r.Min != 0 || !r.HasMax {
		return 0
	}
	return uint32(a.own(key))
}

func (a *Arena) Iterable(key, value Type) Type {
	return a.add(node{kind: KindIterable, a: uint32(a.own(key)), b: uint32(a.own(value))})
}

func (a *Arena) ShapeItem(key, value Type, optional bool) Type {
	n := node{kind: KindShapeItem, a: uint32(a.own(key)), b: uint32(a.own(value))}
	if optional {
		n.flags = flagOptional
	}
	return a.add(n)
}

// Shape gives array{...} with the items of s, which ShapeItem makes.
func (a *Arena) Shape(s ShapeSpec) Type {
	if s.NonEmpty && !s.Unsealed && !slices.ContainsFunc(s.Items, func(item Type) bool { return !item.Optional() }) {
		switch {
		case len(s.Items) == 0:
			return a.Never()
		case len(s.Items) == 1 || s.List:
			first := s.Items[0]
			s.Items = slices.Concat([]Type{a.ShapeItem(first.Key(), first.Value(), false)}, s.Items[1:])
		}
	}
	n := node{kind: KindShape}
	if s.Unsealed {
		n.a, n.b = uint32(a.own(s.RestKey)), uint32(a.own(s.RestValue))
	} else if tellsNextKey(s.NextKey, s.Items) {
		n.a = uint32(a.own(s.NextKey))
	}
	if s.List || !s.Unsealed && (!s.UnorderedKeys || len(s.Items) < 2) && sequential(len(s.Items), func(i int) Type { return s.Items[i] }) {
		n.flags |= flagListShape
	}
	if s.Unsealed {
		n.flags |= flagUnsealed
	}
	if s.NonEmpty && !slices.ContainsFunc(s.Items, func(item Type) bool { return !item.Optional() }) {
		n.flags |= flagNonEmpty
	}
	if s.UnorderedKeys && n.flags&flagListShape == 0 && len(s.Items) > 1 {
		n.flags |= flagUnorderedKeys
	}
	return a.withList(n, s.Items)
}

// Spec gives what Shape needs to make the shape again.
func (t Type) Spec() ShapeSpec { return t.SpecWith(slices.Collect(t.Elems())) }

// SpecWith gives the Spec with other items.
func (t Type) SpecWith(items []Type) ShapeSpec {
	spec := ShapeSpec{Items: items, List: t.IsList(), Unsealed: t.Unsealed(), NonEmpty: t.has(flagNonEmpty), UnorderedKeys: t.has(flagUnorderedKeys), NextKey: t.NextKey()}
	if spec.Unsealed {
		spec.RestKey, spec.RestValue = t.Key(), t.Value()
	}
	return spec
}

func (a *Arena) forgetKeyOrder(shape Type) Type {
	spec := shape.Spec()
	spec.UnorderedKeys = true
	return a.Shape(spec)
}

// ObjectShape gives object{...} with the items, which ShapeItem makes.
func (a *Arena) ObjectShape(items []Type, unsealed bool) Type {
	n := node{kind: KindObjectShape}
	if unsealed {
		n.flags = flagUnsealed
	}
	return a.withList(n, items)
}

func (a *Arena) Param(p ParamSpec) Type {
	n := node{kind: KindParam, a: uint32(a.own(p.Type)), b: uint32(a.own(p.Default))}
	n.c, n.d = a.intern(p.Name)
	for _, f := range [...]struct {
		set bool
		f   flag
	}{{p.ByRef, flagByRef}, {p.Variadic, flagVariadic}, {p.Optional, flagOptional}} {
		if f.set {
			n.flags |= f.f
		}
	}
	return a.add(n)
}

// Callable gives a callable or Closure, with the parameters that Param makes.
func (a *Arena) Callable(c CallableSpec) Type {
	var bits callableBits
	for _, b := range [...]struct {
		set bool
		bit callableBits
	}{{c.Form == Closure, callableClosure}, {c.Purity == Pure, callablePure}, {c.Purity == Impure, callableImpure}, {c.Signature, callableSignature}, {c.Static, callableStatic}, {c.NoDiscard, callableNoDiscard}} {
		if b.set {
			bits |= b.bit
		}
	}
	n := node{kind: KindCallable, aux: uint8(bits), a: uint32(a.own(c.Return)), b: uint32(len(c.Templates)), e: uint32(a.callableOrigin(c.Origin).id)}
	if len(c.Templates) == 0 {
		return a.withList(n, c.Params)
	}
	mark := len(a.parts)
	defer a.drop(mark)
	a.parts = append(append(a.parts, c.Templates...), c.Params...)
	return a.withList(n, a.parts[mark:])
}

// CallableOrigin is the function or method that a callable was made of.
type CallableOrigin struct {
	Class    string
	Function string
}

func (o CallableOrigin) String() string {
	if o.Class == token.TextNone {
		return o.Function
	}
	return o.Class + token.TextDoubleColon + o.Function
}

// Declares tells whether a template is of the function or class that the callable was made of.
func (o CallableOrigin) Declares(template Type) bool {
	if o.Class == token.TextNone {
		return template.Owner() == o.Function
	}
	_, member, ok := strings.Cut(template.Owner(), token.TextDoubleColon)
	return ok && strings.EqualFold(member, o.Function)
}

func (a *Arena) callableOrigin(o CallableOrigin) Type {
	if o.Function == token.TextNone {
		return Type{}
	}
	return a.StringLit(o.String())
}

// Conditional gives (subject is target ? then : else).
func (a *Arena) Conditional(c ConditionalSpec) Type {
	n := node{kind: KindConditional}
	if c.Negated {
		n.flags = flagNegated
	}
	parts := [conditionParts]Type{c.Subject, c.Target, c.Then, c.Else}
	return a.withList(n, parts[:])
}

func (a *Arena) Recursive(body Type) Type {
	return a.add(node{kind: KindRecursive, a: uint32(a.own(body))})
}

func (a *Arena) Recursion(level uint32, alias string) Type {
	n := node{kind: KindRecursion, a: level}
	n.c, n.d = a.intern(alias)
	return a.add(n)
}

func (a *Arena) Operator(op Operator, args ...Type) Type {
	return a.withList(node{kind: KindOperator, aux: uint8(op)}, args)
}
