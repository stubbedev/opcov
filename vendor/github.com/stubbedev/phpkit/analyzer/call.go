package analyzer

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func notObject(k types.Kind) bool {
	switch k {
	case types.KindBool, types.KindTrue, types.KindFalse, types.KindInt, types.KindIntLit, types.KindFloat, types.KindFloatLit,
		types.KindString, types.KindStringLit, types.KindClassString, types.KindClassStringLit, types.KindScalar, types.KindNumeric,
		types.KindArrayKey, types.KindResource, types.KindArray, types.KindList, types.KindShape, types.KindVoid:
		return true
	}
	return false
}

type argument struct {
	name string
	valued
	// follows is the type with what stands for the parameters of the body that is read.
	follows types.Type
	priced  types.Type
	unpack  bool
	// mayLack tells that what is unpacked may have no value for the parameter.
	mayLack bool
	// unset tells that the variable passed may not be set.
	unset bool
	// left is what the callee leaves in the variable, where only its body tells.
	left *valued
	// handedOn tells that what is passed are the arguments of a variadic parameter,
	// where PHP puts the positional ones first.
	handedOn   bool
	lambda     bool
	sent       bool
	passed     bool
	withoutNul bool
	span       ast.Span
	value      ast.Expr
	variable   string
	entries    int
	shared     bool
	deferred   bool
	made       captureRange
}

func (g argument) inferred() types.Type {
	if g.priced.IsNil() {
		return g.typ
	}
	return g.priced
}

type written struct {
	variable string
	at       ast.Span
	valued
	path     bool
	extended bool
}

type overwritten struct {
	target ast.Expr
	valued
}

type parameter struct {
	name     string
	typ      types.Type
	native   types.Type
	out      types.Type
	written  types.Type
	def      types.Type
	flags    symbols.Flags
	enforced bool
}

type callee struct {
	subject  subject
	params   []parameter
	returns  types.Type
	receiver types.Type
	class    codex.Class
	callable types.Type
	member   codex.Member
	extra    bool
	// loose is the body that runs if what it returns follows from the arguments.
	loose *looseReturn
}

func (c callee) defaultOf(template types.Type) types.Type {
	if c.member == (codex.Member{}) || !c.subject.declares(template) {
		return types.Type{}
	}
	for t := range c.member.Templates() {
		if t.Name() == template.Name() {
			return t.Default()
		}
	}
	return types.Type{}
}

func (s subject) declares(template types.Type) bool {
	return s.class == token.TextNone || declaredByMember(template)
}

func (c callee) constructs(template types.Type) bool {
	return strings.EqualFold(c.subject.name, token.TextConstructor) && strings.EqualFold(template.Owner(), c.subject.class)
}

func (c callee) owns(template types.Type) bool {
	if c.callable.IsNil() {
		return true
	}
	for own := range c.callable.Templates() {
		if sameTemplate(own, template) {
			return true
		}
	}
	return false
}

type bound struct {
	template types.Type
	value    types.Type
	raw      types.Type
	upper    types.Type
	outside  types.Type
	weak     bool
}

func (b bound) absorbed() bool { return b.raw.IsNil() }

func (b bound) given() types.Type {
	if b.outside.IsNil() {
		return b.raw
	}
	return b.outside
}

func (b bound) failed() bool { return !b.absorbed() && b.raw.Unresolved() }

const bindCapacity = 16

type declared struct {
	member   codex.Member
	callable types.Type
	look     codex.Lookup
	class    codex.Class
	receiver types.Type
	name     string
	at       ast.Span
	kind     CallKind
	lambda   ast.Expr
	exact    bool
	// among tells that the receiver may be of another type, or null.
	among bool
	// construct tells that the language itself takes the arguments, which it does by value.
	construct bool
	// received tells that the body is read as the class of the receiver runs it.
	received bool
	// left is the parameter of which the body is read for what it leaves in it.
	left leftParam
	// included is the file of which the code outside of its functions is read, if any.
	included *codex.File
	// given is what a call passes that the body is read with, if anything.
	given *givenParams
	ok    bool
}

func methodCalled(kind CallKind, k codex.Class, look codex.Lookup, receiver types.Type, at ast.Span) declared {
	d := declared{member: look.Member(), look: look, class: k, receiver: receiver, name: look.Name(), at: at, kind: kind, ok: true}
	d.exact = runsExactly(d) || receiver.Instance()
	return d
}

func (a *Analyzer) declaredMethod(kind CallKind, k codex.Class, receiver types.Type, name string, at ast.Span) declared {
	d := declared{class: k, receiver: receiver, name: name, at: at, kind: kind}
	if look, ok := a.callableMethod(k, receiver, name); ok {
		d.member, d.look, d.ok = look.Member(), look, true
		return d
	}
	if m, ok := a.extensionMethod(accessOf(k, receiver, name)); ok {
		d.callable = m.Callable
	}
	return d
}

// callableMethod is the method a call reaches. One that cannot be called from
// here, or that a @method tag types as no more than mixed, gives way to what an
// extension knows.
func (a *Analyzer) callableMethod(k codex.Class, receiver types.Type, name string) (codex.Lookup, bool) {
	look, ok := k.Method(name)
	if !ok {
		return look, false
	}
	look = look.Called()
	if len(a.hooks.methods) == 0 {
		return look, true
	}
	untyped := look.Member().Origin() == codex.PseudoMethod && isUnknown(look.Member().Type())
	if look.Visibility() == symbols.Public && !untyped {
		return look, true
	}
	if !untyped && a.visible(k, look, look.Visibility()) {
		return look, true
	}
	if _, extended := a.extensionMethod(accessOf(k, receiver, name)); extended {
		return codex.Lookup{}, false
	}
	return look, true
}

func (a *Analyzer) extensionMethod(x MemberAccess) (ResolvedMethod, bool) {
	m, ok := a.askMethod(x)
	a.asked(twinAsk{kind: askedMethod, of: x, callee: m.Callee, gives: m.Callable, ok: ok})
	return m, ok
}

func (a *Analyzer) askMethod(x MemberAccess) (ResolvedMethod, bool) {
	for _, e := range a.hooks.methods {
		if m, ok := e.Method(a.arena, x); ok {
			return m, true
		}
	}
	return ResolvedMethod{}, false
}

func (a *Analyzer) magicRefuses(x MemberAccess) bool {
	ok := a.askRefusal(x)
	a.asked(twinAsk{kind: askedRefusal, of: x, ok: ok})
	return ok
}

func (a *Analyzer) askRefusal(x MemberAccess) bool {
	return slices.ContainsFunc(a.hooks.refusals, func(e RefusingExtension) bool { return e.Refuses(a.arena, x) })
}

func (a *Analyzer) extensionCalled(x MemberAccess) (ResolvedMethod, bool) {
	m, ok := a.extensionMethod(x)
	if !ok {
		return ResolvedMethod{}, false
	}
	if m.Callee == (Callee{}) {
		m.Callee = Callee{Class: x.Class.Name(), Name: x.Name}
	}
	a.noteCallee(m.Callee)
	return m, true
}

func (d declared) callee() Callee {
	if d.kind == FunctionCall {
		return Callee{Name: d.name}
	}
	return Callee{Class: d.class.Name(), Name: d.name}
}

func (a *Analyzer) declaredParams(d declared) []parameter {
	if d.kind == FunctionCall {
		return a.memberParams(d.member)
	}
	return a.lookupParams(d.class, d.look)
}

func (d declared) byRef(i int, name string) bool {
	if !d.ok {
		return callableByRef(d.callable, i, name)
	}
	p, ok := memberParam(d.member, i, name)
	return ok && p.Flags()&symbols.ByRef != 0
}

// mayRefer tells whether the callee may take an argument by reference, as one does that
// nothing is known of.
func (d declared) mayRefer(i int, name string) bool {
	return d.byRef(i, name) || !d.ok && (d.callable.Kind() != types.KindCallable || !d.callable.HasSignature())
}

func callableByRef(callable types.Type, i int, name string) bool {
	for atom := range callable.Atoms() {
		if p, ok := callableParam(atom, i, name); ok && p.ByRef() {
			return true
		}
	}
	return false
}

func callableParam(atom types.Type, i int, name string) (types.Type, bool) {
	if atom.Kind() != types.KindCallable || !atom.HasSignature() {
		return types.Type{}, false
	}
	n := atom.Len()
	if name != token.TextNone {
		for j := range n {
			if p := atom.At(j); p.Name() == name {
				return p, true
			}
		}
		return types.Type{}, false
	}
	switch {
	case i < n:
		return atom.At(i), true
	case n > 0 && atom.At(n-1).Variadic():
		return atom.At(n - 1), true
	}
	return types.Type{}, false
}

func memberParam(m codex.Member, i int, name string) (codex.Param, bool) {
	n := m.NumParams()
	if name != token.TextNone {
		for j := range n {
			if p := m.Param(j); p.Name() == name {
				return p, true
			}
		}
		return codex.Param{}, false
	}
	switch {
	case i < n:
		return m.Param(i), true
	case n > 0:
		if p := m.Param(n - 1); p.Flags()&symbols.Variadic != 0 {
			return p, true
		}
	}
	return codex.Param{}, false
}

func (a *Analyzer) readsReference(d declared, i int, name string) bool {
	if !d.ok || !a.cb.Builtin(d.member.File()) {
		return false
	}
	p, ok := memberParam(d.member, i, name)
	return ok && p.Flags()&symbols.ByRef != 0 && p.Out().IsNil() && p.Native().Kind() != types.KindMixed
}

func (a *Analyzer) refusesUndefined(d declared, i int, name string) bool {
	return (!d.ok || !a.cb.Builtin(d.member.File())) && a.refusesNull(d, i, name)
}

func (a *Analyzer) refusesNull(d declared, i int, name string) bool {
	native := a.lambdaNative(d.lambda, i, name)
	if d.ok {
		p, _ := callee{params: a.declaredParams(d)}.paramFor(i, name)
		native = p.native
	}
	return !native.IsNil() && a.neverNull(a.expand(native))
}

// passesNewItem tells whether an argument is an item PHP appends to an array for
// the call, which holds null.
func (a *Analyzer) passesNewItem(arg ast.Expr, s *scope) bool {
	return appends(arg) && a.allOf(a.quietly(ast.Narrow[ast.ArrayDimFetch](arg).Array(), s).typ, isArray)
}

func (a *Analyzer) lambdaNative(lambda ast.Expr, i int, name string) types.Type {
	if lambda.IsNil() {
		return types.Type{}
	}
	for at, p := range lambdaParams(lambda).All() {
		if name == token.TextNone && (at == i || p.Variadic() && at < i) || name != token.TextNone && ast.VariableName(a.src.Text, p.Var()) == name {
			return codex.ParamNative(a.arena, a.native(p.Type()), p.Default(), a.src.Text)
		}
	}
	return types.Type{}
}

func isLambda(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindClosure, ast.KindArrowFunction:
		return true
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		return !t.Then().IsNil() && isLambda(t.Then()) || isLambda(t.Else())
	}
	return false
}

func (a *Analyzer) arguments(list ast.ArgList, s *scope, d declared) []argument {
	mark := len(a.argBuf)
	if value := a.assigning.value; !value.IsNil() && value.Span() == d.at {
		a.assigning.callee = d
	}
	handed := a.handed
	a.handed = handedOver
	captured := len(a.madeCaptures)
	defer func() { a.handed, a.madeCaptures = handed, a.madeCaptures[:captured] }()
	lambdas := false
	for i, arg := range list.Args().All() {
		at := argument{name: a.argumentName(arg), unpack: arg.Unpack(), span: arg.Span(), value: arg.Value(), handedOn: a.strict&StrictUnpacking != 0 && a.holdsArguments(arg.Value(), s)}
		a.noteArgument(d, i, arg)
		literal := !arg.Unpack() && a.holdsLambda(arg.Value())
		at.lambda = isLambda(arg.Value())
		if at.lambda || literal && onlyLambdas(arg.Value()) {
			at.made = a.capturesMade(d, list.Args(), i, s)
			at.deferred = arg.Value().Kind() != ast.KindTernary || at.made.empty()
		}
		lambdas = lambdas || at.deferred
		if !at.deferred && !literal {
			a.argument(&at, arg, i, s, d)
		}
		a.argBuf = append(a.argBuf, at)
		if literal && !at.deferred {
			a.lambdaLiteral(d, i, a.argBuf[mark:], s)
		}
	}
	args := a.argBuf[mark:len(a.argBuf):len(a.argBuf)]
	a.nullBytesPassed(d, args, s)
	defer a.unknownWrites(d, args, s)
	if !lambdas {
		return args
	}
	for i, arg := range list.Args().All() {
		if !args[i].deferred {
			continue
		}
		a.made = a.madeCaptures[args[i].made.from:args[i].made.to]
		if !args[i].lambda {
			a.lambdaLiteral(d, i, args, s)
			a.made = nil
			continue
		}
		params := a.expectedParams(d, i, args, s)
		a.frameLambda(d, i, args)
		a.closureParams, a.closurePlace = params, a.argumentPlace(d, i, args)
		a.runsAtOnce = d.ok && a.neverKeeps(d, i, args[i].name)
		a.pricedFor = arg.Value().ID()
		a.argument(&args[i], arg, i, s, d)
		if arg.Value().Kind() == ast.KindClosure {
			args[i].priced = a.withoutStandIns(a.closurePriced)
		}
		a.closureParams, a.closureBeside, a.closurePlace, a.closurePriced, a.made, a.runsAtOnce = nil, lambdaBeside{}, lambdaPlace{}, types.Type{}, nil, false
	}
	return args
}

func (a *Analyzer) frameLambda(d declared, i int, args []argument) {
	a.closureBeside = a.besideHanded(d, i, args)
	a.staticClosure(d, i, args[i])
	if this, scope, ok := a.closureBinding(d, i, args); ok {
		a.closureThis, a.closureScope = this, scope
		return
	}
	a.frameThis(a.boundThis(d, i, args[i].name, args))
}

func staticLambda(e ast.Expr) bool {
	if e.Kind() == ast.KindClosure {
		return ast.Narrow[ast.Closure](e).Static()
	}
	return e.Kind() == ast.KindArrowFunction && ast.Narrow[ast.ArrowFunction](e).Static()
}

func (a *Analyzer) staticClosure(d declared, i int, arg argument) {
	if !d.ok || !a.enabled.has(StaticClosureArgument) || !staticLambda(arg.value) {
		return
	}
	c := callee{params: a.declaredParams(d)}
	if j, ok := c.paramIndex(i, arg.name); ok && !a.closureThisOf(d, j).IsNil() {
		a.breach(StaticClosureArgument, arg.span, msgStaticClosure, c.params[j].name, d.name)
	}
}

func (a *Analyzer) frameThis(this types.Type) {
	a.closureThis = this
	if this.Kind() == types.KindNamed {
		a.closureScope, _ = a.classNamed(this.Class())
	}
}

func (a *Analyzer) frameCalled(m ast.MethodCall, s *scope) {
	if !isLambda(m.Object()) || m.Args().Args().Len() == 0 {
		return
	}
	if name, ok := codex.MemberName(m.Name(), a.src.Text); ok && strings.EqualFold(name, token.TextCallClosure) {
		a.frameThis(a.quietly(m.Args().Args().At(0).Value(), s).typ)
	}
}

func (a *Analyzer) argument(at *argument, arg ast.Arg, i int, s *scope, d declared) {
	a.referredTo(d, i, arg, at.name, s)
	v, isVariable := ast.As[ast.Variable](arg.Value())
	if held, ok := dimRoot(arg.Value()); ok && d.mayRefer(i, at.name) {
		a.captureWritten(ast.VariableName(a.src.Text, held), s)
		a.sweptWritten(arg.Value(), s)
	}
	switch {
	case isVariable && a.readsReference(d, i, at.name):
		at.variable = ast.VariableName(a.src.Text, v)
		at.valued = a.evaluate(arg.Value(), s)
	case isVariable && d.byRef(i, at.name):
		at.variable = ast.VariableName(a.src.Text, v)
		if !s.surelyHolds(at.variable) && a.refusesUndefined(d, i, at.name) {
			a.variable(v, s)
		}
		at.unset = !s.surelyHolds(at.variable)
		at.valued = a.reference(v, at.variable, s)
		if !d.ok || !a.cb.Builtin(d.member.File()) {
			s.dropNative(at.variable)
		}
	case d.byRef(i, at.name):
		a.passedByReference(d, i, arg, s)
		a.widthReferenced(d, i, arg, s)
		a.onlyAssigned(arg.Value(), s)
		outer := a.silence(writableOffsetCodes)
		at.valued = a.createdBy(arg.Value(), s)
		if a.passesNewItem(arg.Value(), s) && a.refusesNull(d, i, at.name) {
			at.valued = certain(a.arena.Null())
		}
		a.silent = outer
	default:
		at.valued, at.passed = a.evaluate(arg.Value(), s), a.passedBefore(arg.Value(), s)
	}
	if copiesArrayKeys(d) {
		at.valued = at.each(a.copiedIntoMap)
	}
	if a.inferred.handsOn != nil {
		at.follows, at.valued = at.typ, at.each(a.withoutStandIns)
	}
	at.entries = a.leastEntries(arg.Value(), at.typ, s)
	at.shared = a.lendsItems(arg.Value(), at.typ, s, anyReference)
}

const (
	bindThisArg  = 1
	bindScopeArg = 2
)

func (a *Analyzer) closureBinding(d declared, i int, args []argument) (types.Type, codex.Class, bool) {
	if i != 0 || d.kind != StaticCall || !strings.EqualFold(d.class.Name(), token.TextClosure) || !strings.EqualFold(d.name, token.TextBind) || len(args) <= bindThisArg {
		return types.Type{}, codex.Class{}, false
	}
	this := args[bindThisArg].typ
	if len(args) > bindScopeArg {
		scope := args[bindScopeArg].typ
		if k, ok := a.scopeClass(scope); ok {
			return a.arena.Named(k.Name(), types.Exact), k, true
		}
		if this.Kind() == types.KindObject || isUnknown(this) {
			this = a.unnamedThis(scope)
		}
	}
	return this, codex.Class{}, !a.allOf(this, isNull)
}

func (a *Analyzer) unnamedThis(scope types.Type) types.Type {
	if scope.Kind() == types.KindObject {
		return a.arena.UnresolvedMixed()
	}
	return a.arena.Object()
}

func (a *Analyzer) scopeClass(t types.Type) (codex.Class, bool) {
	switch t.Kind() {
	case types.KindNamed, types.KindClassStringLit:
		return a.classNamed(t.Class())
	case types.KindStringLit:
		return a.classNamed(t.Literal())
	case types.KindClassString:
		if of := t.Of(); of.Kind() == types.KindNamed {
			return a.classNamed(of.Class())
		}
	}
	return codex.Class{}, false
}

func (a *Analyzer) boundThis(d declared, i int, name string, prior []argument) types.Type {
	if t, ok := a.extendedThis(d, i, prior); ok {
		return t
	}
	if !d.ok {
		return types.Type{}
	}
	c := callee{params: a.declaredParams(d), receiver: d.receiver}
	j, ok := c.paramIndex(i, name)
	if !ok {
		return types.Type{}
	}
	this := a.closureThisOf(d, j)
	if this.IsNil() {
		return types.Type{}
	}
	if d.kind != FunctionCall && !d.receiver.IsNil() {
		c.class = d.class
	}
	var binds []bound
	for j, arg := range prior {
		if q, ok := c.paramFor(j, arg.name); ok && !arg.unpack {
			a.infer(q.typ, arg.inferred(), &binds)
		}
	}
	return a.expand(a.bind(this, binds, c))
}

func (a *Analyzer) expectedParams(d declared, i int, args []argument, s *scope) []types.Type {
	if params, ok := a.extendedParams(d, i, args); ok {
		return params
	}
	mark := len(a.params)
	defer func() { a.params = a.params[:mark] }()
	reserved := len(a.bindBuf)
	defer func() { a.bindBuf = a.bindBuf[:reserved] }()
	c, want, binds, ok := a.expectation(d, i, args)
	if !ok {
		return nil
	}
	expected, ok := a.commonSignature(want)
	if !ok || a.bind(want, binds, c).Explicit() {
		return nil
	}
	if passes(expected, expected.Return()) {
		l := lambda{d: d, i: i, args: args, c: c, expected: expected}
		if seeded(expected, binds) {
			binds = a.accumulated(l, binds, s)
		} else {
			binds = a.inferLambdaReturn(l, binds, a.probeLambda(l, a.open(l, binds, a.unresolved), s))
		}
	}
	return a.boundParams(expected, binds, c)
}

func (a *Analyzer) expectation(d declared, i int, args []argument) (callee, types.Type, []bound, bool) {
	c, ok := a.expectingCallee(d, args)
	if !ok {
		return callee{}, types.Type{}, nil, false
	}
	expecting, ok := c.paramFor(i, args[i].name)
	if !ok {
		return callee{}, types.Type{}, nil, false
	}
	binds := a.reserveBinds()
	var pins []bound
	passed := make([]string, 0, len(args))
	for k, arg := range args {
		if q, ok := c.paramFor(k, arg.name); ok && !arg.unpack {
			pins = a.inferArgument(q.typ, arg.inferred(), &binds, pins)
			passed = append(passed, q.name)
		}
	}
	a.inferDefaults(c, func(name string) bool { return slices.Contains(passed, name) }, &binds)
	a.pin(binds, pins)
	binds = slices.DeleteFunc(binds, bound.failed)
	return c, a.decidedBy(args, expecting.typ, c, binds), binds, true
}

func (a *Analyzer) decidedBy(args []argument, want types.Type, c callee, binds []bound) types.Type {
	if !a.anyOf(want, isConditional) {
		return want
	}
	mark := len(a.pairs)
	defer func() { a.pairs = a.pairs[:mark] }()
	return a.conditionals(want, c, a.pair(c, args), binds)
}

func seeded(expected types.Type, binds []bound) bool {
	return slices.ContainsFunc(binds, func(b bound) bool {
		return !b.absorbed() && sharesTemplate(expected.Return(), b.template) && passes(expected, b.template)
	})
}

func (a *Analyzer) unresolved(template types.Type) types.Type {
	if a.infersAsPsalm() {
		return a.arena.Mixed(types.MixedAny)
	}
	return a.arena.Import(template)
}

func (a *Analyzer) open(l lambda, binds []bound, start func(template types.Type) types.Type) []bound {
	binds = slices.Clone(binds)
	l.expected.Return().Walk(func(t types.Type) bool {
		if t.Kind() == types.KindTemplate && l.c.owns(t) && rawBound(binds, t).IsNil() {
			from := start(t)
			binds = append(binds, bound{template: t, value: from, raw: from})
		}
		return true
	})
	return binds
}

func (a *Analyzer) expectingCallee(d declared, args []argument) (callee, bool) {
	switch {
	case d.ok:
		c := callee{subject: subject{name: d.name}, params: a.retypedParams(d, a.declaredParams(d), args), receiver: d.receiver, member: d.member}
		if d.kind != FunctionCall && !d.receiver.IsNil() {
			c.class, c.subject.class = d.class, d.class.Name()
		}
		return c, true
	case d.callable.Kind() == types.KindCallable && d.callable.HasSignature():
		return callee{params: a.callableParams(d.callable), callable: d.callable}, true
	}
	return callee{}, false
}

type lambda struct {
	d        declared
	i        int
	args     []argument
	c        callee
	expected types.Type
}

func passes(expected, templates types.Type) bool {
	for k := range expected.Len() {
		if sharesTemplate(expected.At(k).ParamType(), templates) {
			return true
		}
	}
	return false
}

func (a *Analyzer) boundParams(expected types.Type, binds []bound, c callee) []types.Type {
	params := make([]types.Type, expected.Len())
	for k := range expected.Len() {
		params[k] = a.unwrapped(a.expand(a.substitute(expected.At(k).ParamType(), binds, c, returned)))
	}
	return params
}

// accumulated reads a lambda with what it gave before until that no longer changes. This ends:
// from maxPasses on a bind either stays as it is or becomes the general form of itself and what
// the lambda gives, which holds one level of each kind of value and no literals, bounds or
// arguments. A general form can only gain kinds from then on, and there are fewer than ten.
func (a *Analyzer) accumulated(l lambda, seed []bound, s *scope) []bound {
	binds := a.open(l, seed, func(types.Type) types.Type { return a.arena.Never() })
	for round := 0; ; round++ {
		next := a.inferLambdaReturn(l, binds, a.probeLambda(l, binds, s))
		if round >= widenAfter {
			widen := a.widened
			if round >= maxPasses {
				widen = a.joinedForm
			}
			for k := range next {
				if k < len(binds) {
					next[k].raw = widen(binds[k].raw, next[k].raw)
				}
			}
		}
		if a.sameBinds(binds, next) {
			return next
		}
		binds = next
	}
}

func (a *Analyzer) probeLambda(l lambda, binds []bound, s *scope) types.Type {
	a.frameLambda(l.d, l.i, l.args)
	return a.probeClosure(l.args[l.i].value, a.boundParams(l.expected, binds, l.c), s)
}

func (a *Analyzer) probeClosure(value ast.Expr, params []types.Type, s *scope) types.Type {
	issues, thrown, points := len(a.issues), len(a.flow.thrown), len(a.flow.points)
	probe := a.clone(s)
	a.closureParams, a.pricedFor = params, value.ID()
	a.quiet++
	closure := a.expr(value, probe)
	a.quiet--
	if inferred := a.closurePriced; value.Kind() == ast.KindClosure && !inferred.IsNil() {
		closure = inferred
	}
	a.closureParams, a.closureBeside, a.closurePriced = nil, lambdaBeside{}, types.Type{}
	a.release(probe)
	a.issues, a.flow.thrown, a.flow.points = a.issues[:issues], a.flow.thrown[:thrown], a.flow.points[:points]
	return closure
}

func (a *Analyzer) inferLambdaReturn(l lambda, binds []bound, closure types.Type) []bound {
	next := slices.Clone(binds)
	for atom := range closure.Atoms() {
		if atom.Kind() == types.KindCallable && atom.HasSignature() {
			a.infer(l.expected.Return(), atom.Return(), &next)
		}
	}
	return next
}

func (a *Analyzer) sameBinds(before, after []bound) bool {
	return slices.EqualFunc(before, after, func(x, y bound) bool { return types.Equal(x.raw, y.raw) })
}

func signatureOf(t types.Type) (types.Type, bool) {
	for atom := range t.Atoms() {
		if atom.Kind() == types.KindCallable && atom.HasSignature() {
			return atom, true
		}
	}
	return types.Type{}, false
}

func (a *Analyzer) commonSignature(t types.Type) (types.Type, bool) {
	common, ok := signatureOf(t)
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindCallable || !atom.HasSignature() || atom == common {
			continue
		}
		params := make([]types.Type, atom.Len())
		for i := range params {
			p := atom.At(i)
			params[i] = p
			if i < common.Len() {
				params[i] = a.arena.Param(types.ParamSpec{
					Type: a.arena.Union(common.At(i).ParamType(), p.ParamType()), Name: p.Name(), ByRef: p.ByRef(), Variadic: p.Variadic(), Optional: p.Optional(),
				})
			}
		}
		common = a.arena.Callable(types.CallableSpec{Signature: true, Params: params, Return: a.arena.Union(common.Return(), atom.Return())})
	}
	return common, ok
}

func sharesTemplate(t, other types.Type) bool {
	if !types.HasTemplate(t) || !types.HasTemplate(other) {
		return false
	}
	shared := false
	t.Walk(func(x types.Type) bool {
		if x.Kind() == types.KindTemplate {
			other.Walk(func(y types.Type) bool {
				shared = shared || y.Kind() == types.KindTemplate && sameTemplate(x, y)
				return !shared
			})
		}
		return !shared
	})
	return shared
}

func (a *Analyzer) closureThisOf(d declared, i int) types.Type {
	if d.kind == FunctionCall {
		return a.arena.Import(d.member.Param(i).ClosureThis())
	}
	return d.look.ParamClosureThis(a.arena, i)
}

func (a *Analyzer) extendedThis(d declared, i int, prior []argument) (types.Type, bool) {
	return extendedClosure(a, &a.hooks.closures, &a.hooks.bound, d, prior, func(e ClosureThisExtension, c Call) (types.Type, bool) {
		return e.ClosureThis(c, i)
	})
}

func (a *Analyzer) retypedParams(d declared, params []parameter, args []argument) []parameter {
	var out []parameter
	for i := range params {
		t, ok := extendedClosure(a, &a.hooks.parameterTypes, &a.hooks.retyping, d, args, func(e ParameterTypeExtension, c Call) (types.Type, bool) {
			c.param = params[i].typ
			return e.ParameterType(c, i)
		})
		if !ok {
			continue
		}
		if out == nil {
			mark := len(a.signed)
			a.signed = append(a.signed, params...)
			out = slices.Clip(a.signed[mark:])
		}
		out[i].typ, out[i].written, out[i].enforced = t, t, false
	}
	if out == nil {
		return params
	}
	return out
}

func (a *Analyzer) extendedParams(d declared, i int, prior []argument) ([]types.Type, bool) {
	return extendedClosure(a, &a.hooks.closureParams, &a.hooks.typing, d, prior, func(e ClosureParamsExtension, c Call) ([]types.Type, bool) {
		return e.ClosureParams(c, i)
	})
}

func extendedClosure[E Targeted, R any](a *Analyzer, t *targets[E], buf *[]E, d declared, prior []argument, ask func(E, Call) (R, bool)) (R, bool) {
	var none R
	if !t.hooked(d.kind) || d.kind != FunctionCall && d.class == (codex.Class{}) {
		return none, false
	}
	hooked := len(*buf)
	defer func() { *buf = (*buf)[:hooked] }()
	*buf = t.appendCalled(*buf, d.kind, d.class, a.hooks.lowered(d.name))
	if len(*buf) == hooked {
		return none, false
	}
	c := a.hookCall(Call{Kind: d.kind, Callee: d.callee(), Receiver: d.receiver}, prior, d.at)
	defer a.dropCall(c)
	for _, e := range (*buf)[hooked:] {
		if r, ok := ask(e, c); ok {
			return r, true
		}
	}
	return none, false
}

func (a *Analyzer) reference(v ast.Variable, name string, s *scope) valued {
	i := s.find(name)
	if i >= 0 && !s.vars.at(i).maybe {
		return a.evaluate(v.Expr(), s)
	}
	undefined := i < 0
	if undefined {
		s.set(name, certain(a.arena.Mixed(types.MixedAny)))
		i = s.find(name)
	}
	s.vars.edit(i).maybe = false
	t := s.vars.at(i).valued
	if a.rec != nil {
		a.rec.expr(v.Expr(), t)
	}
	if undefined {
		return valued{}
	}
	return t
}

func (a *Analyzer) dropArguments(args []argument) {
	if a.observesClosures() {
		for _, arg := range args {
			if !arg.sent {
				a.releaseClosures(arg.typ)
			}
		}
	}
	a.argBuf = a.argBuf[:len(a.argBuf)-len(args)]
}

func (a *Analyzer) args(list ast.ArgList, s *scope) { a.argsOf(declared{}, list, s) }

func (a *Analyzer) argsOf(d declared, list ast.ArgList, s *scope) {
	if !list.IsNil() {
		a.dropArguments(a.arguments(list, s, d))
	}
}

func (a *Analyzer) invoke(c callee, args []argument, at ast.Span) (types.Type, []bound) {
	mark, inUnion := len(a.pairs), a.takeUnionCall()
	defer func() { a.pairs = a.pairs[:mark] }()
	matched := a.pair(c, args)
	if inUnion {
		a.provenCall(c, args, matched, at)
		a.joinCallee(c, args, at)
	} else {
		a.checkPassed(c, args, matched, at)
	}
	reserved := len(a.bindBuf)
	defer func() { a.bindBuf = a.bindBuf[:reserved] }()
	binds := a.reserveBinds()
	var pins []bound
	for i := range matched {
		m := &matched[i]
		if callable, ok := a.namedGeneric(m.param.typ, m.arg.typ); ok {
			m.arg.typ, m.named = callable, m.arg.typ
		}
		if !genericCallable(m.arg.typ) {
			pins = a.inferArgument(m.param.typ, m.arg.inferred(), &binds, pins)
		}
	}
	for i := range matched {
		if m := &matched[i]; genericCallable(m.arg.typ) {
			m.arg.typ = a.calledAs(m.arg.typ, a.bindArgument(m.param.typ, binds, c))
			pins = a.inferArgument(m.param.typ, m.arg.typ, &binds, pins)
		}
	}
	a.inferDefaults(c, func(name string) bool {
		return slices.ContainsFunc(matched, func(m pairing) bool { return m.param.name == name && !a.leavesDefault(m) })
	}, &binds)
	a.pin(binds, pins)
	a.inferCondition(c, matched, &binds)
	a.widenContravariant(binds, c.returns)
	binds = slices.DeleteFunc(binds, func(b bound) bool {
		return b.failed() || !c.owns(b.template) || a.receiverBinds(c, b.template)
	})
	if a.observesClosures() {
		for _, m := range matched {
			if !m.arg.unpack && a.holdsClosure(m.arg.typ) {
				if !a.infersUndeclared() || !a.invokesArgument(c, m) {
					a.sendClosures(a.expand(a.bind(m.param.typ, binds, c)), m.arg.typ)
				}
				args[m.position-1].sent = true
			}
		}
	}
	var returns types.Type
	if !c.returns.IsNil() {
		returns = a.conditionals(c.returns, c, matched, binds)
		if a.enabled.has(UnresolvableTemplate) && !spreads(args) && !a.builtin(c) {
			a.unresolvedTemplates(c, returns, matched, binds, at)
		}
		a.resolvableReturn(c, returns, binds, at)
	}
	a.literalSearched(c, matched)
	a.swappedArguments(c, matched, at)
	a.checkFilter(c, matched)
	a.insecureCall(c, matched, at)
	if a.followsImplicitCalls() {
		for _, m := range matched {
			a.textRuns(m.param.typ, m.arg.typ, m.arg.span)
		}
	}
	if a.reports(argumentCodes) {
		for _, m := range matched {
			if m.param.flags&symbols.ByRef != 0 && !m.param.out.IsNil() {
				continue
			}
			if a.infersAsPsalm() && isUnknown(m.arg.typ) && a.invokesArgument(c, m) {
				a.report(described(PossiblyInvalidFunctionCall, at, m.arg.typ))
				continue
			}
			want := m.param.typ
			if a.anyOf(want, isConditional) {
				want = a.conditionals(want, c, matched, binds)
			}
			want = a.bindArgument(want, binds, c)
			issue := Issue{Span: m.arg.span, subject: c.subject, name: m.param.name, position: m.position, types: [2]types.Type{want, m.arg.typ}}
			if a.unresolvable(m.param.typ, want, matched) {
				issue.Code = UnresolvableArgument
				a.report(issue)
				continue
			}
			issue.types[0] = want
			if inUnion {
				a.union.arguments = append(a.union.arguments, unionArgument{Issue: issue, coercedTo: a.coercedTo(c, m, want, binds)})
				continue
			}
			code, rejected := a.argumentCode(want, m.arg.typ)
			if rejected && m.arg.entries > 0 {
				_, rejected = a.argumentCode(want, a.holding(m.arg.typ, m.arg.entries))
			}
			a.coercedToString(want, m.arg.typ, m.arg.span)
			if rejected {
				code, rejected = a.argumentCode(want, a.untypedAs(want, m.arg))
			}
			if !rejected {
				a.referencingCallback(c, issue)
				a.provenCallable(c, issue)
				if stated := a.statedOpaquely(c, m.param.name, want); !stated.IsNil() {
					issue.types[0] = stated
					a.shortCallbacks(issue)
				}
				a.overfedCallback(c, issue)
				if expected := a.coercedTo(c, m, a.statedCallback(c, m.param.name, want, m.arg.typ), binds); !expected.IsNil() {
					a.coercedArgument(issue, expected)
				}
				continue
			}
			if code == InvalidArgument && a.undecided(c, m.param.typ, binds) && !a.check.Disjoint(want, m.arg.typ) {
				code = PossiblyInvalidArgument
			}
			issue.Code = code
			if !m.named.IsNil() {
				issue.types[1] = m.named
			}
			a.report(issue)
		}
	}
	for _, m := range matched {
		if m.param.flags&symbols.ByRef == 0 || m.arg.unpack {
			continue
		}
		out, ok := a.writtenBack(m, c, matched, binds)
		switch {
		case !ok:
		case m.arg.variable == token.TextNone:
			a.willOverwrite(m.arg.value, out)
		default:
			a.outs = append(a.outs, written{variable: m.arg.variable, at: m.arg.span, valued: out})
		}
	}
	a.observeCall(c, matched, at)
	if told := a.returnedGiven(c.loose, c, args, matched); !told.IsNil() {
		c.returns, returns = told, told
	}
	binds = slices.DeleteFunc(binds, bound.absorbed)
	if returns.IsNil() {
		return types.Type{}, a.keepBinds(binds)
	}
	binds = a.bindPassed(c, args, matched, binds)
	returns = a.strictAsPassed(returns, binds)
	returns = a.boundMembers(returns, binds, c)
	binds = a.markReturn(c, returns, binds, at)
	result := a.nullForVoid(a.unwrapped(a.expand(a.substitute(returns, binds, c, returned))))
	if a.builtin(c) {
		result = a.leftOpen(a.declaredResult(c, a.pastEnd(c, result)), args)
	}
	return result, a.keepBinds(binds)
}

func (a *Analyzer) invokesArgument(c callee, m pairing) bool {
	return m.position == firstArg+1 && a.builtin(c) && (c.member.Name() == functionCallUserFunc || c.member.Name() == functionCallUserFuncArray)
}

func (a *Analyzer) keepBinds(binds []bound) []bound {
	from := len(a.keptBinds)
	a.keptBinds = append(a.keptBinds, binds...)
	return a.keptBinds[from:len(a.keptBinds):len(a.keptBinds)]
}

func (a *Analyzer) dropBinds(mark int) { a.keptBinds = a.keptBinds[:mark] }

func (a *Analyzer) untypedAs(want types.Type, arg argument) types.Type {
	expected, ok := signatureOf(want)
	params := lambdaParams(arg.value)
	if !ok || params.Len() == 0 {
		return arg.typ
	}
	doc, _ := a.tree.DocBefore(arg.value.Span().Start)
	documented := a.readLambdaDoc(doc)
	at := -1
	return a.withParams(arg.typ, func(t types.Type) types.Type {
		at++
		if at >= min(params.Len(), expected.Len()) || !params.At(at).Type().IsNil() ||
			!a.lambdaParam(documented, ast.VariableName(a.src.Text, params.At(at).Var())).IsNil() {
			return t
		}
		return expected.At(at).ParamType()
	})
}

func (a *Analyzer) writtenBack(m pairing, c callee, matched []pairing, binds []bound) (valued, bool) {
	if m.arg.left != nil {
		return *m.arg.left, true
	}
	out := m.param.written
	if out.IsNil() {
		out = a.uncalledAs(a.arena.Unbounded(m.arg.typ), func(types.Type) types.Type { return a.arena.MixedArray(types.MaybeEmpty) })
		if !out.IsNil() {
			out = a.builtinWrites(c.subject, out, m.param.typ)
		}
	}
	if out.IsNil() || m.param.written.IsNil() && types.Equal(out, m.arg.typ) {
		return valued{}, false
	}
	if a.anyOf(out, isConditional) {
		out = a.conditionals(out, c, matched, binds)
	}
	return a.outWritten(m.param, a.expand(a.bind(out, binds, c)), c), true
}

func (a *Analyzer) reserveBinds() []bound {
	mark := len(a.bindBuf)
	a.bindBuf = slices.Grow(a.bindBuf, bindCapacity)[:mark+bindCapacity]
	return a.bindBuf[mark : mark : mark+bindCapacity]
}

func rawBound(binds []bound, template types.Type) types.Type {
	if i := indexBound(binds, template); i >= 0 {
		return binds[i].raw
	}
	return types.Type{}
}

func indexBound(binds []bound, template types.Type) int {
	for i := range binds {
		if sameTemplate(binds[i].template, template) {
			return i
		}
	}
	return -1
}

func (a *Analyzer) conditionals(t types.Type, c callee, matched []pairing, binds []bound) types.Type {
	return a.conditionalsOf(t, conditionSubjects{c: c, matched: matched, binds: binds})
}

type conditionSubjects struct {
	c        callee
	matched  []pairing
	binds    []bound
	narrowed int
	nested   bool
}

type narrowedSubject struct {
	subject types.Type
	typ     types.Type
	outer   int
}

func (a *Analyzer) narrowSubject(s conditionSubjects, subject, t types.Type) conditionSubjects {
	a.narrowedSubjects = append(a.narrowedSubjects, narrowedSubject{subject: subject, typ: t, outer: s.narrowed})
	s.narrowed = len(a.narrowedSubjects)
	return s
}

func (a *Analyzer) narrowedType(s conditionSubjects, subject types.Type) types.Type {
	for at := s.narrowed; at > 0; at = a.narrowedSubjects[at-1].outer {
		n := a.narrowedSubjects[at-1]
		if n.subject.Kind() == subject.Kind() && sameTemplate(n.subject, subject) {
			return n.typ
		}
	}
	return types.Type{}
}

func (a *Analyzer) conditionalsOf(t types.Type, s conditionSubjects) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindTemplate:
			narrowed := a.narrowedType(s, atom)
			if !narrowed.IsNil() && (s.nested || !hasAtom(t, atom)) {
				narrowed = a.inferredArgument(atom, narrowed)
			}
			return narrowed, !narrowed.IsNil()
		case types.KindConditional:
			s := s
			s.nested = s.nested || !hasAtom(t, atom)
			return a.conditional(atom, s), true
		}
		return types.Type{}, false
	})
}

func hasAtom(t, atom types.Type) bool {
	for i := range t.NumAtoms() {
		if t.Atom(i) == atom {
			return true
		}
	}
	return false
}

func (a *Analyzer) conditional(t types.Type, s conditionSubjects) types.Type {
	target := a.expand(a.bind(t.Target(), s.binds, s.c))
	subject := a.testedSubject(t, s)
	tested, open := subject, isTemplate(subject)
	if open {
		tested = a.expand(a.orMixed(subject.Bound()))
	}
	inThen, inElse := s, s
	mark := len(a.narrowedSubjects)
	defer func() { a.narrowedSubjects = a.narrowedSubjects[:mark] }()
	if !subject.IsNil() {
		holds, fails := a.narrowSubject(s, t.Subject(), a.check.Intersect(a.arena, subject, target)), s
		if !isUnknown(tested) {
			fails = a.narrowSubject(s, t.Subject(), a.check.Subtract(a.arena, subject, target, &a.cases))
		}
		inThen, inElse = holds, fails
		if t.Negated() {
			inThen, inElse = fails, holds
		}
	}
	then, otherwise := a.conditionalsOf(t.Then(), inThen), a.conditionalsOf(t.Else(), inElse)
	if t.Negated() {
		then, otherwise = otherwise, then
	}
	if isUnknown(then) != isUnknown(otherwise) {
		then, otherwise = a.substitute(then, s.binds, s.c, returned), a.substitute(otherwise, s.binds, s.c, returned)
	}
	switch {
	case isUnknown(tested):
		return a.arena.Union(then, otherwise)
	case a.check.Contains(target, tested):
		return then
	case a.check.Disjoint(target, tested):
		return otherwise
	case open:
		return a.arena.Union(then, otherwise)
	}
	return a.arena.Widen(then, otherwise)
}

func (a *Analyzer) testedSubject(conditional types.Type, s conditionSubjects) types.Type {
	subject := conditional.Subject()
	if narrowed := a.narrowedType(s, subject); !narrowed.IsNil() {
		return narrowed
	}
	switch subject.Kind() {
	case types.KindParamRef:
		return a.testedArgument(conditional, subject.Name(), s)
	case types.KindTemplate:
		given := rawBound(s.binds, subject)
		if given.IsNil() {
			given, _ = a.classArg(s.c, subject)
		}
		switch {
		case !given.IsNil() && !isUnknown(given):
			return given
		case given.IsNil() && s.c.owns(subject) && !s.c.defaultOf(subject).IsNil():
			return a.arena.Import(s.c.defaultOf(subject))
		case !subject.Bound().IsNil():
			return a.expand(subject.Bound())
		case !given.IsNil():
			return given
		}
	}
	return a.arena.Mixed(types.MixedAny)
}

type pairing struct {
	param    parameter
	arg      argument
	position int
	// named is what was passed for a callable with templates of its own that it names.
	named types.Type
}

func (a *Analyzer) pair(c callee, args []argument) []pairing {
	mark := len(a.pairs)
	for i, arg := range args {
		if arg.unpack {
			a.pairUnpacked(c, arg, i)
			continue
		}
		if p, ok := a.paired(c, i, arg.name); ok {
			a.pairs = append(a.pairs, pairing{param: p, arg: arg, position: i + 1})
		}
	}
	return a.pairs[mark:]
}

func (a *Analyzer) checkPassed(c callee, args []argument, matched []pairing, at ast.Span) {
	for _, arg := range args {
		if arg.unpack {
			a.checkUnpacking(arg, c.subject)
			a.stringKeysUnpacked(arg.typ, arg.span, unpackArguments, token.PHP80)
			a.positionalUnpacking(c, arg)
		}
	}
	if a.builtin(c) && unpacksArgs[builtinMethod{c.subject.class, c.subject.name}] && a.reports(codes(InvalidArgumentUnpacking)) {
		for _, m := range matched {
			if m.param.name == paramArgs && !m.arg.unpack {
				a.checkOrder(m.arg, c.subject)
			}
		}
	}
	switch {
	case callsByName(c, matched, args):
		a.namedArguments(c, args, matched, at)
	default:
		if given, counted := countedArguments(args); counted {
			a.checkArity(arityOf(c, given, at))
		} else {
			a.spreadArity(c, args, at)
		}
	}
}

func countedArguments(args []argument) (int, bool) {
	given := 0
	for _, arg := range args {
		if !arg.unpack {
			given++
			continue
		}
		items, ok := sealedLength(arg.typ)
		if !ok {
			return 0, false
		}
		given += items
	}
	return given, true
}

func (a *Analyzer) spreadArity(c callee, args []argument, at ast.Span) {
	if !a.reports(codes(UnprovenCall)) {
		return
	}
	fewest, most := passedLengths(args)
	for _, arg := range args {
		if name, _, called := a.calledFunction(arg.value); arg.unpack && called && name == token.TextFuncGetArgs && !a.inClosure() {
			fewest += int64(requiredParams(a.fn.member))
		}
	}
	n := arityOf(c, len(args), at)
	if fewest < int64(n.required) || most > int64(n.allowed) && c.member != (codex.Member{}) && a.cb.Builtin(c.member.File()) {
		a.unprovenCall(c.subject, at)
	}
}

func passedLengths(args []argument) (fewest, most int64) {
	for _, arg := range args {
		if !arg.unpack {
			fewest, most = fewest+1, most+1
			continue
		}
		least, all := spreadLengths(arg.typ)
		fewest, most = fewest+least, most+all
	}
	return fewest, most
}

func spreadLengths(t types.Type) (fewest, most int64) {
	fewest = maxArrayItems
	for atom := range t.Atoms() {
		least, all := int64(0), int64(maxArrayItems)
		if isArray(atom) {
			count := itemCount(atom)
			least = max(count.Min, 0)
			if count.HasMax {
				all = count.Max
			}
		}
		fewest, most = min(fewest, least), max(most, all)
	}
	return fewest, most
}

func sealedLength(t types.Type) (int, bool) {
	n := -1
	for atom := range t.Atoms() {
		if !types.IsSealedShape(atom) || n >= 0 && atom.Len() != n {
			return 0, false
		}
		for item := range atom.Elems() {
			if item.Optional() {
				return 0, false
			}
		}
		n = atom.Len()
	}
	return n, n >= 0
}

func (a *Analyzer) paired(c callee, i int, name string) (parameter, bool) {
	p, ok := c.paramFor(i, name)
	if ok || name == token.TextNone || len(c.params) == 0 {
		return p, ok
	}
	last := c.params[len(c.params)-1]
	return last, last.flags&symbols.Variadic != 0 && (c.member == (codex.Member{}) || !a.cb.Builtin(c.member.File()))
}

func (a *Analyzer) positionalUnpacking(c callee, arg argument) {
	if !takesPositions(c) || !a.reports(namedArgumentCodes) || a.builtin(c) && !a.infersAsPsalm() {
		return
	}
	if key, _ := a.keyValue(arg.typ); key.Kind() == types.KindMixed || a.anyOf(key, isString) || a.infersAsPsalm() && a.anyOf(key, isArrayKey) {
		a.report(Issue{Code: DisallowedNamedArgument, Span: arg.span, subject: c.subject, name: arg.typ.Describe()})
	}
}

func takesPositions(c callee) bool {
	return c.member != (codex.Member{}) && c.member.Flags()&symbols.Positional != 0
}

func (a *Analyzer) checkUnpacking(arg argument, callee subject) {
	if !arg.unpack || !a.reports(codes(InvalidArgumentUnpacking)) {
		return
	}
	if reason, bad := a.refusesUnpacking(arg.typ); bad {
		a.report(Issue{Code: InvalidArgumentUnpacking, Span: arg.span, subject: callee, name: reason, types: [2]types.Type{arg.typ}})
		return
	}
	a.checkOrder(arg, callee)
}

func (a *Analyzer) checkOrder(arg argument, callee subject) {
	if a.strict&StrictUnpacking != 0 && a.cb.Version() >= token.PHP80 && !arg.handedOn && a.anyOf(a.expand(arg.typ), a.mixesPositions) {
		a.report(Issue{Code: InvalidArgumentUnpacking, Span: arg.span, subject: callee, name: reasonOrder, types: [2]types.Type{arg.typ}})
	}
}

func (a *Analyzer) holdsArguments(e ast.Expr, s *scope) bool {
	v, ok := ast.As[ast.Variable](e)
	return ok && s.holdsBinding(ast.VariableName(a.src.Text, v), boundByVariadic)
}

func (a *Analyzer) pairUnpacked(c callee, arg argument, at int) {
	spread := arg
	spread.variable = token.TextNone
	shapes := a.allOf(arg.typ, func(atom types.Type) bool { return atom.Kind() == types.KindShape })
	if !shapes {
		a.pairEach(c, spread, at, a.spreadValue(arg.typ))
		return
	}
	n := -1
	for atom := range arg.typ.Atoms() {
		if n < 0 || atom.Len() < n {
			n = atom.Len()
		}
	}
	if n == 0 {
		if at == 0 && types.Truthiness(arg.typ) == types.AlwaysTruthy {
			a.pairSpread(c, spread, at, a.spreadValue(arg.typ))
		}
		return
	}
	for k := range n {
		mark := len(a.typeBuf)
		name, common, optional := token.TextNone, true, false
		spread.mayLack = false
		for atom := range arg.typ.Atoms() {
			item := atom.At(k)
			a.typeBuf = append(a.typeBuf, item.Value())
			optional, spread.mayLack = item.Optional(), spread.mayLack || item.Optional()
			key, isString := item.Key().StringValue()
			switch {
			case len(a.typeBuf) == mark+1:
				name, common = key, isString
			case !isString || key != name:
				common = false
			}
		}
		value := a.arena.Union(a.typeBuf[mark:]...)
		a.typeBuf = a.typeBuf[:mark]
		if !common {
			name = token.TextNone
		}
		if optional && name == token.TextNone {
			continue
		}
		spread.name = name
		a.pairSpread(c, spread, at+k, value)
	}
}

func (a *Analyzer) spreadValue(t types.Type) types.Type {
	_, value := a.keyValue(a.filter(t, a.iterable))
	return value
}

func (a *Analyzer) pairEach(c callee, spread argument, at int, value types.Type) {
	fewest, most := spreadLengths(spread.typ)
	reached := int64(1)
	if a.strict&StrictUnpacking != 0 || a.infersAsPsalm() && isUnknown(value) {
		reached = max(reached, min(int64(len(c.params)-at), most))
	}
	for i := range reached {
		spread.mayLack = i >= fewest
		a.pairSpread(c, spread, at+int(i), value)
	}
}

func (a *Analyzer) pairSpread(c callee, spread argument, at int, value types.Type) {
	if value.Kind() == types.KindNever {
		return
	}
	spread.typ = value
	if p, ok := a.paired(c, at, spread.name); ok {
		a.pairs = append(a.pairs, pairing{param: p, arg: spread, position: at + 1})
	}
}

func (c callee) paramFor(i int, name string) (parameter, bool) {
	j, ok := c.paramIndex(i, name)
	if !ok {
		return parameter{}, false
	}
	return c.params[j], true
}

func (c callee) paramIndex(i int, name string) (int, bool) {
	if name != token.TextNone {
		for j, p := range c.params {
			if p.name == name {
				return j, true
			}
		}
		return 0, false
	}
	if i < len(c.params) {
		return i, true
	}
	if n := len(c.params); n > 0 && c.params[n-1].flags&symbols.Variadic != 0 {
		return n - 1, true
	}
	return 0, false
}

func (a *Analyzer) lowerBound(template types.Type) types.Type {
	for t := range a.ownerTemplates(template.Owner()) {
		if t.Name() == template.Name() {
			return a.expand(a.arena.Import(t.Lower()))
		}
	}
	return types.Type{}
}

func (a *Analyzer) ownerTemplates(owner string) iter.Seq[codex.Template] {
	return func(yield func(codex.Template) bool) {
		if class, method, ok := strings.Cut(owner, token.TextDoubleColon); ok {
			if k, found := a.classNamed(class); found {
				if look, found := k.Method(method); found {
					yieldAll(look.Member().Templates(), yield)
				}
			}
			return
		}
		if k, found := a.classNamed(owner); found && !yieldAll(k.Decl().Templates(), yield) {
			return
		}
		if fn, found := a.functionSeen(owner); found {
			yieldAll(fn.Templates(), yield)
		}
	}
}

func yieldAll[T any](seq iter.Seq[T], yield func(T) bool) bool {
	for v := range seq {
		if !yield(v) {
			return false
		}
	}
	return true
}

func sameTemplate(x, y types.Type) bool { return x.Name() == y.Name() && x.Owner() == y.Owner() }

func (a *Analyzer) bindTo(binds *[]bound, template, value types.Type) {
	inner := (*binds)[len(*binds):]
	a.infer(template.Bound(), value, &inner)
	var outside types.Type
	switch {
	case !a.infersAsPsalm() || !a.outsideLimit(template.Bound(), value):
		value = a.fitting(template, a.arena.WithoutInstances(value), inner)
	case isUnknown(value):
		outside, value = a.arena.UnresolvedMixed(), a.resolvedBound(template.Bound(), inner)
	default:
		outside, value = value, a.resolvedBound(template.Bound(), inner)
	}
	a.mergeBounds(binds, inner)
	if value.IsNil() {
		return
	}
	if lower := a.lowerBound(template); !lower.IsNil() {
		value = a.arena.Union(value, lower)
	}
	b := bound{template: template, raw: value, weak: a.contravariant, outside: outside}
	if b.weak {
		b.upper = value
	}
	a.mergeBound(binds, b)
}

func (a *Analyzer) outsideLimit(limit, value types.Type) bool {
	return !isUnknown(limit) && (isUnknown(value) || isArrayKey(limit) && a.anyOf(value, unbounded))
}

func (a *Analyzer) fitting(template, value types.Type, inner []bound) types.Type {
	limit := a.expand(template.Bound())
	if isUnknown(limit) || value.Kind() == types.KindNever {
		return value
	}
	if value.UnprovenKey() {
		return types.Type{}
	}
	limit = a.expand(a.resolvedBound(limit, inner))
	fits := func(atom types.Type) bool {
		if isTemplate(atom) {
			atom = a.expand(atom.Bound())
		}
		return !isUnknown(atom) && a.check.Contains(limit, atom)
	}
	if a.allOf(value, fits) {
		return value
	}
	if limit.Kind() == types.KindArrayKey && a.anyOf(value, unboundTemplate) {
		return types.Type{}
	}
	if value = a.filter(value, fits); isUnknown(value) || value.Kind() == types.KindNever {
		return types.Type{}
	}
	return value
}

func (a *Analyzer) resolvedBound(limit types.Type, inner []bound) types.Type {
	if !types.HasTemplate(limit) {
		return limit
	}
	return a.arena.Map(limit, func(atom types.Type) (types.Type, bool) {
		if !isTemplate(atom) {
			return types.Type{}, false
		}
		if raw := rawBound(inner, atom); !raw.IsNil() {
			return raw, true
		}
		if own := atom.Bound(); !own.IsNil() && !types.HasTemplate(own) {
			return own, true
		}
		return a.arena.Mixed(types.MixedAny), true
	})
}

func (a *Analyzer) mergeBounds(binds *[]bound, from []bound) {
	for _, b := range from {
		a.mergeBound(binds, b)
	}
}

func (a *Analyzer) mergeBound(binds *[]bound, next bound) {
	i := indexBound(*binds, next.template)
	if i < 0 {
		if !next.absorbed() {
			next.value = a.inferredArgument(next.template, next.raw)
		}
		*binds = append(*binds, next)
		return
	}
	b := &(*binds)[i]
	if !b.outside.IsNil() || !next.outside.IsNil() {
		b.outside = a.arena.Union(b.given(), next.given())
	}
	upper := a.met(b.upper, next.upper)
	raw := b.raw
	switch {
	case next.absorbed():
	case b.absorbed() || b.weak && !next.weak:
		raw = next.raw
	case b.weak:
		raw = upper
	case !next.weak:
		raw = a.arena.Union(b.raw, next.raw)
	}
	if types.Equal(raw, b.raw) {
		b.upper, b.weak = upper, b.weak && next.weak
		return
	}
	*b = bound{template: b.template, value: a.inferredArgument(b.template, raw), raw: raw, upper: upper, weak: next.weak, outside: b.outside}
}

func (a *Analyzer) met(x, y types.Type) types.Type {
	switch {
	case x.IsNil():
		return y
	case y.IsNil():
		return x
	}
	if met := a.check.Intersect(a.arena, x, y); met.Kind() != types.KindNever {
		return met
	}
	return x
}

func (a *Analyzer) inferArgument(param, arg types.Type, binds *[]bound, pins []bound) []bound {
	inner := (*binds)[len(*binds):]
	a.infer(param, arg, &inner)
	for _, b := range inner {
		if !b.absorbed() && b.raw.Kind() != types.KindNever && a.occursOnly(param, b.template, types.Contravariant, types.Invariant) {
			pins = append(pins, b)
		}
	}
	a.mergeBounds(binds, inner)
	return pins
}

func (a *Analyzer) pin(binds, pins []bound) {
	for i, b := range binds {
		var pin types.Type
		agree := true
		for _, p := range pins {
			if !sameTemplate(p.template, b.template) {
				continue
			}
			agree = agree && (pin.IsNil() || types.Equal(pin, p.raw))
			pin = p.raw
		}
		if agree && !pin.IsNil() && !types.Equal(pin, b.raw) {
			binds[i] = bound{template: b.template, value: a.inferredArgument(b.template, pin), raw: pin}
		}
	}
}

func (a *Analyzer) widenContravariant(binds []bound, returns types.Type) {
	for i, b := range binds {
		if !b.weak && !b.upper.IsNil() && types.HasTemplateNamed(returns, b.template) && a.occursOnly(returns, b.template, types.Covariant, types.Contravariant) {
			binds[i].raw, binds[i].value = b.upper, a.inferredArgument(b.template, b.upper)
		}
	}
}

func (a *Analyzer) occursOnly(t, template types.Type, position, want types.Variance) bool {
	if !types.HasTemplateNamed(t, template) {
		return true
	}
	switch t.Kind() {
	case types.KindNamed:
		for i := range t.Len() {
			arg, variance := t.At(i), a.cb.Variance(t.Class(), i)
			if projected, inner, ok := arg.Projection(); ok {
				arg, variance = inner, projected
			}
			if !a.occursOnly(arg, template, compose(position, variance), want) {
				return false
			}
		}
		return true
	case types.KindUnion, types.KindIntersection:
		for i := range t.Len() {
			if !a.occursOnly(t.At(i), template, position, want) {
				return false
			}
		}
		return true
	case types.KindArray, types.KindList, types.KindIterable:
		return a.occursOnly(t.Key(), template, position, want) && a.occursOnly(t.Value(), template, position, want)
	case types.KindCallable:
		for p := range t.Elems() {
			if !a.occursOnly(p.ParamType(), template, compose(position, types.Contravariant), want) {
				return false
			}
		}
		return a.occursOnly(t.Return(), template, position, want)
	}
	return position == want
}

func (a *Analyzer) inferredArgument(template, raw types.Type) types.Type {
	if a.templates != nil || a.covariantTemplate(template) {
		return raw
	}
	return a.arena.GeneralizeInferred(template, raw)
}

func (a *Analyzer) covariantTemplate(t types.Type) bool {
	k, ok := a.classNamed(t.Owner())
	if !ok {
		return false
	}
	variance, _ := a.declaredVariance(k, t)
	return variance == types.Covariant
}

func (a *Analyzer) infer(param, arg types.Type, binds *[]bound) {
	if param.IsNil() || arg.IsNil() || !types.HasTemplate(param) {
		return
	}
	switch param.Kind() {
	case types.KindTemplate:
		a.bindTo(binds, param, arg)
	case types.KindUnion:
		a.inferUnion(param, arg, binds)
	case types.KindIntersection:
		if !a.infersAsPsalm() {
			a.inferParts(param, binds, func(part types.Type, inner *[]bound) { a.infer(part, arg, inner) })
		}
	default:
		for i := range arg.NumAtoms() {
			a.inferAtom(param, arg.Atom(i), binds)
		}
	}
}

func (a *Analyzer) inferAtom(param, atom types.Type, binds *[]bound) {
	if atom.Kind() == types.KindIntersection {
		a.inferIntersection(param, atom, binds)
		return
	}
	switch param.Kind() {
	case types.KindNamed:
		a.inferNamed(param, atom, binds)
	case types.KindArray, types.KindList:
		if isArray(atom) || atom.Kind() == types.KindRecursive {
			a.inferIterable(param, atom, binds)
		}
	case types.KindIterable:
		if a.iterable(atom) {
			a.inferIterable(param, atom, binds)
		}
	case types.KindShape:
		a.inferShape(param, atom, binds)
	case types.KindObjectShape:
		if atom.Kind() == types.KindObjectShape {
			a.inferItems(param, atom, binds)
		}
	case types.KindClassString:
		a.inferClassString(param, atom, binds)
	case types.KindCallable:
		a.inferCallable(param, atom, binds)
	}
}

func (a *Analyzer) inferIntersection(param, atom types.Type, binds *[]bound) {
	callable := callableIntersection(atom)
	a.inferParts(atom, binds, func(part types.Type, inner *[]bound) {
		if callable && (part.Kind() == types.KindArray || part.Kind() == types.KindList) {
			part = a.arena.CallableArray()
		}
		a.infer(param, part, inner)
	})
}

// inferParts binds a template to what every part of an intersection infers for it at once.
func (a *Analyzer) inferParts(intersection types.Type, binds *[]bound, infer func(part types.Type, inner *[]bound)) {
	met := (*binds)[len(*binds):]
	for part := range intersection.Elems() {
		inner := met[len(met):]
		infer(part, &inner)
		for _, b := range inner {
			i := indexBound(met, b.template)
			if i < 0 {
				met = append(met, b)
				continue
			}
			met[i].raw = a.check.Intersect(a.arena, met[i].raw, b.raw)
		}
	}
	a.mergeBounds(binds, met)
}

func (a *Analyzer) inferNamed(param, atom types.Type, binds *[]bound) {
	if isTemplate(atom) {
		a.infer(param, a.expand(atom.Bound()), binds)
		return
	}
	if atom.Kind() != types.KindNamed {
		return
	}
	lifted, ok := a.cb.Lift(a.arena, atom, param.Class())
	if !ok {
		return
	}
	outer := a.contravariant
	for i := range min(param.Len(), lifted.Len()) {
		want, variance := param.At(i), a.cb.Variance(param.Class(), i)
		if projected, inner, ok := want.Projection(); ok {
			want, variance = inner, projected
		}
		a.contravariant = outer != (variance == types.Contravariant)
		given := lifted.At(i)
		if _, inner, ok := given.Projection(); ok {
			given = a.orMixed(inner)
		}
		a.infer(want, given, binds)
	}
	a.contravariant = outer
	for i := lifted.Len(); i < param.Len(); i++ {
		a.infer(param.At(i), a.arena.Mixed(types.MixedAny), binds)
	}
}

func (a *Analyzer) inferIterable(param, atom types.Type, binds *[]bound) {
	key, value := a.keyValue(atom)
	if param.Kind() != types.KindList {
		a.infer(param.Key(), key, binds)
	}
	a.infer(param.Value(), value, binds)
}

func (a *Analyzer) inferShape(param, atom types.Type, binds *[]bound) {
	if atom.Kind() != types.KindShape {
		return
	}
	a.inferItems(param, atom, binds)
	if !param.Unsealed() {
		return
	}
	for item := range atom.Elems() {
		if itemOf(param, item.Key()).IsNil() && a.check.Contains(param.Key(), item.Key()) {
			a.infer(param.Key(), item.Key(), binds)
			a.infer(param.Value(), item.Value(), binds)
		}
	}
	if atom.Unsealed() {
		a.infer(param.Key(), a.arena.KnownKey(atom.Key()), binds)
		a.infer(param.Value(), a.orMixed(atom.Value()), binds)
	}
}

func (a *Analyzer) inferItems(param, atom types.Type, binds *[]bound) {
	for want := range param.Elems() {
		if given := itemOf(atom, want.Key()); !given.IsNil() {
			a.infer(want.Value(), given.Value(), binds)
		}
	}
}

func itemOf(shape, key types.Type) types.Type {
	for item := range shape.Elems() {
		if types.Equal(item.Key(), key) {
			return item
		}
	}
	return types.Type{}
}

func (a *Analyzer) inferClassString(param, atom types.Type, binds *[]bound) {
	switch atom.Kind() {
	case types.KindClassStringLit:
		a.infer(param.Of(), a.arena.Named(atom.Class(), types.Exact), binds)
	case types.KindStringLit:
		name := atom.Literal()
		if k, ok := a.classNamed(name); ok {
			name = k.Name()
		}
		a.infer(param.Of(), a.arena.Named(name, types.Exact), binds)
	case types.KindClassString:
		of := atom.Of()
		if of.IsNil() {
			of = a.namedByString(param)
		}
		a.infer(param.Of(), of, binds)
	case types.KindString:
		if a.infersAsPsalm() {
			a.infer(param.Of(), a.namedByString(param), binds)
		}
	}
}

func (a *Analyzer) namedByString(param types.Type) types.Type {
	of := param.Of()
	if isTemplate(of) {
		of = a.expand(of.Bound())
	}
	return a.check.Intersect(a.arena, a.arena.Object(), of)
}

func (a *Analyzer) inferDefaults(c callee, passed func(name string) bool, binds *[]bound) {
	for _, p := range c.params {
		if !p.def.IsNil() && !passed(p.name) {
			a.infer(p.typ, a.expand(p.def), binds)
		}
	}
}

func (a *Analyzer) inferCondition(c callee, matched []pairing, binds *[]bound) {
	if c.returns.Kind() != types.KindConditional || c.returns.Negated() || c.returns.Subject().Kind() != types.KindParamRef {
		return
	}
	inner := (*binds)[len(*binds):]
	a.infer(c.returns.Target(), a.argumentOf(c.returns.Subject().Name(), c, matched), &inner)
	for _, b := range inner {
		if rawBound(*binds, b.template).IsNil() {
			a.mergeBound(binds, b)
		}
	}
}

func (a *Analyzer) unresolvable(param, want types.Type, matched []pairing) bool {
	if a.fn.lambda != noLambda || !types.HasTemplate(param) || !mentions(want, types.KindNever) || mentions(param, types.KindNever) {
		return false
	}
	return mentions(param, types.KindIntersection) || slices.ContainsFunc(matched, func(m pairing) bool {
		return m.arg.typ.Kind() == types.KindNever && m.arg.value.Kind() == ast.KindVariable && sharesTemplate(param, m.param.typ)
	})
}

func mentions(t types.Type, kind types.Kind) bool {
	found := false
	t.Walk(func(atom types.Type) bool {
		found = found || atom.Kind() == kind
		return !found && !isTemplate(atom)
	})
	return found
}

func (a *Analyzer) undecided(c callee, param types.Type, binds []bound) bool {
	return isTemplate(param) && strings.EqualFold(c.subject.name, token.TextConstructor) && rawBound(binds, param).IsNil() && !a.receiverBinds(c, param)
}

func (a *Analyzer) builtin(c callee) bool {
	return c.member != (codex.Member{}) && a.cb.Builtin(c.member.File())
}

func (a *Analyzer) argumentOf(name string, c callee, matched []pairing) types.Type {
	var given types.Type
	lacking := true
	for _, m := range matched {
		if m.param.name == name {
			given, lacking = a.arena.Union(given, m.arg.typ), lacking && a.leavesDefault(m)
		}
	}
	if !given.IsNil() && !lacking {
		return given
	}
	for _, p := range c.params {
		if p.name == name && !p.def.IsNil() {
			return a.arena.Union(given, a.expand(p.def))
		}
	}
	return given
}

// leavesDefault tells whether a parameter may keep its default.
func (a *Analyzer) leavesDefault(m pairing) bool {
	return m.arg.mayLack && a.strict&StrictUnpacking != 0
}

func (a *Analyzer) inferUnion(param, arg types.Type, binds *[]bound) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	inner := (*binds)[len(*binds):]
	defer func() { a.mergeBounds(binds, inner) }()
	for i := range arg.NumAtoms() {
		a.inferAbsorbed(param, arg.Atom(i), &inner)
	}
	rest := len(a.typeBuf)
	if rest == mark {
		a.absorbNaked(param, &inner)
		return
	}
	for i := mark; i < rest; i++ {
		if !a.inferMembers(param, a.typeBuf[i], &inner) {
			a.typeBuf = append(a.typeBuf, a.typeBuf[i])
		}
	}
	if len(a.typeBuf) == rest {
		return
	}
	given := a.arena.Union(a.typeBuf[rest:]...)
	for i := range param.NumAtoms() {
		member := param.Atom(i)
		if _, naked := nakedTemplate(member); naked {
			a.infer(member, given, &inner)
		}
	}
}

func (a *Analyzer) inferAbsorbed(param, atom types.Type, binds *[]bound) {
	if member := a.absorber(param, atom); !member.IsNil() {
		a.infer(member, atom, binds)
		return
	}
	if atom.Kind() != types.KindIterable {
		a.typeBuf = append(a.typeBuf, atom)
		return
	}
	for _, part := range a.check.IterableParts(a.arena, atom) {
		a.inferAbsorbed(param, part, binds)
	}
}

func (a *Analyzer) absorbNaked(param types.Type, binds *[]bound) {
	for i := range param.NumAtoms() {
		if template, ok := nakedTemplate(param.Atom(i)); ok {
			a.mergeBound(binds, bound{template: template})
		}
	}
}

func (a *Analyzer) inferMembers(param, atom types.Type, binds *[]bound) bool {
	inner := (*binds)[len(*binds):]
	for i := range param.NumAtoms() {
		member := param.Atom(i)
		if _, naked := nakedTemplate(member); !naked {
			a.infer(member, atom, &inner)
		}
	}
	a.mergeBounds(binds, inner)
	return len(inner) > 0
}

func (a *Analyzer) absorber(param, atom types.Type) types.Type {
	if atom.Kind() == types.KindNever {
		return types.Type{}
	}
	for i := range param.NumAtoms() {
		if member := param.Atom(i); a.check.Contains(member, atom) {
			return member
		}
	}
	return types.Type{}
}

func nakedTemplate(member types.Type) (types.Type, bool) {
	if member.Kind() == types.KindClassString {
		member = member.Of()
	}
	return member, isTemplate(member)
}

func infersFrom(param, atom types.Type) bool {
	return param.Kind() != types.KindCallable || param.Form() != types.Closure || atom.Form() == types.Closure
}

func (a *Analyzer) inferCallable(param, atom types.Type, binds *[]bound) {
	if named, ok := a.namedCallable(atom); ok {
		atom = named
	}
	if !param.HasSignature() || !infersFrom(param, atom) {
		return
	}
	switch {
	case opaqueCallable(atom) || plainClosure(atom):
		a.infer(param.Return(), a.arena.Mixed(types.MixedAny), binds)
		return
	case atom.Kind() != types.KindCallable:
		return
	}
	outer := a.contravariant
	a.contravariant = !outer
	for i := range min(param.Len(), atom.Len()) {
		a.infer(param.At(i).ParamType(), atom.At(i).ParamType(), binds)
	}
	a.contravariant = outer
	a.infer(param.Return(), atom.Return(), binds)
}

func (a *Analyzer) bind(t types.Type, binds []bound, c callee) types.Type {
	return a.substitute(t, binds, c, produced)
}

func (a *Analyzer) boundMembers(union types.Type, binds []bound, c callee) types.Type {
	if !a.infersAsPsalm() || !union.IsUnion() || !types.HasTemplate(union) {
		return union
	}
	members := a.filter(union, func(atom types.Type) bool {
		if atom.Kind() != types.KindTemplate || !c.owns(atom) || !isUnknown(atom.Bound()) || !c.defaultOf(atom).IsNil() {
			return true
		}
		if _, ok := a.classArg(c, atom); ok {
			return true
		}
		return slices.ContainsFunc(binds, func(b bound) bool { return sameTemplate(b.template, atom) && !b.absorbed() })
	})
	if members.Kind() == types.KindNever || members.NumAtoms() == union.NumAtoms() {
		return union
	}
	return members
}

func (a *Analyzer) bindArgument(t types.Type, binds []bound, c callee) types.Type {
	return a.substitute(t, binds, c, accepted)
}

type substitution struct {
	whole, nested func(bound) types.Type
	undetermined  func(*types.Arena) types.Type
}

var (
	accepted = substitution{whole: bound.inferred, nested: bound.inferred, undetermined: implicitMixed}
	produced = substitution{whole: bound.inferred, nested: bound.generalized, undetermined: implicitMixed}
	returned = substitution{whole: bound.inferred, nested: bound.generalized, undetermined: (*types.Arena).ExplicitMixed}
)

func (as substitution) inArguments() substitution {
	as.whole = as.nested
	return as
}

func implicitMixed(ar *types.Arena) types.Type { return ar.Mixed(types.MixedAny) }

func (b bound) inferred() types.Type { return b.raw }

func (b bound) generalized() types.Type { return b.value }

func (a *Analyzer) substitute(t types.Type, binds []bound, c callee, as substitution) types.Type {
	if t.IsNil() || !types.HasTemplate(t) && c.receiver.IsNil() {
		return a.arena.Import(t)
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindTemplate:
			for _, b := range binds {
				if sameTemplate(b.template, atom) && !b.absorbed() {
					if isStandIn(atom) {
						return a.check.Intersect(a.arena, b.raw, atom.Bound()), true
					}
					return as.whole(b), true
				}
			}
			if v, ok := a.classArg(c, atom); ok {
				return v, true
			}
			if !c.owns(atom) {
				return atom, true
			}
			if def := c.defaultOf(atom); !def.IsNil() {
				return a.arena.Import(def), true
			}
			if limit := atom.Bound(); !limit.IsNil() {
				return a.resolvedBound(limit, binds), true
			}
			return as.undetermined(a.arena), true
		case types.KindNamed:
			if atom.Late() != types.Exact && !c.receiver.IsNil() {
				return a.lateBound(atom, binds, c, as), true
			}
			if atom.Len() > 0 && !atom.OwnTemplates() && types.HasTemplate(atom) {
				return a.boundArguments(atom, atom.Class(), atom.Late(), binds, c, as), true
			}
		case types.KindClassConst:
			if atom.Late() != types.Exact && c.receiver.Kind() == types.KindNamed && c.receiver.Late() == types.Exact {
				return a.cb.LateConstant(a.arena, c.receiver.Class(), atom.Name())
			}
		case types.KindIntersection:
			if types.HasTemplate(atom) {
				return a.boundIntersection(atom, binds, c, as)
			}
		}
		return types.Type{}, false
	})
}

func (a *Analyzer) boundIntersection(atom types.Type, binds []bound, c callee, as substitution) (types.Type, bool) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for part := range atom.Elems() {
		if t := a.substitute(part, binds, c, as); !isUnknown(t) {
			a.typeBuf = append(a.typeBuf, t)
		}
	}
	parts := a.typeBuf[mark:]
	if len(parts) == 0 {
		return a.arena.Mixed(types.MixedAny), true
	}
	met := parts[0]
	for _, part := range parts[1:] {
		met = a.check.Intersect(a.arena, met, part)
	}
	return met, true
}

func (a *Analyzer) boundArguments(atom types.Type, class string, late types.Late, binds []bound, c callee, as substitution) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range atom.Len() {
		a.typeBuf = append(a.typeBuf, a.substitute(atom.At(i), binds, c, as.inArguments()))
	}
	return a.arena.Named(class, late, a.typeBuf[mark:]...)
}

func (a *Analyzer) receiverBinds(c callee, template types.Type) bool {
	_, ok := a.classArg(c, template)
	return ok
}

func (a *Analyzer) classArg(c callee, atom types.Type) (types.Type, bool) {
	if c.class == (codex.Class{}) {
		return types.Type{}, false
	}
	own := ownPart(c.receiver, c.class)
	raw := own.Len() == 0
	if own.Kind() == types.KindNamed && !strings.EqualFold(own.Class(), c.class.Name()) {
		if lifted, ok := a.cb.Lift(a.arena, own, c.class.Name()); ok {
			own = lifted
		}
	}
	arg, ok := c.class.Bind(a.arena, own, atom)
	if raw {
		arg = a.resolvedBound(arg, nil)
	}
	if limit := atom.Bound(); isUnknown(arg) && !isUnknown(limit) && a.infersAsPsalm() {
		return a.resolvedBound(limit, nil), ok
	}
	return arg, ok
}

func accessOf(k codex.Class, receiver types.Type, name string) MemberAccess {
	return MemberAccess{Class: k, Receiver: boundReceiver(receiver), Name: name}
}

func boundReceiver(receiver types.Type) types.Type {
	for receiver.Kind() == types.KindTemplate && !receiver.Bound().IsNil() {
		receiver = receiver.Bound()
	}
	return receiver
}

func templateReceiver(object, atom types.Type) types.Type {
	template := atom
	for held := range object.Atoms() {
		switch {
		case types.Equal(held, atom):
			return atom
		case held.Kind() == types.KindTemplate && template == atom && types.Equal(boundReceiver(held), atom):
			template = held
		}
	}
	return template
}

func ownPart(receiver types.Type, k codex.Class) types.Type {
	receiver = boundReceiver(receiver)
	if receiver.Kind() != types.KindIntersection {
		return receiver
	}
	for i := range receiver.Len() {
		if part := boundReceiver(receiver.At(i)); part.Kind() == types.KindNamed && strings.EqualFold(part.Class(), k.Name()) {
			return part
		}
	}
	return receiver
}

func (a *Analyzer) lateBound(atom types.Type, binds []bound, c callee, as substitution) types.Type {
	late := c.receiver.Late()
	if atom.Len() == 0 && atom.Late() == types.Static && late == types.This {
		return a.staticOfThis(c.receiver)
	}
	if atom.Len() == 0 || c.receiver.Kind() != types.KindNamed {
		return c.receiver
	}
	if k, ok := a.classNamed(c.receiver.Class()); !ok || k.Decl().NumTemplates() != atom.Len() {
		return c.receiver
	}
	if late != types.Exact {
		late = atom.Late()
	}
	return a.boundArguments(atom, c.receiver.Class(), late, binds, c, as)
}

func (a *Analyzer) staticOfThis(this types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = slices.AppendSeq(a.typeBuf, this.Elems())
	if k, ok := a.classNamed(this.Class()); ok && a.finalClass(k) {
		return a.arena.Named(this.Class(), types.Exact, a.typeBuf[mark:]...)
	}
	if this.Len() == 0 {
		return a.arena.Named(this.Class(), types.Static)
	}
	return a.arena.StaticOwnTemplates(this.Class(), a.typeBuf[mark:]...)
}

type signatureKey struct {
	class, name string
}

type paramsKey struct {
	signatureKey
	origin codex.Origin
}

func (a *Analyzer) boundNative(native types.Type, binds []bound, c callee) types.Type {
	if native.IsNil() {
		return native
	}
	return a.expand(a.bind(a.arena.Import(native), binds, c))
}

func (a *Analyzer) memberParamType(look codex.Lookup, i int) types.Type {
	if a.infersAsPsalm() {
		return look.ParamTypeOfContract(a.arena, i)
	}
	return look.ParamType(a.arena, i)
}

func (a *Analyzer) lookupParams(k codex.Class, look codex.Lookup) []parameter {
	return a.cachedParams(signatureKey{k.Name(), look.Name()}, look.Member(), func(i int) (native, typ, out types.Type) {
		return look.InClass(a.arena, look.Member().Param(i).Native()), a.memberParamType(look, i), look.ParamOut(a.arena, i)
	})
}

func (a *Analyzer) memberParams(m codex.Member) []parameter {
	return a.cachedParams(signatureKey{name: m.Name()}, m, func(i int) (native, typ, out types.Type) {
		return a.arena.Import(m.Param(i).Native()), a.arena.Import(m.Param(i).Type()), a.arena.Import(m.Param(i).Out())
	})
}

func (a *Analyzer) cachedParams(of signatureKey, m codex.Member, typesOf func(int) (native, typ, out types.Type)) []parameter {
	key := paramsKey{of, m.Origin()}
	if params, ok := a.signatures[key]; ok {
		return params
	}
	mark := len(a.signed)
	for i := range m.NumParams() {
		p := m.Param(i)
		native, typ, out := typesOf(i)
		allowed := native
		if !p.DocType().IsNil() && !a.cb.Builtin(m.File()) {
			allowed = a.describedPart(native, typ)
		}
		next := parameter{
			name: p.Name(), typ: a.decided(allowed, typ, p.Default()), out: out, def: p.Default(),
			flags: p.Flags() | m.Flags()&symbols.Positional,
		}
		if !native.IsNil() {
			next.native = a.decided(native, types.Type{}, p.Default())
		}
		next.enforced = !native.IsNil() && types.Equal(next.typ, next.native)
		switch {
		case !next.out.IsNil():
			next.written = next.out
		case !a.cb.Builtin(m.File()):
			next.written = a.orMixed(next.typ)
		}
		a.signed = append(a.signed, next)
	}
	params := slices.Clip(a.signed[mark:])
	a.signatures[key] = params
	return params
}

func (a *Analyzer) call(c ast.Call, s *scope) types.Type {
	defer a.leaveCall(a.enterCall(ast.Expr{}, s))
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		handed := a.handed
		a.handed = handedOver
		now := a.calledNow
		a.calledNow = c.Callee().Span()
		captures := a.capturesOfCall(c, s)
		callable := a.expr(c.Callee(), s)
		a.closureRead(&captures, s)
		a.handed, a.calledNow = handed, now
		a.invocable(callable, c.Callee().Span(), s)
		if object := a.without(callable, types.KindNull); a.allOf(object, a.invokableObject) {
			return a.invokeObject(c, object, s)
		}
		if c.Args().RestPlaceholder() {
			a.unusedValueReference(c, callable)
			if closure, ok := a.closureOfCallable(callable); ok {
				return closure
			}
			return a.closureOf(callable)
		}
		called := a.valueDeclared(callable, c.Span())
		called.lambda = c.Callee()
		args := a.arguments(c.Args(), s, called)
		defer a.dropArguments(args)
		a.holdAgain(captures.behind, s)
		a.valuesHanded(called, args, s)
		a.referencesKept(called, args, s)
		a.observeCaptures(c.Callee(), s)
		a.invoked(callable, args)
		a.discardedCallable(c, callable)
		a.impureInvocation(c.Callee(), callable, c.Span())
		a.recursed(c.Callee(), args)
		if a.allOf(callable, func(atom types.Type) bool { return pureCallable(atom) || a.namesPureFunction(atom, args) }) {
			a.pureCallee = pureCall{id: c.Expr().ID()}
			a.invokedPure(c)
		}
		a.valueThrows(callable, c.Callee(), args, c.Span())
		a.deprecatedCallback(callable, c.Span())
		if a.allOf(callable, a.functionName) {
			defer a.leaveCallee(a.enterCallee(c.ID()))
			a.namedRan(callable, args, c.Span(), s)
			return a.calledByName(callable, args, c.Span())
		}
		lambda := a.lambdaCalled(c.Callee(), s)
		follows := a.standInCalled(c.Callee(), s)
		a.namedRan(callable, args, c.Span(), s)
		a.valueCalled(c.Callee(), callable, s)
		a.lambdaGiven(lambda, args, s)
		a.callableWritten(c.Callee(), callable, s)
		a.referencesLent(declared{}, args, s)
		result := a.givenByShared(lambda, a.callValue(callable, args, c.Span(), subject{value: callable}))
		a.literalsLeft(lambda, s)
		if isUnknown(result) && !follows.IsNil() {
			return follows
		}
		return result
	}
	fn, name, ok := a.function(fetch.Name())
	if !ok {
		if construct, ok := a.cb.Construct(name); ok {
			return a.constructCalled(construct, c, s)
		}
		a.args(c.Args(), s)
		if !guarded(s, names.Function, name) {
			a.report(named(NonExistentFunction, fetch.Span(), name))
		}
		a.noteUnknown(UseCall, doubt{why: UnknownFunction, method: name})
		a.unknownCallee(c.Span())
		return types.Type{}
	}
	a.nameCase(fn.Name(), name, fetch.Span())
	a.nameCase(fn.Name(), fetch.Name().Span().Text(a.src.Text), fetch.Span())
	d := declared{member: fn, name: fn.Name(), at: c.Span(), kind: FunctionCall, ok: true}
	a.used(usage{doc: fn.Doc(), file: fn.File(), owner: fn.Name(), kind: builtins.KindFunction, what: subject{name: fn.Name()}}, c.Span())
	a.scopeBoundClosure(fn, c)
	a.noteCall(c.Expr(), d)
	outer := a.silence(a.silencedArguments(fn.Name()))
	args := a.arguments(c.Args(), s, d)
	a.silent = outer
	a.calledThrows(c.Expr(), d, args)
	a.collectCall(c.Expr(), []declared{d}, args, s)
	defer a.dropArguments(args)
	if !c.Args().RestPlaceholder() {
		a.argumentsWritten(d, args, s)
	}
	a.defineCalled(fn, args, s)
	if !c.Args().RestPlaceholder() {
		a.impure(fn, codex.Class{}, args, c.Span())
	}
	a.pureCalled(c.Expr(), d, args)
	a.unusedResult(c.Expr(), d, args, s)
	a.handlerRegistered(fn, args, c.Span())
	params := a.comparatorParams(fn, a.memberParams(fn), c.Args(), args)
	if !c.Args().RestPlaceholder() {
		a.looseCall(fn, params, args, c.Span())
		if a.cb.Builtin(fn.File()) {
			a.builtinCall(c.Expr(), fn.Name(), params, args)
		}
	}
	defer a.leaveCallee(a.enterCallee(c.ID()))
	if c.Args().RestPlaceholder() {
		a.noteCallee(Callee{Name: fn.Name()})
		a.callableKeeping(d, c.Span())
		return a.callableFrom(types.CallableSpec{Form: types.Closure, Purity: documentedPurity(fn), NoDiscard: fn.Doc()&codex.NoDiscard != 0, Origin: types.CallableOrigin{Function: fn.Name()}}, params, a.expand(a.functionReturnType(fn)))
	}
	return a.recalled(c.Expr(), d, a.exactReturn(c.Expr(), d, a.withFailure(fn.Name(), a.invokeFunction(fn, a.retypedParams(d, params, args), args, c.Span()))), s)
}

func (a *Analyzer) invokableObject(t types.Type) bool {
	switch t.Kind() {
	case types.KindTemplate:
		return !t.Bound().IsNil() && a.allOf(t.Bound(), a.invokableObject)
	case types.KindNamed:
		return a.cb.Invokable(t.Class()) && !strings.EqualFold(t.Class(), token.TextClosure)
	}
	return false
}

func (a *Analyzer) invokeObject(c ast.Call, object types.Type, s *scope) types.Type {
	d := a.methodDeclared(MethodCall, object, token.TextInvoke, c.Span())
	args := a.arguments(c.Args(), s, d)
	defer a.dropArguments(args)
	a.calledThrows(c.Expr(), d, args)
	defer a.leaveCallee(a.enterCallee(c.ID()))
	if c.Args().RestPlaceholder() {
		return a.closureOfMethod(d)
	}
	a.eachDeclared(object, token.TextInvoke, a.writesOnObject)
	outer := a.silence(codes(InaccessibleMethod))
	defer func() { a.silent = outer }()
	if object.IsUnion() {
		a.quiet++
		defer func() { a.quiet-- }()
	}
	return a.onObjects(object, false, c.Span(), access{kind: methodAccess, name: token.TextInvoke, args: args, at: c.Span()}, s)
}

func (a *Analyzer) closureOfMethod(d declared) types.Type {
	if !d.ok || d.class == (codex.Class{}) {
		return a.firstClass()
	}
	c := callee{receiver: d.receiver, class: d.class, callable: a.firstClass()}
	m := d.look.Member()
	spec := types.CallableSpec{Form: types.Closure, Static: m.Flags()&symbols.Static != 0, Purity: documentedPurity(m), NoDiscard: m.Doc()&codex.NoDiscard != 0, Origin: types.CallableOrigin{Class: d.class.Name(), Function: d.look.Name()}}
	return a.callableFrom(spec, a.lookupParams(d.class, d.look), a.expand(a.bind(a.memberType(d.look), nil, c)))
}

func (a *Analyzer) invokeFunction(fn codex.Member, params []parameter, args []argument, at ast.Span) types.Type {
	call := a.functionCalled(fn, params, args, at)
	a.checkCall(call, codex.Class{}, args, at)
	a.deprecatedFunctionCall(fn, args, at)
	a.deprecatedCallbacks(fn, args)
	return call.Returns
}

func (a *Analyzer) functionCalled(fn codex.Member, params []parameter, args []argument, at ast.Span) Call {
	a.noteCallee(Callee{Name: fn.Name()})
	d := declared{member: fn, kind: FunctionCall, ok: true}
	returns, loose := a.returnedBy(d)
	c := callee{subject: subject{name: fn.Name()}, params: params, returns: returns, member: fn, extra: takesExtra(fn), loose: loose}
	defer a.dropBinds(len(a.keptBinds))
	t, binds := a.invoke(c, args, at)
	a.failingArguments(d, c, args, at)
	call := Call{Kind: FunctionCall, Callee: Callee{Name: fn.Name()}, Returns: t}
	call.Returns = a.functionReturn(call, args, at)
	a.parameterOutHooks(call, codex.Class{}, args, at)
	call.Returns = a.undeclaredReturn(c.returns, call.Returns)
	if a.comparesCertainVersions(c, args) {
		a.sourceDeclared(fn.Native(), call.Returns)
	} else {
		a.returnedNatively(c, args, t, binds)
	}
	return call
}

func (a *Analyzer) undeclaredReturn(declared, returned types.Type) types.Type {
	if declared.IsNil() {
		return a.orMixed(returned)
	}
	return returned
}

func (a *Analyzer) functionName(t types.Type) bool {
	if t.Kind() != types.KindStringLit || strings.Contains(t.Literal(), token.TextDoubleColon) {
		return false
	}
	_, ok := a.functionSeen(t.Literal())
	return ok
}

func (a *Analyzer) calledByName(names types.Type, args []argument, at ast.Span) types.Type {
	mark, outs := len(a.typeBuf), len(a.outs)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	joins := names.IsUnion() && a.infersAsPsalm()
	switch {
	case joins:
		defer a.closeUnionCall(a.openUnionCall())
	case names.IsUnion():
		a.quiet++
		defer func() { a.quiet-- }()
	}
	for name := range names.Atoms() {
		fn, _ := a.functionSeen(name.Literal())
		a.unionOpened = joins
		a.typeBuf = append(a.typeBuf, a.invokeFunction(fn, a.memberParams(fn), args, at))
	}
	a.outs = append(a.outs[:outs], a.mergedWrites(a.outs[outs:])...)
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) mergedWrites(writes []written) []written {
	var merged []written
	for _, w := range writes {
		i := slices.IndexFunc(merged, func(m written) bool { return m.variable == w.variable })
		if i < 0 {
			merged = append(merged, w)
			continue
		}
		merged[i].valued = merged[i].with(w.valued, a.unionOf)
	}
	return merged
}

func (a *Analyzer) functionReturn(c Call, args []argument, at ast.Span) types.Type {
	if a.hooks.returns.functions == nil {
		return c.Returns
	}
	exts := a.hooks.returns.functions[string(a.hooks.lowered(c.Callee.Name))]
	if len(exts) == 0 {
		return c.Returns
	}
	return a.dynamicReturn(exts, c, args, at)
}

func (a *Analyzer) valueDeclared(callable types.Type, at ast.Span) declared {
	for atom := range callable.Atoms() {
		if !a.functionName(atom) {
			continue
		}
		fn, _ := a.functionSeen(atom.Literal())
		return declared{member: fn, name: fn.Name(), at: at, kind: FunctionCall, ok: true}
	}
	return declared{callable: callable}
}

func (a *Analyzer) dynamicReturn(exts []ReturnTypeExtension, c Call, args []argument, at ast.Span) types.Type {
	c = a.hookCall(c, args, at)
	defer a.dropCall(c)
	for _, e := range exts {
		if t, ok := e.ReturnType(c); ok {
			return a.workedOut(a.provenResult(t))
		}
	}
	return c.Returns
}

func (a *Analyzer) function(name ast.Name) (codex.Member, string, bool) {
	return a.functionIn(a.src, name)
}

func (a *Analyzer) functionSeen(name string) (codex.Member, bool) {
	return a.cb.FunctionFrom(a.src.Path, name)
}

func (a *Analyzer) functionIn(src codex.Source, name ast.Name) (codex.Member, string, bool) {
	text := name.Span().Text(src.Text)
	r, ok := src.Names.Lookup(name.ID())
	if !ok {
		fn, found := a.cb.FunctionFrom(src.Path, text)
		return fn, text, found
	}
	if fn, found := a.cb.FunctionFrom(src.Path, r.Name); found {
		return fn, r.Name, true
	}
	if r.Fallback {
		fn, found := a.cb.FunctionFrom(src.Path, r.Global())
		return fn, r.Global(), found
	}
	return codex.Member{}, r.Name, false
}

func (a *Analyzer) piped(b ast.Binary, s *scope) types.Type {
	value, callable := a.expr(b.Left(), s), a.expr(b.Right(), s)
	a.invocable(callable, b.Right().Span(), s)
	defer a.leaveCallee(a.enterCallee(b.ID()))
	mark := len(a.argBuf)
	a.argBuf = append(a.argBuf, argument{typ: value, span: b.Left().Span(), value: b.Left()})
	args := a.argBuf[mark:len(a.argBuf):len(a.argBuf)]
	defer a.dropArguments(args)
	a.pipedByRef(callable, b.Right().Span())
	a.valueThrows(callable, b.Right(), args, b.Span())
	if a.allOf(callable, a.functionName) {
		a.namedRan(callable, args, b.Span(), s)
		return a.calledByName(callable, args, b.Span())
	}
	if fn, ok := a.originFunction(callable); ok {
		a.resultUse(b.Expr(), declared{member: fn, name: fn.Name()})
		a.namedRan(callable, args, b.Span(), s)
		return a.invokeFunction(fn, a.memberParams(fn), args, b.Span())
	}
	a.valueCalled(b.Right(), callable, s)
	return a.callValue(callable, args, b.Span(), subject{value: callable})
}

func (a *Analyzer) pipedByRef(callable types.Type, at ast.Span) {
	if !a.enabled.has(PipedReference) || isUnknown(callable) {
		return
	}
	for atom := range callable.Atoms() {
		if atom.Kind() != types.KindCallable {
			if atom, _ = a.namedCallable(atom); atom.IsNil() {
				continue
			}
		}
		if atom.HasSignature() && atom.Len() > 0 && atom.At(0).ByRef() {
			a.report(named(PipedReference, at, atom.At(0).Name()))
			return
		}
	}
}

func (a *Analyzer) originFunction(callable types.Type) (codex.Member, bool) {
	origin, ok := callable.Origin()
	if !ok || origin.Class != token.TextNone {
		return codex.Member{}, false
	}
	return a.functionSeen(origin.Function)
}

func (a *Analyzer) callValue(callable types.Type, args []argument, at ast.Span, who subject) types.Type {
	if resolved, ok := a.namedCallable(callable); ok {
		callable = resolved
	}
	if fn, ok := a.originFunction(callable); ok {
		return a.functionCalled(fn, a.memberParams(fn), args, at).Returns
	}
	a.callableUnionArity(callable, args, at, who)
	if !a.infersAsPsalm() && !a.allOf(a.toCheck(callable, a.invokes), a.invokes) {
		a.quiet++
		defer func() { a.quiet-- }()
	}
	if callable.Kind() != types.KindNever && a.allOf(callable, a.uninvokable) {
		return a.arena.UnresolvedMixed()
	}
	callable = a.filter(callable, func(atom types.Type) bool { return a.callability(atom) != types.AlwaysFalsy })
	if a.anyOf(callable, signatureless) {
		a.unprovenCall(who, at)
	}
	if callable.Kind() != types.KindCallable || !callable.HasSignature() {
		if a.allOf(callable, func(atom types.Type) bool { return atom.Kind() == types.KindCallable || plainClosure(atom) }) {
			for _, arg := range args {
				a.checkUnpacking(arg, who)
			}
		}
		return a.callEach(callable, args, at, who)
	}
	mark := len(a.params)
	defer func() { a.params = a.params[:mark] }()
	defer a.dropBinds(len(a.keptBinds))
	t, _ := a.invoke(callee{subject: who, params: a.callableParams(callable), returns: callable.Return(), callable: callable}, args, at)
	return t
}

func (a *Analyzer) callEach(callables types.Type, args []argument, at ast.Span, who subject) types.Type {
	known := a.allOf(callables, a.tellsParams)
	if !callables.IsUnion() || a.anyOf(callables, unboundTemplate) || !known && !a.infersAsPsalm() {
		return a.returnOfAny(callables)
	}
	params, returns := len(a.params), len(a.typeBuf)
	defer func() { a.params, a.typeBuf = a.params[:params], a.typeBuf[:returns] }()
	defer a.dropBinds(len(a.keptBinds))
	mark := a.openUnionCall()
	defer a.closeUnionCall(mark)
	for atom := range callables.Atoms() {
		signed, ok := a.signedCallable(atom)
		if !ok {
			continue
		}
		a.unionOpened = true
		t, _ := a.invoke(callee{subject: who, params: a.callableParams(signed), returns: signed.Return(), callable: signed, extra: a.features&FeatureCheckCallableUnions != 0}, args, at)
		a.typeBuf = append(a.typeBuf, a.orMixed(t))
	}
	a.dropTakenByOne(mark)
	if !known {
		return a.returnOfAny(callables)
	}
	return a.arena.Union(a.typeBuf[returns:]...)
}

func (a *Analyzer) signedCallable(atom types.Type) (types.Type, bool) {
	if atom.Kind() == types.KindCallable {
		return atom, atom.HasSignature()
	}
	if plainClosure(atom) {
		return atom, false
	}
	c, ok := a.invokedCallee(atom)
	if !ok {
		return atom, false
	}
	return a.calleeCallable(c, types.CallableSpec{}), true
}

func (a *Analyzer) tellsParams(callable types.Type) bool {
	_, ok := a.signedCallable(callable)
	return ok
}

func (a *Analyzer) callableUnionArity(callables types.Type, args []argument, at ast.Span, who subject) {
	if a.features&FeatureCheckCallableUnions == 0 || spreads(args) {
		return
	}
	members := callables
	switch {
	case isUnknown(callables):
		members = callables.KnownParts()
	case !callables.IsUnion():
		return
	}
	mark := len(a.params)
	defer func() { a.params = a.params[:mark] }()
	for atom := range members.Atoms() {
		signed, ok := a.signedCallable(atom)
		if !ok {
			continue
		}
		if n := arityOf(callee{subject: who, params: a.callableParams(signed)}, len(args), at); n.given > n.allowed {
			a.checkArity(n)
			return
		}
	}
}

func (a *Analyzer) returnOfAny(callables types.Type) types.Type {
	if isUnknown(callables) || a.anyOf(callables, signatureless) {
		return a.arena.Mixed(types.MixedAny)
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range callables.Atoms() {
		if atom.Kind() != types.KindCallable || !atom.HasSignature() || types.HasTemplate(atom.Return()) {
			return types.Type{}
		}
		a.typeBuf = append(a.typeBuf, a.orMixed(atom.Return()))
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) invokes(atom types.Type) bool { return a.callability(atom) == types.AlwaysTruthy }

func (a *Analyzer) callableParams(callable types.Type) []parameter {
	mark := len(a.params)
	for i := range callable.Len() {
		p := callable.At(i)
		var flags symbols.Flags
		if p.Optional() || p.Variadic() {
			flags |= symbols.Optional
		}
		if p.Variadic() {
			flags |= symbols.Variadic | symbols.Optional
		}
		var written types.Type
		if p.ByRef() {
			flags |= symbols.ByRef
			if written = p.ParamType(); written.IsNil() || !a.infersAsPsalm() {
				written = a.arena.Mixed(types.MixedAny)
			}
		}
		a.params = append(a.params, parameter{name: p.Name(), typ: p.ParamType(), def: p.ParamDefault(), flags: flags, written: written})
	}
	return a.params[mark:len(a.params):len(a.params)]
}

type classTarget struct {
	source      types.Type
	receiver    types.Type
	class       codex.Class
	late        types.Late
	dynamic     bool
	classString bool
}

func (t classTarget) several() bool {
	return t.receiver.NumAtoms() > 1 || t.class == (codex.Class{}) && !t.receiver.IsNil() && isIntersection(t.receiver)
}

func (a *Analyzer) class(ref ast.Expr, s *scope) (classTarget, bool) {
	r, ok := codex.ClassOf(ref, a.src)
	if ok {
		k, found := a.classNamed(r.Name)
		if !found {
			if !guarded(s, names.Class, r.Name) {
				a.missingClass(ref.Span(), r.Name)
			}
			return classTarget{receiver: a.arena.Named(r.Name, r.Late), late: r.Late}, false
		}
		a.classNameCase(k, r.Name, ref.Span())
		receiver := a.arena.Named(k.Name(), r.Late)
		if r.Late == types.Static {
			receiver = a.ownType(k, types.Static)
		}
		return classTarget{receiver: receiver, class: k, late: r.Late}, true
	}
	if codex.ClassKeyword(ref, a.src.Text) {
		a.classScope(ref)
		return classTarget{}, false
	}
	return a.classOfType(a.expr(ref, s))
}

func (a *Analyzer) classAccessed(ref ast.Expr, s *scope) (classTarget, bool) {
	target, ok := a.class(ref, s)
	if !ok && !target.several() {
		a.objectOfUnknownClass(target.source, ref.Span(), s)
	}
	return target, ok
}

func (a *Analyzer) objectOfUnknownClass(object types.Type, at ast.Span, s *scope) {
	for atom := range object.Atoms() {
		if atom.Kind() == types.KindNamed {
			a.classOfAccess(atom.Class(), at, s)
		}
	}
}

func (a *Analyzer) classOfType(t types.Type) (classTarget, bool) {
	target := a.classesOfType(t)
	object := declaringPart(target.receiver)
	if object.NumAtoms() == 1 && object.Kind() == types.KindNamed {
		k, ok := a.classNamed(object.Class())
		target.class = k
		return target, ok
	}
	return target, false
}

// declaringPart gives the one class that an object is known by.
func declaringPart(t types.Type) types.Type {
	if t.NumAtoms() != 1 {
		return t
	}
	switch t.Kind() {
	case types.KindTemplate:
		return declaringPart(t.Bound())
	case types.KindIntersection:
		var named types.Type
		for part := range t.Elems() {
			switch part = declaringPart(part); {
			case part.Kind() != types.KindNamed:
			case named.IsNil():
				named = part
			default:
				return t
			}
		}
		if !named.IsNil() {
			return named
		}
	}
	return t
}

func (a *Analyzer) classesOfType(t types.Type) classTarget {
	resolved := a.allOf(t, func(atom types.Type) bool {
		object, _ := a.classObject(atom)
		return isNull(atom) || !object.IsNil()
	})
	if !resolved || a.allOf(t, isNull) {
		return classTarget{source: t}
	}
	return classTarget{
		source: t,
		receiver: a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
			if isNull(atom) {
				return atom, true
			}
			object, _ := a.classObject(atom)
			return object, true
		}),
		late: types.Static, dynamic: true, classString: !a.allOf(t, isObject),
	}
}

func (a *Analyzer) classObject(t types.Type) (types.Type, bool) {
	if t.IsNil() || t.NumAtoms() != 1 {
		return types.Type{}, false
	}
	switch t.Kind() {
	case types.KindNamed, types.KindObject:
		return t, false
	case types.KindObjectShape:
		return a.arena.Object(), false
	case types.KindIntersection:
		return a.classNamedByParts(t)
	case types.KindClassString:
		if t.Of().IsNil() {
			return a.arena.Object(), false
		}
		return t.Of(), false
	case types.KindClassStringLit:
		return a.referred(codex.ClassRef{Name: t.Class()}), true
	case types.KindStringLit:
		if k, ok := a.classNamed(t.Literal()); ok {
			return a.arena.Named(k.Name(), types.Exact), true
		}
	case types.KindTemplate:
		return a.classObjects(t.Bound()), false
	}
	return types.Type{}, false
}

func (a *Analyzer) classNamedByParts(intersection types.Type) (types.Type, bool) {
	var object types.Type
	exactly := false
	for part := range intersection.Elems() {
		if !isClassString(part) {
			continue
		}
		named, literal := a.classObject(part)
		if !object.IsNil() {
			named = a.check.Intersect(a.arena, object, named)
		}
		object, exactly = named, exactly || literal
	}
	if object.IsNil() {
		return intersection, false
	}
	return object, exactly
}

func (a *Analyzer) classObjects(t types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range t.Atoms() {
		object, _ := a.classObject(atom)
		if object.IsNil() {
			return types.Type{}
		}
		a.typeBuf = append(a.typeBuf, object)
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) className(name ast.Name, s *scope) (string, bool) {
	r, ok := codex.ClassNamed(name, a.src)
	if !ok {
		return token.TextNone, false
	}
	if k, found := a.classNamed(r.Name); found {
		a.classNameCase(k, r.Name, name.Span())
	} else if !guarded(s, names.Class, r.Name) {
		a.missingClass(name.Span(), r.Name)
	}
	return r.Name, true
}

func (a *Analyzer) newExpr(n ast.New, s *scope) types.Type {
	property := a.newProperty
	a.newProperty = types.Type{}
	if anonymous := n.Anonymous(); !anonymous.IsNil() {
		return a.newAnonymous(n, anonymous, s)
	}
	target, ok := a.classAccessed(n.Class(), s)
	a.stringAsClass(target.source, n.Class().Span())
	a.memberOfUnknownClass(target.source, token.TextConstructor, n.Class().Span())
	a.provenNew(target, n.Class())
	switch {
	case target.dynamic:
		return a.newDynamic(n, target, s)
	case !ok:
		a.instantiatedFrom(target.source, n.Class().Span())
		a.noteUnknown(UseCall, a.doubtOfClass(n.Class(), token.TextConstructor))
		a.unknownInstantiated(target.source, n.Span(), s)
		a.unknownCallee(n.Span())
		a.throwsAnything()
		a.args(n.Args(), s)
		if r, written := codex.ClassOf(n.Class(), a.src); written && a.infersAsPsalm() && a.undeclaredClass(r.Name) {
			return a.arena.Mixed(types.MixedAny)
		}
		if target.receiver.IsNil() && a.anyOf(target.source, func(atom types.Type) bool { return isUnknown(atom) || isString(atom) }) {
			return a.arena.Object()
		}
		if target.receiver.IsNil() && a.infersAsPsalm() {
			return a.arena.Object()
		}
		return target.receiver
	}
	k, late := target.class, target.late
	if late != types.Static {
		a.traitAsClass(k, n.Span(), InvalidTraitUse)
	}
	a.instantiable(k, late, n.Span())
	a.classUsed(k, n.Span())
	ctor, hasCtor := k.Method(token.TextConstructor)
	if late == types.Static && k.Decl().Kind() == symbols.Class && !a.consistentConstructor(k, ctor, hasCtor) {
		a.report(named(UnsafeNewStatic, n.Span(), a.declaringName(k)))
	} else if late == types.Static {
		a.genericNewStatic(k, n.Span())
	}
	if late == types.Static && k.Decl().Flags()&symbols.Abstract != 0 && a.fn.static {
		a.report(named(AbstractNewStatic, n.Span(), a.declaringName(k)))
	}
	t := a.construct(n, k, late, property, s)
	a.constructed(n, k, s)
	return t
}

func (a *Analyzer) unknownInstantiated(t types.Type, at ast.Span, s *scope) {
	if !a.allOf(t, isTextLiteral) {
		return
	}
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindStringLit {
			continue
		}
		if _, known := a.classNamed(atom.Literal()); !known && !guarded(s, names.Class, atom.Literal()) {
			a.report(named(NonExistentClass, at, atom.Literal()))
		}
	}
}

func (a *Analyzer) newDynamic(n ast.New, target classTarget, s *scope) types.Type {
	a.dynamicNew(target.source, n.Span())
	a.runForeign()
	classes := a.instantiated(target)
	if len(classes) == 0 || !a.allOf(target.source, a.tellsClass) {
		a.noteUnknown(UseCall, doubt{why: UnknownName, method: token.TextConstructor})
	}
	var callee declared
	if len(classes) > 0 {
		first := classes[0]
		callee = a.declaredMethod(MethodCall, first, a.arena.Named(first.Name(), types.Exact), token.TextConstructor, n.Span())
	}
	args := a.arguments(n.Args(), s, callee)
	defer a.dropArguments(args)
	defer a.leaveCallee(a.enterCallee(n.ID()))
	for _, k := range classes {
		a.instantiable(k, types.Exact, n.Span())
		ctor, hasCtor := k.Method(token.TextConstructor)
		if !hasCtor {
			a.constructorless(k, types.Exact, args, n.Span())
			continue
		}
		mark := len(a.keptBinds)
		a.constructorCalled(k, ctor, a.arena.Named(k.Name(), types.Exact), args, n.Span())
		a.dropBinds(mark)
	}
	thrown := a.throwingWithin(n.ID())
	a.dynamicConstructorThrows(n, target.receiver, args)
	thrown()
	if len(classes) == 1 {
		a.unusedDynamicConstruction(n, classes[0], args)
	}
	return a.nonNull(target.receiver)
}

func (a *Analyzer) dynamicConstructorThrows(n ast.New, receiver types.Type, args []argument) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(receiver, a.typeBuf)
	var only types.Type
	for _, object := range a.typeBuf[mark:] {
		if object.Kind() != types.KindNamed {
			continue
		}
		if !only.IsNil() {
			a.throwsAnything()
			return
		}
		only = object
	}
	if only.IsNil() {
		a.throwsAnything()
		return
	}
	k, ok := a.classNamed(only.Class())
	if !ok {
		a.throwsAnything()
		return
	}
	ctor, hasCtor := k.Method(token.TextConstructor)
	switch {
	case hasCtor:
		a.constructorThrows(n, k, ctor, args)
	case !a.finalClass(k):
		a.throwsAnything()
	}
}

func (a *Analyzer) instantiated(target classTarget) []codex.Class {
	var classes []codex.Class
	classString := func(atom types.Type) bool {
		_, literal := a.classObject(atom)
		return literal || atom.Kind() == types.KindClassString
	}
	if a.allOf(target.source, classString) {
		mark := len(a.typeBuf)
		a.typeBuf = a.receivers(target.receiver, a.typeBuf)
		objects := a.typeBuf[mark:]
		for _, object := range objects {
			if !a.subsumedAt(objects, object) {
				classes = a.appendInstantiable(classes, object)
			}
		}
		a.typeBuf = a.typeBuf[:mark]
		if len(classes) > 0 {
			return classes
		}
	}
	for i := range target.source.NumAtoms() {
		if object, literal := a.classObject(target.source.Atom(i)); literal {
			if k, ok := a.classNamed(object.Class()); ok {
				classes = append(classes, k)
			}
		}
	}
	return classes
}

func (a *Analyzer) appendInstantiable(classes []codex.Class, object types.Type) []codex.Class {
	switch object.Kind() {
	case types.KindIntersection:
		for part := range object.Elems() {
			classes = a.appendInstantiable(classes, part)
		}
	case types.KindNamed:
		if k, ok := a.classNamed(object.Class()); ok && k.Decl().Kind() != symbols.Interface && k.Decl().Flags()&symbols.Abstract == 0 {
			classes = append(classes, k)
		}
	}
	return classes
}

func (a *Analyzer) newAnonymous(n ast.New, anonymous ast.ClassDecl, s *scope) types.Type {
	k, ok := a.declaredClass(anonymous.Span())
	if !ok {
		a.throwsAnything()
		a.args(anonymous.Args(), s)
		return types.Type{}
	}
	a.unknownAncestors(anonymous.Span(), s)
	if !slices.ContainsFunc(a.anonymous, func(c ast.ClassDecl) bool { return c.ID() == anonymous.ID() }) {
		a.anonymous = append(a.anonymous, anonymous)
	}
	return a.construct(n, k, types.Exact, types.Type{}, s)
}

func (a *Analyzer) construct(n ast.New, k codex.Class, late types.Late, property types.Type, s *scope) types.Type {
	ctor, hasCtor := k.Method(token.TextConstructor)
	object := a.instanceOf(k, late)
	d := a.declaredMethod(MethodCall, k, object, token.TextConstructor, n.Span())
	args := a.arguments(codex.ConstructorArgs(n), s, d)
	defer a.dropArguments(args)
	a.argumentsWritten(d, args, s)
	a.constructedDate(k, args)
	a.rejectedArguments(Callee{Class: k.Name(), Name: token.TextConstructor}, args)
	thrown := a.throwingWithin(n.ID())
	a.destructorThrows(k, n.Span())
	a.destroyed(n, object, k)
	switch {
	case late != types.Exact:
		a.throwsAnything()
	case hasCtor:
		a.constructsAtMost(n, d, args)
		a.constructorThrows(n, k, ctor, args)
	}
	var binds []bound
	if !hasCtor {
		if _, limited := codex.Accepting(k.Name(), token.TextConstructor); limited {
			a.raised(subject{class: k.Name(), name: token.TextConstructor}, thrownCall{from: a, args: args}, n.Span())
			a.throwsAnything()
		} else if late == types.Exact {
			a.flow.escaped = n.ID()
		}
		a.constructorless(k, late, args, n.Span())
	}
	thrown()
	if hasCtor {
		if late == types.Static && !a.infersAsPsalm() && !a.consistentConstructor(k, ctor, hasCtor) {
			outer := a.silence(callCodes)
			defer func() { a.silent = outer }()
		}
		outer := a.enterCallee(n.ID())
		if n.Anonymous().IsNil() {
			a.impure(ctor.Member(), k, args, n.Span())
		}
		defer a.dropBinds(len(a.keptBinds))
		binds = a.constructorCalled(k, ctor, object, args, n.Span())
		a.leaveCallee(outer)
	}
	a.unusedConstruction(n, k, args)
	if k.Decl().NumTemplates() == 0 {
		return object
	}
	unknown := a.arena.ExplicitMixed()
	if holdsProperties(k, args) {
		unknown = a.arena.Mixed(types.MixedAny)
	}
	if a.infersAsPsalm() && hasCtor && templatedParams(ctor.Member()) && len(binds) == 0 && late != types.Static {
		return object
	}
	resolved := slices.ContainsFunc(binds, func(b bound) bool { return strings.EqualFold(b.template.Owner(), k.Name()) })
	untold := a.infersAsPsalm() && !a.cb.Builtin(k.Decl().File()) && (!hasCtor || !templatedParams(ctor.Member()))
	if !resolved && !property.IsNil() && (!untold || !boundedTemplates(k)) {
		if t := a.check.Intersect(a.arena, property, a.arena.Named(k.Name(), late)); t.Kind() != types.KindNever {
			return a.declaredInstance(k, late, t)
		}
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for t := range k.Decl().Templates() {
		value := a.unconstrained(t, unknown, binds)
		var inferred types.Type
		for _, b := range binds {
			if b.template.Name() == t.Name() && strings.EqualFold(b.template.Owner(), k.Name()) {
				value, inferred = b.value, b.raw
				if !b.outside.IsNil() {
					value, inferred = b.outside, b.outside
				}
			}
		}
		if a.templates != nil && (!untold || !boundedTemplate(t)) {
			atom := a.templateAtom(t, k.Name())
			value = a.templateArgument(n.Span(), atom, t.Default(), inferred, value, a.covariantTemplate(atom))
		}
		a.typeBuf = append(a.typeBuf, value)
	}
	return a.instanceOf(k, late, a.typeBuf[mark:]...)
}

func holdsProperties(k codex.Class, args []argument) bool {
	return strings.EqualFold(k.Name(), token.TextArrayObject) && len(args) > 0 && isObject(args[0].typ)
}

func templatedParams(m codex.Member) bool {
	for p := range m.Params() {
		if types.HasTemplate(p.Type()) {
			return true
		}
	}
	return false
}

func boundedTemplate(t codex.Template) bool { return !isUnknown(t.Bound()) }

func boundedTemplates(k codex.Class) bool {
	for t := range k.Decl().Templates() {
		if boundedTemplate(t) {
			return true
		}
	}
	return false
}

func (a *Analyzer) unconstrained(t codex.Template, unknown types.Type, binds []bound) types.Type {
	for _, limit := range [...]types.Type{t.Default(), t.Bound()} {
		if !limit.IsNil() {
			return a.resolvedBound(a.arena.Import(limit), binds)
		}
	}
	return unknown
}

func (a *Analyzer) declaredInstance(k codex.Class, late types.Late, declared types.Type) types.Type {
	if declared.Kind() != types.KindNamed || !strings.EqualFold(declared.Class(), k.Name()) {
		return declared
	}
	return a.instanceOf(k, late, slices.Collect(declared.Elems())...)
}

func (a *Analyzer) instanceOf(k codex.Class, late types.Late, args ...types.Type) types.Type {
	if late != types.Exact || k.Decl().Kind() != symbols.Class || k.Decl().Flags()&symbols.Abstract != 0 {
		return a.arena.Named(k.Name(), late, args...)
	}
	return a.arena.Instance(k.Name(), args...)
}

func (a *Analyzer) constructorCalled(k codex.Class, ctor codex.Lookup, object types.Type, args []argument, at ast.Span) []bound {
	a.noteCallee(Callee{Class: k.Name(), Name: ctor.Name()})
	a.methodAccess(k, ctor, at)
	a.memberUsed(k, ctor, at)
	a.deprecatedMethodCall(MethodCall, ctor, object, args, at)
	a.deprecatedCallbacks(ctor.Member(), args)
	c := callee{subject: subject{class: k.Name(), name: ctor.Name()}, params: a.lookupParams(k, ctor), receiver: object, member: ctor.Member(), extra: takesExtra(ctor.Member())}
	_, binds := a.invoke(c, args, at)
	a.failingArguments(methodCalled(MethodCall, k, ctor, object, at), c, args, at)
	return binds
}

func (a *Analyzer) targetPropertyType(target ast.Expr, s *scope) types.Type {
	a.quiet++
	defer func() { a.quiet-- }()
	switch target.Kind() {
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](target)
		name, ok := codex.PropertyName(p, a.src.Text)
		if !ok {
			return types.Type{}
		}
		object := a.quietlyApart(p.Object(), s).typ
		if object.Kind() != types.KindNamed {
			return types.Type{}
		}
		return a.declaredProperty(object.Class(), object, name)
	case ast.KindStaticPropertyFetch:
		p := ast.Narrow[ast.StaticPropertyFetch](target)
		target, ok := a.class(p.Class(), s)
		a.stringAsClass(target.source, p.Class().Span())
		k := target.class
		v, isVariable := ast.As[ast.Variable](p.Name())
		if !ok || target.dynamic || !isVariable {
			return types.Type{}
		}
		return a.declaredProperty(k.Name(), a.arena.Named(k.Name(), types.Exact), ast.VariableName(a.src.Text, v))
	}
	return types.Type{}
}

func (a *Analyzer) declaredProperty(class string, receiver types.Type, name string) types.Type {
	k, ok := a.classNamed(class)
	if !ok {
		return types.Type{}
	}
	look, ok := k.Property(name)
	if !ok {
		return types.Type{}
	}
	return a.propertyType(k, look, receiver)
}

// takesExtra tells whether a function reads more arguments than it declares parameters.
func takesExtra(m codex.Member) bool { return m.Stated()&codex.ReadsArguments != 0 }

func (a *Analyzer) constructorless(k codex.Class, late types.Late, args []argument, at ast.Span) {
	decl := k.Decl()
	if len(args) == 0 || decl.Kind() != symbols.Class || decl.Flags()&symbols.Abstract != 0 || late == types.Static && !a.finalClass(k) {
		return
	}
	a.report(Issue{Code: TooManyArguments, Span: at, subject: subject{class: k.Name(), name: token.TextConstructor}, counts: [2]int{0, len(args)}})
}

func (a *Analyzer) finalClass(k codex.Class) bool {
	return a.cb.Final(k.Name()) || k.Decl().Doc()&codex.Final != 0
}

func (a *Analyzer) consistentConstructor(k codex.Class, ctor codex.Lookup, hasCtor bool) bool {
	if a.finalClass(k) {
		return true
	}
	if hasCtor {
		if m := ctor.Member(); m.Flags()&symbols.Final != 0 || m.Doc()&codex.Final != 0 {
			return true
		}
	}
	if k.Decl().KeepsConstructor() {
		return true
	}
	for c := range k.Ancestors() {
		if c.KeepsConstructor() {
			return true
		}
	}
	return false
}

func (a *Analyzer) receivers(object types.Type, out []types.Type) []types.Type {
	for i := range object.NumAtoms() {
		atom := object.Atom(i)
		switch atom.Kind() {
		case types.KindTemplate:
			if bound := atom.Bound(); !bound.IsNil() {
				out = a.receivers(bound, out)
				continue
			}
		case types.KindConditional:
			out = a.receivers(atom.Then(), out)
			out = a.receivers(atom.Else(), out)
			continue
		case types.KindRecursive:
			out = a.receivers(a.arena.Unfold(atom), out)
			continue
		}
		out = append(out, atom)
	}
	return out
}

func (a *Analyzer) methodCall(m ast.MethodCall, s *scope) types.Type {
	defer a.leaveCall(a.enterCall(m.Object(), s))
	link := a.enterLink()
	a.frameCalled(m, s)
	object := a.receiver(m.Object(), s)
	if a.observesClosures() {
		a.releaseClosures(object)
	}
	lost := a.flow.mixed.lost
	a.flow.mixed.lost = lost || a.leavesUnread(m.Expr(), s)
	returned := a.methodCallOn(m, object, link.linked, s)
	a.flow.mixed.lost = lost
	if object.Kind() == types.KindNever {
		returned = object
	}
	return a.leaveLink(link, returned)
}

type chainLink struct {
	linked  bool
	shorted bool
}

func (a *Analyzer) enterLink() chainLink {
	link := chainLink{linked: a.chained, shorted: a.shorted}
	a.chained = false
	if !link.linked {
		a.shorted = false
	}
	return link
}

func (a *Analyzer) leaveLink(link chainLink, t types.Type) types.Type {
	if link.linked {
		return t
	}
	shorted := a.shorted
	a.shorted = link.shorted
	if shorted && !t.IsNil() {
		return a.arena.Union(t, a.arena.Null())
	}
	return t
}

func (a *Analyzer) receiver(object ast.Expr, s *scope) types.Type {
	k := object.Kind()
	a.chained = k == ast.KindMethodCall || k == ast.KindPropertyFetch || k == ast.KindArrayDimFetch
	t := a.resultOf(object, s)
	a.chained = false
	return t
}

// invokedClosure gives the closure that a method call calls by its __invoke, whose
// declaration tells nothing of the parameters.
func (a *Analyzer) invokedClosure(object types.Type, name string) (types.Type, bool) {
	if !strings.EqualFold(name, token.TextInvoke) {
		return types.Type{}, false
	}
	return a.closureHeld(object)
}

func (a *Analyzer) closureHeld(object types.Type) (types.Type, bool) {
	closure := a.without(object, types.KindNull)
	return closure, a.allOf(closure, func(atom types.Type) bool { return isClosure(atom) || plainClosure(atom) })
}

func (a *Analyzer) methodCallOn(m ast.MethodCall, object types.Type, linked bool, s *scope) types.Type {
	inner := a.fluent
	a.fluent = fluentCall{}
	name, ok := codex.MemberName(m.Name(), a.src.Text)
	if !ok {
		named := constantNames(a.dynamicMethod(m.Name(), m.Args(), s))
		a.provenName(named, m.Name(), accessedMethod)
		switch {
		case named.IsNil():
			a.noteComputed(UseCall, object)
			a.namelessCall(m, object, s)
			a.unknownCallee(m.Span())
			a.args(m.Args(), s)
			a.namelessWritten(m, s)
			return types.Type{}
		case named.IsUnion():
			defer a.namelessWritten(m, s)
			return a.methodCallNamed(m, object, named, linked, s)
		}
		name = named.Literal()
	}
	a.noteUnnamed(UseCall, object, name)
	d := a.methodDeclared(MethodCall, object, name, m.Span())
	closure, invokes := a.invokedClosure(object, name)
	if invokes = invokes && !m.Args().RestPlaceholder(); invokes {
		d = a.valueDeclared(closure, m.Span())
	}
	d.among = object.NumAtoms() > 1
	a.inferredReceiver(m, name, object, s)
	a.calledOnObject(m, s)
	a.staticCalledOn(m, d)
	a.noteCall(m.Expr(), d)
	args := a.arguments(m.Args(), s, d)
	a.csvWithoutEscape(m, name, object, args)
	guarded := a.methodGuarded(m.Object(), name, s)
	a.calledThrows(m.Expr(), d, args)
	defer a.dropArguments(args)
	if !m.Args().RestPlaceholder() {
		a.argumentsWritten(d, args, s)
		a.provenSettling(d, m.Span())
	}
	if invokes {
		a.valueThrows(closure, m.Object(), args, m.Span())
		a.valueCalled(m.Object(), closure, s)
	} else if bound, ok := a.closureHeld(object); ok && strings.EqualFold(name, token.TextCallClosure) {
		a.valueCalled(m.Object(), bound, s)
	}
	mark := len(a.targetBuf)
	defer func() { a.targetBuf = a.targetBuf[:mark] }()
	nullable, resolved := a.receiverMethods(MethodCall, object, name)
	methods := a.targetBuf[mark:]
	if !resolved {
		a.unknownCallee(m.Span())
	}
	if !resolved || nullable && !m.Nullsafe() {
		methods = nil
	}
	a.collectCall(m.Expr(), methods, args, s)
	if object.NumAtoms() == 1 {
		a.pureCalled(m.Expr(), d, args)
	}
	if resolved && (!nullable || m.Nullsafe() || !a.enabled.has(PossiblyNullMethodCall)) && a.purePerReceiver(a.targetBuf[mark:], args) {
		a.unusedResult(m.Expr(), d, args, s)
	}
	defer a.leaveCallee(a.enterCallee(m.ID()))
	if guarded {
		outer := a.silence(codes(NonExistentMethod, NonExistentMagicMethod))
		defer func() { a.silent = outer }()
	}
	if m.Args().RestPlaceholder() {
		for _, method := range a.targetBuf[mark:] {
			a.noteCallee(Callee{Class: method.class.Name(), Name: method.look.Name()})
			a.callableKeeping(method, method.at)
		}
		closure := a.onObjects(object, m.Nullsafe(), m.Span(), access{kind: methodReference, name: name, at: m.Span(), guarded: guarded}, s)
		if closure.IsNil() {
			return a.firstClass()
		}
		return closure
	}
	if !guarded {
		a.unnamedRuns(object, name, magicCalls[MethodCall], m.Span())
	}
	a.receiverOut = types.Type{}
	t := a.onObjects(object, m.Nullsafe(), m.Span(), access{kind: methodAccess, name: name, args: args, at: m.Span(), object: m.Object(), linked: linked, guarded: guarded}, s)
	if guarded && !d.ok && isUnknown(t) {
		t = a.arena.Mixed(types.MixedAny)
	}
	if out := a.receiverOut; !out.IsNil() && object.NumAtoms() == 1 {
		a.reassign(m.Object(), documented(out), s)
	}
	a.receiverOut = types.Type{}
	if d.ok && object.NumAtoms() == 1 && (runsExactly(d) || object.Instance()) {
		t = a.yieldedReturn(m.Expr(), d, t)
	}
	runs := d
	if !d.ok && !guarded {
		runs = a.methodDeclared(MethodCall, object, token.TextCall, m.Span())
	}
	left := a.leftByThrowing(m.Expr(), s)
	a.methodMayThrow(m.Object(), runs, a.takeAtMost(m.ID()), left)
	if left != s {
		a.release(left)
	}
	defer func() { a.flow.escaped = m.ID() }()
	a.generatorCalled(m.Object(), object, name, s)
	held := slices.Clone(s.setters)
	if runs.ok {
		a.receiverWritten(m.Object(), runs, s)
		if inner.certain && inner.call == m.Object() {
			a.fluentWritten(inner.object, runs, s)
		}
	}
	if codex.IsThis(m.Object(), a.src.Text) {
		if !d.ok && !guarded && a.fn.inClass {
			a.unknownMethodCalled(s)
		}
		a.calledOnThis(d, true, s)
	}
	if on, ok := a.setterReceiver(m.Object(), inner); ok {
		called := d
		called.ok = d.ok && object.NumAtoms() == 1
		on.certain = on.certain && called.ok && !m.Nullsafe()
		if a.rec != nil {
			s.setters = a.settersKept(held, on.object, called)
			if on.certain {
				a.setterCalled(on.object, d, args, s)
			}
		}
		a.fluent = a.fluentReturned(m.Expr(), on, called, t)
	}
	t = a.plainlyHeld(m.Object(), d, t, s)
	return a.recalled(m.Expr(), d, t, s)
}

func (a *Analyzer) keepsResult(d declared) bool {
	overridable := d.look.Visibility() != symbols.Private && !d.look.Final() && d.class.Decl().Flags()&symbols.Final == 0
	return !overridable || mutationFree.Allows(contractOf(d.member, d.look.Declaring()))
}

func (a *Analyzer) recalled(call ast.Expr, d declared, t types.Type, s *scope) types.Type {
	if d.ok && (d.member.Doc()&codex.Impure != 0 || a.infersAsPsalm() && d.class != (codex.Class{}) && !a.keepsResult(d)) {
		return t
	}
	if !a.recallable(call) || !a.pathHeldIn(call, s) {
		return t
	}
	held, _ := a.heldAt(a.pathKey(call), s)
	return held
}

func (a *Analyzer) methodCallNamed(m ast.MethodCall, object, named types.Type, linked bool, s *scope) types.Type {
	args := a.arguments(m.Args(), s, a.methodDeclared(MethodCall, object, named.Atom(0).Literal(), m.Span()))
	defer a.dropArguments(args)
	defer a.leaveCallee(a.enterCallee(m.ID()))
	if m.Args().RestPlaceholder() {
		return a.firstClass()
	}
	return a.eachName(named, func(name string) types.Type {
		receiver := a.receiverNamed(m, name, object, s)
		foundByName := receiver != object && a.anyOf(receiver, isAnyObject)
		return a.onObjects(receiver, m.Nullsafe(), m.Span(), access{kind: methodAccess, name: name, args: args, at: m.Span(), linked: linked, guarded: foundByName}, s)
	})
}

func (a *Analyzer) receiverNamed(m ast.MethodCall, name string, object types.Type, s *scope) types.Type {
	if m.Name().Kind() != ast.KindVariable || !s.related() {
		return object
	}
	as := a.clone(s)
	defer a.release(as)
	a.refine(m.Name(), as, refinement{to: a.arena.StringLit(name)})
	a.quiet++
	defer func() { a.quiet-- }()
	return a.expr(m.Object(), as)
}

func isAnyObject(t types.Type) bool { return t.Kind() == types.KindObject }

func constantNames(t types.Type) types.Type {
	for atom := range t.Atoms() {
		if !isTextLiteral(atom) {
			return types.Type{}
		}
	}
	return t
}

func (a *Analyzer) eachName(named types.Type, of func(name string) types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range named.Atoms() {
		a.typeBuf = append(a.typeBuf, a.orMixed(of(atom.Literal())))
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) stateKey(object ast.Expr) (string, bool) {
	if key, ok := a.pathOf(object); ok {
		return key, true
	}
	if v, ok := ast.As[ast.Variable](object); ok {
		return ast.VariableName(a.src.Text, v), true
	}
	return token.TextNone, false
}

func (a *Analyzer) reassign(target ast.Expr, t valued, s *scope) {
	if target.Kind() == ast.KindMethodCall {
		return
	}
	a.aliasesWritten(target, s)
	if key, ok := a.pathOf(target); ok {
		s.setPath(key, t)
		return
	}
	if v, ok := ast.As[ast.Variable](target); ok {
		if name := ast.VariableName(a.src.Text, v); name != token.TextThis {
			s.set(name, t)
		}
	}
}

type accessKind uint8

const (
	methodAccess accessKind = iota
	staticMethodAccess
	methodReference
	propertyAccess
	staticPropertyAccess
	propertyWrite
	propertyReplace
)

var callKindOf = [...]CallKind{methodAccess: MethodCall, staticMethodAccess: StaticCall}

func (k accessKind) calls() bool { return k <= methodReference }

type accessCodes struct {
	null, possiblyNull, invalid, possiblyInvalid, missing, mixed Code
}

var accessCodesOf = [...]accessCodes{
	methodAccess:         {NullMethodCall, PossiblyNullMethodCall, InvalidMethodCall, PossiblyInvalidMethodCall, NonExistentMethod, MixedMethodCall},
	staticMethodAccess:   {NullMethodCall, PossiblyNullMethodCall, InvalidMethodCall, PossiblyInvalidMethodCall, NonExistentMethod, MixedMethodCall},
	methodReference:      {NullMethodCall, PossiblyNullMethodCall, InvalidMethodCall, PossiblyInvalidMethodCall, NonExistentMethod, MixedMethodCall},
	propertyAccess:       {NullPropertyAccess, PossiblyNullPropertyAccess, InvalidPropertyAccess, PossiblyInvalidPropertyAccess, NonExistentProperty, MixedPropertyAccess},
	staticPropertyAccess: {NullPropertyAccess, PossiblyNullPropertyAccess, InvalidPropertyAccess, PossiblyInvalidPropertyAccess, NonExistentProperty, MixedPropertyAccess},
	propertyWrite:        {NullPropertyAccess, PossiblyNullPropertyAccess, InvalidPropertyAccess, PossiblyInvalidPropertyAccess, NonExistentProperty, MixedPropertyAccess},
	propertyReplace:      {NullPropertyAccess, PossiblyNullPropertyAccess, InvalidPropertyAccess, PossiblyInvalidPropertyAccess, NonExistentProperty, MixedPropertyAccess},
}

type access struct {
	kind      accessKind
	name      string
	args      []argument
	at        ast.Span
	value     types.Type
	object    ast.Expr
	linked    bool
	guarded   bool
	described types.Type
}

func (x access) describing(object types.Type) types.Type {
	if x.described.IsNil() {
		return object
	}
	return x.described
}

func (x access) finds() findMember {
	switch x.kind {
	case methodAccess, staticMethodAccess, methodReference:
		return codex.Class.Method
	}
	return codex.Class.Property
}

// onObject tells whether the member is one of an object, not of the class that an object or
// a name stands for.
func (x access) onObject() bool {
	return x.kind != staticMethodAccess && x.kind != staticPropertyAccess
}

func (a *Analyzer) has(k codex.Class, x access) bool {
	if !x.kind.calls() {
		_, ok := a.ownedProperty(k, x.name)
		return ok
	}
	_, ok := k.Method(x.name)
	return ok
}

func (a *Analyzer) member(x access, k codex.Class, receiver types.Type) (types.Type, bool) {
	switch x.kind {
	case methodAccess, staticMethodAccess:
		return a.callMethod(k, receiver, x)
	case methodReference:
		return a.methodReferenced(k, receiver, x)
	case propertyAccess:
		if child, ok := a.xmlChild(k, x.name); ok {
			return child, true
		}
		a.staticness(k, x.name, false, x.at)
		return a.property(k, receiver, x.name, x.at)
	case staticPropertyAccess:
		a.staticness(k, x.name, true, x.at)
		return a.property(k, receiver, x.name, x.at)
	case propertyWrite, propertyReplace:
		return a.writeProperty(k, receiver, x)
	}
	return types.Type{}, false
}

func (a *Analyzer) onObjects(object types.Type, nullsafe bool, at ast.Span, x access, s *scope) types.Type {
	c := accessCodesOf[x.kind]
	object = a.openly(object)
	if isUnknown(object) {
		if !a.uncheckedMixed(object) {
			a.report(typed(c.mixed, at, x.name, object))
		}
		if object.IsNil() {
			return object
		}
		if known := object.KnownParts(); a.infersAsPsalm() && a.anyOf(known, isNamed) {
			classes := a.filter(known, isNamed)
			reported := len(a.issues)
			a.objectOfUnknownClass(classes, at, s)
			known := a.orMixed(a.onObjects(classes, false, at, x, s))
			a.issues = a.issues[:reported+len(distinctReports(a.issues[reported:]))]
			return a.arena.Union(a.arena.Mixed(types.MixedAny), known)
		}
		return a.arena.Mixed(types.MixedAny)
	}
	if object.Kind() == types.KindNever {
		return object
	}
	mark, reported := len(a.typeBuf), len(a.issues)
	defer func() {
		a.typeBuf = a.typeBuf[:mark]
		a.issues = a.issues[:reported+len(distinctReports(a.issues[reported:]))]
	}()
	a.typeBuf = a.receivers(object, a.typeBuf)
	end := len(a.typeBuf)
	possiblyNull := !nullsafe && !object.Benevolent() && a.enabled.has(c.possiblyNull) && !a.silent.has(c.possiblyNull) && slices.ContainsFunc(a.typeBuf[mark:end], isNull)
	unchecked := possiblyNull && !a.infersAsPsalm()
	var invalid, scalar types.Type
	nulls, others := 0, 0
	unknown := false
	loose := a.strict&StrictMaybes == 0 && (x.guarded || slices.ContainsFunc(a.typeBuf[mark:end], func(atom types.Type) bool { return a.offers(atom, x) }))
	partly := a.strict&StrictMaybes == 0 && a.refusedBySome(a.typeBuf[mark:end], x)
	if !loose && (x.kind.calls() || a.undefinedRead == definedRead) && a.uncallableUnion(a.typeBuf[mark:end], x) {
		if a.infersAsPsalm() && !x.object.IsNil() && slices.ContainsFunc(a.typeBuf[mark:end], isAnyObject) {
			a.report(member(c.missing, x.at, token.TextObject, x.name))
		}
		a.report(typed(c.invalid, at, x.name, x.describing(object)))
		return types.Type{}
	}
	if x.kind.calls() && a.strict&StrictMaybes != 0 && !a.infersAsPsalm() && end-mark > 1 && a.lackedBySome(a.typeBuf[mark:end], x) {
		outer := a.silence(argumentCodes)
		defer func() { a.silent = outer }()
	}
	if x.kind == propertyWrite && !a.infersAsPsalm() && slices.ContainsFunc(a.typeBuf[mark:end], func(atom types.Type) bool { return isNull(atom) || notObject(atom.Kind()) }) {
		outer := a.silence(propertyCodes)
		defer func() { a.silent = outer }()
	}
	if x.kind == propertyWrite || x.kind == propertyReplace {
		a.shapeWritten(a.typeBuf[mark:end], x.name, x.at)
	}
	joins := x.kind.calls() && end-mark > 1
	if joins {
		defer a.closeUnionCall(a.openUnionCall())
	}
	for i := mark; i < end; i++ {
		atom := a.typeBuf[i]
		if a.subsumedAt(a.typeBuf[mark:end], atom) {
			continue
		}
		switch atom.Kind() {
		case types.KindNull:
			nulls++
			continue
		case types.KindNamed, types.KindEnumCase, types.KindIntersection:
			if x.kind.calls() && isStdClass(atom) {
				invalid, scalar = atom, atom
				continue
			}
		case types.KindCallable:
			if atom.Form() != types.Closure {
				invalid = atom
				others++
				continue
			}
		case types.KindObject:
			if loose {
				others++
				continue
			}
			if possiblyNull {
				a.report(typed(c.possiblyNull, at, x.name, x.describing(object)))
				if !a.infersAsPsalm() {
					return types.Type{}
				}
			}
			if a.strict&StrictMaybes != 0 && (!x.kind.calls() || onlyObject(a.typeBuf[mark:end])) && a.readsMissingProperty() {
				a.report(member(accessCodesOf[x.kind].missing, x.at, token.TextObject, x.name))
			}
			return types.Type{}
		case types.KindObjectShape:
			item, declared := objectShapeItem(atom, x.name)
			if (!declared || item.Optional() && !a.undefinedRead.unsets()) && !unchecked && a.checksShapeProperty(x) {
				a.report(member(c.missing, x.at, atom.String(), x.name))
			}
			if x.kind == propertyAccess && declared {
				others++
				a.typeBuf = append(a.typeBuf, item.Value())
				continue
			}
			if possiblyNull {
				a.report(typed(c.possiblyNull, at, x.name, x.describing(object)))
			}
			return types.Type{}
		case types.KindMixed:
			return types.Type{}
		default:
			if !notObject(atom.Kind()) {
				return types.Type{}
			}
			invalid, scalar = atom, atom
			continue
		}
		others++
		k, receiver, ok := a.objectClass(atom, x, s)
		if !ok && x.kind == propertyAccess {
			if held := shapeProperty(atom, x.name); !held.IsNil() {
				a.typeBuf = append(a.typeBuf, held)
				continue
			}
		}
		if !ok {
			if atom.Kind() == types.KindIntersection && a.missingOnEveryPart(atom, x) {
				if loose {
					continue
				}
				if possiblyNull {
					a.report(typed(c.possiblyNull, at, x.name, x.describing(object)))
				}
				if !unchecked {
					a.report(member(c.missing, x.at, atom.String(), x.name))
				}
				return a.heldByOthers(a.typeBuf[mark:end], x, a.arena.Mixed(types.MixedAny), s)
			}
			if a.unknownObject(atom) {
				unknown = true
				continue
			}
			return types.Type{}
		}
		if loose && (atom.Kind() == types.KindNamed || atom.Kind() == types.KindCallable) && !a.offers(atom, x) || partly && a.refusedBy(atom, x) {
			continue
		}
		undeclared := slices.ContainsFunc(a.typeBuf[mark:end], a.unknownObject)
		quiet := unchecked || undeclared
		if quiet {
			a.quiet++
		}
		a.unionOpened = joins
		if receiver == atom {
			receiver = templateReceiver(object, atom)
		}
		if x.onObject() {
			k = a.reachedOn(k, x.name, x.finds())
		}
		t, ok := a.member(x, k, receiver)
		a.unionOpened = false
		if quiet {
			a.quiet--
		}
		if !ok && undeclared && !unchecked {
			unknown = true
			continue
		}
		if !ok {
			if possiblyNull {
				a.report(typed(c.possiblyNull, at, x.name, x.describing(object)))
			}
			held := a.heldByOthers(a.typeBuf[mark:end], x, t, s)
			if !nullsafe || held.IsNil() || !slices.ContainsFunc(a.typeBuf[mark:end], isNull) {
				return held
			}
			if x.linked {
				a.shorted = true
				return held
			}
			return a.arena.Union(held, a.arena.Null())
		}
		a.typeBuf = append(a.typeBuf, t)
	}
	if unknown && len(a.typeBuf) == end {
		return types.Type{}
	}
	if object.Benevolent() && others > 0 {
		invalid = types.Type{}
		if !nullsafe {
			nulls = 0
		}
	}
	if !invalid.IsNil() && others == 0 {
		a.report(typed(c.invalid, at, x.name, x.describing(object)))
		return types.Type{}
	}
	if !scalar.IsNil() && !object.Benevolent() {
		a.report(typed(c.possiblyInvalid, at, x.name, x.describing(object)))
	}
	if nullsafe && nulls == 0 && others > 0 && invalid.IsNil() && !object.Benevolent() {
		if on, evaluated := a.evaluation(x.object, 0); !on.doubted && !on.missable {
			issue := named(UnnecessaryNullsafe, at, object.String())
			issue.documented = evaluated && !a.neverNull(on.native)
			a.report(issue)
		}
	}
	switch {
	case nulls > 0 && nullsafe && x.linked:
		a.shorted = true
	case nulls > 0 && nullsafe:
		a.typeBuf = append(a.typeBuf, a.arena.Null())
	case nulls > 0 && others == 0:
		a.report(named(c.null, at, x.name))
	case nulls > 0 && scalar.IsNil():
		a.report(typed(c.possiblyNull, at, x.name, x.describing(object)))
	}
	return a.arena.Union(a.typeBuf[end:]...)
}

// offers tells whether the class of an object has the member that x asks for. A closure
// is called by __invoke() too, which its class does not declare.
func (a *Analyzer) offers(atom types.Type, x access) bool {
	class := token.TextClosure
	switch {
	case atom.Kind() == types.KindNamed:
		class = atom.Class()
	case atom.Kind() != types.KindCallable || atom.Form() != types.Closure:
		return false
	case x.kind.calls() && strings.EqualFold(x.name, token.TextInvoke):
		return true
	}
	k, ok := a.classNamed(class)
	return ok && a.has(k, x)
}

func (a *Analyzer) checksShapeProperty(x access) bool {
	return !x.kind.calls() && !x.guarded && a.undefinedRead != issetRead && a.strict&StrictMaybes != 0 && !a.infersAsPsalm()
}

func (a *Analyzer) unknownObject(atom types.Type) bool {
	if isIntersection(atom) {
		return anyPart(atom, a.unknownObject)
	}
	return atom.Kind() == types.KindNamed && a.undeclaredClass(atom.Class())
}

func (a *Analyzer) heldByOthers(atoms []types.Type, x access, missing types.Type, s *scope) types.Type {
	switch {
	case missing.IsNil() || len(atoms) == 1:
		return missing
	case x.kind.calls() && a.infersAsPsalm():
		return a.arena.Mixed(types.MixedAny)
	}
	if !a.infersAsPsalm() {
		a.quiet++
		defer func() { a.quiet-- }()
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, atom := range atoms {
		if isNull(atom) || notObject(atom.Kind()) {
			continue
		}
		k, receiver, ok := a.objectClass(atom, x, s)
		if !ok {
			if isIntersection(atom) && a.missingOnEveryPart(atom, x) {
				continue
			}
			return types.Type{}
		}
		switch t, ok := a.member(x, k, receiver); {
		case ok:
			a.typeBuf = append(a.typeBuf, t)
		case t.IsNil():
			return types.Type{}
		}
	}
	if len(a.typeBuf) == mark {
		return missing
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func isIntersection(t types.Type) bool { return t.Kind() == types.KindIntersection }

func anyPart(intersection types.Type, is func(types.Type) bool) bool {
	for part := range intersection.Elems() {
		if is(part) {
			return true
		}
	}
	return false
}

func isStdClass(atom types.Type) bool {
	if isIntersection(atom) {
		return anyPart(atom, isStdClass)
	}
	return atom.Kind() == types.KindNamed && strings.EqualFold(atom.Class(), token.TextStdClass)
}

func (a *Analyzer) lackedBySome(atoms []types.Type, x access) bool {
	return slices.ContainsFunc(atoms, func(atom types.Type) bool {
		if atom.Kind() != types.KindNamed {
			return false
		}
		k, ok := a.classNamed(atom.Class())
		return ok && !a.has(k, x)
	})
}

func (a *Analyzer) refusedBySome(atoms []types.Type, x access) bool {
	if len(atoms) < 2 || len(a.hooks.refusals) == 0 {
		return false
	}
	refusing, others := false, false
	for _, atom := range atoms {
		switch {
		case isNull(atom):
		case a.refusedBy(atom, x):
			refusing = true
		default:
			others = true
		}
	}
	return refusing && others
}

func (a *Analyzer) refusedBy(atom types.Type, x access) bool {
	if atom.Kind() != types.KindNamed || x.kind != methodAccess && x.kind != methodReference {
		return false
	}
	k, ok := a.classNamed(atom.Class())
	if !ok || a.has(k, x) {
		return false
	}
	of := accessOf(k, atom, x.name)
	if _, extended := a.extensionMethod(of); extended {
		return false
	}
	return a.magicRefuses(of)
}

func (a *Analyzer) uncallableUnion(atoms []types.Type, x access) bool {
	uncallable := false
	for _, atom := range atoms {
		switch {
		case atom.Kind() == types.KindNull, atom.Kind() == types.KindObject:
		case notObject(atom.Kind()), x.kind.calls() && isStdClass(atom), atom.Kind() == types.KindCallable && atom.Form() != types.Closure:
			uncallable = true
		case atom.Kind() == types.KindNamed || atom.Kind() == types.KindEnumCase:
			if k, ok := a.classNamed(atom.Class()); !ok || a.has(k, x) {
				return false
			}
		default:
			return false
		}
	}
	return uncallable
}

func (a *Analyzer) subsumedAt(atoms []types.Type, atom types.Type) bool {
	if len(atoms) < 2 {
		return false
	}
	for _, other := range atoms {
		if a.subclassOf(atom, other) && a.check.Contains(other, atom) {
			return true
		}
	}
	return false
}

func onlyObject(atoms []types.Type) bool {
	return !slices.ContainsFunc(atoms, func(atom types.Type) bool { return !isAnyObject(atom) && !isNull(atom) })
}

func (a *Analyzer) objectClass(atom types.Type, x access, s *scope) (codex.Class, types.Type, bool) {
	if atom.Kind() == types.KindIntersection {
		var found codex.Class
		for i := range atom.Len() {
			part := boundReceiver(atom.At(i))
			if part.Kind() != types.KindNamed {
				continue
			}
			k, ok := a.knownClass(part.Class(), x, s)
			if !ok {
				continue
			}
			if found == (codex.Class{}) && (a.has(k, x) || x.kind == propertyAccess && a.enumDeclares(k, part, x.name)) {
				found = k
			}
		}
		return found, atom, found != (codex.Class{})
	}
	name := atom.Class()
	if atom.Kind() == types.KindCallable {
		name = token.TextClosure
	}
	k, ok := a.knownClass(name, x, s)
	if !ok {
		return codex.Class{}, types.Type{}, false
	}
	if atom.Kind() == types.KindEnumCase && x.kind != propertyAccess {
		return k, a.arena.Named(atom.Class(), types.Exact), true
	}
	return k, atom, true
}

func (a *Analyzer) missingOnEveryPart(intersection types.Type, x access) bool {
	for part := range intersection.Elems() {
		if part.Kind() != types.KindNamed {
			return false
		}
		k, ok := a.classNamed(part.Class())
		if !ok || open(k) {
			return false
		}
		a.quiet++
		_, found := a.member(x, k, part)
		a.quiet--
		if found || x.kind == propertyAccess && !a.lacksProperty(k) {
			return false
		}
	}
	return true
}

func (a *Analyzer) knownClass(name string, x access, s *scope) (codex.Class, bool) {
	k, ok := a.classOfAccess(name, x.at, s)
	if !ok && x.kind.calls() && !guarded(s, names.Class, name) {
		a.methodOfLaterClass(name, x.name, x.at)
	}
	return k, ok
}

func (a *Analyzer) classOfAccess(name string, at ast.Span, s *scope) (codex.Class, bool) {
	k, ok := a.classNamed(name)
	if !ok && !guarded(s, names.Class, name) {
		a.report(named(NonExistentClass, at, name))
	}
	return k, ok
}

func (a *Analyzer) methodOfLaterClass(class, method string, at ast.Span) {
	if a.infersAsPsalm() && builtins.LaterClass(a.cb.Version(), class) {
		a.report(member(NonExistentMethod, at, class, method))
	}
}

func (a *Analyzer) callMethod(k codex.Class, receiver types.Type, x access) (types.Type, bool) {
	if receiver.Kind() == types.KindCallable && strings.EqualFold(x.name, token.TextInvoke) {
		return a.callValue(receiver, x.args, x.at, subject{value: receiver}), true
	}
	kind := callKindOf[x.kind]
	look, ok := a.callableMethod(k, receiver, x.name)
	switch {
	case ok:
		a.nameCase(look.Name(), x.name, x.at)
		if !x.guarded {
			a.provenMethod(kind, k, receiver, look.Name(), x.at)
		}
		a.impure(look.Member(), k, x.args, x.at)
		return a.callLookup(methodCalled(kind, k, look, receiver, x.at), x.args), true
	case x.guarded:
		return a.foundMethod(kind, accessOf(k, receiver, x.name), x.args, x.at), true
	}
	return a.missingMethod(kind, accessOf(k, receiver, x.name), x.args, x.at)
}

func (a *Analyzer) foundMethod(kind CallKind, x MemberAccess, args []argument, at ast.Span) types.Type {
	if t, ok := a.extendedMethod(kind, x, args, at); ok {
		return t
	}
	if t, ok := a.mixinMethod(x, args, at); ok {
		return t
	}
	return a.arena.Mixed(types.MixedAny)
}

// forwardedReturn is the return type of a call that ends in a method of another
// class, as the extensions for that class know it.
func (a *Analyzer) forwardedReturn(c Call, to Callee, args []argument, at ast.Span) types.Type {
	if to == c.Callee {
		return c.Returns
	}
	k, ok := a.classNamed(to.Class)
	if !ok {
		return c.Returns
	}
	c.Callee = to
	return a.methodReturn(c, k, args, at)
}

var magicCalls = [...]string{MethodCall: token.TextCall, StaticCall: token.TextCallStatic}

func (a *Analyzer) extendedMethod(kind CallKind, x MemberAccess, args []argument, at ast.Span) (types.Type, bool) {
	if m, ok := a.extensionCalled(x); ok {
		call := missingCall(kind, x)
		call.Returns = a.callValue(m.Callable, args, at, subject{class: x.Class.Name(), name: x.Name})
		call.Returns = a.forwardedReturn(call, m.Callee, args, at)
		return a.methodHooks(call, x.Class, args, at), true
	}
	return types.Type{}, false
}

func (a *Analyzer) mixinMethod(x MemberAccess, args []argument, at ast.Span) (types.Type, bool) {
	return a.viaMixin(access{kind: methodAccess, name: x.Name, args: args, at: at}, x.Class, x.Receiver)
}

func missingCall(kind CallKind, x MemberAccess) Call {
	return Call{Kind: kind, Callee: Callee{Class: x.Class.Name(), Name: x.Name}, Receiver: x.Receiver}
}

func (a *Analyzer) missingMethod(kind CallKind, x MemberAccess, args []argument, at ast.Span) (types.Type, bool) {
	if t, ok := a.extendedMethod(kind, x, args, at); ok {
		return t, true
	}
	if t, ok := a.mixinMethod(x, args, at); ok {
		a.provenMethod(kind, x.Class, x.Receiver, x.Name, at)
		return t, true
	}
	look, t, ok := a.magicMethod(kind, x, at)
	if !ok {
		return t, false
	}
	call := missingCall(kind, x)
	call.Returns = a.expand(a.bind(a.memberType(look), nil, callee{receiver: x.Receiver, class: x.Class}))
	t = a.methodHooks(call, x.Class, args, at)
	return t, !t.IsNil()
}

func (a *Analyzer) magicMethod(kind CallKind, x MemberAccess, at ast.Span) (codex.Lookup, types.Type, bool) {
	look, found := x.Class.Method(magicCalls[kind])
	if !found {
		if open(x.Class) {
			return codex.Lookup{}, types.Type{}, false
		}
		return codex.Lookup{}, a.absentMethod(x, at), false
	}
	if len(a.hooks.refusals) > 0 && a.magicRefuses(x) {
		return codex.Lookup{}, a.absentMethod(x, at), false
	}
	a.noteCallee(Callee{Class: x.Class.Name(), Name: look.Name()})
	if a.features&FeatureReportMagicMethods != 0 && !open(x.Class) {
		a.report(member(NonExistentMagicMethod, at, x.Class.Name(), x.Name))
		return codex.Lookup{}, types.Type{}, false
	}
	return look, types.Type{}, true
}

func (a *Analyzer) absentMethod(x MemberAccess, at ast.Span) types.Type {
	a.report(member(NonExistentMethod, at, x.Class.Name(), x.Name))
	return a.arena.UnresolvedMixed()
}

func (a *Analyzer) methodReferenced(k codex.Class, receiver types.Type, x access) (types.Type, bool) {
	if look, ok := a.callableMethod(k, receiver, x.name); ok {
		if !x.guarded {
			a.provenMethod(MethodCall, k, receiver, look.Name(), x.at)
		}
		a.methodAccess(k, look, x.at)
		a.memberUsed(k, look, x.at)
		return a.closureOfMethod(declared{member: look.Member(), look: look, class: k, receiver: receiver, ok: true}), true
	}
	of := accessOf(k, receiver, x.name)
	if m, ok := a.extensionCalled(of); ok {
		return a.closureOf(m.Callable), true
	}
	if t, ok := a.viaMixin(x, k, receiver); ok {
		if !x.guarded {
			a.provenMethod(MethodCall, k, receiver, x.name, x.at)
		}
		return t, true
	}
	a.magicMethod(MethodCall, of, x.at)
	return a.firstClass(), true
}

func (a *Analyzer) callLookup(d declared, args []argument) types.Type {
	kind, k, look, receiver, at := d.kind, d.class, d.look, d.receiver, d.at
	a.noteCallee(Callee{Class: k.Name(), Name: look.Name()})
	a.methodAccess(k, look, at)
	a.memberUsed(k, look, at)
	a.deprecatedMethodCall(kind, look, receiver, args, at)
	a.deprecatedCallbacks(look.Member(), args)
	params := a.retypedParams(d, a.lookupParams(k, look), args)
	a.inferredCalled(look, params, args, at)
	returns, loose := a.returnedBy(d)
	c := callee{
		subject: subject{class: k.Name(), name: look.Name()}, params: params, returns: returns, member: look.Member(),
		receiver: receiver, class: k, extra: takesExtra(look.Member()), loose: loose,
	}
	defer a.dropBinds(len(a.keptBinds))
	t, binds := a.invoke(c, args, at)
	a.failingArguments(d, c, args, at)
	a.receiverRequired(c, look, binds, at)
	call := Call{Kind: kind, Callee: Callee{Class: k.Name(), Name: look.Name()}, Receiver: receiver, Returns: t}
	if out := look.SelfOut(a.arena); !out.IsNil() {
		a.receiverOut = a.expand(a.bind(out, binds, c))
	}
	a.selfOutHooks(call, k, args, at)
	if !a.receiverOut.IsNil() && isThisType(c.returns) {
		call.Returns = a.receiverOut
	}
	returned := a.undeclaredReturn(c.returns, a.methodHooks(call, k, args, at))
	a.returnedNatively(c, args, returned, binds)
	return returned
}

func (a *Analyzer) methodHooks(c Call, k codex.Class, args []argument, at ast.Span) types.Type {
	c.Returns = a.methodReturn(c, k, args, at)
	a.parameterOutHooks(c, k, args, at)
	a.checkCall(c, k, args, at)
	return c.Returns
}

func (a *Analyzer) methodReturn(c Call, k codex.Class, args []argument, at ast.Span) types.Type {
	h := &a.hooks
	if h.returns.methods == nil {
		return c.Returns
	}
	mark := len(h.matched)
	defer func() { h.matched = h.matched[:mark] }()
	h.matched = h.returns.appendMatching(h.matched, k, h.lowered(c.Callee.Name))
	if len(h.matched) == mark {
		return c.Returns
	}
	return a.dynamicReturn(h.matched[mark:], c, args, at)
}

func (a *Analyzer) selfOutHooks(c Call, k codex.Class, args []argument, at ast.Span) {
	h := &a.hooks
	if h.selfOuts.methods == nil {
		return
	}
	mark := len(h.outs)
	defer func() { h.outs = h.outs[:mark] }()
	h.outs = h.selfOuts.appendMatching(h.outs, k, h.lowered(c.Callee.Name))
	if len(h.outs) == mark {
		return
	}
	c = a.hookCall(c, args, at)
	defer a.dropCall(c)
	for _, e := range h.outs[mark:] {
		if t, ok := e.SelfOut(c); ok {
			a.receiverOut = t
			return
		}
	}
}

func (a *Analyzer) methodDeclared(kind CallKind, object types.Type, name string, at ast.Span) declared {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(object, a.typeBuf)
	for _, atom := range a.typeBuf[mark:] {
		if atom.Kind() == types.KindIntersection {
			a.typeBuf = slices.AppendSeq(a.typeBuf, atom.Elems())
		}
	}
	first := declared{name: name, at: at, kind: kind}
	for _, atom := range a.typeBuf[mark:] {
		class := atom.Class()
		if atom.Kind() == types.KindCallable && atom.Form() == types.Closure {
			class = token.TextClosure
		} else if atom.Kind() != types.KindNamed {
			continue
		}
		k, ok := a.classNamed(class)
		if !ok {
			continue
		}
		if kind == MethodCall {
			k = a.reachedOn(k, name, codex.Class.Method)
		}
		d := a.declaredMethod(kind, k, atom, name, at)
		if d.ok {
			return d
		}
		if first.class == (codex.Class{}) {
			first = d
		}
	}
	return first
}

func open(k codex.Class) bool { return k.Decl().Kind() == symbols.Trait }

func (a *Analyzer) staticCall(c ast.StaticCall, s *scope) types.Type {
	defer a.leaveCall(a.enterCall(ast.Expr{}, s))
	if t, ok := a.parentHookCall(c, s); ok {
		return t
	}
	target, ok := a.classAccessed(c.Class(), s)
	lost := a.flow.mixed.lost
	a.flow.mixed.lost = lost || a.leavesUnread(c.Expr(), s)
	defer func() { a.flow.mixed.lost = lost }()
	a.deprecatedClass(target, c.Class())
	a.traitAccessed(target, c.Class())
	name, named := codex.MemberName(c.Name(), a.src.Text)
	if !a.checksMethodExists(c.Class(), name) {
		a.stringAsClass(target.source, c.Class().Span())
	} else if !target.source.IsNil() && a.anyOf(target.source, plainText) {
		a.memberOfUnknownClass(a.arena.ClassString(types.AnyClass, types.Type{}), name, c.Span())
	}
	if !named {
		constant := constantNames(a.dynamicMethod(c.Name(), c.Args(), s))
		a.provenName(constant, c.Name(), accessedMethod)
		switch {
		case constant.IsUnion() && ok && target.receiver.NumAtoms() == 1:
			return a.staticCallNamed(c, target, constant, s)
		case constant.NumAtoms() == 1:
			name, named = constant.Literal(), true
		}
	}
	if named && target.several() {
		return a.staticCallOnObjects(c, target, name, s)
	}
	if !ok || !named {
		if named {
			a.memberOfUnknownClass(target.source, name, c.Span())
			if !a.methodGuarded(c.Class(), name, s) {
				a.memberOfAnyObject(staticMethodAccess, target.source, name, c.Span())
			}
			a.staticAccessOnOther(staticMethodAccess, name, target, c.Span())
		}
		if missing, written := codex.ClassOf(c.Class(), a.src); named && written && !ok && !guarded(s, names.Class, missing.Name) {
			a.methodOfLaterClass(missing.Name, name, c.Span())
		}
		if ok {
			a.noteComputedOn(UseCall, target, ok)
		} else {
			a.noteUnknown(UseCall, a.doubtOfClass(c.Class(), name))
		}
		a.unknownCallee(c.Span())
		a.args(c.Args(), s)
		return types.Type{}
	}
	receiver, k := target.receiver, target.class
	forwarding := target.late == types.Exact && a.withinHierarchyOf(k)
	keyword := codex.ClassKeyword(c.Class(), a.src.Text)
	if forwarding && keyword {
		receiver = a.arena.Named(a.src.In.Self, types.Static)
		if own, ok := a.classNamed(a.src.In.Self); ok {
			receiver = a.ownType(own, types.Static)
		}
	}
	this, onThis := s.get(token.TextThis)
	onThis = onThis && forwarding
	if onThis && (keyword || !staticMethod(k, name)) {
		receiver = this.typ
	}
	d := a.declaredMethod(StaticCall, k, receiver, name, c.Span())
	look, found := d.look, d.ok
	if found {
		a.nameCase(look.Name(), name, c.Span())
		a.privateThroughStatic(c.Class(), k, look, c.Span())
	}
	ref, ok := codex.ClassOf(c.Class(), a.src)
	d.exact = found && ok && (ref.Late == types.Exact || runsExactly(d))
	a.constructorCalledStatically(c, name, target)
	a.noteCall(c.Expr(), d)
	args := a.arguments(c.Args(), s, d)
	a.calledThrows(c.Expr(), d, args)
	a.collectCall(c.Expr(), []declared{d}, args, s)
	defer a.dropArguments(args)
	if !c.Args().RestPlaceholder() {
		a.argumentsWritten(d, args, s)
		a.provenSettling(d, c.Span())
	}
	a.pureCalled(c.Expr(), d, args)
	if !target.classString {
		a.unusedResult(c.Expr(), d, args, s)
	}
	defer a.leaveCallee(a.enterCallee(c.ID()))
	if !found {
		a.unknownCallee(c.Span())
		x := accessOf(k, receiver, name)
		if c.Args().RestPlaceholder() {
			if m, ok := a.extensionCalled(x); ok {
				return a.closureOf(m.Callable)
			}
		} else {
			a.unnamedStaticRuns(k, onThis, name, c.Span())
			a.unnamedStaticWrites(k, onThis, s)
		}
		if a.methodGuarded(c.Class(), name, s) {
			return a.foundMethod(StaticCall, x, args, c.Span())
		}
		t, _ := a.missingMethod(StaticCall, x, args, c.Span())
		return t
	}
	if !a.methodGuarded(c.Class(), name, s) {
		a.provenMethod(StaticCall, k, receiver, look.Name(), c.Span())
	}
	a.staticAccess(k, look, c.Span(), s)
	if a.abstractCalled(c.Class(), k, look, c.Span(), s) {
		outer := a.silence(codes(InaccessibleMethod))
		defer func() { a.silent = outer }()
	}
	if c.Args().RestPlaceholder() {
		a.noteCallee(Callee{Class: k.Name(), Name: look.Name()})
		d := declared{member: look.Member(), look: look, class: k, receiver: receiver, at: c.Span(), ok: true}
		a.callableKeeping(d, c.Span())
		return a.closureOfMethod(d)
	}
	a.impure(look.Member(), k, args, c.Span())
	t := a.callLookup(d, args)
	if closure, ok := a.closureFromCallable(k, look, args); ok {
		t = closure
	}
	if d.exact {
		t = a.exactReturn(c.Expr(), d, t)
	}
	if onThis {
		a.objectMayThrow(token.TextThis, d, a.takeAtMost(c.ID()), s)
		defer func() { a.flow.escaped = c.ID() }()
		held := slices.Clone(s.setters)
		a.calledOnThis(d, target.late == types.Static, s)
		if a.rec != nil {
			s.setters = a.settersKept(held, token.TextThis, d)
			a.setterCalled(token.TextThis, d, args, s)
		}
		a.fluent = a.fluentReturned(c.Expr(), fluentCall{object: token.TextThis, certain: true}, d, t)
	}
	t = a.recalled(c.Expr(), d, t, s)
	a.staticStateWritten(k, look, s)
	return t
}

func (a *Analyzer) staticCallNamed(c ast.StaticCall, target classTarget, named types.Type, s *scope) types.Type {
	k, receiver := target.class, target.receiver
	args := a.arguments(c.Args(), s, a.declaredMethod(StaticCall, k, receiver, named.Atom(0).Literal(), c.Span()))
	defer a.dropArguments(args)
	defer a.leaveCallee(a.enterCallee(c.ID()))
	a.unknownCallee(c.Span())
	if c.Args().RestPlaceholder() {
		return a.firstClass()
	}
	return a.eachName(named, func(name string) types.Type {
		look, found := k.Method(name)
		if !found {
			t, _ := a.missingMethod(StaticCall, accessOf(k, receiver, name), args, c.Span())
			return t
		}
		a.provenMethod(StaticCall, k, receiver, look.Name(), c.Span())
		a.staticAccess(k, look, c.Span(), s)
		a.impure(look.Member(), k, args, c.Span())
		return a.callLookup(methodCalled(StaticCall, k, look, receiver, c.Span()), args)
	})
}

func staticMethod(k codex.Class, name string) bool {
	look, ok := k.Method(name)
	return ok && look.Member().Flags()&symbols.Static != 0
}

func (a *Analyzer) staticCallOnObjects(c ast.StaticCall, target classTarget, name string, s *scope) types.Type {
	objects := target.receiver
	d := a.methodDeclared(StaticCall, objects, name, c.Span())
	a.noteCall(c.Expr(), d)
	args := a.arguments(c.Args(), s, d)
	a.calledThrows(c.Expr(), d, args)
	defer a.dropArguments(args)
	mark := len(a.targetBuf)
	defer func() { a.targetBuf = a.targetBuf[:mark] }()
	nullable, resolved := a.receiverMethods(StaticCall, objects, name)
	methods := a.targetBuf[mark:]
	if !resolved || nullable {
		methods = nil
	}
	a.collectCall(c.Expr(), methods, args, s)
	if len(methods) > 0 && !target.classString && a.purePerReceiver(methods, args) {
		a.unusedResult(c.Expr(), d, args, s)
	}
	defer a.leaveCallee(a.enterCallee(c.ID()))
	if c.Args().RestPlaceholder() {
		for _, method := range a.targetBuf[mark:] {
			a.noteCallee(Callee{Class: method.class.Name(), Name: method.look.Name()})
			a.callableKeeping(method, method.at)
		}
		return a.firstClass()
	}
	if d.ok {
		a.staticAccess(d.class, d.look, c.Span(), s)
	}
	if target.classString && a.without(objects, types.KindNull).IsUnion() {
		outer := a.silence(argumentListCodes)
		defer func() { a.silent = outer }()
	}
	return a.onObjects(objects, false, c.Span(), access{kind: staticMethodAccess, name: name, args: args, at: c.Span(), described: target.source, guarded: a.methodGuarded(c.Class(), name, s)}, s)
}

func (a *Analyzer) staticAccessOnOther(kind accessKind, name string, target classTarget, at ast.Span) {
	source := target.source
	if !target.receiver.IsNil() || source.IsNil() {
		return
	}
	if isUnknown(source) {
		if !a.uncheckedMixed(source) {
			a.report(typed(accessCodesOf[kind].mixed, at, name, source))
		}
		return
	}
	checked := source
	if a.strict&StrictNulls == 0 && !a.allOf(source, isNull) {
		checked = withoutNull(a.arena, source)
	}
	if source.Benevolent() || a.allOf(checked, stringLike) {
		return
	}
	classes, scalars := 0, 0
	for atom := range checked.Atoms() {
		switch {
		case isNull(atom):
		case isObject(atom) || isClassString(atom):
			classes++
		case notObject(atom.Kind()):
			scalars++
		default:
			return
		}
	}
	c := accessCodesOf[kind]
	switch {
	case classes == 0:
		a.report(typed(c.invalid, at, name, checked))
	case scalars > 0:
		a.report(typed(c.possiblyInvalid, at, name, checked))
	}
}

func (a *Analyzer) withinHierarchyOf(k codex.Class) bool {
	if a.src.In.Self == token.TextNone {
		return false
	}
	self, ok := a.classNamed(a.src.In.Self)
	return ok && self.Extends(k.Name())
}

func (a *Analyzer) closureOf(callable types.Type) types.Type {
	if callable.Kind() != types.KindCallable || !callable.HasSignature() {
		if a.infersAsPsalm() || a.allOf(callable, onlyClosure) {
			return a.firstClass()
		}
		return a.arena.Callable(types.CallableSpec{
			Form: types.Closure, Signature: true,
			Params: []types.Type{a.arena.Param(types.ParamSpec{Type: a.arena.Mixed(types.MixedAny), Variadic: true})},
			Return: a.arena.Mixed(types.MixedAny),
		})
	}
	return a.withElems(callable, func(params []types.Type) types.Type {
		origin, _ := callable.Origin()
		return a.arena.Callable(types.CallableSpec{Form: types.Closure, Purity: callable.Purity(), Signature: true, Params: params, Return: callable.Return(), Origin: origin})
	})
}

func (a *Analyzer) closureFromCallable(k codex.Class, look codex.Lookup, args []argument) (types.Type, bool) {
	if len(args) != 1 || args[0].unpack || !strings.EqualFold(k.Name(), token.TextClosure) || !strings.EqualFold(look.Name(), methodFromCallable) || args[0].typ.IsNil() {
		return types.Type{}, false
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range args[0].typ.Atoms() {
		closure, ok := a.closureOfCallable(atom)
		if !ok {
			closure = a.closureOf(atom)
		}
		a.typeBuf = append(a.typeBuf, closure)
	}
	return a.arena.Union(a.typeBuf[mark:]...), true
}

func (a *Analyzer) closureOfCallable(atom types.Type) (types.Type, bool) {
	if atom.Kind() == types.KindCallable {
		return a.closureOf(atom), atom.HasSignature() || !onlyClosure(atom)
	}
	c, ok := a.namedCallee(atom)
	if !ok {
		return types.Type{}, false
	}
	return a.calleeCallable(c, types.CallableSpec{Form: types.Closure, Origin: c.origin()}), true
}

func (a *Analyzer) closureFrom(origin types.CallableOrigin, params []parameter, returns types.Type) types.Type {
	return a.callableFrom(types.CallableSpec{Form: types.Closure, Origin: origin}, params, returns)
}

func (a *Analyzer) callableFrom(spec types.CallableSpec, params []parameter, returns types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	returns = a.branches(returns)
	for _, p := range params {
		a.ownTemplates(spec.Origin, p.typ, mark)
	}
	a.ownTemplates(spec.Origin, returns, mark)
	from := len(a.typeBuf)
	for _, p := range params {
		a.typeBuf = append(a.typeBuf, a.arena.Param(types.ParamSpec{
			Type: a.orMixed(a.unboundBut(a.typeBuf[mark:from], p.typ)), Name: p.name, ByRef: p.flags&symbols.ByRef != 0,
			Variadic: p.flags&symbols.Variadic != 0, Optional: p.flags&(symbols.Optional|symbols.Variadic) == symbols.Optional,
		}))
	}
	spec.Signature, spec.Templates, spec.Params, spec.Return = true, a.typeBuf[mark:from], a.typeBuf[from:], a.orMixed(a.unboundBut(a.typeBuf[mark:from], returns))
	return a.arena.Callable(spec)
}

func (a *Analyzer) ownTemplates(origin types.CallableOrigin, t types.Type, mark int) {
	if t.IsNil() || !types.HasTemplate(t) {
		return
	}
	t.Walk(func(atom types.Type) bool {
		if isTemplate(atom) && origin.Declares(atom) && !amongTemplates(a.typeBuf[mark:], atom) {
			a.typeBuf = append(a.typeBuf, atom)
		}
		return !isTemplate(atom)
	})
}

func amongTemplates(templates []types.Type, template types.Type) bool {
	return slices.ContainsFunc(templates, func(own types.Type) bool { return sameTemplate(own, template) })
}

func (a *Analyzer) unbound(t types.Type) types.Type { return a.unboundBut(nil, t) }

func (a *Analyzer) unboundBut(kept []types.Type, t types.Type) types.Type {
	if t.IsNil() || !types.HasTemplate(t) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if !isTemplate(atom) {
			return types.Type{}, false
		}
		if amongTemplates(kept, atom) {
			return atom, true
		}
		return a.orMixed(atom.Bound()), true
	})
}

func genericCallable(t types.Type) bool {
	return t.Kind() == types.KindCallable && t.NumTemplates() > 0
}

// namedGeneric gives the callable that a name or an object stands for where a parameter calls it
// and it has templates of its own, which are bound by what it is called with there.
func (a *Analyzer) namedGeneric(param, given types.Type) (types.Type, bool) {
	if _, called := signatureOf(param); !called || given.IsNil() || given.Kind() == types.KindCallable {
		return types.Type{}, false
	}
	if c, ok := a.namedCallee(given); !ok || c.member.NumTemplates() == 0 {
		return types.Type{}, false
	}
	callable, ok := a.closureOfCallable(given)
	return callable, ok && genericCallable(callable)
}

func (a *Analyzer) calledAs(callable, want types.Type) types.Type {
	reserved := len(a.bindBuf)
	defer func() { a.bindBuf = a.bindBuf[:reserved] }()
	binds := a.reserveBinds()
	if expected, ok := signatureOf(want); ok {
		for i := range min(expected.Len(), callable.Len()) {
			a.infer(callable.At(i).ParamType(), a.unwrapped(a.expand(expected.At(i).ParamType())), &binds)
		}
	}
	c := callee{callable: callable}
	value := func(t types.Type) types.Type { return a.substitute(t, binds, c, produced) }
	return a.arena.Instantiate(callable, value)
}

func (a *Analyzer) firstClass() types.Type {
	return a.arena.Callable(types.CallableSpec{Form: types.Closure})
}

func (a *Analyzer) propertyFetch(p ast.PropertyFetch, s *scope) types.Type {
	link := a.enterLink()
	object := a.propertyOwner(p, s)
	return a.leaveLink(link, a.propertyFetchOn(p, object, link.linked, s))
}

// heldRead tells what there is to tell of reading a property whose value is known from before.
func (a *Analyzer) heldRead(object types.Type, name string, at ast.Span) {
	a.provenRead(object, name, at)
	if !a.reports(usageCodes) {
		return
	}
	for atom := range object.Atoms() {
		if k, ok := a.classNamed(atom.Class()); ok {
			if look, ok := a.reachedProperty(k, name, token.TextGet); ok {
				a.memberUsed(k, look, at)
			}
		}
	}
}

func (a *Analyzer) propertyOwner(p ast.PropertyFetch, s *scope) types.Type {
	if a.undefinedRead != unsetRead {
		return a.receiver(p.Object(), s)
	}
	defer a.leaveUndefinedRead(a.enterUnset(p.Expr()))
	return a.receiver(p.Object(), s)
}

func (a *Analyzer) propertyFetchOn(p ast.PropertyFetch, object types.Type, linked bool, s *scope) types.Type {
	if key, ok := a.fetchedPath(p, object); ok {
		if t, ok := a.heldAt(key, s); ok {
			if name, ok := codex.PropertyName(p, a.src.Text); ok && (p.Nullsafe() || !a.allOf(object, isObject)) {
				outer, sourced := a.silence(undeclaredCodes), a.takeSourced()
				a.fetchNamed(p, object, name, false, s)
				a.silent, a.sourced = outer, sourced
			} else if ok {
				a.stopsAtUndeclared(object, p.Span(), s)
				a.heldRead(object, name, p.Name().Span())
			} else {
				a.dynamicPropertyNamed(p, object, a.dynamicProperty(p.Name(), s))
				a.namelessFetch(p, object)
			}
			return t
		}
	}
	defer a.leaveSources(a.enterSources())
	if p.Nullsafe() && a.anyOf(object, isNull) {
		defer a.leaveUndefinedRead(a.leaveReadChain())
	}
	name, named := codex.PropertyName(p, a.src.Text)
	if a.mayHoldUndeclared(object) || named && a.copiesProperty(p.Object(), name, s) {
		outer := a.silence(undeclaredCodes)
		defer func() { a.silent = outer }()
	}
	if named {
		if held, ok := a.memberHeld(p.Object(), name, s); ok {
			a.stopsAtUndeclared(object, p.Span(), s)
			a.heldRead(object, name, p.Name().Span())
			return held
		}
		return a.fetchNamed(p, object, name, linked, s)
	}
	dynamic := a.dynamicProperty(p.Name(), s)
	a.dynamicPropertyNamed(p, object, dynamic)
	names := constantNames(dynamic)
	a.provenName(names, p.Name(), accessedProperty)
	if names.IsNil() || a.unreadQuoted(p.Name(), object) || !a.findsByName(object) {
		a.namelessFetch(p, object)
		return a.arena.Mixed(types.MixedAny)
	}
	return a.eachName(names, func(name string) types.Type {
		if held, ok := a.memberHeld(p.Object(), name, s); ok {
			return held
		}
		return a.fetchNamed(p, object, name, linked, s)
	})
}

// findsByName tells whether a property named at run time is looked for. Psalm does not do so
// on an object of which nothing else is known, and follows no isset() of such a property.
func (a *Analyzer) findsByName(object types.Type) bool {
	return !a.infersAsPsalm() || !a.allOf(object, func(atom types.Type) bool { return isNull(atom) || atom.Kind() == types.KindObject })
}

// unreadQuoted tells whether what a name gives is unknown as it needs its quotes. For Psalm it
// is, but in XML, where every name is an element.
func (a *Analyzer) unreadQuoted(name ast.Expr, object types.Type) bool {
	return a.infersAsPsalm() && name.Kind() == ast.KindLiteral && !a.anyOf(object, a.holdsXML)
}

func (a *Analyzer) namelessCall(m ast.MethodCall, held types.Type, s *scope) {
	if !a.checksNameless(m.Object(), held) || !isUnknown(a.openly(held)) && held.Kind() != types.KindObject || a.methodGuarded(m.Object(), token.TextNone, s) {
		return
	}
	at := ast.Span{Start: m.Object().Span().Start, End: m.Name().Span().End}
	a.report(typed(MixedMethodCall, at, m.Name().Span().Text(a.src.Text), held))
}

func (a *Analyzer) namelessFetch(p ast.PropertyFetch, held types.Type) {
	if a.checksNameless(p.Object(), held) && isUnknown(a.openly(held)) {
		a.report(typed(MixedPropertyAccess, p.Span(), strings.TrimPrefix(p.Name().Span().Text(a.src.Text), token.TextVariablePrefix), held))
	}
}

func (a *Analyzer) checksNameless(object ast.Expr, held types.Type) bool {
	return a.infersAsPsalm() && !a.uncheckedMixed(held) && !isThis(object, a.src.Text)
}

// fetchNamed reads a property by its name. PHP gives an empty element for a child that an XML
// element does not have, and null for what is read from that one.
func (a *Analyzer) fetchNamed(p ast.PropertyFetch, object types.Type, name string, linked bool, s *scope) types.Type {
	child := a.onObjects(object, p.Nullsafe(), p.Span(), access{kind: propertyAccess, name: name, at: p.Span(), object: p.Object(), linked: linked}, s)
	if !a.mayBeMissing(p.Object(), object) || a.undefinedRead != definedRead || a.leadsToWrite(p) {
		return child
	}
	return a.failing(child)
}

// mayBeMissing tells whether an XML element is one that its parent may not have. What children()
// and attributes() give is there for every element that is, which only a proof asks for.
func (a *Analyzer) mayBeMissing(element ast.Expr, held types.Type) bool {
	return (element.Kind() == ast.KindPropertyFetch || a.strict&StrictBuiltins != 0) &&
		held.Benevolent() && a.anyOf(held, isNull) && a.anyOf(held, a.holdsXML)
}

// leadsToWrite tells whether a property is read on the way to what is written.
func (a *Analyzer) leadsToWrite(p ast.PropertyFetch) bool {
	if a.pursued.IsNil() {
		return false
	}
	read, written := p.Span(), a.pursued.Span()
	return read.Start == written.Start && read.End <= written.End
}

func (a *Analyzer) extensionProperty(x MemberAccess) (types.Type, bool) {
	t, ok := a.askProperty(x)
	a.asked(twinAsk{kind: askedProperty, of: x, gives: t, ok: ok})
	return t, ok
}

func (a *Analyzer) askProperty(x MemberAccess) (types.Type, bool) {
	for _, e := range a.hooks.properties {
		if t, ok := e.Property(a.arena, x); ok {
			return t, true
		}
	}
	return types.Type{}, false
}

func (a *Analyzer) property(k codex.Class, receiver types.Type, name string, at ast.Span) (types.Type, bool) {
	a.sources.resolved++
	look, ok := a.reachedProperty(k, name, token.TextGet)
	if ok && look.Member().Origin() != codex.Declared && look.Member().DocType().Kind() == types.KindMixed {
		if t, ok := a.extensionProperty(accessOf(k, receiver, name)); ok {
			return t, true
		}
	}
	if ok {
		a.staticPropertyRead(k, look)
		a.propertyRead(k, look, at)
		a.readHook(look.Member(), at)
		if a.mayRunHook(look, getHook) {
			a.throwingEffect()
		}
		a.memberUsed(k, look, at)
		a.declareSource(a.boundNative(look.Native(a.arena), nil, callee{receiver: receiver, class: k}))
		return a.refinedProperty(accessOf(k, receiver, name), a.shapedProperty(receiver, name, a.orMixed(a.heldBy(k, look, receiver)))), true
	}
	if t, ok := a.enumProperty(k, receiver, name); ok {
		return t, true
	}
	if t, ok := a.extensionProperty(accessOf(k, receiver, name)); ok {
		return t, true
	}
	if t, ok := a.viaMixin(access{kind: propertyAccess, name: name, at: at}, k, receiver); ok {
		a.provenProperty(k, receiver, name, at)
		return t, true
	}
	if open(k) {
		return types.Type{}, false
	}
	if get, magic := k.Method(token.TextGet); magic {
		a.magicProperty(k, name, at)
		if a.fn.effects != nil && a.writesThrough(k, token.TextGet) {
			a.impureAt()
		}
		if t := a.boundNative(get.Type(a.arena), nil, callee{receiver: receiver, class: k}); !isUnknown(t) && t.Kind() != types.KindVoid {
			return t, true
		}
		return types.Type{}, false
	}
	if a.lacksProperty(k) {
		a.report(member(NonExistentProperty, at, k.Name(), name))
		a.fetchesUndeclared(undeclaredFetch{k, name, at})
		return a.arena.UnresolvedMixed(), false
	}
	return a.arena.Mixed(types.MixedAny), false
}

func (a *Analyzer) fetchedPath(p ast.PropertyFetch, object types.Type) (string, bool) {
	if !p.Nullsafe() || a.anyOf(object, isNull) || !steady(p.Expr()) {
		return a.pathOf(p.Expr())
	}
	return a.pathKey(p.Expr()), true
}

func (a *Analyzer) mayHoldUndeclared(object types.Type) bool {
	return a.undefinedRead == issetRead && object.IsUnion() && a.features&FeatureReportDynamicProperties == 0 && a.anyOf(object, func(atom types.Type) bool {
		return atom.Kind() == types.KindNamed && !a.cb.Final(atom.Class())
	})
}

func (a *Analyzer) magicProperty(k codex.Class, name string, at ast.Span) {
	if _, hidden := k.Property(name); hidden {
		return
	}
	if a.features&FeatureReportMagicProperties == 0 || k.Extends(token.TextStdClass) || a.features&FeatureReportDynamicProperties == 0 && a.undeclaredHandled(k) {
		return
	}
	a.report(member(NonExistentMagicProperty, at, k.Name(), name))
}

// undeclaredHandled tells whether a class takes care itself of a property that it does not
// declare where the code only asks whether it is set or unsets it.
func (a *Analyzer) undeclaredHandled(k codex.Class) bool {
	switch a.undefinedRead {
	case issetRead:
		return true
	case unsetPropertyRead:
		_, unsets := k.Method(token.TextUnsetMethod)
		return unsets
	}
	return false
}

func (a *Analyzer) lacksProperty(k codex.Class) bool {
	return !k.Extends(token.TextStdClass) && (a.features&FeatureReportDynamicProperties != 0 || !a.mayBeAbsent(k.Decl()))
}

func (a *Analyzer) xmlChild(k codex.Class, name string) (types.Type, bool) {
	if !k.Extends(token.TextSimpleXMLElement) {
		return types.Type{}, false
	}
	if _, declared := k.Property(name); declared {
		return types.Type{}, false
	}
	return a.arena.Benevolent(a.arena.Named(k.Name(), types.Exact), a.arena.Null()), true
}

// xmlOffset gives an attribute or a sibling of an element, of which PHP makes the
// class of the element. It gives null for one that is not there.
func (a *Analyzer) xmlOffset(atom types.Type) (types.Type, bool) {
	if !a.holdsXML(atom) {
		return types.Type{}, false
	}
	return a.arena.Named(atom.Class(), types.Exact), true
}

func (a *Analyzer) shapedProperty(receiver types.Type, name string, declared types.Type) types.Type {
	if held := shapeProperty(receiver, name); !held.IsNil() {
		return a.check.Intersect(a.arena, declared, held)
	}
	return declared
}

func objectShapeItem(shape types.Type, name string) (types.Type, bool) {
	for item := range shape.Elems() {
		if key, ok := item.Key().StringValue(); ok && key == name {
			return item, true
		}
	}
	return types.Type{}, false
}

func shapeProperty(object types.Type, name string) types.Type {
	switch object.Kind() {
	case types.KindIntersection:
		for part := range object.Elems() {
			if held := shapeProperty(part, name); !held.IsNil() {
				return held
			}
		}
	case types.KindObjectShape:
		if item, ok := objectShapeItem(object, name); ok {
			return item.Value()
		}
	}
	return types.Type{}
}

func (a *Analyzer) refinedProperty(x MemberAccess, declared types.Type) types.Type {
	t, ok := a.askPropertyType(x, declared)
	a.asked(twinAsk{kind: askedPropertyType, of: x, declared: declared, gives: t, ok: ok})
	if !ok {
		return declared
	}
	return t
}

func (a *Analyzer) askPropertyType(x MemberAccess, declared types.Type) (types.Type, bool) {
	for _, e := range a.hooks.propertyTypes {
		if t, ok := e.PropertyType(a.arena, x, declared); ok {
			return t, true
		}
	}
	return types.Type{}, false
}

func (a *Analyzer) propertyType(k codex.Class, look codex.Lookup, receiver types.Type) types.Type {
	return a.expand(a.bind(a.memberType(look), nil, callee{receiver: receiver, class: k}))
}

// sharedPropertyType is what a property holds in an object that is of several
// classes at once: what each of them declares.
func (a *Analyzer) sharedPropertyType(k codex.Class, look codex.Lookup, receiver types.Type) types.Type {
	t := a.propertyType(k, look, receiver)
	if receiver.Kind() != types.KindIntersection {
		return t
	}
	for part := range receiver.Elems() {
		if part.Kind() != types.KindNamed {
			continue
		}
		other, ok := a.classNamed(part.Class())
		if !ok || other.Name() == k.Name() {
			continue
		}
		if own, ok := other.Property(look.Name()); ok {
			if both := a.check.Intersect(a.arena, t, a.propertyType(other, own, part)); both.Kind() != types.KindNever {
				t = both
			}
		}
	}
	return t
}

// heldBy is what a property holds as code reads it: what is declared of it, or
// what the class writes to it.
func (a *Analyzer) heldBy(k codex.Class, look codex.Lookup, receiver types.Type) types.Type {
	if t := a.unwrapped(a.sharedPropertyType(k, look, receiver)); !t.IsNil() {
		return t
	}
	return a.inferredProperty(look)
}

func (a *Analyzer) settableType(k codex.Class, look codex.Lookup, receiver, declared types.Type) types.Type {
	if a.fn.inClass && a.fn.hooked == look.Name() && a.fn.class.Name() == k.Name() {
		return declared
	}
	return a.setHookType(k, look, receiver, declared)
}

func (a *Analyzer) setHookValue(k codex.Class, look codex.Lookup, receiver, declared types.Type) valued {
	c, native := callee{receiver: receiver, class: k}, look.Native(a.arena)
	if look.Member().NumParams() > 0 && !look.Member().Param(0).Native().IsNil() {
		native = look.InClass(a.arena, look.Member().Param(0).Native())
	}
	return normalized(a.setHookType(k, look, receiver, declared), a.boundNative(native, nil, c))
}

func (a *Analyzer) setHookType(k codex.Class, look codex.Lookup, receiver, declared types.Type) types.Type {
	t := a.memberParamType(look, 0)
	switch {
	case t.IsNil():
		return declared
	case look.Member().Param(0).DocType().IsNil():
		return a.hookAccepts(a.expand(t), declared)
	}
	return a.bind(t, nil, callee{receiver: receiver, class: k})
}

func (a *Analyzer) viaMixin(x access, k codex.Class, receiver types.Type) (types.Type, bool) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.mixins(k, receiver, a.typeBuf)
	missing := false
	for _, mixin := range a.typeBuf[mark:] {
		for i := range mixin.NumAtoms() {
			atom := mixin.Atom(i)
			if isTemplate(atom) {
				atom = a.expand(atom.Bound())
			}
			if isUnknown(atom) {
				return types.Type{}, true
			}
			if atom.Kind() != types.KindNamed {
				continue
			}
			m, ok := a.classNamed(atom.Class())
			if !ok {
				missing = true
				continue
			}
			if a.has(m, x) {
				if missing {
					return a.arena.UnresolvedMixed(), true
				}
				return a.member(x, m, atom)
			}
		}
	}
	return types.Type{}, false
}

func (a *Analyzer) mixins(k codex.Class, receiver types.Type, out []types.Type) []types.Type {
	own := ownPart(receiver, k)
	for t := range k.Decl().Mixins() {
		out = append(out, a.expand(a.bind(t, nil, callee{receiver: own, class: k})))
	}
	if own.Kind() != types.KindNamed {
		return out
	}
	for ancestor := range k.Ancestors() {
		for t := range ancestor.Mixins() {
			p, ok := a.classNamed(ancestor.Name())
			lifted, lifts := a.cb.Lift(a.arena, own, ancestor.Name())
			if !ok || !lifts {
				continue
			}
			bound := a.arena.Map(t, func(atom types.Type) (types.Type, bool) { return p.Bind(a.arena, lifted, atom) })
			out = append(out, a.expand(a.bind(bound, nil, callee{receiver: own})))
		}
	}
	return out
}

func (a *Analyzer) writeProperty(k codex.Class, receiver types.Type, x access) (types.Type, bool) {
	look, ok := a.reachedProperty(k, x.name, token.TextSet)
	if !ok {
		a.widths.unknown = true
		if child, ok := a.xmlChild(k, x.name); ok {
			a.assignable(k, a.arena.Union(child, a.arena.Scalar()), x)
			return child, true
		}
		if _, magic := k.Method(token.TextSet); magic {
			a.magicProperty(k, x.name, x.at)
			return types.Type{}, false
		}
		if t, ok := a.enumProperty(k, receiver, x.name); ok {
			a.report(member(UnwritableProperty, x.at, k.Name(), x.name))
			return t, true
		}
		if !a.mayBeBound(x.object) {
			a.createsProperty(undeclaredFetch{k, x.name, x.at})
		}
		return a.property(k, receiver, x.name, x.at)
	}
	if width := a.widths.find(k, x.name); width != nil {
		width.assigned = append(width.assigned, x.value)
	}
	a.noteUse(UseWrite, k.Name(), look.Name())
	writable := a.propertyWritable(k, look, x.at)
	a.memberUsed(k, look, x.at)
	a.hookThrows(look.Member(), setHook, x.at)
	if writable && x.kind != propertyReplace {
		a.readonlyWrite(k, look, receiver, x.at)
	}
	a.sources.resolved++
	a.declareSource(a.boundNative(look.Native(a.arena), nil, callee{receiver: receiver, class: k}))
	declared := a.propertyType(k, look, receiver)
	settable := a.settableType(k, look, receiver, declared)
	a.sentTo(settable, x.value)
	a.assignable(k, settable, x)
	return declared, true
}

func (a *Analyzer) assignProperty(p ast.PropertyFetch, value valued, s *scope) {
	defer a.leavesUse(a.entersUse(p.ID()))
	object := a.expr(p.Object(), s)
	a.widths.unknown = a.widths.unknown || a.anyOf(object, mayLackProperty)
	outer := a.silent
	if a.pathHeldIn(p.Expr(), s) {
		outer = a.silence(undeclaredCodes)
	}
	defer func() { a.silent = outer }()
	var t types.Type
	sources := a.enterSources()
	written := func(name string) types.Type {
		t := a.onObjects(object, p.Nullsafe(), p.Span(), access{kind: propertyWrite, name: name, at: p.Span(), value: value.typ, object: p.Object()}, s)
		a.provenWrite(p, name, s)
		return t
	}
	if name, ok := codex.PropertyName(p, a.src.Text); ok {
		t = written(name)
	} else {
		a.widths.unknown = true
		name := a.dynamicProperty(p.Name(), s)
		a.dynamicPropertyNamed(p, object, name)
		named := constantNames(name)
		a.provenName(named, p.Name(), accessedProperty)
		if !named.IsNil() && a.findsByName(object) {
			t = a.eachName(named, written)
		}
	}
	a.leaveSources(sources)
	if declared := a.takeSourced(); a.rec != nil {
		a.rec.expr(p.Expr(), normalized(t, declared.common()))
	}
	a.assignedProperty(p, value.typ)
	if key, ok := a.pathOf(p.Expr()); ok {
		stored := func(t types.Type) types.Type { return a.storedProperty(object, p, t) }
		s.setPath(key, a.refinedBy(value, stored, stored))
		a.wroteProperty(p, key)
		if a.infersAsPsalm() && isUnknown(a.openly(object)) || a.assignsThroughHook(object, p) {
			s.dropPath(key)
		}
	}
}

// assignsThroughHook tells whether a hook may decide what the property gives after it is
// assigned: the set hook what it stores and the get hook what it returns of that.
func (a *Analyzer) assignsThroughHook(object types.Type, p ast.PropertyFetch) bool {
	name, ok := codex.PropertyName(p, a.src.Text)
	if !ok || a.fn.hooked == name && codex.IsThis(p.Object(), a.src.Text) {
		return false
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(object, a.typeBuf)
	return slices.ContainsFunc(a.typeBuf[mark:], func(atom types.Type) bool {
		if atom.Kind() != types.KindNamed {
			return false
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			return false
		}
		look, ok := a.reachedOn(k, name, codex.Class.Property).Property(name)
		return ok && look.Member().Stated()&(codex.GetHook|codex.SetHook) != 0
	})
}

func (a *Analyzer) storedProperty(object types.Type, p ast.PropertyFetch, value types.Type) types.Type {
	name, ok := codex.PropertyName(p, a.src.Text)
	if !ok {
		return value
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(object, a.typeBuf)
	stored := value
	for _, atom := range a.typeBuf[mark:] {
		if atom.Kind() != types.KindNamed {
			return value
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			return value
		}
		if child, ok := a.xmlChild(k, name); ok {
			return child
		}
		if stored, ok = a.nativelyStored(a.reachedOn(k, name, codex.Class.Property), name, stored); !ok {
			return value
		}
	}
	return stored
}

func (a *Analyzer) nativelyStored(k codex.Class, name string, value types.Type) (types.Type, bool) {
	look, ok := a.reachedProperty(k, name, token.TextSet)
	if !ok {
		return types.Type{}, false
	}
	native := look.Native(a.arena)
	if native.IsNil() || a.infersAsPsalm() && isUnknown(value) {
		return types.Type{}, false
	}
	return a.storedAs(native, value), true
}

// storedAs gives what is left of a value where PHP keeps to a native type, which is never
// where it refuses the value.
func (a *Analyzer) storedAs(native, value types.Type) types.Type {
	return a.check.Intersect(a.arena, a.keptAs(native, value), a.expand(native))
}

func (a *Analyzer) assignStaticProperty(p ast.StaticPropertyFetch, value valued, s *scope) {
	defer a.leavesUse(a.entersUse(p.ID()))
	target, ok := a.classAccessed(p.Class(), s)
	a.noteClassOpen(UseWrite, p.Node(), target)
	a.traitAccessed(target, p.Class())
	a.stringAsClass(target.source, p.Class().Span())
	v, isVariable := ast.As[ast.Variable](p.Name())
	if !isVariable {
		a.widths.unknown = true
		if names := a.dynamicStaticNames(p, s); ok && !names.IsNil() && !a.infersAsPsalm() {
			a.eachName(names, func(name string) types.Type { return a.staticAssigned(p, target, name, value.typ) })
		} else {
			a.noteComputedOn(UseWrite, target, ok)
		}
		return
	}
	if !ok {
		name := ast.VariableName(a.src.Text, v)
		a.noteStaticWritten(target.receiver, name)
		a.staticAccessOnOther(propertyWrite, name, target, p.Span())
		return
	}
	k := target.class
	name := ast.VariableName(a.src.Text, v)
	sources := a.enterSources()
	t := a.staticAssigned(p, target, name, value.typ)
	a.leaveSources(sources)
	if declared := a.takeSourced(); a.rec != nil {
		a.rec.expr(p.Expr(), normalized(t, declared.common()))
	}
	key, ok := a.pathOf(p.Expr())
	if !ok {
		return
	}
	stored := func(t types.Type) types.Type {
		if stored, ok := a.nativelyStored(k, name, t); ok {
			return stored
		}
		return t
	}
	s.setPath(key, a.refinedBy(value, stored, stored))
}

func (a *Analyzer) staticAssigned(p ast.StaticPropertyFetch, target classTarget, name string, value types.Type) types.Type {
	x := access{kind: propertyWrite, name: name, at: p.Span(), value: value, object: p.Class()}
	return a.memberOf(target, func() (types.Type, bool) {
		return a.writeProperty(target.class, a.arena.Named(target.class.Name(), types.Exact), x)
	})
}

func (a *Analyzer) enumDeclares(k codex.Class, receiver types.Type, name string) bool {
	_, ok := a.enumProperty(k, receiver, name)
	return ok
}

func (a *Analyzer) enumProperty(k codex.Class, receiver types.Type, name string) (types.Type, bool) {
	if !k.Extends(token.TextUnitEnum) {
		return types.Type{}, false
	}
	if k.Decl().Kind() != symbols.Enum && a.cb.Version() >= token.PHP84 {
		a.throwingEffect()
	}
	cases := receiver
	if receiver.Kind() != types.KindEnumCase {
		cases = a.arena.Named(k.Name(), types.Exact)
	}
	switch {
	case name == token.TextEnumName:
		return a.caseNames(k, cases), true
	case name == token.TextEnumValue && k.Extends(token.TextBackedEnum):
		if k.Decl().Kind() != symbols.Enum {
			return a.arena.Union(a.arena.Int(), a.arena.String(0)), true
		}
		return a.expand(a.arena.Operator(types.ValueOf, cases)), true
	}
	return types.Type{}, false
}

func (a *Analyzer) caseNames(k codex.Class, cases types.Type) types.Type {
	if cases.Kind() != types.KindEnumCase {
		all, ok := a.cases.Cases(a.arena, k.Name())
		if !ok || late(cases) {
			return a.arena.String(types.NonEmpty)
		}
		cases = all
	}
	return a.arena.Map(cases, func(atom types.Type) (types.Type, bool) {
		return a.arena.StringLit(atom.Name()), true
	})
}

func (a *Analyzer) staticPropertyFetch(p ast.StaticPropertyFetch, s *scope) types.Type {
	target, ok := a.classAccessed(p.Class(), s)
	a.noteClassOpen(a.readsStatic(), p.Node(), target)
	a.deprecatedClass(target, p.Class())
	a.traitAccessed(target, p.Class())
	a.stringAsClass(target.source, p.Class().Span())
	v, isVariable := ast.As[ast.Variable](p.Name())
	held := ok && isVariable && holdsStatic(target.class, ast.VariableName(a.src.Text, v))
	if !held && a.undefinedRead != issetRead {
		a.noteThrow(a.arena.Named(token.TextError, types.Exact), thrownImplicitly, p.Span())
	}
	if isVariable && target.several() {
		if target.classString {
			outer := a.silence(codes(NonExistentProperty, NonExistentClass))
			defer func() { a.silent = outer }()
		}
		return a.onObjects(target.receiver, false, p.Span(), access{kind: staticPropertyAccess, name: ast.VariableName(a.src.Text, v), at: p.Span(), described: target.source}, s)
	}
	if !isVariable {
		return a.dynamicStaticFetch(p, target, ok, s)
	}
	name := ast.VariableName(a.src.Text, v)
	defer a.leaveSources(a.enterSources())
	if !ok {
		a.staticAccessOnOther(staticPropertyAccess, name, target, p.Span())
		a.memberOfAnyObject(staticPropertyAccess, target.source, name, p.Span())
		return a.eachClass(target, func(k codex.Class, receiver types.Type) (types.Type, bool) {
			return a.property(k, receiver, name, p.Span())
		})
	}
	t := a.staticFetched(p, target, name)
	if key, ok := a.pathOf(p.Expr()); ok {
		if t, ok := a.heldAt(key, s); ok {
			return t
		}
	}
	return t
}

func holdsStatic(k codex.Class, name string) bool {
	look, ok := k.Property(name)
	if !ok {
		return false
	}
	m := look.Member()
	return m.Flags()&symbols.Static != 0 && (m.Native().IsNil() || !m.Value().IsNil())
}

func (a *Analyzer) staticFetched(p ast.StaticPropertyFetch, target classTarget, name string) types.Type {
	k, receiver := target.class, target.receiver
	if target.late == types.Exact && strings.EqualFold(p.Class().Span().Text(a.src.Text), token.TextSelf) {
		receiver = a.arena.Named(k.Name(), types.Static)
	}
	a.staticness(k, name, true, p.Span())
	if look, found := k.Property(name); found {
		a.privateThroughStatic(p.Class(), k, look, p.Span())
	}
	return a.memberOf(target, func() (types.Type, bool) { return a.property(k, receiver, name, p.Span()) })
}

func (a *Analyzer) dynamicStaticFetch(p ast.StaticPropertyFetch, target classTarget, known bool, s *scope) types.Type {
	names := a.dynamicStaticNames(p, s)
	if !known || names.IsNil() || a.infersAsPsalm() {
		a.noteComputedOn(a.readsStatic(), target, known)
		return a.arena.Mixed(types.MixedAny)
	}
	defer a.leaveSources(a.enterSources())
	return a.eachName(names, func(name string) types.Type { return a.staticFetched(p, target, name) })
}

func (a *Analyzer) classConstFetch(c ast.ClassConstFetch, s *scope) types.Type {
	name, named := codex.MemberName(c.Name(), a.src.Text)
	_, isName := codex.ClassOf(c.Class(), a.src)
	if !isName && named && strings.EqualFold(name, token.TextClass) && !codex.ClassKeyword(c.Class(), a.src.Text) {
		object := a.expr(c.Class(), s)
		if !object.IsNil() && a.allOf(object, stringLike) && c.Class().Kind() != ast.KindLiteral {
			a.breach(ClassNameOfString, c.Span(), msgClassNameOfString, c.Class().Span().Text(a.src.Text), object)
		}
		a.objectOfUnknownClass(object, c.Class().Span(), s)
		a.constantFetchedOn(name, object, c.Span())
		if t := a.classOfObject(object); !t.IsNil() {
			return t
		}
		return a.arena.UnresolvedMixed()
	}
	target, ok := a.classAccessed(c.Class(), s)
	if !named || !strings.EqualFold(name, token.TextClass) {
		a.noteClassOpen(UseConstant, c.Node(), target)
	}
	a.deprecatedClass(target, c.Class())
	a.stringAsClass(target.source, c.Class().Span())
	if named {
		a.constantFetchedOn(name, target.source, c.Span())
	}
	switch {
	case !named:
		return a.dynamicConstant(c, target, ok, s)
	case !ok && !target.dynamic && target.late == types.Exact && !target.receiver.IsNil() && strings.EqualFold(name, token.TextClass):
		return a.arena.ClassStringLit(target.receiver.Class())
	case !ok && target.several() && isIntersection(target.receiver):
		return a.memberOf(target, func() (types.Type, bool) { return a.constantOfPart(target, name, c.Span()) })
	case !ok:
		if target.several() {
			a.objectOfUnknownClass(target.source, c.Class().Span(), s)
		}
		fetched := a.eachClass(target, func(k codex.Class, _ types.Type) (types.Type, bool) {
			return a.fetchedConstant(target, k, name, c.Span())
		})
		if fetched.IsNil() && isName {
			return a.arena.UnresolvedMixed()
		}
		return a.orMixed(fetched)
	}
	k := target.class
	if look, found := k.Constant(name); found {
		a.privateThroughStatic(c.Class(), k, look, c.Span())
	}
	if strings.EqualFold(name, token.TextClass) {
		if target.late != types.Exact {
			if held, ok := a.pathType(c.Expr(), s); ok {
				return held
			}
			if a.finalClass(k) {
				return a.arena.ClassStringLit(k.Name())
			}
			return a.arena.ClassString(types.AnyClass, target.receiver)
		}
		return a.arena.ClassStringLit(a.classNameFetched(c, k))
	}
	fetched := a.memberOf(target, func() (types.Type, bool) { return a.fetchedConstant(target, k, name, c.Span()) })
	if a.lateConstant(c.Expr()) {
		if held, ok := a.pathType(c.Expr(), s); ok {
			return held
		}
	}
	return fetched
}

func (a *Analyzer) classNameFetched(c ast.ClassConstFetch, k codex.Class) string {
	r, ok := codex.ClassOf(c.Class(), a.src)
	if !ok || codex.ClassKeyword(c.Class(), a.src.Text) && (a.fn.closure || a.fn.lambda != noLambda || a.src.In.Kind == symbols.Trait) {
		return k.Name()
	}
	return r.Name
}

func (a *Analyzer) noConstantName(e ast.Expr, t types.Type) {
	a.breach(InvalidConstantName, e.Span(), msgInvalidConstantName, e.Span().Text(a.src.Text), t.Describe())
}

func (a *Analyzer) dynamicConstant(c ast.ClassConstFetch, target classTarget, known bool, s *scope) types.Type {
	name := a.expr(c.Name(), s)
	unchecked := a.arena.Mixed(types.MixedAny)
	if isUnknown(name) {
		if !a.uncheckedMixed(name) {
			a.noConstantName(c.Name(), name)
		}
		return unchecked
	}
	fits, misses := tally(a.checkedPart(a.expand(name), stringLike), stringLike)
	if misses > 0 && (fits == 0 || a.strict&StrictMaybes != 0) {
		a.noConstantName(c.Name(), name)
		return unchecked
	}
	literals := constantNames(name)
	if literals.IsNil() || !known {
		a.noteComputedOn(UseConstant, target, known)
		return unchecked
	}
	if literals.IsUnion() {
		a.quiet++
		defer func() { a.quiet-- }()
	}
	for literal := range literals.Atoms() {
		if !strings.EqualFold(literal.Literal(), token.TextClass) {
			a.fetchedConstant(target, target.class, literal.Literal(), c.Span())
		}
	}
	return unchecked
}

func (a *Analyzer) constantFetchedOn(name string, t types.Type, at ast.Span) {
	if isUnknown(t) {
		if !a.uncheckedMixed(t) {
			a.report(typed(MixedClassConstantFetch, at, name, t))
		}
		return
	}
	if t.Benevolent() {
		return
	}
	checked := t
	if a.strict&StrictNulls == 0 && !a.allOf(t, isNull) {
		checked = withoutNull(a.arena, t)
	}
	if a.strict&StrictMaybes == 0 && (plainObject(checked) || checked.IsUnion() && a.anyOf(checked, func(atom types.Type) bool { return a.declaresConstant(atom, name) })) {
		return
	}
	nulls, scalars, names := 0, 0, 0
	for atom := range checked.Atoms() {
		switch {
		case isNull(atom):
			nulls++
		case notObject(atom.Kind()) && !isString(atom) && !isClassString(atom), maybeNoObject(atom):
			scalars++
		case isObject(atom):
		case isString(atom) || isClassString(atom):
			names++
		default:
			return
		}
	}
	switch {
	case scalars > 0, nulls == checked.NumAtoms():
		a.report(typed(InvalidClassConstantFetch, at, name, checked))
	case nulls > 0:
		a.report(typed(PossiblyNullClassConstantFetch, at, name, checked))
	case names == 0 && plainObject(checked) && !strings.EqualFold(name, token.TextClass):
		a.report(member(NonExistentClassConstant, at, token.TextObject, name))
	}
}

func maybeNoObject(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindCallable:
		return !onlyClosure(atom)
	case types.KindIterable:
		return true
	case types.KindIntersection:
		return anyPart(atom, isArray)
	}
	return false
}

func plainObject(t types.Type) bool {
	return t.Kind() == types.KindObject && t.Subtracted().IsNil()
}

func (a *Analyzer) declaresConstant(atom types.Type, name string) bool {
	if atom.Kind() != types.KindNamed && atom.Kind() != types.KindEnumCase {
		return false
	}
	k, ok := a.classNamed(atom.Class())
	if !ok {
		return false
	}
	_, constant := k.Constant(name)
	_, enumCase := k.Case(name)
	return constant || enumCase
}

func (a *Analyzer) fetchedConstant(target classTarget, k codex.Class, name string, at ast.Span) (types.Type, bool) {
	if look, isCase := k.Case(name); isCase {
		a.noteUse(UseConstant, k.Name(), look.Name())
		a.memberUsed(k, look, at)
		return a.arena.EnumCase(k.Name(), name), true
	}
	look, found := k.Constant(name)
	if !found {
		a.report(member(NonExistentClassConstant, at, k.Name(), name))
		return a.arena.UnresolvedMixed(), false
	}
	if k.Decl().Kind() == symbols.Trait {
		a.report(member(TraitConstantAccess, at, k.Name(), name))
	}
	a.noteUse(UseConstant, k.Name(), look.Name())
	a.constantAccess(k, look, at)
	a.memberUsed(k, look, at)
	if !a.onObject(target) || a.finalClass(k) {
		return a.constantResolved(k, look, look.ValueType(a.arena)), true
	}
	if a.overridable(k, look.Member()) {
		return a.arena.Mixed(types.MixedAny), true
	}
	return a.constantResolved(k, look, a.memberType(look)), true
}

func (a *Analyzer) constantOfPart(target classTarget, name string, at ast.Span) (types.Type, bool) {
	for part := range target.receiver.Elems() {
		if !a.declaresConstant(part, name) {
			continue
		}
		if k, ok := a.classNamed(part.Class()); ok {
			return a.fetchedConstant(target, k, name, at)
		}
	}
	if !a.unknownObject(target.receiver) {
		a.report(member(NonExistentClassConstant, at, target.receiver.Describe(), name))
	}
	return a.arena.UnresolvedMixed(), false
}

func (a *Analyzer) onObject(target classTarget) bool {
	if !target.dynamic {
		return target.late == types.Static
	}
	return a.anyOf(target.source, func(atom types.Type) bool {
		_, literal := a.classObject(atom)
		return !literal
	})
}

func (a *Analyzer) overridable(k codex.Class, constant codex.Member) bool {
	return !a.finalClass(k) && constant.Flags()&symbols.Final == 0 && constant.DocType().IsNil() && constant.Native().IsNil()
}

func (a *Analyzer) eachClass(target classTarget, fetch func(codex.Class, types.Type) (types.Type, bool)) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(target.receiver, a.typeBuf)
	objects := a.typeBuf[mark:]
	if len(objects) < 2 {
		return types.Type{}
	}
	results := len(a.typeBuf)
	for _, object := range objects {
		if object.Kind() != types.KindNamed {
			return types.Type{}
		}
		k, ok := a.classNamed(object.Class())
		if !ok {
			return types.Type{}
		}
		t := a.memberOf(target, func() (types.Type, bool) { return fetch(k, object) })
		if t.IsNil() {
			return types.Type{}
		}
		a.typeBuf = append(a.typeBuf, t)
	}
	return a.arena.Union(a.typeBuf[results:]...)
}

func (a *Analyzer) constantResolved(k codex.Class, look codex.Lookup, t types.Type) types.Type {
	t = a.expand(t)
	if dynamicClassConstant(k.Name(), look.Name()) {
		return a.arena.GeneralizeLessSpecific(t)
	}
	return t
}

func (a *Analyzer) memberOf(target classTarget, fetch func() (types.Type, bool)) types.Type {
	if target.classString {
		a.quiet++
		defer func() { a.quiet-- }()
	}
	t, _ := fetch()
	return t
}

func (a *Analyzer) classOfObject(object types.Type) types.Type {
	if isUnknown(object) && (a.infersAsPsalm() || a.infersUndeclared()) {
		return a.arena.ClassString(types.AnyClass, types.Type{})
	}
	if !object.IsNil() && object.Kind() == types.KindNever {
		return object
	}
	if object.IsNil() || a.allOf(object, isNull) || !a.allOf(object, func(atom types.Type) bool {
		return isNull(atom) || onlyClosure(atom) || a.objectTyped(atom) && !maybeNoObject(atom)
	}) {
		return types.Type{}
	}
	return a.arena.Map(object, func(atom types.Type) (types.Type, bool) {
		if isNull(atom) {
			return atom, true
		}
		if onlyClosure(atom) {
			return a.arena.ClassStringLit(token.TextClosure), true
		}
		if k, ok := a.classNamed(atom.Class()); ok && atom.Kind() == types.KindNamed && a.cb.Final(k.Name()) {
			return a.arena.ClassStringLit(k.Name()), true
		}
		return a.arena.ClassString(types.AnyClass, atom), true
	})
}

func (a *Analyzer) objectTyped(t types.Type) bool {
	return isObject(t) || isTemplate(t) && !isUnknown(t.Bound()) && a.allOf(t.Bound(), isObject)
}

func (a *Analyzer) constFetch(c ast.ConstFetch, s *scope) types.Type {
	if t, ok := codex.KeywordConstant(a.arena, c.Name().Span().Text(a.src.Text)); ok {
		return t
	}
	k, name, found := a.constantNamed(c.Name())
	if !found {
		if guarded(s, names.Constant, name) {
			return a.arena.Mixed(types.MixedAny)
		}
		a.report(named(NonExistentConstant, c.Span(), name))
		return a.arena.UnresolvedMixed()
	}
	a.used(usage{doc: k.Doc(), file: k.File(), owner: k.Name(), kind: builtins.KindConstant, what: subject{name: k.Name()}}, c.Span())
	return a.heldConstant(k.Name(), a.constantType(k), s)
}

func (a *Analyzer) constantNamed(n ast.Name) (codex.Constant, string, bool) {
	name := n.Span().Text(a.src.Text)
	r, resolved := a.src.Names.Lookup(n.ID())
	if resolved {
		name = r.Name
	}
	k, found := a.constantSeen(name)
	if !found && resolved && r.Fallback {
		name = r.Global()
		k, found = a.constantSeen(name)
	}
	return k, name, found
}

func (a *Analyzer) constantSeen(name string) (codex.Constant, bool) {
	return a.cb.ConstantFrom(a.src.Path, name)
}

func (a *Analyzer) globalConstant(name string) (types.Type, bool) {
	k, found := a.constantSeen(name)
	if !found {
		return types.Type{}, false
	}
	return a.constantType(k), true
}

func (a *Analyzer) constantType(k codex.Constant) types.Type {
	if a.features&FeatureFixVersion != 0 {
		if t, ok := codex.ReleaseOf(a.cb.Version()).Constant(a.arena, k.Name()); ok {
			return t
		}
	}
	if t, ok := codex.PredefinedConstant(a.arena, k.Name()); ok {
		return t
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for rival := range a.cb.RivalConstants(a.src.Path, k) {
		a.typeBuf = append(a.typeBuf, a.arena.Generalize(a.declaredConstantType(rival)))
	}
	if len(a.typeBuf) > mark {
		return a.arena.Union(a.typeBuf[mark:]...)
	}
	return a.declaredConstantType(k)
}

func (a *Analyzer) declaredConstantType(k codex.Constant) types.Type {
	if t := a.expand(k.Type()); !a.anyOf(t, unresolvedConstant) {
		return t
	}
	return a.arena.UnresolvedMixed()
}

func unresolvedConstant(t types.Type) bool { return t.Kind() == types.KindClassConst }

func (a *Analyzer) unresolvedTemplates(c callee, returns types.Type, matched []pairing, binds []bound, at ast.Span) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, p := range c.params {
		a.callTemplates(p.typ, c.subject, mark)
	}
	for _, t := range a.typeBuf[mark:] {
		if !c.owns(t) || !c.defaultOf(t).IsNil() || !types.HasTemplateNamed(returns, t) || a.resolved(t, matched, binds) {
			continue
		}
		a.report(Issue{Code: UnresolvableTemplate, Span: at, subject: c.subject, name: t.Name()})
	}
}

func (a *Analyzer) callTemplates(t types.Type, who subject, from int) {
	t.Walk(func(atom types.Type) bool {
		if atom.IsUnion() {
			for i := range atom.Len() {
				if !a.absorbedMember(atom, i) {
					a.callTemplates(atom.At(i), who, from)
				}
			}
			return false
		}
		if isTemplate(atom) && who.declares(atom) && !slices.ContainsFunc(a.typeBuf[from:], func(o types.Type) bool { return sameTemplate(o, atom) }) {
			a.typeBuf = append(a.typeBuf, atom)
		}
		return !isTemplate(atom)
	})
}

func (a *Analyzer) resolved(template types.Type, matched []pairing, binds []bound) bool {
	return indexBound(binds, template) >= 0 ||
		slices.ContainsFunc(matched, func(m pairing) bool {
			return m.arg.typ.IsNil() && types.HasTemplateNamed(m.param.typ, template) || a.absorbed(m, template)
		})
}

func (a *Analyzer) absorbed(m pairing, template types.Type) bool {
	return m.param.typ.IsUnion() && isUnknown(m.arg.typ) &&
		a.anyOf(m.param.typ, func(atom types.Type) bool { return sameTemplate(atom, template) }) &&
		a.anyOf(m.param.typ, func(atom types.Type) bool {
			return isTemplate(atom) && !sameTemplate(atom, template) && isUnknown(atom.Bound())
		})
}

func (a *Analyzer) concreteBound(template types.Type) bool {
	limit := a.expand(template.Bound())
	return !limit.IsNil() && !isUnknown(limit) && !types.HasTemplate(limit)
}

func spreads(args []argument) bool {
	return slices.ContainsFunc(args, func(arg argument) bool { return arg.unpack })
}

func (a *Analyzer) inTraitMethod() bool { return a.fn.trait != (codex.Class{}) }

func (a *Analyzer) declaringName(k codex.Class) string {
	if a.inTraitMethod() {
		return a.fn.trait.Name()
	}
	return k.Name()
}
