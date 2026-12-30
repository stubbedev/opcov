package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type matching struct {
	subject    ast.Expr
	whole      types.Type
	remaining  valued
	conditions bool
	settled    bool
	exhausted  bool
	natively   coverage
	postponed  postponed
}

type coverage struct {
	settled   bool
	exhausted bool
}

// leavesNothing tells whether no value of the subject reaches the next arm.
func (m matching) leavesNothing() bool { return m.settled || m.exhausted && !m.remaining.missable }

func (c *coverage) cover(truth types.Truth, remaining valued) {
	c.settled = c.settled || truth == types.AlwaysTruthy
	c.exhausted = c.exhausted || c.settled || !remaining.doubted && remaining.native.Kind() == types.KindNever
}

// usedUp tells whether no value of a subject is left. One that is doubted may be any other.
func usedUp(remaining valued) bool {
	return !remaining.doubted && remaining.typ.Kind() == types.KindNever
}

type armReach struct {
	documented bool
	natively   bool
}

func (a *Analyzer) match(m ast.Match, s *scope) types.Type {
	subject := a.evaluate(m.Subject(), s)
	matched := matching{subject: m.Subject(), whole: subject.typ, remaining: subject.each(a.namingFinals), conditions: subject.typ.Kind() == types.KindTrue}
	matched.postponed = a.postponing(&matched)
	rest, unmatched := a.clone(s), a.clone(s)
	unmatched.exited = true
	joined := a.pile(nil, unmatched)
	last, silent := a.flow.last, a.silent
	mark, nativeMark := len(a.typeBuf), len(a.nativeBuf)
	var overflows overflow
	missable := false
	for i, arm := range m.Arms().All() {
		before := matched
		branch, taken := a.armTaken(&matched, arm.Conds(), rest, i == m.Arms().Len()-1)
		if matched.settled {
			a.silence(conditionCodes)
		}
		a.flow.unused = append(a.flow.unused, arm.Body().ID())
		outer := a.excludeEvaluated(before.leavesNothing() || !taken.documented, before.natively.exhausted || !taken.natively, branch)
		body := a.evaluate(arm.Body(), branch)
		branch.exclusion = outer
		a.flow.unused = a.flow.unused[:len(a.flow.unused)-1]
		if taken.documented {
			a.typeBuf = append(a.typeBuf, body.typ)
			overflows |= body.gathered() &^ overflowsNatively
			missable = missable || body.missable
		}
		if taken.natively {
			a.nativeBuf = append(a.nativeBuf, body.native)
			overflows |= body.gathered() &^ overflowsTyped
		}
		a.endArm(arm.Body(), body, branch)
		joined = a.pile(joined, branch)
	}
	a.dropPostponed(&matched.postponed)
	after := a.unpile(joined)
	if matched.exhausted && !matched.natively.exhausted && a.strict&StrictNativeBranches != 0 {
		a.noteThrow(a.arena.Named(token.TextUnhandledMatch, types.Exact), thrownDirectly, m.Span())
	}
	a.flow.last, a.silent = last, silent
	a.release(rest)
	t, native := a.armsType(a.typeBuf[mark:]), a.armsType(a.nativeBuf[nativeMark:])
	a.typeBuf, a.nativeBuf = a.typeBuf[:mark], a.nativeBuf[:nativeMark]
	if after.exited {
		a.release(after)
	} else {
		a.replace(s, after)
	}
	given := a.gatheredFrom(normalized(t, native), overflows).missing(missable)
	a.sourced = heldSource(given)
	return given.typ
}

func (a *Analyzer) armsType(arms []types.Type) types.Type {
	if slices.ContainsFunc(arms, types.Type.IsNil) {
		return types.Type{}
	}
	return a.arena.Union(arms...)
}

// tests tells whether an arm of match (true) is taken for what its condition tells. One
// that is no boolean is never the same as true, however truthy it is.
func (a *Analyzer) tests(m *matching, cond types.Type) bool {
	return m.conditions && (cond.IsNil() || a.allOf(cond, isBoolean))
}

func (a *Analyzer) armTaken(m *matching, conds ast.Nodes[ast.Expr], rest *scope, last bool) (*scope, armReach) {
	if conds.Len() == 0 {
		a.takePostponed(m, rest)
		taken := armReach{documented: true, natively: !m.natively.settled}
		m.exhausted, m.natively.exhausted = true, true
		return a.clone(rest), taken
	}
	var branch *scope
	var taken armReach
	for _, cond := range conds.All() {
		if last {
			a.flow.last = cond.ID()
		}
		later := m.postponed.possible && constantCase(cond)
		if !later {
			a.takePostponed(m, rest)
		}
		v := a.evaluate(cond, rest)
		if later = later && a.postpone(m, v); !later {
			a.takePostponed(m, rest)
		}
		a.maskAmbiguity(m.subject, m.whole, v.typ, true, cond.Span(), rest)
		d := a.armTruth(m, cond, v, rest)
		next := a.clone(rest)
		switch {
		case a.tests(m, v.typ):
			untracked := a.untrackedItems(cond, rest, branching)
			a.narrow(cond, next, true)
			a.narrow(cond, rest, false)
			a.forgetUntracked(untracked, next, rest)
		case later:
			a.narrowIdentity(m.subject, cond, next, true)
			a.narrowReleasesTo(m.subject, cond, next, true, true)
		default:
			a.narrowIdentity(m.subject, cond, next, true)
			a.sizeMatched(m.subject, v.typ, next)
			a.narrowIdentity(m.subject, cond, rest, false)
			a.narrowReleasesTo(m.subject, cond, next, true, true)
			a.narrowReleasesTo(m.subject, cond, rest, true, false)
		}
		if !later {
			m.remaining = a.remainingAfter(m.remaining, v)
		}
		taken.documented = taken.documented || d.truth != types.AlwaysFalsy && !m.settled
		taken.natively = taken.natively || d.natively != types.AlwaysFalsy && !m.natively.settled
		m.settled = m.settled || d.truth == types.AlwaysTruthy
		m.exhausted = m.exhausted || m.settled || usedUp(m.remaining)
		m.natively.cover(d.natively, m.remaining)
		if branch == nil {
			branch = next
			continue
		}
		a.absorb(branch, next)
		a.release(next)
	}
	return branch, taken
}

func (a *Analyzer) remainingAfter(remaining, matched valued) valued {
	left := remaining.doubting(false).with(matched, func(t, value types.Type) types.Type {
		if value.IsNil() || !constantValue(value) {
			return t
		}
		return a.leftOf(t, value)
	})
	if matched.native.IsNil() {
		left.native = remaining.native
	}
	return left.doubting(comparesDoubted(remaining, matched)).missing(remaining.missable && matched.typ.Kind() != types.KindNull)
}

func (a *Analyzer) leftOf(t, removed types.Type) types.Type {
	if !settled(t) && t.Kind() != types.KindMixed {
		return t
	}
	return a.check.Subtract(a.arena, t, removed, &a.cases)
}

func (a *Analyzer) armTruth(m *matching, cond ast.Expr, v valued, rest *scope) decision {
	switch {
	case m.settled:
		return undecidable
	case a.tests(m, v.typ):
		d := a.truthAfter(cond)
		if !a.checked(cond) {
			a.condition(cond, d)
		}
		return d
	case a.dynamic(m.subject) || a.dynamic(cond) || comparesDoubted(m.remaining, v):
		return undecidable
	}
	relation := func(held, with types.Type) types.Truth {
		truth := a.identical(held, with)
		if truth == types.MaybeTruthy && a.excludesAll(rest, assigned(m.subject), held, with, a.identical) {
			return types.AlwaysFalsy
		}
		return truth
	}
	d := certainly(a.related(m.remaining, v, false, relation))
	if d.truth != types.MaybeTruthy && (!m.remaining.certain() || !v.certain()) {
		d.natively = a.related(m.remaining, v, true, relation)
	}
	a.condition(cond, d)
	return d
}

func (a *Analyzer) exhaustive(m ast.Match, mark int) {
	if !a.reports(codes(MatchNotExhaustive)) {
		return
	}
	remaining, ok := a.unmatched(m, mark)
	if !ok {
		remaining, ok = a.evaluatedType(m.Subject(), mark)
		ok = ok && (remaining.Kind() == types.KindMixed && !remaining.Unresolved() || a.anyOf(remaining, unboundTemplate))
	}
	if !ok || remaining.Kind() == types.KindNever || a.handles(a.arena.Named(token.TextUnhandledMatch, types.Exact)) {
		return
	}
	a.report(typed(MatchNotExhaustive, m.Subject().Span(), m.Subject().Span().Text(a.src.Text), remaining))
}

// comparesDoubted tells whether what is compared was doubted on either side, so that nothing tells
// how that ends.
func comparesDoubted(subject, value valued) bool { return subject.doubted || value.doubted }

// matchesDoubted tells whether an arm compares what is doubted: the subject, as it was when PHP read
// it, once and before the arms, or the value of the arm.
func (a *Analyzer) matchesDoubted(m ast.Match, mark int) bool {
	subject := a.evaluated(m.Subject(), mark)
	if subject.doubted {
		return true
	}
	evaluated := a.evaluationsInTurn(mark)
	for _, arm := range m.Arms().All() {
		for _, cond := range arm.Conds().All() {
			if ev, ok := evaluated(cond); ok && comparesDoubted(subject, ev.valued) {
				return true
			}
		}
	}
	return false
}

func (a *Analyzer) handles(thrown types.Type) bool {
	return a.declares(a.flow.covers[a.flow.coverFrom:], thrown) || a.declaresThrown(thrown)
}

func (a *Analyzer) declaresThrown(thrown types.Type) bool {
	if a.fn.throws == (codex.Code{}) || destructor(a.fn.throws.Member) {
		return false
	}
	for t := range a.fn.throws.Throws() {
		if a.check.Contains(a.expand(a.arena.Import(t)), thrown) {
			return true
		}
	}
	return false
}

func (a *Analyzer) matchThrows(m ast.Match, mark int) {
	unhandled := a.arena.Named(token.TextUnhandledMatch, types.Exact)
	switch remaining, ok := a.unmatched(m, mark); {
	case !ok:
		a.throwsType(unhandled, thrownDirectly, m.Span())
	case remaining.Kind() != types.KindNever:
		a.noteThrow(unhandled, thrownDirectly, m.Span())
	}
}

func (a *Analyzer) unmatched(m ast.Match, mark int) (types.Type, bool) {
	for _, arm := range m.Arms().All() {
		if arm.Conds().Len() == 0 {
			return a.arena.Never(), true
		}
	}
	remaining, ok := a.evaluatedType(m.Subject(), mark)
	if !ok || !settled(remaining) {
		return types.Type{}, false
	}
	remaining = a.namingFinals(remaining)
	from := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:from] }()
	evaluated := a.evaluationsInTurn(mark)
	for _, arm := range m.Arms().All() {
		for _, cond := range arm.Conds().All() {
			ev, ok := evaluated(cond)
			if !ok || !settled(ev.typ) {
				return types.Type{}, false
			}
			if constantValue(ev.typ) {
				a.typeBuf = append(a.typeBuf, ev.typ)
			}
		}
	}
	if len(a.typeBuf) == from {
		return remaining, true
	}
	return a.check.Subtract(a.arena, remaining, a.arena.UnionExactly(a.typeBuf[from:]...), &a.cases), true
}

// namingFinals spells out the class strings that can only be the names of final
// classes, so that arms can use them up.
func (a *Analyzer) namingFinals(t types.Type) types.Type {
	if t.IsNil() {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindClassString || atom.Of().IsNil() || !a.allOf(atom.Of(), a.isFinal) {
			return atom, true
		}
		return a.arena.Map(atom.Of(), func(class types.Type) (types.Type, bool) {
			k, _ := a.classNamed(class.Class())
			return a.arena.ClassStringLit(k.Name()), true
		}), true
	})
}

func (a *Analyzer) isFinal(t types.Type) bool {
	if t.Kind() != types.KindNamed {
		return false
	}
	k, ok := a.classNamed(t.Class())
	return ok && final(k.Decl())
}
