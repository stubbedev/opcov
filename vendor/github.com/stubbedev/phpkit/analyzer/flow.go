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

type flow struct {
	evaluated    []evaluation
	replaced     []replacedValue
	optional     int
	last         ast.NodeID
	introduced   ast.NodeID
	statement    ast.NodeID
	voided       ast.NodeID
	unused       []ast.NodeID
	unusedAt     int
	catches      []catching
	base         covering
	covers       []types.Type
	coverFrom    int
	thrown       []throwSite
	points       []throwPoint
	anything     bool
	threw        bool
	natively     bool
	noted        []ast.NodeID
	throwing     ast.NodeID
	escaped      ast.NodeID
	returnedTest ast.NodeID
	asserted     []assertedArg
	uses         []variableUse
	aliases      uint32
	returned     []types.Type
	overflown    overflow
	mixed        mixedAssignments
	mixedReturns int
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
}

func (a *Analyzer) unknownType(e ast.Expr) types.Type {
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
	if taken, ok := s.effectOf(e); ok {
		a.flow.evaluated = append(a.flow.evaluated, taken)
		if a.rerunning {
			a.writeAgain(e, taken, s)
		}
		return taken.typ
	}
	threw := a.entersThrowing()
	outer := a.sources
	t := a.exprType(e, s)
	if t.IsNil() && !a.creates(e) && !fetchesConstant(e) {
		t = a.unknownType(e)
	}
	a.sources = outer
	sources := a.takeSourced()
	v := a.valueOf(e, t, sources, mark, s)
	t, truth := a.conclude(e, t, mark, s)
	v = a.concluded(v, t, truth)
	if a.rec != nil && sources.resolved > 0 {
		a.noteFact(e, factEnforced, factDocumented, sources.declares(t))
	}
	operand, op, steps := stepped(e)
	if steps && !a.peeking() {
		a.step(operand, op, s)
	}
	if as, ok := ast.As[ast.Assign](e); ok && as.ByRef() {
		a.propertyReferenced(as.Value(), s)
		a.link(as, s)
	}
	if len(s.references) > 0 {
		a.followChanges(e, s)
	}
	if a.extracts(e) {
		a.extract(ast.Narrow[ast.Call](e), mark, s)
	}
	if delta, ok := a.bufferDelta(e); ok {
		level, known := s.buffering()
		if !known {
			level = a.arena.IntRange(types.Range{HasMin: true})
		}
		s.buffer(a.arithmetic(token.Plus, level, a.arena.IntLit(delta)))
	}
	if canThrow(e) && a.flow.escaped != e.ID() || !a.peeking() && a.catching() && a.propertyMayThrow(e, mark) {
		a.mayThrow(s)
	}
	a.throwsAt(e, mark, s)
	a.implicitThrows(e, mark, s)
	a.noteThrown(e.ID(), threw)
	undeclared := a.undeclaredProperty(e, mark)
	result := evaluation{e.ID(), v, truth, undeclared}
	a.flow.evaluated = append(a.flow.evaluated[:mark], result)
	if (steps || compounds(e)) && !a.peeking() {
		s.effects = append(s.effects, result)
	}
	return t
}

// writeAgain stores what a compound write or a step left in its operand, for a
// scope that also joins the paths that never ran it.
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
			s.set(name, next)
			a.mixedAssigned(operand, next.typ, s)
			a.referenceWritten(name, operand.Span(), s)
			a.foreachReferenceWritten(name, operand.Span(), s)
		}
		return
	}
	rec := a.rec
	a.rec = nil
	held := a.quietly(operand, s)
	a.rec = rec
	a.provenStep(op, operand, held.typ, s)
	next := a.steppedValue(op, held)
	a.propertyModified(operand, s)
	a.overwrite(operand, next, s)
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
	if !a.allOf(t, stringLike) {
		return a.operation(by, t, one)
	}
	switch {
	case a.allOf(t, literalString):
		return a.arena.String(types.Literal)
	case a.allOf(t, numericString):
		return a.arena.Benevolent(a.arena.Int(), a.arena.Float())
	}
	return a.arena.Benevolent(a.arena.String(0), a.arena.Int(), a.arena.Float())
}

func literalString(t types.Type) bool {
	flags, _ := types.StringFlagsOf(t)
	return flags&types.Literal != 0
}

func (a *Analyzer) extracts(e ast.Expr) bool {
	c, ok := ast.As[ast.Call](e)
	if !ok {
		return false
	}
	callee := c.Callee().Span().Text(a.src.Text)
	if len(callee) < len(token.TextExtract) || !strings.EqualFold(callee[len(callee)-len(token.TextExtract):], token.TextExtract) {
		return false
	}
	name, _, ok := a.calledFunction(e)
	return ok && name == token.TextExtract
}

func (a *Analyzer) extract(c ast.Call, mark int, s *scope) {
	args := c.Args().Args()
	if args.Len() == 0 {
		s.extract()
		return
	}
	arrays, ok := a.evaluatedType(args.At(0).Value(), mark)
	if !ok || !a.allOf(arrays, func(t types.Type) bool { return t.Kind() == types.KindShape }) {
		s.extract()
		return
	}
	var extracted []extractedVariable
	for shape := range arrays.Atoms() {
		for item := range shape.Elems() {
			name, ok := item.Key().StringValue()
			if !ok {
				continue
			}
			i := slices.IndexFunc(extracted, func(v extractedVariable) bool { return v.name == name })
			if i < 0 {
				extracted = append(extracted, extractedVariable{name: name, typ: item.Value()})
				i = len(extracted) - 1
			} else {
				extracted[i].typ = a.arena.Union(extracted[i].typ, item.Value())
			}
			extracted[i].shapes++
			extracted[i].optional = extracted[i].optional || item.Optional()
		}
	}
	for _, v := range extracted {
		if !v.optional && v.shapes == arrays.NumAtoms() {
			s.set(v.name, documented(v.typ))
			continue
		}
		a.assignPossibly(v.name, documented(v.typ), s)
	}
}

func (a *Analyzer) assignPossibly(name string, t valued, s *scope) {
	prior, defined := s.get(name)
	if defined {
		t = prior.with(t, a.either)
	}
	s.set(name, t)
	if !defined || prior.maybe {
		s.possibly(name)
	}
}

type extractedVariable struct {
	name     string
	typ      types.Type
	shapes   int
	optional bool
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
	if s.vars[si].alias == 0 {
		a.flow.aliases++
		s.vars[si].alias = a.flow.aliases
	}
	s.vars[ti].alias = s.vars[si].alias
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
		look, ok := k.Property(name)
		if !ok {
			return undeclared
		}
		return a.mayRunHook(look, hook)
	})
}

func (a *Analyzer) evaluatedType(e ast.Expr, mark int) (types.Type, bool) {
	ev, ok := a.evaluation(e, mark)
	if a.flow.natively {
		return ev.native, ok
	}
	return ev.typ, ok
}

func (a *Analyzer) evaluation(e ast.Expr, mark int) (evaluation, bool) {
	if e.IsNil() {
		return evaluation{}, false
	}
	id := e.ID()
	for _, ev := range a.flow.evaluated[mark:] {
		if ev.id == id {
			return ev, true
		}
	}
	return evaluation{}, false
}

func (a *Analyzer) truthAfter(e ast.Expr) decision {
	n := len(a.flow.evaluated)
	if n == 0 || a.flow.evaluated[n-1].id != e.ID() {
		return undecidable
	}
	return a.evaluatedTruth(a.flow.evaluated[n-1])
}

func (a *Analyzer) walkBody(body ast.Block, s *scope) {
	base, thrown, returned, mixedReturns := a.flow.base, len(a.flow.thrown), len(a.flow.returned), a.flow.mixedReturns
	undeclared, converted, overflown := a.flow.undeclared, a.flow.converted, a.flow.overflown
	a.flow.base, a.flow.undeclared, a.flow.converted, a.flow.overflown = a.covering(), types.Type{}, types.Type{}, inRange
	defer a.uncovered()()
	throws := a.openThrows()
	notes := a.flow.notes.nest()
	a.resetReferences()
	endsFrom, unreturned := a.flow.endsFrom, len(a.flow.unreturned)
	a.flow.endsFrom = len(a.flow.ends)
	a.flow.ends = endsOf(body.Stmts(), a.flow.ends)
	mixed := a.flow.mixed.nest()
	a.flow.mixed.lost = mixed.lost && a.inClosure() || a.takesUnknownClass(s)
	a.repeatedInBlock(body.Stmts())
	a.jumpsBack(body.Stmts(), s)
	a.block(body.Stmts(), s)
	a.reportMixedAssignments(mixed)
	a.endReferences(s)
	if !s.exited {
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
		if !s.exited && slices.ContainsFunc(ends, returnsValue) {
			ends = ends[:len(ends)-1]
		}
		result := a.inferredReturn(ends)
		a.flow.mixedResult = len(ends) > 0 && a.flow.mixedReturns-mixedReturns == len(a.flow.returned)-returned
		if a.generator() {
			result = a.generatorOf(a.fn.generated, result)
		}
		a.flow.result = certain(result).overflowing(a.flow.overflown)
		if a.inClosure() {
			a.returnDeclaration(ends)
		}
	} else {
		a.tooWideReturn(a.flow.returned[returned:])
		a.returnDeclaration(a.flow.returned[returned:])
		a.generatorDeclaration()
	}
	a.flow.returned, a.flow.undeclared, a.flow.converted = a.flow.returned[:returned], undeclared, converted
	a.flow.mixedReturns, a.flow.overflown = mixedReturns, overflown
	a.undeclaredThrows(thrown)
	a.tooWideThrows(a.flow.points[throws.from:])
	a.voidThrows(a.flow.points[throws.from:])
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
		if !s.exited {
			a.flow.last = 0
			if i+1 < stmts.Len() && a.exemptsLast() {
				a.flow.last = lastCondition(st, stmts.At(i+1))
			}
			lost := a.enterStatement(st, s)
			a.stmt(st, s)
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

func (a *Analyzer) jumpsBack(stmts ast.Nodes[ast.Stmt], s *scope) {
	if !a.repeatsLabel(stmts) {
		return
	}
	issues, thrown, points := len(a.issues), len(a.flow.thrown), len(a.flow.points)
	returned, mixedReturns := len(a.flow.returned), a.flow.mixedReturns
	a.quiet++
	defer func() {
		a.quiet--
		a.flow.returned, a.flow.mixedReturns = a.flow.returned[:returned], mixedReturns
	}()
	for round := 1; round <= maxPasses; round++ {
		pass := a.clone(s)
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
					a.widen(back[i].scope, a.fn.back[k].scope)
				}
			}
		}
		converged := slices.EqualFunc(a.fn.back, back, func(x, y jumped) bool { return x.sameLabel(y) && a.same(x.scope, y.scope) })
		for _, j := range a.fn.back {
			a.release(j.scope)
		}
		a.fn.back = back
		if converged {
			return
		}
	}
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

func (a *Analyzer) exemptsLast() bool { return !a.infersFromValidParts() }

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
	declared := a.declaredReturn()
	if a.anyOf(declared, returnsNothing) && !a.mixedNeedsReturn(declared) {
		return
	}
	if len(ends) == 0 || a.infersFromValidParts() {
		a.report(typed(MissingReturnStatement, a.missingReturnSpan(body, declared, returned), a.fn.subject.String(), declared))
		return
	}
	for _, end := range ends {
		a.report(typed(MissingReturnStatement, end, a.fn.subject.String(), declared))
	}
}

func (a *Analyzer) missingReturnSpan(body ast.Block, declared types.Type, returned []types.Type) ast.Span {
	if len(returned) == 0 && !a.fn.closure && a.infersFromValidParts() && !a.anyOf(declared, isNull) {
		return a.returnDeclarationSpan(a.fn.member)
	}
	if n := body.Stmts().Len(); n > 0 {
		return body.Stmts().At(n - 1).Span()
	}
	return body.Span()
}

func (a *Analyzer) mixedNeedsReturn(declared types.Type) bool {
	if declared.Kind() != types.KindMixed || a.fn.member == (codex.Member{}) {
		return false
	}
	native := a.fn.member.Native()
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

func (a *Analyzer) bufferDelta(e ast.Expr) (int64, bool) {
	name, _, ok := a.calledFunction(e)
	if !ok {
		return 0, false
	}
	delta, ok := bufferDeltas[name]
	return delta, ok
}

func (a *Analyzer) generate(key, value types.Type) {
	a.fn.generated[0] = a.arena.Union(a.fn.generated[0], key)
	a.fn.generated[1] = a.arena.Union(a.fn.generated[1], value)
}

func (a *Analyzer) yieldedPart(e ast.Expr, t types.Type, absent func(*types.Arena) types.Type) types.Type {
	if e.IsNil() {
		return absent(a.arena)
	}
	return t
}

const (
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

func (a *Analyzer) generatorOf(generated [2]types.Type, returned types.Type) types.Type {
	return a.arena.Named(token.TextGenerator, types.Exact, a.orMixed(generated[0]), a.orMixed(generated[1]), a.arena.Mixed(types.MixedAny), a.orMixed(returned))
}
