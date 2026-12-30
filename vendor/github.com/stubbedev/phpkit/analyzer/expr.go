package analyzer

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var compoundOps = [token.NumKinds]token.Kind{
	token.PlusEqual: token.Plus, token.MinusEqual: token.Minus, token.MulEqual: token.Asterisk, token.DivEqual: token.Slash,
	token.ConcatEqual: token.Dot, token.ModEqual: token.Percent, token.AndEqual: token.Ampersand, token.OrEqual: token.BitwiseOr,
	token.XorEqual: token.BitwiseXor, token.ShiftLeftEqual: token.ShiftLeft, token.ShiftRightEqual: token.ShiftRight,
	token.CoalesceEqual: token.Coalesce, token.PowEqual: token.Pow,
}

var casts = [token.NumKinds]func(*types.Arena) types.Type{
	token.ArrayCast: func(a *types.Arena) types.Type {
		return a.MixedArray(types.MaybeEmpty)
	},
	token.UnsetCast: (*types.Arena).Null,
	token.VoidCast:  (*types.Arena).Void,
}

// objectCast gives what a cast to object leaves. An object stays what it is, so inference
// and the proof rules take any object for a value that may be one, where PHPStan and Psalm
// say stdClass.
func (a *Analyzer) objectCast(operand types.Type) types.Type {
	plain := a.arena.Named(token.TextStdClass, types.Exact)
	kept := plain
	if a.inferred.reading != nil || a.strict&StrictBuiltins != 0 {
		kept = a.arena.Object()
	}
	if isUnknown(operand) {
		return kept
	}
	return a.arena.Map(operand, func(atom types.Type) (types.Type, bool) {
		switch {
		case isObject(atom):
			return atom, true
		case types.IsSealedShape(atom) && namesProperties(atom):
			return a.arena.Intersection(a.arena.ObjectShape(slices.Collect(atom.Elems()), false), plain), true
		case !cannotHoldObject(atom):
			return kept, true
		}
		return plain, true
	})
}

func namesProperties(shape types.Type) bool {
	for item := range shape.Elems() {
		if _, named := item.Key().StringValue(); !named {
			return false
		}
	}
	return shape.Len() > 0
}

func (a *Analyzer) arrayCast(operand types.Type) types.Type {
	if operand.Explicit() {
		return a.arena.Array(a.arena.ExplicitMixed(), a.arena.ExplicitMixed(), types.MaybeEmpty)
	}
	if isUnknown(operand) {
		return casts[token.ArrayCast](a.arena)
	}
	return a.arena.Map(operand, func(atom types.Type) (types.Type, bool) {
		switch {
		case isArray(atom):
			return atom, true
		case atom.Kind() == types.KindNull:
			return a.arena.Shape(types.ShapeSpec{}), true
		case isScalar(atom):
			return a.arena.Shape(types.ShapeSpec{Items: []types.Type{a.arena.ShapeItem(a.arena.IntLit(0), atom, false)}, List: true}), true
		}
		return casts[token.ArrayCast](a.arena), true
	})
}

func (a *Analyzer) castTo(cast token.Kind, operand types.Type) types.Type {
	ar := a.arena
	switch cast {
	case token.StringCast:
		return ar.ToString(operand)
	case token.IntCast:
		return ar.ToInt(operand)
	case token.FloatCast:
		return ar.ToFloat(operand)
	case token.BoolCast:
		return ar.ToBool(operand)
	case token.ArrayCast:
		return a.arrayCast(operand)
	case token.ObjectCast:
		return a.objectCast(operand)
	}
	if build := casts[cast]; build != nil {
		return build(ar)
	}
	return types.Type{}
}

func (a *Analyzer) explicitMixedArray() types.Type {
	return a.arena.Array(a.arena.ArrayKey(), a.arena.ExplicitMixed(), types.MaybeEmpty)
}

func (a *Analyzer) expr(e ast.Expr, s *scope) types.Type {
	t := a.resultOf(e, s)
	if !a.allOf(t, isVoid) || slices.Contains(a.flow.unused[a.flow.unusedAt:], e.ID()) {
		return t
	}
	null := a.arena.Null()
	if n := len(a.flow.evaluated); n > 0 && a.flow.evaluated[n-1].id == e.ID() {
		held := &a.flow.evaluated[n-1].valued
		*held = held.each(func(t types.Type) types.Type {
			if isVoid(t) {
				return null
			}
			return t
		})
	}
	return null
}

func (a *Analyzer) resultOf(e ast.Expr, s *scope) types.Type {
	if e.IsNil() {
		return types.Type{}
	}
	used := !slices.Contains(a.flow.unused[a.flow.unusedAt:], e.ID())
	if a.undefinedRead != definedRead && !readsPath(e.Kind()) {
		defer a.leaveUndefinedRead(a.leaveReadChain())
	}
	t := a.settleReached(e, s)
	switch {
	case a.rec == nil:
	case a.quiet > 0:
		a.rec.reevaluated(e, a.after(e, t))
	default:
		a.rec.evaluated(e, a.after(e, t))
	}
	if used && a.enabled.has(VoidResultUsed) && a.anyOf(t, isVoid) && a.allOf(t, voidOrNull) {
		a.voidUsed(e, t, s)
	}
	return t
}

func (a *Analyzer) settleReached(e ast.Expr, s *scope) types.Type {
	if !a.holdsConstants {
		return a.settle(e, s)
	}
	outer := a.enterReleases(s)
	defer func() { a.elsewhere = outer }()
	return a.settle(e, s)
}

func readsPath(kind ast.Kind) bool {
	switch kind {
	case ast.KindVariable, ast.KindVariableVariable, ast.KindArrayDimFetch, ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		return true
	}
	return false
}

func (a *Analyzer) nullForVoid(t types.Type) types.Type {
	if !t.IsUnion() || !a.anyOf(t, isVoid) || a.allOf(t, voidOrNull) {
		return t
	}
	return a.arena.Union(a.without(t, types.KindVoid), a.arena.Null())
}

func isVoid(atom types.Type) bool { return atom.Kind() == types.KindVoid }

func voidOrNull(atom types.Type) bool { return isVoid(atom) || isNull(atom) }

func (a *Analyzer) voidUsed(e ast.Expr, t types.Type, s *scope) {
	var callee ast.Node
	var receiver ast.Expr
	nullsafe := false
	switch e.Kind() {
	case ast.KindCall:
		callee = ast.Narrow[ast.Call](e).Callee().Node()
		receiver = ast.Narrow[ast.Call](e).Callee()
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](e)
		callee, receiver, nullsafe = m.Name().Node(), m.Object(), m.Nullsafe()
	case ast.KindStaticCall:
		c := ast.Narrow[ast.StaticCall](e)
		callee, receiver = c.Name().Node(), c.Class()
	case ast.KindYield, ast.KindYieldFrom, ast.KindMatch:
		a.report(named(VoidExpressionUsed, e.Span(), e.Span().Text(a.src.Text)))
		return
	default:
		return
	}
	if !nullsafe {
		void, nullable := isVoid(t), a.nullable(receiver, s)
		if a.strict&StrictNulls != 0 && (nullable || !void) || !nullable && !void {
			return
		}
	}
	a.report(named(VoidResultUsed, e.Span(), callee.Span().Text(a.src.Text)))
}

func (a *Analyzer) nullable(receiver ast.Expr, s *scope) bool {
	if a.namedClass(receiver) {
		return false
	}
	mark := len(a.flow.evaluated)
	defer func() { a.flow.evaluated = a.flow.evaluated[:mark] }()
	return a.anyOf(a.quietlyApart(receiver, s).typ, isNull)
}

func (a *Analyzer) magicConst(c ast.MagicConst) types.Type {
	if c.Token() == token.PropertyConst {
		return a.arena.StringLit(a.fn.hooked)
	}
	a.magicContext(c, a.magicScope())
	switch c.Token() {
	case token.FunctionConst, token.MethodConst:
		if a.fn.closure || a.fn.lambda != noLambda {
			return a.arena.String(types.Literal | types.NonFalsy)
		}
		return a.arena.StringLit(a.runningName(c.Token()))
	}
	src := a.src
	if a.traitScope() {
		src.In.Kind = symbols.Trait
	}
	return codex.MagicConstType(a.arena, c, src)
}

func (a *Analyzer) runningName(constant token.Kind) string {
	named := a.fn.subject
	switch {
	case constant == token.FunctionConst:
		named.class = token.TextNone
	case a.fn.trait != (codex.Class{}):
		named.class = a.fn.trait.Name()
	}
	if named.class == token.TextNone {
		return named.name
	}
	return named.class + token.TextDoubleColon + named.name
}

func (a *Analyzer) exprType(e ast.Expr, s *scope) types.Type {
	ar := a.arena
	a.dynamicNames(e)
	if a.fn.pure {
		a.impurePoints(e.Node())
	}
	switch e.Kind() {
	case ast.KindLiteral:
		return codex.LiteralType(ar, ast.Narrow[ast.Literal](e), a.src.Text)
	case ast.KindInterpolatedString:
		return a.interpolated(ast.Narrow[ast.InterpolatedString](e), s)
	case ast.KindMagicConst:
		return a.magicConst(ast.Narrow[ast.MagicConst](e))
	case ast.KindVariable:
		return a.variable(ast.Narrow[ast.Variable](e), s)
	case ast.KindVariableVariable:
		v := ast.Narrow[ast.VariableVariable](e)
		name := a.dynamicName(v.Name(), accessedVariable, s)
		key, keyed := a.dynamicKey(v)
		held, written := s.get(key)
		if !written && a.undefinedRead == definedRead {
			a.provenName(constantNames(name), v.Name(), accessedVariable)
		}
		if keyed && (written || !a.allOf(constantNames(name), s.holdsNamed)) {
			return a.orMixed(held.typ)
		}
		return a.namedVariables(v, name, s)
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](e)
		a.assignmentTarget(as)
		t := a.assignExpr(as, s)
		a.inferredStored(as, t, s)
		return t
	case ast.KindArray:
		return a.array(ast.Narrow[ast.Array](e), s)
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		if b.Op() == token.Pipe {
			return a.piped(b, s)
		}
		t := a.binary(b.Op().Canonical(), b.Left(), b.Right(), s)
		if b.Op() == token.Coalesce {
			a.keyBuf = a.appendOperand(a.keyBuf[:0], e)
			if i := s.findKey(a.keyBuf); i >= 0 {
				a.sourced = heldSource(s.vars.at(i).valued)
				return s.vars.at(i).typ
			}
		}
		return t
	case ast.KindUnary:
		return a.unary(ast.Narrow[ast.Unary](e), s)
	case ast.KindPostfix:
		p := ast.Narrow[ast.Postfix](e)
		operand := a.expr(p.Operand(), s)
		a.stepOperand(p.Op(), operand, p.Span())
		a.convertedStep(p.Op(), valuedOperand{operand, p.Operand()}, p.Span())
		a.steppedOperand(p.Op(), operand, p.Span())
		return operand
	case ast.KindTernary:
		return a.ternary(ast.Narrow[ast.Ternary](e), s)
	case ast.KindCast:
		c := ast.Narrow[ast.Cast](e)
		a.deprecatedCast(c)
		mark := len(a.flow.evaluated)
		operand := a.expr(c.Operand(), s)
		a.uselessCast(c, a.withOverflow(a.evaluated(c.Operand(), mark)))
		switch c.Token() {
		case token.StringCast:
			a.convertsToString(operand, conversionCast, c.Span())
			if a.anyOf(operand, a.refusesText) {
				return ar.UnresolvedMixed()
			}
			operand = a.objectsAsText(operand)
		case token.IntCast:
			a.convertsMixed(operand, conversionIntCast, c.Span())
			a.arrayToNumber(operand, conversionIntCast, c.Span())
			a.provenInteger(conversionIntCast, operand, c.Span())
			a.provenNumber(conversionIntCast, token.IntCast, operand, c.Span())
		case token.FloatCast:
			a.convertsMixed(operand, conversionFloatCast, c.Span())
			a.arrayToNumber(operand, conversionFloatCast, c.Span())
			a.provenNumber(conversionFloatCast, token.FloatCast, operand, c.Span())
		}
		return a.castTo(c.Token(), operand)
	case ast.KindInstanceOf:
		i := ast.Narrow[ast.InstanceOf](e)
		a.readLast(i.Operand(), i.Class(), s)
		a.expr(i.Operand(), s)
		target, known := a.class(i.Class(), s)
		s.cameToItsPlace(i.Class())
		if known && !target.dynamic {
			a.traitAsClass(target.class, i.Class().Span(), InvalidTraitUse)
		}
		a.instanceTarget(i.Class(), target.source)
		return ar.Bool()
	case ast.KindIsset:
		all, whole := alwaysSet, a.testedWhole
		for _, v := range ast.Narrow[ast.Isset](e).Vars().All() {
			outer := a.enterExistenceTest()
			a.testedWhole = v.ID()
			a.expr(v, s)
			a.testedWhole = whole
			a.leaveUndefinedRead(outer)
			switch found := a.checkSet(v, issetCheck, s); {
			case found == neverSet:
				all = neverSet
			case all == alwaysSet:
				all = found
			}
		}
		return a.setTruth(all, ar.True(), ar.False())
	case ast.KindEmpty:
		a.breach(DisallowedConstruct, e.Span(), msgDisallowed, constructEmpty)
		outer := a.enterExistenceTest()
		operand := ast.Narrow[ast.Empty](e).Operand()
		a.riskyOperand(operand, a.emptyOperand(operand, s))
		a.leaveUndefinedRead(outer)
		return a.setTruth(a.checkSet(operand, emptyCheck, s), ar.False(), ar.True())
	case ast.KindInclude:
		a.expr(ast.Narrow[ast.Include](e).Operand(), s)
		return a.included(ast.Narrow[ast.Include](e), s)
	case ast.KindEval:
		a.compiles(ast.Narrow[ast.Eval](e), a.expr(ast.Narrow[ast.Eval](e).Operand(), s))
		a.noteUnknown(UseCall, doubt{why: UnknownCode})
		a.unknownRan(s)
	case ast.KindExit:
		a.argsOf(declared{construct: true}, ast.Narrow[ast.Exit](e).Args(), s)
		return ar.Never()
	case ast.KindPrint:
		p := ast.Narrow[ast.Print](e)
		a.convertsToString(a.expr(p.Operand(), s), token.Print.Text(), p.Span())
		return ar.IntLit(1)
	case ast.KindClone:
		return a.cloned(ast.Narrow[ast.Clone](e), s)
	case ast.KindThrow:
		operand := ast.Narrow[ast.Throw](e).Operand()
		outer := a.flow.throwing
		a.flow.throwing = operand.ID()
		thrown := a.expr(operand, s)
		if e.ID() == a.flow.statement {
			thrown = a.annotated(token.TextNone, thrown)
		}
		a.thrown(thrown, operand.Span(), s)
		a.flow.throwing = outer
		return ar.Never()
	case ast.KindYield:
		y := ast.Narrow[ast.Yield](e)
		a.yieldPlace(y.Span())
		key := a.yieldedPart(y.Key(), a.expr(y.Key(), s), (*types.Arena).Int)
		value := a.yieldedPart(y.Value(), a.givenBack(y.Value(), s, a.yieldTarget), (*types.Arena).Null)
		a.yielded(y.Span(), key, value)
		a.generate(key, value)
		if !y.Value().IsNil() {
			a.flow.overflown |= a.after(y.Value(), value).overflows
		}
		a.handedOver(s)
		return a.orNext(a.generatorPart(a.expand(a.fn.returns), generatorSend))
	case ast.KindYieldFrom:
		operand := ast.Narrow[ast.YieldFrom](e).Operand()
		a.yieldPlace(e.Span())
		from, delegated := a.delegate(operand, s)
		a.checkIterable(from, operand.Span())
		a.traversedOn(operand, from, s)
		key, value := a.keyValue(from)
		if isUnknown(from) || a.allOf(from, a.iterableAtom) {
			a.yielded(e.Span(), key, value)
		}
		a.delegated(e.Span(), from)
		if delegated {
			key = a.arena.Never()
		}
		a.generate(key, value)
		a.handedOver(s)
		return a.generatorPart(from, generatorReturn)
	case ast.KindCall:
		returned := a.call(ast.Narrow[ast.Call](e), s)
		left, resized := a.sizeLeft(e, s)
		returned = a.written(returned, s)
		if resized {
			a.holdSize(left, s)
		}
		return a.callEffect(e, a.sized(e, returned, s), s)
	case ast.KindNew:
		return a.callEffect(e, a.written(a.newExpr(ast.Narrow[ast.New](e), s), s), s)
	case ast.KindMethodCall:
		return a.callEffect(e, a.written(a.methodCall(ast.Narrow[ast.MethodCall](e), s), s), s)
	case ast.KindStaticCall:
		return a.callEffect(e, a.written(a.staticCall(ast.Narrow[ast.StaticCall](e), s), s), s)
	case ast.KindPropertyFetch:
		return a.propertyFetch(ast.Narrow[ast.PropertyFetch](e), s)
	case ast.KindStaticPropertyFetch:
		return a.staticPropertyFetch(ast.Narrow[ast.StaticPropertyFetch](e), s)
	case ast.KindClassConstFetch:
		return a.classConstFetch(ast.Narrow[ast.ClassConstFetch](e), s)
	case ast.KindConstFetch:
		return a.constFetch(ast.Narrow[ast.ConstFetch](e), s)
	case ast.KindArrayDimFetch:
		return a.dimFetch(ast.Narrow[ast.ArrayDimFetch](e), s)
	case ast.KindClosure:
		c := ast.Narrow[ast.Closure](e)
		a.usageParams(e, c.Params())
		a.lambdaDeclared(c.Attrs(), c.Params(), c.ReturnType(), s)
		a.closureUses(c, s)
		a.closureKeeps(c, s)
		return a.lambda(e, s)
	case ast.KindArrowFunction:
		f := ast.Narrow[ast.ArrowFunction](e)
		a.usageParams(e, f.Params())
		a.lambdaDeclared(f.Attrs(), f.Params(), f.ReturnType(), s)
		return a.lambda(e, s)
	case ast.KindMatch:
		return a.match(ast.Narrow[ast.Match](e), s)
	}
	return types.Type{}
}

func (a *Analyzer) written(result types.Type, s *scope) types.Type {
	for i, w := range a.outs {
		if w.extended {
			s.extend(w.variable, w.valued)
		} else {
			s.set(w.variable, w.valued)
		}
		s.holderWritten(w.variable)
		a.referenceWritten(w.variable, w.at, s)
		if !slices.ContainsFunc(a.outs[:i], func(o written) bool { return o.at == w.at }) {
			a.foreachReferenceWritten(w.variable, w.at, s)
		}
	}
	a.outs = a.outs[:0]
	replaced := a.overwritten
	a.overwritten = nil
	for _, w := range replaced {
		a.overwrite(w.target, w.valued, s)
		if path, ok := a.pathOf(w.target); ok {
			s.holderWritten(path)
		}
		if w.target.Kind() == ast.KindPropertyFetch {
			a.mixedAssigned(w.target, w.typ, s)
		}
	}
	if a.overwritten == nil {
		a.overwritten = replaced[:0]
	}
	return result
}

func (a *Analyzer) willOverwrite(target ast.Expr, value valued) {
	next := overwritten{target, value}
	i := slices.IndexFunc(a.overwritten, func(w overwritten) bool { return w.target.ID() == target.ID() })
	if i < 0 {
		a.overwritten = append(a.overwritten, next)
		return
	}
	a.overwritten[i] = next
}

func (a *Analyzer) overwrite(target ast.Expr, value valued, s *scope) {
	a.sweptWritten(target, s)
	a.overwriteReferred(target, value, s)
}

func (a *Analyzer) overwriteReferred(target ast.Expr, value valued, s *scope) {
	if _, pathed := a.pathOf(target); !pathed && target.Kind() != ast.KindArrayDimFetch {
		a.aliasesWritten(target, s)
		a.staticWritten(target, s)
		a.writtenByName(target, s)
		return
	}
	silent, rec, sources, sourced := a.silence(a.enabled.without(assignedCodes)), a.rec, a.sources, a.sourced
	a.rec = nil
	computed := a.enterComputed(target)
	a.put(target, value, s)
	a.flow.computed = computed
	a.silent, a.rec, a.sources, a.sourced = silent, rec, sources, sourced
}

func (a *Analyzer) global(name string, unnamed types.Type) types.Type {
	for _, e := range a.hooks.globals {
		if t, ok := e.Global(a.arena, name); ok {
			return t
		}
	}
	return unnamed
}

func (a *Analyzer) variable(v ast.Variable, s *scope) types.Type {
	return a.variableNamed(ast.VariableName(a.src.Text, v), v.Expr(), s)
}

func (a *Analyzer) variableNamed(name string, v ast.Expr, s *scope) types.Type {
	got, ok := s.get(name)
	switch {
	case !ok && name == token.TextThis && a.atFileLevel():
		a.report(named(PossiblyUndefinedVariable, v.Span(), name))
		return types.Type{}
	case !ok && name == token.TextThis:
		a.report(named(UndefinedVariable, v.Span(), name))
		return types.Type{}
	case !ok && superglobals[name]:
		return a.superglobalHeld(name, s).typ
	case !ok && s.mayHold(name):
		return types.Type{}
	case !ok && a.creates(v):
		return types.Type{}
	case !ok:
		a.report(named(UndefinedVariable, v.Span(), name))
		if a.atFileLevel() {
			return a.arena.Mixed(types.MixedAny)
		}
		return a.arena.UnresolvedMixed()
	case got.maybe && !a.creates(v):
		a.report(named(PossiblyUndefinedVariable, v.Span(), name))
	}
	return got.typ
}

func (a *Analyzer) assignExpr(as ast.Assign, s *scope) types.Type {
	op := as.Op()
	if op != token.Equals {
		a.keysFirst(as.Target(), as.Value(), s)
	}
	if op == token.Equals {
		a.implicitArray(as, s)
		branched := as.Target().Kind() == ast.KindVariable && as.Value().Kind() == ast.KindTernary
		if branched {
			a.branchTarget = as.Target()
		}
		a.newForProperty(as, s)
		var before *scope
		dynamic, perName := a.readsOwnName(as)
		if perName {
			before = a.clone(s)
		}
		a.keysFirst(as.Target(), as.Value(), s)
		outer := a.assigning
		a.assigning = a.assignmentOf(as)
		introduces := a.introduces(as.Target(), s)
		kept := a.flow.kept
		if v, ok := ast.As[ast.Variable](as.Target()); ok && as.Value().Kind() == ast.KindNew && a.forgetsAliases() && !s.reachedElsewhere(ast.VariableName(a.src.Text, v)) {
			a.flow.kept = as.Value().ID()
		}
		value := a.after(as.Value(), a.assignedValue(as, s))
		a.flow.kept = kept
		if as.ByRef() {
			a.onlyAssigned(as.Value(), s)
			a.onlyAssigned(as.Target(), s)
			value = value.each(a.arena.Unjoined)
		} else {
			value = a.heldInItself(as, value, s)
		}
		a.counterReassigned(as.Target(), value.typ)
		a.assigning = outer
		passed := a.passedBefore(as.Value(), s)
		a.flow.mixed.summed = destructures(as.Target()) && a.sumsUnknown(as.Value(), s)
		a.noteSame(as.Target(), value, branched && a.branchTarget.IsNil(), s)
		a.annotationOfAssigned(as, value, s)
		if perName {
			a.assignPerName(dynamic, dynamicValue{expr: as.Value(), valued: value, before: before}, s)
			a.release(before)
			return value.typ
		}
		var slots []slotReference
		toItself := a.refersToItself(as)
		if name, refers := a.referenceTarget(as); refers && !toItself {
			slots = a.referencedSlots(name, as.Value(), s)
			for i := range slots {
				slots[i].from = int32(as.Span().Start) + 1
			}
			a.keepShared(name, as.Span(), s)
			s.detach(name)
			a.staticWritten(as.Value(), s)
		}
		a.detachParts(as.Target(), s)
		carried := a.referencesCarried(as, s)
		if !branched || !a.branchTarget.IsNil() {
			a.branchTarget = ast.Expr{}
			annotated := a.annotatedTarget(as.Target(), value)
			fresh := a.flow.fresh
			if introduces && !a.introduces(as.Target(), s) && a.onlyCaptures(as) || a.initializes(as) || a.keepsHeld(as.Target(), as.Value(), s) {
				a.flow.fresh = as.Target().ID()
			}
			if as.ByRef() {
				s.watched.log.binding(as.Target(), a.src.Text, func() { a.assignHeld(as, annotated, s) })
			} else {
				a.assignHeld(as, annotated, s)
			}
			a.flow.fresh = fresh
			a.holdsDefaults(as, value.typ, s)
			if annotated.typ != value.typ {
				a.annotatedReferenceAssigned(as.Target(), value)
			}
		} else {
			a.defined(ast.Narrow[ast.Variable](as.Target()), value)
		}
		a.refer(slots, s)
		if name, refers := a.referenceTarget(as); refers {
			a.handedReferred(name, as.Value(), s)
		}
		if !toItself {
			a.storeReferences(as, s)
		}
		a.carryReferences(as, carried, s)
		if !as.ByRef() && !passed && (!a.inClosure() || !a.fetchesOwnItem(as.Value())) {
			a.mixedAssigned(as.Target(), value.typ, s)
		}
		a.flow.mixed.summed = false
		a.rememberCast(as.Value(), s)
		a.rememberCondition(as, s)
		return value.typ
	}
	if op != token.ConcatEqual {
		outer := a.enterComputed(as.Target())
		defer func() { a.flow.computed = outer }()
	}
	before := len(a.issues)
	if op == token.CoalesceEqual {
		outer := a.enterUndefinedRead(issetRead)
		a.silence(offsetCodes)
		if a.infersAsPsalm() {
			a.silence(codes(MixedArrayAccess))
		}
		checked := a.pathHeldIn(as.Target(), s)
		current := a.evaluate(as.Target(), s)
		a.leaveUndefinedRead(outer)
		read := issueRange{before, len(a.issues)}
		held := a.checkSet(as.Target(), coalesceCheck, s)
		if held == neverSet {
			current = certain(a.arena.Never())
		}
		a.newForProperty(as, s)
		reached := held != alwaysSet || a.onlyDocumentedSet(as.Target(), current, held, s)
		assigned := a.fallback(coalescing{left: as.Target(), right: as.Value(), held: held, reached: reached}, s)
		a.checkCoalesceNeeded(coalescing{op: op, left: as.Target(), right: as.Value(), held: held, fallback: assigned.typ}, s)
		a.checkCoalescedOffsetValue(as.Target(), assigned.typ, s)
		if appends(as.Target()) {
			a.checkCompoundAppend(as.Target(), s)
		}
		if offset, ok := a.compoundOffset(as.Target(), s); ok {
			a.checkCompoundContainer(offset)
		}
		value := a.withoutNull(current)
		if !a.infersAsPsalm() || held != alwaysSet && (!isPropertyFetch(as.Target()) || !a.neverNull(current.typ)) {
			value = value.with(assigned, a.unionOf)
		}
		silenced := codes(InvalidOffsetValue)
		filled := a.flow.filled
		a.flow.filled = as.Target().ID()
		if isPropertyFetch(as.Target()) {
			a.overwrite(as.Target(), assigned, s)
			if !checked {
				s.forgetPath(a.pathKey(as.Target()))
			}
			silenced = silenced.union(propertyCodes)
		}
		values := a.silence(silenced)
		passed := a.passedBefore(as.Value(), s)
		a.filling(as, value.typ, held != alwaysSet, s, func() { a.assignRead(as.Target(), value, read, s) })
		a.flow.filled = filled
		a.provenFill(as.Target(), s)
		a.addReferences(as, s)
		if held != alwaysSet && !passed && !a.initialized(as.Target(), current.typ, s) {
			a.mixedAssigned(as.Target(), a.either(value.typ, assigned.typ), s)
		}
		a.silent = values
		a.sourced = heldSource(value)
		return value.typ
	}
	if writes(as.Value()) {
		a.evaluateFirst(as.Value(), s)
	}
	a.onlyAssigned(as.Target(), s)
	silenced := codes(InvalidOffsetWrite, InvalidArrayAccess)
	if appends(as.Target()) {
		a.checkCompoundAppend(as.Target(), s)
	}
	if offset, ok := a.compoundOffset(as.Target(), s); ok {
		a.checkCompoundContainer(offset)
		if a.compoundOffsetMaybeHeld(offset) {
			silenced = codes(InvalidArrayAccess)
		}
	}
	mark := len(a.flow.evaluated)
	pursued := a.pursued
	a.pursued = as.Target()
	result := a.binary(compoundOps[op], as.Target(), as.Value(), s)
	a.pursued = pursued
	value := normalized(result, a.nativeBinary(compoundOps[op], as.Target(), as.Value(), result, mark)).doubting(a.flow.doubts && a.doubtedSince(mark))
	if holdsInt(result) {
		value = value.overflowing(a.operationOverflows(compoundOps[op], a.evaluated(as.Target(), mark), a.evaluated(as.Value(), mark)))
	}
	value = a.heldInItself(as, value, s)
	if !a.peeking() {
		outer := a.silence(silenced)
		carried := a.referencesCarried(as, s)
		a.assignRead(as.Target(), value, issueRange{before, len(a.issues)}, s)
		a.carryReferences(as, carried, s)
		a.addReferences(as, s)
		a.mixedAssigned(as.Target(), value.typ, s)
		a.silent = outer
	}
	a.sourced = heldSource(value)
	return value.typ
}

func (a *Analyzer) fallback(c coalescing, s *scope) valued {
	left, right := c.left, c.right
	if c.held == neverSet || right.Kind() == ast.KindLiteral || right.Kind() == ast.KindConstFetch {
		return a.evaluate(right, s)
	}
	skipped := a.clone(s)
	outer := a.excludeEvaluated(c.held == alwaysSet, !c.reached, s)
	value := a.evaluate(right, s)
	s.exclusion = outer
	switch a.endingOf(right, value, s) {
	case endsHere:
		a.replace(s, skipped)
		a.isSet(left, s)
		return value
	case endsByTag:
		a.leaveDocumented(s, false)
	}
	if !s.vars.equal(&skipped.vars) {
		a.isSet(left, skipped)
	}
	a.absorb(s, skipped)
	a.release(skipped)
	return value
}

// keysFirst evaluates the keys and names in what is assigned to before the value, as PHP does.
// It reads those that are plain variables only when it writes.
func (a *Analyzer) keysFirst(target, value ast.Expr, s *scope) {
	switch target.Kind() {
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](target)
		a.keysFirst(d.Array(), value, s)
		a.keyFirst(d.Dim(), value, s)
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](target)
		a.keysFirst(p.Object(), value, s)
		a.keyFirst(p.Name(), value, s)
	case ast.KindStaticPropertyFetch:
		a.keyFirst(ast.Narrow[ast.StaticPropertyFetch](target).Name(), value, s)
	case ast.KindVariableVariable:
		a.keyFirst(ast.Narrow[ast.VariableVariable](target).Name(), value, s)
	}
}

func (a *Analyzer) keyFirst(key, value ast.Expr, s *scope) {
	if !key.IsNil() && !readLate(key) && (changes(key) || a.rewrites(value, key)) {
		a.evaluateFirst(key, s)
	}
}

// readLate tells whether PHP reads a key or a name in what is assigned to only when it writes.
func readLate(key ast.Expr) bool {
	switch key.Kind() {
	case ast.KindVariable, ast.KindLiteral, ast.KindIdentifierExpr, ast.KindConstFetch, ast.KindClassConstFetch:
		return true
	}
	return false
}

// readLast evaluates what follows a plain variable that it may write to first, for PHP reads that
// one only when it comes to the operator between them. Code that it calls may write to it by a
// reference.
func (a *Analyzer) readLast(first, following ast.Expr, s *scope) {
	if first.Kind() != ast.KindVariable || following.IsNil() {
		return
	}
	if evaluates(following, func(inner ast.Expr) bool { return runsOtherCode(inner) || a.writesTo(inner, first) }) {
		a.evaluateFirst(following, s)
	}
}

// cameToItsPlace no longer holds what an expression gave that was evaluated first, unless it
// writes: a test of it learns more once the call in it has checked its arguments.
func (s *scope) cameToItsPlace(e ast.Expr) {
	at := slices.IndexFunc(s.effects, func(taken evaluation) bool { return taken.id == e.ID() })
	if at >= 0 && !changes(e) {
		s.effects = slices.Delete(s.effects, at, at+1)
	}
}

func runsOtherCode(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindNew, ast.KindInclude, ast.KindEval:
		return true
	}
	return isCall(e)
}

// evaluateFirst evaluates what comes to its place in a statement only later, and which holds
// there what it gives now.
func (a *Analyzer) evaluateFirst(e ast.Expr, s *scope) {
	outer := a.flow.first
	a.flow.first = e.ID()
	a.expr(e, s)
	a.flow.first = outer
}

// changes tells whether evaluating an expression writes to a variable.
func changes(e ast.Expr) bool {
	return evaluates(e, func(inner ast.Expr) bool { return !writtenBy(inner).IsNil() })
}

// rewrites tells whether evaluating an expression writes to a variable that another one has.
func (a *Analyzer) rewrites(e, other ast.Expr) bool {
	return evaluates(e, func(inner ast.Expr) bool { return a.writesTo(inner, other) })
}

func (a *Analyzer) writesTo(e, other ast.Expr) bool {
	target := writtenBy(e)
	return !target.IsNil() && a.sharesVariable(target, other)
}

// writtenBy gives what an assignment or a step writes to.
func writtenBy(e ast.Expr) ast.Expr {
	if as, assigns := ast.As[ast.Assign](e); assigns {
		return as.Target()
	}
	if target, _, steps := stepped(e); steps {
		return target
	}
	return ast.Expr{}
}

// evaluates tells whether there is such an expression among those that evaluating one evaluates.
func evaluates(e ast.Expr, such func(inner ast.Expr) bool) bool {
	found := false
	ast.Walk(e, func(n ast.Node) bool {
		inner, ok := ast.As[ast.Expr](n)
		if found || !ok {
			return !found
		}
		found = such(inner)
		return !found && !isLambda(inner)
	})
	return found
}

func (a *Analyzer) newForProperty(as ast.Assign, s *scope) {
	if as.Value().Kind() == ast.KindNew {
		a.newProperty = a.targetPropertyType(as.Target(), s)
	}
}

func (a *Analyzer) assignedValue(as ast.Assign, s *scope) types.Type {
	if isLambda(as.Value()) {
		a.closurePlace.assigned = as.Span().Start
	}
	a.refersToResult(as, s)
	if as.ByRef() {
		outer := a.silence(createdOffsetCodes)
		defer func() { a.silent = outer }()
	}
	switch as.Target().Kind() {
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		return a.sendExpr(as.Value(), s, func() types.Type { return a.targetPropertyType(as.Target(), s) })
	}
	return a.expr(as.Value(), s)
}

func (a *Analyzer) assignRead(target ast.Expr, value valued, read issueRange, s *scope) {
	outer := a.reread
	a.reread = read
	a.assign(target, value, s)
	a.reread = outer
}

func (a *Analyzer) assignVariableVariable(v ast.VariableVariable, s *scope, valueOf func(name string) valued) {
	a.quiet++
	name := a.expr(v.Name(), s)
	a.quiet--
	a.checkDynamicName(v.Name(), name, accessedVariable, a.stringable)
	var buf [literalBuffer]string
	names, named := literalStrings(buf[:0], name)
	if !named {
		names = s.names()
	}
	if !named || slices.Contains(names, token.TextThis) {
		a.provenCaught(a.arena.Named(token.TextError, types.Exact), v.Span())
	}
	for _, n := range names {
		switch {
		case n == token.TextThis:
		case named && len(names) == 1:
			s.set(n, a.annotatedValue(n, valueOf(n)))
		default:
			a.assignPossibly(n, valueOf(n), s)
		}
	}
	if !named {
		s.extract()
	}
}

// writtenByName lets a write to a part of a variable that is named at run time, by a
// reference to it or by unsetting it, reach each variable that it may be.
func (a *Analyzer) writtenByName(target ast.Expr, s *scope) {
	v, ok := ast.As[ast.VariableVariable](itemRoot(target))
	if !ok {
		return
	}
	var buf [literalBuffer]string
	names, named := literalStrings(buf[:0], a.quietly(v.Name(), s).typ)
	if !named {
		a.anyMayBeWritten(a.anyWritten(), everyName, s)
		s.extract()
		return
	}
	for _, name := range names {
		if s.find(name) < 0 {
			s.maySet(name)
		}
		a.mayBeWritten(name, a.anyWritten(), s)
	}
}

func (a *Analyzer) namedVariables(v ast.VariableVariable, name types.Type, s *scope) types.Type {
	named := constantNames(name)
	if named.IsNil() {
		return a.arena.Mixed(types.MixedAny)
	}
	return a.eachName(named, func(name string) types.Type { return a.variableNamed(name, v.Expr(), s) })
}

func (s *scope) holdsNamed(name types.Type) bool { return s.surelyHolds(name.Literal()) }

func (a *Analyzer) dynamicKey(v ast.VariableVariable) (string, bool) {
	variable, ok := ast.As[ast.Variable](v.Name())
	if !ok || a.fn.lambda != noLambda {
		return token.TextNone, false
	}
	key := variable.Span().Text(a.src.Text)
	name, prefixed := strings.CutPrefix(key, token.TextVariablePrefix)
	return key, prefixed && name == ast.VariableName(a.src.Text, variable)
}

func (a *Analyzer) readsOwnName(as ast.Assign) (ast.VariableVariable, bool) {
	target, ok := ast.As[ast.VariableVariable](as.Target())
	if !ok || as.ByRef() {
		return target, false
	}
	own, ok := a.dynamicKey(target)
	reads := false
	if ok {
		ast.Walk(as.Value(), func(n ast.Node) bool {
			switch n.Kind() {
			case ast.KindClosure, ast.KindArrowFunction:
				return false
			case ast.KindVariableVariable:
				key, keyed := a.dynamicKey(ast.Narrow[ast.VariableVariable](n))
				reads = reads || keyed && key == own
			}
			return !reads && !isDeclaration(n)
		})
	}
	return target, reads
}

type dynamicValue struct {
	expr ast.Expr
	valued
	before *scope
}

func (a *Analyzer) assignPerName(target ast.VariableVariable, value dynamicValue, s *scope) {
	key, _ := a.dynamicKey(target)
	a.assignVariableVariable(target, s, func(name string) valued {
		held, ok := a.heldBefore(name, value.before, s)
		if !ok {
			return value.valued
		}
		own := a.evaluatedWith(variable{name: key, valued: held.valued, alias: held.alias, path: true}, value)
		current, defined := s.get(name)
		if defined && (isUnknown(own.typ) || isUnknown(current.typ) || !a.check.Contains(current.typ, own.typ)) {
			return value.valued
		}
		return own
	})
}

func (a *Analyzer) heldBefore(name string, before, after *scope) (variable, bool) {
	i := before.find(name)
	if i < 0 {
		return variable{valued: certain(a.arena.Null())}, a.presenceOf(name, before) == absent && a.presenceOf(name, after) == absent
	}
	held := before.vars.at(i)
	if held.alias == 0 {
		a.flow.aliases++
		held = before.vars.edit(i)
		held.alias = a.flow.aliases
	}
	if held.maybe {
		return variable{valued: held.with(certain(a.arena.Null()), a.either), alias: held.alias}, true
	}
	return *held, true
}

func (a *Analyzer) evaluatedWith(own variable, value dynamicValue) valued {
	defer a.observing()()
	fn, base, throws := a.fn, a.flow.base, a.openThrows()
	a.flow.base = a.covering()
	s := a.clone(value.before)
	s.vars.put(own)
	t := a.evaluate(value.expr, s)
	a.release(s)
	a.closeThrows(throws)
	a.fn, a.flow.base = fn, base
	return t
}

const literalBuffer = 4

func literalStrings(names []string, t types.Type) ([]string, bool) {
	if t.IsNil() {
		return nil, false
	}
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindStringLit {
			return nil, false
		}
		names = append(names, atom.Literal())
	}
	return names, true
}

func (a *Analyzer) assignHeld(as ast.Assign, value valued, s *scope) {
	if destructures(as.Target()) && (as.Value().Kind() == ast.KindVariable || a.recallable(as.Value())) {
		items := len(a.heldItems)
		a.rememberItems(as.Target(), as.Value(), s)
		a.assigning.items = len(a.heldItems) - items
		defer func() { a.heldItems = a.heldItems[:items] }()
	}
	a.replaces(as, s)
	v, ok := ast.As[ast.Variable](as.Target())
	if !ok {
		a.assign(as.Target(), value, s)
		a.linkStoredObject(as.Target(), as.Value(), value.typ, true, s)
		a.valueStored(as.Target(), as.Value(), value.typ, s)
		if as.Target().Kind() == ast.KindPropertyFetch || as.Target().Kind() == ast.KindStaticPropertyFetch {
			a.arrayKept(as.Value(), s)
		}
		return
	}
	origin := a.held(as.Value(), s)
	name := ast.VariableName(a.src.Text, v)
	if before, ok := s.get(name); !ok || before.maybe {
		a.flow.introduced = as.ID()
	}
	a.defined(v, value)
	own, spent := a.ownItems(name, as.Value(), value.typ, s)
	a.assign(as.Target(), value, s)
	a.linkObjectAlias(as.Target(), as.Value(), true, s)
	a.linkStoredObject(as.Target(), as.Value(), value.typ, true, s)
	a.valueStored(as.Target(), as.Value(), value.typ, s)
	s.enterStatesInPart(own, spent)
	if object, ok := a.objectPath(cloned(as.Value())); ok && object != name {
		s.copyMethodGuards(s, object, name)
		a.copyUndeclared(s, object, name, value.typ)
	}
	if isCall(origin) && !a.heldThrough(origin, name, s) || a.lentBy(origin) >= 0 || isLambda(origin) || a.leavesLiteral(origin) {
		s.hold(name, origin)
	}
	a.mirrorSource(as.Value(), name, value.typ, s)
}

func cloned(e ast.Expr) ast.Expr {
	if c, ok := ast.As[ast.Clone](e); ok {
		return c.Operand()
	}
	return e
}

func (a *Analyzer) assignTarget(target ast.Expr, value valued, s *scope) {
	if a.observesClosures() {
		a.storeClosures(target, value.typ, s)
	}
	a.dynamicNames(target)
	if s.references.live() > 0 {
		a.unmakeWritten(target, s)
		if s.references.anyNarrower() {
			a.targetWritten(target, s)
		}
		defer a.objectReplaced(target, s)
	}
	later := a.releasedLater(target, s)
	a.writeTarget(target, value, s)
	a.runsLater(later)
}

func (a *Analyzer) writeTarget(target ast.Expr, value valued, s *scope) {
	switch target.Kind() {
	case ast.KindVariable:
		name := ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](target))
		a.thisNamed(name, useAssigned, target.Span())
		annotated := a.annotatedValue(name, value)
		s.set(name, annotated)
		s.assigned(name, target.ID())
		if annotated.typ != value.typ {
			a.annotatedReferenceAssigned(target, value)
		}
		s.replaceSlots(name)
	case ast.KindVariableVariable:
		a.assignVariableVariable(ast.Narrow[ast.VariableVariable](target), s, func(string) valued { return value })
	case ast.KindArray, ast.KindList:
		a.destructure(target, value, s)
	case ast.KindPropertyFetch:
		a.assignProperty(ast.Narrow[ast.PropertyFetch](target), value, s)
	case ast.KindStaticPropertyFetch:
		a.assignStaticProperty(ast.Narrow[ast.StaticPropertyFetch](target), value, s)
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](target)
		v, ok := ast.As[ast.Variable](d.Array())
		if !ok {
			defer a.writtenByName(target, s)
			a.propertyOffsetModified(target, s)
			inner, nested := ast.As[ast.ArrayDimFetch](d.Array())
			var before *scope
			if nested && !rewritable(inner) && dimRooted(inner) {
				before = a.clone(s)
			}
			outer := a.silence(createdOffsetCodes)
			container := a.createdBy(d.Array(), s)
			key := a.keyAmong(a.evaluate(d.Dim(), s), container.typ)
			a.noteKey(d.Dim(), key.typ)
			a.silent = outer
			at := a.offsetTarget(d, container.typ, key.typ, s)
			a.offsetWrite(d, container.typ, key.typ, value.typ, s)
			if a.rec != nil {
				a.rec.expr(target, value)
			}
			if nested && rewritable(inner) {
				a.writeBackOffset(offsetWritten{at, container, key, value}, a.containerForWrite(inner, container, s), s)
				a.rememberOffset(d, key.typ, value, s)
				return
			}
			if before != nil {
				a.storeThrough(inner, a.storedIn(at, a.containerForWrite(inner, container, before), key, value), before, s)
				a.release(before)
				return
			}
			if p, ok := ast.As[ast.PropertyFetch](d.Array()); ok && !container.typ.IsNil() {
				a.quiet++
				object := a.expr(p.Object(), s)
				a.quiet--
				if object.Kind() == types.KindNamed {
					if k, ok := a.classNamed(object.Class()); ok {
						name, _ := codex.PropertyName(p, a.src.Text)
						a.offsetWrittenProperty(writtenProperty{p.Expr(), k, object, name}, offsetWritten{at, container, key, value}, s)
					}
				}
				if path, ok := a.pathOf(d.Array()); ok {
					a.rewriteOffset(dimWrite{container: path, array: container.typ, key: a.arena.CastKey(key.typ), count: at.count}, s, func() {
						stored := a.storedIn(at, container, key, value)
						s.writeObjectPath(path, stored.each(func(t types.Type) types.Type {
							if isUnknown(t) {
								return t
							}
							return a.storedProperty(object, p, t)
						}), s.rewritePath)
					})
					a.rememberOffset(d, key.typ, value, s)
				}
				a.rememberOffset(d, key.typ, value, s)
				return
			}
			if p, ok := ast.As[ast.StaticPropertyFetch](d.Array()); ok && !container.typ.IsNil() {
				a.quiet++
				target, known := a.class(p.Class(), s)
				a.quiet--
				if known {
					for name := range a.staticNames(p, s) {
						a.offsetWrittenProperty(writtenProperty{p.Expr(), target.class, a.arena.Named(target.class.Name(), types.Exact), name}, offsetWritten{at, container, key, value}, s)
					}
				}
			}
			if path, ok := a.pathOf(d.Array()); ok && !container.typ.IsNil() {
				a.rewriteOffset(dimWrite{container: path, array: container.typ, key: a.arena.CastKey(key.typ), count: at.count}, s, func() {
					s.forget(path)
					s.narrowPath(path, a.storedIn(at, container, key, value))
				})
				a.rememberOffset(d, key.typ, value, s)
				return
			}
			if r, ok := root(target); ok {
				s.mutateObject(ast.VariableName(a.src.Text, r), everyPath)
			}
			return
		}
		name := ast.VariableName(a.src.Text, v)
		current, found := s.get(name)
		if found && current.typ.IsNil() {
			a.throwingEffect()
			a.expr(d.Dim(), s)
			return
		}
		if a.rec != nil {
			a.rec.expr(d.Array(), current.valued)
		}
		var key valued
		if !d.Dim().IsNil() {
			key = a.keyAmong(a.evaluate(d.Dim(), s), current.typ)
			a.noteKey(d.Dim(), key.typ)
		}
		at := a.offsetTarget(d, current.typ, key.typ, s)
		a.offsetWrite(d, current.typ, key.typ, value.typ, s)
		held := a.heldOrMissing(current)
		a.rewriteOffset(dimWrite{container: name, array: held.typ, key: a.arena.CastKey(key.typ), value: value, count: at.count}, s, func() {
			if a.allOf(held.typ, isObject) && a.allOf(held.typ, a.offsetAccessible) {
				s.mutateObject(name, everyPath)
				return
			}
			if existing, ok := a.existingElement(held.typ, key.typ, value.typ); at.tracked && ok {
				written := a.storedIn(at, held, key, value)
				s.set(name, normalized(existing, written.native).overflowing(written.overflows))
				return
			}
			if d.Dim().IsNil() {
				s.extend(name, a.storedIn(at, held, key, value))
				return
			}
			s.set(name, a.storedIn(at, held, key, value))
		})
		if path, ok := a.pathOf(target); ok && !value.typ.IsNil() {
			s.narrowPath(path, value)
		}
		a.rememberOffset(d, key.typ, value, s)
	default:
		a.expr(target, s)
	}
}

func (a *Analyzer) createdBy(written ast.Expr, s *scope) valued {
	defer a.leaveCreating(a.enterCreating(written))
	return a.evaluate(written, s)
}

// givenBack evaluates what a function returns or yields. By reference that creates what is not
// there yet.
func (a *Analyzer) givenBack(value ast.Expr, s *scope, target func() types.Type) types.Type {
	if a.fn.head.returnsRef && !value.IsNil() {
		defer a.leaveCreating(a.enterCreating(value))
	}
	return a.sendExpr(value, s, target)
}

func (a *Analyzer) enterCreating(written ast.Expr) (outer ast.Expr) {
	outer, a.creating = a.creating, ast.Expr{}
	switch written.Kind() {
	case ast.KindArrayDimFetch, ast.KindVariable, ast.KindVariableVariable:
		a.creating = written
	}
	return outer
}

func (a *Analyzer) leaveCreating(outer ast.Expr) { a.creating = outer }

func fetchesConstant(e ast.Expr) bool {
	return e.Kind() == ast.KindConstFetch || e.Kind() == ast.KindClassConstFetch
}

func (a *Analyzer) creates(e ast.Expr) bool {
	for held := a.creating; !held.IsNil(); {
		if held.ID() == e.ID() {
			return true
		}
		d, ok := ast.As[ast.ArrayDimFetch](held)
		if !ok {
			return false
		}
		held = d.Array()
	}
	return false
}

func (a *Analyzer) undefinedRoot(e ast.Expr, s *scope) bool {
	v, ok := dimRoot(e)
	return ok && a.presenceOf(ast.VariableName(a.src.Text, v), s) == absent
}

func (a *Analyzer) typeless(e ast.Expr, s *scope) bool {
	p, ok := ast.As[ast.StaticPropertyFetch](e)
	if !ok {
		return a.undefinedRoot(e, s)
	}
	if !a.infersAsPsalm() || p.Name().Kind() == ast.KindVariable {
		return false
	}
	a.quiet++
	names := a.dynamicStaticNames(p, s)
	a.quiet--
	return names.NumAtoms() != 1
}

func dimRooted(d ast.ArrayDimFetch) bool {
	switch inner := d.Array(); inner.Kind() {
	case ast.KindVariable:
		return true
	case ast.KindArrayDimFetch:
		return dimRooted(ast.Narrow[ast.ArrayDimFetch](inner))
	}
	return false
}

func (a *Analyzer) storeThrough(d ast.ArrayDimFetch, value valued, before, s *scope) {
	keys := a.clone(before)
	a.quiet++
	performed := a.performAgain()
	var key valued
	if !d.Dim().IsNil() {
		key = a.evaluate(d.Dim(), keys)
	}
	inner, nested := ast.As[ast.ArrayDimFetch](d.Array())
	var name string
	var container valued
	if nested {
		container = a.containerForWrite(inner, a.createdBy(d.Array(), keys), keys)
	} else {
		name = ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](d.Array()))
		current, _ := keys.get(name)
		container = current.valued
	}
	at := a.offsetTarget(d, container.typ, key.typ, keys)
	performed()
	a.quiet--
	a.release(keys)
	if nested {
		a.storeThrough(inner, a.storedIn(at, container, key, value), before, s)
		return
	}
	current, _ := s.get(name)
	held := a.heldOrMissing(current)
	a.rewriteOffset(dimWrite{container: name, array: held.typ, key: a.arena.CastKey(key.typ), value: value, count: at.count}, s, func() {
		if held.nothingKnown() {
			s.set(name, held)
			return
		}
		s.set(name, a.storedIn(at, held, key, value))
	})
}

// heldOrMissing gives what an item is written to: what a variable holds, or null as well
// where it may not be there, which the write makes an array of its own.
func (a *Analyzer) heldOrMissing(v variable) valued {
	held := v.each(a.uncalled)
	if !v.maybe {
		return held
	}
	return held.with(certain(a.arena.Null()), a.either)
}

func rewritable(d ast.ArrayDimFetch) bool {
	if !d.Dim().IsNil() && !pure(d.Dim()) && (dimRooted(d) || !repeatable(d.Dim())) {
		return false
	}
	switch inner := d.Array(); inner.Kind() {
	case ast.KindVariable, ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		return true
	case ast.KindArrayDimFetch:
		return rewritable(ast.Narrow[ast.ArrayDimFetch](inner))
	}
	return pathable(d.Array())
}

func repeatable(e ast.Expr) bool {
	repeats := true
	ast.Walk(e, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindAssign, ast.KindPostfix, ast.KindClosure, ast.KindArrowFunction, ast.KindYield, ast.KindYieldFrom:
			repeats = false
		case ast.KindUnary:
			if op := ast.Narrow[ast.Unary](n).Op(); op == token.Increment || op == token.Decrement {
				repeats = false
			}
		}
		return repeats
	})
	return repeats
}

func pure(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindVariable, ast.KindLiteral, ast.KindConstFetch, ast.KindClassConstFetch:
		return true
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return pure(b.Left()) && pure(b.Right())
	case ast.KindPropertyFetch, ast.KindMethodCall, ast.KindArrayDimFetch, ast.KindStaticPropertyFetch:
		return pathable(e)
	case ast.KindCast:
		return pure(ast.Narrow[ast.Cast](e).Operand())
	case ast.KindCall:
		c := ast.Narrow[ast.Call](e)
		return c.Callee().Kind() == ast.KindConstFetch && !c.Args().RestPlaceholder() && allPure(c.Args())
	}
	return false
}

func allPure(args ast.ArgList) bool {
	for _, arg := range args.Args().All() {
		if arg.Unpack() || !pure(arg.Value()) {
			return false
		}
	}
	return true
}

func element(t types.Type) types.Type {
	if t.Kind() == types.KindNever {
		return types.Type{}
	}
	return t
}

func (a *Analyzer) stored(d offsetTarget, container, key, value types.Type) types.Type {
	if !container.IsNil() {
		container = a.uncalled(a.unfolded(container))
	}
	written := a.storedAt(d.ArrayDimFetch, container, key, value)
	if d.tracked && !container.IsNil() && a.allOf(container, types.Type.IsList) && a.offsetPresence(container, key) != absent {
		return a.asLists(written)
	}
	return written
}

func (a *Analyzer) asLists(arrays types.Type) types.Type {
	return a.arena.Map(arrays, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindArray {
			return atom, true
		}
		return a.arena.List(atom.Value(), sizeOf(atom.NonEmpty())), true
	})
}

// storedInUnknown gives an unknown value once an offset of it is written, which makes an
// array of null and of false.
func (a *Analyzer) storedInUnknown(container types.Type) types.Type {
	if container.Subtracted().IsNil() || a.check.Disjoint(container, a.arena.Union(a.arena.Null(), a.arena.False())) {
		return container
	}
	return a.arena.Union(container, a.arena.MixedArray(types.NonEmptySize))
}

func (a *Analyzer) storedAt(d ast.ArrayDimFetch, container, key, value types.Type) types.Type {
	switch {
	case container.Kind() == types.KindNever:
		return container
	case container.Kind() == types.KindMixed:
		return a.storedInUnknown(container)
	case unboundTemplate(container):
		return a.arena.ExplicitMixed()
	}
	failed := a.arena.UnresolvedMixed()
	if !container.IsNil() {
		if container = a.scalarsTakingOffsets(a.offsetReceiver(container)); container.Kind() == types.KindNever {
			return failed
		}
	}
	if a.anyOf(container, stringLike) && (d.Dim().IsNil() || !a.integerKey(key)) {
		others := a.filter(container, func(atom types.Type) bool { return !stringLike(atom) })
		refused := d.Dim().IsNil() || a.allOf(key, refusedByText)
		switch {
		case others.Kind() == types.KindNever && refused:
			return failed
		case others.Kind() == types.KindNever:
			return a.rewrittenText(container)
		case !refused:
			return a.arena.Union(a.storedAt(d, others, key, value), a.rewrittenText(container))
		}
		container = others
	}
	if !a.allOf(container, isObject) && a.spoiledByWrite(d, container, key, value) {
		return failed
	}
	if d.Dim().IsNil() {
		return a.appended(container, value)
	}
	return a.withElement(container, a.arena.CastKey(key), value)
}

func refusedByText(key types.Type) bool {
	text, literal := key.StringValue()
	digits := strings.TrimLeft(text, token.TextSpaces+printfSigns)
	return isArray(key) || isObject(key) || literal && (digits == token.TextNone || !token.IsDigit(digits[0]))
}

func (a *Analyzer) rewrittenText(container types.Type) types.Type {
	texts := a.filter(container, stringLike)
	if a.allOf(texts, nonEmptyText) {
		return a.arena.String(types.NonEmpty)
	}
	return a.arena.String(0)
}

// scalarsTakingOffsets names what PHP writes an offset of among the values of a type that
// stands for several kinds of scalars: strings, and false, which becomes an array.
func (a *Analyzer) scalarsTakingOffsets(container types.Type) types.Type {
	return a.arena.Map(container, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindScalar:
			return a.arena.Union(a.arena.String(0), a.arena.False()), true
		case types.KindArrayKey:
			return a.arena.String(0), true
		case types.KindNumeric:
			return a.arena.String(types.Numeric), true
		}
		return atom, true
	})
}

func (a *Analyzer) offsetReceiver(container types.Type) types.Type {
	accessible := func(atom types.Type) bool {
		return stringLike(atom) || atom.Kind() == types.KindIterable || !isScalar(atom) && a.offsetAccessible(atom)
	}
	receiver := a.filter(container, func(atom types.Type) bool { return accessible(atom) || a.maybeOffsetAccessible(atom) })
	if a.allOf(receiver, accessible) {
		return receiver
	}
	return a.arena.Map(receiver, func(atom types.Type) (types.Type, bool) {
		if accessible(atom) {
			return atom, true
		}
		return a.arena.Intersection(atom, a.arena.Named(token.TextArrayAccess, types.Exact)), true
	})
}

func (a *Analyzer) orArrayKey(t types.Type) types.Type {
	if t.IsNil() {
		return a.arena.ArrayKey()
	}
	return t
}

func (a *Analyzer) integerKey(key types.Type) bool {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(key, a.typeBuf)
	return !key.IsNil() && !slices.ContainsFunc(a.typeBuf[mark:], func(atom types.Type) bool { return !isInt(atom) })
}

func neverInteger(key types.Type) bool {
	return !isInt(key) && scalarOrNull(key) || isArray(key) || isObject(key)
}

func (a *Analyzer) heldForWrite(d ast.ArrayDimFetch, held types.Type, s *scope) types.Type {
	held = element(held)
	if held.Kind() == types.KindMixed || !held.IsNil() && a.allOf(held, generalArray) {
		return held
	}
	if _, known := a.pathType(d.Expr(), s); known {
		return held
	}
	a.quiet++
	outer := a.createdBy(d.Array(), s).typ
	key := a.expr(d.Dim(), s)
	a.quiet--
	switch {
	case outer.Kind() == types.KindMixed:
		return outer
	case held.IsNil() && a.anyOf(outer, isObject):
		return a.arena.Mixed(types.MixedAny)
	case held.IsNil():
		return held
	}
	if _, known := a.literalPathHeld(d, key, s); known || a.offsetExists(outer, key) || a.anyOf(outer, isObject) || a.holdsEdge(d, outer) {
		return held
	}
	return a.arena.Union(held, a.arena.Shape(types.ShapeSpec{}))
}

func (a *Analyzer) withElement(array, key, value types.Type) types.Type {
	ar := a.arena
	if key.IsNil() {
		key = ar.Mixed(types.MixedAny)
	}
	if value.IsNil() {
		value = ar.Mixed(types.MixedAny)
	}
	if array.IsNil() {
		return a.vivified(key, value)
	}
	return ar.Map(array, func(atom types.Type) (types.Type, bool) {
		switch {
		case vivifies(atom):
			return a.vivified(key, value), true
		case isObject(atom):
			return atom, true
		case unboundTemplate(atom):
			anything := ar.Mixed(types.MixedAny)
			return ar.Union(ar.Array(anything, anything, types.NonEmptySize), ar.Named(token.TextArrayAccess, types.Exact)), true
		case stringLike(atom):
			return ar.String(types.NonEmpty), true
		case types.KeyedShape(atom) && literalKey(key):
			return a.arena.WithItem(atom, key, value), true
		case types.KeyedShape(atom) && (atom.Unsealed() || atom.Len() > 0 && !atom.IsList() || a.oneOfKeys(key)):
			return a.withSomeItem(atom, key, value), true
		}
		k, v := a.keyValue(atom)
		k = ar.EveryKey(atom, k)
		if atom.IsList() && isZeroLit(key) {
			return ar.List(ar.Union(v, value), types.NonEmptySize), true
		}
		if literalKey(key) {
			return ar.Array(ar.Union(k, key), ar.UnionInMixed(v, value), types.NonEmptySize), true
		}
		return ar.Array(ar.Union(k, key), ar.Union(v, value), types.NonEmptySize), true
	})
}

func (a *Analyzer) vivified(key, value types.Type) types.Type {
	if literalKey(key) {
		return a.arena.WithItem(a.arena.Shape(types.ShapeSpec{}), key, value)
	}
	if a.oneOfKeys(key) {
		return a.withSomeItem(a.arena.Shape(types.ShapeSpec{}), key, value)
	}
	return a.arena.Array(key, value, types.NonEmptySize)
}

func (a *Analyzer) oneOfKeys(key types.Type) bool {
	return key.NumAtoms() <= maxCountedItems && a.allOf(key, literalKey)
}

func vivifies(atom types.Type) bool {
	return atom.Kind() == types.KindNull || atom.Kind() == types.KindFalse
}

func literalKey(t types.Type) bool {
	return t.Kind() == types.KindIntLit || t.Kind() == types.KindStringLit
}

func (a *Analyzer) withSomeItem(shape, key, value types.Type) types.Type {
	ar := a.arena
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	moved := false
	for item := range shape.Elems() {
		if a.check.MayBeKey(key, item.Key()) {
			moved = moved || item.Optional() && len(a.typeBuf)-mark < shape.Len()-1
			item = ar.ShapeItem(item.Key(), ar.Union(item.Value(), value), item.Optional())
		}
		a.typeBuf = append(a.typeBuf, item)
	}
	spec := shape.SpecWith(a.typeBuf[mark:])
	spec.NonEmpty, spec.UnorderedKeys = true, spec.UnorderedKeys || moved
	if !a.allOf(key, literalKey) {
		spec.Unsealed = true
		spec.RestKey, spec.RestValue = key, value
		if shape.Unsealed() {
			spec.RestKey, spec.RestValue = ar.WithRest(shape, key, value)
		}
		return ar.Shape(spec)
	}
	for literal := range key.Atoms() {
		if _, ok := a.shapeItem(shape, literal); !ok {
			a.typeBuf = append(a.typeBuf, ar.ShapeItem(literal, value, true))
		}
	}
	spec.Items = a.typeBuf[mark:]
	added := len(spec.Items) - shape.Len()
	spec.List = shape.IsList() && (added == 0 || added == 1 && !hasOptionalItem(shape) && isList(spec.Items))
	spec.UnorderedKeys = !shape.KeyOrderKnown() || added > 1 || hasOptionalItem(shape)
	return ar.Shape(spec)
}

func (a *Analyzer) existingElement(array, key, value types.Type) (types.Type, bool) {
	if array.Kind() != types.KindArray || key.IsNil() || value.IsNil() || a.atomPresence(array, key) == absent {
		return types.Type{}, false
	}
	held := array.Value()
	if !a.allOf(held, isShape) || !a.allOf(value, isShape) {
		return types.Type{}, false
	}
	ar := a.arena
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for written := range value.Atoms() {
		if a.anyOf(written, hasOptionalItem) {
			for shape := range held.Atoms() {
				a.typeBuf = append(a.typeBuf, a.mergedShape(shape, written))
			}
			continue
		}
		merged := held
		for item := range written.Elems() {
			v := item.Value()
			if a.offsetPresence(merged, item.Key()) != absent {
				v = ar.Union(a.shapeValues(merged, item.Key()), v)
			}
			merged = ar.Map(merged, func(shape types.Type) (types.Type, bool) { return a.arena.WithItem(shape, item.Key(), v), true })
		}
		a.typeBuf = append(a.typeBuf, merged)
	}
	return ar.Array(array.Key(), ar.Union(a.typeBuf[mark:]...), types.NonEmptySize), true
}

func hasOptionalItem(shape types.Type) bool {
	for item := range shape.Elems() {
		if item.Optional() {
			return true
		}
	}
	return false
}

func (a *Analyzer) shapeValues(shapes, key types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for shape := range shapes.Atoms() {
		if v, ok := a.shapeItem(shape, key); ok {
			a.typeBuf = append(a.typeBuf, v)
		}
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) mergedShape(held, written types.Type) types.Type {
	ar := a.arena
	items := make([]types.Type, 0, held.Len()+written.Len())
	for item := range held.Elems() {
		presence := a.shapeHolds(written, item.Key())
		if presence == absent {
			items = append(items, item)
			continue
		}
		v, _ := a.shapeItem(written, item.Key())
		items = append(items, ar.ShapeItem(item.Key(), ar.Union(item.Value(), v), presence == maybePresent))
	}
	for item := range written.Elems() {
		if a.shapeHolds(held, item.Key()) == absent {
			items = append(items, item)
		}
	}
	return ar.Shape(types.ShapeSpec{Items: items, List: isList(items), UnorderedKeys: !held.KeyOrderKnown()})
}

func (a *Analyzer) appended(array, value types.Type) types.Type {
	if !array.IsNil() && a.allOf(array, func(atom types.Type) bool { return appendsItem(atom) || vivifies(atom) }) {
		return a.arena.Map(array, func(atom types.Type) (types.Type, bool) {
			if vivifies(atom) {
				atom = a.arena.Shape(types.ShapeSpec{})
			}
			return a.withAppended(atom, a.orMixed(value)), true
		})
	}
	if plainArray(array) && !array.IsList() {
		return a.arena.MixedArray(types.NonEmptySize)
	}
	if array.IsNil() || a.allOf(array, func(t types.Type) bool { return t.IsList() || vivifies(t) }) {
		var values []types.Type
		for i := range array.NumAtoms() {
			if atom := array.Atom(i); atom.IsList() {
				_, v := a.keyValue(atom)
				values = append(values, v)
			}
		}
		value = a.arena.Union(append(values, a.orMixed(value))...)
		if !array.IsNil() && !a.allOf(array, func(t types.Type) bool { return t.NextKey().IsNil() }) {
			return a.arena.Array(listKey(a.arena), value, types.NonEmptySize)
		}
		return a.arena.BoundedList(a.appendedBound(array), value, types.NonEmptySize)
	}
	return a.arena.Map(array, func(atom types.Type) (types.Type, bool) {
		if atom.IsList() || vivifies(atom) {
			return a.appended(atom, value), true
		}
		k, _ := a.keyValue(atom)
		return a.withElement(atom, a.appendedKey(atom, k), value), true
	})
}

// appendedKey gives the keys of an array that has some of the held ones after an item was
// appended to it. PHP starts at 0 where it had no integer among them.
func (a *Analyzer) appendedKey(array, held types.Type) types.Type {
	if held.Kind() == types.KindArrayKey || isUnknown(held) {
		return a.arena.ArrayKey()
	}
	integers := a.filter(held, isInt)
	if integers.Kind() == types.KindNever {
		return a.arena.Int()
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = append(a.typeBuf, integers)
	a.pushNextKeys(array, held, integers)
	return a.arena.Union(a.typeBuf[mark:]...)
}

// appendedKeys is appendedKey for any number of items.
func (a *Analyzer) appendedKeys(array, held types.Type) types.Type {
	key := a.appendedKey(array, held)
	if !a.allOf(key, isInt) {
		return key
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.pushNextKeys(array, held, a.filter(held, isInt))
	next := a.typeBuf[mark:]
	if len(next) == 0 {
		return key
	}
	least := slices.MinFunc(next, func(x, y types.Type) int { return cmp.Compare(x.IntValue(), y.IntValue()) })
	return a.arena.Union(key, a.arena.IntRange(types.Range{Min: least.IntValue(), HasMin: true}))
}

// pushNextKeys puts the keys that may follow the held integers onto typeBuf.
func (a *Analyzer) pushNextKeys(array, held, integers types.Type) {
	if !array.NonEmpty() || !a.allOf(held, isInt) || a.cb.Version() < token.PHP83 && a.anyOf(integers, mayBeNegative) {
		a.typeBuf = append(a.typeBuf, a.arena.IntLit(0))
	}
	for atom := range integers.Atoms() {
		if bound, ok := intBounds(atom); ok && bound.HasMax && bound.Max != math.MaxInt64 {
			a.typeBuf = append(a.typeBuf, a.arena.IntLit(bound.Max+1))
		}
	}
}

func mayBeNegative(integer types.Type) bool {
	bound := integer.Range()
	return !bound.HasMin || bound.Min < 0
}

func appendsItem(atom types.Type) bool {
	if !types.KeyedShape(atom) || atom.Len() >= arrayCountLimit {
		return false
	}
	for item := range atom.Elems() {
		if key := item.Key(); key.Kind() == types.KindIntLit && key.IntValue() == math.MaxInt64 {
			return false
		}
	}
	return true
}

const spareIndexes = 4

func intKey(item types.Type) (int64, bool) {
	key := item.Key()
	return key.IntValue(), key.Kind() == types.KindIntLit
}

// nextIndexes adds the keys that appending to a shape may give, that after its required
// items first. It is not ok where they are too many to tell.
func (a *Analyzer) nextIndexes(indexes []int64, shape types.Type) (next []int64, ok bool) {
	next = a.indexesAfterItems(indexes, shape)
	counted := shape.NextKey()
	if counted.IsNil() {
		return next, true
	}
	told := slices.Clone(next)
	next = next[:0]
	for atom := range counted.Atoms() {
		if atom.Kind() != types.KindIntLit && atom.Kind() != types.KindNull {
			return nil, false
		}
		for _, index := range told {
			if atom.Kind() == types.KindIntLit {
				index = max(index, atom.IntValue())
			}
			next = append(next, index)
		}
	}
	slices.Sort(next)
	return slices.Compact(next), true
}

func (a *Analyzer) indexesAfterItems(indexes []int64, shape types.Type) []int64 {
	afterNegative := a.cb.Version() >= token.PHP83
	next, held := int64(0), false
	for item := range shape.Elems() {
		if key, ok := intKey(item); ok && !item.Optional() && (key >= 0 || afterNegative) && (!held || key >= next) {
			next, held = key+1, true
		}
	}
	indexes = append(indexes, next)
	for item := range shape.Elems() {
		if key, ok := intKey(item); ok && item.Optional() && (key >= next || !held && afterNegative && key < 0) {
			indexes = append(indexes, key+1)
		}
	}
	return indexes
}

func (a *Analyzer) withAppended(shape, value types.Type) types.Type {
	ar := a.arena
	var buf [spareIndexes]int64
	indexes, ok := a.nextIndexes(buf[:0], shape)
	if !ok || shape.Unsealed() && a.mayBeKey(shape.Key(), ar.Int()) {
		held, _ := a.keyValue(shape)
		key := a.appendedKey(shape, ar.EveryKey(shape, held))
		if !a.allOf(key, isInt) {
			key = ar.Int()
		}
		return a.withElement(shape, key, value)
	}
	first, last := indexes[0], slices.Max(indexes)
	unsure := slices.ContainsFunc(indexes, func(index int64) bool { return index != first })
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	overwrites := false
	for item := range shape.Elems() {
		if key, ok := intKey(item); ok && slices.Contains(indexes, key) {
			filled := key == first && (shape.IsList() || last == first+1) && shape.NextKey().IsNil()
			item, overwrites = ar.ShapeItem(item.Key(), ar.Union(item.Value(), value), !filled), true
			indexes = slices.DeleteFunc(indexes, func(index int64) bool { return index == key })
		}
		a.typeBuf = append(a.typeBuf, item)
	}
	slices.Sort(indexes)
	for _, index := range slices.Compact(indexes) {
		a.typeBuf = append(a.typeBuf, ar.ShapeItem(ar.IntLit(index), value, unsure))
	}
	spec := shape.SpecWith(a.typeBuf[mark:])
	spec.List = spec.List && spec.NextKey.IsNil()
	spec.UnorderedKeys = spec.UnorderedKeys || overwrites && !spec.List
	spec.NextKey = types.Type{}
	return ar.Shape(spec)
}

func (a *Analyzer) appendedBound(lists types.Type) types.Type {
	if lists.IsNil() || !a.allOf(lists, func(t types.Type) bool { return !t.KeyBound().IsNil() }) {
		return types.Type{}
	}
	bound, _ := intBounds(a.arena.ListKey(lists))
	if bound.Max == math.MaxInt64 {
		return types.Type{}
	}
	bound.Max++
	return a.arena.IntRange(bound)
}

// rememberItems appends to the held items what s knows of each item of from that destructuring
// it into target reads, before the assignment replaces from.
func (a *Analyzer) rememberItems(target, from ast.Expr, s *scope) {
	for i, item := range codex.Destructured(target).All() {
		var held valued
		if !item.IsNil() {
			key := a.arena.IntLit(int64(i))
			if !item.Key().IsNil() {
				key = a.arena.CastKey(a.quietly(item.Key(), s).typ)
			}
			if literalKey(key) {
				if v, ok := s.get(a.itemPath(from, key)); ok {
					held = v.valued
				}
			}
		}
		a.heldItems = append(a.heldItems, held)
	}
}

func (a *Analyzer) destructure(target ast.Expr, value valued, s *scope) {
	held := a.heldItems[len(a.heldItems)-a.assigning.items:]
	a.assigning.items = 0
	if a.rec != nil {
		a.rec.expr(target, value)
	}
	if a.reports(codes(InvalidDestructuring)) && !a.destructurable(value.typ, target.Span()) {
		outer := a.silence(codes(InvalidDestructuring))
		defer func() { a.silent = outer }()
	}
	values := a.silence(codes(InvalidOffsetValue))
	defer func() { a.silent = values }()
	for i, item := range codex.Destructured(target).All() {
		if item.IsNil() {
			continue
		}
		key := a.arena.IntLit(int64(i))
		if !item.Key().IsNil() {
			key = a.expr(item.Key(), s)
			a.literalKey(key, item.Key())
		}
		a.destructuredOffset(value.typ, key, target.Span())
		site := offsetSite{node: target.ID(), span: target.Span(), key: item.Value().Span()}
		bound := value.each(func(t types.Type) types.Type {
			if a.anyOf(t, func(atom types.Type) bool { return !isArray(atom) && a.offsetAccessible(atom) }) {
				return a.offsetValue(site, t, key)
			}
			return a.destructured(t, a.arena.CastKey(key))
		}).missing(value.missable || a.mayLackItem(value.typ, key))
		if i < len(held) && !held[i].typ.IsNil() {
			bound = held[i]
		}
		a.assign(item.Value(), bound, s)
		a.followReferences(s)
		a.implicitlyRan(s, target.Node())
		a.mixedItem(item.Value(), value.typ, bound.typ, s)
		if v, ok := ast.As[ast.Variable](item.Value()); ok {
			s.bind(ast.VariableName(a.src.Text, v), boundUntraced)
			if a.rec != nil {
				a.rec.expr(item.Value(), bound)
			}
		}
	}
	a.relateParts(target, value.typ, s)
}

func (a *Analyzer) destructured(value, key types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range a.unfolded(value).Atoms() {
		switch {
		case atom.Kind() == types.KindNull:
		case isArray(atom):
			if v, ok := a.arrayElement(atom, key); ok {
				a.typeBuf = append(a.typeBuf, v)
			}
		case atom.Kind() == types.KindMixed && atom.Explicit():
			a.typeBuf = append(a.typeBuf, a.arena.ExplicitMixed())
		case atom.Kind() == types.KindMixed:
			return a.arena.Mixed(types.MixedAny)
		default:
			return types.Type{}
		}
	}
	if len(a.typeBuf) == mark {
		return types.Type{}
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) arrayElement(array, key types.Type) (types.Type, bool) {
	if array.Kind() == types.KindShape {
		if found, ok := a.shapeItem(array, key); ok {
			return found, true
		}
		if a.shapeLacks(array, key) {
			return types.Type{}, false
		}
		if v, ok := a.reachedItems(array, key); ok {
			return v, true
		}
	}
	return a.iteratedValue(array), true
}

func (a *Analyzer) reachedItems(shape, key types.Type) (types.Type, bool) {
	if key.IsNil() || isUnknown(key) {
		return types.Type{}, false
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range shape.Len() {
		if item := shape.At(i); a.anyOf(key, func(atom types.Type) bool { return reachesKey(atom, item.Key()) }) {
			a.typeBuf = append(a.typeBuf, item.Value())
		}
	}
	reached := len(a.typeBuf) - mark
	named := a.allOf(key, func(atom types.Type) bool {
		_, ok := a.arena.ItemOf(shape, atom)
		return ok
	})
	if shape.Unsealed() && !named {
		a.typeBuf = append(a.typeBuf, a.orMixed(shape.Value()))
	}
	return a.arena.UnionInMixed(a.typeBuf[mark:]...), named || reached < shape.Len() && (reached > 0 || shape.Unsealed())
}

func reachesKey(key, literal types.Type) bool {
	switch key.Kind() {
	case types.KindIntLit, types.KindStringLit:
		return types.Equal(key, literal)
	case types.KindInt:
		r := key.Range()
		return literal.Kind() == types.KindIntLit && (!r.HasMin || literal.IntValue() >= r.Min) && (!r.HasMax || literal.IntValue() <= r.Max)
	case types.KindString:
		return literal.Kind() == types.KindStringLit
	}
	return true
}

const arrayCountLimit = 256

func (a *Analyzer) unpackedKeySpan(key types.Type, item ast.ArrayItem, indexed bool) ast.Span {
	if a.features&FeatureCheckUnpackedKeys != 0 && (key.Kind() == types.KindIntLit && indexed || key.Kind() == types.KindStringLit && item.Value().Kind() == ast.KindArray) {
		return item.Span()
	}
	return ast.Span{}
}

func (a *Analyzer) array(arr ast.Array, s *scope) types.Type {
	return a.arrayOf(arr, s, func(e ast.Expr) types.Type { return a.expr(e, s) })
}

func (a *Analyzer) arrayOf(arr ast.Array, s *scope, valueOf func(ast.Expr) types.Type) types.Type {
	ar := a.arena
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	keys := autoKeys{resumes: a.cb.Version() >= token.PHP83, renumbers: a.renumbers()}
	shaped, implicit, filled, items := true, true, false, 0
	last := types.Type{}
	indexed, keyed := true, len(a.keySpans)
	defer func() { a.keySpans = a.keySpans[:keyed] }()
	a.typeBuf = slices.Grow(a.typeBuf, arr.Items().Len()*(arrayEntry+1))
	a.keySpans = slices.Grow(a.keySpans, arr.Items().Len())
	var target ast.Expr
	for _, item := range arr.Items().All() {
		if item.IsNil() {
			continue
		}
		if !item.Key().IsNil() && isLambda(item.Value()) {
			a.closurePlace.assigned = item.Span().Start
		}
		written := valueOf(item.Value())
		if item.ByRef() {
			a.createsTarget(item.Value())
			a.onlyAssigned(item.Value(), s)
			a.inferred.refers = true
		}
		value := a.orMixed(written)
		if item.Unpack() {
			value = a.withoutScalars(value)
			if a.reports(codes(InvalidArrayUnpacking)) {
				if reason, bad := a.refusesUnpacking(written); bad {
					a.report(typed(InvalidArrayUnpacking, item.Span(), reason, written))
				}
			}
			a.stringKeysUnpacked(written, item.Span(), unpackArray, token.PHP81)
			spread := len(a.typeBuf)
			if a.spreadShape(value, mark, &keys) {
				for ; spread < len(a.typeBuf); spread += arrayEntry {
					if !a.typeBuf[spread+entryItem].Optional() {
						items++
					}
					a.keySpans = append(a.keySpans, a.unpackedKeySpan(a.typeBuf[spread+entryKey], item, indexed))
				}
				implicit = implicit && (a.renumbers() || a.allOf(value, types.Type.IsList))
				continue
			}
			k, v := a.keyValue(value)
			k = a.spreadKey(k)
			renumbered := a.renumbers() || a.allOf(k, isInt)
			if renumbered {
				k = ar.Int()
			} else {
				k = a.recountedKey(k)
			}
			shaped, implicit, filled = false, implicit && renumbered, filled || a.allOf(value, nonEmptyArray)
			a.typeBuf = append(a.typeBuf, types.Type{}, k, v)
			a.keySpans, indexed = append(a.keySpans, ast.Span{}), false
			continue
		}
		if item.Key().IsNil() {
			if keys.most == callableTarget {
				target = item.Value()
			}
			at := item.Span()
			if !indexed {
				at = ast.Span{}
			}
			a.keySpans = append(a.keySpans, at)
			if !last.IsNil() {
				a.appendedTo(last, item.Span())
			}
			a.appendItem(value, false, mark, &keys)
			items++
			continue
		}
		given := valueOf(item.Key())
		a.literalKey(given, item.Key())
		a.mixedItemKey(given, arr.Span())
		a.provenKey(given, item.Key().Span())
		key := ar.CastKey(given)
		implicit = false
		a.noteKey(item.Key(), key)
		indexed = indexed && a.allOf(key, literalKey)
		a.keySpans = append(a.keySpans, item.Span())
		if a.anyOf(key, isLastKey) {
			last = ar.Array(key, value, types.NonEmptySize)
		}
		if key.Kind() == types.KindIntLit {
			keys.taken(key.IntValue())
			if key.IntValue() == callableTarget {
				target = item.Value()
			}
		} else if key.Kind() != types.KindStringLit {
			shaped = false
		}
		a.typeBuf = append(a.typeBuf, ar.ShapeItem(key, value, false), a.orMixed(key), value)
		items++
	}
	entries := len(a.typeBuf) - mark
	a.duplicateKeys(a.typeBuf[mark:], a.keySpans[keyed:])
	oversized := items > arrayCountLimit
	if shaped {
		shape := a.countedShape(mark, &keys)
		if !oversized {
			return a.guardedPair(target, shape, s)
		}
		implicit = shape.IsList()
	}
	size := types.MaybeEmpty
	switch {
	case oversized:
		size = types.OversizedSize
	case filled || items > 0:
		size = types.NonEmptySize
	}
	if implicit {
		return ar.List(a.orMixed(ar.Union(a.entryColumn(mark, entries, entryValue)...)), size)
	}
	key := a.orMixed(ar.Union(a.entryColumn(mark, entries, entryKey)...))
	return ar.Array(key, a.orMixed(ar.Union(a.entryColumn(mark, entries, entryValue)...)), size)
}

func (a *Analyzer) entriesShape(mark int) types.Type {
	var keys autoKeys
	return a.countedShape(mark, &keys)
}

// countedShape gives the shape of the entries from a mark on whose keys were counted.
func (a *Analyzer) countedShape(mark int, keys *autoKeys) types.Type {
	return a.lastByKey(a.entryColumn(mark, len(a.typeBuf)-mark, entryItem), keys.unordered)
}

func (a *Analyzer) guardedPair(target ast.Expr, shape types.Type, s *scope) types.Type {
	if target.IsNil() || shape.Len() != callableArrayLen {
		return shape
	}
	if _, method, ok := callableParts(shape); !ok || method.Kind() != types.KindStringLit || !a.methodGuarded(target, method.Literal(), s) {
		return shape
	}
	return a.arena.Intersection(shape, a.arena.Callable(types.CallableSpec{}))
}

func (a *Analyzer) renumbers() bool { return a.cb.Version() < token.PHP81 }

const (
	unpackArray     = "an array"
	unpackArguments = "arguments"
)

func (a *Analyzer) stringKeysUnpacked(t types.Type, at ast.Span, into string, since token.Version) {
	if a.cb.Version() >= since || t.IsNil() || !a.enabled.has(StringKeyUnpacking) {
		return
	}
	if key, _ := a.keyValue(t); a.misfits(key, func(atom types.Type) bool { return !isString(atom) }) {
		a.reportFormatted(StringKeyUnpacking, at, []any{t.Describe(), into, since})
	}
}

// lastByKey gives the shape of items of which a later one replaces an earlier one with its
// key, in the place of that one unless it may be absent.
func (a *Analyzer) lastByKey(items []types.Type, unordered bool) types.Type {
	out := items[:0]
	var places map[types.Type]int
	if len(items) > arrayCountLimit {
		places = a.keyPlaces
		clear(places)
	}
	for _, item := range items {
		key := a.arena.Import(item.Key())
		at, repeated := places[key]
		if places == nil {
			at = slices.IndexFunc(out, func(earlier types.Type) bool { return types.Equal(earlier.Key(), key) })
			repeated = at >= 0
		}
		if repeated {
			unordered = unordered || out[at].Optional() && at < len(out)-1
			if item.Optional() {
				item = a.arena.ShapeItem(item.Key(), a.arena.Union(out[at].Value(), item.Value()), out[at].Optional())
			}
			out[at] = item
			continue
		}
		if places != nil {
			places[key] = len(out)
		}
		out = append(out, item)
	}
	list := isList(out) && len(out) > 0
	return a.arena.Shape(types.ShapeSpec{Items: out, List: list, UnorderedKeys: unordered && !list})
}

const (
	entryItem = iota
	entryKey
	entryValue
	arrayEntry
)

func (a *Analyzer) entryColumn(mark, n, column int) []types.Type {
	end := len(a.typeBuf)
	for at := mark + column; at < mark+n; at += arrayEntry {
		a.typeBuf = append(a.typeBuf, a.typeBuf[at])
	}
	return a.typeBuf[end:]
}

func isList(items []types.Type) bool {
	for i, item := range items {
		if item.Key().Kind() != types.KindIntLit || item.Key().IntValue() != int64(i) {
			return false
		}
	}
	return true
}

func (a *Analyzer) orMixed(t types.Type) types.Type {
	if t.IsNil() {
		return a.arena.Mixed(types.MixedAny)
	}
	return t
}

func (a *Analyzer) binary(op token.Kind, left, right ast.Expr, s *scope) types.Type {
	ar := a.arena
	switch op {
	case token.Coalesce:
		outer := a.enterUndefinedRead(issetRead)
		l := a.evaluate(left, s)
		a.leaveUndefinedRead(outer)
		held := a.checkSet(left, coalesceCheck, s)
		reached := held != alwaysSet || a.onlyDocumentedSet(left, l, held, s)
		r := a.fallback(coalescing{left: left, right: right, held: held, reached: reached}, s).typ
		a.checkCoalesceNeeded(coalescing{op: op, left: left, right: right, held: held, fallback: r}, s)
		switch {
		case held == neverSet:
			return r
		case !reached:
			return a.nonNull(l.typ)
		}
		return ar.Union(a.nonNull(l.typ), r)
	case token.BooleanAnd, token.And:
		a.shortCircuit(op, left, right, s)
		return ar.Bool()
	case token.BooleanOr, token.Or:
		a.shortCircuit(op, left, right, s)
		return ar.Bool()
	}
	a.readLast(left, right, s)
	l, r := a.expr(left, s), a.expr(right, s)
	s.cameToItsPlace(right)
	at := ast.Span{Start: left.Span().Start, End: right.Span().End}
	if !appends(left) {
		a.operands(op, l, r, at)
	}
	a.numericOperands(op, l, r, at)
	a.convertedOperands(op, valuedOperand{l, left}, valuedOperand{r, right}, at)
	if op == token.Dot {
		a.objectToString(a.arena.String(0), l, left.Span())
		a.objectToString(a.arena.String(0), r, right.Span())
	}
	if integerOperators[op] && !a.operatesOnItself(op, l, r) {
		a.fractionDropped(op, l, left.Span())
		a.fractionDropped(op, r, right.Span())
	}
	if op == token.Pow {
		a.zeroRaised(l, r, at)
	}
	if (op == token.IsEqual || op == token.IsNotEqual) && a.enabled.has(LooseComparison) {
		a.breach(LooseComparison, at, msgLooseComparison, op.Text())
	}
	a.comparedOperands(op, l, r, at)
	a.comparedMask(op, left, right, l, r, at, s)
	if equalityOperators[op] {
		a.literalAsClass(left, l, r)
		a.literalAsClass(right, r, l)
	}
	switch op {
	case token.Dot:
		a.implicitToString(l, at)
		a.implicitToString(r, at)
		a.provenText(l, at)
		a.provenText(r, at)
		return ar.Concat(a.objectsAsText(l), a.objectsAsText(r))
	case token.Slash, token.Percent:
		a.divisionThrows(r, at)
	case token.ShiftLeft, token.ShiftRight:
		a.provenShift(r, at)
	case token.LessThan, token.GreaterThan, token.IsSmallerOrEqual, token.IsGreaterOrEqual:
		if held, ok := a.heldOrdering(op, left, right, l, r, s); ok {
			return held
		}
	case token.Ampersand:
		if i := s.find(a.maskKey(left, right)); i >= 0 {
			return s.vars.at(i).typ
		}
	}
	a.provenOperation(op, left, right, l, r, s)
	return a.operation(op, l, r)
}

func (a *Analyzer) infersAsPsalm() bool { return a.features&FeatureInferFromValidParts != 0 }

func (a *Analyzer) oneOf(between ...types.Type) types.Type {
	if a.infersAsPsalm() {
		return a.arena.Union(between...)
	}
	return a.arena.Benevolent(between...)
}

func (a *Analyzer) operation(op token.Kind, l, r types.Type) types.Type {
	ar := a.arena
	if a.infersAsPsalm() && (arithmeticOperators[op] || bitwiseOperators[op]) && (a.unknownOperand(l) || a.unknownOperand(r)) {
		return ar.Mixed(types.MixedNonNull)
	}
	l, r = a.operandType(l), a.operandType(r)
	switch {
	case a.infersAsPsalm() && arithmeticOperators[op]:
		l, r = a.computableParts(op, l, r)
	case a.throwsPartly(op, l, r):
		return a.partialOperation(op, l, r)
	case a.hasNoResult(op, l, r) && (!a.infersAsPsalm() || a.anyOf(l, isArray) || a.anyOf(r, isArray)):
		return types.Type{}
	}
	return a.computed(op, l, r)
}

func (a *Analyzer) computed(op token.Kind, l, r types.Type) types.Type {
	ar := a.arena
	if number, other, ok := a.numberObjectOperation(op, l, r); ok && a.numberObjectAccepts(number, other) {
		return ar.Class(number.class)
	}
	if foldedOperators[op] {
		if folded, ok := a.foldInts(op, l, r); ok {
			return folded
		}
	}
	switch op {
	case token.Plus, token.Minus, token.Asterisk, token.Pow:
		return a.arithmetic(op, l, r)
	case token.Slash:
		return a.quotient(l, r)
	case token.Ampersand, token.BitwiseOr, token.BitwiseXor:
		return a.bitwise(op, l, r)
	case token.Percent:
		return a.modulo(l, r)
	case token.ShiftLeft, token.ShiftRight:
		return a.shifted(op, l, r)
	case token.Spaceship:
		return ar.IntRange(types.Range{Min: -1, Max: 1, HasMin: true, HasMax: true})
	case token.IsEqual, token.IsNotEqual, token.IsIdentical, token.IsNotIdentical, token.LessThan, token.GreaterThan,
		token.IsSmallerOrEqual, token.IsGreaterOrEqual, token.Xor:
		return ar.Bool()
	}
	return types.Type{}
}

func (a *Analyzer) computableParts(op token.Kind, l, r types.Type) (types.Type, types.Type) {
	if op == token.Plus && a.anyOf(l, isArray) && a.anyOf(r, isArray) {
		return a.filter(l, isArray), a.filter(r, isArray)
	}
	return a.partlyNoArray(l), a.partlyNoArray(r)
}

func (a *Analyzer) partlyNoArray(t types.Type) types.Type {
	if !a.partlyArray(t) {
		return t
	}
	return a.filter(t, func(atom types.Type) bool { return !isArray(atom) })
}

var bitwiseOperators = [token.NumKinds]bool{token.Ampersand: true, token.BitwiseOr: true, token.BitwiseXor: true, token.ShiftLeft: true, token.ShiftRight: true}

var foldedOperators = [token.NumKinds]bool{token.Slash: true, token.Percent: true, token.Pow: true, token.ShiftLeft: true, token.ShiftRight: true}

func isIntLit(t types.Type) bool { return t.Kind() == types.KindIntLit }

func isString(t types.Type) bool {
	return t.Kind() == types.KindString || t.Kind() == types.KindStringLit
}

func (a *Analyzer) shortCircuit(op token.Kind, left, right ast.Expr, s *scope) {
	at := ast.Span{Start: left.Span().Start, End: right.Span().End}
	continueWhen := op.Connective() == token.BooleanAnd
	awaited, tested := right == a.awaited, a.testing
	a.testing = false
	inner, chained := ast.As[ast.Binary](left)
	chained = chained && inner.Op().Connective() == op.Connective()
	a.awaited = ast.Expr{}
	if chained {
		a.awaited, a.testing = inner.Right(), tested
	}
	conjoined := right == a.loopTail
	if conjoined {
		a.loopTail = conjoinedTail(left)
	}
	held := a.expr(left, s)
	a.testing = false
	ruled := a.truthAfter(left)
	a.booleanOperand(held, op.Text(), at)
	taken := a.takenType(left, held, s)
	before := a.chainEnd
	a.chainEnd = chainEnd{}
	var rest *scope
	if chained && before.reached != nil {
		rest = a.passed(before)
	} else {
		rest = a.clone(s)
		a.passTest(left, rest, continueWhen)
	}
	var run operandRun
	if tested {
		run.before = a.clone(rest)
	}
	a.excludeOperand(ruled, continueWhen, rest)
	if tested && rest.dead != run.before.dead {
		a.release(run.before)
		run, tested = operandRun{}, false
		a.operandRuns = append(a.operandRuns, run)
	}
	if conjoined {
		a.loopTail = conjoinedTail(right)
	}
	outer := a.excludeEvaluated(false, ruled.natively == skipping(continueWhen), rest)
	continued := a.optionalOperand(right, rest)
	var replaced []replacedValue
	if awaited {
		replaced = slices.Clone(a.flow.replaced)
	}
	a.replacedBefore(right, s)
	rest.exclusion = outer
	if tested {
		run.after, run.truth = a.clone(rest), a.truthAfter(right)
		a.operandRuns = append(a.operandRuns, run)
	}
	a.booleanOperand(continued, op.Text(), at)
	if !conjoined {
		a.riskyOperand(left, taken)
		a.riskyOperand(right, a.takenType(right, continued, s))
	}
	ended := a.endingOf(right, a.after(right, continued), rest)
	var excluded *scope
	if awaited && rest.dead != s.dead {
		excluded = a.clone(rest)
	}
	switch {
	case ended == endsHere:
		a.narrow(left, s, !continueWhen)
	case ended == endsByTag:
		a.narrow(left, s, !continueWhen)
		a.leaveDocumented(rest, false)
		a.absorbWith(originOfEarlier, s, rest)
	case a.atFileLevel():
		entry := a.clone(s)
		a.narrow(left, s, !continueWhen)
		a.absorbWith(originOfEarlier, s, rest)
		a.maybeIntroduced(entry, s)
		a.release(entry)
	default:
		a.absorbWith(originOfEarlier, s, rest)
	}
	if awaited {
		if excluded != nil {
			a.release(rest)
			rest = excluded
		}
		a.chainEnd = chainEnd{last: right, and: continueWhen, reached: rest, replaced: replaced}
		return
	}
	a.release(rest)
}

// chainEnd is what the evaluation of a chain leaves where all of its operands but the last are
// known to have passed, with the values that its assignments replaced there. Runs are those of
// the operands but the first.
type chainEnd struct {
	last     ast.Expr
	and      bool
	reached  *scope
	replaced []replacedValue
	runs     []operandRun
}

// passed gives the scope in which the last operand passed as well.
func (a *Analyzer) passed(end chainEnd) *scope {
	outer := a.flow.replaced
	a.flow.replaced = end.replaced
	a.passTest(end.last, end.reached, end.and)
	a.flow.replaced = outer
	return end.reached
}

// test evaluates a condition, and gives what it leaves if it is a chain.
func (a *Analyzer) test(cond ast.Expr, s *scope) (types.Type, chainEnd) {
	if chain, ok := ast.As[ast.Binary](cond); ok && shortCircuitOperator(chain.Op()) {
		a.awaited, a.testing = chain.Right(), connectsAtMost(chain, heldOperands)
	}
	from := len(a.operandRuns)
	held := a.expr(cond, s)
	end := a.chainEnd
	a.awaited, a.testing, a.chainEnd = ast.Expr{}, false, chainEnd{}
	end.runs = a.operandRuns[from:]
	if end.reached != nil {
		end.reached.exclusion = s.exclusion
	}
	return held, end
}

// parted gives the scope in which a condition holds, and leaves in s what is known where it does
// not.
func (a *Analyzer) parted(cond ast.Expr, end chainEnd, s *scope) *scope {
	if end.reached == nil {
		holds := a.clone(s)
		a.narrow(cond, holds, true)
		a.narrow(cond, s, false)
		return holds
	}
	chain := ast.Narrow[ast.Binary](cond)
	if end.and {
		holds := a.passed(end)
		a.failed(chain, end.runs, s, false)
		return holds
	}
	holds := a.clone(s)
	a.failed(chain, end.runs, holds, true)
	a.replace(s, a.passed(end))
	return holds
}

// failed narrows by a chain of which one operand did not pass.
func (a *Analyzer) failed(chain ast.Binary, runs []operandRun, s *scope, truthy bool) {
	from := len(a.operandRuns) - len(runs)
	if slices.ContainsFunc(runs, func(r operandRun) bool { return r.before == nil }) {
		for _, run := range runs {
			if run.before != nil {
				a.release(run.before)
				a.release(run.after)
			}
		}
		runs = nil
	}
	recorded := slices.Clone(a.flow.replaced)
	a.eitherFailed(chain, runs, s, truthy)
	a.flow.replaced = append(a.flow.replaced[:0], recorded...)
	clear(a.operandRuns[from:])
	a.operandRuns = a.operandRuns[:from]
}

func conjoinedTail(test ast.Expr) ast.Expr {
	if b, ok := ast.As[ast.Binary](test); ok && b.Op().Connective() == token.BooleanAnd {
		return b.Right()
	}
	return ast.Expr{}
}

func (a *Analyzer) passTest(operand ast.Expr, rest *scope, truthy bool) {
	a.narrow(operand, rest, truthy)
	if !a.infersAsPsalm() {
		return
	}
	if object, tested := a.testedObject(operand); tested && object.Kind() == ast.KindArrayDimFetch {
		a.rememberUnknown(object, rest)
	}
}

func (a *Analyzer) testedObject(test ast.Expr) (ast.Expr, bool) {
	test, _ = unnegated(test, true)
	if i, ok := ast.As[ast.InstanceOf](test); ok {
		return i.Operand(), true
	}
	name, args, ok := a.calledFunction(test)
	if !ok || name != functionIsA && name != functionIsSubclassOf || args.Args().Len() == 0 {
		return ast.Expr{}, false
	}
	return args.Args().At(0).Value(), true
}

func (a *Analyzer) arithmetic(op token.Kind, l, r types.Type) types.Type {
	ar := a.arena
	if op == token.Plus {
		l, r = a.uncalled(l), a.uncalled(r)
	}
	if l.Kind() == types.KindNever || r.Kind() == types.KindNever {
		return ar.Never()
	}
	if l.Kind() == types.KindMixed && !r.IsNil() {
		return a.mixedArithmetic(op, r)
	}
	if r.Kind() == types.KindMixed && !l.IsNil() {
		return a.mixedArithmetic(op, l)
	}
	if isUnknown(l) || isUnknown(r) {
		return types.Type{}
	}
	if op == token.Plus && a.allOf(l, isArray) && a.allOf(r, isArray) {
		return a.arrayPlus(l, r)
	}
	if op == token.Plus && a.anyOf(l, isArray) && a.anyOf(r, isArray) {
		return a.partlyArrayPlus(l, r)
	}
	l, r = a.asNumber(l), a.asNumber(r)
	if !a.allOf(l, isNumber) || !a.allOf(r, isNumber) {
		return a.resultOfBoth(l, r, ar.Int(), ar.Float())
	}
	if op == token.Pow && a.allOf(l, isInt) && a.allOf(r, isInt) {
		return a.integerPower(l, r)
	}
	var ints, floats types.Type
	if li, ri := a.filter(l, isInt), a.filter(r, isInt); li.Kind() != types.KindNever && ri.Kind() != types.KindNever {
		ints = ar.Int()
		if op == token.Plus || op == token.Minus || op == token.Asterisk {
			ints = a.integerArithmetic(op, li, ri)
		}
	}
	switch {
	case !a.anyOf(l, isFloat) && !a.anyOf(r, isFloat):
	case op == token.Pow:
		floats = ar.Float()
	default:
		floats = a.floatArithmetic(op, l, r)
	}
	return a.resultOfBoth(l, r, ints, floats)
}

func (a *Analyzer) resultOfBoth(l, r types.Type, results ...types.Type) types.Type {
	if l.Benevolent() || r.Benevolent() {
		return a.arena.Benevolent(results...)
	}
	return a.arena.Union(results...)
}

func (a *Analyzer) quotient(l, r types.Type) types.Type {
	integers := a.allOf(l, isInt) && a.allOf(r, isInt)
	benevolent := l.Benevolent() || r.Benevolent()
	l, r = a.asNumber(l), a.asNumber(r)
	switch {
	case isUnknown(l) || isUnknown(r):
		return a.arena.Benevolent(a.arena.Int(), a.arena.Float())
	case !a.allOf(l, isNumber) || !a.allOf(r, isNumber) || a.anyOf(r, isZeroNumber):
		return a.arena.Union(a.arena.Int(), a.arena.Float())
	}
	q := a.division(l, r)
	if integers && isZeroLit(a.modulo(l, r)) {
		if ints := a.filter(q, isInt); ints.Kind() != types.KindNever {
			q = ints
		}
	}
	if benevolent {
		return a.arena.Benevolent(q)
	}
	return q
}

func isZeroNumber(t types.Type) bool {
	return isZeroLit(t) || t.Kind() == types.KindFloatLit && t.FloatValue() == 0
}

func (a *Analyzer) modulo(l, r types.Type) types.Type {
	l, r = a.moduloOperand(l), a.moduloOperand(r)
	switch {
	case isUnknown(l), isUnknown(r), !a.allOf(l, isInt), !a.allOf(r, isInt), a.anyOf(r, isZeroLit),
		a.allOf(l, isIntLit) && a.allOf(r, isIntLit) && l.NumAtoms()*r.NumAtoms() > types.ScalarsLimit:
		return a.arena.Int()
	}
	return a.arena.IntRange(moduloRange(bounds(l), bounds(r)))
}

func (a *Analyzer) moduloOperand(t types.Type) types.Type {
	if isUnknown(t) {
		return a.arena.Int()
	}
	return a.arena.Map(a.asNumber(t), func(atom types.Type) (types.Type, bool) {
		if isFloat(atom) {
			return a.arena.ToInt(atom), true
		}
		return types.Type{}, false
	})
}

func isZeroLit(t types.Type) bool { return t.Kind() == types.KindIntLit && t.IntValue() == 0 }

func moduloRange(dividend, divisor types.Range) types.Range {
	magnitude, bounded := moduloMagnitude(divisor)
	var out types.Range
	switch {
	case dividend.HasMax && dividend.Max <= 0:
		out.Max, out.HasMax = 0, true
	case !bounded:
		out.Max, out.HasMax = dividend.Max, dividend.HasMax
	case !dividend.HasMax:
		out.Max, out.HasMax = magnitude, true
	default:
		out.Max, out.HasMax = min(dividend.Max, magnitude), true
	}
	switch {
	case dividend.HasMin && dividend.Min >= 0:
		out.Min, out.HasMin = 0, true
	case !bounded:
		out.Min, out.HasMin = dividend.Min, dividend.HasMin
	case !dividend.HasMin:
		out.Min, out.HasMin = -magnitude, true
	default:
		out.Min, out.HasMin = max(dividend.Min, -magnitude), true
	}
	return out
}

func moduloMagnitude(divisor types.Range) (int64, bool) {
	if !divisor.HasMin || !divisor.HasMax || divisor.Min == math.MinInt64 {
		return 0, false
	}
	magnitude := max(-divisor.Min, divisor.Max)
	if magnitude == 0 {
		return 0, false
	}
	return magnitude - 1, true
}

func (a *Analyzer) mixedArithmetic(op token.Kind, other types.Type) types.Type {
	ar := a.arena
	if other.Kind() == types.KindMixed {
		if op == token.Plus {
			return ar.Benevolent(casts[token.ArrayCast](ar), ar.Int(), ar.Float())
		}
		return ar.Benevolent(ar.Int(), ar.Float())
	}
	if op == token.Plus && a.anyOf(other, isArray) {
		return a.mixedArrayPlus(other)
	}
	other = a.asNumber(other)
	switch {
	case !a.allOf(other, isNumber):
		return types.Type{}
	case a.allOf(other, isFloat):
		return ar.Float()
	}
	return ar.Benevolent(ar.Int(), ar.Float())
}

func (a *Analyzer) asNumber(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindNull, types.KindFalse:
			return a.arena.IntLit(0), true
		case types.KindTrue:
			return a.arena.IntLit(1), true
		case types.KindBool:
			return a.arena.Union(a.arena.IntLit(0), a.arena.IntLit(1)), true
		case types.KindArrayKey:
			return a.arena.Int(), true
		case types.KindStringLit:
			return a.numericLiteral(atom.Literal())
		}
		return types.Type{}, false
	})
}

func (a *Analyzer) numericLiteral(text string) (types.Type, bool) {
	v, ok := consteval.NumericString(text)
	if !ok {
		return types.Type{}, false
	}
	if n, isInt := v.Int(); isInt {
		return a.arena.IntLit(n), true
	}
	f, _ := v.Float()
	return a.arena.FloatLit(f), true
}

func (a *Analyzer) integerArithmetic(op token.Kind, l, r types.Type) types.Type {
	if l.NumAtoms()*r.NumAtoms() > types.ScalarsLimit {
		return a.arena.IntRange(intervalArithmetic(op, bounds(l), bounds(r)))
	}
	if folded, ok := a.foldInts(op, l, r); ok {
		return folded
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range l.NumAtoms() {
		for j := range r.NumAtoms() {
			a.typeBuf = append(a.typeBuf, a.arena.IntRange(intervalArithmetic(op, l.Atom(i).Range(), r.Atom(j).Range())))
		}
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func intervalArithmetic(op token.Kind, x, y types.Range) types.Range {
	if op == token.Asterisk {
		return intervalProduct(x, y)
	}
	low, high, hasLow, hasHigh := y.Min, y.Max, y.HasMin, y.HasMax
	if op == token.Minus {
		low, high, hasLow, hasHigh = y.Max, y.Min, y.HasMax, y.HasMin
	}
	var out types.Range
	if x.HasMin && hasLow {
		out.Min, out.HasMin = checkedIntOp(op, x.Min, low)
	}
	if x.HasMax && hasHigh {
		out.Max, out.HasMax = checkedIntOp(op, x.Max, high)
	}
	return out
}

func (a *Analyzer) foldInts(op token.Kind, l, r types.Type) (types.Type, bool) {
	l, r = a.asNumber(l), a.asNumber(r)
	if !a.allOf(l, isIntLit) || !a.allOf(r, isIntLit) || l.NumAtoms()*r.NumAtoms() > types.ScalarsLimit {
		return types.Type{}, false
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	divisible := op == token.Slash
	for i := range l.NumAtoms() {
		for j := range r.NumAtoms() {
			x, y := l.Atom(i).IntValue(), r.Atom(j).IntValue()
			v, ok := intOperation(op, x, y)
			if !ok {
				return types.Type{}, false
			}
			divisible = divisible && x%y == 0
			if v.overflowed {
				a.typeBuf = append(a.typeBuf, a.arena.FloatLit(v.float))
			} else {
				a.typeBuf = append(a.typeBuf, a.arena.IntLit(v.int))
			}
		}
	}
	folded := a.arena.Union(a.typeBuf[mark:]...)
	if ints := a.filter(folded, isIntLit); divisible && ints.Kind() != types.KindNever {
		return ints, true
	}
	return folded, true
}

type intResult struct {
	int        int64
	float      float64
	overflowed bool
}

func intOperation(op token.Kind, x, y int64) (intResult, bool) {
	switch op {
	case token.Slash:
		if y == 0 {
			return intResult{}, false
		}
		if x%y == 0 && (y != -1 || x != math.MinInt64) {
			return intResult{int: x / y}, true
		}
		return intResult{float: float64(x) / float64(y), overflowed: true}, true
	case token.Percent:
		if y == 0 {
			return intResult{}, false
		}
		return intResult{int: x % y}, true
	case token.ShiftLeft, token.ShiftRight:
		if y < 0 {
			return intResult{}, false
		}
		if op == token.ShiftLeft {
			return intResult{int: x << y}, true
		}
		return intResult{int: x >> y}, true
	case token.Pow:
		if v, ok := powChecked(x, y); ok {
			return intResult{int: v}, true
		}
		return intResult{float: math.Pow(float64(x), float64(y)), overflowed: true}, true
	}
	if v, ok := checkedIntOp(op, x, y); ok {
		return intResult{int: v}, true
	}
	return intResult{float: calculateFloat(op, float64(x), float64(y)), overflowed: true}, true
}

func powChecked(base, exponent int64) (int64, bool) {
	if exponent < 0 {
		return 0, false
	}
	result := int64(1)
	for exponent > 0 {
		if exponent&1 == 1 {
			product, ok := mulChecked(result, base)
			if !ok {
				return 0, false
			}
			result = product
		}
		exponent >>= 1
		if exponent == 0 {
			break
		}
		square, ok := mulChecked(base, base)
		if !ok {
			return 0, false
		}
		base = square
	}
	return result, true
}

func checkedIntOp(op token.Kind, x, y int64) (int64, bool) {
	switch op {
	case token.Plus:
		return addChecked(x, y)
	case token.Minus:
		diff := x - y
		return diff, (x >= 0) == (y >= 0) || (diff >= 0) == (x >= 0)
	}
	return mulChecked(x, y)
}

func mulChecked(x, y int64) (int64, bool) {
	if x == 0 || y == 0 {
		return 0, true
	}
	product := x * y
	return product, product/y == x && (y != -1 || x != math.MinInt64)
}

type productCorner struct {
	value  int64
	approx float64
	exact  bool
}

func cornerOf(x, y int64, xBounded, yBounded bool, xSign, ySign float64) productCorner {
	switch {
	case xBounded && x == 0, yBounded && y == 0:
		return productCorner{exact: true}
	case xBounded && yBounded:
		if v, ok := mulChecked(x, y); ok {
			return productCorner{value: v, approx: float64(v), exact: true}
		}
		return productCorner{approx: float64(x) * float64(y)}
	}
	fx, fy := math.Inf(int(xSign)), math.Inf(int(ySign))
	if xBounded {
		fx = float64(x)
	}
	if yBounded {
		fy = float64(y)
	}
	return productCorner{approx: fx * fy}
}

func (c productCorner) less(o productCorner) bool {
	if c.exact && o.exact {
		return c.value < o.value
	}
	return c.approx < o.approx
}

func intervalProduct(x, y types.Range) types.Range {
	corners := [...]productCorner{
		cornerOf(x.Min, y.Min, x.HasMin, y.HasMin, -1, -1),
		cornerOf(x.Min, y.Max, x.HasMin, y.HasMax, -1, 1),
		cornerOf(x.Max, y.Min, x.HasMax, y.HasMin, 1, -1),
		cornerOf(x.Max, y.Max, x.HasMax, y.HasMax, 1, 1),
	}
	low, high := corners[0], corners[0]
	for _, c := range corners[1:] {
		if c.less(low) {
			low = c
		}
		if high.less(c) {
			high = c
		}
	}
	return types.Range{Min: low.value, HasMin: low.exact, Max: high.value, HasMax: high.exact}
}

func bounds(t types.Type) types.Range {
	var hull types.Range
	for i := range t.NumAtoms() {
		r := t.Atom(i).Range()
		if i == 0 {
			hull = r
			continue
		}
		hull.Min, hull.HasMin = min(hull.Min, r.Min), hull.HasMin && r.HasMin
		hull.Max, hull.HasMax = max(hull.Max, r.Max), hull.HasMax && r.HasMax
	}
	return hull
}

func addChecked(x, y int64) (int64, bool) {
	sum := x + y
	return sum, (x >= 0) != (y >= 0) || (sum >= 0) == (x >= 0)
}

func (a *Analyzer) unary(u ast.Unary, s *scope) types.Type {
	operand := a.expr(u.Operand(), s)
	switch u.Op() {
	case token.Minus, token.Plus, token.Tilde:
		if _, ok := a.numberObjectUnary(u.Op(), operand); !ok {
			a.unaryOperand(u, operand)
			if u.Op() == token.Tilde {
				a.fractionDropped(u.Op(), operand, u.Operand().Span())
			}
			if u.Op() != token.Tilde {
				a.numericOperand(u.Op(), operand, u.Span())
			}
			if u.Op() == token.Minus {
				a.provenRange(u.Op(), a.arena.IntLit(0), operand, u.Span())
			}
		}
	case token.Increment, token.Decrement:
		a.stepOperand(u.Op(), operand, u.Span())
		a.convertedStep(u.Op(), valuedOperand{operand, u.Operand()}, u.Span())
		a.steppedOperand(u.Op(), operand, u.Span())
	case token.Bang:
		a.booleanOperand(operand, u.Op().Text(), u.Span())
		a.riskyOperand(u.Operand(), a.takenType(u.Operand(), operand, s))
	}
	return a.unaryResult(u.Op(), operand)
}

func (a *Analyzer) unaryResult(op token.Kind, operand types.Type) types.Type {
	ar := a.arena
	switch op {
	case token.Minus, token.Plus, token.Tilde:
		if number, ok := a.numberObjectUnary(op, operand); ok {
			return ar.Class(number.class)
		}
		if zero := ar.IntLit(0); op != token.Tilde && a.hasNoResult(token.Minus, operand, zero) {
			return a.operation(token.Minus, zero, operand)
		}
	}
	switch op {
	case token.Bang:
		switch types.Truthiness(operand) {
		case types.AlwaysTruthy:
			return ar.False()
		case types.AlwaysFalsy:
			return ar.True()
		}
		return ar.Bool()
	case token.Minus:
		if operand.Kind() == types.KindFloatLit {
			return ar.FloatLit(-operand.FloatValue())
		}
		if !isUnknown(operand) && a.allOf(operand, isNumber) && a.anyOf(operand, isFloat) {
			ints := a.filter(operand, isInt)
			if ints.Kind() == types.KindNever {
				return a.negatedFloats(operand)
			}
			return a.resultOfBoth(operand, operand, a.arithmetic(token.Minus, ints, ints), a.negatedFloats(operand))
		}
		return a.arithmetic(token.Minus, ar.IntLit(0), operand)
	case token.Plus:
		return a.arithmetic(token.Asterisk, operand, ar.IntLit(1))
	case token.Tilde:
		if isUnknown(operand) {
			return types.Type{}
		}
		return ar.Map(operand, a.bitwiseNot)
	case token.Increment, token.Decrement:
		return a.stepped(op, operand)
	}
	return operand
}

func (a *Analyzer) bitwiseNot(atom types.Type) (types.Type, bool) {
	if flags, ok := types.StringFlagsOf(atom); ok {
		return a.arena.String(flags & types.NonEmpty), true
	}
	if isArrayKey(atom) {
		return atom, true
	}
	if !isInt(atom) {
		return a.arena.Int(), true
	}
	r := atom.Range()
	return a.arena.IntRange(types.Range{Min: ^r.Max, Max: ^r.Min, HasMin: r.HasMax, HasMax: r.HasMin}), true
}

func skipping(continueWhen bool) types.Truth {
	if continueWhen {
		return types.AlwaysFalsy
	}
	return types.AlwaysTruthy
}

func (a *Analyzer) ternary(t ast.Ternary, s *scope) types.Type {
	target, expected := a.branchTarget, a.closureParams
	a.branchTarget, a.closureParams = ast.Expr{}, nil
	cond, end := a.test(t.Cond(), s)
	condition := a.after(t.Cond(), cond)
	if t.Then().IsNil() {
		a.breach(DisallowedConstruct, t.Span(), msgDisallowed, constructShortTernary)
	} else {
		a.booleanOperand(cond, token.Question.Text(), t.Span())
	}
	a.riskyOperand(t.Cond(), a.takenType(t.Cond(), cond, s))
	truth := a.truthAfter(t.Cond())
	whenFalse := a.clone(s)
	untracked := a.untrackedItems(t.Cond(), s, branching)
	whenTrue := a.parted(t.Cond(), end, whenFalse)
	a.forgetUntracked(untracked, whenTrue, whenFalse)
	a.typedByLastAlternatives(t.Cond(), whenFalse)
	excludeArm(truth, whenTrue, whenFalse)
	a.nativelyReached(truth, whenTrue, whenFalse)
	then, thenExpr := condition.each(a.truthy), t.Cond()
	if !t.Then().IsNil() {
		thenExpr = t.Then()
		a.closureParams, a.closurePlace = branchParams(t.Then(), expected), lambdaPlace{}
		then = a.evaluate(t.Then(), whenTrue)
	}
	a.closureParams, a.closurePlace = branchParams(t.Else(), expected), lambdaPlace{}
	otherwise := a.evaluate(t.Else(), whenFalse)
	a.closureParams = nil
	a.endArm(thenExpr, then, whenTrue)
	a.endArm(t.Else(), otherwise, whenFalse)
	if !target.IsNil() {
		a.assign(target, a.annotatedTarget(target, then), whenTrue)
		a.assign(target, a.annotatedTarget(target, otherwise), whenFalse)
		a.linkObjectAlias(target, thenExpr, false, whenTrue)
		a.linkObjectAlias(target, t.Else(), false, whenFalse)
		a.valueStored(target, thenExpr, then.typ, whenTrue)
		a.valueStored(target, t.Else(), otherwise.typ, whenFalse)
		name := ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](target))
		a.mirrorSource(thenExpr, name, then.typ, whenTrue)
		a.mirrorSource(t.Else(), name, otherwise.typ, whenFalse)
		whenTrue.assigned(name, thenExpr.ID())
		whenFalse.assigned(name, t.Else().ID())
		a.followReferences(whenTrue)
		a.followReferences(whenFalse)
	}
	origin := originOfEarlier
	if !target.IsNil() {
		origin = originOfBoth
	}
	a.absorbWith(origin, whenTrue, whenFalse)
	a.release(whenFalse)
	whenTrue.exclusion = s.exclusion
	a.replace(s, whenTrue)
	joined := a.together(then, otherwise, a.either)
	result := valued{
		typ:    reached(a.reaching(truth), then.typ, otherwise.typ, joined.typ),
		native: reached(truth.natively, then.native, otherwise.native, joined.native),
	}.overflowing(joined.overflows).missing(joined.missable)
	a.sourced = heldSource(result)
	return result.typ
}

func reached(truth types.Truth, then, otherwise, either types.Type) types.Type {
	switch truth {
	case types.AlwaysTruthy:
		return then
	case types.AlwaysFalsy:
		return otherwise
	}
	return either
}

func branchParams(branch ast.Expr, expected []types.Type) []types.Type {
	if !isLambda(branch) {
		return nil
	}
	return expected
}

func (a *Analyzer) dimFetch(d ast.ArrayDimFetch, s *scope) types.Type {
	a.readLast(d.Array(), d.Dim(), s)
	link := a.enterLink()
	array := a.receiver(d.Array(), s)
	item := a.dimFetchOn(d, array, s)
	s.cameToItsPlace(d.Dim())
	return a.leaveLink(link, item)
}

func (a *Analyzer) dimFetchOn(d ast.ArrayDimFetch, array types.Type, s *scope) types.Type {
	outer := a.leaveReadChain()
	key := a.expr(d.Dim(), s)
	a.leaveUndefinedRead(outer)
	if d.Dim().IsNil() && !a.creates(d.Expr()) {
		a.breach(AppendRead, d.Span(), msgAppendRead, d.Span().Text(a.src.Text))
	}
	a.noteKey(d.Dim(), key)
	a.arrayKey(array, key, d.Dim())
	a.coercedKey(array, key, d, s)
	if a.creates(d.Expr()) {
		a.createdKey(d, array, key)
		a.provenKey(key, d.Dim().Span())
	}
	if a.rec != nil {
		a.noteFact(d.Expr(), factOffsetExists, factOffsetMissable, a.offsetExists(array, key))
	}
	if a.keyLeftOpen(d, array, s) {
		a.report(typed(PossiblyUndefinedArrayIndex, d.Span(), key.String(), array))
	}
	if held, ok := a.pathVariable(d.Expr(), s); ok && !a.answersAnew(array, held) {
		if isUnknown(array) && !a.typeless(d.Array(), s) && (a.untrackedRead(d, s) || a.writesBeneathTested(d, s)) {
			a.offsetRead(d, array, key, s)
			a.mixedKey(array, key, d, s)
		} else if a.creates(d.Expr()) || a.anyOf(array, isObject) {
			a.mixedKey(array, key, d, s)
		} else if a.infersAsPsalm() && !isUnknown(array) && literalKey(key) && a.anyOf(held.typ, isNull) {
			a.offsetRead(d, array, key, s)
		}
		a.sourced = heldSource(held.valued)
		return held.typ
	}
	if held, ok := a.literalPathHeld(d, key, s); ok {
		a.sourced = heldSource(held)
		return held.typ
	}
	a.mixedKey(array, key, d, s)
	if !isUnknown(array) || !a.typeless(d.Array(), s) && !a.indexed(d.Array(), s) {
		a.offsetRead(d, array, key, s)
	}
	if a.creates(d.Expr()) {
		array = a.uncalled(array)
	}
	return a.offsetValue(offsetSiteOf(d), array, key)
}

func (a *Analyzer) writesBeneathTested(d ast.ArrayDimFetch, s *scope) bool {
	if !a.infersAsPsalm() || !a.creates(d.Expr()) {
		return false
	}
	held, ok := a.pathVariable(d.Expr(), s)
	return ok && held.bound.tested()
}

func (a *Analyzer) answersAnew(array types.Type, held variable) bool {
	return a.infersAsPsalm() && held.bound == boundByPresence && a.anyOf(array, isNamed)
}

func (a *Analyzer) offsetValue(at offsetSite, array, key types.Type) types.Type {
	if array.IsNil() || array.Kind() == types.KindNever {
		return array
	}
	array = a.unfolded(array)
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range array.NumAtoms() {
		atom := array.Atom(i)
		if unboundTemplate(atom) {
			a.typeBuf = append(a.typeBuf, a.arena.ExplicitMixed())
			continue
		}
		switch atom.Kind() {
		case types.KindShape, types.KindArray, types.KindList, types.KindIterable:
			cast := a.arena.CastKey(key)
			if v, ok := a.arrayElement(atom, cast); ok && (!generalArray(atom) || !a.lacksLiteral(atom, key)) {
				a.typeBuf = append(a.typeBuf, v)
				if a.infersAsPsalm() && a.readsAbsent(atom, cast) || a.leavesOut(atom, cast) && a.anyOf(array, isShape) {
					a.typeBuf = append(a.typeBuf, a.arena.Null())
				}
			}
		case types.KindString, types.KindStringLit:
			if !a.allOf(key, neverInteger) {
				a.typeBuf = append(a.typeBuf, a.arena.String(types.NonEmpty))
			}
		case types.KindNamed:
			if a.infersAsPsalm() && a.undefinedRead == issetRead {
				a.offsetCall(atom, methodOffsetExists, at, key, types.Type{})
			}
			if item, ok := a.xmlOffset(atom); ok {
				a.typeBuf = append(a.typeBuf, item, a.arena.Null())
				continue
			}
			t, ok := a.offsetCall(atom, methodOffsetGet, at, key, types.Type{})
			if !ok && a.offsetAccessible(atom) {
				return a.arena.Mixed(types.MixedAny)
			}
			if !ok {
				return types.Type{}
			}
			a.typeBuf = append(a.typeBuf, t)
		case types.KindMixed:
			if !atom.Explicit() {
				return a.arena.MixedItem(a.arena.Mixed(types.MixedAny), atom)
			}
			a.typeBuf = append(a.typeBuf, a.arena.MixedItem(a.arena.ExplicitMixed(), atom))
		case types.KindIntersection:
			v := a.offsetIntersected(at, atom, key)
			if v.IsNil() {
				return types.Type{}
			}
			a.typeBuf = append(a.typeBuf, v)
		case types.KindTemplate:
			v := a.offsetValue(at, atom.Bound(), key)
			if v.IsNil() {
				return types.Type{}
			}
			a.typeBuf = append(a.typeBuf, v)
		case types.KindCallable:
			if !a.infersAsPsalm() || atom.Form() == types.Closure {
				return types.Type{}
			}
			a.typeBuf = append(a.typeBuf, a.callablePart(key))
		case types.KindNull:
			if a.infersAsPsalm() {
				a.typeBuf = append(a.typeBuf, atom)
			}
		default:
			if !scalarOrNull(atom) || stringLike(atom) {
				return types.Type{}
			}
		}
	}
	if array.Benevolent() {
		return a.arena.Benevolent(a.typeBuf[mark:]...)
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) intersectedOffset(at offsetSite, intersection, key types.Type) types.Type {
	var shared types.Type
	for i := range intersection.Len() {
		member := intersection.At(i)
		if !isArray(member) && !isTemplate(member) && (member.Kind() != types.KindNamed || !a.offsetAccessible(member)) {
			continue
		}
		switch v := a.offsetValue(at, member, key); {
		case v.IsNil():
		case shared.IsNil():
			shared = v
		default:
			shared = a.check.Intersect(a.arena, shared, v)
		}
	}
	return shared
}

func (a *Analyzer) callablePart(key types.Type) types.Type {
	parts := a.arena.CallableArray()
	if part, ok := a.shapeItem(parts, key); ok {
		return part
	}
	return a.arena.Union(parts.At(callableMethod).Value(), a.arena.Object())
}

func (a *Analyzer) offsetIntersected(at offsetSite, atom, key types.Type) types.Type {
	if array, callable := callableArrayPart(atom); callable {
		key = a.arena.CastKey(key)
		if value, held := a.arrayElement(array, key); held {
			return a.check.Intersect(a.arena, value, a.callablePart(key))
		}
	}
	return a.intersectedOffset(at, atom, key)
}

var argumentListCodes = codes(InvalidArgument, PossiblyInvalidArgument, TooFewArguments, TooManyArguments, InvalidNamedArgument, MissingArgument, SkippedArgument, DuplicateArgument)

func (a *Analyzer) arrayAccess(k codex.Class) (codex.Class, bool) {
	if k.Extends(token.TextArrayAccess) {
		return k, true
	}
	a.showsTwin(k.Name())
	for _, e := range a.hooks.arrayAccesses {
		if accessed, ok := e.ArrayAccess(k); ok {
			return accessed, true
		}
	}
	return codex.Class{}, false
}

func (a *Analyzer) hasArrayAccess(k codex.Class) bool {
	_, ok := a.arrayAccess(k)
	return ok
}

type offsetSite struct {
	node      ast.NodeID
	span, key ast.Span
}

func offsetSiteOf(d ast.ArrayDimFetch) offsetSite {
	site := offsetSite{node: d.ID(), span: d.Span(), key: d.Span()}
	if !d.Dim().IsNil() {
		site.key = d.Dim().Span()
	}
	return site
}

func (a *Analyzer) offsetCall(object types.Type, method string, at offsetSite, key, value types.Type) (types.Type, bool) {
	declared, ok := a.classNamed(object.Class())
	if !ok {
		return types.Type{}, false
	}
	k, ok := a.arrayAccess(declared)
	if !ok {
		return types.Type{}, false
	}
	if k != declared {
		object = a.arena.Named(k.Name(), types.Exact)
	}
	look, ok := k.Method(method)
	if !ok {
		return types.Type{}, false
	}
	a.throwingEffect()
	if key.IsNil() {
		key = a.arena.Null()
	}
	mark := len(a.argBuf)
	a.argBuf = append(a.argBuf, argument{typ: key, span: at.key})
	if !value.IsNil() {
		a.argBuf = append(a.argBuf, argument{typ: value, span: at.span})
	}
	args := a.argBuf[mark:len(a.argBuf):len(a.argBuf)]
	defer a.dropArguments(args)
	if !a.infersAsPsalm() || method == methodOffsetGet && a.undefinedRead != definedRead {
		outer := a.silence(argumentListCodes)
		defer func() { a.silent = outer }()
	}
	defer a.leaveCallee(a.enterCallee(at.node))
	return a.callLookup(methodCalled(MethodCall, k, look, object, at.span), args), true
}

func (a *Analyzer) offsetWrite(d ast.ArrayDimFetch, container, key, value types.Type, s *scope) {
	if !a.inert(container) {
		a.throwingEffect()
	}
	container = a.openly(container)
	held, known := a.pathVariable(d.Expr(), s)
	if !held.missed() {
		a.arrayKey(container, key, d.Dim())
	}
	a.createdKey(d, container, key)
	if container.Kind() == types.KindMixed {
		if (!known || held.bound == boundByAbsence || a.infersAsPsalm() && !isLiteralText(key)) && !a.uncheckedMixed(container) && !a.typeless(d.Array(), s) {
			a.misaccessed(MixedArrayAccess, d, key, container)
			a.mixedKey(container, key, d, s)
		}
		return
	}
	a.checkFailedContainers(d, s)
	a.observeOffsetWrite(container, key, value)
	a.checkOffsetWrite(d, container, key, value, s)
	for i := range container.NumAtoms() {
		if atom := container.Atom(i); atom.Kind() == types.KindNamed {
			a.offsetCall(atom, methodOffsetSet, offsetSiteOf(d), key, value)
		}
	}
}

func (a *Analyzer) pathType(e ast.Expr, s *scope) (types.Type, bool) {
	held, ok := a.pathHeld(e, s)
	return held.typ, ok
}

func (a *Analyzer) pathHeld(e ast.Expr, s *scope) (valued, bool) {
	held, ok := a.pathVariable(e, s)
	return held.valued, ok
}

func (a *Analyzer) pathVariable(e ast.Expr, s *scope) (variable, bool) {
	path, ok := a.pathOf(e)
	if !ok {
		return variable{}, false
	}
	return s.get(path)
}

func (a *Analyzer) rememberOffset(d ast.ArrayDimFetch, key types.Type, value valued, s *scope) {
	path, ok := a.pathOf(d.Expr())
	if !ok || value.typ.IsNil() {
		return
	}
	s.narrowPath(path, value)
	a.rememberLiteral(d, key, value, s)
}

func (a *Analyzer) rememberCast(value ast.Expr, s *scope) {
	cast, ok := ast.As[ast.Cast](value)
	if !ok || !a.infersAsPsalm() {
		return
	}
	if d, ok := ast.As[ast.ArrayDimFetch](cast.Operand()); ok {
		if path, ok := a.pathOf(d.Expr()); ok {
			s.narrowPath(path, a.quietly(d.Expr(), s))
		}
	}
}

func (a *Analyzer) rememberLiteral(d ast.ArrayDimFetch, key types.Type, value valued, s *scope) {
	if path, ok := a.literalPath(d, key); ok {
		s.narrowPath(path, value)
	}
}

func (a *Analyzer) literalPathHeld(d ast.ArrayDimFetch, key types.Type, s *scope) (valued, bool) {
	path, ok := a.literalPath(d, key)
	if !ok {
		return valued{}, false
	}
	held, ok := s.get(path)
	return held.valued, ok
}

func (a *Analyzer) shapeItem(shape, key types.Type) (types.Type, bool) {
	item, ok := a.arena.ItemOf(shape, key)
	if !ok {
		return types.Type{}, false
	}
	return item.Value(), true
}

func (a *Analyzer) readsAbsent(array, key types.Type) bool {
	if array.Kind() != types.KindShape {
		return false
	}
	item, ok := a.arena.ItemOf(array, key)
	return ok && item.Optional()
}

func (a *Analyzer) takeScope() codex.Class {
	k := a.closureScope
	a.closureScope = codex.Class{}
	return k
}

func (a *Analyzer) takeThis(s *scope) (types.Type, bool) {
	bound := a.closureThis
	a.closureThis = types.Type{}
	if !bound.IsNil() {
		return bound, true
	}
	this, ok := s.get(token.TextThis)
	return this.typ, ok
}

type pendingAssignment struct {
	variable string
	value    ast.Expr
	callee   declared
	// items is how many of the held items at the end are for the next destructuring.
	items int
}

func (a *Analyzer) assignmentOf(as ast.Assign) pendingAssignment {
	v, ok := ast.As[ast.Variable](as.Target())
	if !ok {
		return pendingAssignment{}
	}
	return pendingAssignment{variable: ast.VariableName(a.src.Text, v), value: as.Value()}
}

func (a *Analyzer) capturedReference(name string, s *scope) valued {
	v, ok := s.get(name)
	t := v.valued
	if !ok || v.maybe {
		t = certain(a.arena.Null())
	}
	if name != a.assigning.variable {
		return t
	}
	if closure, ok := ast.As[ast.Closure](a.assigning.value); ok {
		return documented(a.enforcedClosure(closure))
	}
	d := a.assigning.callee
	if d.name == token.TextConstructor {
		return t.with(certain(d.receiver), a.either)
	}
	if !d.ok {
		return t
	}
	c, _ := a.expectingCallee(d, nil)
	return t.with(documented(a.templateBounds(a.branches(a.bind(a.expand(a.returnType(d)), nil, c)))), a.either)
}

// enforcedClosure gives a closure the signature that PHP enforces, which is known before its body is
// read and so to the calls that the body makes of it.
func (a *Analyzer) enforcedClosure(c ast.Closure) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, p := range c.Params().All() {
		a.typeBuf = append(a.typeBuf, a.arena.Param(types.ParamSpec{
			Type: a.orMixed(codex.ParamNative(a.arena, a.native(p.Type()), p.Default(), a.src.Text)), Name: ast.VariableName(a.src.Text, p.Var()),
			ByRef: p.ByRef(), Variadic: p.Variadic(), Optional: optionalParam(p),
		}))
	}
	return a.arena.Callable(types.CallableSpec{Form: types.Closure, Static: c.Static(), Purity: types.Impure, Signature: true, Params: a.typeBuf[mark:], Return: a.orMixed(a.native(c.ReturnType()))})
}

func optionalParam(p ast.Param) bool { return !p.Default().IsNil() || p.Variadic() }

func (a *Analyzer) returnType(d declared) types.Type {
	if d.kind == FunctionCall {
		return a.functionReturnType(d.member)
	}
	return a.memberType(d.look)
}

type lambdaFrame struct {
	assigning pendingAssignment
	pure      bool
	lambda    lambdaKind
	handed    handing
	impurity  impurity
	exit      *scope
	thrown    *thrownCaptures
	effects   *effects
}

func (a *Analyzer) enterLambda(kind lambdaKind) lambdaFrame {
	outer := lambdaFrame{a.assigning, a.fn.pure, a.fn.lambda, a.handed, a.impurity, a.fn.exit, a.fn.thrown, a.fn.effects}
	a.assigning, a.handed = pendingAssignment{}, notHanded
	a.fn.pure, a.impurity, a.fn.lambda, a.fn.exit, a.fn.thrown, a.fn.effects = false, effectless, kind, nil, nil, nil
	return outer
}

func (a *Analyzer) leaveLambda(outer lambdaFrame, params ast.Nodes[ast.Param], body ast.Node) types.Purity {
	purity := types.UnknownPurity
	switch {
	case a.impureSyntax(params, body):
		purity = types.Impure
	case a.impurity&^leavesError == effectless:
		purity = types.Pure
	}
	a.assigning, a.handed = outer.assigning, outer.handed
	a.fn.pure, a.impurity, a.fn.lambda, a.fn.exit, a.fn.thrown, a.fn.effects = outer.pure, outer.impurity, outer.lambda, outer.exit, outer.thrown, outer.effects
	return purity
}

func (a *Analyzer) closure(c ast.Closure, s *scope, reading rereadAt) types.Type {
	this, bound := a.takeThis(s)
	defer a.rescoped(a.takeScope())()
	expected, beside, sent, site, place := a.closureParams, a.closureBeside, a.closureReturn, a.closureSite, a.closurePlace
	a.closureReturn = types.Type{}
	mark := len(a.declared)
	defer func() { a.declared = a.declared[:mark] }()
	made, atOnce := a.takeMade(), a.takeAtOnce() || a.calledNow == c.Span()
	defer func() { a.made = made }()
	refs := a.capturedReferences(c, s)
	for i := range refs {
		a.captureWritten(refs[i].variable, s)
		if s.watched.unlisted && !atOnce {
			refs[i].valued = a.writtenUnlisted(refs[i].valued)
		}
	}
	doubts := !a.listsCaptured() && !atOnce && !a.justCalled(c)
	var thrown *thrownCaptures
	if len(refs) > 0 {
		thrown = &thrownCaptures{atOnce: atOnce}
	}
	pass := func() (valued, []valued) {
		a.closureParams, a.closureBeside, a.closureSite, a.closurePlace = expected, beside, site, place
		return a.closurePass(c, s, closing{this: this, bound: bound, refs: refs, doubts: doubts, atOnce: atOnce, sent: sent, made: made, thrown: thrown})
	}
	held, settled := valued{}, false
	var priced types.Type
	asked := a.pricedFor == c.ID()
	if len(refs) > 0 {
		known := a.resumeCaptures(reading, refs, s)
		a.quiet++
		held, settled = a.settleCaptures(refs, pass, reading)
		for _, ref := range refs {
			s.set(ref.variable, ref.valued)
		}
		if !a.pricing && !known {
			a.rereads.keepSettled(reading, refs, settled)
		}
		if !known && a.seedCaptures(c, refs, atOnce) {
			held, settled = a.settleCaptures(refs, pass, reading)
		}
		if !a.pricing {
			a.rereads.keepCaptures(reading, refs)
		}
		if asked && !known && held.typ.Return().Kind() != types.KindVoid && a.rereads.again(reading) {
			priced, settled = a.pricedClosure(refs, pass), false
		}
		a.quiet--
	}
	if !settled || a.quiet == 0 {
		held, _ = pass()
	}
	a.capturesHeld(c, refs, s)
	if thrown != nil {
		a.capturesThrown(c, thrown)
	}
	if !atOnce {
		for _, ref := range refs {
			s.escape(ref.variable)
		}
	}
	if !a.listsCaptured() && (generates(c.Node()) == generatorYes || !atOnce && !a.justCalled(c)) {
		a.capturesExposed(c, refs, s)
	}
	s.watched.log.closureMade(c)
	a.closureKeeping(c)
	a.lambdaHandled(c.Expr(), a.capturedGiven)
	a.capturesHandled(c, a.capturedGiven, s)
	a.capturedGiven = nil
	a.closurePriced, a.sourced = priced, heldSource(held)
	return held.typ
}

func isStringLit(t types.Type) bool { return t.Kind() == types.KindStringLit }

func (a *Analyzer) withGeneralStrings(t types.Type) types.Type {
	if atoms := a.filter(t, isStringLit); atoms.NumAtoms() < 2 {
		return t
	}
	return a.arena.MapWider(t, func(atom types.Type) (types.Type, bool) {
		if !isStringLit(atom) {
			return types.Type{}, false
		}
		return a.arena.GeneralizeSpecific(atom), true
	})
}

func (a *Analyzer) pricedClosure(refs []written, pass func() (valued, []valued)) types.Type {
	held := slices.Clone(refs)
	a.anyCaptured(refs)
	outer := a.pricing
	a.pricing = true
	priced, _ := pass()
	a.pricing = outer
	copy(refs, held)
	return priced.typ
}

// settleCaptures reads a closure until what it captures by reference no longer changes, and
// tells whether it came to that.
func (a *Analyzer) settleCaptures(refs []written, pass func() (valued, []valued), reading rereadAt) (closure valued, settled bool) {
	for round := 0; a.rereads.again(reading); round++ {
		var end []valued
		closure, end = pass()
		settled = true
		for i := range refs {
			joined := refs[i].with(end[i], func(before, after types.Type) types.Type { return a.joinedCapture(before, after, round) })
			if types.Equal(joined.typ, refs[i].typ) {
				continue
			}
			refs[i].valued, settled = joined, false
			if round >= widenAfter {
				a.rereads.noteWidened(reading, refs[i].variable)
			}
		}
		if settled {
			return closure, true
		}
	}
	if a.listsCaptured() {
		a.anyCaptured(refs)
		return closure, false
	}
	for i := range refs {
		refs[i].valued = a.writtenUnlisted(refs[i].valued)
	}
	return closure, false
}

// anyCaptured lets variables captured by reference hold anything, as what the closure
// leaves in them is not known.
func (a *Analyzer) anyCaptured(refs []written) {
	for i := range refs {
		refs[i].valued = certain(a.arena.Mixed(types.MixedAny))
	}
}

func (a *Analyzer) joinedCapture(before, after types.Type, round int) types.Type {
	if before.IsNil() || after.IsNil() {
		return types.Type{}
	}
	joined := a.arena.Union(before, after)
	switch {
	case types.Equal(joined, before):
		return before
	case round >= maxPasses:
		return a.joinedForm(before, after)
	case round >= widenAfter:
		return a.widened(before, joined)
	case a.anyOf(before, isStringLit):
		return a.withGeneralStrings(joined)
	}
	return joined
}

type closing struct {
	this  types.Type
	bound bool
	refs  []written
	// doubts tells that the references may have been written since the closure was made.
	doubts bool
	atOnce bool
	sent   types.Type
	made   []madeCapture
	thrown *thrownCaptures
}

func (a *Analyzer) closurePass(c ast.Closure, s *scope, cl closing) (valued, []valued) {
	inner := a.fresh()
	inner.vars.putAll(s.appendGuards(nil))
	names := a.namesTaken(c.Body().Node(), s)
	defer a.leaveNames(names)
	if cl.bound && !c.Static() {
		inner.set(token.TextThis, certain(cl.this))
		a.keepThis(inner, s, names, cl.atOnce)
	}
	var shared []string
	writesShared := false
	for _, use := range c.Uses().All() {
		if use.ByRef() {
			continue
		}
		name := ast.VariableName(a.src.Text, use.Var())
		if v, ok := capturedAt(cl.made, name, s); ok {
			if v.maybe {
				a.report(named(PossiblyUndefinedVariable, use.Var().Span(), name))
			}
			inner.set(name, v.valued)
			if v.bound.passed() {
				inner.bind(name, v.bound)
			}
			a.keepGuards(inner, s, name, names)
			if s.sharesItems(name) {
				shared, writesShared = append(shared, name), a.captureShared(c.Expr(), name, inner, s) || writesShared
			}
		} else if !superglobals[name] {
			a.report(named(UndefinedVariable, use.Var().Span(), name))
		}
	}
	a.keepAliases(inner, s, names, cl.atOnce)
	inner.copyFacts(s)
	inner.copyLinks(s)
	a.restoreMade(cl.made, inner)
	for _, ref := range cl.refs {
		inner.set(ref.variable, ref.doubting(ref.doubted || cl.doubts))
		inner.bind(ref.variable, boundByCapture)
		if !cl.atOnce || s.reachedElsewhere(ref.variable) {
			inner.expose(ref.variable)
		}
	}
	for _, use := range c.Uses().All() {
		a.definedIn(use.Var(), inner)
	}
	a.flow.doubts = a.flow.doubts || cl.doubts && len(cl.refs) > 0
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.lambdaClasses(c.Params(), c.ReturnType())
	head := a.lambdaHead(c.Expr())
	a.lambdaDocChecked(c.Params(), c.ReturnType(), head)
	a.unusedClosureParameters(c.Params(), c.Body().Node())
	params := a.signature(c.Params(), inner, head)
	native := a.native(c.ReturnType())
	returns, sent, documented := a.lambdaReturns(native, cl.sent, head)
	a.reachableWrittenBefore(inner, names)
	outer := a.enterLambda(closureLambda)
	f := a.fn
	f.returns, f.subject, f.closure, f.sentReturn, f.head = returns, subject{name: token.TextFunction}, true, sent, bodyHead{params: c.Params(), uses: c.Uses(), shared: shared, returnsRef: c.ByRef(), hinted: head.hinted, closure: c.Span(), returns: a.lambdaReturnSpan(c.ReturnType(), head, c.Span())}
	f.templates = head.templates
	f.head.captures = a.capturesListed(c, cl.refs)
	writes, assigned := len(a.writes), len(a.assigned)
	f.given = a.captured(c, inner)
	lent := a.lentFirst(c.Params(), c.Body().Node())
	if len(cl.refs) > 0 || lent != token.TextNone {
		f.exit = a.fresh()
		f.exit.exited = true
	}
	if cl.thrown != nil {
		cl.thrown.begin(c, cl.refs)
		f.thrown = cl.thrown
	}
	a.body(f, c.Body(), inner)
	a.capturedGiven = f.given
	purity := a.leaveLambda(outer, c.Params(), c.Body().Node())
	if len(cl.refs) > 0 || writesShared {
		purity = types.Impure
	}
	overflows, yields := a.flow.result.overflows.returnedAs(native, documented), a.flow.result.yieldsAs(a, native, documented)
	if !native.IsNil() && generates(c.Node()) != generatorYes && !a.flow.result.typ.IsNil() && returnsValue(a.flow.result.typ) {
		a.tooWideLambda(native, a.flow.result, c.Span())
	}
	if !documented {
		a.untypedLambdaReturn(c.ReturnType(), head, a.orMixed(a.flow.result.typ), c.Span())
	}
	end := make([]valued, len(cl.refs))
	if f.exit != nil {
		a.absorb(f.exit, inner)
		a.noteLeft(c.Expr(), lent, f.exit)
		for i, ref := range cl.refs {
			v, assigned := f.exit.get(ref.variable)
			if end[i] = ref.valued; assigned && (!v.typ.IsNil() || !ref.typ.IsNil()) {
				end[i] = v.each(a.orMixed)
			}
		}
		a.release(f.exit)
	}
	if len(cl.refs) > 0 {
		a.writes, a.assigned = a.writes[:writes], a.assigned[:assigned]
	}
	a.release(inner)
	if !documented {
		returns = a.lambdaReturn(returns, a.flow.result.typ)
	}
	closure := a.arena.Callable(types.CallableSpec{Form: types.Closure, Static: c.Static(), NoDiscard: a.marksNoDiscard(c.Attrs()), Purity: purity, Signature: true, Templates: head.templates[len(a.fn.templates):], Params: params, Return: a.orMixed(returns)})
	return certain(closure).overflowing(overflows).yielding(yields), end
}

func (a *Analyzer) lambda(e ast.Expr, s *scope) types.Type {
	reading := a.enterRereads(e.ID())
	defer a.leaveRereads()
	if a.quiet > 0 && a.rereads.readInRun(reading) && !a.rereads.again(reading) {
		return a.lambdaKept(e, reading, s)
	}
	run := a.rereads.enterRun()
	defer func() { a.rereads.run = run }()
	var held types.Type
	if c, ok := ast.As[ast.Closure](e); ok {
		held = a.closure(c, s, reading)
	} else {
		held = a.arrow(ast.Narrow[ast.ArrowFunction](e), s)
	}
	a.rereads.keepLambda(reading, held)
	return held
}

func (a *Analyzer) lambdaKept(e ast.Expr, reading rereadAt, s *scope) types.Type {
	a.takeThis(s)
	a.takeScope()
	a.closureReturn, a.closurePriced = types.Type{}, types.Type{}
	if c, ok := ast.As[ast.Closure](e); ok {
		refs := a.capturedReferences(c, s)
		a.anyCaptured(refs)
		for _, ref := range refs {
			s.set(ref.variable, ref.valued)
		}
		a.declared = a.declared[:len(a.declared)-len(refs)]
	}
	held := a.returningAnything(a.rereads.nodes[reading].lambda)
	a.sourced = heldSource(certain(held))
	return held
}

// returningAnything gives a closure of which it is not known what it returns.
func (a *Analyzer) returningAnything(closure types.Type) types.Type {
	params := make([]types.Type, closure.Len())
	for i := range params {
		params[i] = closure.At(i)
	}
	return a.arena.Callable(types.CallableSpec{Form: closure.Form(), Static: closure.Static(), NoDiscard: closure.NoDiscard(), Purity: closure.Purity(), Signature: true, Params: params, Return: a.arena.Mixed(types.MixedAny)})
}

func (a *Analyzer) capturedReferences(c ast.Closure, s *scope) []written {
	mark := len(a.declared)
	for _, use := range c.Uses().All() {
		if use.ByRef() {
			name := ast.VariableName(a.src.Text, use.Var())
			a.declared = append(a.declared, written{variable: name, valued: a.capturedReference(name, s)})
		}
	}
	return a.declared[mark:]
}

func (a *Analyzer) arrow(f ast.ArrowFunction, s *scope) types.Type {
	this, bound := a.takeThis(s)
	atOnce := a.takeAtOnce() || a.calledNow == f.Span()
	defer a.rescoped(a.takeScope())()
	defer a.uncovered()()
	sent := a.closureReturn
	a.closureReturn = types.Type{}
	a.arrowKeeps(f, s)
	inner := a.clone(s)
	names := a.namesTaken(f.Body().Node(), s)
	defer a.leaveNames(names)
	inner.exited, inner.watched = false, watchedCaptures{unlisted: true}
	inner.shareReferences(nil)
	inner.dropKept()
	inner.vars.conceal()
	writesShared := false
	if s.references.live() > 0 {
		variables := names.variables
		if names.open {
			variables = s.names()
		}
		for _, name := range variables {
			if s.sharesItems(name) {
				writesShared = a.captureShared(f.Expr(), name, inner, s) || writesShared
			}
		}
	}
	inner.forgetStatics()
	made := a.takeMade()
	defer func() { a.made = made }()
	a.restoreMade(made, inner)
	switch {
	case f.Static():
		a.unsetName(token.TextThis, inner)
		inner.forgetPath(lateClassPath)
		a.keepAliases(inner, s, names, atOnce)
	case bound:
		inner.setThis(certain(this), names)
		a.keepThis(inner, s, names, atOnce)
		a.keepAliases(inner, s, names, atOnce)
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.lambdaClasses(f.Params(), f.ReturnType())
	head := a.lambdaHead(f.Expr())
	a.lambdaDocChecked(f.Params(), f.ReturnType(), head)
	a.unusedClosureParameters(f.Params(), f.Body().Node())
	params := a.signature(f.Params(), inner, head)
	native := a.native(f.ReturnType())
	returns, sent, documented := a.lambdaReturns(native, sent, head)
	a.reachableWrittenBefore(inner, names)
	outer := a.enterLambda(arrowLambda)
	defer a.returning(returns)()
	throws := a.openThrows()
	base := a.flow.base
	a.flow.base = a.covering()
	enclosing := a.fn
	a.fn.returns, a.fn.declared, a.fn.yields, a.fn.yieldedFrom = returns, types.Type{}, [2]types.Type{}, len(a.flow.yielded)
	a.fn.head.returns, a.fn.head.returnsRef = a.lambdaReturnSpan(f.ReturnType(), head, f.Span()), f.ByRef()
	a.fn.templates = head.templates
	leaveGiven := a.arrowParametersGiven(f, inner)
	a.fn.closures = a.closuresOfArrow(f.Body(), inner)
	unused := a.discard(f.Body())
	a.closureParams, a.closureReturn = a.returnedParams(f.Body()), a.returnedReturn(f.Body())
	inferred := a.givenBack(f.Body(), inner, func() types.Type { return sent })
	a.closureParams = nil
	returned := a.after(f.Body(), inferred)
	a.endDiscard(unused)
	if generates(f.Node()) == generatorYes {
		inferred = a.generatorOf(a.arena.Void())
	} else if !returns.IsNil() && inferred.Kind() != types.KindNever {
		if !native.IsNil() {
			a.tooWideLambda(native, returned, f.Span())
		}
		if a.reports(returnCodes) {
			a.lambdaReturned(subject{name: token.TextFn}, a.expand(returns), sent, inferred, f.Body().Span())
		}
		a.arrowDeclaration(f.Body(), inferred)
	}
	if !documented {
		returns = a.lambdaReturn(returns, inferred)
	}
	a.flow.yielded = a.flow.yielded[:a.fn.yieldedFrom]
	a.fn.returns, a.fn.declared, a.fn.yields, a.fn.yieldedFrom, a.fn.head, a.fn.templates, a.fn.closures = enclosing.returns, enclosing.declared, enclosing.yields, enclosing.yieldedFrom, enclosing.head, enclosing.templates, enclosing.closures
	a.flow.base = base
	own := func(name string) bool { return hasParam(f.Params(), name, a.src.Text) }
	a.notesThrown(f.Body().Node(), throws, bodyEnd{released: a.notesReleased(f.Body().Node(), a.recordedScopes(), inner, own)})
	a.closeThrows(throws)
	purity := a.leaveLambda(outer, f.Params(), f.Body().Node())
	if writesShared {
		purity = types.Impure
	}
	a.flow.mixedResult = a.whollyMixed(inferred)
	if !documented {
		a.untypedLambdaReturn(f.ReturnType(), head, a.orMixed(returns), f.Span())
	}
	a.noteLeft(f.Expr(), a.lentFirst(f.Params(), f.Body().Node()), inner)
	leaveGiven(inferred)
	a.arrowHandled(f, inner, s)
	a.arrowHolds(f, s)
	a.release(inner)
	closure := a.arena.Callable(types.CallableSpec{Form: types.Closure, Static: f.Static(), NoDiscard: a.marksNoDiscard(f.Attrs()), Purity: purity, Signature: true, Templates: head.templates[len(a.fn.templates):], Params: params, Return: a.orMixed(returns)})
	a.sourced = heldSource(certain(closure).overflowing(returned.overflows.returnedAs(native, documented)).yielding(returned.yieldsAs(a, native, documented)))
	return closure
}

func (a *Analyzer) lambdaReturns(native, sent types.Type, head lambdaHead) (declared, open types.Type, documented bool) {
	declared = native
	if doc := a.lambdaDocReturn(head); !doc.IsNil() {
		declared, documented = a.narrowed(a.orMixed(native), doc), true
	}
	if !sent.IsNil() && a.infersAsPsalm() && (declared.IsNil() || a.accepts(a.expand(declared), sent) == acceptsAll) {
		return sent, types.Type{}, true
	}
	return declared, sent, documented
}

func (a *Analyzer) returning(t types.Type) func() {
	returns, declared, yields, subjected, closure := a.fn.returns, a.fn.declared, a.fn.yields, a.fn.subject, a.fn.closure
	a.fn.returns, a.fn.declared, a.fn.yields = t, types.Type{}, [2]types.Type{}
	a.fn.subject, a.fn.closure = subject{name: token.TextFunction}, true
	return func() {
		a.fn.returns, a.fn.declared, a.fn.yields, a.fn.subject, a.fn.closure = returns, declared, yields, subjected, closure
	}
}

func (a *Analyzer) signature(ps ast.Nodes[ast.Param], s *scope, head lambdaHead) []types.Type {
	expected, beside, site := a.closureParams, a.closureBeside, a.closureSite
	a.closureParams, a.closureBeside, a.closureSite = nil, lambdaBeside{}, nil
	mark := len(a.typeBuf)
	for i, p := range ps.All() {
		a.untypedLambdaParam(p, head, i)
		native := codex.ParamNative(a.arena, a.native(p.Type()), p.Default(), a.src.Text)
		t, local, held := native, native, inRange
		name := ast.VariableName(a.src.Text, p.Var())
		if declared := a.lambdaParam(head, name); !declared.IsNil() {
			t = a.narrowed(a.orMixed(native), declared)
			local = t
		} else if i < len(expected) && !p.Variadic() && (!isUnknown(expected[i]) || expected[i].Explicit() || expected[i].Joined()) {
			if t.IsNil() {
				t = expected[i]
			}
			local, held = a.narrowed(t, expected[i]), beside.of(i).accepted(native)
			if native.IsNil() && isUnknown(t) {
				t = types.Type{}
			}
		}
		s.set(name, valued{typ: local, native: native}.each(func(t types.Type) types.Type { return a.paramType(t, variadic(p)) }).overflowing(held))
		if p.Variadic() {
			s.bind(name, boundByVariadic)
		}
		if p.ByRef() {
			s.expose(name)
		}
		a.definedIn(p.Var(), s)
		if a.rec != nil {
			a.rec.note(p.ID(), factEnforced, factDocumented, !native.IsNil() && types.Equal(local, native))
		}
		if marker := a.closureMarker(site, i); !marker.IsNil() {
			t = marker
		}
		a.typeBuf = append(a.typeBuf, a.arena.Param(types.ParamSpec{
			Type: a.orMixed(t), Name: name, ByRef: p.ByRef(), Variadic: p.Variadic(), Optional: optionalParam(p),
		}))
	}
	return a.typeBuf[mark:len(a.typeBuf):len(a.typeBuf)]
}

func (a *Analyzer) narrowed(native, inferred types.Type) types.Type {
	t := a.check.Intersect(a.arena, native, inferred)
	switch {
	case t.Kind() == types.KindNever:
		return native
	case a.anyOf(native, isNull):
		return a.arena.Union(t, a.arena.Null())
	}
	return t
}

func (a *Analyzer) native(t ast.Type) types.Type {
	if t.IsNil() {
		return types.Type{}
	}
	out, _ := codex.NativeType(a.arena, t, a.src)
	return out
}
