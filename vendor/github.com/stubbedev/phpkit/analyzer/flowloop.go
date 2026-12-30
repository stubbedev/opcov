package analyzer

import (
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	widenAfter = 2
	maxPasses  = 6

	// narrowsUntil is the last round after which a loop may know more than before it. From then on
	// what its variables may hold only grows and what they tell of each other only shrinks, as two
	// rounds that undo each other would go on without end.
	narrowsUntil = widenAfter + 1
)

type exit struct {
	stmt     ast.Stmt
	scope    *scope
	next     *scope
	loop     bool
	unrolled bool
	runs     bool
	final    bool
	broken   bool
	replaced bool
	escaped  bool
	once     bool
	key      valued
	value    valued
	iterated types.Type
	added    []aliasedObject
	some     handling
	whole    handling
	bound    handling
	again    handling
	judged   bool
	counters ast.Nodes[ast.Expr]
	held     handling
	dim      string
	element  string
	item     string
	// swept is what a foreach goes over, where it comes to items that were written on the
	// way otherwise than through its variable.
	swept ast.Expr
	// shared has the variables that refer to items of what a foreach by value goes over still
	// after its variable was given something else.
	shared []string
	// overlaid tells that a foreach in the body puts its own keys or items in a variable
	// of this one.
	overlaid bool
	// rearranged tells that the body writes to what a foreach goes over otherwise than to the
	// item at hand, so that its items need not be those the loop came by.
	rearranged bool
	// primed tells that the body is walked for the first time, with what was there before the
	// loop, only to learn what it leaves for the next walk.
	primed bool
}

// primes tells whether the body of a loop is walked for the first time.
func (a *Analyzer) primes() bool {
	return slices.ContainsFunc(a.exits[a.fn.exits:], func(e exit) bool { return e.primed })
}

func (a *Analyzer) loop(st ast.Stmt, s *scope) {
	e := exit{stmt: st, loop: true, once: st.Kind() == ast.KindFor}
	s.watched.log.repeated(st.Span())
	var iterates, skippable bool
	var iterated types.Type
	entry := a.isolated(s)
	defer a.release(entry)
	outer := s.exclusion
	switch st.Kind() {
	case ast.KindFor:
		e.counters = ast.Narrow[ast.For](st).Init()
		a.discardAll(e.counters, s)
	case ast.KindForeach:
		f := ast.Narrow[ast.Foreach](st)
		a.overlay(f)
		t := a.expr(f.Subject(), s)
		if f.ByRef() || takesParts(f.Value()) {
			a.inferredSwept(t, f.Span(), s)
		}
		e.held, e.some = a.itemsHeld(f, t, s)
		iterated, e.iterated = t, t
		subject := a.after(f.Subject(), t)
		a.iterated(t, f.Subject().Span(), s)
		a.iterationThrows(f, t)
		a.needsArray(t)
		a.implicitlyRan(s, f.Subject().Node())
		a.rewound(f.Subject(), t, s)
		if f.Value().Kind() == ast.KindVariable {
			a.releasedRuns(f.Value(), s)
			a.implicitlyRan(s, f.Value().Node())
		}
		if a.allOf(t, types.IsEmptyShape) {
			if !a.mayEnter(subject.native) {
				outer := a.reachesWithin(reachUnder(types.AlwaysFalsy, a.allOf(subject.native, types.IsEmptyShape)))
				a.unentered(f, subject, s)
				a.leavesReach(outer)
				return
			}
			t, subject = subject.native, certain(subject.native)
		}
		if keys, ok := a.unrolledKeys(f, t); ok {
			a.unroll(f, subject, unrolling{keys: keys, held: e.held, some: e.some}, s)
			if a.allOf(t, nonEmptyArray) {
				a.maybeIntroduced(entry, s)
			}
			return
		}
		e.key, e.value = a.iterateValue(subject)
		e.dim, e.element = a.iterationDim(f, t), a.iterationElement(f)
		iterates = a.allOf(t, nonEmptyArray)
		skippable = iterates && a.maySkip(subject.native)
		if e.runs = !a.allOf(t, isArray); e.runs {
			a.iterationRan(f, t, s)
		}
	}
	a.exits = append(a.exits, e)
	start := a.entered(st, s)
	defer a.release(start)
	reading := a.enterRereads(st.ID())
	defer a.leaveRereads()
	lost := a.flow.mixed.lost
	first := 1
	head, resumed := a.keptHead(reading, start)
	if resumed {
		a.exits[len(a.exits)-1].once = false
		if a.rereads.widens(reading) {
			first = widenAfter
		}
		iterates = iterates || a.entersAlways(st, start)
	} else {
		a.rereads.again(reading)
		a.rereads.forgetWidened(reading)
		primed := a.clone(start)
		a.quiet++
		a.exits[len(a.exits)-1].primed = true
		back, out := a.pass(st, primed)
		a.exits[len(a.exits)-1].primed = false
		a.quiet--
		a.sweepWritten(back, first)
		a.bodyEnded(st, back)
		a.exits[len(a.exits)-1].once = a.followsValues() && a.entersOnce(st, back)
		a.release(primed)
		if a.exits[len(a.exits)-1].once {
			back.takeGained(start)
		}
		iterates = iterates || out.exited && st.Kind() != ast.KindDoWhile
		a.release(out)
		head = a.rejoin(start, back)
	}
	var back, out, next *scope
	var written iteration
	deferred, advances := a.deferredUnrolls, false
	for round := first; ; round++ {
		issues, thrown, points := len(a.issues), len(a.flow.thrown), len(a.flow.points)
		a.flow.mixed.lost = lost
		back, out = a.pass(st, head)
		advances = !back.exited
		more := a.sweepWritten(back, round)
		a.bodyEnded(st, back)
		keepForeachReferences(out, back)
		written = a.iterationWritten(st, &a.exits[len(a.exits)-1], back)
		if iterates || st.Kind() == ast.KindForeach {
			a.release(out)
			out = a.exhausted(st, back)
		}
		if skippable {
			a.absorbSkipped(out, s)
		}
		if !iterates && st.Kind() == ast.KindForeach {
			if left := a.exits[len(a.exits)-1].scope; left != nil {
				a.absorbWith(originOfEarlier, out, left)
			}
			unentered := a.clone(s)
			a.neverEntered(ast.Narrow[ast.Foreach](st).Subject(), unentered)
			a.absorbWith(originOfEarlier, out, unentered)
			a.release(unentered)
		}
		a.replaceAfterLoop(out, start, back)
		if a.exits[len(a.exits)-1].once {
			gained := back.takeGained(start)
			if st.Kind() != ast.KindForeach && !out.exited {
				out.gain(gained, iterates)
			}
		}
		next = a.rejoin(start, back)
		var widened []variable
		if round >= widenAfter {
			widened = a.widen(next, head, round)
			a.widenFacts(next, start, widened)
			next.limitFacts(head, round)
		}
		final := &a.exits[len(a.exits)-1].final
		settled := *final || !more && (a.same(head, next) || resumed && !a.rereads.exact(reading) && a.knowsNoMore(head, next))
		if !settled && !a.goesOn(reading, round) {
			settled = a.generalizeUnsettled(next, head) && !more
		}
		if settled && (*final || !a.unrollsInFinalWalk(deferred)) {
			ended := &a.exits[len(a.exits)-1]
			widens := round > widenAfter || a.rereads.widens(reading)
			a.keepHead(reading, start, next, !ended.once && (!widens || ended.resumesWidened(next)))
			break
		}
		for i := range widened {
			a.rereads.noteWidened(reading, widened[i].name)
		}
		a.issues, a.flow.thrown, a.flow.points = a.issues[:issues], a.flow.thrown[:thrown], a.flow.points[:points]
		a.release(out)
		if settled {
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
	walked := a.exits[len(a.exits)-1]
	e.added, e.whole, e.replaced = walked.added, walked.whole, walked.replaced
	if iterating && !broken {
		a.rewrite(f, iteration{key: e.key, value: e.value}, written, s)
	}
	a.leave(s)
	if iterating {
		e.iterated, e.broken = iterated, broken
		a.itemsHandled(f, e, s)
	}
	if iterating && advances {
		a.finished(f.Subject(), iterated, s)
	}
	a.leaveExcluded(s, outer)
	switch {
	case s.exited, s.dead > outer.dead:
	case st.Kind() == ast.KindFor, st.Kind() == ast.KindWhile && !iterates:
		a.absorbWith(originOfEarlier, s, entry)
	case st.Kind() == ast.KindForeach && iterates:
		a.maybeIntroduced(entry, s)
	}
	if st.Kind() != ast.KindDoWhile {
		keepAssignmentsFromBefore(start, s)
	}
}

// resumesWidened tells whether a loop for which something was widened may go on from what it settled
// on when it is read again, which it does not where the items it takes were widened as well, nor
// where anything may refer to what was.
func (e *exit) resumesWidened(settled *scope) bool {
	return e.swept.IsNil() && len(e.shared) == 0 && settled.references.live() == 0
}

// sweepWritten adds what the body of a foreach leaves in what it goes over to the items
// it takes, where PHP goes on to those that are written on the way. It tells whether that
// is news.
func (a *Analyzer) sweepWritten(back *scope, round int) bool {
	e := &a.exits[len(a.exits)-1]
	if e.swept.IsNil() && len(e.shared) == 0 || back.exited {
		return false
	}
	before := iteration{e.key, e.value}
	if !e.swept.IsNil() {
		key, value := a.iterateValue(a.quietly(e.swept, back))
		e.key, e.value = e.key.with(key.each(a.orArrayKey), a.either), e.value.with(a.mixedOr(value), a.either)
	}
	e.value = a.withShared(e.value, e.shared, back)
	if round >= widenAfter {
		e.key, e.value = before.key.with(e.key, a.widenedPass), before.value.with(e.value, a.widenedPass)
	}
	return e.key != before.key || e.value != before.value
}

// sweptWritten notes that something is written to an array that a foreach goes over by
// reference, or to a part of it, by its name.
func (a *Analyzer) sweptWritten(target ast.Expr, s *scope) {
	whole := target
	target = itemRoot(target)
	for i := range a.exits[a.fn.exits:] {
		e := &a.exits[a.fn.exits+i]
		if f, ok := ast.As[ast.Foreach](e.stmt); ok && !f.ByRef() && s.references.live() > 0 && a.sameState(f.Subject(), whole) {
			a.keepSweptItems(e, f.Subject(), s)
		}
		if f, ok := ast.As[ast.Foreach](e.stmt); ok && a.sameState(itemRoot(f.Subject()), target) {
			e.rearranged = e.rearranged || a.rearranges(e, f, whole)
		}
		if subject, ok := a.sweeping(e.stmt); ok && e.swept.IsNil() && a.sameState(itemRoot(subject), target) {
			e.swept = subject
		}
	}
}

// rearranges tells whether a write to what a foreach goes over, or to something in or around it,
// is to another item than the one at hand. One by reference still comes to those that are added.
func (a *Analyzer) rearranges(e *exit, f ast.Foreach, target ast.Expr) bool {
	for d, ok := ast.As[ast.ArrayDimFetch](target); ok; d, ok = ast.As[ast.ArrayDimFetch](d.Array()) {
		if !a.sameState(d.Array(), f.Subject()) {
			continue
		}
		if d.Dim().IsNil() {
			return !f.ByRef()
		}
		at, known := a.stateKey(d.Expr())
		return !known || at != e.dim
	}
	return true
}

// keepSweptItems notes what refers to items of what a foreach goes over, before its variable is
// given something else.
func (a *Analyzer) keepSweptItems(e *exit, subject ast.Expr, s *scope) {
	for _, over := range a.placesOf(subject, s) {
		for _, r := range a.referencesInside(over.slot, s) {
			if !slices.Contains(e.shared, r.name) {
				e.shared = append(e.shared, r.name)
			}
		}
	}
}

// withShared gives an item with what the variables that refer to one may have put in it.
func (a *Analyzer) withShared(item valued, names []string, s *scope) valued {
	for _, name := range names {
		if held, ok := s.get(name); ok {
			item = item.with(a.mixedOr(held.valued), a.either)
		}
	}
	return item
}

// sharedWritten notes that something is written to an item that a variable refers to. A
// foreach by value goes over a copy, which still shares such items. One that refers to parts
// of the items goes over the array itself.
func (a *Analyzer) sharedWritten(r *slotReference, s *scope) {
	for i := range a.exits[a.fn.exits:] {
		e := &a.exits[a.fn.exits+i]
		if f, ok := ast.As[ast.Foreach](e.stmt); ok && !f.ByRef() && !takesParts(f.Value()) && !e.unrolled && e.swept.IsNil() && a.goesOver(f.Subject(), r, s) {
			e.swept = f.Subject()
		}
	}
}

func (a *Analyzer) goesOver(subject ast.Expr, r *slotReference, s *scope) bool {
	return slices.ContainsFunc(a.placesOf(subject, s), func(over slotReference) bool {
		return over.variable == r.variable && over.root == r.root && len(r.keys) > len(over.keys) && over.holds(r.slot)
	})
}

// sweptMade notes that a reference makes an item, which a foreach by reference over the
// array comes to as well and one by value does not.
func (a *Analyzer) sweptMade(r *slotReference, s *scope) {
	for i := range a.exits[a.fn.exits:] {
		e := &a.exits[a.fn.exits+i]
		if f, ok := ast.As[ast.Foreach](e.stmt); ok && !f.ByRef() && !e.rearranged {
			e.rearranged = a.goesOver(f.Subject(), r, s)
			continue
		}
		if subject, ok := a.sweeping(e.stmt); ok && e.swept.IsNil() && a.goesOver(subject, r, s) {
			e.swept = subject
		}
	}
}

// sharedItem gives what an item that a variable refers to holds by now, which a foreach by
// value over a copy of the array finds in it as well.
func (a *Analyzer) sharedItem(f ast.Foreach, it iteration, s *scope) valued {
	if f.ByRef() {
		return it.value
	}
	value := a.withShared(it.value, a.exits[len(a.exits)-1].shared, s)
	if s.references.live() == 0 {
		return value
	}
	for _, over := range a.placesOf(f.Subject(), s) {
		item := over.within(it.key.typ)
		for _, at := range s.beneath(item) {
			switch r := s.references.at(int(at)); {
			case len(r.keys) != len(item.keys) || r.covers(item, true) == absent:
			case r.maybe || !r.equal(item):
				value = value.with(a.slotValue(item, s), a.either)
			default:
				return a.slotValue(item, s)
			}
		}
	}
	return value
}

// sweeping gives what a foreach goes over by reference, unless its variable takes the name
// of it.
func (a *Analyzer) sweeping(st ast.Stmt) (ast.Expr, bool) {
	f, ok := ast.As[ast.Foreach](st)
	if !ok || !f.ByRef() || a.sameState(itemRoot(f.Subject()), f.Value()) {
		return ast.Expr{}, false
	}
	return f.Subject(), true
}

func (a *Analyzer) sameState(one, other ast.Expr) bool {
	if one.Kind() != other.Kind() {
		return false
	}
	key, ok := a.stateKey(one)
	if !ok {
		return false
	}
	same, _ := a.stateKey(other)
	return key == same
}

// sweptThrough notes that the items of an array that a foreach goes over by reference came
// to hold something new otherwise than through the variable of the foreach.
func (a *Analyzer) sweptThrough(r *slotReference, stored types.Type) {
	if !r.existing {
		return
	}
	for i := range a.exits[a.fn.exits:] {
		e := &a.exits[a.fn.exits+i]
		if subject, ok := a.sweeping(e.stmt); ok && e.element == r.name && !a.check.Contains(a.orMixed(e.value.typ), stored) {
			e.swept = subject
		}
	}
}

func (a *Analyzer) entersAlways(st ast.Stmt, start *scope) bool {
	if st.Kind() != ast.KindWhile && st.Kind() != ast.KindFor {
		return false
	}
	out := a.exhausted(st, start)
	defer a.release(out)
	return out.exited
}

func (a *Analyzer) walksOneItem(f ast.Foreach, back *scope) bool {
	walked := a.exits[len(a.exits)-1].iterated
	if !a.allOf(walked, hasOneItemAtMost) {
		return false
	}
	if !f.ByRef() {
		return true
	}
	left := a.quietly(f.Subject(), back).typ
	before, _ := a.iterate(walked)
	after, _ := a.iterate(left)
	return a.allOf(left, hasOneItemAtMost) && before == after
}

func hasOneItemAtMost(t types.Type) bool { return types.IsSealedShape(t) && t.Len() <= 1 }

func (a *Analyzer) entersOnce(st ast.Stmt, back *scope) bool {
	if back.exited {
		return true
	}
	var cond ast.Expr
	switch st.Kind() {
	case ast.KindFor:
		if conds := ast.Narrow[ast.For](st).Cond(); conds.Len() == 1 {
			cond = conds.At(0)
		}
	case ast.KindWhile:
		cond = ast.Narrow[ast.While](st).Cond()
	case ast.KindForeach:
		return a.walksOneItem(ast.Narrow[ast.Foreach](st), back)
	}
	if cond.IsNil() {
		return false
	}
	at := a.clone(back)
	a.quiet++
	defer func() { a.quiet-- }()
	defer a.perform(at)()
	again, _ := a.enter(cond, at)
	once := again.exited
	a.release(again)
	a.release(at)
	return once
}

func (a *Analyzer) replaceAfterLoop(out, start, back *scope) {
	if back.exited {
		return
	}
	for i, v := range out.vars.apart(&back.vars) {
		if !v.typ.Joined() {
			continue
		}
		before, _ := start.get(v.name)
		if left, ok := back.get(v.name); ok && left.typ.Kind() == types.KindMixed && !left.typ.Joined() && !isUnknown(before.typ) {
			out.vars.edit(i).typ = a.arena.Unjoined(v.typ)
		}
	}
}

func (a *Analyzer) isolated(s *scope) *scope {
	if a.features&FeatureIsolateLoopScopes != 0 && !a.infersAsPsalm() {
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
	for i, v := range s.vars.apart(&entry.vars) {
		if !v.path && entry.find(v.name) < 0 {
			s.vars.edit(i).maybe = true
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

// overlay notes that a foreach takes a variable of one that it is in.
func (a *Analyzer) overlay(inner ast.Foreach) {
	for i := range a.exits[a.fn.exits:] {
		e := &a.exits[a.fn.exits+i]
		outer, ok := ast.As[ast.Foreach](e.stmt)
		e.overlaid = e.overlaid || ok && (a.iterationTakes(inner, outer.Key()) || a.iterationTakes(inner, outer.Value()))
	}
}

func (a *Analyzer) iterationTakes(f ast.Foreach, target ast.Expr) bool {
	return target.Kind() == ast.KindVariable && (a.sameState(f.Key(), target) || a.sameState(f.Value(), target))
}

func (a *Analyzer) iterationWritten(st ast.Stmt, e *exit, back *scope) iteration {
	f, ok := ast.As[ast.Foreach](st)
	if !ok || back.exited || e.overlaid || e.rearranged || !a.narrowable(f.Subject()) || a.itemAnnotated(e.element) {
		return iteration{}
	}
	if f.ByRef() {
		return iteration{value: back.replacedItem(e.element)}
	}
	if e.dim == token.TextNone {
		if _, known := back.get(a.pathKey(f.Subject())); !known {
			return iteration{}
		}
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
	if s.exited || e.overlaid || e.dim == token.TextNone || e.element == token.TextNone {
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
	if written.key.typ.IsNil() || written.key.overflows&takenFromKey != 0 {
		written.key = before.key
	}
	if written.value.typ.IsNil() || types.Equal(before.key.typ, written.key.typ) && types.Equal(before.value.typ, written.value.typ) {
		return
	}
	written.value = written.value.each(a.arena.Unjoined)
	name := a.pathKey(f.Subject())
	held, ok := s.get(name)
	if held.maybe || !ok && f.Subject().Kind() == ast.KindVariable {
		return
	}
	array := a.quietly(f.Subject(), s)
	rewritable := generalArray
	if f.ByRef() {
		rewritable = isArray
	}
	if !a.allOf(array.typ, rewritable) {
		return
	}
	rewritten := func(array, key, value types.Type) types.Type {
		return a.arena.Map(array, func(atom types.Type) (types.Type, bool) {
			return a.revalued(atom, key, func(types.Type) types.Type { return value }), true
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

func (a *Analyzer) revalued(array, key types.Type, revalue func(value types.Type) types.Type) types.Type {
	if types.IsSealedShape(array) {
		if shape, changed := a.withItems(array, func(item types.Type) types.Type {
			return a.arena.ShapeItem(item.Key(), revalue(item.Value()), item.Optional())
		}); changed {
			return shape
		}
		return array
	}
	_, value := a.keyValue(array)
	if array.Kind() == types.KindList {
		return a.arena.List(revalue(value), sizeOf(array.NonEmpty()))
	}
	return a.arena.Array(key, revalue(value), sizeOf(array.NonEmpty()))
}

func (a *Analyzer) rejoin(entry, back *scope) *scope {
	next := a.clone(entry)
	back.vars.drop(markedVariable, func(v *variable) bool { return isForeachReferenceKey(v.name) && entry.find(v.name) < 0 })
	back.facts = slices.DeleteFunc(back.facts, func(f fact) bool { return strings.Contains(f.subject, token.TextLeftParen) })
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
			a.iterationRan(f, e.iterated, body)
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
		if e := a.exits[len(a.exits)-1]; e.runs {
			a.iterationRan(ast.Narrow[ast.Foreach](st), e.iterated, out)
		}
	}
	return out
}

func (a *Analyzer) skipped(met tested, loop ast.Stmt, s *scope) {
	if met.truth != types.AlwaysFalsy || met.natively == types.AlwaysFalsy {
		return
	}
	for i, v := range s.vars.all() {
		if v.path || a.mentions(loop.Node(), []string{v.name}) {
			s.vars.edit(i).native = a.arena.Mixed(types.MixedAny)
		}
	}
}

func nonEmptyArray(t types.Type) bool { return isArray(t) && t.NonEmpty() }

func (a *Analyzer) unentered(f ast.Foreach, iterated valued, s *scope) {
	key, value := a.iterateValue(iterated)
	a.exits = append(a.exits, exit{stmt: f.Stmt(), loop: true, final: true, key: key, value: value})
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
	held, end := a.test(cond, s)
	condition := tested{decision: a.truthAfter(cond), held: held, checked: a.checked(cond)}
	untracked := a.untrackedItems(cond, s, looping)
	body := a.parted(cond, end, s)
	a.forgetUntracked(untracked, body, s)
	switch {
	case a.excludeDocumented(condition.decision, body, s):
	case condition.truth == types.AlwaysTruthy:
		s.leaves(condition.natively == condition.truth)
	case condition.truth == types.AlwaysFalsy:
		body.leaves(condition.natively == condition.truth)
	}
	return body, condition
}

func (a *Analyzer) enterTest(cond ast.Expr, s *scope) (*scope, tested) {
	a.loopTail = conjoinedTail(cond)
	defer func() { a.loopTail = ast.Expr{} }()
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

func (e *exit) jumpOrigin() mixedOrigin {
	if e.loop {
		return originOfEarlier
	}
	return originOfLater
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
	return len(x.facts) == len(y.facts) && a.alike(x, y, x.links.equal)
}

// alike tells whether two scopes hold the same values, and the second one all facts of the
// first. What the variables are known by is compared by links.
func (a *Analyzer) alike(x, y *scope, links func(x, y uint32) bool) bool {
	if x.vars.count(anyVariable) != y.vars.count(anyVariable) || x.exited != y.exited || !sameSetters(x.setters, y.setters) || !sameReferences(x, y) {
		return false
	}
	for i, f := range x.facts {
		if (i >= len(y.facts) || y.facts[i] != f) && !slices.Contains(y.facts, f) {
			return false
		}
	}
	for _, v := range x.vars.apart(&y.vars) {
		i := y.find(v.name)
		if i < 0 {
			return false
		}
		o := *y.vars.at(i)
		if !links(v.links, o.links) {
			return false
		}
		o.links, o.by, o.mixed, o.taken, o.partly = v.links, v.by, v.mixed, v.taken, v.partly
		if o != *v {
			return false
		}
	}
	return true
}

// widen makes what a round of a loop changes change only a limited number of times more, and gives
// what it did that for as it was before, until it is asked again.
func (a *Analyzer) widen(next, head *scope, round int) []variable {
	a.widenedFrom = a.widenedFrom[:0]
	pass := a.widenedPass
	if round > narrowsUntil {
		pass = a.grownPass
	}
	next.keepSetters(head)
	for i, v := range next.vars.apart(&head.vars) {
		switch j := head.find(v.name); {
		case j >= 0:
			widened := a.together(head.vars.at(j).valued, v.valued, pass)
			if widened.typ != v.typ {
				a.widenedFrom = append(a.widenedFrom, *v)
			}
			next.vars.edit(i).valued = widened
		case v.path && !isExclusionKey(v.name):
			a.widenedFrom = append(a.widenedFrom, *v)
			next.vars.remove(i)
		}
	}
	a.settleReferences(next)
	return a.widenedFrom
}

// widenFacts makes the facts that tell the values of the loop from those before it
// tell the widened ones, as joining them in another round does.
func (a *Analyzer) widenFacts(s, start *scope, from []variable) {
	for _, v := range from {
		held, ok := s.get(v.name)
		if !ok || held.maybe || held.typ.IsNil() {
			continue
		}
		was, now := a.gained(v.typ, held.typ, start.surely(v.name))
		for i := range s.facts {
			f := &s.facts[i]
			if f.subject == v.name && !f.guard.IsNil() && types.Equal(f.guard, was) {
				f.guard = now
			}
			switch {
			case f.variable != v.name || f.typ.IsNil():
			case types.Equal(f.typ, v.typ):
				f.typ = held.typ
				a.widenNative(f, held.native)
			case types.Equal(f.typ, was):
				f.typ = now
				a.widenNative(f, held.native)
			}
		}
	}
}

// gained gives what a loop adds to the type a variable has before it, as it was and
// as it is widened, or nothing if either cannot be told from that type.
func (a *Analyzer) gained(joined, widened, before types.Type) (was, now types.Type) {
	if before.IsNil() {
		return was, now
	}
	was, now = a.onlyIn(joined, before), a.onlyIn(widened, before)
	if was.IsNil() || now.IsNil() || was.Kind() == types.KindNever {
		return types.Type{}, types.Type{}
	}
	return was, now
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

// grownPass is widenedPass for a round that takes back nothing of what the one before it gave.
func (a *Analyzer) grownPass(before, after types.Type) types.Type {
	if after.IsNil() {
		return after
	}
	return a.widenedPass(before, a.join(before, after))
}

func (a *Analyzer) widened(before, after types.Type) types.Type {
	defer a.arena.Relate().Done()
	return a.widenedAt(before, after, 0)
}

func (a *Analyzer) widenedAtoms(before, after types.Type) types.Type {
	was, okBefore := intBounds(before)
	now, okAfter := intBounds(after)
	if okBefore && okAfter {
		return a.widenedInts(was, hull(was, now))
	}
	after = a.withoutNewHoles(before, after)
	return a.arena.GeneralizeSpecific(a.arena.MapWider(after, func(atom types.Type) (types.Type, bool) {
		if a.anyOf(before, func(was types.Type) bool { return types.Equal(was, atom) }) {
			return types.Type{}, false
		}
		switch {
		case isIntRange(atom) && a.anyOf(before, isIntRange):
			was, _ := intBounds(a.filter(before, isInt))
			return a.widenedInts(was, atom.Range()), true
		case isFloatRange(atom) && a.anyOf(before, isFloatRange):
			return a.widenedFloats(before, atom), true
		case !atom.KeyBound().IsNil():
			return a.arena.Unbounded(atom), true
		}
		return types.Type{}, false
	}))
}

// withoutNewHoles fills the holes between the integers in a type that were not there before. A
// loop that adds to a number moves the hole that a comparison leaves by one each time.
func (a *Analyzer) withoutNewHoles(before, after types.Type) types.Type {
	if !a.anyOf(before, isInt) || !a.anyOf(after, isIntRange) {
		return after
	}
	ints := a.filter(after, isInt)
	bounds, _ := intBounds(ints)
	return a.arena.Union(after, a.check.Intersect(a.arena, a.filter(before, isInt), a.arena.IntRange(bounds)))
}

func isIntRange(t types.Type) bool { return t.Kind() == types.KindInt }

func isFloatRange(t types.Type) bool { return t.Kind() == types.KindFloat }

// widenedInts lets a range of integers grow without end where it grows past the one before it.
func (a *Analyzer) widenedInts(was, now types.Range) types.Type {
	if was.HasMin && now.Min < was.Min {
		now.HasMin = false
	}
	if was.HasMax && now.Max > was.Max {
		now.HasMax = false
	}
	if !now.HasMin && !now.HasMax {
		return a.arena.Int()
	}
	return a.arena.IntRange(now)
}

// widenedFloats lets a range of floats grow without end where it grows past those before it.
func (a *Analyzer) widenedFloats(before, after types.Type) types.Type {
	now, ranged := after.FloatRange()
	if !ranged {
		return after
	}
	was := floatBounds(before)
	if now.Min < was.Min {
		now.Min = math.Inf(-1)
	}
	if now.Max > was.Max {
		now.Max = math.Inf(1)
	}
	return a.arena.FloatRange(now)
}

// floatBounds gives the bounds of the floats in a type that holds any.
func floatBounds(t types.Type) types.FloatRange {
	bounds := types.FloatRange{Min: math.Inf(1), Max: math.Inf(-1)}
	for atom := range t.Atoms() {
		if r, ok := atom.FloatRange(); ok {
			bounds.Min, bounds.Max = min(bounds.Min, r.Min), max(bounds.Max, r.Max)
		}
	}
	return bounds
}

func (a *Analyzer) leave(s *scope) {
	e := a.exits[len(a.exits)-1]
	if e.scope != nil {
		a.absorbWith(originOfEarlier, s, e.scope)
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
			a.arrive(landing{exit: i, next: true}, s)
		} else {
			a.arrive(landing{exit: i}, s)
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

// arrive brings the state of a jump to where it goes, by way of every finally that
// it leaves.
func (a *Analyzer) arrive(to landing, s *scope) {
	if n := len(a.flow.finals) - 1; n >= a.flow.base.finals && to.exit < a.flow.finals[n].exits {
		f := &a.flow.finals[n]
		a.absorb(f.left, s)
		at := slices.IndexFunc(f.jumps, func(j jumping) bool { return j.to == to })
		if at < 0 {
			at = len(f.jumps)
			f.jumps = append(f.jumps, jumping{to: to})
		}
		a.collect(originOfEarlier, &f.jumps[at].scope, s)
		return
	}
	if to.exit == outsideJumps {
		return
	}
	e := &a.exits[to.exit]
	if to.next {
		a.collect(originOfEarlier, &e.next, s)
	} else {
		a.collect(e.jumpOrigin(), &e.scope, s)
	}
}

func jumpWord(st ast.Stmt) string {
	if st.Kind() == ast.KindContinue {
		return token.TextContinue
	}
	return token.TextBreak
}

func (a *Analyzer) collect(origin mixedOrigin, dst **scope, s *scope) {
	switch {
	case s.exited:
	case *dst == nil:
		*dst = a.clone(s)
	default:
		a.absorbWith(origin, *dst, s)
	}
}
