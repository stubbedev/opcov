package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type valued struct {
	typ       types.Type
	native    types.Type
	overflows overflow
	// doubted tells that an unknown callee may have replaced the value.
	doubted bool
	// missable tells that the value was read from an item that may not be there, for which PHP
	// gives null.
	missable bool
	// yieldsMissable tells the same of what a closure gives when it is called.
	yieldsMissable bool
}

func certain(t types.Type) valued { return valued{typ: t, native: t} }

func documented(t types.Type) valued { return valued{typ: t} }

func normalized(t, native types.Type) valued {
	if types.Equal(t, native) {
		return certain(t)
	}
	return valued{typ: t, native: native}
}

// unknown tells whether nothing is known of a value.
func (v valued) unknown() bool {
	return isUnknown(v.typ) && (v.native.IsNil() || isUnknown(v.native))
}

func (v valued) certain() bool { return v.typ == v.native }

func (v valued) alike(other valued) bool {
	sameNative := v.native == other.native || !v.native.IsNil() && !other.native.IsNil() && types.Equal(v.native, other.native)
	return sameNative && types.Equal(v.typ, other.typ) && v.overflows == other.overflows && v.doubted == other.doubted && v.missable == other.missable && v.yieldsMissable == other.yieldsMissable
}

func (v valued) learned(t types.Type) valued {
	native := v.native
	if v.certain() {
		native = t
	}
	return valued{typ: t, native: native, overflows: v.overflows.of(t, native), doubted: v.doubted, missable: v.missable, yieldsMissable: v.yieldsMissable}
}

// onlyDoubts tells whether a value is the one before, but in doubt now.
func (v valued) onlyDoubts(before valued) bool {
	return v.doubted && !before.doubted && v.doubting(false) == before
}

func (v valued) each(derive func(types.Type) types.Type) valued {
	t := derive(v.typ)
	if v.certain() {
		return certain(t).overflowing(v.overflows).doubting(v.doubted).missing(v.missable).yielding(v.yieldsMissable)
	}
	return normalized(t, derive(v.native)).overflowing(v.overflows).doubting(v.doubted).missing(v.missable).yielding(v.yieldsMissable)
}

func (v valued) overflowing(overflows overflow) valued {
	v.overflows = overflows.of(v.typ, v.native)
	return v
}

func (v valued) doubting(doubted bool) valued {
	v.doubted = doubted
	return v
}

// missing notes whether the value may be null only for want of an item. A type that has null
// itself does not leave that open, unless null is all that is left.
func (v valued) missing(missable bool) valued {
	v.missable = missable && (v.typ.Kind() == types.KindNull || !hasNull(v.typ))
	return v
}

func (v valued) yielding(missable bool) valued {
	v.yieldsMissable = missable
	return v
}

func (v valued) with(other valued, combine func(x, y types.Type) types.Type) valued {
	if before, ok := v.beforeTest(other); ok {
		return before
	}
	if joined, ok := joinedMissable(v, other, combine); ok {
		return joined
	}
	joined, notes := valued{}, (v.overflows|other.overflows)&^keyedByTaken
	if v.overflows&other.overflows&takenFromDoubt == 0 {
		notes &^= takenFromDoubt
	}
	switch {
	case notes&takenFromKey != 0:
		joined, notes = v.joinedKeys(other, combine)
	case v.certain() && other.certain():
		joined = certain(combine(v.typ, other.typ))
	default:
		joined = normalized(combine(v.typ, other.typ), combinedKnown(v.native, other.native, combine))
	}
	return joined.overflowing(notes).doubting(v.doubted || other.doubted).missing(v.missesWith(other)).yielding(v.yieldsMissable || other.yieldsMissable)
}

func (a *Analyzer) unionOf(x, y types.Type) types.Type { return a.arena.Union(x, y) }

type decision struct {
	truth    types.Truth
	natively types.Truth
}

func (d decision) negated() decision { return decision{negate(d.truth), negate(d.natively)} }

func (a *Analyzer) decide(mark int, truth func() types.Truth) decision {
	d := certainly(truth())
	if d.truth == types.MaybeTruthy || !a.documentedSince(mark) {
		return d
	}
	a.flow.natively = true
	d.natively = truth()
	a.flow.natively = false
	return d
}

func certainly(truth types.Truth) decision { return decision{truth, truth} }

func (a *Analyzer) documentedSince(mark int) bool {
	for i := range a.flow.evaluated[mark:] {
		if ev := &a.flow.evaluated[mark+i]; !ev.certain() || ev.truth != ev.natively {
			return true
		}
	}
	return false
}

func (a *Analyzer) concluded(v valued, t types.Type, d decision) valued {
	switch d.truth {
	case undecided, types.MaybeTruthy:
		return v.learned(t)
	case d.natively:
		return certain(t)
	}
	return valued{typ: t, native: a.truthType(a.arena.Bool(), d.natively)}
}

type nativeSources struct {
	union          types.Type
	native         types.Type
	resolved       uint32
	declared       uint32
	known          uint32
	held           bool
	doubted        bool
	missable       bool
	yieldsMissable bool
	overflows      overflow
}

func heldSource(v valued) nativeSources {
	return nativeSources{native: v.native, held: true, overflows: v.overflows, doubted: v.doubted, missable: v.missable, yieldsMissable: v.yieldsMissable}
}

func (n nativeSources) declares(t types.Type) bool {
	return n.declared == n.resolved && types.Equal(t, n.union)
}

func (n nativeSources) common() types.Type {
	if n.held || n.known > 0 && n.known == n.resolved {
		return n.native
	}
	return types.Type{}
}

func (a *Analyzer) enterSources() nativeSources {
	outer := a.sources
	a.sources, a.sourced = nativeSources{}, nativeSources{}
	return outer
}

func (a *Analyzer) leaveSources(outer nativeSources) {
	if a.sourced.held {
		a.sources = nativeSources{union: a.sources.union, resolved: a.sources.resolved, declared: a.sources.declared, known: a.sources.known, native: a.sourced.native, held: true, overflows: a.sourced.overflows, doubted: a.sourced.doubted, missable: a.sourced.missable, yieldsMissable: a.sourced.yieldsMissable}
	}
	a.sourced, a.sources = a.sources, outer
}

func (a *Analyzer) takeSourced() nativeSources {
	taken := a.sourced
	a.sourced = nativeSources{}
	return taken
}

func (a *Analyzer) declareSource(native types.Type) { a.sourceDeclared(native, native) }

func (a *Analyzer) sourceDeclared(declared, native types.Type) {
	if !declared.IsNil() {
		a.sources.union = a.alongside(a.sources.union, declared, a.sources.declared)
		a.sources.declared++
	}
	if !native.IsNil() {
		a.sources.native = a.alongside(a.sources.native, native, a.sources.known)
		a.sources.known++
	}
}

func (a *Analyzer) alongside(union, next types.Type, joined uint32) types.Type {
	if joined == 0 {
		return next
	}
	return a.arena.Union(union, next)
}

func (a *Analyzer) outWritten(p parameter, out types.Type, c callee) valued {
	if a.builtin(c) && independent(p.written) {
		return certain(out)
	}
	return normalized(out, a.boundNative(p.native, nil, c))
}

func (a *Analyzer) returnedNatively(c callee, args []argument, returned types.Type, binds []bound) {
	declared := a.boundNative(a.nativeInClass(c), binds, c)
	if letsOverflowIn(declared) && returnsFromCallback(c) {
		a.sources.overflows |= calledOverflow(args)
	}
	native := declared
	if a.builtin(c) && c.class == (codex.Class{}) && independent(c.returns) {
		native = returned
	}
	a.sourceDeclared(declared, native)
}

// nativeInClass is the native return type in the class that is called: self in a trait
// names the class that uses it.
func (a *Analyzer) nativeInClass(c callee) types.Type {
	native := c.member.Native()
	if c.class == (codex.Class{}) || !a.anyOf(native, isNamed) {
		return native
	}
	if look, ok := c.class.MethodFrom(c.member); ok && look.Declaring().Kind() == symbols.Trait {
		return look.Native(a.arena)
	}
	return native
}

func independent(t types.Type) bool { return settled(t) && !types.HasTemplate(t) }

func (a *Analyzer) evaluate(e ast.Expr, s *scope) valued { return a.after(e, a.expr(e, s)) }

func (a *Analyzer) quietly(e ast.Expr, s *scope) valued {
	a.quiet++
	defer func() { a.quiet-- }()
	return a.evaluate(e, s)
}

func (a *Analyzer) after(e ast.Expr, t types.Type) valued {
	n := len(a.flow.evaluated)
	if e.IsNil() || n == 0 || a.flow.evaluated[n-1].id != e.ID() {
		return documented(t)
	}
	return a.flow.evaluated[n-1].valued
}

func (a *Analyzer) accessed(object ast.Expr, x access, s *scope) valued {
	a.quiet++
	defer func() { a.quiet-- }()
	on := a.quietlyApart(object, s)
	outer := a.enterSources()
	t := a.orMixed(a.onObjects(on.typ, false, object.Span(), x, s))
	a.leaveSources(outer)
	return normalized(t, a.fetchedNatively(on, x, a.takeSourced()))
}

func (a *Analyzer) heldAt(key string, s *scope) (types.Type, bool) {
	v, ok := s.get(key)
	if ok {
		a.sourced = heldSource(v.valued)
	}
	return v.typ, ok
}

func (a *Analyzer) mixedOr(v valued) valued { return v.each(a.orMixed) }

func (a *Analyzer) withoutNull(v valued) valued {
	return v.each(a.nonNull)
}

func (a *Analyzer) nonNull(t types.Type) types.Type {
	return a.check.Subtract(a.arena, t, a.arena.Null(), &a.cases)
}

func (a *Analyzer) truthy(t types.Type) types.Type {
	if t.IsNil() {
		return t
	}
	return a.check.Intersect(a.arena, t, a.arena.Mixed(types.MixedTruthy))
}

func (a *Analyzer) annotatedValue(name string, v valued) valued {
	if tag, ok := a.annotation(name); ok {
		return documented(tag)
	}
	return v
}

func (a *Analyzer) annotationHeld(tag written, s *scope) valued {
	held, _ := s.get(tag.variable)
	return normalized(tag.typ, held.native).overflowing(held.overflows & overflowsNatively)
}

func (a *Analyzer) storedIn(d offsetTarget, container, key, value valued) valued {
	container, keyed := a.keyedFor(container, key, value)
	t, overflows := a.stored(d, container.typ, key.typ, value.typ), container.overflows&^keyedByTaken|value.overflows&^(takenFromKey|keyedByTaken)|keyed
	switch {
	case container.certain() && key.certain() && value.certain():
		return certain(t).overflowing(overflows)
	case container.native.IsNil() && !container.certain():
		return documented(t).overflowing(overflows)
	}
	return normalized(t, a.stored(d, container.native, key.native, value.native)).overflowing(overflows)
}

func (a *Analyzer) containerForWrite(d ast.ArrayDimFetch, held valued, s *scope) valued {
	return held.each(func(t types.Type) types.Type { return a.heldForWrite(d, t, s) })
}

func (a *Analyzer) iterateValue(v valued) (valued, valued) {
	key, value := a.iterate(v.typ)
	if v.certain() {
		return v.given(certain(key), certain(value))
	}
	nativeKey, nativeValue := a.iterate(v.native)
	return v.given(normalized(key, nativeKey), normalized(value, nativeValue))
}

func (a *Analyzer) itemIteration(shape valued, item types.Type) iteration {
	key, value := certain(item.Key()), certain(item.Value())
	if !shape.certain() {
		key, value = a.nativeItem(shape.native, item)
	}
	key, value = shape.given(key, value)
	return iteration{key: key, value: value}
}

func (a *Analyzer) nativeItem(native, item types.Type) (key, value valued) {
	if native.Kind() == types.KindShape {
		if held, ok := a.shapeItem(native, item.Key()); ok {
			return certain(item.Key()), normalized(item.Value(), held)
		}
	}
	nativeKey, nativeValue := a.iterate(native)
	return normalized(item.Key(), nativeKey), normalized(item.Value(), nativeValue)
}

// given passes on to a key and an item what is known of the value they come from. Where all keys are
// strings, one such as "5" is an int for PHP; where ints are declared too, a string is one that a
// test left over.
func (v valued) given(key, value valued) (valued, valued) {
	switch {
	case v.overflows&keyedByTaken != 0:
		key = key.overflowing(takenFromKey)
		if !holdsInt(key.typ) {
			return key.doubting(v.doubted), value.overflowing(v.overflows).doubting(v.doubted)
		}
	case v.keyedByText(key.typ):
		key = key.overflowing(readAsKey)
	}
	return key.doubting(v.doubted), value.overflowing(v.overflows &^ keyedByTaken).doubting(v.doubted)
}

// onlyKeyText tells whether a key is always a string, of which some are an int for PHP.
func onlyKeyText(key types.Type) bool {
	text := false
	for atom := range key.Atoms() {
		if !isString(atom) {
			return false
		}
		text = text || mayBecomeInteger(atom)
	}
	return text
}

func (v valued) keyedByText(key types.Type) bool {
	if !onlyKeyText(key) {
		return false
	}
	for atom := range v.typ.Atoms() {
		if isArray(atom) || takesIterable(atom) {
			return true
		}
	}
	return false
}

func (a *Analyzer) evaluated(e ast.Expr, mark int) valued {
	ev, _ := a.evaluation(e, mark)
	return ev.valued
}

func (a *Analyzer) valueOf(e ast.Expr, t types.Type, sources nativeSources, mark int, s *scope) valued {
	if sources.held {
		return normalized(t, sources.native).overflowing(sources.overflows).doubting(sources.doubted).missing(sources.missable).yielding(sources.yieldsMissable)
	}
	if v, ok := ast.As[ast.Variable](e); ok {
		if held, ok := s.get(ast.VariableName(a.src.Text, v)); ok {
			if held.nothingKnown() {
				held.native = t
			}
			return normalized(t, held.native).overflowing(held.overflows).doubting(held.doubted).missing(held.missable || held.maybe && a.atFileLevel()).yielding(held.yieldsMissable)
		}
		return certain(t)
	}
	value := normalized(t, a.nativeOf(e, t, sources, mark, s)).doubting(sources.doubted).missing(!a.anyOf(t, isNull) && (sources.missable || a.readsMissable(e, mark)))
	if mayBeBeside(t) {
		value = value.overflowing(a.overflowsOf(e, mark) | sources.overflows)
	}
	if e.Kind() == ast.KindArray && integerDepth(t, outermostKeys) != noIntegerKeys {
		value = value.overflowing(value.overflows | a.keyedInLiteral(ast.Narrow[ast.Array](e), mark))
	}
	return value
}

func (a *Analyzer) nativeOf(e ast.Expr, t types.Type, sources nativeSources, mark int, s *scope) types.Type {
	switch e.Kind() {
	case ast.KindLiteral, ast.KindMagicConst, ast.KindNew, ast.KindClosure, ast.KindArrowFunction, ast.KindInstanceOf, ast.KindPrint, ast.KindExit, ast.KindThrow, ast.KindConstFetch, ast.KindStringPart:
		return t
	case ast.KindIsset, ast.KindEmpty:
		if a.documentedSince(mark) {
			return a.arena.Bool()
		}
		return t
	case ast.KindVariableVariable:
		if key, ok := a.dynamicKey(ast.Narrow[ast.VariableVariable](e)); ok {
			held, _ := s.get(key)
			return held.native
		}
		return t
	case ast.KindCall, ast.KindStaticCall, ast.KindStaticPropertyFetch:
		return a.sourcedNatively(e, t, sources, mark)
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](e)
		name, _ := codex.MemberName(m.Name(), a.src.Text)
		return a.chainedNatively(m.Object(), m.Nullsafe(), t, access{kind: methodAccess, name: name}, sources, mark)
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](e)
		name, _ := codex.PropertyName(p, a.src.Text)
		return a.chainedNatively(p.Object(), p.Nullsafe(), t, access{kind: propertyAccess, name: name}, sources, mark)
	case ast.KindBinary:
		if ast.Narrow[ast.Binary](e).Op() == token.Pipe && sources.resolved > 0 {
			return a.sourcedNatively(e, t, sources, mark)
		}
	case ast.KindYield, ast.KindYieldFrom, ast.KindInclude, ast.KindEval:
		return types.Type{}
	}
	if !a.documentedSince(mark) {
		return t
	}
	a.quiet++
	defer func() { a.quiet-- }()
	return a.composedNatively(e, t, sources, mark, s)
}

func (a *Analyzer) composedNatively(e ast.Expr, t types.Type, sources nativeSources, mark int, s *scope) types.Type {
	switch e.Kind() {
	case ast.KindAssign:
		return a.evaluated(ast.Narrow[ast.Assign](e).Value(), mark).native
	case ast.KindPostfix:
		return a.evaluated(ast.Narrow[ast.Postfix](e).Operand(), mark).native
	case ast.KindClone:
		return a.check.Intersect(a.arena, a.orMixed(a.evaluated(ast.Narrow[ast.Clone](e).Operand(), mark).native), a.arena.Object())
	case ast.KindCast:
		c := ast.Narrow[ast.Cast](e)
		return a.castTo(c.Token(), a.orMixed(a.evaluated(c.Operand(), mark).native))
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](e)
		return a.unaryResult(u.Op(), a.orMixed(a.evaluated(u.Operand(), mark).native))
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return a.nativeBinary(b.Op().Canonical(), b.Left(), b.Right(), t, mark)
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](e)
		array := a.evaluated(d.Array(), mark)
		switch {
		case array.native.IsNil():
			return types.Type{}
		case a.anyOf(array.native, isObject):
			return a.fetchedNatively(array, access{kind: methodAccess, name: methodOffsetGet}, sources)
		}
		return a.offsetValue(offsetSiteOf(d), array.native, a.evaluated(d.Dim(), mark).native)
	case ast.KindClassConstFetch:
		if fetchedOnVariable(e) {
			return a.classOfObject(a.evaluated(ast.Narrow[ast.ClassConstFetch](e).Class(), mark).native)
		}
		return t
	case ast.KindInterpolatedString:
		return a.interpolation(ast.Narrow[ast.InterpolatedString](e), func(part ast.Expr) types.Type { return a.evaluated(part, mark).native })
	case ast.KindArray:
		return a.arrayOf(ast.Narrow[ast.Array](e), s, a.nativelyFrom(mark))
	}
	return types.Type{}
}

func (a *Analyzer) nativelyFrom(mark int) func(ast.Expr) types.Type {
	evaluated := a.evaluationsInTurn(mark)
	return func(e ast.Expr) types.Type {
		ev, _ := evaluated(e)
		return ev.native
	}
}

func (a *Analyzer) nativeBinary(op token.Kind, left, right ast.Expr, result types.Type, mark int) types.Type {
	if !a.documentedSince(mark) {
		return result
	}
	l, r := a.evaluated(left, mark), a.evaluated(right, mark)
	switch op {
	case token.BooleanAnd, token.And, token.BooleanOr, token.Or:
		return a.arena.Bool()
	case token.Pipe:
		return types.Type{}
	case token.Coalesce:
		switch {
		case l.native.Kind() == types.KindNull, l.typ.IsNil() && types.Equal(result, r.typ):
			return r.native
		case l.native.IsNil():
			return types.Type{}
		case !a.anyOf(l.native, isNull) && !l.typ.IsNil() && types.Equal(result, l.typ):
			return l.native
		}
		return a.withoutNull(certain(l.native)).with(certain(a.orMixed(r.native)), a.either).native
	case token.Dot:
		return a.arena.Concat(a.orMixed(l.native), a.orMixed(r.native))
	}
	return a.operation(op, a.orMixed(l.native), a.orMixed(r.native))
}

func (a *Analyzer) sourcedNatively(e ast.Expr, t types.Type, sources nativeSources, mark int) types.Type {
	native := sources.common()
	if native.IsNil() && isUnknown(t) {
		return t
	}
	var class ast.Expr
	switch e.Kind() {
	case ast.KindCall:
		class = ast.Narrow[ast.Call](e).Callee()
	case ast.KindStaticCall:
		class = ast.Narrow[ast.StaticCall](e).Class()
	case ast.KindStaticPropertyFetch:
		class = ast.Narrow[ast.StaticPropertyFetch](e).Class()
	}
	if on, ok := a.evaluation(class, mark); ok && !on.certain() {
		return types.Type{}
	}
	return native
}

func (a *Analyzer) chainedNatively(object ast.Expr, nullsafe bool, t types.Type, x access, sources nativeSources, mark int) types.Type {
	on := a.evaluated(object, mark)
	native := a.fetchedNatively(on, x, sources)
	switch {
	case native.IsNil():
		if isUnknown(t) {
			return t
		}
		return native
	case a.anyOf(native, isNull):
		return native
	case nullsafe && !a.neverNull(on.native), a.anyOf(t, isNull) && nullsafeChain(object):
		return a.arena.Union(native, a.arena.Null())
	}
	return native
}

func nullsafeChain(e ast.Expr) bool {
	for pathable(e) && !nullsafe(e) {
		if e.Kind() == ast.KindArrayDimFetch {
			return false
		}
		e = inner(e)
	}
	return nullsafe(e)
}

func (a *Analyzer) fetchedNatively(on valued, x access, sources nativeSources) types.Type {
	if on.certain() {
		return sources.common()
	}
	if on.native.IsNil() {
		return types.Type{}
	}
	from := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:from] }()
	for i := range on.native.NumAtoms() {
		atom := on.native.Atom(i)
		if isNull(atom) {
			continue
		}
		native := a.memberNatively(atom, x)
		if native.IsNil() {
			return types.Type{}
		}
		a.typeBuf = append(a.typeBuf, native)
	}
	if len(a.typeBuf) == from {
		return types.Type{}
	}
	return a.arena.Union(a.typeBuf[from:]...)
}

func (a *Analyzer) memberNatively(receiver types.Type, x access) types.Type {
	if receiver.Kind() != types.KindNamed {
		return types.Type{}
	}
	k, ok := a.classNamed(receiver.Class())
	if !ok {
		return types.Type{}
	}
	if x.onObject() {
		k = a.reachedOn(k, x.name, x.finds())
	}
	look, ok := x.finds()(k, x.name)
	if !ok {
		return types.Type{}
	}
	return a.boundNative(look.Native(a.arena), nil, callee{receiver: receiver, class: k})
}
