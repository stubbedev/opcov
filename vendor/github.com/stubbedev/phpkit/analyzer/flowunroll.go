package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	foreachUnrollLimit       = 16
	foreachUnrollNestedLimit = 8
)

func (a *Analyzer) unrolledKeys(f ast.Foreach, iterated types.Type) (int, bool) {
	if a.infersAsPsalm() || f.ByRef() || f.Value().Kind() != ast.KindVariable && !destructures(f.Value()) || takesParts(f.Value()) || !f.Key().IsNil() && f.Key().Kind() != ast.KindVariable || iterated.IsNil() {
		return 0, false
	}
	keys := 0
	for atom := range iterated.Atoms() {
		if atom.Kind() != types.KindShape || a.strict&StrictKeyOrder != 0 && !placesKnown(atom) {
			return 0, false
		}
		keys += atom.Len()
	}
	switch factor := max(a.fn.unrollFactor, 1); {
	case keys == 0 || keys > foreachUnrollLimit || !a.rereads.exactAt(f.Stmt().ID()):
		return 0, false
	case a.inLoopPass(len(a.exits)) && !a.writesOffsetWith(f):
		a.deferredUnrolls++
		return 0, false
	case factor > 1 && factor*keys > foreachUnrollNestedLimit:
		return 0, false
	}
	return keys, true
}

func (a *Analyzer) inLoopPass(enclosing int) bool {
	for _, e := range a.exits[a.fn.exits:enclosing] {
		if e.loop && !e.unrolled && !e.final {
			return true
		}
	}
	return false
}

func (a *Analyzer) unrollsInFinalWalk(deferred int) bool {
	return a.deferredUnrolls > deferred && !a.inLoopPass(len(a.exits)-1)
}

func (a *Analyzer) writesOffsetWith(f ast.Foreach) bool {
	names := make([]string, 0, 2)
	for _, v := range [...]ast.Expr{f.Key(), f.Value()} {
		if variable, ok := ast.As[ast.Variable](v); ok {
			names = append(names, ast.VariableName(a.src.Text, variable))
		}
	}
	writes := false
	ast.Walk(f.Body().Node(), func(n ast.Node) bool {
		if writes {
			return false
		}
		if as, ok := ast.As[ast.Assign](n); ok {
			writes = a.dimMentions(as.Target(), names)
		}
		return !writes
	})
	return writes
}

func (a *Analyzer) dimMentions(target ast.Expr, names []string) bool {
	for d, ok := ast.As[ast.ArrayDimFetch](target); ok; d, ok = ast.As[ast.ArrayDimFetch](d.Array()) {
		if !d.Dim().IsNil() && a.mentions(d.Dim().Node(), names) {
			return true
		}
	}
	return false
}

func (a *Analyzer) mentions(within ast.Node, names []string) bool {
	found := false
	ast.Walk(within, func(n ast.Node) bool {
		if v, ok := ast.As[ast.Variable](n); ok {
			name := ast.VariableName(a.src.Text, v)
			for _, want := range names {
				found = found || name == want
			}
		}
		return !found
	})
	return found
}

type unrolling struct {
	keys int
	held handling
	some handling
}

func (a *Analyzer) unroll(f ast.Foreach, iterated valued, u unrolling, s *scope) {
	a.exits = append(a.exits, exit{stmt: f.Stmt(), loop: true, unrolled: true, held: u.held, some: u.some, iterated: iterated.typ, dim: a.iterationDim(f, iterated.typ), element: a.iterationElement(f)})
	outer := a.fn.unrollFactor
	a.fn.unrollFactor = max(outer, 1) * u.keys
	defer func() { a.fn.unrollFactor = outer }()
	thrown, points := len(a.flow.thrown), len(a.flow.points)
	start := a.entered(f.Stmt(), s)
	defer a.release(start)
	reading := a.enterRereads(f.Stmt().ID())
	defer a.leaveRereads()
	a.rereads.add(reading, u.keys)
	var body, ends *scope
	for shape := range iterated.typ.Atoms() {
		entries, end := a.unrolledShape(f, iterated.as(shape), start, 1)
		if entries == nil {
			continue
		}
		a.collect(originOfEarlier, &body, entries)
		a.release(entries)
		if end != nil {
			a.collect(originOfEarlier, &ends, end)
			a.release(end)
		}
	}
	if ends != nil && a.anyOf(iterated.typ, types.Type.Unsealed) {
		a.beyondKeys(f, iterated, body, ends, reading)
	}
	a.flow.thrown, a.flow.points = a.flow.thrown[:thrown], a.flow.points[:points]
	breaks := a.exits[len(a.exits)-1].scope
	a.exits[len(a.exits)-1].scope = nil
	a.itemsAgain(f, body)
	reported := len(a.issues)
	if destructures(f.Value()) {
		a.takenApart(f, iterated, start)
	}
	a.iterationDefined(f, body)
	a.stmt(f.Body(), body)
	a.release(body)
	if !a.anyOf(iterated.typ, types.Type.Unsealed) {
		a.judgeEachItem(f, iterated, start, reported)
	}
	last := a.exits[len(a.exits)-1]
	a.exits = a.exits[:len(a.exits)-1]
	a.leaveJumps()
	a.releaseAll(last.scope, last.next)
	if breaks != nil {
		a.collect(originOfEarlier, &ends, breaks)
		a.release(breaks)
	}
	if ends == nil {
		ends = a.clone(s)
		ends.exited = true
	}
	switch {
	case !a.allOf(iterated.typ, nonEmptyArray):
		a.neverEntered(f.Subject(), s)
		a.absorb(ends, s)
	case a.maySkip(iterated.native):
		a.absorbSkipped(ends, s)
	}
	a.leaveExcluded(ends, s.exclusion)
	a.replace(s, ends)
	if !endsWithLastItem(iterated.typ) {
		last.item, last.whole = token.TextNone, 0
	}
	last.iterated = iterated.typ
	a.itemsHandled(f, last, s)
}

// takenApart judges once how the loop takes its items apart, for all of them together.
func (a *Analyzer) takenApart(f ast.Foreach, iterated valued, start *scope) {
	var all iteration
	all.key, all.value = a.iterateValue(iterated)
	outer := a.exits[len(a.exits)-1]
	parts := a.clone(start)
	a.bindIteration(f, all, parts)
	a.release(parts)
	a.exits[len(a.exits)-1] = outer
}

func (v valued) as(t types.Type) valued {
	v.typ = t
	return v
}

// judgeEachItem keeps what the body was found to do wrong with all items at once where it
// does so with one of them, for only there each key goes with its own value.
func (a *Analyzer) judgeEachItem(f ast.Foreach, iterated valued, start *scope, reported int) {
	if a.quiet > 0 || !slices.ContainsFunc(a.issues[reported:], restsOnItem) {
		return
	}
	joined := slices.Clone(a.issues[reported:])
	a.issues = a.issues[:reported]
	thrown, points := len(a.flow.thrown), len(a.flow.points)
	e := &a.exits[len(a.exits)-1]
	outer := *e
	e.scope, e.next = nil, nil
	leave := a.observing()
	a.quiet--
	outerJudging := a.fn.judgingItems
	a.fn.judgingItems = true
	for shape := range iterated.typ.Atoms() {
		entries, end := a.unrolledShape(f, iterated.as(shape), start, 0)
		a.releaseAll(entries, end)
	}
	a.fn.judgingItems = outerJudging
	a.quiet++
	leave()
	e = &a.exits[len(a.exits)-1]
	a.releaseAll(e.scope, e.next)
	*e = outer
	a.flow.thrown, a.flow.points = a.flow.thrown[:thrown], a.flow.points[:points]
	kept := joined[:0]
	for _, issue := range joined {
		if !restsOnItem(issue) {
			kept = append(kept, issue)
			continue
		}
		if judged, ok := issue.ofItems(a.issues[reported:]); ok {
			kept = append(kept, judged)
		}
	}
	a.issues = append(a.issues[:reported], kept...)
}

func (a *Analyzer) releaseAll(scopes ...*scope) {
	for _, s := range scopes {
		if s != nil {
			a.release(s)
		}
	}
}

func restsOnItem(i Issue) bool { return !consensusCodes.has(i.Code) }

// ofItems gives what to report for an issue of all items at once: that of the only item to
// which it applies, itself for several of them, and nothing where it applies to none. What
// is found of one item but holds only if it is found of all of them stands for none.
func (i Issue) ofItems(each []Issue) (Issue, bool) {
	first, found := i, false
	for _, item := range each {
		switch {
		case !restsOnItem(item) || !i.concernsSame(item):
		case !found:
			first, found = item, true
		case !first.tellsSame(item):
			return i, true
		}
	}
	return first, found
}

// concernsSame tells whether two issues are about the same thing at the same place.
func (i Issue) concernsSame(other Issue) bool {
	if i.Span != other.Span {
		return false
	}
	switch codeTable[i.Code].shape {
	case shapeArgument, shapeParameter, shapeMember:
		return i.subject.class == other.subject.class && i.subject.name == other.subject.name && i.name == other.name && i.position == other.position
	}
	return true
}

func (a *Analyzer) beyondKeys(f ast.Foreach, iterated valued, body, ends *scope, reading rereadAt) {
	at := len(a.exits) - 1
	a.exits[at].key, a.exits[at].value = a.iterateValue(iterated)
	head := a.clone(ends)
	a.quiet++
	defer func() { a.quiet-- }()
	for round := 1; ; round++ {
		entry := a.clone(head)
		a.absorb(entry, ends)
		held := iteration{a.exits[at].key, a.exits[at].value}
		a.exits[at].value = held.value.with(a.sharedItem(f, held, entry), a.either)
		back, out := a.pass(f.Stmt(), entry)
		a.release(out)
		a.release(entry)
		if back.exited {
			a.release(back)
			break
		}
		a.absorb(body, back)
		if round >= widenAfter {
			a.widen(back, head, round)
			back.limitFacts(head, round)
		}
		settled := a.same(head, back)
		if !settled && !a.goesOn(reading, round) {
			settled = a.generalizeUnsettled(back, head)
		}
		if settled {
			a.release(back)
			break
		}
		a.release(head)
		head = back
	}
	a.absorb(ends, head)
	a.release(head)
}

func (a *Analyzer) unrolledShape(f ast.Foreach, shape valued, s *scope, quiet int) (entries, end *scope) {
	chain := a.clone(s)
	walked := 0
	var held iteration
	for item := range shape.typ.Elems() {
		iter := a.clone(chain)
		held = a.itemIteration(shape, item)
		held.value = a.sharedItem(f, held, chain)
		apart := 0
		if destructures(f.Value()) {
			apart = quiet
		}
		a.quiet += apart
		a.bindIteration(f, held, iter)
		a.quiet -= apart
		a.collect(originOfBoth, &entries, iter)
		walked++
		a.quiet += quiet
		a.stmt(f.Body(), iter)
		a.continued(iter)
		a.quiet -= quiet
		a.bodyEnded(f.Stmt(), iter)
		switch {
		case iter.exited && item.Optional():
			a.release(iter)
		case iter.exited:
			a.release(iter)
			a.release(chain)
			return entries, nil
		case item.Optional():
			a.absorb(iter, chain)
			a.release(chain)
			chain = iter
		default:
			a.release(chain)
			chain = iter
		}
	}
	switch {
	case walked == 0:
		a.release(chain)
		return nil, nil
	case walked == 1 && !a.followsValues():
		again := a.clone(chain)
		a.quiet++
		a.bindIteration(f, held, again)
		a.quiet--
		a.absorb(entries, again)
		a.release(again)
	}
	return entries, chain
}

// iterationDefined notes what the variables of a loop hold where its body starts.
func (a *Analyzer) iterationDefined(f ast.Foreach, body *scope) {
	for _, target := range [...]ast.Expr{f.Key(), f.Value()} {
		if v, ok := ast.As[ast.Variable](target); ok && a.rec != nil {
			held, _ := body.get(ast.VariableName(a.src.Text, v))
			a.defined(v, held.valued)
		}
	}
}

func endsWithLastItem(iterated types.Type) bool {
	if iterated.IsUnion() || iterated.Unsealed() {
		return false
	}
	for item := range iterated.Elems() {
		if item.Optional() {
			return false
		}
	}
	return true
}

func (a *Analyzer) unrolledItem(f ast.Foreach, key types.Type) string {
	array, ok := a.valueHolder(f.Subject())
	if !ok || !a.followsValues() {
		return token.TextNone
	}
	return a.arena.Text(array, dimOpen, itemText(key), dimClose)
}

var iterationTargetCodes = offsetWriteCodes.union(arrayKeyCodes)

func (a *Analyzer) entered(st ast.Stmt, s *scope) *scope {
	start := a.clone(s)
	f, ok := ast.As[ast.Foreach](st)
	if !ok || !a.narrowable(f.Subject()) {
		return start
	}
	iterated := a.exits[len(a.exits)-1].iterated
	if !f.ByRef() {
		iterated = a.leaveIterable(f.Subject(), iterated, start)
	}
	if !iterated.IsNil() && a.allOf(iterated, isArray) && !a.allOf(iterated, types.Type.NonEmpty) {
		a.refineNonEmpty(f.Subject(), start)
	}
	for d, ok := ast.As[ast.ArrayDimFetch](f.Subject()); ok && a.narrowable(d.Array()); d, ok = ast.As[ast.ArrayDimFetch](d.Array()) {
		a.leaveAccessible(d.Array(), start)
	}
	return start
}

// leaveIterable leaves out what a loop cannot go over, nor over an item of it, and gives what is
// left: PHP runs no body for null and for a scalar, reads null from them, and only text from a
// string.
func (a *Analyzer) leaveIterable(subject ast.Expr, held types.Type, start *scope) types.Type {
	if !a.anyOf(held, withoutItems) || a.allOf(held, withoutItems) {
		return held
	}
	a.refine(subject, start, refinement{removed: a.arena.Union(a.arena.Null(), a.arena.Scalar())})
	return a.filter(held, func(atom types.Type) bool { return !withoutItems(atom) })
}

// leaveAccessible leaves out what has no items to loop over, among it an object that throws
// when it is asked for one.
func (a *Analyzer) leaveAccessible(container ast.Expr, start *scope) {
	if a.anyOf(a.leaveIterable(container, a.quietly(container, start).typ, start), a.throwsOnOffset) {
		a.refine(container, start, refinement{to: a.offsetContainers(false)})
	}
}

func (a *Analyzer) throwsOnOffset(atom types.Type) bool {
	if atom.Kind() != types.KindNamed {
		return false
	}
	k, ok := a.classNamed(atom.Class())
	return ok && !a.hasArrayAccess(k)
}

func withoutItems(atom types.Type) bool { return isNull(atom) || isScalar(atom) }

func (a *Analyzer) bindKey(f ast.Foreach, key valued, body *scope) {
	if f.Key().IsNil() {
		return
	}
	a.assign(f.Key(), key, body)
	a.implicitlyRan(body, f.Key().Node())
}

// sharesVariable tells whether two targets have a variable in common, so that it matters which
// of them is assigned to first.
func (a *Analyzer) sharesVariable(x, y ast.Expr) bool {
	shares := false
	eachVariable(x, func(v ast.Variable) {
		eachVariable(y, func(other ast.Variable) {
			shares = shares || ast.VariableName(a.src.Text, v) == ast.VariableName(a.src.Text, other)
		})
	})
	return shares
}

func eachVariable(e ast.Expr, visit func(ast.Variable)) {
	ast.Walk(e, func(n ast.Node) bool {
		if v, ok := ast.As[ast.Variable](n); ok {
			visit(v)
		}
		return true
	})
}

// bindIteration assigns what a foreach gives to its targets. PHP comes to the key after the value.
func (a *Analyzer) bindIteration(f ast.Foreach, it iteration, body *scope) {
	outer := a.silence(iterationTargetCodes)
	keyLast := a.sharesVariable(f.Key(), f.Value())
	if !keyLast {
		a.bindKey(f, it.key, body)
	}
	element, refers := ast.As[ast.Variable](f.Value())
	refers = refers && f.ByRef()
	if refers {
		body.detach(ast.VariableName(a.src.Text, element))
	}
	a.detachParts(f.Value(), body)
	if e := a.exits[len(a.exits)-1]; e.item != token.TextNone {
		a.itemsHandled(f, e, body)
	}
	if !f.ByRef() && !a.exits[len(a.exits)-1].runs {
		a.flow.iterating = f.Value().ID()
	}
	if f.ByRef() {
		body.watched.log.binding(f.Value(), a.src.Text, func() { a.assign(f.Value(), it.value, body) })
	} else {
		a.assign(f.Value(), it.value, body)
	}
	a.flow.iterating = 0
	if keyLast {
		a.bindKey(f, it.key, body)
	}
	a.followReferences(body)
	a.iterationDefined(f, body)
	a.itemTaken(f, it.value.typ, body)
	if e := &a.exits[len(a.exits)-1]; e.unrolled {
		e.item = a.unrolledItem(f, it.key.typ)
		a.itemBound(f, it.value.typ, body)
	}
	a.silent = outer
	if refers {
		a.referToItem(ast.VariableName(a.src.Text, element), f.Subject(), it.key.typ, body)
	}
	if takesParts(f.Value()) {
		items := a.referencedSlots(token.TextNone, f.Subject(), body)
		for i := range items {
			items[i].slot = items[i].within(a.orArrayKey(it.key.typ))
		}
		a.referToParts(f.Value(), items, body)
	}
	if !refers && body.references.live() > 0 && !a.peeking() {
		items := a.itemsGiven(f.Subject(), body)
		a.copyGiven(f.Value(), items.within(a.orArrayKey(it.key.typ)), body)
	}
	a.trackIteration(f, it.value, body)
	a.bindKeyed(f, body)
	a.implicitlyRan(body, f.Value().Node())
}

func (a *Analyzer) trackIteration(f ast.Foreach, value valued, body *scope) {
	if v, ok := ast.As[ast.Variable](f.Value()); ok {
		body.bind(ast.VariableName(a.src.Text, v), boundByForeach)
	}
	key, ok := ast.As[ast.Variable](f.Key())
	if !ok {
		return
	}
	name := ast.VariableName(a.src.Text, key)
	body.bind(name, boundByForeach)
	a.keyIterated(f, name, body)
	if dim := a.exits[len(a.exits)-1].dim; dim != token.TextNone && !value.typ.IsNil() {
		body.narrowPath(dim, value)
	}
}

func (a *Analyzer) bindKeyed(f ast.Foreach, body *scope) {
	key, ok := ast.As[ast.Variable](f.Value())
	if !ok {
		return
	}
	name, args, ok := a.calledFunction(f.Subject())
	if !ok || name != functionArrayKeys || args.Args().Len() == 0 {
		return
	}
	array := args.Args().At(0).Value()
	if !a.narrowable(array) {
		return
	}
	_, value := a.iterateValue(a.quietly(array, body))
	path := a.variableDim(a.pathKey(array), key)
	body.narrowPath(path, a.mixedOr(value))
	if a.infersAsPsalm() {
		body.untrack(path)
	}
}
