package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) argumentsWritten(d declared, args []argument, s *scope) {
	a.callUnreached = unreached(s)
	if d.ok && d.kind == FunctionCall && walksProperties(d.member) && len(args) > iteratedArg {
		a.inferredSwept(args[iteratedArg].typ, args[iteratedArg].span, s)
	}
	a.argumentsTyped(d, args, s)
	a.aliasedByCallee(d, args)
	a.argumentsLeft(d, args)
	a.thrownWithin(d, args, s)
	a.valuesRefused(d, args, s)
	a.nullBytesRefused(d, args, s)
	a.callbacksCalled(d, args, s)
	a.generatorsGiven(args, s)
	a.codeRan(d, args, s)
	a.fiberSwitched(d, s)
	a.givenReleased(d, args, s)
	a.valuesHanded(d, args, s)
	a.resourcesClosed(d, args, s)
	a.referencesLent(d, args, s)
	a.referencesKept(d, args, s)
	if !d.ok || keepsFluentArguments(d) {
		return
	}
	writes := a.writesArguments(d)
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if ok && p.Flags()&symbols.ByRef != 0 {
			a.noteModified(arg.value)
			a.createsTarget(arg.value)
			a.noteReferred(d, p, arg.value)
			continue
		}
		if arg.unpack {
			a.notesUnpacked(d, i, arg.value)
		}
		if a.allOf(arg.typ, cannotHoldObject) {
			continue
		}
		mayWrite := writes || ok && passedWritten(p)
		if !mayWrite && (!ok || !a.trustsDeclaredWrites()) {
			if ok {
				a.passedTouched(arg.value, passedObject{to: d, param: p}, s)
			}
			continue
		}
		if key, held := a.stateKey(arg.value); held {
			a.objectPassed(key, passedObject{to: d, param: p}, mayWrite, s)
		}
	}
}

// valuesRefused narrows the variables a call was given to what its native parameter types
// take, since the call throws for the rest.
func (a *Analyzer) valuesRefused(d declared, args []argument, s *scope) {
	if !d.ok || a.peeking() || !a.infersAsPsalm() && !a.infersUndeclared() {
		return
	}
	for i, arg := range args {
		if !arg.typ.IsUnion() && cannotHoldObject(arg.typ) {
			continue
		}
		p, held := a.variablePassed(d, i, arg, s)
		if held < 0 || a.withoutStandIns(s.vars.at(held).typ) != arg.typ || p.Flags()&symbols.ByRef != 0 {
			continue
		}
		if !a.provesByTaking(d) {
			return
		}
		known := *s.vars.at(held)
		known.typ = arg.typ
		proof, proven := a.provenByTaking(d, p, &known)
		if !proven || a.writesLater(args[i+1:], known.name) || !a.declaredOnce(d) {
			continue
		}
		a.mayThrow(s)
		a.refineHeld(arg.value, s, proof)
		if isUnknown(arg.typ) {
			s.vars.edit(held).by = narrowedByOther
		}
	}
}

func (a *Analyzer) provesByTaking(d declared) bool {
	builtin := a.cb.Builtin(d.member.File())
	switch {
	case !runsDeclared(d):
		return false
	case a.infersAsPsalm():
		return !builtin
	}
	return d.member.Origin() == codex.Declared && (!builtin || a.cb.Version() >= token.PHP80)
}

func (a *Analyzer) declaredOnce(d declared) bool {
	switch {
	case a.infersAsPsalm():
		return true
	case d.kind == FunctionCall:
		return a.cb.OnlyFunction(d.member.Name())
	}
	return a.cb.OnlyClass(d.look.Declaring().Name())
}

func (a *Analyzer) provenByTaking(d declared, p codex.Param, held *variable) (refinement, bool) {
	if !a.infersAsPsalm() {
		return a.provenByCoercion(a.paramNative(d, p), a.cb.Builtin(d.member.File()), held)
	}
	native := a.arena.Import(p.Native())
	if !isUnknown(held.typ) {
		return refinement{removed: a.arena.Null()}, held.typ.IsUnion() && a.anyOf(held.typ, isNull) && !a.anyOf(native, isNull)
	}
	return refinement{to: a.coercible(native, false)}, a.strictTypes || !a.anyOf(native, coercesScalars)
}

func (a *Analyzer) paramNative(d declared, p codex.Param) types.Type {
	params := a.declaredParams(d)
	return params[slices.IndexFunc(params, func(q parameter) bool { return q.name == p.Name() })].native
}

// provenByCoercion only bounds an unknown value when the parameter type leaves open what is
// in it, as a mixed item or member would be reported where nothing is known to be wrong.
// Without strict types a string parameter also takes the objects of some builtin classes that
// no type tells from others. What is not reported for the unknown value is not reported for
// the values taken of it either.
func (a *Analyzer) provenByCoercion(native types.Type, builtin bool, held *variable) (refinement, bool) {
	if isUnknown(held.typ) {
		if apart := a.kindsRefused(taking{native: native, builtin: builtin, strict: a.strictTypes, unset: held.maybe}); apart.bounds {
			return a.boundBy(apart, held)
		}
	}
	switch {
	case isUnknown(native) || a.anyOf(native, isTemplate):
		return refinement{}, false
	case !isUnknown(held.typ) && a.check.Contains(native, held.typ):
		return refinement{}, false
	case a.convertsObjects(native) && !a.allOf(held.typ, cannotHoldObject):
		return a.withoutArrays(native, held)
	}
	taken := a.coercible(native, builtin)
	if held.maybe && a.anyOf(taken, isNull) || !isUnknown(held.typ) && a.check.Contains(taken, held.typ) {
		return refinement{}, false
	}
	narrowed := a.check.Intersect(a.arena, held.typ, taken)
	if a.uncheckedMixed(held.typ) {
		taken = a.arena.Benevolent(taken)
	}
	return refinement{to: taken, exact: true}, narrowed.Kind() != types.KindNever && !types.Equal(narrowed, held.typ) && !a.aliased(held.name)
}

func (a *Analyzer) convertsObjects(native types.Type) bool {
	return !a.strictTypes && a.anyOf(native, isString)
}

// withoutArrays leaves all of a value but the arrays, which PHP converts to no other type.
func (a *Analyzer) withoutArrays(native types.Type, held *variable) (refinement, bool) {
	leavesRest := isUnknown(held.typ) || a.anyOf(held.typ, isArray) && !a.allOf(held.typ, isArray)
	return refinement{removed: a.arena.MixedArray(types.MaybeEmpty)}, leavesRest && !a.anyOf(native, takesArrays) && !a.aliased(held.name)
}

// boundBy leaves an unknown value unknown, but for the kinds of values a native type refuses:
// what it cannot be is known then, and nothing is reported of what it is.
func (a *Analyzer) boundBy(apart kindsApart, held *variable) (refinement, bool) {
	proof := refinement{removed: apart.kinds}
	switch {
	case held.typ == apart.left:
		return refinement{}, false
	case !held.typ.Subtracted().IsNil() && a.refinedType(held.typ, proof) == held.typ:
		return refinement{}, false
	}
	return proof, !a.aliased(held.name)
}

// taking is a native type that takes a variable, which reads as null where it is unset.
type taking struct {
	native                 types.Type
	builtin, strict, unset bool
}

// kindsApart are kinds of values that a native type refuses, and what they leave of mixed.
type kindsApart struct {
	kinds, left types.Type
	bounds      bool
}

// kindsRefused gives the kinds of values that a native type refuses, where they are all it tells
// of an unknown value.
func (a *Analyzer) kindsRefused(t taking) kindsApart {
	if known, ok := a.kindsApart[t]; ok {
		return known
	}
	var apart kindsApart
	if !isUnknown(t.native) && !a.anyOf(t.native, isTemplate) && !a.convertsObjects(t.native) && a.anyOf(t.native, a.leavesPartsOpen) {
		kinds := a.kindsBesides(t)
		apart = kindsApart{kinds: kinds, left: a.check.Subtract(a.arena, a.arena.Mixed(types.MixedAny), kinds, &a.cases), bounds: true}
	}
	a.kindsApart[t] = apart
	return apart
}

// kindsBesides gives the kinds of values that share none with what a native type takes. No
// native type but mixed takes a resource.
func (a *Analyzer) kindsBesides(t taking) types.Type {
	ar := a.arena
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = append(a.typeBuf, ar.Resource(types.AnyResource), ar.Resource(types.ClosedResource))
	converts := !a.strictTypes && a.anyOf(t.native, coercesScalars)
	if arrays := ar.MixedArray(types.MaybeEmpty); a.check.Disjoint(t.native, arrays) {
		a.typeBuf = append(a.typeBuf, arrays)
	}
	if a.check.Disjoint(t.native, ar.Object()) {
		a.typeBuf = append(a.typeBuf, ar.Object())
	}
	if !converts && a.check.Disjoint(t.native, ar.Scalar()) {
		a.typeBuf = append(a.typeBuf, ar.Scalar())
	}
	if !t.unset && (!converts || !t.builtin) && !a.anyOf(t.native, isNull) {
		a.typeBuf = append(a.typeBuf, ar.Null())
	}
	return ar.Union(a.typeBuf[mark:]...)
}

func takesArrays(native types.Type) bool {
	return isArray(native) || native.Kind() == types.KindIterable || native.Kind() == types.KindCallable
}

// leavesPartsOpen tells whether a native type says of a value what it is, but not what is in
// it: the items of an array, or members beyond those of a class.
func (a *Analyzer) leavesPartsOpen(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindArray, types.KindObject, types.KindCallable, types.KindIterable, types.KindIntersection:
		return true
	case types.KindNamed:
		return !a.isFinal(atom)
	}
	return false
}

// coercible gives the values that a parameter of a native type takes. What PHP converts
// for the callee keeps its type in the variable.
func (a *Analyzer) coercible(native types.Type, builtin bool) types.Type {
	ar := a.arena
	if a.strictTypes {
		if a.anyOf(native, isFloat) {
			return ar.Union(native, ar.Int())
		}
		return native
	}
	if !a.anyOf(native, coercesScalars) {
		return native
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = append(a.typeBuf, native, ar.Int(), ar.Float(), ar.Bool(), ar.String(types.Numeric))
	if a.anyOf(native, func(atom types.Type) bool { return atom.Kind() == types.KindBool || isString(atom) }) {
		a.typeBuf = append(a.typeBuf, ar.String(0))
	}
	if builtin {
		a.typeBuf = append(a.typeBuf, ar.Null())
	}
	return ar.Union(a.typeBuf[mark:]...)
}

func coercesScalars(native types.Type) bool {
	return isNumber(native) || isString(native) || native.Kind() == types.KindBool
}

// calledOnObject narrows a variable to the objects in it, since a method call throws for the
// rest before it evaluates the arguments.
func (a *Analyzer) calledOnObject(m ast.MethodCall, s *scope) {
	if m.Nullsafe() || m.Object().Kind() != ast.KindVariable || !a.infersUndeclared() || a.peeking() {
		return
	}
	i := s.find(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](m.Object())))
	if i < 0 || a.allOf(s.vars.at(i).typ, isObject) {
		return
	}
	proof, proven := a.provenByCalling(s.vars.at(i))
	if !proven {
		return
	}
	a.mayThrow(s)
	unknown := isUnknown(s.vars.at(i).typ)
	a.refineHeld(m.Object(), s, proof)
	if unknown {
		s.vars.edit(i).by = narrowedByOther
	}
}

func (a *Analyzer) provenByCalling(held *variable) (refinement, bool) {
	switch {
	case isUnknown(held.typ):
		return a.boundBy(a.kindsRefused(taking{native: a.arena.Object(), unset: held.maybe}), held)
	case isUnknown(a.withoutStandIns(held.typ)):
		return refinement{}, false
	}
	proof := refinement{to: a.arena.Object(), exact: true}
	return proof, a.refinedType(held.typ, proof).Kind() != types.KindNever && !a.aliased(held.name)
}

// writesLater tells whether an argument evaluated after the variable may write it.
func (a *Analyzer) writesLater(args []argument, name string) bool {
	return slices.ContainsFunc(args, func(arg argument) bool {
		if isRead(arg.value) {
			return false
		}
		var b laterWrites
		a.gatherWrites(arg.value.Node(), &b)
		return b.open || slices.Contains(b.written, name) || slices.Contains(b.passed, name)
	})
}

func isRead(e ast.Expr) bool { return e.Kind() == ast.KindVariable || e.Kind() == ast.KindLiteral }

func runsDeclared(d declared) bool {
	named := d.kind == StaticCall || constructor(d.member)
	return d.kind == FunctionCall || !d.among && (d.exact || named && d.receiver.Late() == types.Exact || runsExactly(d))
}

func (a *Analyzer) variablePassed(d declared, i int, arg argument, s *scope) (p codex.Param, held int) {
	v, isVariable := ast.As[ast.Variable](arg.value)
	p, ok := memberParam(d.member, i, arg.name)
	if !isVariable || !ok || arg.unpack || isUnknown(p.Native()) {
		return p, -1
	}
	return p, s.find(ast.VariableName(a.src.Text, v))
}

func (a *Analyzer) objectPassed(key string, passed passedObject, mayWrite bool, s *scope) {
	own := paramWritten{unknown: true}
	if passed.param != (codex.Param{}) && a.trustsDeclaredWrites() {
		own = a.passedWrites(passed)
	}
	if own.unknown {
		if mayWrite {
			a.stateWritten(key, s)
		}
		return
	}
	own.writtenTo(key, !own.properties.empty() || !own.computed.empty(), s)
	if !own.computed.empty() {
		s.writeObject(key, token.TextNone, own.computes, certain(a.arena.Mixed(types.MixedNonNull)))
	}
	if mayWrite && key == token.TextThis && a.fn.inClass {
		a.forgetStaticState(a.fn.class, s)
	}
}

// passedTouched doubts the properties that a function writes on an object it is passed, although
// it does not tell that it writes any.
func (a *Analyzer) passedTouched(given ast.Expr, passed passedObject, s *scope) {
	if a.forgetsAliases() || s.vars.count(undoubtedPath) == 0 {
		return
	}
	key, named := a.stateKey(given)
	if !named || !s.undoubtedBeneath(key) {
		return
	}
	own := a.passedWrites(passed)
	if own.properties.empty() && own.computed.empty() {
		return
	}
	a.doubtWrites(key, func(rest string) bool {
		property, isProperty := propertyOf(rest)
		return isProperty && (own.properties.has(property) || own.computed.has(property))
	}, s)
}

func (a *Analyzer) callbacksCalled(d declared, args []argument, s *scope) {
	if !d.ok {
		return
	}
	builtin, tracks := a.cb.Builtin(d.member.File()), len(s.facts) > 0 || s.vars.count(pathVariable) > 0
	for i, arg := range args {
		callable := a.anyOf(arg.typ, isCallable)
		if !tracks && !callable && !namesMethod(arg.value) {
			continue
		}
		p, ok := memberParam(d.member, i, arg.name)
		if !ok {
			continue
		}
		if (callable && !builtin || a.takesCallable(p)) && p.Doc()&codex.LaterInvoked == 0 {
			a.staticsCalled(arg.value, arg.typ, s)
			a.methodsCalled(arg.value, arg.typ, s)
		}
		if !callable && !namesMethod(arg.value) || !a.callsAtOnce(d, p) {
			continue
		}
		if callable {
			a.outsideCalled(arg.typ, s)
		}
		a.callableWritten(arg.value, arg.typ, s)
	}
}

func (a *Analyzer) callsAtOnce(d declared, p codex.Param) bool {
	if p.Doc()&codex.LaterInvoked != 0 {
		return false
	}
	return p.Doc()&codex.ImmediatelyInvoked != 0 || d.kind == FunctionCall && a.anyOf(a.arena.Import(p.Type()), isCallable)
}

// callsBackAtOnce names the builtins, besides those of builtinClosureParams, that are done with
// a callable when they return. One that is missing here only leaves a type wider.
var callsBackAtOnce = map[string]bool{
	functionArrayReduce: true, functionUsort: true, functionUasort: true, functionUksort: true,
	functionPregReplaceCallback: true, functionIteratorApply: true,
	functionCallUserFunc: true, functionCallUserFuncArray: true,
	functionForwardStaticCall: true, functionForwardStaticCallArray: true,
}

// neverKeeps tells whether a callee is known to run a callable only while it is called.
// Any other may keep it, also where callsAtOnce takes it to be run at once.
func (a *Analyzer) neverKeeps(d declared, i int, name string) bool {
	p, ok := memberParam(d.member, i, name)
	switch {
	case !ok:
		return false
	case p.Doc()&codex.ImmediatelyInvoked != 0, p.Doc()&codex.OnlyCalled != 0 && (d.kind == FunctionCall || runsExactly(d)):
		return true
	}
	called := a.hooks.lowered(d.name)
	_, iterates := builtinClosureParams[string(called)]
	return d.kind == FunctionCall && a.cb.Builtin(d.member.File()) && (iterates || callsBackAtOnce[string(called)])
}

func (a *Analyzer) writesArguments(d declared) bool {
	m := d.member
	isConstructor := d.kind != FunctionCall && constructor(m)
	returnsVoid := m.Type().Kind() == types.KindVoid
	if !isConstructor && returnsVoid && !anyParam(m, callablePure) {
		return !a.cb.Builtin(m.File()) || !listsWrites(m)
	}
	if pure, known := declaredPurity(d.member.Doc(), d.owner(), isConstructor || !returnsVoid); known {
		return !pure
	}
	return d.kind != FunctionCall && isThisType(m.Type())
}

func listsWrites(m codex.Member) bool {
	return m.Doc()&codex.MutationFree != 0 || anyParam(m, passedWritten)
}

func anyParam(m codex.Member, is func(codex.Param) bool) bool {
	for p := range m.Params() {
		if is(p) {
			return true
		}
	}
	return false
}

func passedWritten(p codex.Param) bool { return p.Doc()&codex.PureUnlessParameterPassed != 0 }

func keepsFluentArguments(d declared) bool {
	if d.kind != MethodCall || !isThisType(d.member.Type()) {
		return false
	}
	pure, known := declaredPurity(d.member.Doc(), d.owner(), true)
	return pure || !known
}

func (d declared) owner() codex.DocFlags {
	if d.kind == FunctionCall {
		return 0
	}
	return d.look.Declaring().Doc()
}

func declaredPurity(doc, owner codex.DocFlags, classPure bool) (pure, known bool) {
	switch {
	case doc&codex.Pure != 0:
		return true, true
	case doc&codex.Impure != 0:
		return false, true
	case owner&codex.AllMethodsPure != 0:
		return classPure, classPure
	case owner&codex.AllMethodsImpure != 0:
		return false, true
	}
	return false, false
}
