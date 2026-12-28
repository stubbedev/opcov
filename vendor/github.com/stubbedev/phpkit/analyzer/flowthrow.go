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
	caught types.Type
	scope  *scope
	throws throwFrame
}

type finalizing struct {
	scope   *scope
	catches int
	exits   int
}

type covering struct {
	catches int
	finals  int
}

func (a *Analyzer) covering() covering {
	return covering{catches: len(a.flow.catches), finals: len(a.flow.finals)}
}

func (a *Analyzer) enterFinal() {
	left := a.fresh()
	left.exited = true
	a.flow.finals = append(a.flow.finals, finalizing{scope: left, catches: len(a.flow.catches), exits: len(a.exits)})
}

func (a *Analyzer) leaveFinal() *scope {
	n := len(a.flow.finals) - 1
	left := a.flow.finals[n].scope
	a.flow.finals = a.flow.finals[:n]
	return left
}

func (a *Analyzer) leaveThrough(target int, s *scope) {
	for _, f := range a.flow.finals[a.flow.base.finals:] {
		if target < f.exits {
			a.absorb(f.scope, s)
		}
	}
}

type throwSite struct {
	span ast.Span
	typ  types.Type
}

type throwOrigin uint8

const (
	thrownDirectly throwOrigin = iota
	thrownTagged
	thrownImplicitly
)

type throwPoint struct {
	typ     types.Type
	without types.Type
	origin  throwOrigin
	at      ast.Span
}

func (p throwPoint) open() bool { return p.origin >= thrownTagged }

type throwFrame struct {
	from     int
	anything bool
}

var (
	throwPointCodes = codes(DeadCatch, AlreadyCaught, TooWideThrowsType, ThrowsVoidViolated)
	deadCatchCodes  = codes(DeadCatch, AlreadyCaught)
	tooWideCodes    = codes(TooWideThrowsType)
	throwsVoidCodes = codes(ThrowsVoidViolated)
	throwsTagCodes  = codes(InvalidThrowsTag)
)

func (a *Analyzer) enterTry(t ast.Try, s *scope) bool {
	if t.Catches().Len() == 0 {
		return false
	}
	mark := len(a.typeBuf)
	for _, c := range t.Catches().All() {
		for _, name := range c.Types().All() {
			if class, ok := a.className(name, s); ok {
				a.typeBuf = append(a.typeBuf, a.arena.Named(class, types.Exact))
			}
		}
	}
	states := a.fresh()
	states.exited = true
	caught := a.arena.Union(a.typeBuf[mark:]...)
	a.flow.catches = append(a.flow.catches, catching{caught: caught, scope: states, throws: a.openThrows()})
	a.flow.covers = append(a.flow.covers, caught)
	a.typeBuf = a.typeBuf[:mark]
	return true
}

func (a *Analyzer) leaveTry(t ast.Try) (*scope, unreachable) {
	n := len(a.flow.catches) - 1
	c := a.flow.catches[n]
	a.flow.catches = a.flow.catches[:n]
	dead := a.deadCatches(t, a.flow.points[c.throws.from:])
	a.uncaught(t, c.throws)
	if !a.check.Contains(c.caught, a.arena.Named(token.TextThrowable, types.Exact)) {
		a.mayThrow(c.scope)
	}
	return c.scope, dead
}

type unreachable uint64

const unreachableClauses = 64

func (u unreachable) has(clause int) bool { return clause < unreachableClauses && u&(1<<clause) != 0 }

func (a *Analyzer) uncaught(t ast.Try, outer throwFrame) {
	implicit := a.flow.anything
	a.flow.anything = outer.anything
	if !a.enabled.intersects(throwPointCodes) {
		return
	}
	throwable := a.arena.Named(token.TextThrowable, types.Exact)
	if implicit {
		a.flow.points = append(a.flow.points, throwPoint{typ: throwable, origin: thrownImplicitly})
	}
	end := len(a.flow.points)
	for i := outer.from; i < end; i++ {
		p := a.flow.points[i]
		for atom := range p.typ.Atoms() {
			a.escapeCatches(t, throwPoint{typ: atom, without: p.without, origin: p.origin, at: p.at}, throwable)
		}
	}
	a.flow.points = append(a.flow.points[:outer.from], a.flow.points[end:]...)
}

func (a *Analyzer) escapeCatches(t ast.Try, p throwPoint, throwable types.Type) {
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
			caught := a.arena.Named(r.Name, types.Exact)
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
	a.flow.points = append(a.flow.points, p)
}

func (a *Analyzer) removeCaught(p throwPoint, caught types.Type) throwPoint {
	switch {
	case p.typ.Kind() == types.KindNever, !p.without.IsNil() && a.check.Contains(p.without, caught):
	case a.check.Contains(caught, p.typ):
		p.typ, p.without = a.arena.Never(), types.Type{}
	case p.typ.Kind() == types.KindNamed && strings.EqualFold(p.typ.Class(), token.TextThrowable) && throwableHalf(caught) != token.TextNone:
		p.typ, p.without = a.arena.Named(throwableHalf(caught), types.Exact), types.Type{}
	case a.check.Contains(p.typ, caught):
		p.without = a.arena.Union(p.without, caught)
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
	f := throwFrame{from: len(a.flow.points), anything: a.flow.anything}
	a.flow.anything = false
	return f
}

func (a *Analyzer) closeThrows(f throwFrame) {
	a.flow.points, a.flow.anything = a.flow.points[:f.from], f.anything
}

func (a *Analyzer) throwsAnything() { a.flow.anything, a.flow.threw = true, true }

func (a *Analyzer) throwsType(t types.Type, origin throwOrigin, at ast.Span) {
	a.provenCaught(t, at)
	a.noteThrow(t, origin, at)
}

func (a *Analyzer) noteThrow(t types.Type, origin throwOrigin, at ast.Span) {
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
	a.flow.threw = true
	if a.enabled.intersects(throwPointCodes) {
		a.flow.points = append(a.flow.points, throwPoint{typ: t, origin: origin, at: at})
	}
}

func (a *Analyzer) declaredThrows(m codex.Member, at ast.Span) {
	if !tagged(m) {
		a.throwsAnything()
		a.leaks(m, at)
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for t := range m.Throws() {
		a.typeBuf = append(a.typeBuf, a.expand(a.arena.Import(t)))
	}
	if t := a.arena.Union(a.typeBuf[mark:]...); t.Kind() != types.KindVoid {
		a.throwsType(t, thrownTagged, at)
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
	defer a.throwingWithin(e.ID())()
	a.convertedThrows(d, args, e.Span())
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
	case !a.cb.Builtin(d.member.File()) && d.kind == FunctionCall:
		a.declaredThrows(d.member, at)
	case !a.cb.Builtin(d.member.File()):
		a.declaredThrows(a.inheritedThrows(d.look), at)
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
	c, ok := a.knownCallee(args[firstArg].typ)
	if !ok {
		return declared{}, nil, false
	}
	kind := FunctionCall
	if c.class != (codex.Class{}) {
		kind = MethodCall
	}
	return declared{member: c.member, look: c.look, class: c.class, name: c.member.Name(), kind: kind, ok: true}, passed, true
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
	switch {
	case a.invokesCallback(codex.ConstructorArgs(n), declared{member: m}):
		a.throwsAnything()
	case a.cb.Builtin(m.File()) && extended:
		a.extensionThrows(throws, thrownCall{from: a, args: args}, n.Span())
	case tagged(documented):
		a.declaredThrows(documented, n.Span())
	case n.Expr().ID() != a.flow.throwing || !k.Extends(token.TextThrowable):
		a.throwsAnything()
		a.leaks(m, n.Span())
	}
}

func (a *Analyzer) inheritedThrows(look codex.Lookup) codex.Member {
	if from := look.ThrowsDoc(); !a.cb.Builtin(from.File()) {
		return from
	}
	return look.Member()
}

func tagged(m codex.Member) bool {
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
		if a.anyOf(a.arena.Import(p.Type()), func(t types.Type) bool { return t.Kind() == types.KindCallable || plainClosure(t) }) {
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
		if thrown, ok := a.evaluatedType(operand, mark); ok {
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
	case ast.KindInclude, ast.KindEval, ast.KindYield, ast.KindYieldFrom, ast.KindPropertyFetch:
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
	a.throwsAnything()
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
	a.traversalThrows(iterated, !f.Key().IsNil(), f.Subject().Span())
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
		a.conversionThrows(t, at)
		a.impureConversion(t, at)
		a.throwsAnything()
		a.impurity |= effectful
		a.impureAt()
	}
}

func (a *Analyzer) conversionThrows(t types.Type, at ast.Span) {
	if t.IsNil() {
		return
	}
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindNamed {
			continue
		}
		if k, ok := a.classNamed(atom.Class()); ok {
			if look, ok := k.Method(token.TextToString); ok {
				a.declaredThrows(a.inheritedThrows(look), at)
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
	past, caught     []types.Type
	thrown, fallback bool
}

func (a *Analyzer) deadCatches(t ast.Try, points []throwPoint) unreachable {
	if !a.enabled.intersects(throwPointCodes) {
		return 0
	}
	reporting := a.fn.trait == (codex.Class{}) && a.reports(deadCatchCodes)
	var dead unreachable
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	throwable := a.arena.Named(token.TextThrowable, types.Exact)
	open := a.flow.anything || anyOpen(points)
	for at, c := range t.Catches().All() {
		clause := len(a.typeBuf)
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
			a.typeBuf = append(a.typeBuf, a.arena.Named(r.Name, types.Exact))
		}
		cl := catchClause{past: a.typeBuf[mark:clause], caught: a.typeBuf[clause:]}
		cl.thrown = !a.declares(cl.past, throwable) && (a.flow.anything || a.remain(cl.past, points))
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
			case a.declares(cl.past, caught):
				a.report(named(AlreadyCaught, name.Span(), caught.Class()))
			default:
				a.report(named(DeadCatch, name.Span(), caught.Class()))
			}
		}
		a.noteUncaught(c, !reached)
		if !reached && at < unreachableClauses {
			dead |= 1 << at
		}
	}
	return dead
}

func anyOpen(points []throwPoint) bool {
	return slices.ContainsFunc(points, throwPoint.open)
}

func (a *Analyzer) remain(past []types.Type, points []throwPoint) bool {
	return slices.ContainsFunc(points, func(p throwPoint) bool { return p.open() || !a.declares(past, p.typ) })
}

func (a *Analyzer) caughtIn(caught types.Type, cl catchClause, points []throwPoint, throwable types.Type) bool {
	switch {
	case a.check.Contains(caught, throwable):
		return cl.thrown || cl.fallback
	case a.declares(cl.caught, throwable):
		return cl.fallback
	case a.declares(cl.past, caught):
		return false
	}
	return a.flow.anything || slices.ContainsFunc(points, func(p throwPoint) bool { return !a.declares(cl.past, p.typ) && a.overlaps(caught, p) })
}

func (a *Analyzer) overlaps(t types.Type, p throwPoint) bool {
	if !p.without.IsNil() && a.check.Contains(p.without, t) {
		return false
	}
	return a.check.Intersect(a.arena, t, p.typ).Kind() != types.KindNever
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

func declaresVoidThrows(m codex.Member) bool {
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

func (a *Analyzer) mayThrow(s *scope) {
	catches := len(a.flow.catches)
	for i := len(a.flow.finals) - 1; i >= a.flow.base.finals && a.flow.finals[i].catches == catches; i-- {
		a.absorb(a.flow.finals[i].scope, s)
	}
	if catches > a.flow.base.catches {
		a.absorb(a.flow.catches[catches-1].scope, s)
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
	member, ok := a.current()
	if !ok {
		a.undeclarableThrows(a.flow.thrown[mark:])
		return
	}
	typeMark := len(a.typeBuf)
	for t := range member.Throws() {
		a.typeBuf = append(a.typeBuf, a.expand(a.arena.Import(t)))
	}
	declared := a.typeBuf[typeMark:]
	for _, site := range a.flow.thrown[mark:] {
		if !a.declares(declared, site.typ) {
			a.report(typed(MissingThrowsDocblock, site.span, a.fn.subject.String(), site.typ))
		}
	}
	a.typeBuf = a.typeBuf[:typeMark]
}

// undeclarableThrows checks the errors that a closure or a property hook throws,
// for which only a hook has a place to declare them.
func (a *Analyzer) undeclarableThrows(sites []throwSite) {
	if a.fn.hooked != token.TextNone {
		look, _ := a.fn.class.Property(a.fn.hooked)
		if look.Member().Body()&(codex.ThrowingGetHook|codex.ThrowingSetHook) != 0 {
			return
		}
	}
	for _, site := range sites {
		a.provenCaught(site.typ, site.span)
	}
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
		look, ok := a.fn.class.Method(a.fn.subject.name)
		return look.Member(), ok
	}
	return a.cb.Function(a.fn.subject.name)
}
