package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	widenAfter = 2
	maxPasses  = 6
)

type exit struct {
	scope    *scope
	next     *scope
	loop     bool
	unrolled bool
	runs     bool
	final    bool
	broken   bool
	escaped  bool
	key      valued
	value    valued
	counters ast.Nodes[ast.Expr]
	dim      string
	element  string
}

func (a *Analyzer) loop(st ast.Stmt, s *scope) {
	e := exit{loop: true}
	var iterates bool
	entry := a.isolated(s)
	defer a.release(entry)
	switch st.Kind() {
	case ast.KindFor:
		e.counters = ast.Narrow[ast.For](st).Init()
		a.discardAll(e.counters, s)
	case ast.KindForeach:
		f := ast.Narrow[ast.Foreach](st)
		t := a.expr(f.Subject(), s)
		subject := a.after(f.Subject(), t)
		a.iterated(t, f.Subject().Span())
		a.iterationThrows(f, t)
		if a.allOf(t, emptyShape) {
			a.unentered(f, subject, s)
			return
		}
		if keys, ok := a.unrolledKeys(f, t); ok {
			a.unroll(f, subject, keys, s)
			if a.allOf(t, nonEmptyArray) {
				a.maybeIntroduced(entry, s)
			}
			return
		}
		e.key, e.value = a.iterateValue(subject)
		e.dim, e.element = a.iterationDim(f, t), a.iterationElement(f)
		iterates = a.allOf(t, nonEmptyArray)
		if e.runs = !a.allOf(t, isArray); e.runs {
			a.anythingRan(s)
		}
	}
	a.exits = append(a.exits, e)
	start := a.entered(st, s)
	defer a.release(start)
	head := a.clone(start)
	lost := a.flow.mixed.lost
	a.quiet++
	back, out := a.pass(st, head)
	a.quiet--
	var written iteration
	iterates = iterates || out.exited && st.Kind() != ast.KindDoWhile
	a.release(out)
	next := a.rejoin(start, back)
	a.release(head)
	head = next
	deferred := a.deferredUnrolls
	for round := 1; ; round++ {
		issues, thrown, points := len(a.issues), len(a.flow.thrown), len(a.flow.points)
		a.flow.mixed.lost = lost
		back, out = a.pass(st, head)
		keepForeachReferences(out, back)
		written = a.iterationWritten(st, &a.exits[len(a.exits)-1], back)
		if iterates || st.Kind() == ast.KindForeach {
			a.release(out)
			out = a.exhausted(st, back)
		}
		if !iterates && st.Kind() == ast.KindForeach {
			unentered := a.clone(s)
			a.neverEntered(ast.Narrow[ast.Foreach](st).Subject(), unentered)
			a.absorb(out, unentered)
			a.release(unentered)
		}
		next = a.rejoin(start, back)
		if round >= widenAfter {
			a.widen(next, head)
		}
		final := &a.exits[len(a.exits)-1].final
		converged := *final || round == maxPasses || a.same(head, next)
		if converged && (*final || !a.unrollsInFinalWalk(deferred)) {
			a.release(next)
			break
		}
		a.issues, a.flow.thrown, a.flow.points = a.issues[:issues], a.flow.thrown[:thrown], a.flow.points[:points]
		a.release(out)
		if converged {
			*final = true
			a.release(next)
			continue
		}
		a.release(head)
		head = next
	}
	a.release(head)
	a.replace(s, out)
	f, iterating := ast.As[ast.Foreach](st)
	broken := a.exits[len(a.exits)-1].scope != nil
	if iterating && !broken {
		a.rewrite(f, iteration{key: e.key, value: e.value}, written, s)
	}
	a.leave(s)
	if iterating && f.ByRef() && (broken || written.value.typ.IsNil()) {
		a.writeBack(f, e.value, s)
	}
	switch {
	case s.exited:
	case st.Kind() == ast.KindFor, st.Kind() == ast.KindWhile && !iterates:
		a.absorb(s, entry)
	case st.Kind() == ast.KindForeach && iterates:
		a.maybeIntroduced(entry, s)
	}
}

func (a *Analyzer) isolated(s *scope) *scope {
	if a.features&FeatureIsolateLoopScopes != 0 {
		return a.clone(s)
	}
	entry := a.fresh()
	entry.exited = true
	return entry
}

func (a *Analyzer) maybeIntroduced(entry, s *scope) {
	if entry.exited {
		return
	}
	in := scopeCursor{scope: entry}
	for i := range s.vars {
		if !s.vars[i].path && in.find(s.vars[i].name) < 0 {
			s.vars[i].maybe = true
		}
	}
}

type iteration struct {
	key   valued
	value valued
}

func (a *Analyzer) iterationDim(f ast.Foreach, iterated types.Type) string {
	key, ok := ast.As[ast.Variable](f.Key())
	if !ok || f.ByRef() || !a.narrowable(f.Subject()) || !a.allOf(iterated, isArray) {
		return token.TextNone
	}
	return a.variableDim(a.pathKey(f.Subject()), key)
}

func (a *Analyzer) neverEntered(subject ast.Expr, s *scope) {
	if !a.narrowable(subject) {
		return
	}
	if a.atFileLevel() {
		a.define(subject, s)
	}
	a.quiet++
	t := a.expr(subject, s)
	a.quiet--
	if !a.anyOf(t, isArray) || a.anyOf(t, func(atom types.Type) bool { return !isArray(atom) && !isObject(atom) }) {
		return
	}
	a.refine(subject, s, refinement{to: a.arena.Union(a.arena.Shape(types.ShapeSpec{}), a.arena.Object()), exact: true})
}

func (a *Analyzer) variableDim(array string, key ast.Variable) string {
	return a.arena.Text(array, dimOpen, token.TextVariablePrefix, ast.VariableName(a.src.Text, key), dimClose)
}

func (a *Analyzer) iterationElement(f ast.Foreach) string {
	v, ok := ast.As[ast.Variable](f.Value())
	if !ok {
		return token.TextNone
	}
	return ast.VariableName(a.src.Text, v)
}

func (a *Analyzer) iterationWritten(st ast.Stmt, e *exit, back *scope) iteration {
	f, ok := ast.As[ast.Foreach](st)
	if !ok || back.exited || !a.narrowable(f.Subject()) || a.itemAnnotated(e.element) {
		return iteration{}
	}
	if e.dim == token.TextNone {
		element, _ := back.iterated(e.element)
		return iteration{value: element}
	}
	written, ok := back.get(e.dim)
	back.dropPath(e.dim)
	if !ok || written.maybe || written.typ.IsNil() {
		return iteration{}
	}
	key, ok := back.iterated(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](f.Key())))
	if !ok {
		return iteration{}
	}
	return iteration{key: key, value: written.valued}
}

func (a *Analyzer) itemAnnotated(element string) bool {
	return slices.ContainsFunc(a.declared[a.declaredFrom:], func(v written) bool {
		return v.variable == token.TextNone || v.variable == element
	})
}

func (s *scope) iterated(name string) (valued, bool) {
	held, ok := s.get(name)
	if !ok || held.maybe || held.typ.IsNil() || held.bound != boundByForeach {
		return valued{}, false
	}
	return held.valued, true
}

func (a *Analyzer) settleElement(e *exit, s *scope) {
	if s.exited || e.dim == token.TextNone || e.element == token.TextNone {
		return
	}
	written, ok := s.get(e.dim)
	element, held := s.iterated(e.element)
	if ok && held && !written.maybe && !written.typ.IsNil() {
		s.narrowPath(e.dim, written.with(element, a.narrower))
	}
}

func (a *Analyzer) narrower(broad, narrow types.Type) types.Type {
	if broad.IsNil() || narrow.IsNil() || !a.check.Contains(broad, narrow) {
		return broad
	}
	return narrow
}

func (a *Analyzer) rewrite(f ast.Foreach, before, written iteration, s *scope) {
	if written.key.typ.IsNil() {
		written.key = before.key
	}
	if written.value.typ.IsNil() || types.Equal(before.key.typ, written.key.typ) && types.Equal(before.value.typ, written.value.typ) {
		return
	}
	name := a.pathKey(f.Subject())
	held, ok := s.get(name)
	if held.maybe || !ok && f.Subject().Kind() == ast.KindVariable {
		return
	}
	array := a.quietly(f.Subject(), s)
	if !a.allOf(array.typ, generalArray) {
		return
	}
	rewritten := func(array, key, value types.Type) types.Type {
		return a.arena.Map(array, func(atom types.Type) (types.Type, bool) {
			size := types.MaybeEmpty
			if atom.NonEmpty() {
				size = types.NonEmptySize
			}
			if atom.Kind() == types.KindList {
				return a.arena.List(value, size), true
			}
			return a.arena.Array(key, value, size), true
		})
	}
	after := certain(rewritten(array.typ, written.key.typ, written.value.typ))
	if !array.certain() || !written.key.certain() || !written.value.certain() {
		after = normalized(after.typ, rewritten(array.native, a.orArrayKey(written.key.native), a.orMixed(written.value.native)))
	}
	if f.Subject().Kind() == ast.KindVariable {
		s.set(name, after)
		return
	}
	s.rewritePath(name, after)
}

func (a *Analyzer) writeBack(f ast.Foreach, element valued, s *scope) {
	subject, ok := ast.As[ast.Variable](f.Subject())
	if !ok {
		return
	}
	value, ok := ast.As[ast.Variable](f.Value())
	if !ok {
		return
	}
	array, ok := s.get(ast.VariableName(a.src.Text, subject))
	if !ok || !a.allOf(array.typ, isArray) {
		return
	}
	written, _ := s.get(ast.VariableName(a.src.Text, value))
	s.set(ast.VariableName(a.src.Text, subject), array.with(element.with(written.valued, a.join), a.withElements))
}

func (a *Analyzer) withElements(array, elements types.Type) types.Type {
	size := types.MaybeEmpty
	if a.allOf(array, types.Type.NonEmpty) {
		size = types.NonEmptySize
	}
	if a.allOf(array, types.Type.IsList) {
		return a.arena.List(a.orMixed(elements), size)
	}
	key, _ := a.keyValue(array)
	return a.arena.Array(key, a.orMixed(elements), size)
}

func (a *Analyzer) rejoin(entry, back *scope) *scope {
	next := a.clone(entry)
	back.vars = slices.DeleteFunc(back.vars, func(v variable) bool { return isForeachReferenceKey(v.name) && entry.find(v.name) < 0 })
	a.absorb(next, back)
	a.release(back)
	return next
}

func (a *Analyzer) pass(st ast.Stmt, head *scope) (*scope, *scope) {
	a.flow.mixed.loopStart = repeatedFrom(st)
	defer a.perform(head)()
	switch st.Kind() {
	case ast.KindWhile:
		w := ast.Narrow[ast.While](st)
		at := a.clone(head)
		body, met := a.enterTest(w.Cond(), at)
		a.loopOperand(met.held, w.Span())
		a.skipped(met, st, at)
		a.stmt(w.Body(), body)
		a.continued(body)
		if met.truth == types.AlwaysFalsy || !a.exits[len(a.exits)-1].escaped {
			a.loopCondition(w.Cond(), met)
		}
		return body, at
	case ast.KindFor:
		f := ast.Narrow[ast.For](st)
		at := a.clone(head)
		n := f.Cond().Len()
		if n == 0 {
			at.exited = true
			body := a.clone(head)
			a.forBody(f, body)
			return body, at
		}
		for k := range n - 1 {
			a.discardValue(f.Cond().At(k), at)
		}
		body, met := a.enter(f.Cond().At(n-1), at)
		a.skipped(met, st, at)
		a.forBody(f, body)
		return body, at
	case ast.KindForeach:
		f := ast.Narrow[ast.Foreach](st)
		e := &a.exits[len(a.exits)-1]
		body := a.clone(head)
		if e.runs {
			a.anythingRan(body)
		}
		held := iteration{key: e.key, value: e.value}
		if a.quiet == 0 {
			a.iterationVarTags(f, held, body)
		}
		a.bindIteration(f, held, body)
		a.mixedAssigned(f.Value(), e.value.typ, body)
		if !f.Key().IsNil() {
			a.mixedAssigned(f.Key(), e.key.typ, body)
		}
		a.stmt(f.Body(), body)
		a.continued(body)
		return body, a.clone(head)
	}
	d := ast.Narrow[ast.DoWhile](st)
	body := a.clone(head)
	a.stmt(d.Body(), body)
	a.continued(body)
	reachable := !body.exited
	back, met := a.enterTest(d.Cond(), body)
	a.loopOperand(met.held, d.Span())
	e := a.exits[len(a.exits)-1]
	if reachable && !e.broken && (met.truth == types.AlwaysFalsy || !e.escaped) {
		a.loopCondition(d.Cond(), met)
	}
	return back, body
}

func (a *Analyzer) exhausted(st ast.Stmt, back *scope) *scope {
	out := a.clone(back)
	a.quiet++
	defer func() { a.quiet-- }()
	defer a.perform(out)()
	switch st.Kind() {
	case ast.KindWhile:
		body, _ := a.enter(ast.Narrow[ast.While](st).Cond(), out)
		a.release(body)
	case ast.KindFor:
		conds := ast.Narrow[ast.For](st).Cond()
		n := conds.Len()
		if n == 0 {
			out.exited = true
			return out
		}
		for k := range n - 1 {
			a.discardValue(conds.At(k), out)
		}
		body, _ := a.enter(conds.At(n-1), out)
		a.release(body)
	case ast.KindForeach:
		if a.exits[len(a.exits)-1].runs {
			a.anythingRan(out)
		}
	}
	return out
}

func (a *Analyzer) skipped(met tested, loop ast.Stmt, s *scope) {
	if met.truth != types.AlwaysFalsy || met.natively == types.AlwaysFalsy {
		return
	}
	for i := range s.vars {
		if v := &s.vars[i]; v.path || a.mentions(loop.Node(), []string{v.name}) {
			v.native = a.arena.Mixed(types.MixedAny)
		}
	}
}

func nonEmptyArray(t types.Type) bool { return isArray(t) && t.NonEmpty() }

func emptyShape(t types.Type) bool { return sealedShape(t) && t.Len() == 0 }

func (a *Analyzer) unentered(f ast.Foreach, iterated valued, s *scope) {
	key, value := a.iterateValue(iterated)
	a.exits = append(a.exits, exit{loop: true, final: true, key: key, value: value})
	outer := a.silent
	if f.Subject().Kind() == ast.KindArray {
		a.silence(codes(UnresolvableArgument))
	}
	body, entry := a.pass(f.Stmt(), s)
	a.silent = outer
	a.release(body)
	a.release(entry)
	last := a.exits[len(a.exits)-1]
	a.exits = a.exits[:len(a.exits)-1]
	for _, dropped := range [...]*scope{last.scope, last.next} {
		if dropped != nil {
			a.release(dropped)
		}
	}
}

func (a *Analyzer) forBody(f ast.For, body *scope) {
	a.stmt(f.Body(), body)
	a.continued(body)
	a.discardAll(f.Loop(), body)
}

func (a *Analyzer) discardAll(es ast.Nodes[ast.Expr], s *scope) {
	for _, e := range es.All() {
		a.discardValue(e, s)
	}
}

func (a *Analyzer) discardValue(e ast.Expr, s *scope) {
	outer := a.discard(e)
	a.expr(e, s)
	a.endDiscard(outer)
}

type tested struct {
	decision
	held    types.Type
	checked bool
}

func (a *Analyzer) enter(cond ast.Expr, s *scope) (*scope, tested) {
	if s.exited {
		return a.clone(s), tested{decision: undecidable}
	}
	held := a.expr(cond, s)
	condition := tested{decision: a.truthAfter(cond), held: held, checked: a.checked(cond)}
	body := a.clone(s)
	a.narrow(cond, body, true)
	a.quiet++
	a.narrow(cond, s, false)
	a.quiet--
	switch condition.truth {
	case types.AlwaysTruthy:
		s.exited = true
	case types.AlwaysFalsy:
		body.exited = true
	}
	return body, condition
}

func (a *Analyzer) enterTest(cond ast.Expr, s *scope) (*scope, tested) {
	a.loopTest = cond.Span()
	defer func() { a.loopTest = ast.Span{} }()
	return a.enter(cond, s)
}

func (a *Analyzer) loopOperand(held types.Type, at ast.Span) {
	if a.features&FeatureCheckLoopConditions != 0 {
		a.booleanOperand(held, token.While.Text(), at)
	}
}

func (a *Analyzer) loopCondition(cond ast.Expr, m tested) {
	if !m.checked && (m.truth != types.AlwaysTruthy || a.fn.returns.IsNil() || a.declaredReturn().Kind() != types.KindNever) {
		a.condition(cond, m.decision)
	}
}

func (a *Analyzer) escapes(from int, broken bool) {
	for i := max(from, a.fn.exits); i < len(a.exits); i++ {
		a.exits[i].escaped = true
		a.exits[i].broken = a.exits[i].broken || broken
	}
}

func (a *Analyzer) continued(back *scope) {
	e := &a.exits[len(a.exits)-1]
	a.settleElement(e, back)
	if e.next == nil {
		return
	}
	a.absorb(back, e.next)
	a.release(e.next)
	e.next = nil
}

func (a *Analyzer) same(x, y *scope) bool {
	if len(x.vars) != len(y.vars) || x.exited != y.exited || len(x.facts) != len(y.facts) || !sameSetters(x.setters, y.setters) || !sameReferences(x.references, y.references) {
		return false
	}
	for _, f := range x.facts {
		if !slices.Contains(y.facts, f) {
			return false
		}
	}
	in := scopeCursor{scope: y}
	for _, v := range x.vars {
		i := in.find(v.name)
		if i < 0 {
			return false
		}
		o := y.vars[i]
		if !x.links.equal(v.links, o.links) {
			return false
		}
		o.links, o.by, o.mixed, o.passed = v.links, v.by, v.mixed, v.passed
		if o != v {
			return false
		}
	}
	return true
}

func (a *Analyzer) widen(next, head *scope) {
	next.setters = slices.DeleteFunc(next.setters, func(p setterPath) bool { return !slices.Contains(head.setters, p) })
	in := scopeCursor{scope: head}
	for i := range next.vars {
		if j := in.find(next.vars[i].name); j >= 0 {
			next.vars[i].valued = head.vars[j].with(next.vars[i].valued, a.widenedPass)
		}
	}
}

func (a *Analyzer) widenedPass(before, after types.Type) types.Type {
	switch {
	case before == after || after.IsNil():
		return after
	case types.Equal(before, after):
		return a.arena.WithoutPrefix(after)
	}
	return a.widened(before, after)
}

func (a *Analyzer) widened(before, after types.Type) types.Type {
	return a.widenedAt(before, after, 0)
}

func (a *Analyzer) widenedAtoms(before, after types.Type) types.Type {
	was, okBefore := intBounds(before)
	now, okAfter := intBounds(after)
	if !okBefore || !okAfter {
		return a.arena.GeneralizeSpecific(a.arena.Map(after, func(atom types.Type) (types.Type, bool) {
			if atom.KeyBound().IsNil() || a.anyOf(before, func(was types.Type) bool { return types.Equal(was, atom) }) {
				return types.Type{}, false
			}
			return a.arena.Unbounded(atom), true
		}))
	}
	var r types.Range
	if was.HasMin && now.HasMin && now.Min >= was.Min {
		r.Min, r.HasMin = was.Min, true
	}
	if was.HasMax && now.HasMax && now.Max <= was.Max {
		r.Max, r.HasMax = was.Max, true
	}
	if !r.HasMin && !r.HasMax {
		return a.arena.Int()
	}
	return a.arena.IntRange(r)
}

func (a *Analyzer) leave(s *scope) {
	e := a.exits[len(a.exits)-1]
	if e.scope != nil {
		a.absorb(s, e.scope)
		a.release(e.scope)
	}
	if e.next != nil {
		a.release(e.next)
	}
	a.exits = a.exits[:len(a.exits)-1]
	a.leaveJumps()
}

func (a *Analyzer) jump(st ast.Stmt, levels ast.Expr, s *scope) {
	depth := 1
	if !levels.IsNil() {
		if l := a.expr(levels, s); l.Kind() == types.KindIntLit {
			depth = int(l.IntValue())
		}
	}
	if i := len(a.exits) - depth; i >= max(a.fn.exits, a.liveExits) && depth > 0 {
		e := &a.exits[i]
		if st.Kind() == ast.KindContinue && e.loop {
			a.settleElement(e, s)
			a.collect(&e.next, s)
		} else {
			a.collect(&e.scope, s)
		}
	} else if i < a.fn.exits {
		a.breach(InvalidJump, st.Span(), msgJumpOutside, jumpWord(st))
		return
	}
	target := len(a.exits) - depth
	if st.Kind() == ast.KindContinue && !a.exits[target].loop {
		a.breach(ContinueTargetingSwitch, st.Span(), msgContinueSwitch, jumpWord(st))
	}
	a.exitPoint(st, target, s)
	if st.Kind() == ast.KindContinue {
		a.escapes(target+1, false)
	} else {
		a.escapes(target, true)
	}
	s.exited = true
}

func jumpWord(st ast.Stmt) string {
	if st.Kind() == ast.KindContinue {
		return token.TextContinue
	}
	return token.TextBreak
}

func (a *Analyzer) collect(dst **scope, s *scope) {
	switch {
	case s.exited:
	case *dst == nil:
		*dst = a.clone(s)
	default:
		a.absorb(*dst, s)
	}
}

func sealedShape(t types.Type) bool { return t.Kind() == types.KindShape && !t.Unsealed() }
