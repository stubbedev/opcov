package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type acceptance uint8

const (
	acceptsAll acceptance = iota
	acceptsSome
	acceptsNone
)

func variadic(p ast.Param) symbols.Flags {
	if p.Variadic() {
		return symbols.Variadic
	}
	return 0
}

func isUnknown(t types.Type) bool {
	return t.IsNil() || t.Kind() == types.KindMixed
}

func isArray(t types.Type) bool {
	switch t.Kind() {
	case types.KindArray, types.KindList, types.KindShape:
		return true
	}
	return false
}

func plainMixed(t types.Type) bool {
	return t.Kind() == types.KindMixed && t.Mixed() == types.MixedAny && t.Subtracted().IsNil()
}

func isInt(t types.Type) bool { return t.Kind() == types.KindInt || t.Kind() == types.KindIntLit }

func isFloat(t types.Type) bool { return t.Kind() == types.KindFloat || t.Kind() == types.KindFloatLit }

func isNumber(t types.Type) bool { return isInt(t) || isFloat(t) }

func isScalar(t types.Type) bool {
	switch t.Kind() {
	case types.KindBool, types.KindTrue, types.KindFalse, types.KindClassString, types.KindClassStringLit:
		return true
	}
	return isNumber(t) || isString(t)
}

func (a *Analyzer) callableMisses(declared, atom types.Type) bool {
	if !opaqueCallable(atom) {
		return false
	}
	if a.strict&StrictMaybes == 0 {
		return a.allOf(declared, scalarOrNull) && !a.anyOf(declared, stringLike)
	}
	return a.allOf(declared, func(d types.Type) bool { return scalarOrNull(d) || atom.Form() == types.AnyCallable && onlyClosure(d) })
}

func scalarOrNull(t types.Type) bool { return isScalar(t) || t.Kind() == types.KindNull }

func isBoolLit(t types.Type) bool {
	return t.Kind() == types.KindTrue || t.Kind() == types.KindFalse
}

func stringLike(t types.Type) bool {
	return isString(t) || t.Kind() == types.KindClassString || t.Kind() == types.KindClassStringLit
}

func (a *Analyzer) allOf(t types.Type, test func(types.Type) bool) bool {
	if t.IsNil() {
		return false
	}
	for i := range t.NumAtoms() {
		if !test(t.Atom(i)) {
			return false
		}
	}
	return true
}

func (a *Analyzer) anyOf(t types.Type, test func(types.Type) bool) bool {
	for i := range t.NumAtoms() {
		if test(t.Atom(i)) {
			return true
		}
	}
	return false
}

func (a *Analyzer) filter(t types.Type, keep func(types.Type) bool) types.Type {
	if t.IsNil() {
		return t
	}
	if isUnknown(t) {
		return t
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range t.NumAtoms() {
		if atom := t.Atom(i); keep(atom) {
			a.typeBuf = append(a.typeBuf, atom)
		}
	}
	switch kept := len(a.typeBuf) - mark; {
	case kept == 0:
		return a.arena.Never()
	case kept == t.NumAtoms() && !t.Benevolent():
		return a.arena.Import(t)
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) unfolded(t types.Type) types.Type {
	if !a.anyOf(t, func(atom types.Type) bool { return atom.Kind() == types.KindRecursive }) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindRecursive {
			return atom, true
		}
		return a.arena.Unfold(atom), true
	})
}

func (a *Analyzer) without(t types.Type, k types.Kind) types.Type {
	return a.filter(t, func(atom types.Type) bool { return atom.Kind() != k })
}

func (a *Analyzer) readKey(array types.Type) types.Type {
	if a.infersAsPsalm() {
		return a.arena.KnownKey(array.Key())
	}
	return a.arena.ReadKey(array.Key())
}

func (a *Analyzer) keyValue(t types.Type) (types.Type, types.Type) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.addEntries(t)
	entries := len(a.typeBuf) - mark
	if entries == 0 {
		return a.arena.Never(), a.arena.Never()
	}
	key := a.arena.Union(a.entryColumn(mark, entries, entryKey)...)
	return key, a.arena.Widen(a.entryColumn(mark, entries, entryValue)...)
}

// iteratedValue is what keyValue gives beside the key, which it does not join.
func (a *Analyzer) iteratedValue(t types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.addEntries(t)
	entries := len(a.typeBuf) - mark
	if entries == 0 {
		return a.arena.Never()
	}
	return a.arena.Widen(a.entryColumn(mark, entries, entryValue)...)
}

// addEntries adds the keys and values of what is iterated to the buffer, as entryColumn
// takes them.
func (a *Analyzer) addEntries(t types.Type) {
	ar := a.arena
	pair := func(k, v types.Type) { a.typeBuf = append(a.typeBuf, types.Type{}, k, v) }
	for i := range t.NumAtoms() {
		atom := t.Atom(i)
		switch atom.Kind() {
		case types.KindArray:
			pair(a.readKey(atom), atom.Value())
		case types.KindIterable:
			pair(atom.Key(), atom.Value())
		case types.KindList:
			pair(ar.ListKey(atom), atom.Value())
		case types.KindShape:
			for j := range atom.Len() {
				item := atom.At(j)
				pair(item.Key(), item.Value())
			}
			if atom.Unsealed() {
				pair(ar.RestParams(atom))
			}
		case types.KindNamed:
			pair(a.traversed(atom))
		case types.KindRecursive:
			pair(a.keyValue(ar.Unfold(atom)))
		case types.KindIntersection:
			pair(a.intersectedPair(atom))
		case types.KindTemplate:
			pair(a.keyValue(a.orMixed(atom.Bound())))
		case types.KindNever:
			pair(atom, atom)
		default:
			pair(ar.Mixed(types.MixedAny), ar.Mixed(types.MixedAny))
		}
	}
}

func (a *Analyzer) intersectedPair(intersection types.Type) (types.Type, types.Type) {
	ar := a.arena
	for part := range intersection.Elems() {
		if !a.iterable(part) {
			continue
		}
		if isArray(part) && callableIntersection(intersection) {
			return a.keyValue(ar.CallableArray())
		}
		return a.keyValue(part)
	}
	return ar.Mixed(types.MixedAny), ar.Mixed(types.MixedAny)
}

func holdsCallable(t types.Type) bool { return callableKind(t) || callableIntersection(t) }

func callableIntersection(t types.Type) bool {
	return isIntersection(t) && anyPart(t, callableKind)
}

func (a *Analyzer) iterable(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindArray, types.KindIterable, types.KindList, types.KindShape:
		return true
	case types.KindRecursive:
		return a.allOf(a.arena.Unfold(atom), a.iterable)
	case types.KindIntersection:
		for part := range atom.Elems() {
			if a.iterable(part) {
				return true
			}
		}
	case types.KindNamed:
		_, ok := a.cb.Lift(a.arena, atom, token.TextTraversable)
		return ok
	}
	return false
}

func (a *Analyzer) traversed(named types.Type) (types.Type, types.Type) {
	key, value := a.arena.Mixed(types.MixedAny), a.arena.Mixed(types.MixedAny)
	lifted, ok := a.cb.Lift(a.arena, named, token.TextTraversable)
	switch {
	case ok && lifted.Len() >= 2:
		key, value = lifted.At(0), lifted.At(1)
	case ok && lifted.Len() == 1:
		value = lifted.At(0)
	}
	k, ok := a.classNamed(named.Class())
	if ok && k.Extends(token.TextDOMNamedNodeMap) {
		return a.arena.ExplicitMixed(), value
	}
	if ok && k.Extends(token.TextIteratorAggregate) {
		return a.aggregated(k, named, key, value)
	}
	if !isUnknown(key) && !isUnknown(value) || !ok || !k.Extends(token.TextIterator) {
		return key, value
	}
	if isUnknown(key) {
		key = a.declaredReturnOf(k, named, methodKey, key)
	}
	if isUnknown(value) {
		value = a.declaredReturnOf(k, named, methodCurrent, value)
	}
	return key, value
}

// aggregated gives what iterating an aggregate yields. PHP iterates what getIterator()
// returns, so one that the project declares counts before the arguments of a builtin parent.
func (a *Analyzer) aggregated(k codex.Class, named, key, value types.Type) (types.Type, types.Type) {
	look, ok := k.Method(methodGetIterator)
	if !ok || a.cb.Builtin(look.Declaring().File()) {
		return key, value
	}
	unknown := a.arena.ExplicitMixed()
	ownKey, ownValue := unknown, unknown
	if iterator := a.declaredReturnOf(k, named, methodGetIterator, unknown); a.allOf(iterator, a.isIterator) {
		ownKey, ownValue = a.keyValue(iterator)
	}
	stated := a.statesIterated(k)
	if isUnknown(ownKey) && (stated || isUnknown(key)) {
		ownKey = key
	}
	if isUnknown(ownValue) && (stated || isUnknown(value)) {
		ownValue = value
	}
	return ownKey, ownValue
}

func (a *Analyzer) isIterator(atom types.Type) bool {
	if atom.Kind() != types.KindNamed {
		return false
	}
	k, ok := a.classNamed(atom.Class())
	return ok && k.Extends(token.TextIterator)
}

// statesIterated tells whether the project states type arguments for a parent that is iterated.
func (a *Analyzer) statesIterated(k codex.Class) bool {
	if a.statesParentIterated(k.Decl()) {
		return true
	}
	for decl := range k.Ancestors() {
		if a.statesParentIterated(decl) {
			return true
		}
	}
	return false
}

func (a *Analyzer) statesParentIterated(decl codex.ClassLike) bool {
	if a.cb.Builtin(decl.File()) {
		return false
	}
	for h := range decl.Inherits() {
		if h.NumArgs() == 0 {
			continue
		}
		if parent, ok := a.classNamed(h.Name()); ok && parent.Extends(token.TextTraversable) {
			return true
		}
	}
	return false
}

func (a *Analyzer) declaredReturnOf(k codex.Class, receiver types.Type, method string, fallback types.Type) types.Type {
	look, ok := k.Method(method)
	if !ok {
		return fallback
	}
	if t := a.expand(a.bind(a.memberType(look), nil, callee{receiver: receiver, class: k})); !isUnknown(t) {
		return t
	}
	return fallback
}

const (
	methodKey     = "key"
	methodCurrent = "current"
)

func (a *Analyzer) iterate(t types.Type) (types.Type, types.Type) {
	switch {
	case t.IsNil():
		return types.Type{}, types.Type{}
	case isUnknown(t) && t.Explicit():
		return a.arena.ExplicitMixed(), a.arena.ExplicitMixed()
	case isUnknown(t):
		return a.arena.Mixed(types.MixedAny), a.arena.Mixed(types.MixedAny)
	}
	if iterable := a.filter(t, func(atom types.Type) bool { return a.iterable(atom) || isUnknown(atom) }); iterable.Kind() != types.KindNever {
		t = iterable
	}
	return a.keyValue(t)
}

func (a *Analyzer) accepts(declared, given types.Type) acceptance {
	if a.infersAsPsalm() && a.overfeedsItem(declared, given) {
		return acceptsNone
	}
	if a.infersAsPsalm() && !isUnknown(declared) && a.anyOf(given, mayRefuseArguments) {
		declared = a.expand(declared)
		others := a.filter(given, func(atom types.Type) bool { return !mayRefuseArguments(atom) || !overfeeds(declared, atom) })
		switch {
		case others == given:
		case others.Kind() == types.KindNever, a.acceptsNamed(declared, others) == acceptsNone:
			return acceptsNone
		default:
			return acceptsSome
		}
	}
	return a.acceptsNamed(declared, given)
}

func (a *Analyzer) overfeedsItem(declared, given types.Type) bool {
	if !a.anyOf(declared, isArray) || !a.anyOf(given, isArray) || !a.allOf(declared, func(atom types.Type) bool { return isArray(atom) || scalarOrNull(atom) }) {
		return false
	}
	_, wanted := a.keyValue(declared)
	if !a.anyOf(wanted, types.Type.HasSignature) {
		return false
	}
	_, items := a.keyValue(given)
	return a.anyOf(items, func(item types.Type) bool { return mayRefuseArguments(item) && overfeeds(wanted, item) })
}

func mayRefuseArguments(t types.Type) bool {
	return t.Kind() == types.KindCallable && t.Form() == types.AnyCallable && t.HasSignature() && (t.Len() == 0 || !t.At(t.Len()-1).Variadic())
}

func overfeeds(declared, callable types.Type) bool {
	for d := range declared.Atoms() {
		if !scalarOrNull(d) && (d.Kind() != types.KindCallable || !d.HasSignature() || d.Len() <= callable.Len()) {
			return false
		}
	}
	return true
}

func (a *Analyzer) acceptsNamed(declared, given types.Type) acceptance {
	if isUnknown(declared) || given.IsNil() {
		return acceptsAll
	}
	if a.uncheckedMixed(given) {
		if a.ruledOutOfMixed(declared, given) {
			return acceptsNone
		}
		return acceptsAll
	}
	if given.Benevolent() {
		for atom := range given.Atoms() {
			if a.accepts(declared, atom) == acceptsAll {
				return acceptsAll
			}
		}
	}
	declared = a.widestTemplates(a.expand(declared))
	given = a.widestTemplates(a.expand(given))
	given = a.withoutStaticInstances(given)
	if a.anyOf(declared, isVoid) {
		declared = a.arena.Union(declared, a.arena.Null())
	}
	if a.strict&StrictFloats == 0 {
		declared, given = a.widenFloats(declared), a.widenParamFloats(given)
	}
	declared = a.looseCallables(declared)
	if a.infersAsPsalm() && a.anyOf(declared, a.keyedByTemplate) {
		given = a.listsKeyedByInt(given)
	}
	if a.takesKeysForTemplate(declared, given) {
		return acceptsSome
	}
	if a.checkAccepts(declared, given) {
		return acceptsAll
	}
	if !a.anyOf(declared, callableKind) {
		given = a.withoutOpaqueCallableParts(given)
	}
	if a.strict&StrictNulls == 0 && given.IsUnion() && !isNull(declared) {
		given = a.without(given, types.KindNull)
	}
	fits, opaque, misses := 0, 0, 0
	for i := range given.NumAtoms() {
		if atom := given.Atom(i); plainArray(atom) && !a.plainArrayFits(declared, atom) || a.callableMisses(declared, atom) {
			misses++
		}
	}
	if a.strict&StrictMaybes == 0 && a.anyOf(given, func(atom types.Type) bool {
		return a.lenient(atom).Kind() == types.KindNever && !a.callableMisses(declared, atom) && (!plainArray(atom) || !a.allOf(declared, func(d types.Type) bool { return neverArray(d) || a.keyedApart(d, atom) }))
	}) {
		opaque++
	}
	for i := range given.NumAtoms() {
		lenient := a.lenient(given.Atom(i))
		for j := range lenient.NumAtoms() {
			atom := lenient.Atom(j)
			if atom.Kind() == types.KindNever {
				continue
			}
			switch a.atomAccepted(declared, atom, given.Atom(i)) {
			case acceptsAll:
				fits++
			case acceptsSome:
				opaque++
			case acceptsNone:
				if a.strict&StrictMaybes == 0 && atom != given.Atom(i) && a.maybeAccepted(declared, given.Atom(i)) {
					opaque++
					continue
				}
				if !given.IsUnion() || !a.absorbedMember(given, i) {
					misses++
				}
			}
		}
	}
	switch {
	case misses == 0 && opaque == 0:
		return acceptsAll
	case fits == 0 && opaque == 0:
		return acceptsNone
	}
	return acceptsSome
}

func (a *Analyzer) atomAccepted(declared, atom, given types.Type) acceptance {
	if a.anyOf(declared, holdsCallable) {
		if fit, named := a.nameAccepted(declared, atom, given); named {
			return fit
		}
	}
	accepted := a.checkAccepts(declared, atom)
	literal := !accepted && atom.Kind() == types.KindStringLit && a.anyOf(declared, callableString)
	callable := types.AlwaysTruthy
	if literal {
		callable = a.cb.NamesCallable(atom.Literal())
	}
	switch {
	case accepted, a.covered(declared, atom), a.implicitlyAccepted(declared, atom), a.withinLower(declared, atom), a.callableItemsFit(declared, atom, a.acceptsEvery, a.checkAccepts), a.acceptsUnionBound(declared, atom):
		return acceptsAll
	case literal && callable == types.MaybeTruthy && a.strict&StrictMaybes == 0:
		return acceptsSome
	case literal && callable != types.AlwaysTruthy:
		return acceptsNone
	case a.opaquelyAccepted(declared, atom), a.strict&StrictMaybes == 0 && a.maybeAccepted(declared, atom):
		return acceptsSome
	case atom.Oversized() && !a.infersAsPsalm() && a.maybeAccepted(declared, atom):
		return acceptsAll
	}
	return acceptsNone
}

func (a *Analyzer) acceptsUnionBound(declared, atom types.Type) bool {
	return isTemplate(atom) && atom.Bound().IsUnion() && a.accepts(declared, atom.Bound()) == acceptsAll
}

func (a *Analyzer) withoutOpaqueCallableParts(given types.Type) types.Type {
	return a.arena.Map(given, func(atom types.Type) (types.Type, bool) {
		if !isIntersection(atom) || !anyPart(atom, opaqueCallable) {
			return atom, true
		}
		mark := len(a.typeBuf)
		defer func() { a.typeBuf = a.typeBuf[:mark] }()
		for part := range atom.Elems() {
			switch {
			case opaqueCallable(part):
			case isArray(part):
				a.typeBuf = append(a.typeBuf, a.arena.CallableArray())
			default:
				a.typeBuf = append(a.typeBuf, part)
			}
		}
		switch parts := a.typeBuf[mark:]; len(parts) {
		case 0:
			return atom, true
		case 1:
			if !unboundTemplate(parts[0]) {
				return parts[0], true
			}
			return atom, true
		}
		return a.arena.Intersection(a.typeBuf[mark:]...), true
	})
}

func callableKind(t types.Type) bool { return t.Kind() == types.KindCallable }

func onlyClosure(t types.Type) bool {
	return callableKind(t) && t.Form() == types.Closure || plainClosure(t)
}

func opaqueCallable(t types.Type) bool { return t.Kind() == types.KindCallable && !t.HasSignature() }

func (a *Analyzer) withoutStaticInstances(t types.Type) types.Type {
	if !t.IsUnion() || !a.anyOf(t, isStaticObject) {
		return t
	}
	return a.filter(t, func(atom types.Type) bool {
		return !atom.Instance() || !a.anyOf(t, func(other types.Type) bool {
			return isStaticObject(other) && (strings.EqualFold(atom.Class(), other.Class()) || a.subclassOf(atom, other))
		})
	})
}

func isStaticObject(t types.Type) bool { return t.Kind() == types.KindNamed && t.Late() != types.Exact }

func (a *Analyzer) checkAccepts(declared, given types.Type) bool {
	return a.check.AcceptsStrictMixed(declared, given, a.strictMixed())
}

func (a *Analyzer) strictMixed() types.StrictMixed {
	switch {
	case a.strict&StrictImplicitMixed != 0 && a.infersAsPsalm():
		return types.StrictMixedAndTemplates
	case a.strict&StrictImplicitMixed != 0:
		return types.EveryStrictMixed
	case a.strict&StrictMixed != 0:
		return types.ExplicitStrictMixed
	}
	return types.NoStrictMixed
}

func (a *Analyzer) maybeAccepted(declared, given types.Type) bool {
	if isTemplate(given) && (given.Bound().IsUnion() || given.Bound().Kind() == types.KindObject) {
		return a.accepts(declared, given.Bound()) != acceptsNone
	}
	if narrowedTemplate(given) || opaqueCallable(given) || isIntersection(given) && anyPart(given, opaqueCallable) {
		return !a.check.Disjoint(declared, given)
	}
	called := given
	if named, ok := a.namedCallable(given); ok {
		called = named
	}
	return a.anyOf(declared, func(d types.Type) bool {
		switch d.Kind() {
		case types.KindTemplate:
			return !isTemplate(given) && a.accepts(d.Bound(), given) != acceptsNone
		case types.KindNamed:
			return given.Kind() == types.KindObject || a.maybeArguments(d, given)
		case types.KindIntersection:
			return given.Kind() == types.KindObject
		case types.KindObjectShape:
			return a.maybeShapedObject(d, given)
		case types.KindIntLit, types.KindTrue, types.KindFalse, types.KindNull, types.KindEnumCase:
			return false
		}
		switch {
		case d.Kind() == types.KindIterable && a.iterable(given), isArray(d) && isArray(given):
			return a.maybeIterated(d, given)
		case callableKind(d) && (given.Kind() == types.KindArray || given.Kind() == types.KindList):
			_, value := a.keyValue(given)
			return d.Form() != types.Closure && (isUnknown(value) || a.anyOf(value, stringLike))
		case given.Kind() == types.KindNamed && callableKind(d) && d.Form() != types.Closure:
			return a.maybeInvokable(given)
		case given.Kind() == types.KindNamed || given.Kind() == types.KindIntersection:
			return false
		case d.Kind() == types.KindCallable && called.Kind() == types.KindCallable && d.HasSignature() && called.HasSignature():
			return a.maybeCalled(d, called)
		}
		return !a.check.Disjoint(d, given)
	})
}

func (a *Analyzer) maybeIterated(declared, given types.Type) bool {
	if declared.NonEmpty() && types.IsEmptyShape(given) {
		return false
	}
	if declared.Kind() == types.KindShape && given.Kind() != types.KindShape {
		return a.maybeShaped(declared, given)
	}
	kd, vd := a.keyValue(declared)
	if declared.Kind() == types.KindList && given.Kind() == types.KindArray && !a.anyOf(given.Key(), a.maybeFirst) {
		return false
	}
	pair := func(key, value types.Type) bool {
		return a.accepts(kd, key) != acceptsNone && a.accepts(vd, value) != acceptsNone
	}
	if given.Kind() != types.KindShape {
		return pair(a.keyValue(given))
	}
	if declared.Kind() == types.KindShape {
		return a.maybeItems(declared, given)
	}
	for i := range given.Len() {
		if item := given.At(i); !pair(item.Key(), item.Value()) {
			return false
		}
	}
	return true
}

func (a *Analyzer) maybeFirst(key types.Type) bool {
	return !a.check.Disjoint(a.expand(key), a.arena.IntLit(0))
}

func (a *Analyzer) maybeItems(declared, given types.Type) bool {
	for want := range declared.Elems() {
		got, held := a.shapeItem(given, want.Key())
		switch {
		case held && a.accepts(want.Value(), got) == acceptsNone:
			return false
		case !held && !given.Unsealed() && !want.Optional():
			return false
		}
	}
	return true
}

func (a *Analyzer) maybeShaped(shape, given types.Type) bool {
	key, value := a.keyValue(given)
	for i := range shape.Len() {
		item := shape.At(i)
		if a.check.Disjoint(key, item.Key()) {
			if item.Optional() {
				continue
			}
			return false
		}
		if a.accepts(item.Value(), value) == acceptsNone {
			return false
		}
	}
	return true
}

func (a *Analyzer) maybeShapedObject(shape, object types.Type) bool {
	if !isObject(object) && object.Kind() != types.KindObjectShape {
		return false
	}
	for want := range shape.Elems() {
		name, _ := want.Key().StringValue()
		held := a.heldProperty(object, name)
		switch {
		case held.IsNil() && !want.Optional() && !a.mayHoldMore(object, name):
			return false
		case !held.IsNil() && a.accepts(want.Value(), held) == acceptsNone:
			return false
		}
	}
	return true
}

func (a *Analyzer) heldProperty(object types.Type, name string) types.Type {
	switch object.Kind() {
	case types.KindIntersection:
		for part := range object.Elems() {
			if held := a.heldProperty(part, name); !held.IsNil() {
				return held
			}
		}
	case types.KindNamed:
		held, _ := a.cb.Property(a.arena, object.Class(), name)
		return held
	}
	return shapeProperty(object, name)
}

func (a *Analyzer) mayHoldMore(object types.Type, name string) bool {
	switch object.Kind() {
	case types.KindObject:
		return true
	case types.KindIntersection:
		return anyPart(object, func(part types.Type) bool { return a.mayHoldMore(part, name) })
	case types.KindNamed:
		k, ok := a.classNamed(object.Class())
		if !ok || !a.lacksProperty(k) {
			return true
		}
		_, inaccessible := k.Property(name)
		return !inaccessible && !object.Instance() && !a.cb.Final(object.Class())
	}
	return false
}

func (a *Analyzer) maybeArguments(declared, given types.Type) bool {
	if declared.Len() == 0 || declared.Late() != types.Exact {
		return false
	}
	if given.Kind() == types.KindIntersection {
		for part := range given.Elems() {
			if !a.maybeArguments(declared, part) {
				return false
			}
		}
		return true
	}
	if given.Kind() != types.KindNamed {
		return false
	}
	lifted, ok := a.cb.Lift(a.arena, given, declared.Class())
	if !ok {
		return !given.Instance() && a.maybeSupertype(a.arena.Named(declared.Class(), types.Exact), given)
	}
	for i := range min(declared.Len(), lifted.Len()) {
		want, got := declared.At(i), lifted.At(i)
		switch a.cb.Variance(declared.Class(), i) {
		case types.Covariant:
			if !a.maybeSupertype(want, got) {
				return false
			}
		case types.Contravariant:
			if !a.maybeSupertype(got, want) {
				return false
			}
		default:
			if (a.accepts(want, got) != acceptsAll || a.accepts(got, want) != acceptsAll) && !a.check.BenevolentKey(want, got) {
				return false
			}
		}
	}
	return true
}

func (a *Analyzer) maybeSupertype(super, sub types.Type) bool {
	if a.anyOf(super, isTemplate) || a.anyOf(sub, isTemplate) {
		return a.accepts(super, sub) != acceptsNone
	}
	return !a.check.Disjoint(a.expand(super), a.expand(sub))
}

func (a *Analyzer) maybeCalled(declared, given types.Type) bool {
	if declared.Form() == types.Closure && given.Form() != types.Closure {
		return true
	}
	for i := declared.Len(); i < given.Len(); i++ {
		if !omittable(given.At(i)) {
			return false
		}
	}
	if a.accepts(declared.Return(), given.Return()) == acceptsNone {
		return false
	}
	for i := range min(declared.Len(), given.Len()) {
		if omittable(declared.At(i)) && !omittable(given.At(i)) || a.accepts(given.At(i).ParamType(), declared.At(i).ParamType()) == acceptsNone {
			return false
		}
	}
	return true
}

// ruledOutOfMixed tells whether a test left nothing of an unknown value that is declared, as
// is_string() does where it fails.
func (a *Analyzer) ruledOutOfMixed(declared, mixed types.Type) bool {
	subtracted := mixed.Subtracted()
	return !subtracted.IsNil() && a.check.Contains(subtracted, a.expand(declared))
}

func (a *Analyzer) uncheckedMixed(t types.Type) bool {
	return isUnknown(t) && (t.Untold() || a.flow.mixed.lost || a.strict&StrictMixed == 0 || !t.Explicit() && t.Mixed() != types.MixedFalsy && (a.strict&StrictImplicitMixed == 0 || t.IsNil()))
}

func (a *Analyzer) unknownWritten(t types.Type) bool {
	return a.uncheckedMixed(t) || a.infersAsPsalm() && isUnknown(t)
}

func (a *Analyzer) unknownResult(t types.Type) bool {
	return a.infersAsPsalm() && nonNullMixed(t)
}

func (a *Analyzer) withinLower(declared, atom types.Type) bool {
	return a.anyOf(declared, func(y types.Type) bool {
		if !isTemplate(y) {
			return false
		}
		lower := a.lowerBound(y)
		return !lower.IsNil() && a.check.Contains(lower, atom)
	})
}

func (a *Analyzer) opaquelyAccepted(declared, atom types.Type) bool {
	return a.anyOf(declared, func(y types.Type) bool {
		return isTemplate(y) && a.check.Contains(a.expand(a.orMixed(y.Bound())), atom)
	})
}

func (a *Analyzer) templateBounds(t types.Type) types.Type {
	if !a.anyOf(t, isTemplate) {
		return t
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range t.NumAtoms() {
		atom := t.Atom(i)
		if isTemplate(atom) {
			atom = a.orMixed(atom.Bound())
		}
		a.typeBuf = append(a.typeBuf, atom)
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func isTemplate(t types.Type) bool { return t.Kind() == types.KindTemplate }

func (a *Analyzer) covered(declared, atom types.Type) bool {
	if !declared.IsUnion() {
		return false
	}
	return a.check.AcceptsJointly(a.arena, declared, atom, a.strictMixed(), &a.cases)
}

func omittable(param types.Type) bool { return param.Optional() || param.Variadic() }

func (a *Analyzer) lenient(atom types.Type) types.Type {
	if a.uncheckedArray(atom) {
		return a.arena.Never()
	}
	return a.arena.Map(atom, a.lenientAtom)
}

func (a *Analyzer) uncheckedArray(t types.Type) bool {
	return plainArray(t) && a.uncheckedMixed(t.Value())
}

func (a *Analyzer) lenientAtom(atom types.Type) (types.Type, bool) {
	switch {
	case a.uncheckedMixed(atom), unboundTemplate(atom) && a.strict&StrictMixed == 0, unresolved(atom),
		a.strict&StrictMaybes == 0 && plainClosure(atom):
		return a.arena.Never(), true
	case isTemplate(atom), narrowedTemplate(atom):
		return atom, true
	case atom.Kind() == types.KindNamed && atom.Len() > 0:
		return a.lenientArgs(atom)
	case atom.Kind() == types.KindCallable:
		return a.arena.MapSignature(atom, sameType, a.lenientReturn), true
	case a.uncheckedArray(atom):
		return a.hollowed(atom), true
	}
	return types.Type{}, false
}

func (a *Analyzer) lenientArg(named, arg types.Type) types.Type {
	anyKey := !a.infersAsPsalm() || named.Instance()
	return a.arena.Map(arg, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() == types.KindArrayKey && anyKey || a.uncheckedArray(atom) {
			return a.arena.Never(), true
		}
		return a.lenientAtom(atom)
	})
}

func (a *Analyzer) lenientReturn(t types.Type) types.Type { return a.arena.Map(t, a.lenientAtom) }

func (a *Analyzer) hollowed(array types.Type) types.Type {
	never, size := a.arena.Never(), sizeOf(array.NonEmpty())
	switch array.Kind() {
	case types.KindList:
		return a.arena.List(never, size)
	case types.KindIterable:
		return a.arena.Iterable(never, never)
	}
	return a.arena.Array(never, never, size)
}

func (a *Analyzer) lenientArgs(named types.Type) (types.Type, bool) {
	changed := -1
	var first types.Type
	for i := range named.Len() {
		if arg := named.At(i); !isUnknown(arg) && !isTemplate(arg) {
			if l := a.lenientArg(named, arg); l != arg {
				changed, first = i, l
				break
			}
		}
	}
	if changed < 0 {
		return named, true
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range named.Len() {
		arg := named.At(i)
		switch {
		case i == changed:
			arg = first
		case i > changed && !isUnknown(arg) && !isTemplate(arg):
			arg = a.lenientArg(named, arg)
		}
		a.typeBuf = append(a.typeBuf, arg)
	}
	return a.arena.Named(named.Class(), named.Late(), a.typeBuf[mark:]...), true
}

func (a *Analyzer) withElems(t types.Type, build func([]types.Type) types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range t.Len() {
		a.typeBuf = append(a.typeBuf, t.At(i))
	}
	return build(a.typeBuf[mark:])
}

func (a *Analyzer) looseCallables(t types.Type) types.Type {
	return a.withParams(t, a.neverIfUnchecked)
}

func (a *Analyzer) withParams(t types.Type, param func(types.Type) types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindCallable || !atom.HasSignature() {
			return types.Type{}, false
		}
		return a.arena.MapSignature(atom, param, sameType), true
	})
}

func (a *Analyzer) neverIfUnchecked(t types.Type) types.Type {
	if a.uncheckedMixed(t) {
		return a.arena.Never()
	}
	return t
}

func (a *Analyzer) neverIfUnknown(t types.Type) types.Type {
	if isUnknown(t) {
		return a.arena.Never()
	}
	return t
}

func sameType(t types.Type) types.Type { return t }

func (a *Analyzer) openly(t types.Type) types.Type {
	if a.strict&StrictMixed == 0 {
		return t
	}
	return a.templatesAsMixed(t)
}

func (a *Analyzer) templatesAsMixed(t types.Type) types.Type {
	if !a.anyOf(t, unboundTemplate) {
		return t
	}
	return a.arena.ExplicitMixed()
}

func (a *Analyzer) unknownOperand(t types.Type) bool {
	return isUnknown(t) || a.anyOf(t, func(atom types.Type) bool {
		return unboundTemplate(atom) && isTemplate(atom) && !a.templateInScope(atom)
	})
}

func (a *Analyzer) templateInScope(template types.Type) bool {
	class, method, ok := strings.Cut(template.Owner(), token.TextDoubleColon)
	if ok {
		return a.fn.member != (codex.Member{}) && a.fn.class != (codex.Class{}) && strings.EqualFold(method, a.fn.member.Name())
	}
	if a.fn.class == (codex.Class{}) {
		return a.fn.member != (codex.Member{}) && strings.EqualFold(class, a.fn.member.Name())
	}
	_, ok = a.classNamed(class)
	return ok
}

func (a *Analyzer) operandType(t types.Type) types.Type {
	t = a.provenParts(t)
	if !a.anyOf(t, func(atom types.Type) bool { return isTemplate(atom) || unboundTemplate(atom) }) {
		return t
	}
	return a.expand(a.templateBounds(a.templatesAsMixed(t)))
}

func (a *Analyzer) provenParts(t types.Type) types.Type {
	if !a.anyOf(t, narrowedTemplate) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if narrowedTemplate(atom) {
			for part := range atom.Elems() {
				if part.Kind() != types.KindMixed && !unboundTemplate(part) {
					return part, true
				}
			}
		}
		return atom, true
	})
}

func (a *Analyzer) widestTemplates(t types.Type) types.Type {
	if !a.anyOf(t, func(atom types.Type) bool { return atom.Kind() == types.KindIntersection && unboundTemplate(atom) }) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindIntersection || !unboundTemplate(atom) {
			return atom, true
		}
		for part := range atom.Elems() {
			if isTemplate(part) {
				return part, true
			}
		}
		return atom, true
	})
}

func unboundTemplate(t types.Type) bool {
	if t.Kind() != types.KindIntersection {
		return isTemplate(t) && isUnknown(t.Bound())
	}
	for part := range t.Elems() {
		if part.Kind() != types.KindMixed && !unboundTemplate(part) {
			return false
		}
	}
	return true
}

func narrowedTemplate(t types.Type) bool {
	return isIntersection(t) && anyPart(t, unboundTemplate)
}

func plainClosure(t types.Type) bool {
	return t.Kind() == types.KindNamed && t.Len() == 0 && strings.EqualFold(t.Class(), token.TextClosure)
}

func unresolved(t types.Type) bool {
	return t.Kind() == types.KindClassConst || t.Kind() == types.KindAlias
}

func (a *Analyzer) plainArrayFits(declared, array types.Type) bool {
	traversable := array.Kind() == types.KindIterable && a.strict&StrictMaybes != 0
	return a.anyOf(declared, func(d types.Type) bool {
		switch d.Kind() {
		case types.KindIterable:
			return a.plainKeyFits(d.Key(), array)
		case types.KindCallable:
			return d.Form() != types.Closure && a.strict&StrictMaybes == 0
		case types.KindArray:
			return !traversable && (!d.NonEmpty() || array.NonEmpty()) && !a.keyedApart(d, array)
		case types.KindList:
			return array.Kind() == types.KindList && (!d.NonEmpty() || array.NonEmpty())
		case types.KindShape:
			return !traversable && !d.NonEmpty()
		}
		return isUnknown(d)
	})
}

func (a *Analyzer) keyedByTemplate(t types.Type) bool {
	return (t.Kind() == types.KindArray || t.Kind() == types.KindIterable) && isTemplate(t.Key())
}

func (a *Analyzer) listsKeyedByInt(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindList {
			return atom, true
		}
		size := types.MaybeEmpty
		if atom.NonEmpty() {
			size = types.NonEmptySize
		}
		return a.arena.Array(a.arena.Int(), atom.Value(), size), true
	})
}

func (a *Analyzer) takesKeysForTemplate(declared, given types.Type) bool {
	return given.IsUnion() && a.strict&StrictMaybes != 0 && a.anyOf(given, func(atom types.Type) bool {
		return atom.Kind() == types.KindArray && a.anyOf(atom.Key(), isTemplate)
	}) && a.anyOf(given, func(atom types.Type) bool {
		return atom.Kind() == types.KindArray && plainArray(atom) && !a.anyOf(declared, func(d types.Type) bool {
			if !a.iterable(d) {
				return isUnknown(d)
			}
			key, _ := a.keyValue(d)
			return a.accepts(key, a.arena.Union(a.arena.Int(), a.arena.String(0))) == acceptsAll
		})
	})
}

func (a *Analyzer) keyedApart(declared, list types.Type) bool {
	return declared.Kind() == types.KindArray && list.Kind() == types.KindList && !a.plainKeyFits(declared.Key(), list)
}

func neverArray(t types.Type) bool {
	return scalarOrNull(t) || isObject(t) || onlyClosure(t)
}

func (a *Analyzer) plainKeyFits(declared, array types.Type) bool {
	key, _ := a.keyValue(array)
	if array.Kind() == types.KindArray && isUnknown(key) {
		key = a.arena.ArrayKey()
	}
	switch a.accepts(declared, key) {
	case acceptsAll:
		return true
	case acceptsSome:
		return a.strict&StrictMaybes == 0
	}
	return false
}

func plainArray(t types.Type) bool {
	switch t.Kind() {
	case types.KindArray:
		return (t.Key().Kind() == types.KindArrayKey || isUnknown(t.Key())) && isUnknown(t.Value())
	case types.KindList, types.KindIterable:
		return isUnknown(t.Value())
	}
	return false
}

func (a *Analyzer) widenFloats(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindFloat:
			return a.arena.Union(a.arena.Int(), atom), true
		case types.KindNamed:
			return atom, true
		case types.KindCallable:
			return a.arena.MapSignature(atom, a.widenParamFloats, a.widenFloats), true
		}
		return types.Type{}, false
	})
}

func (a *Analyzer) widenParamFloats(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindCallable {
			return types.Type{}, false
		}
		return a.arena.MapSignature(atom, a.widenFloats, a.widenParamFloats), true
	})
}

func (a *Analyzer) acceptsEvery(declared, given types.Type) bool {
	return a.accepts(declared, given) == acceptsAll
}

type fitness func(declared, given types.Type) bool

func (a *Analyzer) callableItemsFit(declared, given types.Type, item, whole fitness) bool {
	if given.Kind() != types.KindShape {
		return false
	}
	return a.anyOf(declared, func(d types.Type) bool {
		if !isArray(d) && d.Kind() != types.KindIterable {
			return false
		}
		spec := given.Spec()
		named := false
		for i, held := range spec.Items {
			want := itemWanted(d, held.Key())
			if a.anyOf(want, func(w types.Type) bool { return callableKind(w) || isArray(w) }) && item(want, held.Value()) {
				spec.Items[i], named = a.arena.ShapeItem(held.Key(), want, held.Optional()), true
			}
		}
		return named && whole(d, a.arena.Shape(spec))
	})
}

func itemWanted(declared, key types.Type) types.Type {
	if declared.Kind() != types.KindShape {
		return declared.Value()
	}
	for item := range declared.Elems() {
		if types.Equal(item.Key(), key) {
			return item.Value()
		}
	}
	return types.Type{}
}

func callableString(t types.Type) bool {
	return t.Kind() == types.KindString && t.StringFlags()&types.CallableString != 0
}

type namedCallee struct {
	member codex.Member
	class  codex.Class
	look   codex.Lookup
	// object is the type of the object that is called itself, if one is.
	object types.Type
}

func (a *Analyzer) namedCallee(atom types.Type) (namedCallee, bool) {
	switch atom.Kind() {
	case types.KindStringLit:
		if class, method, ok := strings.Cut(atom.Literal(), token.TextDoubleColon); ok {
			return a.namedMethod(class, method)
		}
		fn, ok := a.functionSeen(atom.Literal())
		return namedCallee{member: fn}, ok
	case types.KindNamed:
		if a.invokableObject(atom) {
			callee, ok := a.namedMethod(atom.Class(), token.TextInvoke)
			callee.object = atom
			return callee, ok
		}
	case types.KindShape:
		target, method, ok := callableParts(atom)
		if !ok || method.Kind() != types.KindStringLit {
			return namedCallee{}, false
		}
		class, ok := pairedClass(target)
		if !ok {
			return namedCallee{}, false
		}
		k, ok := a.classNamed(class)
		if !ok {
			return namedCallee{}, false
		}
		if target.Kind() != types.KindClassString {
			k = a.reachedOn(k, method.Literal(), codex.Class.Method)
		}
		callee, ok := methodCallee(k, method.Literal())
		return callee, ok && (target.Kind() != types.KindClassString || callee.member.Flags()&symbols.Static != 0)
	}
	return namedCallee{}, false
}

func pairedClass(target types.Type) (string, bool) {
	if target.Kind() == types.KindClassString {
		target = target.Of()
	}
	if target.Kind() == types.KindTemplate {
		target = target.Bound()
	}
	return calledClass(target)
}

func (a *Analyzer) originCallee(callable types.Type) (namedCallee, bool) {
	if fn, ok := a.originFunction(callable); ok {
		return namedCallee{member: fn}, true
	}
	origin, ok := callable.Origin()
	if !ok || origin.Class == token.TextNone {
		return namedCallee{}, false
	}
	return a.namedMethod(origin.Class, origin.Function)
}

func (a *Analyzer) knownCallee(callable types.Type) (namedCallee, bool) {
	if c, ok := a.originCallee(callable); ok {
		return c, true
	}
	return a.namedCallee(callable)
}

func (a *Analyzer) namedMethod(class, method string) (namedCallee, bool) {
	k, ok := a.classNamed(class)
	if !ok {
		return namedCallee{}, false
	}
	return methodCallee(k, method)
}

func methodCallee(k codex.Class, method string) (namedCallee, bool) {
	look, ok := k.Method(method)
	if !ok {
		return namedCallee{}, false
	}
	return namedCallee{member: look.Member(), class: k, look: look}, true
}

func (a *Analyzer) namedCallable(atom types.Type) (types.Type, bool) {
	c, ok := a.namedCallee(atom)
	if !ok {
		return types.Type{}, false
	}
	return a.calleeCallable(c, types.CallableSpec{}), true
}

func (a *Analyzer) calleeParams(c namedCallee) []parameter {
	if c.class == (codex.Class{}) {
		return a.memberParams(c.member)
	}
	return a.lookupParams(c.class, c.look)
}

func (a *Analyzer) calleeCallable(c namedCallee, spec types.CallableSpec) types.Type {
	spec.Purity = documentedPurity(c.member)
	if c.class == (codex.Class{}) {
		return a.callableFrom(spec, a.calleeParams(c), a.expand(a.functionReturnType(c.member)))
	}
	on := callee{receiver: c.object, class: c.class}
	if spec.Origin != (types.CallableOrigin{}) {
		on.callable = a.firstClass()
	}
	if c.object.IsNil() {
		on.receiver = a.arena.Named(c.class.Name(), types.Exact)
		return a.callableFrom(spec, a.calleeParams(c), a.expand(a.bind(a.memberType(c.look), nil, on)))
	}
	mark := len(a.params)
	defer func() { a.params = a.params[:mark] }()
	for _, p := range a.calleeParams(c) {
		p.typ = a.bindArgument(p.typ, nil, on)
		a.params = append(a.params, p)
	}
	return a.callableFrom(spec, a.params[mark:], a.expand(a.bind(a.memberType(c.look), nil, on)))
}

func (c namedCallee) origin() types.CallableOrigin {
	if c.class == (codex.Class{}) {
		return types.CallableOrigin{Function: c.member.Name()}
	}
	return types.CallableOrigin{Class: c.class.Name(), Function: c.look.Name()}
}

func isConditional(t types.Type) bool { return t.Kind() == types.KindConditional }

func (a *Analyzer) implicitlyAccepted(declared, atom types.Type) bool {
	switch atom.Kind() {
	case types.KindNamed:
		return (a.anyOf(declared, isStringable) || !a.strictTypes && a.anyOf(declared, isPlainString)) && a.convertible(atom)
	case types.KindClassString:
		return anyObject(atom.Of()) && a.anyOf(declared, func(d types.Type) bool { return d.Kind() == types.KindClassString && anyObject(d.Of()) })
	case types.KindShape, types.KindArray, types.KindList:
		return a.features&FeatureSealShapes == 0 && a.anyOf(declared, func(d types.Type) bool {
			if !types.IsSealedShape(d) || d.IsList() {
				return false
			}
			if atom.Kind() == types.KindShape {
				return a.checkAccepts(d, a.keysOf(atom, d))
			}
			return a.itemsAccept(d, atom)
		})
	}
	return false
}

func (a *Analyzer) itemsAccept(shape, array types.Type) bool {
	key, value := a.keyValue(array)
	for item := range shape.Elems() {
		held := array.NonEmpty() && (types.Equal(key, item.Key()) || array.IsList() && isZeroLit(item.Key()))
		switch {
		case !held && !item.Optional():
			return false
		case !a.check.Contains(key, item.Key()):
		case !a.checkAccepts(item.Value(), value):
			return false
		}
	}
	return true
}

func (a *Analyzer) keysOf(given, declared types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range given.Len() {
		item := given.At(i)
		for j := range declared.Len() {
			if types.Equal(item.Key(), declared.At(j).Key()) {
				a.typeBuf = append(a.typeBuf, item)
				break
			}
		}
	}
	return a.arena.Shape(types.ShapeSpec{Items: a.typeBuf[mark:], List: given.IsList() && isList(a.typeBuf[mark:]), UnorderedKeys: true})
}

func isPlainString(t types.Type) bool { return t.Kind() == types.KindString && t.StringFlags() == 0 }

func (a *Analyzer) objectsAsText(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindNamed:
			if k, ok := a.classNamed(atom.Class()); ok {
				return a.declaredReturnOf(k, atom, token.TextToString, a.arena.String(0)), true
			}
		case types.KindIntersection:
			return a.intersectionAsText(atom), true
		case types.KindTemplate:
			if bound := a.expand(atom.Bound()); !isUnknown(bound) {
				return a.objectsAsText(bound), true
			}
			return a.arena.String(0), true
		}
		return atom, true
	})
}

func (a *Analyzer) intersectionAsText(intersection types.Type) types.Type {
	text := a.arena.String(0)
	for part := range intersection.Elems() {
		if held := a.objectsAsText(part); a.allOf(held, isString) {
			text = a.check.Intersect(a.arena, text, held)
		}
	}
	return text
}

func isStringable(t types.Type) bool {
	return t.Kind() == types.KindNamed && strings.EqualFold(t.Class(), token.TextStringable)
}

func (a *Analyzer) convertible(named types.Type) bool {
	k, ok := a.classNamed(named.Class())
	return ok && convertsItself(k)
}

func convertsItself(k codex.Class) bool {
	if k.Extends(token.TextStringable) {
		return true
	}
	_, ok := k.Method(token.TextToString)
	return ok
}

func isNamed(t types.Type) bool { return t.Kind() == types.KindNamed }

func isObject(t types.Type) bool {
	switch t.Kind() {
	case types.KindNamed, types.KindObject, types.KindIntersection:
		return true
	}
	return false
}

func isClassString(t types.Type) bool {
	return t.Kind() == types.KindClassString || t.Kind() == types.KindClassStringLit
}

func anyObject(t types.Type) bool {
	return t.IsNil() || t.Kind() == types.KindObject || isUnknown(t)
}
