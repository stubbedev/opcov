package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type evaluation struct {
	id ast.NodeID
	valued
	decision
	undeclared bool
}

type yielded struct{ key, value types.Type }

type flow struct {
	doubts     bool
	evaluated  []evaluation
	sought     int
	replaced   []replacedValue
	optional   int
	last       ast.NodeID
	introduced ast.NodeID
	statement  ast.NodeID
	voided     ast.NodeID
	unreached  bool
	unused     []ast.NodeID
	unusedAt   int
	catches    []catching
	clauses    []clauseStates
	atMost     thrownAtMost
	base       covering
	covers     []types.Type
	dead       []bool
	coverFrom  int
	thrown     []throwSite
	points     []throwPoint
	anything   bool
	// open tells that anything may be thrown here by more than the code that rec.unstated has.
	open     bool
	threw    bool
	natively bool
	noted    []ast.NodeID
	throwing ast.NodeID
	escaped  ast.NodeID
	// first is what is evaluated before it comes to its place in the statement.
	first ast.NodeID
	// iterating is what a foreach gives the next item of an array, which it still holds with
	// the ones before.
	iterating ast.NodeID
	// computed is a target that is given what is computed from its own value, or what was
	// written to a part of it or through a reference: no object is let go for that.
	computed ast.NodeID
	// filled is a target of ??=, of whose write provenFill tells.
	filled ast.NodeID
	// fresh is a target that is given a value where it surely holds nothing.
	fresh ast.NodeID
	// spared is the path of a target that lets nothing go where the next statement writes it.
	spared string
	// kept is an expression whose object a variable takes at once.
	kept         ast.NodeID
	returnedTest ast.NodeID
	asserted     []assertedArg
	uses         []variableUse
	aliases      uint32
	returned     []types.Type
	yielded      []yielded
	overflown    overflow
	doubtful     bool
	missable     bool
	mixed        mixedAssignments
	mixedResult  bool
	undeclared   types.Type
	converted    types.Type
	result       valued
	notes        writeNotes
	finallies    int
	leaving      []exitPoint
	ends         []ast.NodeID
	endsFrom     int
	unreturned   []ast.Span
	finals       []finalizing
	leftThrown   []*thrownCaptures
}

func (a *Analyzer) unknownType(e ast.Expr, s *scope) types.Type {
	if v, ok := dimRoot(e); ok {
		if held, _ := s.get(ast.VariableName(a.src.Text, v)); held.nothingKnown() {
			return a.arena.UntoldMixed()
		}
	}
	if a.namesMissing(e) {
		return a.arena.UnresolvedMixed()
	}
	return a.arena.Mixed(types.MixedAny)
}

func (a *Analyzer) namesMissing(e ast.Expr) bool {
	var name ast.Expr
	switch e.Kind() {
	case ast.KindMethodCall:
		name = ast.Narrow[ast.MethodCall](e).Name()
	case ast.KindStaticCall:
		name = ast.Narrow[ast.StaticCall](e).Name()
	case ast.KindPropertyFetch:
		name = ast.Narrow[ast.PropertyFetch](e).Name()
	case ast.KindStaticPropertyFetch:
		p, ok := ast.As[ast.Variable](ast.Narrow[ast.StaticPropertyFetch](e).Name())
		return ok && ast.VariableName(a.src.Text, p) != token.TextNone
	case ast.KindCall:
		return ast.Narrow[ast.Call](e).Callee().Kind() == ast.KindConstFetch
	case ast.KindConstFetch, ast.KindClassConstFetch, ast.KindArrayDimFetch, ast.KindBinary, ast.KindUnary, ast.KindCast:
		return true
	}
	if name.IsNil() {
		return false
	}
	_, named := codex.MemberName(name, a.src.Text)
	return named
}

func (a *Analyzer) settle(e ast.Expr, s *scope) types.Type {
	mark := len(a.flow.evaluated)
	if taken, ok := s.effectOf(e); ok && (writes(e) || !a.rerunning) {
		a.flow.evaluated = append(a.flow.evaluated, taken)
		if a.rerunning {
			a.writeAgain(e, taken, s)
		}
		return taken.typ
	}
	if a.quiet > 0 {
		if kept, spent := a.rereads.spentExpr(e); spent {
			a.flow.evaluated = append(a.flow.evaluated, kept)
			return kept.typ
		}
	}
	threw, unreached, around := a.entersThrowing(), a.entersScope(s), a.entersWithin(s)
	outer, using := a.sources, a.entersUse(e.ID())
	t := a.exprType(e, s)
	if t.IsNil() && !a.creates(e) && !fetchesConstant(e) {
		t = a.unknownType(e, s)
	}
	if a.followsResources() {
		t = a.perhapsClosed(e, t, s)
	}
	a.sources = outer
	sources := a.takeSourced()
	v := a.valueOf(e, t, sources, mark, s)
	truth, doubted := undecidable, a.flow.doubts && a.doubtedSince(mark) && a.isDoubted(e, mark, s)
	if doubted && !isLogical(e) {
		t = a.unlessDecided(t)
		if m, ok := ast.As[ast.Match](e); ok && !a.matchesDoubted(m, mark) {
			a.exhaustive(m, mark)
		}
	} else {
		t, truth = a.conclude(e, t, mark, s)
	}
	v = a.concluded(v, t, truth)
	v.doubted = v.doubted || doubted && !givesOwn(e)
	if a.rec != nil && sources.resolved > 0 {
		a.noteFact(e, factEnforced, factDocumented, sources.declares(a.arena.Unjoined(t)))
	}
	operand, op, steps := stepped(e)
	if steps && !a.peeking() {
		a.step(operand, op, s)
	}
	if as, ok := ast.As[ast.Assign](e); ok && as.ByRef() {
		a.propertyReferenced(as.Value(), s)
		a.link(as, s)
		a.writtenByName(as.Value(), s)
	}
	if s.references.live() > 0 {
		a.followChanges(e, s)
	}
	if c, ok := ast.As[ast.Call](e); ok && a.writesByName(c) {
		a.extract(c, mark, s)
	}
	if name, _, ok := a.calledFunction(e); ok {
		a.functionRan(name, s)
	}
	escaped := a.flow.escaped == e.ID()
	a.flow.escaped = 0
	if canThrow(e) && !escaped || !a.peeking() && a.catching() && a.propertyMayThrow(e, mark) {
		left := a.leftByThrowing(e, s)
		a.mayThrowAtMost(left, a.expressionThrowsAtMost(e, mark))
		if left != s {
			a.release(left)
		}
	}
	a.throwsAt(e, mark, s)
	a.implicitCalls(e, mark, s)
	a.opensByProperty(e)
	a.followedOperation(e, mark, s)
	ran := a.ranImplicitly || a.foreign.implicitly
	a.implicitlyRan(s, e.Node())
	if as, ok := ast.As[ast.Assign](e); ok && ran {
		a.noteOutwritten(as.Target(), s)
	}
	a.within, a.useSite = around, using
	a.noteThrown(e.ID(), threw)
	a.flow.unreached = unreached
	v = a.handedOn(e, v)
	undeclared := a.undeclaredProperty(e, mark)
	a.noteDeclared(e, v.typ, undeclared)
	result := evaluation{e.ID(), v, truth, undeclared}
	a.flow.evaluated = append(a.flow.evaluated[:mark], result)
	if a.quiet > 0 {
		a.rereads.keepExpr(result)
	}
	if (steps || compounds(e) || a.flow.first == e.ID()) && !a.peeking() {
		s.effects = append(s.effects, result)
	}
	return v.typ
}

func (a *Analyzer) writeAgain(e ast.Expr, taken evaluation, s *scope) {
	operand, op, steps := stepped(e)
	switch {
	case !steps:
		a.assign(ast.Narrow[ast.Assign](e).Target(), taken.valued, s)
	case e.Kind() == ast.KindPostfix:
		a.assign(operand, a.steppedValue(op, taken.valued), s)
	default:
		a.assign(operand, taken.valued, s)
	}
}

func compounds(e ast.Expr) bool {
	as, ok := ast.As[ast.Assign](e)
	return ok && as.Op() != token.Equals && as.Op() != token.CoalesceEqual
}

func (s *scope) effectOf(e ast.Expr) (evaluation, bool) {
	for _, taken := range s.effects {
		if taken.id == e.ID() {
			return taken, true
		}
	}
	return evaluation{}, false
}

func (a *Analyzer) peeking() bool { return a.quiet > a.performing }

func (a *Analyzer) perform(s *scope) func() {
	s.effects = s.effects[:0]
	return a.performAgain()
}

func (a *Analyzer) performAgain() func() {
	outer := a.performing
	a.performing = a.quiet
	return func() { a.performing = outer }
}

func stepped(e ast.Expr) (ast.Expr, token.Kind, bool) {
	switch e.Kind() {
	case ast.KindPostfix:
		p := ast.Narrow[ast.Postfix](e)
		return p.Operand(), p.Op(), true
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](e)
		if u.Op() != token.Increment && u.Op() != token.Decrement {
			return ast.Expr{}, 0, false
		}
		return u.Operand(), u.Op(), true
	}
	return ast.Expr{}, 0, false
}

func (a *Analyzer) step(operand ast.Expr, op token.Kind, s *scope) {
	if v, ok := ast.As[ast.Variable](operand); ok {
		name := ast.VariableName(a.src.Text, v)
		if current, ok := s.get(name); ok {
			a.provenStep(op, operand, current.typ, s)
			next := a.steppedValue(op, current.valued)
			a.indexStepped(name, op, s, func() { s.set(name, next) })
			a.mixedAssigned(operand, next.typ, s)
			a.referenceWritten(name, operand.Span(), s)
			a.foreachReferenceWritten(name, operand.Span(), s)
			a.handedWritten(operand, next, s)
		}
		return
	}
	a.onlyAssigned(operand, s)
	rec := a.rec
	a.rec = nil
	held := a.quietly(operand, s)
	a.rec = rec
	if d, ok := ast.As[ast.ArrayDimFetch](operand); ok {
		a.writtenKey(a.quietly(d.Array(), s).typ, a.quietly(d.Dim(), s).typ, d, s)
	}
	a.provenStep(op, operand, held.typ, s)
	next := a.steppedValue(op, held)
	a.propertyModified(operand, s)
	outer := a.enterComputed(operand)
	a.overwrite(operand, next, s)
	a.flow.computed = outer
	a.mixedAssigned(operand, next.typ, s)
}

func stepOperator(op token.Kind) token.Kind {
	if op == token.Decrement {
		return token.Minus
	}
	return token.Plus
}

func (a *Analyzer) steppedValue(op token.Kind, v valued) valued {
	return v.each(func(t types.Type) types.Type { return a.stepped(op, t) }).overflowing(a.stepOverflows(op, v))
}

func (a *Analyzer) stepped(op token.Kind, t types.Type) types.Type {
	one := a.arena.IntLit(1)
	by, step := stepOperator(op), consteval.Increment
	if op == token.Decrement {
		step = consteval.Decrement
	}
	if a.allOf(t, isNumber) {
		return a.arithmetic(by, t, one)
	}
	if next, constant := a.arena.MapConstants(t, step); constant {
		return next
	}
	if isUnknown(t) && !a.infersUndeclared() {
		number := a.operation(by, t, one)
		switch {
		case op == token.Increment || a.neverNull(t):
			return number
		case isUnknown(number):
			return a.arena.UnionInMixed(a.arena.Null(), number)
		}
		return a.arena.Benevolent(a.arena.Null(), number)
	}
	return a.steppedAtoms(op, t)
}

func (a *Analyzer) link(as ast.Assign, s *scope) {
	target, ok := ast.As[ast.Variable](as.Target())
	if !ok {
		return
	}
	source, ok := ast.As[ast.Variable](as.Value())
	if !ok {
		return
	}
	ti, si := s.find(ast.VariableName(a.src.Text, target)), s.find(ast.VariableName(a.src.Text, source))
	if ti < 0 || si < 0 {
		return
	}
	if s.vars.at(si).alias == 0 {
		a.flow.aliases++
		s.vars.edit(si).alias = a.flow.aliases
	}
	s.vars.edit(ti).alias = s.vars.at(si).alias
	s.vars.edit(ti).exposed = s.vars.at(si).exposed
}

func canThrow(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew, ast.KindThrow, ast.KindInclude:
		return true
	}
	return false
}

func (a *Analyzer) catching() bool {
	return len(a.flow.catches) > a.flow.base.catches || len(a.flow.finals) > a.flow.base.finals
}

func (a *Analyzer) propertyMayThrow(e ast.Expr, mark int) bool {
	if fetch, ok := ast.As[ast.PropertyFetch](e); ok {
		return a.hookMayThrow(fetch, getHook, mark)
	}
	assign, ok := ast.As[ast.Assign](e)
	return ok && a.targetMayThrow(assign.Target(), mark)
}

func (a *Analyzer) targetMayThrow(target ast.Expr, mark int) bool {
	if fetch, ok := ast.As[ast.PropertyFetch](target); ok {
		return a.hookMayThrow(fetch, setHook, mark)
	}
	for _, item := range codex.Destructured(target).All() {
		if !item.IsNil() && a.targetMayThrow(item.Value(), mark) {
			return true
		}
	}
	return false
}

func (a *Analyzer) hookMayThrow(fetch ast.PropertyFetch, hook hookKind, mark int) bool {
	if fetch.Name().Kind() != ast.KindIdentifierExpr {
		return true
	}
	undeclared := hook == setHook
	receiver, ok := a.evaluatedType(fetch.Object(), mark)
	if !ok {
		return undeclared
	}
	name := fetch.Name().Span().Text(a.src.Text)
	return a.anyOf(receiver, func(atom types.Type) bool {
		if atom.Kind() != types.KindNamed {
			return undeclared && atom.Kind() != types.KindNull
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			return undeclared
		}
		look, ok := a.reachedOn(k, name, codex.Class.Property).Property(name)
		if !ok {
			return undeclared
		}
		return a.mayRunHook(look, hook)
	})
}

func (a *Analyzer) evaluatedType(e ast.Expr, mark int) (types.Type, bool) {
	ev, ok := a.evaluation(e, mark)
	return a.followedType(ev), ok
}

func (a *Analyzer) followedType(ev evaluation) types.Type {
	if a.flow.natively {
		return ev.native
	}
	return ev.typ
}

func (a *Analyzer) evaluation(e ast.Expr, mark int) (evaluation, bool) {
	if e.IsNil() {
		return evaluation{}, false
	}
	id := e.ID()
	for i, ev := range a.flow.evaluated[mark:] {
		if ev.id == id {
			a.flow.sought += i + 1
			return ev, true
		}
	}
	a.flow.sought += len(a.flow.evaluated) - mark
	return evaluation{}, false
}

// evaluationsInTurn finds the evaluations of many parts of one expression that are
// asked for in the order they were evaluated in.
func (a *Analyzer) evaluationsInTurn(mark int) func(ast.Expr) (evaluation, bool) {
	at := mark
	return func(e ast.Expr) (evaluation, bool) {
		for i := at; i < len(a.flow.evaluated); i++ {
			if a.flow.evaluated[i].id == e.ID() {
				a.flow.sought += i + 1 - at
				at = i + 1
				return a.flow.evaluated[i], true
			}
		}
		return a.evaluation(e, mark)
	}
}

func (a *Analyzer) truthAfter(e ast.Expr) decision {
	n := len(a.flow.evaluated)
	if n == 0 || a.flow.evaluated[n-1].id != e.ID() {
		return undecidable
	}
	return a.evaluatedTruth(a.flow.evaluated[n-1])
}

func (a *Analyzer) walkBody(body ast.Block, s *scope) {
	base, thrown, returned := a.flow.base, len(a.flow.thrown), len(a.flow.returned)
	undeclared, converted, overflown, doubtful, missable := a.flow.undeclared, a.flow.converted, a.flow.overflown, a.flow.doubtful, a.flow.missable
	a.flow.base, a.flow.undeclared, a.flow.converted, a.flow.overflown, a.flow.doubtful, a.flow.missable = a.covering(), types.Type{}, types.Type{}, inRange, false, false
	defer a.uncovered()()
	defer a.leavesReach(a.entersBody())
	outside := a.flow.leftThrown
	a.flow.leftThrown = outside[len(outside):]
	defer func() { a.flow.leftThrown = outside }()
	throws, scopes := a.openThrows(), a.recordedScopes()
	notes := a.flow.notes.nest()
	a.resetReferences()
	endsFrom, unreturned := a.flow.endsFrom, len(a.flow.unreturned)
	a.flow.endsFrom = len(a.flow.ends)
	a.flow.ends = endsOf(body.Stmts(), a.flow.ends)
	mixed := a.flow.mixed.nest()
	a.flow.mixed.lost = mixed.lost && a.inClosure() || a.takesUnknownClass(s)
	a.repeatedInBlock(body.Stmts())
	a.jumpsBack(body.Node(), body.Stmts(), s)
	a.block(body.Stmts(), s)
	a.dropJumps()
	s.exited = s.exited || s.nativeDead > 0 && a.infersAsPsalm()
	a.reportMixedAssignments(mixed)
	if !s.exited {
		a.provenPromises(ast.Expr{}, a.arena.Null(), a.fn.end(), s)
	}
	a.endReferences(s)
	if !s.exited {
		a.spentLeft(a.fn.end(), s)
		a.returnedNoReference(a.fn.end())
		if s.dead == 0 || a.fn.member == (codex.Member{}) || !a.fn.member.Native().IsNil() {
			a.missingReturn(body, a.flow.returned[returned:], a.flow.unreturned[unreturned:])
		}
		a.flow.returned = append(a.flow.returned, a.arena.Void())
	}
	a.flow.ends, a.flow.endsFrom, a.flow.unreturned = a.flow.ends[:a.flow.endsFrom], endsFrom, a.flow.unreturned[:unreturned]
	a.flow.mixedResult = false
	a.flow.result = valued{}
	if a.inClosure() || a.fn.followed {
		ends := a.flow.returned[returned:]
		if !s.exited && !a.fn.returns.IsNil() && slices.ContainsFunc(ends, returnsValue) {
			ends = ends[:len(ends)-1]
		}
		result := a.inferredReturn(ends)
		a.flow.mixedResult = a.whollyMixed(result)
		if a.generator() {
			result = a.generatorOf(result)
		}
		a.flow.result = a.gatheredFrom(certain(result), a.flow.overflown).doubting(a.flow.doubtful).missing(a.flow.missable)
		if a.inClosure() {
			a.returnDeclaration(ends)
		}
	} else {
		a.tooWideReturn(a.flow.returned[returned:])
		a.returnDeclaration(a.flow.returned[returned:])
		a.generatorDeclaration()
	}
	a.flow.returned, a.flow.undeclared, a.flow.converted = a.flow.returned[:returned], undeclared, converted
	a.flow.overflown, a.flow.doubtful, a.flow.missable = overflown, doubtful, missable
	a.undeclaredThrows(thrown)
	a.tooWideThrows(a.flow.points[throws.from:])
	a.voidThrows(a.flow.points[throws.from:])
	a.notesThrown(body.Node(), throws, bodyEnd{falls: !s.exited, released: a.notesReleased(body.Node(), scopes, s, everyVariable)})
	a.closeThrows(throws)
	a.flow.thrown, a.flow.base = a.flow.thrown[:thrown], base
	a.unused(body)
	a.deadWrites(body)
	a.flow.notes.leave(notes)
}

func (a *Analyzer) block(stmts ast.Nodes[ast.Stmt], s *scope) {
	live, dead := !s.exited, s.dead
	if !live {
		for _, st := range stmts.All() {
			a.noteSkipped(st, true)
		}
	}
	if stmts.Len() == 0 {
		return
	}
	outer := a.flow.mixed.enterBlock(stmts.At(0).Span().Start)
	defer func() { a.flow.mixed.blockStart = outer }()
	var last ast.Stmt
	for i, st := range stmts.All() {
		if l, ok := ast.As[ast.Label](st); ok {
			a.land(l.Name().Span().Text(a.src.Text), s)
			live = !s.exited
		}
		if live && last != (ast.Stmt{}) && (s.exited || s.dead > dead) && reachable(st) && !a.fn.asksUser {
			a.report(named(UnreachableCode, st.Span(), terminator(last, a.src.Text)))
			live = false
		}
		if a.knownForeign() {
			return
		}
		if !s.exited {
			a.flow.last = 0
			if i+1 < stmts.Len() && a.exemptsLast() {
				a.flow.last = lastCondition(st, stmts.At(i+1))
			}
			lost := a.enterStatement(st, s)
			run := a.rereads.enterRun()
			a.stmt(st, s)
			a.rereads.run = run
			a.noteEnd(st, s.exited)
			if i+1 == stmts.Len() {
				a.stmtEnded(st, s)
			}
			a.leaveStatement(st, lost, s)
			last = st
			continue
		}
		a.declaration(st.Node(), s)
	}
}

func (a *Analyzer) goTo(g ast.Goto, s *scope) {
	if !s.exited {
		a.fn.gotos = append(a.fn.gotos, jumped{label: g.Label().Span().Text(a.src.Text), scope: a.clone(s)})
	}
	s.exited = true
}

func (a *Analyzer) land(label string, s *scope) {
	pending := a.fn.gotos[:0]
	for _, j := range a.fn.gotos {
		if j.label != label {
			pending = append(pending, j)
			continue
		}
		a.absorb(s, j.scope)
		a.release(j.scope)
	}
	a.fn.gotos = pending
	for _, j := range a.fn.back {
		if j.label == label {
			a.absorb(s, j.scope)
		}
	}
}

func (a *Analyzer) jumpsBack(body ast.Node, stmts ast.Nodes[ast.Stmt], s *scope) {
	if !a.repeatsLabel(stmts) {
		return
	}
	reading := a.enterRereads(body.ID())
	defer a.leaveRereads()
	first, start := 1, a.clone(s)
	if from, resumed := a.keptJumps(reading); resumed {
		first = widenAfter
		if a.generalizeUnsettled(start, from) {
			a.release(start)
			return
		}
	}
	defer func() { a.keepJumps(reading, start) }()
	issues, thrown, points := len(a.issues), len(a.flow.thrown), len(a.flow.points)
	returned := len(a.flow.returned)
	a.quiet++
	defer func() {
		a.quiet--
		a.flow.returned = a.flow.returned[:returned]
	}()
	for round := first; ; round++ {
		pass := a.clone(start)
		stop := a.perform(pass)
		a.block(stmts, pass)
		stop()
		a.release(pass)
		a.issues, a.flow.thrown, a.flow.points = a.issues[:issues], a.flow.thrown[:thrown], a.flow.points[:points]
		back := a.joinedJumps(a.fn.gotos)
		a.fn.gotos = nil
		if round >= widenAfter {
			for i, j := range back {
				if k := slices.IndexFunc(a.fn.back, j.sameLabel); k >= 0 {
					a.widen(back[i].scope, a.fn.back[k].scope, round)
					back[i].scope.limitFacts(a.fn.back[k].scope, round)
				}
			}
		}
		converged := a.sameJumps(a.fn.back, back)
		if !converged && !a.goesOn(reading, round) {
			back = a.generalizedJumps(back)
			converged = a.sameJumps(a.fn.back, back)
		}
		a.releaseJumps(a.fn.back)
		a.fn.back = back
		if converged {
			return
		}
	}
}

func (a *Analyzer) sameJumps(x, y []jumped) bool {
	return slices.EqualFunc(x, y, func(x, y jumped) bool { return x.sameLabel(y) && a.same(x.scope, y.scope) })
}

// generalizedJumps joins each jump with the one to the same label the round before, and
// keeps those that only that round made.
func (a *Analyzer) generalizedJumps(back []jumped) []jumped {
	for _, held := range a.fn.back {
		if i := slices.IndexFunc(back, held.sameLabel); i >= 0 {
			a.generalizeUnsettled(back[i].scope, held.scope)
			continue
		}
		back = append(back, jumped{label: held.label, scope: a.clone(held.scope)})
	}
	slices.SortFunc(back, func(x, y jumped) int { return strings.Compare(x.label, y.label) })
	return back
}

func (j jumped) sameLabel(o jumped) bool { return j.label == o.label }

func (a *Analyzer) joinedJumps(jumps []jumped) []jumped {
	joined := jumps[:0]
	for _, j := range jumps {
		if i := slices.IndexFunc(joined, j.sameLabel); i >= 0 {
			a.absorb(joined[i].scope, j.scope)
			a.release(j.scope)
			continue
		}
		joined = append(joined, j)
	}
	return joined
}

func (a *Analyzer) repeatsLabel(stmts ast.Nodes[ast.Stmt]) bool {
	var passed []string
	repeats := false
	visit := func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindLabel:
			passed = append(passed, ast.Narrow[ast.Label](n).Name().Span().Text(a.src.Text))
		case ast.KindGoto:
			repeats = repeats || slices.Contains(passed, ast.Narrow[ast.Goto](n).Label().Span().Text(a.src.Text))
		case ast.KindClosure, ast.KindFunctionDecl, ast.KindClassDecl, ast.KindTraitDecl, ast.KindEnumDecl:
			return false
		}
		return !repeats
	}
	for _, st := range stmts.All() {
		ast.Walk(st, visit)
	}
	return repeats
}

func reachable(st ast.Stmt) bool {
	switch st.Kind() {
	case ast.KindNop, ast.KindInlineHTML, ast.KindFunctionDecl, ast.KindHaltCompiler:
		return false
	}
	return !isDeclaration(st.Node())
}

func (a *Analyzer) exemptsLast() bool { return !a.infersAsPsalm() }

func lastCondition(st, next ast.Stmt) ast.NodeID {
	i, ok := ast.As[ast.If](st)
	if !ok || !i.Else().IsNil() || !throws(next) {
		return 0
	}
	if n := i.ElseIfs().Len(); n > 0 {
		return i.ElseIfs().At(n - 1).Cond().ID()
	}
	return i.Cond().ID()
}

func throws(st ast.Stmt) bool {
	e, ok := ast.As[ast.ExprStmt](st)
	return ok && e.Expr().Kind() == ast.KindThrow
}

func terminator(st ast.Stmt, src string) string {
	switch st.Kind() {
	case ast.KindReturn:
		return token.TextReturn
	case ast.KindBreak:
		return token.TextBreak
	case ast.KindContinue:
		return token.TextContinue
	case ast.KindIf:
		return token.TextIf
	case ast.KindSwitch:
		return token.TextSwitch
	case ast.KindTry:
		return token.TextTry
	case ast.KindWhile:
		return token.TextWhile
	case ast.KindDoWhile:
		return token.TextDo
	case ast.KindFor:
		return token.TextFor
	case ast.KindForeach:
		return token.TextForeach
	case ast.KindGoto:
		return token.TextGoto
	case ast.KindExprStmt:
		e := ast.Narrow[ast.ExprStmt](st).Expr()
		switch e.Kind() {
		case ast.KindThrow:
			return token.TextThrow
		case ast.KindExit:
			return token.TextExit
		case ast.KindCall:
			return ast.Narrow[ast.Call](e).Callee().Span().Text(src)
		}
		return e.Span().Text(src)
	}
	return st.Span().Text(src)
}

func (a *Analyzer) inferredReturn(returned []types.Type) types.Type {
	if len(returned) == 0 {
		return a.arena.Never()
	}
	for _, t := range returned {
		if t.IsNil() {
			return t
		}
	}
	values := slices.ContainsFunc(returned, returnsValue)
	mark := len(a.typeBuf)
	for _, t := range returned {
		if values && t.Kind() == types.KindVoid {
			t = a.arena.Null()
		}
		a.typeBuf = append(a.typeBuf, t)
	}
	t := a.arena.Union(a.typeBuf[mark:]...)
	a.typeBuf = a.typeBuf[:mark]
	return t
}

func returnsValue(t types.Type) bool { return t.Kind() != types.KindVoid }

func (a *Analyzer) lambdaReturn(declared, inferred types.Type) types.Type {
	switch {
	case declared.IsNil():
		return inferred
	case inferred.IsNil():
		return a.ownStatics(declared)
	case inferred.Kind() == types.KindNever:
		return inferred
	}
	return a.ownStatics(a.narrowed(declared, inferred))
}

func (a *Analyzer) missingReturn(body ast.Block, returned []types.Type, ends []ast.Span) {
	if a.fn.returns.IsNil() || !a.reports(codes(MissingReturnStatement)) || a.generator() {
		return
	}
	declared, native := a.writtenReturn()
	if declared.Kind() != types.KindNever && (native.Kind() == types.KindVoid || a.anyOf(declared, returnsNothing) && !a.mixedNeedsReturn(declared, native)) {
		return
	}
	if len(ends) == 0 || a.infersAsPsalm() {
		a.report(typed(MissingReturnStatement, a.missingReturnSpan(body, declared, returned), a.fn.subject.String(), declared))
		return
	}
	for _, end := range ends {
		a.report(typed(MissingReturnStatement, end, a.fn.subject.String(), declared))
	}
}

func (a *Analyzer) missingReturnSpan(body ast.Block, declared types.Type, returned []types.Type) ast.Span {
	if len(returned) == 0 && !a.fn.closure && a.fn.member != (codex.Member{}) && a.infersAsPsalm() && !a.anyOf(declared, isNull) {
		return a.returnDeclarationSpan(a.fn.member)
	}
	if n := body.Stmts().Len(); n > 0 {
		return body.Stmts().At(n - 1).Span()
	}
	return body.Span()
}

func (a *Analyzer) writtenReturn() (declared, native types.Type) {
	m := a.fn.member
	if m == (codex.Member{}) {
		return a.declaredReturn(), types.Type{}
	}
	if doc := m.DocType(); a.infersAsPsalm() && !doc.IsNil() && codex.ImpliesReturn(m.Name()) {
		return a.expand(a.arena.Import(doc)), types.Type{}
	}
	return a.declaredReturn(), m.Native()
}

func (a *Analyzer) mixedNeedsReturn(declared, native types.Type) bool {
	if declared.Kind() != types.KindMixed || a.fn.member == (codex.Member{}) {
		return false
	}
	return native.Kind() == types.KindMixed || native.IsNil() && declared.Explicit() && a.features&FeatureReportMixedMissingReturn != 0
}

func returnsNothing(t types.Type) bool {
	switch t.Kind() {
	case types.KindVoid, types.KindMixed:
		return true
	}
	return false
}

var bufferDeltas = map[string]int64{
	functionObStart: 1, functionObGetClean: -1, functionObGetFlush: -1, functionObEndClean: -1, functionObEndFlush: -1,
}

const (
	functionFopen           = "fopen"
	functionFile            = "file"
	functionFileGetContents = "file_get_contents"
	functionReadfile        = "readfile"
	functionCopy            = "copy"
	functionGetHeaders      = "get_headers"

	responseHeaders = "http_response_header"
)

// opensURLs holds the functions that open a URL. PHP then sets a variable of its own in the
// scope of the caller.
var opensURLs = map[string]bool{
	functionFopen: true, functionFile: true, functionFileGetContents: true, functionReadfile: true,
	functionCopy: true, functionGetHeaders: true, functionLoadXMLFile: true,
}

func (a *Analyzer) functionRan(name string, s *scope) {
	if delta, ok := bufferDeltas[name]; ok {
		level, known := s.buffering()
		if !known {
			level = a.arena.IntRange(types.Range{HasMin: true})
		}
		s.buffer(a.arithmetic(token.Plus, level, a.arena.IntLit(delta)))
	}
	if opensURLs[name] {
		s.maySet(responseHeaders)
	}
}

func (a *Analyzer) generate(key, value types.Type) {
	a.flow.yielded = append(a.flow.yielded, yielded{key: key, value: value})
}

func (a *Analyzer) joinedYields(part func(yielded) types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, y := range a.flow.yielded[a.fn.yieldedFrom:] {
		a.typeBuf = append(a.typeBuf, part(y))
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) yieldedPart(e ast.Expr, t types.Type, absent func(*types.Arena) types.Type) types.Type {
	if e.IsNil() {
		return absent(a.arena)
	}
	return t
}

const (
	generatorValue  = 1
	generatorSend   = 2
	generatorReturn = 3
)

func (a *Analyzer) generatorPart(t types.Type, part int) types.Type {
	if t.IsNil() {
		return t
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range t.Atoms() {
		lifted, ok := a.cb.Lift(a.arena, atom, token.TextGenerator)
		if !ok || lifted.Len() <= part {
			return types.Type{}
		}
		a.typeBuf = append(a.typeBuf, lifted.At(part))
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) generatorOf(returned types.Type) types.Type {
	key := a.joinedYields(func(y yielded) types.Type { return y.key })
	value := a.joinedYields(func(y yielded) types.Type { return y.value })
	return a.arena.Named(token.TextGenerator, types.Exact, a.orMixed(key), a.orMixed(value), a.arena.Mixed(types.MixedAny), a.orMixed(returned))
}
