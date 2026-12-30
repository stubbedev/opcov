package types

import (
	"iter"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

// Hierarchy is what a Checker asks about classes. A codex.Codebase is one.
type Hierarchy interface {
	Extends(class, ancestor string) bool
	// Ancestors gives every class and interface that the class extends, without
	// itself. An alias extends the class it names.
	Ancestors(class string) iter.Seq[string]
	Filter(class string) ClassFilter
	Final(class string) bool
	Invokable(class string) bool
	NamesCallable(name string) Truth
	// NamesClass tells whether PHP finds a class by the text, which depends on what is loaded
	// where the code writes the name in another case.
	NamesClass(text string) Truth
	Invoked(dst *Arena, named Type) (Type, bool)
	Lift(dst *Arena, named Type, ancestor string) (Type, bool)
	Variance(class string, i int) Variance
	Property(dst *Arena, class, name string) (Type, bool)
}

// Checker compares types. It serves one goroutine at a time.
type Checker struct {
	h           Hierarchy
	scratch     *Arena
	classes     *lineages
	known       wellKnown
	depth       int
	assumed     []assumption
	accepting   bool
	normalizing bool
	covariant   bool
	strictMixed StrictMixed
	strictKeys  bool
	strictLate  bool
	related     related
}

// StrictMixed tells which kinds of mixed are not accepted for every type.
type StrictMixed uint8

const (
	NoStrictMixed StrictMixed = iota
	ExplicitStrictMixed
	EveryStrictMixed
	StrictMixedAndTemplates
)

type assumption struct{ y, x Type }

const scratchLimit = 1 << 12

type wellKnown struct {
	mixed, nonNull, null, yes, no, boolean, integer, float, str, numericStr, arrayKey, object, listKey, properties, falsy, falsyNonNull, voidOrNull, callableArray, anyArray, scalar, resource, closedResource Type
}

func knownIn(s *Arena) wellKnown {
	k := wellKnown{
		mixed: s.Mixed(MixedAny), nonNull: s.Mixed(MixedNonNull), null: s.Null(), yes: s.True(), no: s.False(), boolean: s.Bool(),
		integer: s.Int(), float: s.Float(), str: s.String(0), numericStr: s.String(Numeric), arrayKey: s.ArrayKey(),
		object: s.Object(), listKey: s.listKey(),
	}
	k.properties = s.Array(k.str, k.mixed, MaybeEmpty)
	k.callableArray = s.CallableArray()
	k.voidOrNull = s.Union(s.Void(), k.null)
	k.falsyNonNull = s.falseyValue()
	k.falsy = s.falsey()
	k.anyArray, k.scalar = s.MixedArray(MaybeEmpty), s.Scalar()
	k.resource, k.closedResource = s.Resource(AnyResource), s.Resource(ClosedResource)
	return k
}

// NewChecker makes a checker that asks h how classes extend each other. It serves one
// goroutine at a time.
func NewChecker(h Hierarchy) *Checker {
	c := &Checker{h: h}
	c.prepare()
	return c
}

// Consult is Arena.Consult for a checker.
func (c *Checker) Consult(h Hierarchy) { c.h = h }

func (c *Checker) KeepTemplateKeysApart(apart bool) { c.strictKeys = apart }

func (c *Checker) CompareLateArguments(compare bool) { c.strictLate = compare }

func (c *Checker) prepare() {
	c.scratch = NewArena()
	c.scratch.KeepArraysApart(true)
	c.known = knownIn(c.scratch)
}

// Contains tells whether every value of input is one of container.
func (c *Checker) Contains(container, input Type) bool {
	if !container.IsNil() && !input.IsNil() {
		if holds, told := scalarHolds(container, input); told {
			return holds
		}
	}
	c.enter()
	defer c.leave()
	return c.contains(container, input)
}

// scalarHolds tells at once whether a literal or a range of integers holds a type that is or
// starts with a scalar, where that is seen from the two alone.
func scalarHolds(container, input Type) (holds, told bool) {
	switch {
	case container.Kind() == KindInt && input.is(intKinds):
		return rangeContains(container.Range(), input.Range()), true
	case !container.is(literalKinds) || input.Benevolent():
		return false, false
	}
	first := input.Atom(0)
	if !first.is(scalarKinds) || first.Kind() == KindClassStringLit {
		return false, false
	}
	holds = Equal(container, first)
	return holds, !holds || !input.IsUnion()
}

// ContainsCovariant is Contains with the arguments of all templates taken as covariant.
func (c *Checker) ContainsCovariant(container, input Type) bool {
	outer := c.covariant
	c.covariant = true
	defer func() { c.covariant = outer }()
	return c.Contains(container, input)
}

// Accepts tells whether input may be passed where container is declared: as Contains, but
// mixed fits everywhere.
func (c *Checker) Accepts(container, input Type) bool {
	outer := c.accepting
	c.accepting = true
	defer func() { c.accepting = outer }()
	return c.Contains(container, input)
}

// AcceptsStrictMixed is Accepts without the leave for the kinds of mixed in strict.
func (c *Checker) AcceptsStrictMixed(container, input Type, strict StrictMixed) bool {
	outer := c.strictMixed
	c.strictMixed = strict
	defer func() { c.strictMixed = outer }()
	return c.Accepts(container, input)
}

func (c *Checker) AcceptsJointly(dst *Arena, container, input Type, strict StrictMixed, cases Cases) bool {
	outer, outerStrict := c.accepting, c.strictMixed
	c.accepting, c.strictMixed = true, strict
	defer func() { c.accepting, c.strictMixed = outer, outerStrict }()
	return c.Subtract(dst, input, container, cases).Kind() == KindNever
}

func (c *Checker) enter() { c.depth++ }

func (c *Checker) leave() {
	if c.depth--; c.depth > 0 {
		return
	}
	c.related.forget()
	if c.scratch.Len() > scratchLimit {
		c.scratch.Reset()
		c.known = knownIn(c.scratch)
	}
}

func (c *Checker) contains(container, input Type) bool {
	if container.IsNil() {
		return true
	}
	if input.IsNil() {
		return c.contains(container, c.known.mixed)
	}
	if casesOfOneEnum(container, input) {
		return holdsCases(container, input)
	}
	if !c.remembers(container, input) {
		return c.containsAtoms(container, input)
	}
	r := typePair{x: container, y: input, mode: c.mode()}
	if held, ok := c.related.contained[r]; ok {
		return held
	}
	held := c.containsAtoms(container, input)
	keepRelated(&c.related.contained, r, held)
	return held
}

func (c *Checker) containsAtoms(container, input Type) bool {
	lenient := c.accepting && input.Benevolent()
	for at := range input.NumAtoms() {
		if fits := c.atomIn(container, input.Atom(at)); fits == lenient {
			return fits
		}
	}
	return !lenient
}

const (
	splitShapes = 64
	noItem      = -1
)

func (c *Checker) splitItemIn(container, shape Type) bool {
	split, shapes := noItem, 1
	for i := range shape.Len() {
		value := shape.At(i).Value()
		if !value.IsUnion() || !splittable(value) {
			continue
		}
		if shapes *= value.NumAtoms(); shapes > splitShapes {
			return false
		}
		if split == noItem {
			split = i
		}
	}
	if split == noItem {
		return false
	}
	for member := range shape.At(split).Value().Atoms() {
		if !c.atomIn(container, c.scratch.withItemValue(shape, split, member)) {
			return false
		}
	}
	return true
}

func splittable(union Type) bool {
	for atom := range union.Atoms() {
		if arrayKinds.has(atom.Kind()) {
			return false
		}
	}
	return true
}

func (c *Checker) atomIn(container, x Type) bool {
	if x.Kind() == KindNever || c.accepting && container.Kind() == KindNever {
		return true
	}
	n := container.NumAtoms()
	if n > searchedAtoms && holdsAtom(container, x) {
		return true
	}
	for at := container.sharing(0, n, x); at < n; at = container.sharing(at+1, n, x) {
		if c.atom(container.Atom(at), x) {
			return true
		}
	}
	if c.accepting && x.Kind() == KindArrayKey {
		return c.atomIn(container, c.known.integer) || c.atomIn(container, c.known.str)
	}
	if parts, n := c.split(x); n > 0 {
		for _, part := range parts[:n] {
			if !c.atomIn(container, part) {
				return false
			}
		}
		return true
	}
	switch x.Kind() {
	case KindMixed:
		return !x.Subtracted().IsNil() && (container.IsUnion() || wholeKinds.has(container.Kind())) && c.exhausted(container, x.Subtracted(), x.Mixed())
	case KindShape:
		return c.accepting && container.IsUnion() && c.splitItemIn(container, x)
	case KindIterable:
		parts := c.IterableParts(c.scratch, x)
		return container.IsUnion() && !holdsKind(container, KindIterable) && c.contains(container, parts[0]) && c.contains(container, parts[1])
	case KindRecursive:
		return c.assuming(container, x, func() bool { return c.contains(container, c.scratch.Unfold(x)) })
	case KindTemplate:
		if c.narrowsMember(container, x) {
			return true
		}
		return (!c.accepting || !freeBound(x.Bound())) && c.contains(container, x.Bound())
	case KindConditional:
		return c.contains(container, x.Then()) && c.contains(container, x.Else())
	case KindIntersection:
		arrays, callables := false, false
		for at := range x.Len() {
			part := x.At(at)
			if c.contains(container, part) {
				return true
			}
			arrays, callables = arrays || part.Kind() == KindArray || part.Kind() == KindList, callables || part.Kind() == KindCallable
		}
		return arrays && callables && c.contains(container, c.known.callableArray)
	case KindOperator, KindClassConst, KindAlias, KindAppliedAlias:
		return c.contains(container, c.upperBound(x))
	}
	return false
}

func (c *Checker) split(x Type) ([maxSplit]Type, int) {
	k := &c.known
	switch x.Kind() {
	case KindBool:
		return [maxSplit]Type{k.yes, k.no}, 2
	case KindArrayKey:
		return [maxSplit]Type{k.integer, k.str}, 2
	case KindScalar:
		if x.Truthy() {
			return [maxSplit]Type{}, 0
		}
		return [maxSplit]Type{k.boolean, k.integer, k.float, k.str}, 4
	case KindNumeric:
		return [maxSplit]Type{k.integer, k.float, k.numericStr}, 3
	}
	return [maxSplit]Type{}, 0
}

func (c *Checker) upperBound(x Type) Type {
	k := &c.known
	if x.Kind() != KindOperator {
		return k.mixed
	}
	switch x.Operator() {
	case KeyOf:
		return k.arrayKey
	case IntMask, IntMaskOf:
		return k.integer
	case PropertiesOf:
		return k.properties
	case New:
		return k.object
	}
	return k.mixed
}

func (c *Checker) atom(y, x Type) bool {
	if y.Kind() == x.Kind() && Equal(y, x) {
		return true
	}
	switch y.Kind() {
	case KindMixed:
		subtracted := y.Subtracted()
		return c.inMixed(y.Mixed(), x) && (subtracted.IsNil() || c.accepting || c.disjoint(x, subtracted))
	case KindBool:
		return boolKinds.has(x.Kind())
	case KindInt:
		return intKinds.has(x.Kind()) && rangeContains(y.Range(), x.Range())
	case KindFloat:
		return floatIn(y, x)
	case KindString:
		return c.stringIn(y.StringFlags(), x)
	case KindStringLit:
		return x.Kind() == KindClassStringLit && x.Class() == y.Literal()
	case KindClassString:
		return c.inClassString(y, x)
	case KindScalar:
		return scalarIn(y, x)
	case KindNumeric:
		return numericKinds.has(x.Kind()) || isNumericString(x)
	case KindArrayKey:
		return arrayKeyKinds.has(x.Kind())
	case KindResource:
		return x.Kind() == KindResource && (y.Resource() == x.Resource() || y.Resource() == AnyResource && x.Resource() == OpenResource)
	case KindObject:
		if !objectKinds.has(x.Kind()) && (x.Kind() != KindCallable || x.Form() != Closure) {
			return false
		}
		subtracted := y.Subtracted()
		return subtracted.IsNil() || c.disjoint(x, subtracted)
	case KindObjectShape:
		return c.inObjectShape(y, x)
	case KindNamed:
		return c.inNamed(y, x)
	case KindEnumCase:
		return x.Kind() == KindEnumCase && sameCase(x, y)
	case KindIntersection:
		for at := range y.Len() {
			part := y.At(at)
			if !c.atomIn(part, x) {
				return false
			}
		}
		return true
	case KindArray:
		return c.inArray(y, x)
	case KindList:
		return c.inList(y, x)
	case KindShape:
		return c.inShape(y, x)
	case KindIterable:
		return c.inIterable(y, x)
	case KindCallable:
		return c.inCallable(y, x)
	case KindConditional:
		return c.atomIn(y.Then(), x) && c.atomIn(y.Else(), x)
	case KindOperator:
		return c.accepting && (y.Operator() == IntMask || y.Operator() == IntMaskOf) && intKinds.has(x.Kind())
	case KindRecursive:
		if x.Kind() == KindRecursive {
			return false
		}
		return c.assuming(y, x, func() bool { return c.atomIn(c.scratch.Unfold(y), x) })
	case KindTemplate:
		if !c.accepting {
			return false
		}
		bound := y.Bound()
		if freeBound(bound) {
			return x.Kind() == KindMixed
		}
		return intRange(x) && unionBound(bound) && c.atomIn(bound, x)
	}
	return false
}

func intRange(x Type) bool {
	r := x.Range()
	return x.Kind() == KindInt && (r.HasMin || r.HasMax)
}

func isFreeTemplate(t Type) bool { return t.Kind() == KindTemplate && freeBound(t.Bound()) }

func holdsFreeTemplate(t Type) bool {
	for atom := range t.Atoms() {
		if isFreeTemplate(atom) {
			return true
		}
	}
	return false
}

func freeBound(b Type) bool { return b.IsNil() || b.Kind() == KindMixed }

func unionBound(b Type) bool { return b.IsUnion() || b.Kind() == KindArrayKey }

func (c *Checker) assuming(y, x Type, check func() bool) bool {
	pair := assumption{y, x}
	if slices.Contains(c.assumed, pair) {
		return true
	}
	c.assumed = append(c.assumed, pair)
	holds := check()
	c.assumed = c.assumed[:len(c.assumed)-1]
	return holds
}

func floatIn(y, x Type) bool {
	outer, ranged := y.floatOrdinals()
	if !ranged {
		return floatKinds.has(x.Kind())
	}
	inner, ok := x.floatOrdinals()
	return ok && rangeContains(outer, inner)
}

func (c *Checker) inMixed(k MixedKind, x Type) bool {
	switch k {
	case MixedAny:
		return true
	case MixedNonNull:
		switch x.Kind() {
		case KindNull, KindVoid, KindRecursive:
			return false
		case KindMixed:
			return x.Mixed() == MixedNonNull || x.Mixed() == MixedTruthy
		case KindTemplate:
			return c.atomIn(c.known.nonNull, x.Bound())
		}
		return true
	case MixedTruthy:
		return atomTruth(x) == AlwaysTruthy
	}
	return atomTruth(x) == AlwaysFalsy
}

func rangeContains(outer, inner Range) bool {
	if outer.HasMin && (!inner.HasMin || inner.Min < outer.Min) {
		return false
	}
	return !outer.HasMax || inner.HasMax && inner.Max <= outer.Max
}

const (
	satisfiedByClassNames = NonEmpty | NonFalsy | Literal | NonDecimalInt
	maxSplit              = 4
)

func (c *Checker) stringIn(want StringFlags, x Type) bool {
	switch x.Kind() {
	case KindString:
		return x.StringFlags()&want == want
	case KindStringLit:
		return hasFlags(x.Literal(), want&^CallableString) && (want&CallableString == 0 || c.h.NamesCallable(x.Literal()) == AlwaysTruthy)
	case KindClassStringLit:
		return want&^satisfiedByClassNames == 0
	case KindClassString:
		return want&^(NonEmpty|NonFalsy|NonDecimalInt) == 0
	}
	return false
}

// StringFlagsOf gives the flags that all strings of the type have, and false when it has other
// values.
func StringFlagsOf(t Type) (StringFlags, bool) {
	all := ^StringFlags(0)
	for at := range t.NumAtoms() {
		switch x := t.Atom(at); x.Kind() {
		case KindString:
			all &= x.StringFlags()
		case KindStringLit:
			all &= literalFlags(x.Literal())
		case KindClassStringLit:
			all &= literalFlags(x.Class())
		case KindClassString:
			all &= NonEmpty | NonFalsy | NonDecimalInt
		default:
			return 0, false
		}
	}
	return all, !t.IsNil()
}

func hasFlags(v string, want StringFlags) bool { return literalFlags(v)&want == want }

func literalFlags(v string) StringFlags {
	f := Literal
	if v != token.TextNone {
		f |= NonEmpty
	}
	if v != token.TextNone && v != falsyDigit {
		f |= NonFalsy
	}
	if lexer.IsNumeric(v) {
		f |= Numeric
	}
	if _, ok := canonicalInt(v); ok {
		f |= DecimalInt
	} else {
		f |= NonDecimalInt
	}
	if caseStable(v, unicode.ToLower) {
		f |= Lowercase
	}
	if caseStable(v, unicode.ToUpper) {
		f |= Uppercase
	}
	return f
}

func caseStable(v string, to func(rune) rune) bool {
	for len(v) > 0 {
		r, size := utf8.DecodeRuneInString(v)
		if r == utf8.RuneError && size == 1 || to(r) != r {
			return false
		}
		v = v[size:]
	}
	return true
}

func isNumericString(x Type) bool {
	switch x.Kind() {
	case KindString:
		return x.StringFlags()&Numeric != 0
	case KindStringLit:
		return lexer.IsNumeric(x.Literal())
	}
	return false
}

func narrowsTemplate(template, x Type) bool {
	if x.Kind() != KindIntersection {
		return sameTemplate(template, x)
	}
	for part := range x.Elems() {
		if !sameTemplate(template, part) && (part.Kind() != KindMixed || falsyMixed(part)) {
			return false
		}
	}
	return true
}

func (c *Checker) narrowsMember(container, x Type) bool {
	for at := range container.NumAtoms() {
		y := container.Atom(at)
		if sameTemplate(y, x) && (x.has(flagNarrowed) && !y.has(flagNarrowed) || y.Bound().IsUnion() && c.contains(y.Bound(), x.Bound())) {
			return true
		}
	}
	return false
}

func scalarIn(y, x Type) bool {
	if !scalarKinds.has(x.Kind()) && !isNumericString(x) {
		return false
	}
	return !y.Truthy() || atomTruth(x) == AlwaysTruthy
}

func filterIn(want, got ClassFilter) bool { return want == AnyClass || want == got }

func (c *Checker) inClassString(y, x Type) bool {
	if x.Kind() != KindClassString {
		names := c.namesIn(y, x)
		return names == AlwaysTruthy || names == MaybeTruthy && c.accepting
	}
	if !filterIn(y.Filter(), x.Filter()) {
		return false
	}
	of, given := y.Of(), x.Of()
	if given.IsNil() {
		given = c.known.object
	}
	return of.IsNil() || isMixed(of) || c.contains(of, given)
}

// namesIn tells whether a string names one of the classes that a class-string may.
func (c *Checker) namesIn(classString, x Type) Truth {
	names, class := AlwaysTruthy, x
	switch x.Kind() {
	case KindStringLit:
		name := lexer.TrimLeadingSeparator(x.Literal())
		if names = c.h.NamesClass(name); names == AlwaysFalsy {
			return AlwaysFalsy
		}
		class = c.scratch.ClassStringLit(name)
	case KindClassStringLit:
	default:
		return AlwaysFalsy
	}
	of := classString.Of()
	if !filterIn(classString.Filter(), c.h.Filter(class.Class())) || !of.IsNil() && !c.atomIn(of, c.scratch.Named(class.Class(), Exact)) {
		return AlwaysFalsy
	}
	return names
}

func (c *Checker) inNamed(y, x Type) bool {
	switch x.Kind() {
	case KindEnumCase:
		return c.h.Extends(x.Class(), y.Class())
	case KindCallable:
		return x.Form() == Closure && c.h.Extends(token.TextClosure, y.Class())
	case KindNamed:
	default:
		return false
	}
	if !strings.EqualFold(x.Class(), y.Class()) && !c.h.Extends(x.Class(), y.Class()) {
		return false
	}
	if y.Instance() && (!strings.EqualFold(x.Class(), y.Class()) || !c.final(x)) {
		return false
	}
	if y.Late() != Exact && x.Late() == Exact && (!c.h.Final(x.Class()) || !strings.EqualFold(x.Class(), y.Class())) {
		return false
	}
	if y.Late() == This && x.Late() != This {
		return false
	}
	if y.Late() == Static && y.Len() > 0 && !y.OwnTemplates() && !c.h.Final(y.Class()) && (x.Late() == This || x.Late() == Static && (x.Len() == 0 || x.OwnTemplates()) || c.accepting && x.Late() != Static) {
		return false
	}
	late := y.Late() == Exact && x.Late() != Exact
	if y.Len() == 0 || late && !c.strictLate || y.OwnTemplates() && x.Late() != Exact && c.h.Final(y.Class()) {
		return true
	}
	lifted, ok := c.h.Lift(c.scratch, x, y.Class())
	switch {
	case !ok:
		return true
	case lifted.Len() == 0:
		return !c.covariant || allMixed(y)
	}
	for i := range min(y.Len(), lifted.Len()) {
		want, got := y.At(i), lifted.At(i)
		if _, inner, ok := got.Projection(); ok {
			got = inner
		}
		variance := c.h.Variance(y.Class(), i)
		if c.covariant && variance == Invariant {
			variance = Covariant
		}
		inherited := !hasArgument(x, got)
		if projected, inner, ok := want.Projection(); ok {
			if inner.IsNil() {
				continue
			}
			want, variance = inner, projected
		}
		excused := variance
		if y.Late() == Static && c.accepting && got.Explicit() {
			excused = Invariant
		}
		if c.lenientMixed(want, variance) || !c.covariant && (inherited && isMixed(got) || !c.normalizing && c.lenientMixed(got, excused)) || got.IsNil() || got.Kind() == KindNever {
			continue
		}
		var fits bool
		switch {
		case late && got.Kind() == KindTemplate && c.contains(want, got.Bound()):
			fits = true
		case want.Kind() == KindNever:
			fits = variance == Contravariant
		case variance == Invariant && (narrowsTemplate(want, got) || isMixed(want) && isFreeTemplate(got) || want.Kind() == KindObject && isAnyObjectTemplate(got)):
			fits = true
		case excused == Invariant && holdsFreeTemplate(want) && isMixed(got):
		case variance == Covariant:
			fits = c.contains(want, got) || c.takenForKey(want, got)
		case variance == Contravariant:
			fits = c.contains(got, want)
		default:
			fits = c.contains(want, got) && c.contains(got, want) || c.BenevolentKey(want, got) || c.benevolentGiven(got, want)
		}
		if !fits {
			return false
		}
	}
	return true
}

func allMixed(named Type) bool {
	for arg := range named.Elems() {
		if !isMixed(arg) {
			return false
		}
	}
	return true
}

func isAnyObjectTemplate(t Type) bool {
	return t.Kind() == KindTemplate && t.Bound().Kind() == KindObject
}

func hasArgument(named, arg Type) bool {
	for at := range named.Elems() {
		if Equal(at, arg) {
			return true
		}
	}
	return false
}

func (c *Checker) lenientMixed(t Type, variance Variance) bool {
	return isMixed(t) && (variance != Invariant || c.strictMixed == NoStrictMixed || c.strictMixed == ExplicitStrictMixed && !t.Explicit())
}

func (c *Checker) BenevolentKey(key, other Type) bool {
	template := key.Kind() == KindTemplate
	if template && c.strictKeys && !HasTemplate(other) {
		return false
	}
	if template {
		key = key.Bound()
	}
	if key.Kind() != KindArrayKey {
		return false
	}
	for at := range other.NumAtoms() {
		x := other.Atom(at)
		if isFreeTemplate(x) && c.strictMixed != StrictMixedAndTemplates || x.Kind() != KindTemplate && c.atomIn(key, x) || template && x.Kind() == KindTemplate && !c.disjoint(key, x.Bound()) {
			return true
		}
	}
	return false
}

func (c *Checker) takenForKey(key, given Type) bool {
	return c.accepting && key.Kind() == KindArrayKey && c.BenevolentKey(key, given)
}

func (c *Checker) benevolentGiven(key, declared Type) bool {
	if !c.accepting {
		return false
	}
	if key.Kind() == KindTemplate {
		return c.BenevolentKey(key, declared)
	}
	if key.Kind() != KindArrayKey || c.strictKeys && HasTemplate(declared) {
		return false
	}
	for at := range declared.NumAtoms() {
		x := declared.Atom(at)
		if x.Kind() == KindTemplate && !c.disjoint(key, x.Bound()) || c.atomIn(key, x) {
			return true
		}
	}
	return false
}

func (c *Checker) inObjectShape(y, x Type) bool {
	if x.Kind() != KindObjectShape && x.Kind() != KindNamed {
		return false
	}
	for at := range y.Len() {
		want := y.At(at)
		got, held := c.property(x, want.Key(), at)
		if !held && !want.Optional() || !got.IsNil() && !c.argumentIn(want.Value(), got) {
			return false
		}
	}
	return true
}

func (c *Checker) property(object, key Type, near int) (value Type, held bool) {
	if object.Kind() == KindNamed {
		return c.h.Property(c.scratch, object.Class(), key.Literal())
	}
	item, ok := findItem(object, key, near)
	if !ok {
		return Type{}, false
	}
	return item.Value(), !item.Optional()
}

func (c *Checker) inArray(y, x Type) bool {
	if y.NonEmpty() && !x.NonEmpty() {
		return false
	}
	switch x.Kind() {
	case KindArray, KindList, KindShape:
	default:
		return false
	}
	if x.Kind() == KindShape && x.Unsealed() == c.accepting {
		return c.itemsIn(y, x)
	}
	if x.Kind() == KindShape && isMixed(y.Value()) {
		return c.keysOf(y, x)
	}
	key, value := c.arrayParams(x)
	return c.arrayKeyIn(y.Key(), key) && c.contains(y.Value(), value)
}

// keysOf tells whether an array may have the keys of a shape. That is all there is to ask of one
// that holds anything, for which its values need not be joined.
func (c *Checker) keysOf(array, shape Type) bool {
	for at := range shape.Len() {
		if !c.arrayKeyIn(array.Key(), shape.At(at).Key()) {
			return false
		}
	}
	rest, _ := c.scratch.RestParams(shape)
	return rest.IsNil() || c.arrayKeyIn(array.Key(), rest)
}

func (c *Checker) itemsIn(array, shape Type) bool {
	for at := range shape.Len() {
		item := shape.At(at)
		if !c.arrayKeyIn(array.Key(), item.Key()) || !c.contains(array.Value(), item.Value()) {
			return false
		}
	}
	return true
}

func (c *Checker) arrayKeyIn(container, key Type) bool {
	if c.accepting && (key.Kind() == KindArrayKey || key.Kind() == KindMixed) && !c.strictKey(key) {
		return true
	}
	return c.keyIn(container, key)
}

func (c *Checker) strictKey(key Type) bool {
	switch c.strictMixed {
	case EveryStrictMixed, StrictMixedAndTemplates:
		return c.accepting && (key.Kind() == KindMixed || key.Kind() == KindArrayKey)
	case ExplicitStrictMixed:
		return c.accepting && key.Explicit()
	}
	return false
}

func (c *Checker) keyIn(container, key Type) bool {
	switch {
	case Equal(container, key):
		return true
	case c.strictKey(key):
		return isMixed(container) || c.holdsEveryKey(container)
	case key.Kind() == KindMixed:
		key = c.known.arrayKey
	case holdsFreeTemplate(key):
		key = c.scratch.ReadKey(key)
	case c.accepting && c.strictMixed != NoStrictMixed && key.UnprovenKey():
		return isMixed(container) || c.strictMixed == ExplicitStrictMixed && c.holdsEveryKey(container)
	}
	return c.contains(container, key)
}

func (c *Checker) holdsEveryKey(container Type) bool {
	return c.contains(container, c.known.integer) && c.contains(container, c.known.str)
}

func (c *Checker) inList(y, x Type) bool {
	if y.NonEmpty() && !x.NonEmpty() || !x.IsList() {
		return false
	}
	if x.Kind() == KindShape && !x.Unsealed() && !c.accepting {
		return c.itemsIn(y, x)
	}
	key, value := c.arrayParams(x)
	if bound := y.KeyBound(); !bound.IsNil() && !c.contains(bound, key) {
		return false
	}
	return c.contains(y.Value(), value)
}

func (c *Checker) inIterable(y, x Type) bool {
	switch x.Kind() {
	case KindArray, KindList, KindShape:
		key, value := c.arrayParams(x)
		return c.keyIn(y.Key(), key) && c.contains(y.Value(), value)
	case KindIterable:
		return c.contains(y.Key(), x.Key()) && c.contains(y.Value(), x.Value())
	case KindNamed:
		lifted, ok := c.h.Lift(c.scratch, x, token.TextTraversable)
		if !ok {
			return false
		}
		if lifted.Len() < traversableArgs {
			return c.accepting || isMixed(y.Key()) && isMixed(y.Value())
		}
		return (c.argumentIn(y.Key(), lifted.At(0)) || c.takenForKey(y.Key(), lifted.At(0))) && c.argumentIn(y.Value(), lifted.At(1))
	}
	return false
}

func (c *Checker) argumentIn(want, got Type) bool {
	return c.accepting && isMixed(got) || c.contains(want, got)
}

const traversableArgs = 2

func (c *Checker) arrayParams(x Type) (Type, Type) {
	switch x.Kind() {
	case KindArray:
		return x.Key(), x.Value()
	case KindList:
		if bound := x.KeyBound(); !bound.IsNil() {
			return bound, x.Value()
		}
		return c.known.listKey, x.Value()
	}
	return c.scratch.shapeParams(x)
}

func (c *Checker) inShape(y, x Type) bool {
	if y.NonEmpty() && !x.NonEmpty() {
		return false
	}
	switch x.Kind() {
	case KindShape:
		if y.IsList() && !x.IsList() || ordersKeys(y) && !x.KeyOrderKnown() || apartByLength(y, x) {
			return false
		}
		return c.shapeItemsIn(y, x) && (!y.KeyOrderKnown() || !x.KeyOrderKnown() || sharesKeyOrder(y, x))
	case KindArray, KindList:
		if !y.Unsealed() || y.IsList() && x.Kind() != KindList {
			return false
		}
		key, value := c.arrayParams(x)
		for at := range y.Len() {
			item := y.At(at)
			if !item.Optional() || !c.contains(item.Value(), value) {
				return false
			}
		}
		restKey, restValue := c.restParams(y)
		return c.contains(restKey, key) && c.contains(restValue, value)
	}
	return false
}

// apartByLength tells whether x surely has an item y has no room for, or lacks one
// that y requires.
func apartByLength(y, x Type) bool {
	return x.Len() > y.Len() && !y.Unsealed() || y.Len() > x.Len() && requiredItems(y) > x.Len()
}

func (c *Checker) restParams(shape Type) (Type, Type) {
	key, value := shape.Key(), shape.Value()
	if key.IsNil() {
		key = c.known.arrayKey
		if shape.IsList() {
			key = c.known.listKey
		}
	}
	if value.IsNil() {
		value = c.known.mixed
	}
	return key, value
}

func (c *Checker) shapeItemsIn(y, x Type) bool {
	inX, inY := keyLookup{shape: x}, keyLookup{shape: y}
	defer inX.release()
	defer inY.release()
	for at := range y.Len() {
		want := y.At(at)
		got, ok := inX.item(want.Key(), at)
		switch {
		case ok:
			if got.Optional() && !want.Optional() || !c.contains(want.Value(), got.Value()) {
				return false
			}
		case !want.Optional():
			return false
		case x.Unsealed():
			_, restValue := c.restParams(x)
			if !c.contains(want.Value(), restValue) {
				return false
			}
		}
	}
	for at := range x.Len() {
		got := x.At(at)
		if inY.holds(got.Key(), at) {
			continue
		}
		if !y.Unsealed() {
			return false
		}
		restKey, restValue := c.restParams(y)
		if !c.contains(restKey, got.Key()) || !c.contains(restValue, got.Value()) {
			return false
		}
	}
	if !x.Unsealed() {
		return true
	}
	if !y.Unsealed() {
		return false
	}
	yKey, yValue := c.restParams(y)
	xKey, xValue := c.restParams(x)
	return c.contains(yKey, xKey) && c.contains(yValue, xValue)
}

func (c *Checker) inCallable(y, x Type) bool {
	switch x.Kind() {
	case KindCallable:
	case KindNamed:
		closure := strings.EqualFold(x.Class(), token.TextClosure)
		if y.Form() == Closure && !closure || y.Pure() || y.Static() {
			return false
		}
		if !y.HasSignature() {
			return closure || c.h.Invokable(x.Class())
		}
		if closure {
			return c.accepting
		}
		return c.invokedIn(y, x)
	case KindString, KindStringLit:
		return y.Form() == AnyCallable && !y.Pure() && !y.HasSignature() && c.stringIn(CallableString, x)
	default:
		return false
	}
	if y.Form() == Closure && x.Form() != Closure || y.Pure() && !x.Pure() || y.Impure() && x.Pure() || y.Static() && !x.Static() {
		return false
	}
	if !y.HasSignature() {
		return true
	}
	if !x.HasSignature() {
		return c.accepting
	}
	return c.signatureIn(y, x)
}

func (c *Checker) invokedIn(y, x Type) bool {
	invoked, ok := c.h.Invoked(c.scratch, x)
	if !ok {
		return false
	}
	if c.accepting {
		invoked = c.scratch.MapSignature(invoked, sameParam, c.scratch.neverIfMixed)
	}
	return c.signatureIn(y, invoked)
}

func sameParam(t Type) Type { return t }

func (a *Arena) neverIfMixed(t Type) Type {
	if t.Kind() == KindMixed {
		return a.Never()
	}
	return t
}

func (c *Checker) signatureIn(y, x Type) bool {
	if c.normalizing && x.Len() < y.Len() {
		return false
	}
	if x.NumTemplates() > 0 && y.NumTemplates() == 0 {
		x = c.scratch.Instantiate(x, func(t Type) Type { return c.scratch.bounded(x, t) })
	}
	n := x.Len()
	if lastVariadic(x) {
		n = max(n, y.Len())
	}
	for i := range n {
		got, _ := paramAt(x, i)
		if i >= y.Len() {
			if !optionalParam(got) {
				return false
			}
			continue
		}
		want := y.At(i)
		if optionalParam(want) && !optionalParam(got) || !c.sendable(got.ParamType(), want.ParamType()) {
			return false
		}
	}
	switch ret := y.Return(); {
	case ret.IsNil():
		return true
	case ret.Kind() == KindVoid:
		return c.contains(c.known.voidOrNull, x.Return())
	case ret.Kind() == KindNever:
		return x.Return().Kind() == KindNever || c.accepting && c.strictMixed == NoStrictMixed && x.Return().Kind() == KindMixed
	default:
		return c.contains(ret, x.Return())
	}
}

func (c *Checker) sendable(taken, sent Type) bool {
	if c.strictMixed == StrictMixedAndTemplates && isFreeTemplate(taken) && sent.Kind() == KindMixed {
		return false
	}
	return c.contains(taken, sent)
}

func (a *Arena) bounded(callable, t Type) Type {
	return a.Map(t, func(atom Type) (Type, bool) {
		if atom.Kind() != KindTemplate {
			return Type{}, false
		}
		for own := range callable.Templates() {
			if sameTemplate(own, atom) {
				if bound := atom.Bound(); !bound.IsNil() {
					return a.Import(bound), true
				}
				return a.Mixed(MixedAny), true
			}
		}
		return atom, true
	})
}

func optionalParam(p Type) bool { return p.Optional() || p.Variadic() }

func lastVariadic(callable Type) bool {
	n := callable.Len()
	return n > 0 && callable.At(n-1).Variadic()
}

func paramAt(callable Type, i int) (Type, bool) {
	if i < callable.Len() {
		return callable.At(i), true
	}
	if lastVariadic(callable) {
		return callable.At(callable.Len() - 1), true
	}
	return Type{}, false
}

func holdsKind(t Type, k Kind) bool {
	for i := range t.NumAtoms() {
		if t.Atom(i).Kind() == k {
			return true
		}
	}
	return false
}
