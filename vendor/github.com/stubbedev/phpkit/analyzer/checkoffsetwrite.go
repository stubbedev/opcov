package analyzer

import (
	"math"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgOnlyFirstByte     = "nothing shows that %s is a single byte, and a string offset stores no more than that"
	msgMixedStringOffset = "%s stores a value of unknown type in a string"

	offsetSetKey   = 0
	offsetSetValue = 1
)

var offsetWriteCodes = codes(InvalidOffsetWrite, InvalidOffsetValue, InvalidArrayAccess)

type offsetFit uint8

const (
	offsetInaccessible offsetFit = iota
	offsetRejected
	offsetAccepted
)

func offsetFits(fits bool) offsetFit {
	if fits {
		return offsetAccepted
	}
	return offsetRejected
}

func (a *Analyzer) capturedByRef(e ast.Expr) bool {
	v, ok := root(e)
	if !ok {
		return false
	}
	name := ast.VariableName(a.src.Text, v)
	for _, use := range a.fn.head.uses.All() {
		if use.ByRef() && ast.VariableName(a.src.Text, use.Var()) == name {
			return true
		}
	}
	return false
}

func (a *Analyzer) writtenKey(container, key types.Type, d ast.ArrayDimFetch, s *scope) {
	if !a.reportedWithin(d.Span(), codes(MixedArrayOffset), d.Span()) {
		a.mixedKey(container, key, d, s)
	}
}

func (a *Analyzer) checkOffsetWrite(d ast.ArrayDimFetch, container, key, value types.Type, s *scope) {
	a.writtenKey(container, key, d, s)
	if d.Dim().IsNil() {
		a.appendedTo(container, d.Span())
	}
	if !d.Dim().IsNil() && (!isUnknown(key) || !a.capturedByRef(d.Expr())) && !a.reportedWithin(d.Span(), arrayKeyCodes, d.Dim().Span()) {
		a.arrayKey(container, key, d.Dim())
		a.provenKey(key, d.Dim().Span())
	}
	if !a.reports(offsetWriteCodes) {
		return
	}
	if a.reportedWithin(d.Span(), codes(NonExistentClass), d.Span()) || !isUnknown(container) && a.stopsAtUndeclared(container, d.Span(), s) {
		return
	}
	if a.writtenOffsetInaccessible(d, container, s) {
		a.misaccessed(InvalidArrayAccess, d, key, container)
	} else {
		a.checkWrittenKey(d, container, key)
		a.provenPosition(d, container, key)
		a.checkWrittenValue(d, container, value)
	}
	for {
		inner, ok := ast.As[ast.ArrayDimFetch](d.Array())
		if !ok || !rewritable(inner) {
			return
		}
		a.quiet++
		container = a.createdBy(inner.Array(), s).typ
		key = a.expr(inner.Dim(), s)
		a.quiet--
		if !a.writtenOffsetInaccessible(inner, container, s) {
			a.checkWrittenKey(inner, container, key)
		}
		d = inner
	}
}

func (a *Analyzer) checkFailedContainers(d ast.ArrayDimFetch, s *scope) {
	if a.strict&StrictImplicitMixed == 0 || !a.reports(codes(MixedArrayAccess)) {
		return
	}
	for {
		inner, ok := ast.As[ast.ArrayDimFetch](d.Array())
		if !ok || !rewritable(inner) {
			return
		}
		if a.offsetFails(inner, s) {
			a.quiet++
			key := a.expr(d.Dim(), s)
			a.quiet--
			a.misaccessed(MixedArrayAccess, d, key, a.arena.Mixed(types.MixedAny))
		}
		d = inner
	}
}

func (a *Analyzer) offsetFails(d ast.ArrayDimFetch, s *scope) bool {
	if d.Dim().IsNil() {
		return false
	}
	a.quiet++
	container, offset, held := a.createdBy(d.Array(), s).typ, a.expr(d.Dim(), s), a.createdBy(d.Expr(), s).typ
	a.quiet--
	switch {
	case !held.IsNil() && held.Kind() != types.KindNever:
		return false
	case container.Kind() == types.KindMixed:
		return true
	case container.IsNil():
		inner, nested := ast.As[ast.ArrayDimFetch](d.Array())
		return nested && a.offsetFails(inner, s)
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(container, a.typeBuf)
	return !slices.ContainsFunc(a.typeBuf[mark:], func(atom types.Type) bool { return !a.lacksElement(atom, offset) })
}

func (a *Analyzer) lacksElement(atom, offset types.Type) bool {
	switch {
	case stringLike(atom):
		return a.allOf(offset, neverInteger)
	case types.IsEmptyShape(atom), scalarOrNull(atom):
		return true
	case isArray(atom):
		key := a.arena.CastKey(offset)
		return a.allOf(key, literalKey) && !a.arrayMayHold(atom, key)
	case isObject(atom):
		return !a.offsetAccessible(atom)
	}
	return false
}

func (a *Analyzer) checkWrittenValue(d ast.ArrayDimFetch, container, value types.Type) {
	if isUnknown(value) && a.anyOf(container, isString) {
		a.breach(MixedStringOffsetAssignment, d.Span(), msgMixedStringOffset, d.Span().Text(a.src.Text))
	}
	if a.anyOf(container, isString) {
		a.provenByte(value, d.Span())
	}
	if !isUnknown(value) && a.rejectsWrite(container, func(atom types.Type) offsetFit { return a.valueFit(atom, value) }) {
		a.report(typed(InvalidOffsetValue, d.Span(), container.Describe(), value))
	}
}

// provenPosition reports a write to a string at what may be a position before its start: PHP
// warns and leaves the string as it is. It makes a string longer to write past the end. For what
// may be a number instead of a string it throws.
func (a *Analyzer) provenPosition(d ast.ArrayDimFetch, container, key types.Type) {
	if !a.reports(codes(UnprovenOffset)) {
		return
	}
	fromEnd := a.anyOf(key, mayCountFromEnd)
	for atom := range container.Atoms() {
		if numberOrText(atom) && a.anyOf(key, isInt) || fromEnd && isString(atom) && !a.startsAfter(atom, key) {
			a.breach(UnprovenOffset, d.Span(), msgUnprovenOffset, key, container)
			return
		}
	}
}

func mayCountFromEnd(key types.Type) bool { return isInt(key) && !nonNegative(key) }

// startsAfter tells whether a string is long enough for a position counted from its end.
func (a *Analyzer) startsAfter(text, key types.Type) bool {
	length := int64(0)
	switch {
	case text.Kind() == types.KindStringLit:
		length = int64(len(text.Literal()))
	case text.NonEmpty():
		length = 1
	}
	return a.allOf(key, func(atom types.Type) bool {
		within, bounded := intBounds(atom)
		return !bounded || within.HasMin && within.Min >= -length
	})
}

// provenByte reports what a string offset cannot store as it is: PHP throws for
// an empty string and drops all but the first byte of a longer one.
func (a *Analyzer) provenByte(value types.Type, at ast.Span) {
	value = a.orMixed(value)
	text := a.arena.ToString(value)
	if !a.allOf(text, nonEmptyText) {
		a.throwingEffect()
		a.provenCaught(a.arena.Named(token.TextError, types.Exact), at)
	}
	if !a.allOf(text, oneByte) {
		a.breach(UnprovenOffset, at, msgOnlyFirstByte, value)
	}
}

// onlyAssigned notes the Error that PHP throws where an offset of a string is anything but
// read or assigned to: unset, referred to, or worked out anew from what it holds.
func (a *Analyzer) onlyAssigned(target ast.Expr, s *scope) {
	d, ok := ast.As[ast.ArrayDimFetch](target)
	if !ok || d.Dim().IsNil() || a.fn.effects == nil && !a.reports(codes(UncaughtError)) {
		return
	}
	read := s
	if !repeatable(d.Array()) {
		read = a.clone(s)
		defer a.release(read)
	}
	if container := a.quietly(d.Array(), read).typ; container.IsNil() || !a.anyOf(container, isString) {
		return
	}
	thrown := a.arena.Named(token.TextError, types.Exact)
	a.throwingEffect()
	a.noteThrow(thrown, thrownImplicitly, target.Span())
	a.provenCaught(thrown, target.Span())
}

func (a *Analyzer) checkCoalescedOffsetValue(target ast.Expr, value types.Type, s *scope) {
	d, ok := ast.As[ast.ArrayDimFetch](target)
	if !ok || !a.reports(codes(InvalidOffsetValue)) || !rewritable(d) {
		return
	}
	a.quiet++
	container := a.expr(d.Array(), s)
	a.quiet--
	a.checkWrittenValue(d, container, value)
}

type compoundOffset struct {
	at             ast.Span
	container, key types.Type
}

func (a *Analyzer) compoundOffset(target ast.Expr, s *scope) (compoundOffset, bool) {
	d, ok := ast.As[ast.ArrayDimFetch](target)
	if !ok || d.Dim().IsNil() || !rewritable(d) || !a.reports(codes(InvalidOffsetWrite)) {
		return compoundOffset{}, false
	}
	a.quiet++
	o := compoundOffset{at: d.Span(), container: a.expr(d.Array(), s), key: a.arena.CastKey(a.expr(d.Dim(), s))}
	a.quiet--
	return o, !isUnknown(o.container) && !isUnknown(o.key)
}

func (a *Analyzer) checkCompoundContainer(o compoundOffset) {
	open := a.strict&StrictMixed != 0 && a.anyOf(o.container, unboundTemplate)
	if !open && !a.mayRefuseOffset(o.container) {
		return
	}
	if a.anyOf(o.container, func(atom types.Type) bool { return !unboundTemplate(atom) && a.mayHold(atom, o.key) }) {
		a.report(typed(InvalidOffsetWrite, o.at, o.key.Describe(), o.container))
	}
}

func appends(target ast.Expr) bool {
	d, ok := ast.As[ast.ArrayDimFetch](target)
	return ok && d.Dim().IsNil()
}

func (a *Analyzer) checkCompoundAppend(target ast.Expr, s *scope) {
	if !a.reports(codes(InvalidOffsetWrite)) {
		return
	}
	d := ast.Narrow[ast.ArrayDimFetch](target)
	a.quiet++
	container := a.expr(d.Array(), s)
	a.quiet--
	if isUnknown(container) && !a.uncheckedMixed(container) || !isUnknown(container) && a.refusesAppend(container) {
		a.report(typed(InvalidOffsetWrite, d.Span(), appendedOffset, container))
	}
}

func (a *Analyzer) refusesAppend(container types.Type) bool {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(container, a.typeBuf)
	refuses := func(atom types.Type) bool {
		if unboundTemplate(atom) {
			return a.strict&StrictMixed != 0
		}
		return isString(atom) || a.neverOffsetAccessible(atom)
	}
	if a.lenientUnion(container) {
		return !slices.ContainsFunc(a.typeBuf[mark:], func(atom types.Type) bool { return !refuses(atom) })
	}
	return slices.ContainsFunc(a.typeBuf[mark:], refuses)
}

func (a *Analyzer) mayRefuseOffset(container types.Type) bool {
	return a.strict&StrictMaybes != 0 && !container.Benevolent() &&
		a.anyOf(container, a.neverOffsetAccessible)
}

func (a *Analyzer) neverOffsetAccessible(atom types.Type) bool {
	return !a.offsetAccessible(atom) && !a.maybeOffsetAccessible(atom)
}

func (a *Analyzer) compoundOffsetMaybeHeld(o compoundOffset) bool {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(o.container, a.typeBuf)
	return slices.ContainsFunc(a.typeBuf[mark:], func(atom types.Type) bool { return a.arrayMayHold(atom, o.key) })
}

func (a *Analyzer) mayHold(atom, key types.Type) bool {
	switch {
	case isArray(atom):
		return a.arrayMayHold(atom, key)
	case isString(atom):
		return !a.allOf(key, neverInteger)
	case a.offsetAccessible(atom):
		return !isNull(atom) && a.keyFit(atom, func(fits func(types.Type) bool) bool { return a.keyWithin(key, fits) }) != offsetRejected
	}
	return a.maybeOffsetAccessible(atom)
}

func (a *Analyzer) arrayMayHold(atom, key types.Type) bool {
	switch atom.Kind() {
	case types.KindShape:
		if a.allOf(key, literalKey) {
			return a.shapePresence(atom, key) != absent
		}
		k, _ := a.keyValue(atom)
		return !a.check.Disjoint(k, key)
	case types.KindList:
		return !a.allOf(key, neverInteger) && a.listPresence(atom, key) != absent
	case types.KindArray:
		k, _ := a.keyValue(atom)
		return a.anyOf(key, func(atom types.Type) bool { return a.check.Contains(k, atom) })
	}
	return false
}

func (a *Analyzer) writtenOffsetInaccessible(d ast.ArrayDimFetch, container types.Type, s *scope) bool {
	if inner, nested := ast.As[ast.ArrayDimFetch](d.Array()); isUnknown(container) || nested && inner.Dim().IsNil() {
		return false
	}
	if _, known := a.pathType(d.Expr(), s); known {
		return false
	}
	return a.offsetInaccessible(container)
}

func (a *Analyzer) checkWrittenKey(d ast.ArrayDimFetch, container, key types.Type) {
	if d.Dim().IsNil() {
		key = a.arena.Null()
	}
	within := func(fits func(types.Type) bool) bool { return a.keyWithin(key, fits) }
	if !a.rejectsWrite(container, func(atom types.Type) offsetFit {
		if d.Dim().IsNil() && countedOut(atom) {
			return offsetRejected
		}
		return a.keyFit(atom, within)
	}) {
		return
	}
	a.throwingEffect()
	name := appendedOffset
	if !d.Dim().IsNil() {
		name = key.Describe()
	}
	a.report(typed(InvalidOffsetWrite, d.Span(), name, container))
}

// appendedTo notes the Error that PHP throws for an item without a key where the array may
// have the largest one. It is left to the report on the write where the array surely has it.
func (a *Analyzer) appendedTo(array types.Type, at ast.Span) {
	if array.IsNil() || !a.anyOf(array, a.mayBeCountedOut) {
		return
	}
	a.throwingEffect()
	thrown := a.arena.Named(token.TextError, types.Exact)
	a.noteThrow(thrown, thrownImplicitly, at)
	if a.anyOf(array, countedOut) {
		a.noteLeaving(thrown)
		return
	}
	a.provenCaught(thrown, at)
}

func (a *Analyzer) mayBeCountedOut(array types.Type) bool {
	if !isArray(array) || array.IsList() {
		return false
	}
	for item := range array.Elems() {
		if isLastKey(item.Key()) {
			return true
		}
	}
	key := array.Key()
	return !key.IsNil() && a.anyOf(key, isLastKey)
}

func isLastKey(key types.Type) bool {
	return key.Kind() == types.KindIntLit && key.IntValue() == math.MaxInt64
}

// countedOut tells whether an array has the largest key there is, after which PHP has none
// for an item that is appended and throws an Error.
func countedOut(array types.Type) bool {
	if !types.KeyedShape(array) {
		return false
	}
	for item := range array.Elems() {
		if isLastKey(item.Key()) && !item.Optional() {
			return true
		}
	}
	return false
}

func (a *Analyzer) rejectsWrite(container types.Type, fit func(types.Type) offsetFit) bool {
	if a.infersAsPsalm() {
		container = a.filter(container, func(atom types.Type) bool { return atom.Kind() != types.KindNamed })
	}
	if isUnknown(container) {
		return false
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(container, a.typeBuf)
	accepted, rejected := false, false
	for _, atom := range a.typeBuf[mark:] {
		switch fit(atom) {
		case offsetInaccessible:
			return false
		case offsetRejected:
			rejected = true
		case offsetAccepted:
			accepted = true
		}
	}
	return rejected && (!accepted || !a.lenientUnion(container))
}

func (a *Analyzer) lenientUnion(t types.Type) bool {
	return t.Benevolent() || a.strict&StrictMaybes == 0
}

func (a *Analyzer) keyFit(container types.Type, within func(fits func(types.Type) bool) bool) offsetFit {
	switch {
	case isArray(container), isNull(container):
		return offsetAccepted
	case isString(container), numberOrText(container):
		return offsetFits(within(func(key types.Type) bool { return isInt(key) || key.Kind() == types.KindArrayKey }))
	}
	return a.offsetSetFit(container, offsetSetKey, func(declared types.Type) bool {
		return within(func(atom types.Type) bool {
			return !a.nullableUnionTemplate(declared, atom) && a.check.Contains(declared, atom)
		})
	})
}

func (a *Analyzer) nullableUnionTemplate(declared, key types.Type) bool {
	if !isTemplate(key) || !declared.IsUnion() || !a.unionBounded(key) {
		return false
	}
	nullable, holds := false, false
	for atom := range declared.Atoms() {
		nullable = nullable || isNull(atom)
		holds = holds || isTemplate(atom) && atom.Name() == key.Name() && atom.Owner() == key.Owner()
	}
	return nullable && holds
}

func (a *Analyzer) unionBounded(template types.Type) bool {
	bound := template.Bound()
	return bound.Kind() == types.KindArrayKey || bound.Benevolent() || bound.IsUnion() && a.strict&StrictMaybes != 0
}

func (a *Analyzer) valueFit(container, value types.Type) offsetFit {
	if isArray(container) || isNull(container) || isString(container) {
		return offsetAccepted
	}
	return a.offsetSetFit(container, offsetSetValue, func(declared types.Type) bool {
		return a.allOf(value, func(atom types.Type) bool { return unboundTemplate(atom) || a.check.Contains(declared, atom) })
	})
}

func (a *Analyzer) offsetSetFit(container types.Type, parameter int, fits func(declared types.Type) bool) offsetFit {
	switch container.Kind() {
	case types.KindIntersection:
		best := offsetInaccessible
		for part := range container.Elems() {
			best = max(best, a.offsetSetFit(part, parameter, fits))
		}
		return best
	case types.KindNamed:
		k, ok := a.classNamed(container.Class())
		if !ok {
			return offsetInaccessible
		}
		if accessed, ok := a.arrayAccess(k); ok {
			k = accessed
		} else if !k.Extends(token.TextSimpleXMLElement) {
			return offsetInaccessible
		}
		look, ok := k.Method(methodOffsetSet)
		if !ok {
			return offsetInaccessible
		}
		params := a.lookupParams(k, look)
		if parameter >= len(params) {
			return offsetInaccessible
		}
		declared := a.expand(a.bind(params[parameter].typ, nil, callee{receiver: container, class: k}))
		return offsetFits(isUnknown(declared) || fits(declared))
	}
	return offsetInaccessible
}

func (a *Analyzer) keyWithin(key types.Type, fits func(types.Type) bool) bool {
	if a.uncheckedMixed(key) {
		return true
	}
	if a.strict&StrictNulls == 0 && key.IsUnion() && !fits(a.arena.Null()) {
		key = a.without(key, types.KindNull)
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range key.Atoms() {
		if concrete := a.concreteBound(atom); concrete && !fits(atom) {
			a.typeBuf = a.receivers(atom, a.typeBuf)
			continue
		}
		a.typeBuf = append(a.typeBuf, atom)
	}
	test := func(atom types.Type) bool { return unboundTemplate(atom) && a.strict&StrictMixed == 0 || fits(atom) }
	atoms := a.typeBuf[mark:]
	if a.lenientUnion(key) {
		return slices.ContainsFunc(atoms, test)
	}
	return !slices.ContainsFunc(atoms, func(atom types.Type) bool { return !test(atom) })
}

func (a *Analyzer) spoiledByWrite(d ast.ArrayDimFetch, container, key, value types.Type) bool {
	if d.Dim().IsNil() {
		key = a.arena.Null()
	}
	within := func(fits func(types.Type) bool) bool {
		return isUnknown(key) || a.allOf(key, func(atom types.Type) bool {
			return unboundTemplate(atom) || fits(atom) || a.concreteBound(atom) && a.allOf(atom.Bound(), fits)
		})
	}
	return a.anyOf(container, func(atom types.Type) bool {
		return a.keyFit(atom, within) == offsetRejected || !isUnknown(value) && a.valueFit(atom, value) == offsetRejected
	})
}
