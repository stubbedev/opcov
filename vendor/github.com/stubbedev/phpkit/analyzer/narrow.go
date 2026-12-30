package analyzer

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionCount          = "count"
	functionSizeof         = "sizeof"
	functionGettype        = "gettype"
	functionGetClass       = "get_class"
	functionGetCalledClass = "get_called_class"
	functionInArray        = "in_array"
	functionArrayKeyExists = "array_key_exists"
	functionArrayIsList    = "array_is_list"
	functionKeyExists      = "key_exists"
	functionMethodExists   = "method_exists"
	functionPropertyExists = "property_exists"
	functionIsCallable     = "is_callable"
	functionIsA            = "is_a"
	functionIsSubclassOf   = "is_subclass_of"
	functionArrayPop       = "array_pop"
	functionArrayShift     = "array_shift"
	functionArrayPush      = "array_push"
	functionArrayUnshift   = "array_unshift"
	functionIsNaN          = "is_nan"
	functionIsResource     = "is_resource"
	functionIsFinite       = "is_finite"
	functionIsInfinite     = "is_infinite"
	calledSuffix           = token.TextLeftParen + string(rune(token.CharRightParen))
	existsSuffix           = string(rune(guardMark))
	methodGuardBuffer      = 64
	heldOperands           = 16
	lateClassPath          = token.TextStatic + token.TextDoubleColon + token.TextClass
	typeNameNull           = "NULL"
	typeNameResource       = "resource"
	typeNameClosedResource = "resource (closed)"
	typeNameUnknown        = "unknown type"
	strictArgument         = 2
	inArrayNeedle          = "needle"
	inArrayHaystack        = "haystack"
	inArrayStrict          = "strict"
	testedClassArgument    = 1
	allowStringArgument    = 2
	absentKey              = "\\absent\\"
	openKey                = "\\open\\"
)

type narrowings struct{ depth, read int }

const narrowingsLimit = 1 << 11

// longestPath is the most steps of an expression that a key stands for.
const longestPath = 64

func (n *narrowings) enter() bool {
	if n.depth == 0 {
		n.read = 0
	}
	n.depth++
	n.read++
	return n.read <= narrowingsLimit
}

func (n *narrowings) leave() { n.depth-- }

func (a *Analyzer) narrow(cond ast.Expr, s *scope, truthy bool) {
	defer a.narrowing.leave()
	if a.narrowing.enter() {
		a.narrowEach(cond, s, truthy)
	}
}

func (a *Analyzer) narrowEach(cond ast.Expr, s *scope, truthy bool) {
	if !connects(cond) {
		a.narrowReleases(cond, s, truthy)
	}
	switch cond.Kind() {
	case ast.KindUnary:
		switch u := ast.Narrow[ast.Unary](cond); u.Op() {
		case token.Bang:
			a.narrow(u.Operand(), s, !truthy)
		case token.At:
			a.narrow(u.Operand(), s, truthy)
		default:
			a.narrowStepped(cond, a.truthiness(truthy), s)
		}
	case ast.KindPostfix:
		a.narrowStepped(cond, a.truthiness(truthy), s)
	case ast.KindCast:
		if castsToBool(cond) {
			a.narrow(ast.Narrow[ast.Cast](cond).Operand(), s, truthy)
		}
	case ast.KindBinary:
		a.narrowBinary(ast.Narrow[ast.Binary](cond), s, truthy)
	case ast.KindTernary:
		a.narrowTernary(ast.Narrow[ast.Ternary](cond), s, truthy)
	case ast.KindInstanceOf:
		a.narrowInstanceOf(ast.Narrow[ast.InstanceOf](cond), s, truthy)
	case ast.KindIsset:
		vars := ast.Narrow[ast.Isset](cond).Vars()
		if !truthy {
			s.exited = s.exited || a.allSet(vars, s)
			if vars.Len() == 1 && !s.exited {
				a.isNotSet(vars.At(0), s)
			}
			return
		}
		if a.primes() && a.oneUnset(vars, s) {
			s.exited = true
			return
		}
		for _, v := range vars.All() {
			a.isSet(v, s)
		}
	case ast.KindEmpty:
		operand := ast.Narrow[ast.Empty](cond).Operand()
		if truthy {
			if a.surelySet(operand, s) {
				a.narrow(operand, s, false)
			} else if a.atFileLevel() {
				a.define(operand, s)
			}
			return
		}
		if d, ok := ast.As[ast.ArrayDimFetch](operand); ok && !d.Dim().IsNil() && a.offsetAbsent(d, s) {
			return
		}
		a.isSet(operand, s)
		a.narrow(operand, s, true)
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		a.narrowCall(cond, s, truthy)
		if !a.narrowsArguments(cond) {
			a.narrowTruthiness(cond, s, truthy)
		}
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](cond)
		if a.mirrors(as) && !coalesces(as.Value()) {
			a.narrowAssigned(as.Value(), s, truthy)
		}
		if !a.outwritten[as.Target().ID()] {
			a.narrow(as.Target(), s, truthy)
		}
	case ast.KindVariable, ast.KindPropertyFetch, ast.KindStaticPropertyFetch, ast.KindConstFetch:
		a.narrowTruthiness(cond, s, truthy)
	case ast.KindArrayDimFetch:
		if !a.offsetAbsent(ast.Narrow[ast.ArrayDimFetch](cond), s) {
			a.narrowTruthiness(cond, s, truthy)
		}
	}
}

func (a *Analyzer) narrowAssigned(value ast.Expr, s *scope, truthy bool) {
	switch value.Kind() {
	case ast.KindStaticPropertyFetch:
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		a.narrowCall(value, s, truthy)
		if truthy {
			a.nullsafeReached(value, s, a.truthiness(truthy))
		}
	default:
		a.narrow(value, s, truthy)
	}
}

func (a *Analyzer) truthiness(truthy bool) refinement {
	kind := types.MixedFalsy
	if truthy {
		kind = types.MixedTruthy
	}
	return refinement{to: a.arena.Mixed(kind), exact: true}
}

func (a *Analyzer) offsetAbsent(d ast.ArrayDimFetch, s *scope) bool {
	a.quiet++
	array, key := a.expr(d.Array(), s), a.expr(d.Dim(), s)
	a.quiet--
	if array.IsNil() || key.IsNil() || isUnknown(array) {
		return false
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(array, a.typeBuf)
	return a.readOffsetPresence(a.typeBuf[mark:], key) == absent
}

func (a *Analyzer) narrowTruthiness(cond ast.Expr, s *scope, truthy bool) {
	r := a.truthiness(truthy)
	if truthy {
		a.nullsafeReached(cond, s, r)
	}
	a.refine(cond, s, r)
	if key, ok := a.pathOf(cond); ok {
		a.checksResources = a.checksResources || checksResource(key)
		a.when(s, key, truthy)
	} else if v, ok := ast.As[ast.Variable](cond); ok {
		a.when(s, ast.VariableName(a.src.Text, v), truthy)
	}
}

type refinement struct {
	to        types.Type
	native    types.Type
	removed   types.Type
	equal     types.Type
	unequal   types.Type
	size      int
	otherSize int
	leastSize int64
	exact     bool
}

func (r refinement) testsTruth() bool { return r.exact && r.to.Kind() == types.KindMixed }

func (a *Analyzer) refined(v valued, r refinement) valued {
	if v.missable {
		return a.refinedMissable(v, r)
	}
	natively := r
	if !r.native.IsNil() {
		natively.to = r.native
	}
	typedBy := func(t types.Type) types.Type { return a.refinedType(t, r) }
	contradicted := false
	if v.doubted && typedBy(v.typ).Kind() == types.KindNever {
		if a.quiet > 0 || v.typ.Kind() == types.KindNever {
			return v.each(typedBy)
		}
		held, ok := a.heldInstead(v, typedBy)
		if !ok {
			return v
		}
		v, contradicted = held, true
	}
	if v.overflows == inRange && natively.to == r.to {
		v = v.each(typedBy)
	} else {
		v = a.refinedBy(v, typedBy, func(t types.Type) types.Type { return a.refinedType(t, natively) })
	}
	if contradicted && types.Truthiness(v.typ) == types.AlwaysFalsy {
		v.overflows |= takenFromDoubt
	}
	return v
}

// heldInstead gives what a doubted value may be where what is known of it says that this is
// not reached: one more of its kind, or else anything, unless that tells nothing.
func (a *Analyzer) heldInstead(v valued, refined func(types.Type) types.Type) (valued, bool) {
	if general := v.each(a.arena.GeneralizeLessSpecific); refined(general.typ).Kind() != types.KindNever {
		return general, true
	}
	anything := a.anyWritten().doubting(true)
	return anything, !isUnknown(refined(anything.typ))
}

func (a *Analyzer) refinedType(t types.Type, r refinement) types.Type {
	switch {
	case r.size > 0:
		return a.sizedTo(t, r.size)
	case r.otherSize > 0:
		return a.sizedOtherThan(t, r.otherSize)
	case r.leastSize > 0:
		return a.sizedAtLeast(t, r.leastSize)
	case !r.equal.IsNil():
		return a.looselyEqualToAny(t, r.equal)
	case !r.unequal.IsNil():
		return a.looselyUnequalTo(t, r.unequal)
	case !r.removed.IsNil():
		if t.IsNil() {
			return t
		}
		return a.check.Subtract(a.arena, t, r.removed, &a.cases)
	case r.exact:
		if t.IsNil() {
			return t
		}
		return a.check.Intersect(a.arena, t, r.to)
	}
	return a.narrowTo(t, r.to)
}

func (a *Analyzer) refine(target ast.Expr, s *scope, r refinement) {
	if as, ok := ast.As[ast.Assign](target); ok {
		if a.mirrors(as) {
			a.refine(as.Value(), s, r)
		}
		if !a.outwritten[as.Target().ID()] {
			a.refine(as.Target(), s, r)
		}
		return
	}
	if c, ok := ast.As[ast.Binary](target); ok && a.refineCoalesced(c, s, r) {
		return
	}
	a.refineHeld(target, s, r)
	a.exclude(target, r.removed, s)
	a.excludeText(target, r.unequal, s)
}

func (a *Analyzer) refineHeld(target ast.Expr, s *scope, r refinement) {
	if key, ok := a.pathOf(target); ok {
		changed := a.refinedPath(target, key, s, r)
		if a.lateClassName(target) && changed.typ.Kind() == types.KindNever {
			return
		}
		if !changed.typ.IsNil() {
			a.guarded(s, s.narrowTested(key, changed), changed.typ)
			a.toldOfProperties(target, changed.typ, s, r)
		}
		d, ok := ast.As[ast.ArrayDimFetch](target)
		switch {
		case !ok || a.disjuncts > 0:
		case changed.typ.Kind() == types.KindNever && !r.removed.IsNil():
			a.excludeHolders(d, changed.native.Kind() == types.KindNever, s)
		default:
			a.refineContainer(d, changed, s)
		}
		return
	}
	v, ok := ast.As[ast.Variable](target)
	if !ok {
		return
	}
	name := ast.VariableName(a.src.Text, v)
	if a.atFileLevel() && name != token.TextThis {
		a.define(target, s)
	}
	i := s.find(name)
	if i < 0 || name == token.TextThis && s.vars.at(i).typ.IsNil() {
		return
	}
	s.vars.edit(i).maybe = false
	changed := a.refined(s.vars.at(i).valued, r)
	if changed.typ.IsNil() {
		return
	}
	if changed.typ != s.vars.at(i).typ {
		s.vars.edit(i).by = narrowedDirectly
	}
	s.learn(i, changed)
	a.settled(s, i, changed.typ)
}

// refinedPath takes a doubted value that a test contradicts for what it was doubted to be,
// and refines what the path is declared as.
func (a *Analyzer) refinedPath(target ast.Expr, key string, s *scope, r refinement) valued {
	held := a.quietlyApart(target, s)
	changed := a.refined(held, r)
	if isUnknown(held.typ) && (isUnknown(changed.typ) || r.testsTruth()) && a.throughUnknownCall(target, s) {
		return held
	}
	if !held.doubted || changed != held || a.refinedType(held.typ, r).Kind() != types.KindNever || s.find(key) < 0 {
		return changed
	}
	s.dropPath(key)
	return a.refined(a.quietlyApart(target, s), r)
}

// throughUnknownCall tells whether an unknown value is the result of a call or is read from a
// result that is unknown too. A test of it tells nothing of the next one: what runs between the
// two may change the result.
func (a *Analyzer) throughUnknownCall(unknown ast.Expr, s *scope) bool {
	for e := unknown; ; {
		switch {
		case isCall(e):
			return e.ID() == unknown.ID() || isUnknown(a.quietlyApart(e, s).typ)
		case e.Kind() == ast.KindArrayDimFetch:
			e = ast.Narrow[ast.ArrayDimFetch](e).Array()
		case e.Kind() == ast.KindPropertyFetch:
			e = ast.Narrow[ast.PropertyFetch](e).Object()
		default:
			return false
		}
	}
}

func (a *Analyzer) settled(s *scope, at int, t types.Type) {
	a.guarded(s, at, t)
	if s.linked || !s.vars.names.tells(at) {
		return
	}
	name := s.vars.at(at).name
	switch types.Truthiness(t) {
	case types.AlwaysTruthy:
		a.when(s, name, true)
	case types.AlwaysFalsy:
		a.when(s, name, false)
	}
}

func (a *Analyzer) learnedFrom(s *scope, i int, learned valued) {
	before, t := *s.vars.at(i), learned.typ
	s.vars.edit(i).maybe = false
	s.learn(i, learned)
	if before.maybe || !before.typ.IsNil() && !t.IsNil() && !a.check.Contains(t, before.typ) {
		s.vars.edit(i).implied()
		a.settled(s, i, t)
	}
}

func (a *Analyzer) excludeHolders(d ast.ArrayDimFetch, natively bool, s *scope) {
	container, key := a.quietly(d.Array(), s), a.quietly(d.Dim(), s).typ
	if isUnknown(container.typ) || !a.anyOf(container.typ, isArray) {
		return
	}
	lacking := func(t types.Type) types.Type {
		return a.filter(t, func(atom types.Type) bool {
			return !literalKey(key) && (!isArray(atom) || !atom.NonEmpty())
		})
	}
	r := refinement{exact: true, to: lacking(container.typ), native: container.native}
	if natively || container.certain() {
		r.native = r.to
	}
	a.refine(d.Array(), s, r)
}

func (a *Analyzer) refineContainer(d ast.ArrayDimFetch, value valued, s *scope) {
	container, key := a.quietly(d.Array(), s), a.arena.CastKey(a.quietly(d.Dim(), s).typ)
	if key.IsNil() || isUnknown(container.typ) || !a.anyOf(container.typ, mayBeArray) {
		return
	}
	if !a.allOf(key, isInt) && !a.allOf(key, stringLike) && !a.neverNull(value.typ) {
		return
	}
	literal := literalKey(key)
	if literal && !value.typ.IsNil() {
		a.rememberLiteral(d, key, value, s)
	}
	if !a.allOf(container.typ, isArray) {
		containers := a.offsetContainers(!a.allOf(key, stringLike))
		holders := value.each(func(held types.Type) types.Type {
			if !literal || held.IsNil() || a.anyOf(held, isUnknown) {
				return containers
			}
			return a.filter(containers, func(atom types.Type) bool { return a.mayHoldAt(atom, key, held) })
		})
		a.refine(d.Array(), s, refinement{to: holders.typ, native: holders.native, exact: true})
		if value.typ.IsNil() {
			return
		}
		container = a.quietly(d.Array(), s)
		if !a.allOf(container.typ, isArray) {
			return
		}
	}
	if !literal {
		return
	}
	if a.allOf(container.typ, generalArray) {
		defer a.refineNonEmpty(d.Array(), s)
	}
	if value.typ.IsNil() {
		return
	}
	held := container.with(value, func(array, item types.Type) types.Type { return a.withItemAt(array, key, item) })
	if held.typ.Kind() != types.KindNever && !types.Equal(held.typ, container.typ) {
		if held.native.IsNil() {
			held.native = container.native
		}
		a.refine(d.Array(), s, refinement{to: held.typ, native: held.native, exact: true})
	}
}

func (a *Analyzer) withItemAt(array, key, item types.Type) types.Type {
	held := a.filter(array, func(atom types.Type) bool { return a.mayHoldAt(atom, key, item) })
	return a.arena.Map(held, func(atom types.Type) (types.Type, bool) { return a.holdingAt(atom, key, item) })
}

func (a *Analyzer) holdingAt(shape, key, value types.Type) (types.Type, bool) {
	if shape.Kind() != types.KindShape {
		return shape, true
	}
	if a.restHolds(shape, key) {
		return a.arena.WithItem(shape, key, a.check.Intersect(a.arena, a.orMixed(shape.Value()), value)), true
	}
	return a.withItems(shape, func(item types.Type) types.Type {
		if !types.Equal(item.Key(), key) {
			return item
		}
		mayLack := a.infersAsPsalm() && item.Optional() && a.anyOf(value, isNull)
		return a.arena.ShapeItem(key, a.check.Intersect(a.arena, item.Value(), value), mayLack)
	})
}

func generalArray(atom types.Type) bool {
	return atom.Kind() == types.KindArray || atom.Kind() == types.KindList
}

func (a *Analyzer) comparedOffset(side ast.Expr, s *scope) {
	d, ok := ast.As[ast.ArrayDimFetch](side)
	if !ok || !a.narrowable(side) {
		return
	}
	a.refineContainer(d, valued{}, s)
	a.rememberUnknown(side, s)
}

func (a *Analyzer) equalOffset(side, other ast.Expr, s *scope) {
	if side = assigned(side); side.Kind() != ast.KindArrayDimFetch || !a.narrowable(side) {
		return
	}
	a.quiet++
	value := a.expr(other, s)
	a.quiet--
	if literal(value) {
		a.rememberUnknown(side, s)
	}
}

func (a *Analyzer) rememberUnknown(side ast.Expr, s *scope) {
	key, ok := a.pathOf(side)
	if !ok || s.find(key) >= 0 {
		return
	}
	if value := a.quietly(side, s); isUnknown(value.typ) {
		s.narrowTested(key, a.mixedOr(value))
	}
}

func (a *Analyzer) mayHoldAt(shape, key, value types.Type) bool {
	switch {
	case stringLike(shape):
		return a.anyOf(value, func(atom types.Type) bool { return stringLike(atom) || isUnknown(atom) })
	case shape.Kind() == types.KindNull:
		return a.anyOf(value, func(atom types.Type) bool { return atom.Kind() == types.KindNull || isUnknown(atom) })
	case generalArray(shape):
		_, held := a.keyValue(shape)
		return isUnknown(held) || a.leavesOut(shape, key) && a.anyOf(value, isNull) || !a.check.Disjoint(held, value)
	}
	if shape.Kind() != types.KindShape || shape.Unsealed() {
		return true
	}
	for i := range shape.Len() {
		if item := shape.At(i); types.Equal(item.Key(), key) {
			return item.Optional() || !a.check.Disjoint(item.Value(), value)
		}
	}
	return true
}

func (a *Analyzer) offsetContainers(intKey bool) types.Type {
	ar := a.arena
	accessible := ar.Union(ar.MixedArray(types.MaybeEmpty), ar.Named(token.TextArrayAccess, types.Exact), ar.Null())
	if intKey {
		return ar.Union(accessible, ar.String(0))
	}
	return accessible
}

func mayBeArray(t types.Type) bool {
	switch t.Kind() {
	case types.KindCallable, types.KindIterable:
		return true
	}
	return isArray(t)
}

func (a *Analyzer) isSet(e ast.Expr, s *scope) {
	if v, ok := ast.As[ast.Variable](e); ok && !a.infersAsPsalm() && a.presenceOf(ast.VariableName(a.src.Text, v), s) == absent {
		return
	}
	a.define(e, s)
	if d, ok := ast.As[ast.ArrayDimFetch](e); ok && !d.Dim().IsNil() {
		a.quiet++
		offset := a.expr(d.Dim(), s)
		a.quiet--
		a.requireKey(d.Array(), offset, s)
		a.narrowOffset(d, offset, s)
		a.findsKey(e, s)
	}
	null := a.arena.Null()
	if shortCircuits(e) {
		a.nullsafeReached(e, s, refinement{removed: null})
		return
	}
	named := a.infersAsPsalm()
	for ; steady(e); e = inner(e) {
		key := a.pathKey(e)
		current := a.quietlyApart(e, s)
		present := a.refined(current.each(a.orMixed), refinement{removed: null})
		named = named && a.namesItem(e, s)
		untracked := named && isUnknown(present.typ) && a.itemOfUnknownItem(e, s)
		a.guarded(s, s.narrowPresent(key, present), present.typ)
		if untracked {
			s.untrack(key)
		}
		if d, ok := ast.As[ast.ArrayDimFetch](e); ok {
			general := a.allOf(a.quietly(d.Array(), s).typ, generalArray)
			a.refineContainer(d, present, s)
			if general {
				a.refineNonEmpty(d.Array(), s)
			}
		}
		a.holdsProperty(e, s)
	}
	if v, ok := ast.As[ast.Variable](e); ok {
		a.define(v.Expr(), s)
		a.refine(e, s, refinement{removed: null})
	}
}

func constantArguments(list ast.ArgList) bool {
	if list.RestPlaceholder() {
		return false
	}
	for _, arg := range list.Args().All() {
		if arg.Unpack() || !constant(arg.Value()) && !pure(arg.Value()) {
			return false
		}
	}
	return true
}

func inner(e ast.Expr) ast.Expr {
	switch e.Kind() {
	case ast.KindPropertyFetch:
		return ast.Narrow[ast.PropertyFetch](e).Object()
	case ast.KindMethodCall:
		return ast.Narrow[ast.MethodCall](e).Object()
	case ast.KindArrayDimFetch:
		return ast.Narrow[ast.ArrayDimFetch](e).Array()
	}
	return ast.Expr{}
}

func (a *Analyzer) define(e ast.Expr, s *scope) {
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return
	}
	name := ast.VariableName(a.src.Text, v)
	if i := s.find(name); i >= 0 {
		s.vars.edit(i).maybe = false
		return
	}
	if superglobals[name] {
		return
	}
	s.set(name, certain(a.arena.Mixed(types.MixedAny)))
}

func coalesces(e ast.Expr) bool {
	b, ok := ast.As[ast.Binary](e)
	return ok && b.Op() == token.Coalesce
}

func (a *Analyzer) mirrors(as ast.Assign) bool {
	target := strings.TrimPrefix(as.Target().Span().Text(a.src.Text), token.TextVariablePrefix)
	return as.Op() == token.Equals && !as.ByRef() && !indexedBy(as.Value().Span().Text(a.src.Text), target)
}

// valueOf gives what an assignment assigns, and any other expression as it is.
func valueOf(e ast.Expr) ast.Expr {
	if as, ok := ast.As[ast.Assign](e); ok && as.Op() == token.Equals {
		return as.Value()
	}
	return e
}

func assigned(e ast.Expr) ast.Expr {
	if as, ok := ast.As[ast.Assign](e); ok {
		return as.Target()
	}
	return e
}

func (a *Analyzer) narrowable(e ast.Expr) bool {
	_, path := a.pathOf(e)
	return path || e.Kind() == ast.KindVariable
}

func (a *Analyzer) refinable(e ast.Expr) bool {
	if c, ok := ast.As[ast.Binary](e); ok && c.Op() == token.Coalesce {
		return a.narrowable(c.Left())
	}
	return a.narrowable(e)
}

func (a *Analyzer) lateClassName(e ast.Expr) bool {
	c, ok := ast.As[ast.ClassConstFetch](e)
	return ok && a.lateConstant(e) && strings.EqualFold(c.Name().Span().Text(a.src.Text), token.TextClass)
}

// lateConstant tells whether e is a constant of static, which a subclass may give
// another value but no statement can.
func (a *Analyzer) lateConstant(e ast.Expr) bool {
	c, ok := ast.As[ast.ClassConstFetch](e)
	return ok && c.Name().Kind() == ast.KindIdentifierExpr && strings.EqualFold(c.Class().Span().Text(a.src.Text), token.TextStatic)
}

func (a *Analyzer) pathOf(e ast.Expr) (string, bool) {
	if e.Kind() == ast.KindConstFetch {
		return a.constantPath(ast.Narrow[ast.ConstFetch](e))
	}
	if !a.recallable(e) {
		return token.TextNone, false
	}
	return a.pathKey(e), true
}

func (a *Analyzer) recallable(e ast.Expr) bool {
	return (pathable(e) || a.lateConstant(e)) && a.repeats(e) && (!a.infersAsPsalm() || !a.throughDynamicName(e))
}

func (a *Analyzer) throughDynamicName(e ast.Expr) bool {
	for ; !e.IsNil(); e = inner(e) {
		switch e.Kind() {
		case ast.KindPropertyFetch:
			name := ast.Narrow[ast.PropertyFetch](e).Name()
			_, written := codex.MemberName(name, a.src.Text)
			if _, quoted := ast.StringValue(name, a.src.Text); !written && !quoted {
				return true
			}
		case ast.KindStaticPropertyFetch:
			return ast.Narrow[ast.StaticPropertyFetch](e).Name().Kind() != ast.KindVariable
		}
	}
	return false
}

func (a *Analyzer) pathHeldIn(e ast.Expr, s *scope) bool {
	a.keyBuf = a.appendPath(a.keyBuf[:0], e)
	return s.holdsPath(a.keyBuf)
}

func (a *Analyzer) repeats(e ast.Expr) bool {
	c, ok := ast.As[ast.Call](e)
	if !ok {
		return true
	}
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		return false
	}
	fn, _, found := a.function(fetch.Name())
	return found && fn.Doc()&codex.Impure == 0 && (fn.Doc()&codex.Pure != 0 || !a.cb.Builtin(fn.File()))
}

func (a *Analyzer) quietlyApart(e ast.Expr, s *scope) valued {
	if !throughCall(e) {
		return a.quietly(e, s)
	}
	return a.onBranch(e, s)
}

func (a *Analyzer) onBranch(e ast.Expr, s *scope) valued {
	branch := a.clone(s)
	defer a.release(branch)
	return a.quietly(e, branch)
}

func (a *Analyzer) fallbackType(c ast.Binary, s *scope) types.Type {
	if right := c.Right(); constant(right) || right.Kind() == ast.KindVariable {
		return a.quietly(right, s).typ
	}
	return a.onBranch(c.Right(), s).typ
}

func throughCall(e ast.Expr) bool {
	for ; !e.IsNil(); e = inner(e) {
		switch e.Kind() {
		case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindMatch:
			return true
		}
	}
	return false
}

func (a *Analyzer) literalPath(d ast.ArrayDimFetch, key types.Type) (string, bool) {
	if key.IsNil() || d.Dim().Kind() == ast.KindLiteral || !pathable(d.Expr()) {
		return token.TextNone, false
	}
	if key = a.arena.CastKey(key); !literalKey(key) {
		return token.TextNone, false
	}
	return a.itemPath(d.Array(), key), true
}

// itemPath gives the path of the item that destructuring array reads at key.
func (a *Analyzer) itemPath(array ast.Expr, key types.Type) string {
	a.keyBuf = append(a.appendPath(a.keyBuf[:0], array), dimOpen...)
	a.keyBuf = append(key.AppendTo(a.keyBuf), token.CharRightBracket)
	return a.heldKey(token.TextNone)
}

func (a *Analyzer) pathKey(e ast.Expr) string {
	a.keyBuf = a.appendPath(a.keyBuf[:0], e)
	a.keyed += len(a.keyBuf)
	return a.heldKey(strings.TrimPrefix(e.Span().Text(a.src.Text), token.TextVariablePrefix))
}

func (a *Analyzer) heldKey(text string) string {
	if text == string(a.keyBuf) {
		return text
	}
	return a.arena.TextOf(a.keyBuf)
}

func (a *Analyzer) appendProperty(b []byte, p ast.PropertyFetch) []byte {
	if name, ok := ast.StringValue(p.Name(), a.src.Text); ok {
		return appendMemberNamed(b, name)
	}
	return append(b, p.Name().Span().Text(a.src.Text)...)
}

func (a *Analyzer) appendPath(b []byte, e ast.Expr) []byte {
	switch e.Kind() {
	case ast.KindVariable:
		return append(b, ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e))...)
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](e)
		return a.appendProperty(append(a.appendPath(b, p.Object()), pathSeparator...), p)
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](e)
		return append(a.appendOperand(append(a.appendPath(b, d.Array()), dimOpen...), d.Dim()), token.CharRightBracket)
	case ast.KindConstFetch:
		if key, ok := a.constantPath(ast.Narrow[ast.ConstFetch](e)); ok {
			return append(b, key...)
		}
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](e)
		b = append(append(a.appendPath(b, m.Object()), pathSeparator...), m.Name().Span().Text(a.src.Text)...)
		return a.appendArguments(b, m.Args())
	case ast.KindCall:
		c := ast.Narrow[ast.Call](e)
		return a.appendArguments(append(b, c.Callee().Span().Text(a.src.Text)...), c.Args())
	case ast.KindStaticCall:
		c := ast.Narrow[ast.StaticCall](e)
		b = append(append(b, c.Class().Span().Text(a.src.Text)...), token.TextDoubleColon...)
		return a.appendArguments(append(b, c.Name().Span().Text(a.src.Text)...), c.Args())
	case ast.KindStaticPropertyFetch:
		p := ast.Narrow[ast.StaticPropertyFetch](e)
		return a.appendOperand(append(append(b, p.Class().Span().Text(a.src.Text)...), token.TextDoubleColon...), p.Name())
	}
	return a.appendOperand(b, e)
}

func (a *Analyzer) appendBinary(b []byte, op token.Kind, left, right ast.Expr) []byte {
	b = append(append(a.appendOperand(b, left), token.CharSpace), op.Text()...)
	return a.appendOperand(append(b, token.CharSpace), right)
}

func (a *Analyzer) appendArguments(b []byte, args ast.ArgList) []byte {
	b = append(b, token.CharLeftParen)
	for i, arg := range args.Args().All() {
		if i > 0 {
			b = append(b, phpdoc.TextListSeparator...)
		}
		b = a.appendOperand(b, arg.Value())
	}
	return append(b, token.CharRightParen)
}

func (a *Analyzer) binaryCallKey(name string, first, second ast.Expr) string {
	a.keyBuf = append(append(a.keyBuf[:0], name...), token.CharLeftParen)
	a.keyBuf = append(a.appendOperand(a.keyBuf, first), phpdoc.TextListSeparator...)
	a.keyBuf = append(a.appendOperand(a.keyBuf, second), token.CharRightParen)
	return a.heldKey(token.TextNone)
}

func (a *Analyzer) appendOperand(b []byte, e ast.Expr) []byte {
	switch e.Kind() {
	case ast.KindBinary:
		bin := ast.Narrow[ast.Binary](e)
		return a.appendBinary(b, bin.Op(), bin.Left(), bin.Right())
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](e)
		return a.appendOperand(append(b, u.Op().Text()...), u.Operand())
	case ast.KindClassConstFetch:
		c := ast.Narrow[ast.ClassConstFetch](e)
		return append(append(append(b, c.Class().Span().Text(a.src.Text)...), token.TextDoubleColon...), c.Name().Span().Text(a.src.Text)...)
	}
	return append(b, e.Span().Text(a.src.Text)...)
}

func pathable(e ast.Expr) bool { return steady(e) && !shortCircuits(e) }

func shortCircuits(e ast.Expr) bool {
	for {
		switch e.Kind() {
		case ast.KindPropertyFetch, ast.KindMethodCall, ast.KindArrayDimFetch:
			if nullsafe(e) {
				return true
			}
			e = inner(e)
		default:
			return false
		}
	}
}

// steady tells whether an expression gives the same value again unless something is written, so
// that a key can stand for it. The key of each call in a chain has all those before it, so that
// one of more steps than anybody asks about twice has none.
func steady(e ast.Expr) bool {
	for range longestPath {
		switch e.Kind() {
		case ast.KindPropertyFetch:
			p := ast.Narrow[ast.PropertyFetch](e)
			switch p.Name().Kind() {
			case ast.KindIdentifierExpr, ast.KindVariable, ast.KindLiteral:
			default:
				return false
			}
			e = p.Object()
		case ast.KindArrayDimFetch:
			d := ast.Narrow[ast.ArrayDimFetch](e)
			if !pure(d.Dim()) {
				return false
			}
			e = d.Array()
		case ast.KindMethodCall:
			m := ast.Narrow[ast.MethodCall](e)
			if m.Name().Kind() != ast.KindIdentifierExpr || !constantArguments(m.Args()) {
				return false
			}
			e = m.Object()
		case ast.KindCall:
			c := ast.Narrow[ast.Call](e)
			return c.Callee().Kind() == ast.KindConstFetch && constantArguments(c.Args())
		case ast.KindStaticCall:
			c := ast.Narrow[ast.StaticCall](e)
			return c.Name().Kind() == ast.KindIdentifierExpr && writtenClass(c.Class()) && constantArguments(c.Args())
		case ast.KindStaticPropertyFetch:
			p := ast.Narrow[ast.StaticPropertyFetch](e)
			return (p.Name().Kind() == ast.KindVariable || namedByVariable(p.Name())) && writtenClass(p.Class())
		default:
			return false
		}
		if e.Kind() == ast.KindVariable {
			return true
		}
	}
	return false
}

func namedByVariable(name ast.Expr) bool {
	v, ok := ast.As[ast.VariableVariable](name)
	return ok && v.Name().Kind() == ast.KindVariable
}

func writtenClass(e ast.Expr) bool { return e.Kind() == ast.KindConstFetch || e.Kind() == ast.KindName }

func root(e ast.Expr) (ast.Variable, bool) { return ast.As[ast.Variable](readFrom(e)) }

// readFrom gives what the properties and the items are read of.
func readFrom(e ast.Expr) ast.Expr {
	for {
		switch e.Kind() {
		case ast.KindPropertyFetch:
			e = ast.Narrow[ast.PropertyFetch](e).Object()
		case ast.KindArrayDimFetch:
			e = ast.Narrow[ast.ArrayDimFetch](e).Array()
		default:
			return e
		}
	}
}

func (a *Analyzer) narrowTo(current, target types.Type) types.Type {
	if isUnknown(current) && (current.IsNil() || current.Mixed() != types.MixedTruthy) {
		return target
	}
	return a.check.Intersect(a.arena, current, target)
}

func (a *Analyzer) narrowBinary(b ast.Binary, s *scope, truthy bool) {
	switch b.Op().Canonical() {
	case token.BooleanAnd, token.And, token.BooleanOr, token.Or:
		recorded := slices.Clone(a.flow.replaced)
		if (b.Op().Connective() == token.BooleanAnd) == truthy {
			a.bothRan(b, s, truthy)
		} else {
			a.eitherFailed(b, nil, s, truthy)
		}
		a.flow.replaced = append(a.flow.replaced[:0], recorded...)
		return
	case token.IsIdentical, token.IsNotIdentical:
		a.narrowLength(b, s, truthy)
		a.narrowExcerpt(b, s, (b.Op() == token.IsIdentical) == truthy)
		a.narrowCastText(b, s, (b.Op() == token.IsIdentical) == truthy)
	case token.IsEqual, token.IsNotEqual:
		a.narrowLength(b, s, truthy)
		a.definesCompared(b.Left(), b.Right(), s)
		a.definesCompared(b.Right(), b.Left(), s)
		a.equalOffset(b.Left(), b.Right(), s)
		a.equalOffset(b.Right(), b.Left(), s)
		positive := (b.Op() == token.IsEqual) == truthy
		a.narrowExcerpt(b, s, positive)
		a.narrowCastText(b, s, positive)
		if positive {
			a.countsEqual(b, s)
		}
		if a.narrowCount(b, s, truthy) {
			return
		}
		a.looselyReached(b, s, positive)
		if !a.comparedResult(b.Left(), b.Right(), s, positive) && !a.comparedResult(b.Right(), b.Left(), s, positive) &&
			!a.narrowEquality(b.Left(), b.Right(), s, positive) {
			a.narrowEquality(b.Right(), b.Left(), s, positive)
		}
		return
	case token.LessThan, token.GreaterThan, token.IsSmallerOrEqual, token.IsGreaterOrEqual:
		a.narrowLength(b, s, truthy)
		a.definesCompared(b.Left(), b.Right(), s)
		a.definesCompared(b.Right(), b.Left(), s)
		if !a.narrowCount(b, s, truthy) {
			a.narrowRange(b, s, truthy)
			a.narrowCountedLess(b, s, truthy)
		}
		a.limitApart(b, s, truthy)
		a.indexesBelow(b, s, truthy)
		a.rememberOrdering(b, s, truthy)
		return
	case token.Ampersand:
		a.narrowMask(b, s, truthy)
		return
	case token.Coalesce:
		if truthy && a.truthOf(a.quietly(b.Right(), s).typ) == types.AlwaysFalsy {
			a.isSet(b.Left(), s)
		}
		return
	default:
		return
	}
	positive := (b.Op() == token.IsIdentical) == truthy
	if positive {
		a.countsEqual(b, s)
	}
	if a.narrowCount(b, s, truthy) {
		return
	}
	a.narrowIdentity(b.Left(), b.Right(), s, positive)
}

func (a *Analyzer) narrowEquality(target, other ast.Expr, s *scope, positive bool) bool {
	if target.Kind() == ast.KindConstFetch {
		return false
	}
	a.quiet++
	value := a.expr(other, s)
	a.quiet--
	switch {
	case !fixedScalar(value) && !types.IsEmptyShape(value):
		return false
	case isBoolean(value):
		a.narrow(target, s, (value.Kind() == types.KindTrue) == positive)
	case !a.refinable(assigned(target)):
		return false
	case a.forgetful(assigned(target), value, positive):
	case positive:
		a.refine(target, s, refinement{equal: value})
	default:
		a.refine(target, s, refinement{unequal: value})
	}
	return true
}

// equalNumber gives the only number of the kind of an atom that equals a value.
func (a *Analyzer) equalNumber(atom, value types.Type) (types.Type, bool) {
	v, ok := value.ScalarValue()
	if !ok || !isNumber(value) && !numericText(value) {
		return atom, true
	}
	n := v.FloatCast()
	switch {
	case math.IsNaN(n) || math.Abs(n) >= types.PreciseIntLimit:
		return atom, true
	case isFloat(atom):
		return a.arena.FloatLit(n), true
	case isInt(atom) && n == math.Trunc(n):
		return a.arena.IntLit(int64(n)), true
	}
	return atom, true
}

// looselyEqualToAny keeps the part of a type that == finds equal to one of some values.
func (a *Analyzer) looselyEqualToAny(t, values types.Type) types.Type {
	if !values.IsUnion() {
		return a.looselyEqualTo(t, values)
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for value := range values.Atoms() {
		if equal := a.looselyEqualTo(t, value); equal.Kind() != types.KindNever {
			a.typeBuf = append(a.typeBuf, equal)
		}
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) looselyEqualTo(t, value types.Type) types.Type {
	if isUnknown(t) {
		return t
	}
	possible := a.filter(t, func(atom types.Type) bool { return a.atomsLooselyEqual(atom, value) != types.AlwaysFalsy })
	return a.arena.Map(possible, func(atom types.Type) (types.Type, bool) {
		switch {
		case atom.Kind() == types.KindBool:
			return a.arena.BoolLit(types.Truthiness(value) == types.AlwaysTruthy), true
		case isInt(atom) && isInt(value), isString(atom) && nonNumericText(value), isArray(atom) && types.IsEmptyShape(value):
			return value, true
		case atom.Kind() == types.KindClassString && !atom.Of().IsNil() && nonNumericText(value):
			return a.check.Intersect(a.arena, atom, value), true
		case isString(atom) && (numericText(value) || a.cb.Version() >= token.PHP80 && isNumber(value)):
			return a.check.Intersect(a.arena, atom, a.arena.String(types.Numeric)), true
		case isInt(atom) || isFloat(atom):
			return a.equalNumber(atom, value)
		case value.Kind() == types.KindNull:
			return a.check.Intersect(a.arena, atom, a.equalsNull()), true
		case isObject(atom) && isString(value):
			return a.equalToText(atom), true
		}
		return atom, true
	})
}

func (a *Analyzer) equalsNull() types.Type {
	ar := a.arena
	return ar.Union(ar.Null(), ar.False(), ar.IntLit(0), ar.FloatLit(0), ar.StringLit(token.TextNone), ar.Shape(types.ShapeSpec{}))
}

func (a *Analyzer) looselyUnequalTo(t, value types.Type) types.Type {
	if t.IsNil() {
		return t
	}
	if value.Kind() == types.KindNull {
		return a.check.Subtract(a.arena, t, a.equalsNull(), &a.cases)
	}
	rest := a.filter(t, func(atom types.Type) bool { return a.atomsLooselyEqual(atom, value) != types.AlwaysTruthy })
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, same := range [...]types.Type{a.arena.Null(), a.arena.False(), a.arena.True(), a.arena.Shape(types.ShapeSpec{}), value} {
		if a.atomsLooselyEqual(same, value) == types.AlwaysTruthy || types.Equal(same, value) {
			a.typeBuf = append(a.typeBuf, same)
		}
	}
	if n, ok := value.ScalarValue(); ok && isInt(value) {
		text, _ := n.StringCast()
		a.typeBuf = append(a.typeBuf, a.arena.FloatLit(n.FloatCast()), a.arena.StringLit(text))
	}
	return a.check.Subtract(a.arena, rest, a.arena.Union(a.typeBuf[mark:]...), &a.cases)
}

func (a *Analyzer) looselyReached(b ast.Binary, s *scope, positive bool) {
	op := token.IsNotEqual
	if positive {
		op = token.IsEqual
	}
	target, bound := assigned(b.Left()), b.Right()
	if !shortCircuits(target) {
		target, bound = assigned(b.Right()), b.Left()
	}
	if shortCircuits(target) {
		a.reachedBeside(target, op, a.quietly(bound, s).typ, s)
	}
}

func (a *Analyzer) definesCompared(e, other ast.Expr, s *scope) {
	if !a.atFileLevel() {
		return
	}
	a.quiet++
	value := a.expr(other, s)
	a.quiet--
	if literal(value) {
		a.define(e, s)
	}
}

func (a *Analyzer) nullOrUndefined(e, other ast.Expr, s *scope) bool {
	if !a.infersAsPsalm() || !a.atFileLevel() {
		return false
	}
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return false
	}
	name := ast.VariableName(a.src.Text, v)
	null := a.quietly(other, s)
	if a.presenceOf(name, s) == present || null.typ.Kind() != types.KindNull {
		return false
	}
	s.set(name, certain(null.typ))
	s.vars.edit(s.find(name)).maybe = true
	return true
}

func (a *Analyzer) narrowIdentity(left, right ast.Expr, s *scope, positive bool) {
	if positive && (a.nullOrUndefined(left, right, s) || a.nullOrUndefined(right, left, s)) {
		return
	}
	if a.atFileLevel() {
		a.define(left, s)
		a.define(right, s)
	}
	if a.comparedResult(left, right, s, positive) || a.comparedResult(right, left, s, positive) {
		return
	}
	if a.narrowKind(left, right, s, positive) || a.narrowKind(right, left, s, positive) {
		return
	}
	if !positive && (a.coalesced(left, right, s) || a.coalesced(right, left, s)) {
		return
	}
	a.comparedNullsafe(left, right, s, positive)
	a.comparedNullsafe(right, left, s, positive)
	for _, pair := range [...][2]ast.Expr{{left, right}, {right, left}} {
		target := assigned(pair[0])
		if positive {
			a.offsetFound(target, pair[1], s)
		}
		if !a.refinable(target) {
			continue
		}
		a.quiet++
		value := a.expr(pair[1], s)
		a.quiet--
		if a.forgetful(target, value, positive) {
			return
		}
		if !literal(value) {
			if positive && !isUnknown(value) {
				a.refine(pair[0], s, refinement{to: value})
			}
			continue
		}
		a.comparedTruth(target, value, s, positive)
		if positive {
			a.refine(pair[0], s, refinement{to: value})
		} else {
			a.refine(pair[0], s, refinement{removed: value})
		}
		return
	}
}

func (a *Analyzer) offsetFound(read, other ast.Expr, s *scope) {
	d, ok := ast.As[ast.ArrayDimFetch](read)
	if !ok || d.Dim().IsNil() {
		return
	}
	a.quiet++
	value := a.expr(other, s)
	a.quiet--
	if !literal(value) || value.Kind() == types.KindNull {
		return
	}
	a.quiet++
	container := a.expr(d.Array(), s)
	a.quiet--
	missing := a.arena.Union(a.arena.Null(), a.arena.False())
	if rest := a.check.Subtract(a.arena, container, missing, &a.cases); rest.Kind() == types.KindNever || !a.allOf(rest, isArray) {
		return
	}
	a.refine(d.Array(), s, refinement{removed: missing})
}

func (a *Analyzer) comparedTruth(target ast.Expr, value types.Type, s *scope, positive bool) {
	v, ok := ast.As[ast.Variable](target)
	if !ok {
		return
	}
	name := ast.VariableName(a.src.Text, v)
	current, found := s.get(name)
	if !found || current.typ.IsNil() || types.Truthiness(current.typ) != types.MaybeTruthy || a.otherwiseAsTrue(current.typ, value) {
		return
	}
	rest := a.check.Subtract(a.arena, current.typ, value, &a.cases)
	switch {
	case types.Truthiness(value) == types.AlwaysTruthy && types.Truthiness(rest) == types.AlwaysFalsy:
		a.when(s, name, positive)
	case types.Truthiness(value) == types.AlwaysFalsy && types.Truthiness(rest) == types.AlwaysTruthy:
		a.when(s, name, !positive)
	}
}

// otherwiseAsTrue tells whether what t surely holds besides the value may be as
// true as the value is.
func (a *Analyzer) otherwiseAsTrue(t, value types.Type) bool {
	truth := types.Truthiness(value)
	return a.anyOf(t, func(atom types.Type) bool {
		held := types.Truthiness(atom)
		return held == types.MaybeTruthy && atom.Kind() == types.KindMixed ||
			(held == types.MaybeTruthy || held == truth) && a.check.Disjoint(atom, value)
	})
}

var flipped = [token.NumKinds]token.Kind{
	token.LessThan: token.GreaterThan, token.GreaterThan: token.LessThan,
	token.IsSmallerOrEqual: token.IsGreaterOrEqual, token.IsGreaterOrEqual: token.IsSmallerOrEqual,
	token.IsIdentical: token.IsIdentical, token.IsNotIdentical: token.IsNotIdentical,
	token.IsEqual: token.IsEqual, token.IsNotEqual: token.IsNotEqual,
}

var negated = [token.NumKinds]token.Kind{
	token.LessThan: token.IsGreaterOrEqual, token.GreaterThan: token.IsSmallerOrEqual,
	token.IsSmallerOrEqual: token.GreaterThan, token.IsGreaterOrEqual: token.LessThan,
	token.IsIdentical: token.IsNotIdentical, token.IsNotIdentical: token.IsIdentical,
	token.IsEqual: token.IsNotEqual, token.IsNotEqual: token.IsEqual,
}

// narrowCount narrows an array by a comparison of its count, and tells whether nothing but the
// count was compared: the count may also be assigned on the way.
func (a *Analyzer) narrowCount(b ast.Binary, s *scope, truthy bool) bool {
	op, size, bound := b.Op(), valueOf(b.Left()), b.Right()
	target, ok := a.counted(size)
	if !ok {
		op, size, bound = flipped[op], valueOf(b.Right()), b.Left()
		if target, ok = a.counted(size); !ok {
			return false
		}
	}
	alone := size == b.Left() || size == b.Right()
	if !truthy {
		op = negated[op]
	}
	a.quiet++
	n := a.expr(bound, s)
	a.quiet--
	if op == token.GreaterThan {
		a.trackCounted(target, bound, n, s)
	}
	limit, ok := intMin(n)
	if !ok {
		return alone
	}
	defer a.narrowSize(size, op, n, s)
	switch {
	case op == token.GreaterThan && limit >= 0, op == token.IsGreaterOrEqual && limit >= 1:
		if coalesces(target) {
			a.narrow(target, s, true)
		}
		a.refineFilled(target, s)
		a.refineLeast(size, target, leastCounted(op, limit), s)
	case (op == token.IsNotIdentical || op == token.IsNotEqual) && n.Kind() == types.KindIntLit && limit == 0:
		a.refineNotEmpty(target, s)
	case (op == token.IsNotIdentical || op == token.IsNotEqual) && n.Kind() == types.KindIntLit && a.refinable(target) && a.allOf(a.quietly(target, s).typ, isArray):
		a.refine(target, s, refinement{otherSize: int(limit)})
	case op == token.IsIdentical || op == token.IsEqual:
		a.refineSize(size, target, n, s)
	}
	return alone
}

func (a *Analyzer) fixedCount(target ast.Expr, s *scope) bool {
	return target.Kind() == ast.KindBinary && a.allOf(a.quietly(target, s).typ, func(atom types.Type) bool {
		return atom.Kind() == types.KindShape && atom.IsList() && !atom.Unsealed() && !hasOptionalItem(atom)
	})
}

func (a *Analyzer) refineCounted(target ast.Expr, s *scope) {
	a.define(target, s)
	if a.allOf(a.quietly(target, s).typ, isArray) {
		a.refineNonEmpty(target, s)
	}
}

func (a *Analyzer) refineFilled(target ast.Expr, s *scope) {
	a.define(target, s)
	if held := a.quietly(target, s).typ; a.anyOf(held, a.countsItself) || !a.anyOf(held, isArray) {
		a.refineNotEmpty(target, s)
		return
	}
	a.refineNonEmpty(target, s)
}

func (a *Analyzer) countsItself(atom types.Type) bool {
	return isUnknown(atom) || atom.Kind() == types.KindIterable || a.check.Contains(a.arena.Named(token.TextCountable, types.Exact), atom)
}

func (a *Analyzer) refineNotEmpty(target ast.Expr, s *scope) {
	empty := a.arena.Shape(types.ShapeSpec{})
	if c, ok := ast.As[ast.Binary](target); ok {
		if types.Equal(a.quietly(c.Right(), s).typ, empty) {
			a.withoutFallback(c, empty, s)
		}
		return
	}
	a.refine(target, s, refinement{removed: empty})
}

func (a *Analyzer) trackCounted(list, index ast.Expr, at types.Type, s *scope) {
	if literalKey(at) || !a.narrowable(list) || !pure(index) || !a.allOf(at, nonNegative) {
		return
	}
	held := a.quietly(list, s)
	if !a.allOf(held.typ, types.Type.IsList) {
		return
	}
	_, value := a.iterateValue(held)
	s.narrowPath(a.dimKey(list, index), a.mixedOr(value))
}

func (a *Analyzer) dimKey(array, dim ast.Expr) string {
	a.keyBuf = append(a.appendPath(a.keyBuf[:0], array), dimOpen...)
	a.keyBuf = append(a.appendOperand(a.keyBuf, dim), token.CharRightBracket)
	return a.arena.TextOf(a.keyBuf)
}

func (a *Analyzer) narrowCountedLess(b ast.Binary, s *scope, truthy bool) {
	index, limit, op := b.Left(), b.Right(), b.Op()
	if op == token.GreaterThan || op == token.IsGreaterOrEqual {
		index, limit, op = limit, index, flipped[op]
	}
	if !truthy {
		index, limit, op = limit, index, flipped[negated[op]]
	}
	less, ok := ast.As[ast.Binary](limit)
	if !ok || less.Op() != token.Minus || op != token.LessThan && op != token.IsSmallerOrEqual {
		return
	}
	list, ok := a.counted(less.Left())
	if !ok || !a.allOf(a.quietly(less.Right(), s).typ, func(atom types.Type) bool { return nonNegative(atom) && !isZeroLit(atom) }) {
		return
	}
	a.trackCounted(list, index, a.quietly(index, s).typ, s)
}

func (a *Analyzer) narrowSize(size ast.Expr, op token.Kind, n types.Type, s *scope) {
	if n.Kind() != types.KindIntLit || !pure(size) {
		return
	}
	held, ranged := rangeTo(op, n.IntValue())
	if !ranged && op != token.IsNotIdentical && op != token.IsNotEqual {
		return
	}
	a.quiet++
	current := a.expr(size, s)
	a.quiet--
	var narrowed types.Type
	if ranged {
		narrowed = a.check.Intersect(a.arena, current, a.arena.IntRange(held))
	} else {
		narrowed = a.check.Subtract(a.arena, current, n, &a.cases)
	}
	key := a.operandKey(size)
	a.guarded(s, s.narrowPath(key, documented(narrowed)), narrowed)
}

func intMin(t types.Type) (int64, bool) {
	switch t.Kind() {
	case types.KindIntLit:
		return t.IntValue(), true
	case types.KindInt:
		r := t.Range()
		return r.Min, r.HasMin
	}
	return 0, false
}

func (a *Analyzer) refineNonEmpty(target ast.Expr, s *scope) {
	a.refine(target, s, refinement{to: a.arena.MixedArray(types.NonEmptySize), exact: true})
}

func (a *Analyzer) narrowRange(b ast.Binary, s *scope, truthy bool) {
	left, right, op := assigned(b.Left()), assigned(b.Right()), b.Op()
	if a.comparedMatch(left, op, right, s, truthy) || a.comparedMatch(right, flipped[op], left, s, truthy) {
		return
	}
	a.comparedOffset(left, s)
	a.comparedOffset(right, s)
	if !truthy {
		op = negated[op]
	}
	l, r := a.quietly(left, s), a.quietly(right, s)
	a.compared(left, l, op, r.typ, s, truthy)
	a.compared(right, r, flipped[op], l.typ, s, truthy)
	a.comparedStep(b.Left(), op, r.typ, s, truthy)
	a.comparedStep(b.Right(), flipped[op], l.typ, s, truthy)
	a.comparedSource(b.Left(), op, r.typ, s, truthy)
	a.comparedSource(b.Right(), flipped[op], l.typ, s, truthy)
}

func (a *Analyzer) comparedStep(side ast.Expr, op token.Kind, bound types.Type, s *scope, truthy bool) {
	if to, ok := a.comparable(op, bound, truthy); ok {
		a.narrowStepped(side, refinement{to: to, exact: true}, s)
	}
}

// narrowStepped learns of a variable that is counted up or down from a test of what that
// gives, which is the value before the step where the operator comes last.
func (a *Analyzer) narrowStepped(step ast.Expr, tested refinement, s *scope) {
	operand, op, steps := stepped(step)
	if !steps || operand.Kind() != ast.KindVariable {
		return
	}
	given := a.quietly(step, s).typ
	if !a.allOf(given, isInt) {
		return
	}
	if given = a.refinedType(given, tested); given.Kind() == types.KindNever {
		return
	}
	if step.Kind() == ast.KindPostfix {
		given = a.stepped(op, given)
	}
	a.refine(operand, s, refinement{to: given, exact: true})
}

func (a *Analyzer) comparedSource(side ast.Expr, op token.Kind, bound types.Type, s *scope, truthy bool) {
	if as, ok := ast.As[ast.Assign](side); ok && a.mirrors(as) && a.narrowable(as.Value()) {
		a.compared(as.Value(), a.quietly(as.Value(), s), op, bound, s, truthy)
	}
}

func (a *Analyzer) comparedMatch(call ast.Expr, op token.Kind, bound ast.Expr, s *scope, truthy bool) bool {
	if name, _, ok := a.calledFunction(call); !ok || name != functionPregMatch {
		return false
	}
	limit, ok := intMin(a.quietly(bound, s).typ)
	least := op == token.GreaterThan && limit >= 0 || op == token.IsGreaterOrEqual && limit >= 1
	if !ok || !least {
		return false
	}
	a.narrow(call, s, truthy)
	return true
}

func (a *Analyzer) compared(target ast.Expr, current valued, op token.Kind, bound types.Type, s *scope, truthy bool) {
	if v, ok := ast.As[ast.Variable](target); ok {
		if i := s.find(ast.VariableName(a.src.Text, v)); i >= 0 {
			s.vars.edit(i).maybe = false
		}
	}
	chained := shortCircuits(target)
	if chained {
		a.reachedBeside(target, op, bound, s)
	}
	if !chained && !a.refinable(target) || !a.allOf(current.typ, func(t types.Type) bool { return isNumber(t) || isNull(t) || isBoolean(t) }) {
		return
	}
	to, ok := a.comparable(op, bound, truthy)
	switch r := (refinement{to: to, exact: true}); {
	case !ok:
	case !chained:
		if s.related() {
			a.hold(target, current, s)
		}
		a.refine(target, s, r)
	case a.excludesNull(r):
		a.nullsafeReached(target, s, r)
	}
}

func (a *Analyzer) hold(target ast.Expr, v valued, s *scope) {
	if key, ok := a.pathOf(target); ok {
		s.narrowPath(key, v)
	} else if i := s.find(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](target))); i >= 0 {
		s.vars.edit(i).valued = v
	}
}

func (a *Analyzer) reachedBeside(target ast.Expr, op token.Kind, bound types.Type, s *scope) {
	if !bound.IsNil() && a.nullCompared(op, bound) == types.AlwaysFalsy {
		a.nullsafeReached(target, s, refinement{removed: a.arena.Null()})
	}
}

func (a *Analyzer) nullCompared(op token.Kind, value types.Type) types.Truth {
	equal := a.looselyEqual(a.arena.Null(), value)
	switch op {
	case token.IsEqual, token.IsGreaterOrEqual:
		return equal
	case token.IsNotEqual, token.LessThan:
		return negate(equal)
	case token.IsSmallerOrEqual:
		return types.AlwaysTruthy
	case token.GreaterThan:
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

func (a *Analyzer) comparable(op token.Kind, bound types.Type, truthy bool) (types.Type, bool) {
	if isNull(bound) {
		return a.comparableToNull(op)
	}
	ints, floats, nonZero := a.arena.Int(), a.arena.Float(), false
	if bound.Kind() == types.KindFloatLit && truthy {
		var ok bool
		if floats, ok = a.floatsTo(op, bound.FloatValue()); !ok {
			return types.Type{}, false
		}
		nonZero = bound.FloatValue() != 0
	} else {
		within, ok := intBounds(bound)
		if !ok {
			return types.Type{}, false
		}
		limit, limited := within.Max, within.HasMax
		if op == token.GreaterThan || op == token.IsGreaterOrEqual {
			limit, limited = within.Min, within.HasMin
		}
		if limited {
			r, ok := rangeTo(op, limit)
			if !ok {
				return types.Type{}, false
			}
			ints = a.arena.IntRange(r)
			if truthy {
				if floats, ok = a.floatsTo(op, float64(limit)); !ok {
					return types.Type{}, false
				}
			}
		}
		nonZero = within.HasMin && within.Min > 0 || within.HasMax && within.Max < 0 || op == token.LessThan && bound.Kind() != types.KindIntLit
	}
	to := a.arena.Union(ints, floats)
	if nullCompares(op, nonZero) {
		to = a.arena.Union(to, a.arena.Null(), a.arena.False())
	}
	if trueCompares(op, nonZero, isZeroNumber(bound)) {
		to = a.arena.Union(to, a.arena.True())
	}
	return to, true
}

func (a *Analyzer) comparableToNull(op token.Kind) (types.Type, bool) {
	ar := a.arena
	switch op {
	case token.LessThan:
		return ar.Never(), true
	case token.IsSmallerOrEqual:
		return ar.Union(ar.Null(), ar.False(), ar.IntLit(0), ar.FloatLit(0)), true
	case token.GreaterThan:
		below, _ := a.floatsTo(token.LessThan, 0)
		above, _ := a.floatsTo(token.GreaterThan, 0)
		return ar.Union(ar.IntRange(types.Range{Max: -1, HasMax: true}), ar.IntRange(types.Range{Min: 1, HasMin: true}), below, above, ar.True()), true
	}
	return types.Type{}, false
}

func (a *Analyzer) floatsTo(op token.Kind, limit float64) (types.Type, bool) {
	if math.IsNaN(limit) {
		return types.Type{}, false
	}
	low, high := math.Inf(-1), math.Inf(1)
	switch op {
	case token.LessThan:
		if limit == low {
			return a.arena.Never(), true
		}
		high = math.Nextafter(limit, low)
	case token.IsSmallerOrEqual:
		high = limit
	case token.GreaterThan:
		if limit == high {
			return a.arena.Never(), true
		}
		low = math.Nextafter(limit, high)
	case token.IsGreaterOrEqual:
		low = limit
	default:
		return types.Type{}, false
	}
	return a.arena.FloatRange(types.FloatRange{Min: low, Max: high}), true
}

func nullCompares(op token.Kind, limit bool) bool {
	switch op {
	case token.LessThan:
		return limit
	case token.IsSmallerOrEqual:
		return true
	case token.GreaterThan:
		return false
	}
	return !limit
}

func trueCompares(op token.Kind, nonZero, zero bool) bool {
	switch op {
	case token.LessThan:
		return false
	case token.IsSmallerOrEqual:
		return !zero
	case token.GreaterThan:
		return !nonZero
	}
	return true
}

func rangeTo(op token.Kind, limit int64) (types.Range, bool) {
	switch op {
	case token.LessThan:
		return types.Range{Max: limit - 1, HasMax: true}, limit != math.MinInt64
	case token.IsSmallerOrEqual:
		return types.Range{Max: limit, HasMax: true}, true
	case token.GreaterThan:
		return types.Range{Min: limit + 1, HasMin: true}, limit != math.MaxInt64
	case token.IsGreaterOrEqual:
		return types.Range{Min: limit, HasMin: true}, true
	case token.IsIdentical, token.IsEqual:
		return types.Range{Min: limit, Max: limit, HasMin: true, HasMax: true}, true
	}
	return types.Range{}, false
}

func (a *Analyzer) sized(e ast.Expr, size types.Type, s *scope) types.Type {
	if _, ok := a.counted(e); !ok || !pure(e) {
		return size
	}
	if i := s.find(a.operandKey(e)); i >= 0 {
		return s.vars.at(i).typ
	}
	return size
}

func (a *Analyzer) counted(e ast.Expr) (ast.Expr, bool) {
	name, args, ok := a.calledFunction(e)
	if !ok || name != functionCount && name != functionSizeof || args.Args().Len() == 0 {
		return ast.Expr{}, false
	}
	target := args.Args().At(0).Value()
	c, ok := ast.As[ast.Binary](target)
	return target, a.refinable(target) || ok && c.Op() == token.Coalesce && shortCircuits(c.Left())
}

func (a *Analyzer) narrowKind(probe, other ast.Expr, s *scope, positive bool) bool {
	target, of, ok := a.probed(probe)
	if !ok {
		return false
	}
	a.quiet++
	value := a.expr(other, s)
	a.quiet--
	var t types.Type
	switch {
	case of == probeType && value.Kind() == types.KindStringLit:
		build, known := typeNames[value.Literal()]
		if !known {
			return true
		}
		t = build(a.arena)
	case of == probeClass && constantText(value):
		if !positive {
			alone, ok := a.classAlone(value)
			if !ok {
				return true
			}
			t = alone
			break
		}
		named, exists := a.classCalled(value)
		if !exists {
			return true
		}
		t = named
	default:
		return true
	}
	if positive {
		a.refine(target, s, refinement{to: t, exact: true})
	} else {
		a.refine(target, s, refinement{removed: t})
	}
	return true
}

type probe uint8

const (
	probeType probe = iota
	probeClass
)

func (a *Analyzer) probed(e ast.Expr) (ast.Expr, probe, bool) {
	if c, ok := ast.As[ast.ClassConstFetch](e); ok && strings.EqualFold(c.Name().Span().Text(a.src.Text), token.TextClass) && a.narrowable(c.Class()) {
		return c.Class(), probeClass, true
	}
	name, args, ok := a.calledFunction(e)
	if !ok || args.Args().Len() == 0 {
		return ast.Expr{}, 0, false
	}
	target := args.Args().At(0).Value()
	if !a.narrowable(target) {
		return ast.Expr{}, 0, false
	}
	switch name {
	case functionGettype:
		return target, probeType, true
	case functionGetClass:
		return target, probeClass, true
	}
	return ast.Expr{}, 0, false
}

func (a *Analyzer) surelySet(e ast.Expr, s *scope) bool {
	v, ok := ast.As[ast.Variable](e)
	return ok && s.surelyHolds(ast.VariableName(a.src.Text, v))
}

func (a *Analyzer) narrowProbed(subject, cond ast.Expr, value types.Type, matched, rest *scope) {
	if _, _, ok := a.probed(subject); ok && caseLiteral(value) && stringLike(value) {
		a.narrowIdentity(subject, cond, matched, true)
		a.narrowIdentity(subject, cond, rest, false)
	}
}

var typeNames = map[string]func(*types.Arena) types.Type{
	token.TextString:  func(a *types.Arena) types.Type { return a.String(0) },
	token.TextInteger: (*types.Arena).Int,
	token.TextDouble:  (*types.Arena).Float,
	token.TextBoolean: (*types.Arena).Bool,
	token.TextArray: func(a *types.Arena) types.Type {
		return a.MixedArray(types.MaybeEmpty)
	},
	token.TextObject: (*types.Arena).Object,
	typeNameNull:     (*types.Arena).Null,
	typeNameResource: func(a *types.Arena) types.Type { return a.Resource(types.AnyResource) },
}

var sortedTypeNames = slices.Sorted(maps.Keys(typeNames))

func (a *Analyzer) coalesced(side, other ast.Expr, s *scope) bool {
	as, assigns := ast.As[ast.Assign](side)
	assigns = assigns && as.Op() == token.Equals
	if assigns {
		side = as.Value()
	}
	c, ok := ast.As[ast.Binary](side)
	if !ok || c.Op() != token.Coalesce || !a.narrowable(c.Left()) {
		return false
	}
	fallback, value := a.fallbackType(c, s), a.quietly(other, s).typ
	if !literal(value) || !types.Equal(fallback, value) {
		return false
	}
	a.withoutFallback(c, value, s)
	if assigns {
		a.refine(as.Target(), s, refinement{removed: value})
	}
	return true
}

func (a *Analyzer) withoutFallback(c ast.Binary, fallback types.Type, s *scope) {
	a.define(c.Left(), s)
	a.refine(c.Left(), s, refinement{removed: a.arena.Null()})
	a.refine(c.Left(), s, refinement{removed: fallback})
}

func (a *Analyzer) bothRan(b ast.Binary, s *scope, truthy bool) {
	a.restoreReplaced(b.Right(), s)
	a.passTest(b.Left(), s, truthy)
	a.rerun(b.Right(), s)
	a.passTest(b.Right(), s, truthy)
}

// rerun evaluates an expression that has run already. What it may throw was noted then.
func (a *Analyzer) rerun(e ast.Expr, s *scope) decision {
	mark := len(a.flow.evaluated)
	outer, threw, throws := a.rerunning, a.flow.threw, a.openThrows()
	a.rerunning = true
	a.quiet++
	a.expr(e, s)
	a.quiet--
	a.rerunning, a.flow.threw = outer, threw
	a.closeThrows(throws)
	truth := a.truthAfter(e)
	a.flow.evaluated = a.flow.evaluated[:mark]
	return truth
}

// narrowTernary joins what holds after each arm whose value may be as tested.
func (a *Analyzer) narrowTernary(t ast.Ternary, s *scope, truthy bool) {
	recorded := slices.Clone(a.flow.replaced)
	otherwise := a.clone(s)
	if t.Then().IsNil() {
		a.passTest(t.Cond(), s, true)
		s.exited = s.exited || !truthy
	} else {
		a.takeArm(t.Cond(), t.Then(), s, true, truthy)
	}
	a.takeArm(t.Cond(), t.Else(), otherwise, false, truthy)
	a.absorb(s, otherwise)
	a.release(otherwise)
	a.flow.replaced = append(a.flow.replaced[:0], recorded...)
}

func (a *Analyzer) takeArm(cond, arm ast.Expr, s *scope, taken, truthy bool) {
	a.restoreReplaced(arm, s)
	a.passTest(cond, s, taken)
	if a.rerun(arm, s).truth == ordered(!truthy, truthy) {
		s.exited = true
	}
	a.narrow(arm, s, truthy)
}

// eitherFailed joins what holds after each operand of a chain that may have failed. Runs are those
// of the operands but the first if they are known, which are evaluated again otherwise.
func (a *Analyzer) eitherFailed(b ast.Binary, runs []operandRun, s *scope, truthy bool) {
	from := len(a.connected)
	first := a.chain(b)
	for _, link := range a.connected[from:] {
		a.restoreReplaced(link.Right(), s)
	}
	short := a.clone(s)
	a.disjuncts++
	a.narrow(first, short, truthy)
	a.disjuncts--
	var ran *scope
	if len(runs) == 0 {
		ran = a.clone(s)
		a.narrow(first, ran, !truthy)
	}
	for at := len(a.connected) - 1; at > from; at-- {
		link := a.connected[at]
		var right operandRun
		if len(runs) > 0 {
			right, runs = runs[0], runs[1:]
		} else {
			right = a.operandRun(link.Right(), ran)
			ran = a.clone(right.after)
			a.narrow(link.Right(), ran, !truthy)
		}
		a.disjuncts++
		a.joinFailed(link, s, short, right, truthy)
		a.disjuncts--
	}
	if len(runs) > 0 {
		a.joinFailed(b, s, short, runs[0], truthy)
	} else {
		a.joinFailed(b, s, short, a.operandRun(b.Right(), ran), truthy)
	}
	a.connected = a.connected[:from]
	a.replace(s, short)
}

// connectsAtMost tells whether a chain has no more operands than that.
func connectsAtMost(b ast.Binary, operands int) bool {
	op := b.Op().Connective()
	for ; operands > 1; operands-- {
		inner, ok := ast.As[ast.Binary](b.Left())
		if !ok || inner.Op().Connective() != op {
			return true
		}
		b = inner
	}
	return false
}

func (a *Analyzer) chain(b ast.Binary) ast.Expr {
	op := b.Op().Connective()
	for {
		a.connected = append(a.connected, b)
		inner, ok := ast.As[ast.Binary](b.Left())
		if !ok || inner.Op().Connective() != op {
			return b.Left()
		}
		b = inner
	}
}

type operandRun struct {
	before *scope
	after  *scope
	truth  decision
}

func (a *Analyzer) operandRun(operand ast.Expr, s *scope) operandRun {
	before := a.clone(s)
	return operandRun{before: before, after: s, truth: a.rerun(operand, s)}
}

func (a *Analyzer) joinFailed(b ast.Binary, s, short *scope, right operandRun, truthy bool) {
	failed, both, settled := right.before, right.after, right.truth
	held, identifies := a.identified(b.Left(), !truthy, failed, short)
	excluded := settled.truth == ordered(!truthy, truthy)
	a.narrow(b.Right(), both, truthy)
	both.vars.dropPathsAlike(&failed.vars, &s.vars)
	if excluded && settled.natively != settled.truth && !both.exited && !short.exited {
		short.joinNatives(both, a.join)
	}
	both.exited = both.exited || excluded
	a.keepMaybe(b, s, short, truthy)
	mark := len(a.learned)
	if identifies && !short.exited && !both.exited {
		a.unjoined = short.vars.unjoined(&both.vars, a.unjoined[:0])
		j := a.pairUp(short, both)
		a.joinLinks(j)
		a.swapDoubles(short)
		facts := a.listed.over(a.learned[mark:])
		a.guardedFacts(facts, []guard{held}, j.src)
		for _, f := range facts.facts {
			if before, ok := failed.get(f.variable); (!ok || before.maybe || before.typ != f.typ) && !a.staysUnknown(f) {
				a.learned = append(a.learned, f)
			}
		}
		a.swapDoubles(short)
		a.learned = a.withoutLinked(short, a.learned, mark)
	}
	a.release(failed)
	a.shareMethodGuards(short, both)
	a.shareMethodGuards(both, short)
	a.absorb(short, both)
	a.release(both)
	a.addFacts(short, a.learned[mark:])
	a.learned = a.learned[:mark]
}

func (a *Analyzer) staysUnknown(f fact) bool {
	return a.infersAsPsalm() && f.path && f.typ.Kind() == types.KindMixed
}

func (a *Analyzer) keepMaybe(b ast.Binary, entry, narrowed *scope, truthy bool) {
	var alone *scope
	for i, v := range narrowed.vars.apart(&entry.vars) {
		if before, ok := entry.get(v.name); !ok || !before.maybe || v.maybe || a.assigns(b.Left().Node(), v.name) {
			continue
		}
		if alone == nil {
			alone = a.clone(entry)
			a.narrow(b.Right(), alone, truthy)
		}
		defined, ok := alone.get(v.name)
		narrowed.vars.edit(i).maybe = !ok || defined.maybe
	}
	if alone != nil {
		a.release(alone)
	}
}

func (a *Analyzer) identified(cond ast.Expr, truthy bool, met, failed *scope) (guard, bool) {
	cond, truthy = unnegated(cond, truthy)
	if i, ok := ast.As[ast.Isset](cond); ok {
		if !truthy || i.Vars().Len() != 1 {
			return guard{}, false
		}
		subject, ok := a.stateKey(i.Vars().At(0))
		held, known := met.get(subject)
		return guard{subject: subject, typ: held.typ, tellsPaths: true}, ok && known && !held.typ.IsNil()
	}
	if operand, ok := a.testedOperand(cond); ok {
		return a.apartWhenTested(operand, met, failed)
	}
	b, ok := ast.As[ast.Binary](cond)
	if !ok || (b.Op() != token.IsIdentical || !truthy) && (b.Op() != token.IsNotIdentical || truthy) {
		return guard{}, false
	}
	for _, pair := range [...][2]ast.Expr{{b.Left(), b.Right()}, {b.Right(), b.Left()}} {
		subject, ok := a.stateKey(pair[0])
		if !ok {
			continue
		}
		a.quiet++
		value := a.expr(pair[1], met)
		a.quiet--
		if held, ok := met.get(subject); ok && literal(value) && types.Equal(held.typ, value) {
			return guard{subject: subject, typ: value}, true
		}
	}
	return guard{}, false
}

func unnegated(cond ast.Expr, truthy bool) (ast.Expr, bool) {
	for {
		not, ok := ast.As[ast.Unary](cond)
		if !ok || not.Op() != token.Bang {
			return cond, truthy
		}
		cond, truthy = not.Operand(), !truthy
	}
}

func (a *Analyzer) testedOperand(cond ast.Expr) (ast.Expr, bool) {
	if i, ok := ast.As[ast.InstanceOf](cond); ok {
		return i.Operand(), true
	}
	_, args, ok := a.calledFunction(cond)
	if !ok || args.Args().Len() == 0 {
		return ast.Expr{}, false
	}
	return args.Args().At(0).Value(), true
}

func (a *Analyzer) apartWhenTested(operand ast.Expr, met, failed *scope) (guard, bool) {
	subject, ok := a.stateKey(operand)
	if !ok {
		return guard{}, false
	}
	held, tested := met.get(subject)
	other, known := failed.get(subject)
	if !tested || !known || held.maybe || other.maybe || held.typ.IsNil() || other.typ.IsNil() {
		return guard{}, false
	}
	only := a.onlyIn(held.typ, other.typ)
	return guard{subject: subject, typ: only, tellsPaths: true}, !only.IsNil() && only.Kind() != types.KindNever
}

func literal(t types.Type) bool {
	switch t.Kind() {
	case types.KindNull, types.KindTrue, types.KindFalse, types.KindIntLit, types.KindStringLit, types.KindEnumCase:
		return true
	case types.KindShape:
		if t.Unsealed() {
			return false
		}
		for item := range t.Elems() {
			if item.Optional() || !literal(item.Value()) {
				return false
			}
		}
		return true
	}
	return false
}

func (a *Analyzer) narrowInstanceOf(i ast.InstanceOf, s *scope, truthy bool) {
	class, certain := a.instanceOfClass(i.Class(), s)
	switch {
	case class.IsNil():
	case truthy:
		a.refine(i.Operand(), s, refinement{to: class})
	case certain:
		a.refine(i.Operand(), s, refinement{removed: class})
	}
}

func (a *Analyzer) instanceOfClass(e ast.Expr, s *scope) (types.Type, bool) {
	if ref, ok := codex.ClassOf(e, a.src); ok {
		named := a.referred(ref)
		if a.infersAsPsalm() {
			named = a.ownStatics(named)
		}
		return named, true
	}
	a.quiet++
	t := a.expr(e, s)
	a.quiet--
	return a.classObject(t)
}

func (a *Analyzer) comparedNullsafe(side, other ast.Expr, s *scope, positive bool) {
	if as, ok := ast.As[ast.Assign](side); ok && a.mirrors(as) {
		side = as.Value()
	}
	if !shortCircuits(side) {
		return
	}
	a.quiet++
	value := a.expr(other, s)
	a.quiet--
	switch {
	case value.Kind() == types.KindNull && !positive:
		a.nullsafeReached(side, s, refinement{removed: value})
	case positive && a.neverNull(value):
		a.nullsafeReached(side, s, refinement{to: value})
	}
}

func nullsafe(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindMethodCall:
		return ast.Narrow[ast.MethodCall](e).Nullsafe()
	case ast.KindPropertyFetch:
		return ast.Narrow[ast.PropertyFetch](e).Nullsafe()
	}
	return false
}

func (a *Analyzer) nullsafeReached(e ast.Expr, s *scope, r refinement) {
	if !shortCircuits(e) {
		return
	}
	present := refinement{removed: a.arena.Null()}
	object := inner(e)
	a.nullsafeReached(object, s, present)
	if nullsafe(e) {
		a.refine(object, s, present)
	}
	if !steady(e) {
		return
	}
	outer := a.rec
	a.rec = nil
	value := a.refined(a.refined(a.quietlyApart(e, s), present), r)
	a.rec = outer
	if !value.typ.IsNil() {
		s.narrowPath(a.pathKey(e), value)
	}
}

func (a *Analyzer) narrowCall(c ast.Expr, s *scope, truthy bool) {
	want := codex.AssertsIfFalse
	if truthy {
		want = codex.AssertsIfTrue
		if test, ok := a.assertedTest(c); ok {
			a.narrow(test, s, true)
		}
		a.narrowGuard(c, s)
		a.narrowMembership(c, s)
		a.narrowContaining(c, s)
		if target, ok := a.counted(c); ok {
			a.refineCounted(target, s)
		}
		if measured, ok := a.measuredText(c, s); ok {
			a.refineLength(measured, 1, s)
		}
		a.narrowTruthyExcerpt(c, s)
	}
	if !truthy {
		a.narrowKeyAbsence(c, s)
		a.narrowAbsence(c, s)
		if measured, ok := a.measuredText(c, s); ok {
			a.refineNoLength(measured, s)
		}
	}
	a.narrowDigits(c, s, truthy)
	a.narrowNaN(c, s, truthy)
	a.narrowNullBytes(c, s, truthy)
	a.applyAssertions(c, s, want)
	if truthy {
		a.narrowOpen(c, s)
	}
}

func (a *Analyzer) keyExistence(c ast.Expr) (args ast.ArgList, ok bool) {
	name, args, ok := a.calledFunction(c)
	return args, ok && (name == functionArrayKeyExists || name == functionKeyExists) && args.Args().Len() == 2
}

func (a *Analyzer) narrowKeyAbsence(c ast.Expr, s *scope) {
	args, ok := a.keyExistence(c)
	if !ok {
		return
	}
	array := args.Args().At(1).Value()
	a.quiet++
	container, key := a.expr(array, s), a.arena.CastKey(a.expr(args.Args().At(0).Value(), s))
	a.quiet--
	if literalKey(key) && !isUnknown(container) {
		a.lacksKey(array, container, key, s)
		return
	}
	if path, ok := a.absencePath(args); ok {
		s.enterState(absentKey, path)
	}
}

func (a *Analyzer) ruledOutKey(c ast.Expr, s *scope) bool {
	args, ok := a.keyExistence(c)
	if !ok {
		return false
	}
	path, ok := a.absencePath(args)
	return ok && s.inState(absentKey, path)
}

func (a *Analyzer) absencePath(args ast.ArgList) (string, bool) {
	index, array := assigned(args.Args().At(0).Value()), args.Args().At(1).Value()
	if !a.infersAsPsalm() || !pure(index) || !a.narrowable(array) {
		return token.TextNone, false
	}
	return a.dimKey(array, index), true
}

func (a *Analyzer) narrowsArguments(c ast.Expr) bool {
	if at, _, ok := a.containingCall(c); ok && !at.onlyAnswers {
		return true
	}
	if _, _, ok := a.membershipCall(c); ok {
		return true
	}
	name, _, ok := a.calledFunction(c)
	return ok && (name == functionCtypeDigit || name == functionArraySearch || !a.numbersPassing(name, true).IsNil() || !a.numbersPassing(name, false).IsNil())
}

func (a *Analyzer) narrowDigits(c ast.Expr, s *scope, truthy bool) {
	name, args, ok := a.calledFunction(c)
	if !ok || name != functionCtypeDigit || args.Args().Len() == 0 {
		return
	}
	text := args.Args().At(0).Value()
	ar := a.arena
	numeric := ar.String(types.Numeric)
	digits := ar.Union(ar.IntRange(types.Range{Min: token.CharDigitZero, Max: token.CharDigitNine, HasMin: true, HasMax: true}), ar.IntRange(types.Range{Min: 256, HasMin: true}))
	cast, isCast := ast.As[ast.Cast](text)
	isCast = isCast && cast.Token() == token.StringCast
	a.quiet++
	current := a.expr(text, s)
	var operand types.Type
	if isCast {
		operand = a.expr(cast.Operand(), s)
	}
	a.quiet--
	if truthy && (!current.IsNil() && a.allOf(current, numericString) || !operand.IsNil() && a.allOf(operand, numericOnCast)) {
		return
	}
	casted := ar.Union(ar.IntRange(types.Range{HasMin: true}), numeric, ar.True())
	if !truthy {
		a.refine(text, s, refinement{removed: digits})
		if isCast {
			a.refine(cast.Operand(), s, refinement{removed: casted})
		}
		return
	}
	a.refine(text, s, refinement{to: ar.Union(digits, numeric), exact: true})
	if isCast {
		a.refine(cast.Operand(), s, refinement{to: casted, exact: true})
	}
}

// narrowNaN leaves NAN out where a guard rules it out, for the rules that need
// it proven.
func (a *Analyzer) narrowNaN(c ast.Expr, s *scope, truthy bool) {
	name, args, ok := a.calledFunction(c)
	if !ok || args.Args().Len() != 1 {
		return
	}
	if numbers := a.numbersPassing(name, truthy); !numbers.IsNil() {
		a.refine(args.Args().At(0).Value(), s, refinement{to: numbers})
	}
}

func (a *Analyzer) numbersPassing(guard string, truthy bool) types.Type {
	if !a.enabled.has(UnprovenCast) {
		return types.Type{}
	}
	limit := math.Inf(1)
	switch {
	case guard == functionIsFinite && truthy:
		limit = math.MaxFloat64
	case guard == functionIsInfinite && truthy, guard == functionIsNaN && !truthy:
	default:
		return types.Type{}
	}
	ar := a.arena
	return ar.Union(ar.Int(), ar.FloatRange(types.FloatRange{Min: -limit, Max: limit}))
}

func numericOnCast(atom types.Type) bool { return isInt(atom) || numericString(atom) }

func (a *Analyzer) holdsProperty(e ast.Expr, s *scope) {
	switch e.Kind() {
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](e)
		if p.Name().Kind() == ast.KindIdentifierExpr {
			a.refine(p.Object(), s, refinement{to: a.arena.Object()})
		}
	case ast.KindStaticPropertyFetch:
		a.refine(ast.Narrow[ast.StaticPropertyFetch](e).Class(), s, refinement{to: a.arena.Object()})
	}
}

func (a *Analyzer) isNotSet(e ast.Expr, s *scope) {
	a.quiet++
	defer func() { a.quiet-- }()
	rec := a.rec
	a.rec = nil
	defer func() { a.rec = rec }()
	defer a.leaveUndefinedRead(a.enterExistenceTest())
	current := a.expr(e, s)
	if !current.IsNil() && !a.neverNull(current) && a.exists(e, s) {
		a.refine(e, s, refinement{to: a.arena.Null(), exact: true})
		return
	}
	d, ok := ast.As[ast.ArrayDimFetch](e)
	if !ok || d.Dim().IsNil() || d.Array().Kind() == ast.KindArrayDimFetch {
		return
	}
	container, key := a.expr(d.Array(), s), a.arena.CastKey(a.expr(d.Dim(), s))
	if !literalKey(key) || isUnknown(container) || a.anyOf(container, func(atom types.Type) bool {
		item := itemOf(atom, key)
		return !item.IsNil() && !a.neverNull(item.Value())
	}) {
		return
	}
	a.lacksKey(d.Array(), container, key, s)
}

func (a *Analyzer) lacksKey(array ast.Expr, container, key types.Type, s *scope) {
	held := a.filter(container, func(atom types.Type) bool {
		item := itemOf(atom, key)
		return item.IsNil() || item.Optional()
	})
	held = a.arena.Map(held, func(atom types.Type) (types.Type, bool) {
		if itemOf(atom, key).IsNil() {
			return atom, true
		}
		return a.withoutItem(atom, key), true
	})
	if !types.Equal(held, container) {
		a.refine(array, s, refinement{to: held, exact: true})
	}
}

func (a *Analyzer) withoutItem(shape, key types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for item := range shape.Elems() {
		switch {
		case !types.Equal(item.Key(), key):
			a.typeBuf = append(a.typeBuf, item)
		case shape.Unsealed():
			a.typeBuf = append(a.typeBuf, a.arena.ShapeItem(key, a.arena.Never(), true))
		}
	}
	return a.arena.Shape(shape.SpecWith(a.typeBuf[mark:]))
}

type membershipNarrowing func(a *Analyzer, args ast.ArgList, s *scope)

func membershipFunction(name string) (narrowing membershipNarrowing, arity int) {
	switch name {
	case functionIsCallable:
		return (*Analyzer).callablePairExists, 1
	case token.TextFunctionExists:
		return (*Analyzer).functionNamed, 1
	case functionArrayIsList:
		return (*Analyzer).narrowList, 1
	case functionInArray:
		return (*Analyzer).narrowInArray, 2
	case functionArrayKeyExists, functionKeyExists:
		return (*Analyzer).narrowKeyExists, 2
	case functionPropertyExists:
		return (*Analyzer).propertyExists, 2
	case functionMethodExists:
		return (*Analyzer).methodExists, 2
	case functionIsA:
		return (*Analyzer).narrowIsA, 2
	case functionIsSubclassOf:
		return (*Analyzer).narrowSubclass, 2
	}
	return nil, 0
}

func (a *Analyzer) membershipCall(c ast.Expr) (membershipNarrowing, ast.ArgList, bool) {
	name, args, ok := a.calledFunction(c)
	if !ok {
		return nil, args, false
	}
	narrowing, arity := membershipFunction(name)
	return narrowing, args, narrowing != nil && args.Args().Len() >= arity
}

func (a *Analyzer) narrowMembership(c ast.Expr, s *scope) {
	if narrowing, args, ok := a.membershipCall(c); ok {
		narrowing(a, args, s)
	}
}

func (a *Analyzer) narrowKeyExists(args ast.ArgList, s *scope) {
	needle, haystack := args.Args().At(0).Value(), args.Args().At(1).Value()
	a.refineNonEmpty(haystack, s)
	a.quiet++
	offset, array := a.expr(needle, s), a.expr(haystack, s)
	a.quiet--
	a.requireKey(haystack, offset, s)
	a.trackExisting(haystack, needle, offset, s)
	if literalKey(offset) || !a.allOf(array, isArray) || !a.anyOf(array, mayHoldEntries) {
		return
	}
	keys, _ := a.keyValue(array)
	keys = a.arena.Union(keys, a.stringified(keys))
	if c, ok := ast.As[ast.Binary](needle); ok && c.Op() == token.Coalesce && pure(needle) {
		s.narrowPath(a.operandKey(needle), documented(a.check.Intersect(a.arena, offset, keys)))
		return
	}
	a.refine(needle, s, refinement{to: keys, exact: true})
}

func (a *Analyzer) trackExisting(array, index ast.Expr, offset types.Type, s *scope) {
	if !pure(index) || !a.narrowable(array) {
		return
	}
	held := a.quietly(array, s)
	if literalKey(offset) && !a.allOf(held.typ, generalArray) {
		return
	}
	if key := a.dimKey(array, index); s.find(key) < 0 && a.allOf(held.typ, isArray) {
		value := held.each(func(t types.Type) types.Type { return a.destructured(t, a.arena.CastKey(offset)) })
		s.vars.edit(s.narrowPath(key, a.mixedOr(value))).bound = boundByKeyTest
	}
}

func (a *Analyzer) narrowList(args ast.ArgList, s *scope) {
	a.refine(args.Args().At(0).Value(), s, refinement{to: a.anyList()})
}

func (a *Analyzer) anyList() types.Type {
	return a.arena.List(a.arena.Mixed(types.MixedAny), types.MaybeEmpty)
}

func (a *Analyzer) narrowOffset(d ast.ArrayDimFetch, offset types.Type, s *scope) {
	if literalKey(offset) || !a.narrowable(d.Dim()) {
		return
	}
	a.quiet++
	array := a.expr(d.Array(), s)
	a.quiet--
	if !a.allOf(array, isArray) || !a.anyOf(array, mayHoldEntries) {
		return
	}
	ar := a.arena
	keys, _ := a.keyValue(array)
	switch {
	case a.allOf(keys, literalKey):
		a.refine(d.Dim(), s, refinement{to: a.castToKeys(keys), exact: true})
		if v, ok := ast.As[ast.Variable](d.Dim()); ok {
			if at := s.find(ast.VariableName(a.src.Text, v)); at >= 0 {
				s.vars.edit(at).implied()
			}
		}
	case isUnknown(offset):
		a.refine(d.Dim(), s, refinement{removed: ar.Union(ar.MixedArray(types.MaybeEmpty), ar.Object(), ar.Resource(types.AnyResource))})
	}
}

func mayHoldEntries(array types.Type) bool {
	return array.Kind() != types.KindShape || array.Len() > 0 || array.Unsealed()
}

func (a *Analyzer) castToKeys(keys types.Type) types.Type {
	ar := a.arena
	cast := ar.Union(keys, a.stringified(keys))
	for key := range keys.Atoms() {
		switch {
		case key.Kind() == types.KindIntLit:
			cast = ar.Union(cast, ar.Float())
			switch key.IntValue() {
			case 0:
				cast = ar.Union(cast, ar.False())
			case 1:
				cast = ar.Union(cast, ar.True())
			}
		case key.Literal() == token.TextNone:
			cast = ar.Union(cast, ar.Null())
		}
	}
	return cast
}

func (a *Analyzer) functionNamed(args ast.ArgList, s *scope) {
	name := args.Args().At(0).Value()
	a.quiet++
	current := a.expr(name, s)
	a.quiet--
	if !a.anyOf(current, isTextLiteral) {
		a.refine(name, s, refinement{to: a.arena.Callable(types.CallableSpec{})})
		return
	}
	declared := a.filter(current, func(atom types.Type) bool { return !isTextLiteral(atom) || a.functionName(atom) })
	if declared.Kind() != types.KindNever {
		a.refine(name, s, refinement{to: declared, exact: true})
	}
}

func (a *Analyzer) narrowInArray(args ast.ArgList, s *scope) {
	needle, hasNeedle := args.Find(0, inArrayNeedle, a.src.Text)
	haystack, hasHaystack := args.Find(1, inArrayHaystack, a.src.Text)
	if !hasNeedle || !hasHaystack {
		return
	}
	a.quiet++
	values := a.expr(haystack, s)
	a.quiet--
	a.refineNonEmpty(haystack, s)
	if !a.allOf(values, isArray) || !a.narrowable(needle) {
		return
	}
	_, v := a.keyValue(values)
	switch {
	case !settled(v):
	case a.comparesStrictly(args, s):
		a.refine(needle, s, refinement{to: v, exact: true})
	case a.allOf(v, fixedScalar):
		a.refine(needle, s, refinement{equal: v})
	}
}

// narrowAbsence keeps from a needle that in_array did not find the values that
// every haystack holds.
func (a *Analyzer) narrowAbsence(c ast.Expr, s *scope) {
	name, args, ok := a.calledFunction(c)
	if !ok || name != functionInArray {
		return
	}
	needle, hasNeedle := args.Find(0, inArrayNeedle, a.src.Text)
	haystack, hasHaystack := args.Find(1, inArrayHaystack, a.src.Text)
	if !hasNeedle || !hasHaystack || !a.narrowable(needle) {
		return
	}
	held := a.quietly(haystack, s).typ
	if held.Kind() != types.KindShape || held.IsUnion() {
		return
	}
	strict := a.comparesStrictly(args, s)
	for item := range held.Elems() {
		switch value := item.Value(); {
		case item.Optional() || value.IsUnion() || !fixedScalar(value) || isNaN(value):
		case strict:
			a.refine(needle, s, refinement{removed: value})
		default:
			a.refine(needle, s, refinement{unequal: value})
		}
	}
}

func (a *Analyzer) comparesStrictly(args ast.ArgList, s *scope) bool {
	strict, given := args.Find(strictArgument, inArrayStrict, a.src.Text)
	return given && a.quietly(strict, s).typ.Kind() == types.KindTrue
}

func (a *Analyzer) narrowIsA(args ast.ArgList, s *scope) { a.narrowInstance(args, false, s) }

func (a *Analyzer) narrowSubclass(args ast.ArgList, s *scope) { a.narrowInstance(args, true, s) }

func (a *Analyzer) narrowInstance(args ast.ArgList, stringsByDefault bool, s *scope) {
	list := args.Args()
	a.quiet++
	class, ok := a.isATarget(a.expr(list.At(testedClassArgument).Value(), s))
	allowString := stringsByDefault
	if list.Len() > allowStringArgument {
		allowString = a.expr(list.At(allowStringArgument).Value(), s).Kind() != types.KindFalse
	}
	a.quiet--
	name := a.arena.ClassString(types.AnyClass, class)
	if !ok {
		class = a.arena.Object()
	}
	if allowString {
		class = a.arena.Union(class, name)
	}
	a.refine(list.At(0).Value(), s, refinement{to: class})
}

func (a *Analyzer) isATruth(args ast.ArgList, mark int) types.Truth {
	return a.instanceTestTruth(args, types.KindFalse, mark)
}

func (a *Analyzer) isSubclassTruth(args ast.ArgList, mark int) types.Truth {
	truth := a.instanceTestTruth(args, types.KindTrue, mark)
	if truth != types.AlwaysTruthy {
		return truth
	}
	list := args.Args()
	tested, _ := a.evaluatedType(list.At(0).Value(), mark)
	named, _ := a.evaluatedType(list.At(testedClassArgument).Value(), mark)
	parent, _ := a.isATarget(named)
	switch {
	case a.allOf(tested, func(t types.Type) bool { return a.isOtherClass(a.testedClass(t), parent) }):
		return types.AlwaysTruthy
	case a.allOf(tested, func(t types.Type) bool { return a.isClassItself(a.testedClass(t), parent) }):
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

func (a *Analyzer) testedClass(t types.Type) types.Type {
	if t.Kind() == types.KindClassStringLit {
		return a.arena.Instance(t.Class())
	}
	if class, ok := a.isATarget(t); ok {
		return class
	}
	return t
}

func (a *Analyzer) isClassItself(t, other types.Type) bool {
	if t.Kind() != types.KindNamed || other.Kind() != types.KindNamed || !t.Instance() && !a.isFinal(t) {
		return false
	}
	class, known := a.classNamed(t.Class())
	against, named := a.classNamed(other.Class())
	return known && named && class.Name() == against.Name()
}

func (a *Analyzer) isOtherClass(t, other types.Type) bool {
	if t.Kind() != types.KindNamed || other.Kind() != types.KindNamed {
		return false
	}
	class, known := a.classNamed(t.Class())
	against, named := a.classNamed(other.Class())
	return known && named && class.Name() != against.Name()
}

func (a *Analyzer) instanceTestTruth(args ast.ArgList, allowsString types.Kind, mark int) types.Truth {
	list := args.Args()
	if list.Len() <= testedClassArgument || list.At(0).Value().Kind() == ast.KindAssign {
		return types.MaybeTruthy
	}
	tested, ok := a.evaluatedType(list.At(0).Value(), mark)
	named, isNamed := a.evaluatedType(list.At(testedClassArgument).Value(), mark)
	if !ok || !isNamed || !a.known(tested) {
		return types.MaybeTruthy
	}
	if list.Len() > allowStringArgument {
		allows, _ := a.evaluatedType(list.At(allowStringArgument).Value(), mark)
		if allows.IsNil() || allows.Kind() != types.KindTrue && allows.Kind() != types.KindFalse {
			return types.MaybeTruthy
		}
		allowsString = allows.Kind()
	}
	if allowsString == types.KindFalse && a.allOf(tested, isString) {
		return types.AlwaysFalsy
	}
	class, ok := a.isATarget(named)
	if !ok {
		return types.MaybeTruthy
	}
	if allowsString == types.KindTrue {
		class = a.arena.Union(class, a.arena.ClassString(types.AnyClass, class))
	}
	truth := a.relation(tested, class)
	if truth == types.AlwaysTruthy && named.Kind() == types.KindClassString {
		return types.MaybeTruthy
	}
	return truth
}

func (a *Analyzer) isATarget(t types.Type) (types.Type, bool) {
	switch t.Kind() {
	case types.KindClassStringLit:
		return a.arena.Named(t.Class(), types.Exact), true
	case types.KindStringLit:
		if k, ok := a.classNamed(t.Literal()); ok {
			return a.arena.Named(k.Name(), types.Exact), true
		}
	case types.KindClassString:
		if of := t.Of(); !of.IsNil() {
			return of, true
		}
	}
	return types.Type{}, false
}

func (a *Analyzer) memberNamed(object, member ast.Expr, s *scope) (string, string, bool) {
	base, ok := a.objectPath(object)
	if !ok {
		return token.TextNone, token.TextNone, false
	}
	a.quiet++
	name := a.expr(member, s)
	a.quiet--
	if name.Kind() != types.KindStringLit {
		return token.TextNone, token.TextNone, false
	}
	return base, name.Literal(), true
}

func (a *Analyzer) objectPath(object ast.Expr) (string, bool) {
	if object.Kind() != ast.KindVariable && !pathable(object) {
		return token.TextNone, false
	}
	return a.pathKey(object), true
}

func (a *Analyzer) propertyExists(args ast.ArgList, s *scope) {
	object, member := args.Args().At(0).Value(), args.Args().At(1).Value()
	a.holdsMember(object, a.quietly(object, s).typ, s)
	base, name, ok := a.memberNamed(object, member, s)
	if !ok {
		if base, held := a.objectPath(object); held && a.narrowable(member) {
			s.narrowPath(base+pathSeparator+token.TextVariablePrefix+a.pathKey(member), documented(a.arena.Mixed(types.MixedAny)))
		}
		return
	}
	key := a.memberKey(base, access{kind: propertyAccess, name: name})
	if s.find(key) >= 0 {
		return
	}
	s.narrowPresent(key, a.accessed(object, access{kind: propertyAccess, name: name, at: object.Span()}, s))
}

func (a *Analyzer) methodExists(args ast.ArgList, s *scope) {
	a.holdsMethod(args.Args().At(0).Value(), args.Args().At(1).Value(), s)
}

func (a *Analyzer) holdsMethod(object, member ast.Expr, s *scope) {
	object = assigned(object)
	base, name, ok := a.memberNamed(object, member, s)
	if !ok {
		if base, ok := a.objectPath(object); ok {
			s.narrowPath(methodGuard(base, token.TextNone), valued{})
		}
		a.holdsMember(object, a.quietly(object, s).typ, s)
		return
	}
	s.narrowPath(methodGuard(base, name), valued{})
	if strings.EqualFold(name, token.TextToString) {
		a.refine(object, s, refinement{to: a.arena.Named(token.TextStringable, types.Exact)})
		return
	}
	a.quiet++
	current := a.expr(object, s)
	a.quiet--
	switch {
	case a.allOf(current, isObject):
		if strings.EqualFold(name, token.TextInvoke) {
			a.refine(object, s, refinement{to: a.arena.Callable(types.CallableSpec{})})
		}
	case !a.allOf(current, stringLike):
		a.refine(object, s, refinement{to: classNameOrObject(a)})
	default:
		a.holdsMember(object, current, s)
	}
}

// holdsMember takes text for the name of a class once a member is found in the class.
func (a *Analyzer) holdsMember(object ast.Expr, held types.Type, s *scope) {
	named := func(atom types.Type) bool { return isString(atom) && !isTextLiteral(atom) && !isClassString(atom) }
	if a.anyOf(held, named) && a.allOf(held, func(atom types.Type) bool { return isObject(atom) || stringLike(atom) }) {
		a.refine(object, s, refinement{to: classNameOrObject(a)})
	}
}

func methodGuard(object, method string) string {
	var keyBuf [methodGuardBuffer]byte
	return string(appendMethodGuard(keyBuf[:0], object, method))
}

func appendMethodGuard(key []byte, object, method string) []byte {
	return append(token.AppendLowerASCII(append(append(key, object...), pathSeparator...), method), existsSuffix...)
}

func guardsMethodOf(rest string) bool {
	name, ok := strings.CutSuffix(rest, existsSuffix)
	name, member := strings.CutPrefix(name, pathSeparator)
	return ok && member && !strings.Contains(name, pathSeparator) && !strings.Contains(name, dimOpen)
}

// writtenProperty gives the property that a write to target changes, or changes a part of.
func (a *Analyzer) writtenProperty(target ast.Expr) (name string, known, ok bool) {
	for {
		switch target.Kind() {
		case ast.KindArrayDimFetch:
			target = ast.Narrow[ast.ArrayDimFetch](target).Array()
		case ast.KindPropertyFetch:
			name, known = codex.PropertyName(ast.Narrow[ast.PropertyFetch](target), a.src.Text)
			return name, known, true
		default:
			return token.TextNone, false, false
		}
	}
}

func (s *scope) copyMethodGuards(from *scope, object, to string) {
	from.vars.under(object, func(_ int, v *variable) {
		if rest, under := strings.CutPrefix(v.name, object); under && guardsMethodOf(rest) {
			s.narrowPath(to+rest, valued{})
		}
	})
}

func (a *Analyzer) copyUndeclared(s *scope, object, to string, taken types.Type) {
	s.vars.under(object, func(_ int, v *variable) {
		if v.maybe || !strings.HasPrefix(v.name, object) {
			return
		}
		if holder, name, ok := splitPropertyPath(v.name); ok && holder == object && a.anyOf(taken, func(atom types.Type) bool { return a.leavesUndeclared(atom, name) }) {
			s.narrowPath(to+pathSeparator+name, v.valued)
		}
	})
}

func (a *Analyzer) leavesUndeclared(atom types.Type, property string) bool {
	if atom.Kind() != types.KindNamed {
		return atom.Kind() == types.KindObject
	}
	k, ok := a.classNamed(atom.Class())
	if !ok {
		return false
	}
	_, declared := k.Property(property)
	return !declared
}

func (a *Analyzer) shareMethodGuards(s, from *scope) {
	if s.exited || from.exited {
		return
	}
	for _, v := range from.vars.of(pathVariable) {
		at := strings.LastIndex(v.name, pathSeparator)
		if !v.path || at < 0 || !guardsMethodOf(v.name[at:]) {
			continue
		}
		method := strings.TrimSuffix(v.name[at+len(pathSeparator):], existsSuffix)
		if held, ok := s.get(v.name[:at]); ok && a.allOf(held.typ, func(atom types.Type) bool { return a.declaresMethod(atom, method) }) {
			s.narrowPath(v.name, valued{})
		}
	}
}

func (a *Analyzer) declaresMethod(atom types.Type, name string) bool {
	if atom.Kind() != types.KindNamed {
		return false
	}
	k, ok := a.classNamed(atom.Class())
	if !ok {
		return false
	}
	_, declared := k.Method(name)
	return declared
}

func (a *Analyzer) callablePairExists(args ast.ArgList, s *scope) {
	if args.Args().Len() == 0 {
		return
	}
	array, ok := ast.As[ast.Array](args.Args().At(0).Value())
	if !ok || array.Items().Len() != codex.CallablePairItems {
		return
	}
	object, method := array.Items().At(0), array.Items().At(1)
	for _, item := range [...]ast.ArrayItem{object, method} {
		if item.Unpack() || !item.Key().IsNil() {
			return
		}
	}
	a.holdsMethod(object.Value(), method.Value(), s)
}

func (a *Analyzer) methodGuarded(object ast.Expr, name string, s *scope) bool {
	base, ok := a.objectPath(object)
	if !ok {
		return false
	}
	a.keyBuf = appendMethodGuard(a.keyBuf[:0], base, name)
	return s.has(a.keyBuf)
}

func (a *Analyzer) narrowMask(b ast.Binary, s *scope, truthy bool) {
	if !pure(b.Left()) || !pure(b.Right()) {
		return
	}
	a.quiet++
	current := a.orMixed(a.binary(b.Op().Canonical(), b.Left(), b.Right(), s))
	a.quiet--
	kind := types.MixedFalsy
	if truthy {
		kind = types.MixedTruthy
	}
	key := a.maskKey(b.Left(), b.Right())
	s.narrowPath(key, documented(a.refinedType(current, refinement{to: a.arena.Mixed(kind), exact: true})))
	a.when(s, key, truthy)
}

func (a *Analyzer) maskKey(left, right ast.Expr) string {
	a.keyBuf = a.appendBinary(a.keyBuf[:0], token.Ampersand, left, right)
	return a.heldKey(a.src.Text[left.Span().Start:right.Span().End])
}

func (a *Analyzer) operandKey(e ast.Expr) string {
	a.keyBuf = a.appendOperand(a.keyBuf[:0], e)
	return a.heldKey(e.Span().Text(a.src.Text))
}

func (a *Analyzer) requireKey(array ast.Expr, offset types.Type, s *scope) {
	v, ok := ast.As[ast.Variable](array)
	if !ok || offset.IsNil() {
		return
	}
	key := a.arena.CastKey(offset)
	if !literalKey(key) {
		return
	}
	name := ast.VariableName(a.src.Text, v)
	i := s.find(name)
	if i < 0 || s.vars.at(i).typ.IsNil() {
		return
	}
	s.vars.edit(i).valued = s.vars.at(i).each(func(array types.Type) types.Type { return a.holdingKey(array, key) })
}

func (a *Analyzer) holdingKey(array, key types.Type) types.Type {
	if array.IsNil() {
		return array
	}
	holding := a.filter(array, func(atom types.Type) bool {
		return (a.offsetAccessible(atom) || a.maybeOffsetAccessible(atom)) && (!isString(atom) || key.Kind() != types.KindStringLit) &&
			(atom.Kind() != types.KindShape || a.shapePresence(atom, key) != absent)
	})
	if atoms := slices.Collect(holding.Atoms()); generalArrays(atoms) {
		holding = a.filter(holding, func(atom types.Type) bool { return !a.generalArrayLacks(atom, key) })
	}
	return a.arena.Map(holding, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindShape {
			return types.Type{}, false
		}
		return a.required(atom, key)
	})
}

func (a *Analyzer) required(shape, key types.Type) (types.Type, bool) {
	if a.restHolds(shape, key) {
		return a.arena.WithItem(shape, key, a.orMixed(shape.Value())), true
	}
	return a.withItems(shape, func(item types.Type) types.Type {
		if item.Optional() && types.Equal(item.Key(), key) {
			return a.arena.ShapeItem(key, item.Value(), false)
		}
		return item
	})
}

func (a *Analyzer) restHolds(shape, key types.Type) bool {
	if !types.KeyedShape(shape) || !shape.Unsealed() {
		return false
	}
	_, listed := a.arena.ItemOf(shape, key)
	return !listed
}

func (a *Analyzer) withItems(shape types.Type, held func(item types.Type) types.Type) (types.Type, bool) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	changed := false
	for item := range shape.Elems() {
		kept := held(item)
		changed = changed || !types.Equal(kept, item)
		a.typeBuf = append(a.typeBuf, kept)
	}
	if !changed {
		return types.Type{}, false
	}
	return a.arena.Shape(shape.SpecWith(a.typeBuf[mark:])), true
}

// rememberCondition links what an assigned test says of other variables to the
// variable it is assigned to. The arms of a ternary would have to run again for it.
func (a *Analyzer) rememberCondition(as ast.Assign, s *scope) {
	v, ok := ast.As[ast.Variable](as.Target())
	if !ok || s.exited {
		return
	}
	subject := ast.VariableName(a.src.Text, v)
	a.rememberNotFalse(as.Value(), v, s)
	a.rememberEdge(as.Value(), as.Target(), s)
	a.indexAssigned(v, as, s)
	if as.Value().Kind() == ast.KindTernary || !a.checked(as.Value()) && !a.specified(as.Value()) && !a.countedValue(as.Value()) && !castsToBool(as.Value()) {
		return
	}
	for _, truthy := range [...]bool{true, false} {
		branch := a.clone(s)
		a.quiet++
		a.narrow(as.Value(), branch, truthy)
		a.quiet--
		facts := a.listed.over(s.facts)
		for _, narrowed := range branch.vars.apart(&s.vars) {
			if narrowed.maybe || narrowed.name == subject || narrowed.typ.IsNil() && !narrowed.path {
				continue
			}
			before, ok := s.get(narrowed.name)
			if ok && !before.maybe && before.typ == narrowed.typ || !ok && !narrowed.path {
				continue
			}
			f := a.factOf(narrowed)
			f.subject, f.truthy, f.narrows = subject, truthy, true
			a.addFact(facts, f)
		}
		s.facts = facts.facts
		a.release(branch)
	}
}

func castsToBool(e ast.Expr) bool {
	c, ok := ast.As[ast.Cast](e)
	return ok && c.Token() == token.BoolCast
}

func (a *Analyzer) countedValue(e ast.Expr) bool {
	_, ok := a.counted(e)
	return ok
}

func (a *Analyzer) specified(e ast.Expr) bool {
	call, ok := a.asserting.at(e.ID())
	return ok && (call.asserts || !call.specs.empty() || call.guarded)
}

func (a *Analyzer) comparedResult(side, other ast.Expr, s *scope, positive bool) bool {
	returns, ok := a.resultType(side)
	if !ok {
		return false
	}
	a.quiet++
	value := a.expr(other, s)
	a.quiet--
	if !literal(value) {
		return false
	}
	rest := a.check.Subtract(a.arena, a.expand(a.branches(returns)), value, &a.cases)
	switch {
	case types.Truthiness(value) == types.AlwaysTruthy && types.Truthiness(rest) == types.AlwaysFalsy:
		a.narrow(side, s, positive)
	case types.Truthiness(value) == types.AlwaysFalsy && types.Truthiness(rest) == types.AlwaysTruthy:
		a.narrow(side, s, !positive)
	case value.Kind() == types.KindFalse && !positive:
		a.narrowNotFalse(side, s)
		return false
	case isBoolean(value) && (value.Kind() == types.KindTrue) == positive:
		a.applyDeclaredAssertions(side, s, codex.AssertsIfTrue)
		return false
	case isBoolean(value):
		a.applyDeclaredAssertions(side, s, codex.AssertsIfFalse)
		return false
	default:
		return false
	}
	return true
}

func (a *Analyzer) resultType(e ast.Expr) (types.Type, bool) {
	if tests(e) || castsToBool(e) {
		return a.arena.Bool(), true
	}
	if call, ok := a.asserting.at(e.ID()); ok {
		return call.declared.member.Type(), true
	}
	c, ok := ast.As[ast.Call](e)
	if !ok {
		return types.Type{}, false
	}
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		return types.Type{}, false
	}
	fn, _, found := a.function(fetch.Name())
	if !found {
		return types.Type{}, false
	}
	return fn.Type(), true
}

func (a *Analyzer) containsConstant(e ast.Expr, name string) bool {
	switch e.Kind() {
	case ast.KindConstFetch:
		fetch := ast.Narrow[ast.ConstFetch](e)
		if r, ok := a.src.Names.Lookup(fetch.Name().ID()); ok {
			return r.Global() == name || r.Name == name
		}
		return fetch.Name().Span().Text(a.src.Text) == name
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return b.Op() == token.BitwiseOr && (a.containsConstant(b.Left(), name) || a.containsConstant(b.Right(), name))
	}
	return false
}
