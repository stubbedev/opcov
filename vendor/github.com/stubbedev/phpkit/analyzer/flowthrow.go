package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type catching struct {
	caught  types.Type
	scope   *scope
	throws  throwFrame
	clauses clauseRange
}

// finalizing is a try with a finally: the states that what is thrown leaves it with,
// those of what else leaves it, and of these the jumps that go on after the finally.
type finalizing struct {
	thrown  *scope
	left    *scope
	jumps   []jumping
	catches int
	exits   int
}

// landing is where a jump goes: behind the statement it leaves, or to its next round.
type landing struct {
	exit int
	next bool
}

type jumping struct {
	to    landing
	scope *scope
}

type covering struct {
	catches int
	finals  int
}

func (a *Analyzer) covering() covering {
	return covering{catches: len(a.flow.catches), finals: len(a.flow.finals)}
}

func (a *Analyzer) enterFinal() {
	thrown, left := a.fresh(), a.fresh()
	thrown.exited, left.exited = true, true
	a.flow.finals = append(a.flow.finals, finalizing{thrown: thrown, left: left, catches: len(a.flow.catches), exits: len(a.exits)})
}

func (a *Analyzer) leaveFinal() finalizing {
	n := len(a.flow.finals) - 1
	f := a.flow.finals[n]
	a.flow.finals = a.flow.finals[:n]
	a.absorb(f.left, f.thrown)
	return f
}

// leftAsOne makes everything that left a try leave its finally with the state that
// the finally has for all of it.
func (a *Analyzer) leftAsOne(f finalizing, left *scope) {
	if !f.thrown.exited {
		a.replace(f.thrown, a.clone(left))
	}
	for _, j := range f.jumps {
		a.replace(j.scope, a.clone(left))
	}
}

// afterFinally brings what left a try by a throw or a jump to where it goes, as the
// finally leaves it, which it walks for each unless that is known already.
func (a *Analyzer) afterFinally(body ast.Block, f finalizing, walks bool) {
	defer a.release(f.thrown)
	if !f.thrown.exited && (a.catching() || a.fn.thrown != nil) {
		if walks {
			a.finalized(body, f.thrown)
		}
		if !f.thrown.exited {
			a.mayThrow(f.thrown)
		}
	}
	for _, j := range f.jumps {
		if walks {
			a.finalized(body, j.scope)
		}
		if !j.scope.exited {
			a.arrive(j.to, j.scope)
		}
		a.release(j.scope)
	}
}

// finalized walks a finally again for one state. What it may throw is told by the walk for all.
func (a *Analyzer) finalized(body ast.Block, s *scope) {
	leaving, anything, open := len(a.flow.leaving), a.flow.anything, a.flow.open
	a.quiet++
	a.block(body.Stmts(), s)
	a.quiet--
	a.flow.leaving, a.flow.anything, a.flow.open = a.flow.leaving[:leaving], anything, open
}

type throwSite struct {
	span ast.Span
	typ  types.Type
}

type throwOrigin uint8

const (
	msgDestructorThrows = "%s lets %s out wherever the object is dropped, where no @throws can tell"

	thrownDirectly throwOrigin = iota
	thrownTagged
	thrownImplicitly
)

type throwPoint struct {
	typ     types.Type
	without types.Type
	origin  throwOrigin
	at      ast.Span
	// unstated is of what code throws that rec.unstated has, or of a property that has a value
	// unless code that is not read unsets it. Result.Throws does not list it.
	unstated bool
}

func (p throwPoint) open() bool { return p.origin >= thrownTagged }

type throwFrame struct {
	from, leaving, unstated int
	anything, open          bool
}

var (
	throwPointCodes = codes(DeadCatch, AlreadyCaught, TooWideThrowsType, ThrowsVoidViolated, OpenTransaction)
	deadCatchCodes  = codes(DeadCatch, AlreadyCaught)
	tooWideCodes    = codes(TooWideThrowsType)
	throwsVoidCodes = codes(ThrowsVoidViolated)
	throwsTagCodes  = codes(InvalidThrowsTag)
)

func (a *Analyzer) enterTry(t ast.Try, s *scope) bool {
	if t.Catches().Len() == 0 {
		return false
	}
	mark, clauses := len(a.typeBuf), len(a.flow.clauses)
	for _, c := range t.Catches().All() {
		clause := clauseStates{known: true}
		from := len(a.typeBuf)
		for _, name := range c.Types().All() {
			class, ok := a.className(name, s)
			if !ok {
				clause.known = false
				continue
			}
			k, declared := a.classNamed(class)
			clause.known = clause.known && declared
			clause.builtin = clause.builtin || declared && a.cb.Builtin(k.Decl().File())
			a.typeBuf = append(a.typeBuf, a.arena.Named(class, types.Exact))
		}
		clause.caught = a.arena.Union(a.typeBuf[from:]...)
		a.flow.clauses = append(a.flow.clauses, clause)
	}
	states := a.fresh()
	states.exited = true
	caught := a.arena.Union(a.typeBuf[mark:]...)
	a.flow.catches = append(a.flow.catches, catching{caught: caught, scope: states, throws: a.openThrows(), clauses: clauseRange{from: clauses, to: len(a.flow.clauses)}})
	a.flow.covers = append(a.flow.covers, caught)
	a.typeBuf = a.typeBuf[:mark]
	return true
}

// leaveTry gives what the body of a try may leave its catches with, and notes
// for each of them whether it is dead.
func (a *Analyzer) leaveTry(t ast.Try, body *scope) *scope {
	n := len(a.flow.catches) - 1
	c := a.flow.catches[n]
	a.flow.catches = a.flow.catches[:n]
	a.deadCatches(t, a.flow.points[c.throws.from:])
	a.openTransaction(t, a.flow.points[c.throws.from:], body)
	a.uncaught(t, c.throws)
	if !a.check.Contains(c.caught, a.arena.Named(token.TextThrowable, types.Exact)) {
		a.mayThrow(c.scope)
	} else if a.traces() {
		a.rec.unstated = a.rec.unstated[:c.throws.unstated]
	}
	return c.scope
}

func (a *Analyzer) uncaught(t ast.Try, outer throwFrame) {
	implicit, unstated := a.flow.anything, !a.flow.open
	a.flow.anything, a.flow.open = outer.anything, outer.open
	if !a.followsThrows() {
		return
	}
	throwable := a.arena.Named(token.TextThrowable, types.Exact)
	if implicit {
		a.flow.points = append(a.flow.points, throwPoint{typ: throwable, origin: thrownImplicitly, unstated: unstated})
	}
	end := len(a.flow.points)
	for i := outer.from; i < end; i++ {
		p := a.flow.points[i]
		for atom := range p.typ.Atoms() {
			a.escapeCatches(t, throwPoint{typ: atom, without: p.without, origin: p.origin, at: p.at, unstated: p.unstated}, throwable)
		}
	}
	a.flow.points = append(a.flow.points[:outer.from], a.flow.points[end:]...)
}

func (a *Analyzer) escapeCatches(t ast.Try, p throwPoint, throwable types.Type) {
	a.caughtBefore.Reset()
	for _, c := range t.Catches().All() {
		catchesAll := false
		for _, name := range c.Types().All() {
			r, ok := codex.ClassNamed(name, a.src)
			if !ok {
				continue
			}
			if _, known := a.classNamed(r.Name); !known {
				continue
			}
			caught := a.referred(r)
			catchesAll = catchesAll || a.check.Contains(caught, throwable)
			p = a.removeCaught(p, caught)
		}
		if p.typ.Kind() != types.KindNever {
			continue
		}
		if !p.open() || catchesAll {
			return
		}
		p.origin = thrownImplicitly
	}
	if removed := a.caughtBefore.Held(); len(removed) > 0 {
		p.without = a.arena.Union(p.without, a.arena.Union(removed...))
	}
	a.flow.points = append(a.flow.points, p)
}

// removeCaught takes a class that is caught out of what is thrown. What only
// leaves a part of it is added to the classes caught before.
func (a *Analyzer) removeCaught(p throwPoint, caught types.Type) throwPoint {
	switch {
	case p.typ.Kind() == types.KindNever, !p.without.IsNil() && a.check.Contains(p.without, caught), a.check.ContainedIn(&a.caughtBefore, caught):
	case a.check.Contains(caught, p.typ):
		p.typ, p.without = a.arena.Never(), types.Type{}
		a.caughtBefore.Reset()
	case p.typ.Kind() == types.KindNamed && strings.EqualFold(p.typ.Class(), token.TextThrowable) && throwableHalf(caught) != token.TextNone:
		p.typ, p.without = a.arena.Named(throwableHalf(caught), types.Exact), types.Type{}
		a.caughtBefore.Reset()
	case a.check.Contains(p.typ, caught):
		a.caughtBefore.Add(caught)
	}
	return p
}

func throwableHalf(caught types.Type) string {
	switch {
	case caught.Kind() != types.KindNamed:
	case strings.EqualFold(caught.Class(), token.TextException):
		return token.TextError
	case strings.EqualFold(caught.Class(), token.TextError):
		return token.TextException
	}
	return token.TextNone
}

func (a *Analyzer) leaveCover() { a.flow.covers = a.flow.covers[:len(a.flow.covers)-1] }

func (a *Analyzer) uncovered() func() {
	from := a.flow.coverFrom
	a.flow.coverFrom = len(a.flow.covers)
	return func() { a.flow.coverFrom = from }
}

func (a *Analyzer) openThrows() throwFrame {
	f := throwFrame{from: len(a.flow.points), anything: a.flow.anything, open: a.flow.open}
	if a.traces() {
		f.leaving, f.unstated = len(a.rec.leaving), len(a.rec.unstated)
	}
	a.flow.anything, a.flow.open = false, false
	return f
}

func (a *Analyzer) closeThrows(f throwFrame) {
	a.flow.points, a.flow.anything, a.flow.open = a.flow.points[:f.from], f.anything, f.open
	if a.traces() {
		a.rec.leaving, a.rec.unstated = a.rec.leaving[:f.leaving], a.rec.unstated[:f.unstated]
	}
}

func (a *Analyzer) throwsAnything() { a.flow.anything, a.flow.open, a.flow.threw = true, true, true }

func (a *Analyzer) throwsType(t types.Type, origin throwOrigin, at ast.Span) {
	a.provenCaught(t, at)
	a.noteThrow(t, origin, at)
}

func (a *Analyzer) noteThrow(t types.Type, origin throwOrigin, at ast.Span) {
	if a.flow.unreached {
		return
	}
	if origin != thrownImplicitly {
		a.impureAt()
		a.explicitThrows++
	}
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindVoid && !settled(atom) {
			a.throwsAnything()
			return
		}
	}
	if origin != thrownImplicitly {
		for atom := range t.Atoms() {
			a.throw(at, atom)
		}
	}
	a.notePoint(throwPoint{typ: t, origin: origin, at: at})
}

func (a *Analyzer) notePoint(p throwPoint) {
	if a.flow.unreached {
		return
	}
	a.flow.threw = true
	if a.followsThrows() {
		a.flow.points = append(a.flow.points, p)
	}
}

func (a *Analyzer) declaredThrows(m codex.Code, callee Callee, at ast.Span) {
	if !tagged(m) {
		a.throwsUnstated(m, callee)
		a.leaks(m, at)
		return
	}
	a.taggedThrows(m, at)
}

func (a *Analyzer) taggedThrows(m codex.Code, at ast.Span) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for t := range m.Throws() {
		a.typeBuf = append(a.typeBuf, a.expand(a.arena.Import(t)))
	}
	if t := a.arena.Union(a.typeBuf[mark:]...); t.Kind() != types.KindVoid {
		a.throwsType(t, thrownTagged, at)
	}
}

func (a *Analyzer) knownThrows(c codex.Code, at ast.Span) {
	if tagged(c) {
		a.taggedThrows(c, at)
	} else {
		a.leaks(c, at)
	}
}

func (a *Analyzer) calledThrows(e ast.Expr, d declared, args []argument) {
	if !d.ok {
		return
	}
	a.flow.noted = append(a.flow.noted, e.ID())
	written := callArgs(e)
	if written.RestPlaceholder() {
		return
	}
	a.throwsAtMost(e, d, args)
	defer a.throwingWithin(e.ID())()
	a.convertedRuns(d, args, e.Span())
	a.handedThrows(d, args, e.Span())
	if a.invokesCallback(written, d) {
		a.callbackThrows(d, args, e.Span())
		return
	}
	a.declaredCallThrows(d, args, e.Span())
}

func (a *Analyzer) declaredCallThrows(d declared, args []argument, at ast.Span) {
	switch {
	case d.kind == FunctionCall && a.takesCallback(d.member):
		a.callbackThrows(d, args, at)
	case !a.cb.Builtin(d.member.File()):
		a.declaredThrows(a.throwsOf(d), d.callee(), at)
	case d.kind == FunctionCall:
		a.builtinFunctionThrows(d.member, args, at)
	default:
		a.builtinMethodThrows(d.look, args, at)
	}
}

func (a *Analyzer) callbackThrows(d declared, args []argument, at ast.Span) {
	a.raisedByCalled(d, args, at)
	mark := len(a.argBuf)
	defer func() { a.argBuf = a.argBuf[:mark] }()
	callee, passed, ok := a.forwardedCall(d, args)
	if !ok {
		if d.kind == FunctionCall && a.cb.Builtin(d.member.File()) {
			a.builtinThrowsUntold(d.member, a.thrownCall(d.member, args))
			return
		}
		a.throwsAnything()
		return
	}
	a.declaredCallThrows(callee, passed, at)
}

func (a *Analyzer) forwardedCall(d declared, args []argument) (declared, []argument, bool) {
	if d.kind != FunctionCall || len(args) == 0 || args[firstArg].unpack || args[firstArg].name != token.TextNone {
		return declared{}, nil, false
	}
	var passed []argument
	switch d.member.Name() {
	case functionCallUserFunc:
		passed = args[secondArg:]
	case functionCallUserFuncArray:
		if len(args) != secondArg+1 {
			return declared{}, nil, false
		}
		listed, ok := a.listedItems(args[secondArg])
		if !ok {
			return declared{}, nil, false
		}
		passed = listed
	default:
		return declared{}, nil, false
	}
	callee, ok := a.calleeOf(args[firstArg].typ)
	return callee, passed, ok
}

func (a *Analyzer) listedItems(list argument) ([]argument, bool) {
	if list.unpack || list.name != token.TextNone || !types.IsSealedShape(list.typ) {
		return nil, false
	}
	mark := len(a.argBuf)
	for item := range list.typ.Elems() {
		if item.Optional() {
			return nil, false
		}
		name, _ := item.Key().StringValue()
		a.argBuf = append(a.argBuf, argument{name: name, typ: item.Value(), span: list.span})
	}
	return a.argBuf[mark:len(a.argBuf):len(a.argBuf)], true
}

func (a *Analyzer) throwingWithin(id ast.NodeID) func() {
	explicit := a.explicitThrows
	return func() {
		if a.explicitThrows != explicit {
			a.throwingCall = id
		}
	}
}

func (a *Analyzer) constructorThrows(n ast.New, k codex.Class, ctor codex.Lookup, args []argument) {
	m, documented := ctor.Member(), a.inheritedThrows(ctor)
	throws, extended := builtinMemberThrow(ctor)
	a.raisedByMethod(ctor, args, n.Span())
	a.handedThrows(declared{member: m, look: ctor, class: k, kind: MethodCall, ok: true}, args, n.Span())
	switch {
	case a.invokesCallback(codex.ConstructorArgs(n), declared{member: m}):
		a.throwsAnything()
	case a.cb.Builtin(m.File()) && extended:
		a.extensionThrows(throws, a.thrownCall(m, args), n.Span())
	case tagged(documented):
		a.taggedThrows(documented, n.Span())
	case n.Expr().ID() != a.flow.throwing || !k.Extends(token.TextThrowable):
		a.throwsUnstated(m.Code(), calleeOn(k, ctor))
		a.leaks(m.Code(), n.Span())
	}
}

func (a *Analyzer) inheritedThrows(look codex.Lookup) codex.Code {
	if from := look.ThrowsDoc(); !a.cb.Builtin(from.File()) {
		return from.Code()
	}
	return look.Member().Code()
}

func tagged(m codex.Code) bool {
	for range m.Throws() {
		return true
	}
	return false
}

func callArgs(e ast.Expr) ast.ArgList {
	switch e.Kind() {
	case ast.KindCall:
		return ast.Narrow[ast.Call](e).Args()
	case ast.KindMethodCall:
		return ast.Narrow[ast.MethodCall](e).Args()
	case ast.KindStaticCall:
		return ast.Narrow[ast.StaticCall](e).Args()
	}
	return ast.ArgList{}
}

func (a *Analyzer) invokesCallback(args ast.ArgList, d declared) bool {
	for i, arg := range args.Args().All() {
		name := token.TextNone
		if !arg.Name().IsNil() {
			name = arg.Name().Span().Text(a.src.Text)
		}
		p, ok := memberParam(d.member, i, name)
		switch {
		case ok && p.Doc()&codex.LaterInvoked != 0:
		case ok && p.Doc()&codex.ImmediatelyInvoked != 0, closureLiteral(arg.Value()):
			return true
		}
	}
	return false
}

func closureLiteral(e ast.Expr) bool {
	return e.Kind() == ast.KindClosure || e.Kind() == ast.KindArrowFunction
}

func (a *Analyzer) takesCallback(m codex.Member) bool {
	for p := range m.Params() {
		if p.Doc()&codex.LaterInvoked != 0 {
			continue
		}
		if a.takesCallable(p) {
			return true
		}
	}
	return false
}

func (a *Analyzer) throwsAt(e ast.Expr, mark int, s *scope) {
	switch e.Kind() {
	case ast.KindCall, ast.KindStaticCall:
		a.unnotedCall(e)
	case ast.KindMethodCall:
		a.unnotedCall(e)
		if receiver, ok := a.evaluatedType(ast.Narrow[ast.MethodCall](e).Object(), mark); !ok || !singleReceiver(receiver) {
			a.throwsAnything()
		}
	case ast.KindThrow:
		operand := ast.Narrow[ast.Throw](e).Operand()
		if thrown, ok := a.evaluatedType(operand, mark); ok && a.breaksPromise(thrown, s) {
			return
		} else if ok {
			a.noteThrow(thrown, thrownDirectly, e.Span())
		} else {
			a.throwsAnything()
		}
	case ast.KindArrayDimFetch:
		if !a.inertOperand(ast.Narrow[ast.ArrayDimFetch](e).Array(), mark, s) {
			a.throwsAnything()
		}
	case ast.KindAssign:
		a.assignThrows(ast.Narrow[ast.Assign](e).Target(), mark, s)
	case ast.KindBinary:
		if ast.Narrow[ast.Binary](e).Op() == token.Pipe {
			a.throwsAnything()
		}
	case ast.KindPropertyFetch:
		a.readThrows(ast.Narrow[ast.PropertyFetch](e), mark)
	case ast.KindInclude, ast.KindEval, ast.KindYield, ast.KindYieldFrom:
		a.throwsAnything()
	case ast.KindMatch:
		a.matchThrows(ast.Narrow[ast.Match](e), mark)
	}
}

func (a *Analyzer) unnotedCall(e ast.Expr) {
	for i := len(a.flow.noted) - 1; i >= 0; i-- {
		if a.flow.noted[i] == e.ID() {
			a.flow.noted = append(a.flow.noted[:i], a.flow.noted[i+1:]...)
			return
		}
	}
	a.throwsAsCalled(e)
}

func singleReceiver(t types.Type) bool {
	objects := 0
	for i := range t.NumAtoms() {
		if t.Atom(i).Kind() != types.KindNull {
			objects++
		}
	}
	return objects == 1
}

func (a *Analyzer) assignThrows(target ast.Expr, mark int, s *scope) {
	switch {
	case plainTarget(target):
	case target.Kind() == ast.KindArrayDimFetch:
		if !a.inertOperand(ast.Narrow[ast.ArrayDimFetch](target).Array(), mark, s) {
			a.throwsAnything()
		}
	case target.Kind() == ast.KindPropertyFetch:
		a.propertyThrows()
	default:
		a.throwsAnything()
	}
}

func (a *Analyzer) inertOperand(e ast.Expr, mark int, s *scope) bool {
	if t, ok := a.evaluatedType(e, mark); ok {
		return a.inert(t)
	}
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return false
	}
	current, ok := s.get(ast.VariableName(a.src.Text, v))
	return ok && a.inert(current.typ)
}

func (a *Analyzer) inert(t types.Type) bool {
	return a.allOf(t, func(atom types.Type) bool {
		switch atom.Kind() {
		case types.KindNever, types.KindVoid, types.KindBool, types.KindTrue, types.KindFalse, types.KindInt, types.KindIntLit,
			types.KindFloat, types.KindFloatLit, types.KindString, types.KindStringLit, types.KindClassString, types.KindClassStringLit,
			types.KindScalar, types.KindNumeric, types.KindArrayKey, types.KindResource, types.KindArray, types.KindList,
			types.KindShape, types.KindNull:
			return true
		}
		return false
	})
}

func (a *Analyzer) iterationThrows(f ast.Foreach, iterated types.Type) {
	defer a.noteThrown(f.Stmt().ID(), a.entersThrowing())
	reads := readsItems
	if !f.Key().IsNil() {
		reads = readsKeys
	}
	a.traversalRuns(iterated, reads, f.Subject().Span())
	if !a.inert(iterated) {
		a.impureAt()
	}
	if !a.inert(iterated) || !plainTarget(f.Value()) || !f.Key().IsNil() && !plainTarget(f.Key()) {
		a.throwsAnything()
	}
}

func plainTarget(e ast.Expr) bool { return e.Kind() == ast.KindVariable }

func (a *Analyzer) implicitToString(t types.Type, at ast.Span) {
	if !a.inert(t) {
		a.conversionRuns(t, at)
		a.impureConversion(t, at)
		a.throwsAnything()
		a.impurity |= effectful
		a.impureAt()
	}
}

func (a *Analyzer) breaksPromise(thrown types.Type, s *scope) bool {
	return a.strict&StrictNativeBranches != 0 && s.dead > 0 && a.check.Contains(a.arena.Named(token.TextTypeError, types.Exact), thrown)
}

func (a *Analyzer) returnedTextThrows(accepted, given types.Type, at ast.Span) {
	if given.IsNil() || !a.reports(codes(UncaughtError)) || !a.anyOf(accepted, isPlainString) {
		return
	}
	for atom := range given.Atoms() {
		if !a.check.Contains(accepted, atom) && a.conversionFails(atom) {
			a.throwsType(a.arena.Named(token.TextTypeError, types.Exact), thrownTagged, at)
			return
		}
	}
}

func (a *Analyzer) conversionFails(atom types.Type) bool {
	fails := false
	a.eachMethod(atom, token.TextToString, func(_ codex.Class, look codex.Lookup) {
		throws := a.inheritedThrows(look)
		if !tagged(throws) {
			fails = fails || len(a.leakedBy(throws)) > 0
			return
		}
		for t := range throws.Throws() {
			fails = fails || a.arena.Import(t).Kind() != types.KindVoid
		}
	})
	return fails
}

func (a *Analyzer) conversionRuns(t types.Type, at ast.Span) {
	if t.IsNil() {
		return
	}
	a.needsPlain(t)
	a.unknownRuns(t, token.TextToString)
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindNamed {
			continue
		}
		if k, ok := a.classNamed(atom.Class()); ok {
			if look, ok := k.Method(token.TextToString); ok {
				a.knownThrows(a.inheritedThrows(look), at)
				a.implicitlyWrites(declaredOn(atom, k, look))
			}
		}
	}
}

func (a *Analyzer) divisionThrows(divisor types.Type, at ast.Span) {
	if !a.allOf(divisor, nonZero) {
		a.throwsType(a.arena.Named(token.TextDivisionByZero, types.Exact), thrownDirectly, at)
	}
}

func nonZero(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindFloat, types.KindFloatLit, types.KindTrue:
		return true
	case types.KindInt, types.KindIntLit:
		r := atom.Range()
		return r.HasMin && r.Min > 0 || r.HasMax && r.Max < 0
	case types.KindStringLit:
		n, numeric := consteval.NumericString(atom.Literal())
		return numeric && n.FloatCast() != 0
	}
	return false
}

type catchClause struct {
	caught           []types.Type
	thrown, fallback bool
}

// deadCatches notes for each clause whether nothing reaches it.
func (a *Analyzer) deadCatches(t ast.Try, points []throwPoint) {
	if !a.followsThrows() {
		a.flow.dead = append(a.flow.dead, make([]bool, t.Catches().Len())...)
		return
	}
	reporting := a.fn.trait == (codex.Class{}) && a.reports(deadCatchCodes)
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.caughtBefore.Reset()
	throwable := a.arena.Named(token.TextThrowable, types.Exact)
	open := a.flow.anything || anyOpen(points)
	for _, c := range t.Catches().All() {
		a.typeBuf = a.typeBuf[:mark]
		reached := false
		for _, name := range c.Types().All() {
			r, ok := codex.ClassNamed(name, a.src)
			if !ok {
				reached = true
				continue
			}
			if _, known := a.classNamed(r.Name); !known {
				reached = true
			}
			a.typeBuf = append(a.typeBuf, a.referred(r))
		}
		cl := catchClause{caught: a.typeBuf[mark:]}
		cl.thrown = !a.check.ContainedIn(&a.caughtBefore, throwable) && (a.flow.anything || a.remain(points))
		cl.fallback = a.declares(cl.caught, throwable) && !cl.thrown && open
		i := 0
		for _, name := range c.Types().All() {
			if _, ok := codex.ClassNamed(name, a.src); !ok {
				continue
			}
			caught := cl.caught[i]
			i++
			switch {
			case a.caughtIn(caught, cl, points, throwable):
				reached = true
			case !reporting:
			case a.check.ContainedIn(&a.caughtBefore, caught):
				a.report(named(AlreadyCaught, name.Span(), caught.Class()))
			default:
				a.report(named(DeadCatch, name.Span(), caught.Class()))
			}
		}
		a.noteUncaught(c, !reached)
		a.flow.dead = append(a.flow.dead, !reached)
		for _, caught := range cl.caught {
			a.caughtBefore.Add(caught)
		}
	}
}

func anyOpen(points []throwPoint) bool {
	return slices.ContainsFunc(points, throwPoint.open)
}

func (a *Analyzer) remain(points []throwPoint) bool {
	return slices.ContainsFunc(points, func(p throwPoint) bool { return p.open() || !a.check.ContainedIn(&a.caughtBefore, p.typ) })
}

func (a *Analyzer) caughtIn(caught types.Type, cl catchClause, points []throwPoint, throwable types.Type) bool {
	switch {
	case a.check.Contains(caught, throwable):
		return cl.thrown || cl.fallback
	case a.declares(cl.caught, throwable):
		return cl.fallback
	case a.check.ContainedIn(&a.caughtBefore, caught):
		return false
	}
	return a.flow.anything || slices.ContainsFunc(points, func(p throwPoint) bool { return !a.check.ContainedIn(&a.caughtBefore, p.typ) && a.overlaps(caught, p) })
}

func (a *Analyzer) overlaps(t types.Type, p throwPoint) bool {
	if !p.without.IsNil() && a.check.Contains(p.without, t) {
		return false
	}
	return !a.check.Disjoint(t, p.typ)
}

func (a *Analyzer) tooWideThrows(points []throwPoint) {
	if a.flow.anything || a.inClosure() || !a.reports(tooWideCodes) || !a.closedMember() {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for t := range a.fn.member.Throws() {
		for atom := range a.expand(a.arena.Import(t)).Atoms() {
			a.typeBuf = append(a.typeBuf, atom)
		}
	}
	declared := a.typeBuf[mark:]
	if !slices.ContainsFunc(declared, func(t types.Type) bool { return t.Kind() != types.KindVoid }) {
		return
	}
	for i, atom := range declared {
		if !settled(atom) && atom.Kind() != types.KindVoid || absorbed(a.check, declared, i) || a.thrownAs(atom, points) {
			continue
		}
		start := a.fn.member.Span().Start
		a.reportFormatted(TooWideThrowsType, ast.Span{Start: start, End: start}, []any{a.fn.subject.String(), atom.String()})
	}
}

func (a *Analyzer) voidThrows(points []throwPoint) {
	if a.inClosure() || !a.fn.voidThrows || !a.reports(throwsVoidCodes) {
		return
	}
	for _, p := range points {
		if p.origin == thrownImplicitly {
			continue
		}
		for atom := range p.typ.Atoms() {
			a.report(typed(ThrowsVoidViolated, p.at, a.fn.subject.String(), atom))
		}
	}
}

func declaresVoidThrows(m codex.Code) bool {
	declared := false
	for t := range m.Throws() {
		if t.Kind() != types.KindVoid {
			return false
		}
		declared = true
	}
	return declared
}

func absorbed(check *types.Checker, declared []types.Type, i int) bool {
	for j, other := range declared {
		if j != i && check.Contains(other, declared[i]) && (j < i || !check.Contains(declared[i], other)) {
			return true
		}
	}
	return false
}

func (a *Analyzer) thrownAs(declared types.Type, points []throwPoint) bool {
	return slices.ContainsFunc(points, func(p throwPoint) bool { return a.overlaps(declared, p) })
}

func (a *Analyzer) throwsTag(m codex.Member, head ast.Span) {
	if !a.reports(throwsTagCodes) {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for t := range m.Throws() {
		a.typeBuf = append(a.typeBuf, a.expand(a.arena.Import(t)))
	}
	declared := a.arena.Union(a.typeBuf[mark:]...)
	if declared.Kind() == types.KindVoid {
		return
	}
	if a.anyOf(declared, func(atom types.Type) bool {
		return atom.Kind() == types.KindVoid || a.unknownClass(atom) || a.notThrowable(atom)
	}) {
		a.report(typed(InvalidThrowsTag, head, m.Name(), declared))
	}
}

func (a *Analyzer) notThrowable(atom types.Type) bool {
	if !settled(atom) || !a.checkable(atom) || a.check.Contains(a.arena.Named(token.TextThrowable, types.Exact), atom) {
		return false
	}
	if atom.Kind() != types.KindNamed {
		return true
	}
	k, _ := a.classNamed(atom.Class())
	return !requiresAncestor(k.Decl()) && !anyRequiresAncestor(k)
}

func anyRequiresAncestor(k codex.Class) bool {
	for anc := range k.Ancestors() {
		if requiresAncestor(anc) {
			return true
		}
	}
	return false
}

func requiresAncestor(c codex.ClassLike) bool {
	if c.Kind() != symbols.Interface {
		return false
	}
	for h := range c.Inherits() {
		if h.Kind() == codex.InheritRequireExtends {
			return true
		}
	}
	return false
}

func (a *Analyzer) mayThrow(s *scope) { a.mayThrowAtMost(s, thrownAtMost{}) }

func (a *Analyzer) mayThrowAtMost(s *scope, thrown thrownAtMost) {
	catches := len(a.flow.catches)
	if n := len(a.flow.finals) - 1; n >= a.flow.base.finals && a.flow.finals[n].catches == catches {
		a.absorb(a.flow.finals[n].thrown, s)
	} else if catches > a.flow.base.catches {
		a.reachCatches(a.flow.catches[catches-1], s, thrown)
	} else if a.fn.thrown != nil {
		a.fn.thrown.throwing(a, s)
	}
}

func (a *Analyzer) throw(span ast.Span, thrown types.Type) {
	if a.quiet > 0 || !a.enabled.has(MissingThrowsDocblock) || !settled(thrown) || a.catchesAround(thrown) {
		return
	}
	site := throwSite{span: span, typ: thrown}
	if n := len(a.flow.thrown); n > 0 && a.flow.thrown[n-1] == site || a.reportedWithin(span, codes(UncaughtError), span) {
		return
	}
	a.flow.thrown = append(a.flow.thrown, site)
}

func (a *Analyzer) catchesAround(thrown types.Type) bool {
	for _, c := range a.flow.catches[a.flow.base.catches:] {
		if a.check.Contains(c.caught, thrown) {
			return true
		}
	}
	return false
}

func (a *Analyzer) undeclaredThrows(mark int) {
	if len(a.flow.thrown) == mark || !a.reports(codes(MissingThrowsDocblock)) {
		return
	}
	from, ok := a.throwing()
	if !ok {
		for _, site := range a.flow.thrown[mark:] {
			a.provenCaught(site.typ, site.span)
		}
		return
	}
	typeMark := len(a.typeBuf)
	for t := range from.Throws() {
		a.typeBuf = append(a.typeBuf, a.expand(a.arena.Import(t)))
	}
	declared := a.typeBuf[typeMark:]
	for _, site := range a.flow.thrown[mark:] {
		switch {
		case !a.declares(declared, site.typ):
			a.report(typed(MissingThrowsDocblock, site.span, a.fn.subject.String(), site.typ))
		case a.fn.inClass && destructor(from.Member) && a.reports(codes(UncaughtError)):
			a.breach(UncaughtError, site.span, msgDestructorThrows, a.fn.subject, site.typ)
		}
	}
	a.typeBuf = a.typeBuf[:typeMark]
}

func (a *Analyzer) throwing() (codex.Code, bool) {
	if a.fn.hooked != token.TextNone && !a.inClosure() {
		return a.fn.throws, true
	}
	m, ok := a.current()
	return m.Code(), ok
}

func (a *Analyzer) declares(declared []types.Type, thrown types.Type) bool {
	for _, t := range declared {
		if a.check.Contains(t, thrown) {
			return true
		}
	}
	return false
}

func (a *Analyzer) current() (codex.Member, bool) {
	switch {
	case a.inClosure(), a.fn.inClass && a.fn.member == (codex.Member{}):
		return codex.Member{}, false
	case a.fn.inClass:
		return methodOf(a.fn.class, a.fn.subject.name)
	}
	return a.functionSeen(a.fn.subject.name)
}
