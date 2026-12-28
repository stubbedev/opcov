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
}

type coverage struct {
	settled   bool
	exhausted bool
}

func (c *coverage) cover(truth types.Truth, remaining types.Type) {
	c.settled = c.settled || truth == types.AlwaysTruthy
	c.exhausted = c.exhausted || c.settled || remaining.Kind() == types.KindNever
}

type armReach struct {
	documented bool
	natively   bool
}

func (a *Analyzer) match(m ast.Match, s *scope) types.Type {
	subject := a.evaluate(m.Subject(), s)
	matched := matching{subject: m.Subject(), whole: subject.typ, remaining: subject.each(a.namingFinals), conditions: subject.typ.Kind() == types.KindTrue}
	rest, after := a.clone(s), a.clone(s)
	after.exited = true
	last, silent := a.flow.last, a.silent
	mark, nativeMark := len(a.typeBuf), len(a.nativeBuf)
	var overflows overflow
	for i, arm := range m.Arms().All() {
		branch, taken := a.armTaken(&matched, arm.Conds(), rest, i == m.Arms().Len()-1)
		if matched.settled {
			a.silence(conditionCodes)
		}
		a.flow.unused = append(a.flow.unused, arm.Body().ID())
		body := a.evaluate(arm.Body(), branch)
		a.flow.unused = a.flow.unused[:len(a.flow.unused)-1]
		if taken.documented {
			a.typeBuf = append(a.typeBuf, body.typ)
			overflows |= body.overflows & overflowsTyped
		}
		if taken.natively {
			a.nativeBuf = append(a.nativeBuf, body.native)
			overflows |= body.overflows & overflowsNatively
		}
		branch.exited = branch.exited || body.typ.Kind() == types.KindNever && ends(arm.Body())
		a.absorb(after, branch)
		a.release(branch)
	}
	switch {
	case !matched.exhausted:
		a.absorb(after, s)
	case !matched.natively.exhausted && !after.exited:
		after.joinNatives(s, a.join)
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
	a.sourced = heldSource(normalized(t, native).overflowing(overflows))
	return t
}

func (a *Analyzer) armsType(arms []types.Type) types.Type {
	if slices.ContainsFunc(arms, types.Type.IsNil) {
		return types.Type{}
	}
	return a.arena.Union(arms...)
}

func (a *Analyzer) armTaken(m *matching, conds ast.Nodes[ast.Expr], rest *scope, last bool) (*scope, armReach) {
	if conds.Len() == 0 {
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
		v := a.evaluate(cond, rest)
		a.maskAmbiguity(m.subject, m.whole, v.typ, true, cond.Span(), rest)
		d := a.armTruth(m, cond, v)
		next := a.clone(rest)
		if m.conditions {
			a.narrow(cond, next, true)
			a.narrow(cond, rest, false)
		} else {
			a.narrowIdentity(m.subject, cond, next, true)
			a.sizeMatched(m.subject, v.typ, next)
			a.narrowIdentity(m.subject, cond, rest, false)
		}
		if constantValue(v.typ) && (settled(m.remaining.typ) || m.remaining.typ.Kind() == types.KindMixed) {
			m.remaining = m.remaining.each(func(t types.Type) types.Type {
				if t.IsNil() {
					return t
				}
				return a.check.Subtract(a.arena, t, v.typ, &a.cases)
			})
		}
		taken.documented = taken.documented || d.truth != types.AlwaysFalsy && !m.settled
		taken.natively = taken.natively || d.natively != types.AlwaysFalsy && !m.natively.settled
		m.settled = m.settled || d.truth == types.AlwaysTruthy
		m.exhausted = m.exhausted || m.settled || m.remaining.typ.Kind() == types.KindNever
		m.natively.cover(d.natively, m.remaining.native)
		if branch == nil {
			branch = next
			continue
		}
		a.absorb(branch, next)
		a.release(next)
	}
	return branch, taken
}

func (a *Analyzer) armTruth(m *matching, cond ast.Expr, v valued) decision {
	switch {
	case m.settled:
		return certainly(types.MaybeTruthy)
	case m.conditions:
		d := a.truthAfter(cond)
		if !a.checked(cond) {
			a.condition(cond, d)
		}
		return d
	case a.dynamic(m.subject) || a.dynamic(cond):
		return certainly(types.MaybeTruthy)
	}
	d := certainly(a.related(m.remaining, v, false, a.identical))
	if d.truth != types.MaybeTruthy && (!m.remaining.certain() || !v.certain()) {
		d.natively = a.related(m.remaining, v, true, a.identical)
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

func (a *Analyzer) handles(thrown types.Type) bool {
	if a.declares(a.flow.covers[a.flow.coverFrom:], thrown) {
		return true
	}
	if a.fn.throws == (codex.Member{}) {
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
	for _, arm := range m.Arms().All() {
		for _, cond := range arm.Conds().All() {
			t, ok := a.evaluatedType(cond, mark)
			if !ok || !settled(t) {
				return types.Type{}, false
			}
			if constantValue(t) {
				remaining = a.check.Subtract(a.arena, remaining, t, &a.cases)
			}
		}
	}
	return remaining, true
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
		return a.arena.Map(atom.Of(), func(class types.Type) (types.Type, bool) { return a.arena.ClassStringLit(class.Class()), true }), true
	})
}

func (a *Analyzer) isFinal(t types.Type) bool {
	if t.Kind() != types.KindNamed {
		return false
	}
	k, ok := a.classNamed(t.Class())
	return ok && final(k.Decl())
}
