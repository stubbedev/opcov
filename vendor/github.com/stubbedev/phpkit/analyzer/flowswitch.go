package analyzer

import (
	"fmt"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	noNumber          = string(rune(token.CharDigitZero) - 1)
	msgDuplicateCase  = "the case %s repeats the case %s"
	msgRedundantCase  = "a case of type %s always matches the subject, which is %s here"
	msgImpossibleCase = "a case of type %s never matches the subject, which is %s here"
)

var switchCaseCodes = codes(DuplicateSwitchCase, RedundantSwitchCase, ImpossibleSwitchCase)

type switched struct {
	subject    ast.Expr
	remaining  valued
	seen       int
	last       ast.NodeID
	conditions bool
	settled    bool
	exhausted  bool
	natively   coverage
	postponed  postponed
	reach      Reach
}

func (a *Analyzer) switchStmt(sw ast.Switch, s *scope) {
	subject := a.evaluate(sw.Subject(), s)
	matched := switched{subject: sw.Subject(), remaining: subject.each(a.namingFinals), seen: len(a.typeBuf), last: lastCase(sw.Cases()), conditions: subject.typ.Kind() == types.KindTrue}
	matched.postponed = postponed{possible: !matched.conditions && (a.narrowable(assigned(sw.Subject())) || !a.dynamic(sw.Subject())), from: len(a.postponed)}
	defer func() { a.typeBuf = a.typeBuf[:matched.seen] }()
	a.exits = append(a.exits, exit{})
	rest := a.clone(s)
	rest.exited = false
	after := a.fresh()
	after.exited = true
	fallen := Unreached
	for _, c := range sw.Cases().All() {
		a.endedBySemicolon(c)
		branch := a.caseBranch(&matched, c, subject.typ, rest)
		a.absorb(branch, after)
		reached := max(fallen, matched.reach)
		outer := a.reachesWithin(reached)
		a.block(c.Stmts(), branch)
		a.leavesReach(outer)
		fallen = min(reached, branch.reach())
		a.replace(after, branch)
	}
	a.takePostponedCases(&matched, rest)
	switch {
	case !matched.exhausted:
		a.absorb(after, rest)
	case !matched.natively.exhausted && a.strict&StrictNativeBranches != 0:
		if v, ok := ast.As[ast.Variable](assigned(matched.subject)); ok && !matched.remaining.native.IsNil() {
			rest.set(ast.VariableName(a.src.Text, v), certain(matched.remaining.native))
		}
		a.leaveDocumented(rest, false)
		a.absorb(after, rest)
	}
	a.replace(s, after)
	a.leave(s)
	if matched.exhausted && !matched.natively.exhausted {
		s.joinNatives(rest, a.join)
	}
	a.release(rest)
}

func lastCase(cases ast.Nodes[ast.Case]) ast.NodeID {
	var last ast.NodeID
	for _, c := range cases.All() {
		if !c.Cond().IsNil() {
			last = c.ID()
		}
	}
	return last
}

func (a *Analyzer) caseBranch(m *switched, c ast.Case, subject types.Type, rest *scope) *scope {
	later := !c.Cond().IsNil() && m.postponed.possible && constantCase(c.Cond())
	if !later {
		a.takePostponedCases(m, rest)
	}
	m.reach = Reached
	if m.exhausted {
		m.reach = reachUnder(types.AlwaysFalsy, m.natively.exhausted)
	}
	if c.Cond().IsNil() {
		m.exhausted, m.natively.exhausted = true, true
		return a.clone(rest)
	}
	value := a.evaluate(c.Cond(), rest)
	if later = later && a.postponeCase(m, value); !later {
		a.takePostponedCases(m, rest)
	}
	if !comparesDoubted(m.remaining, value) {
		a.caseMatches(a.orOverflown(subject, m.remaining.overflows&readAsKey), value.typ, c.Span())
	}
	a.needsPlain(subject)
	a.needsPlain(value.typ)
	a.implicitlyRan(rest, m.subject.Node())
	truth := undecidable
	if later {
		a.typeBuf = append(a.typeBuf, value.typ)
	} else {
		truth = a.caseTruth(m, c.Cond(), value, rest)
		a.checkCase(m, c, subject, value, truth)
	}
	branch := a.clone(rest)
	switch {
	case m.conditions:
		a.narrow(c.Cond(), branch, true)
		a.narrow(c.Cond(), rest, false)
	case !caseLiteral(value.typ):
	case later:
		if a.narrowable(assigned(m.subject)) {
			a.refineCase(m.subject, m.remaining.each(func(types.Type) types.Type { return value.typ }), branch)
		}
	case a.narrowable(assigned(m.subject)):
		a.narrowCase(m, value.typ, branch, rest)
	case !a.dynamic(m.subject) && !a.dynamic(c.Cond()):
		m.pass(a, value.typ)
	}
	if !m.conditions {
		a.narrowReleasesTo(m.subject, c.Cond(), branch, false, true)
		a.narrowReleasesTo(m.subject, c.Cond(), rest, false, false)
		a.narrowProbed(m.subject, c.Cond(), value.typ, branch, rest)
		a.sizeMatched(m.subject, value.typ, branch)
		a.definesCompared(m.subject, c.Cond(), branch)
		a.definesCompared(m.subject, c.Cond(), rest)
	}
	m.reach = min(m.reach, reachUnder(truth.truth, truth.natively == truth.truth))
	m.settled = m.settled || truth.truth == types.AlwaysTruthy
	m.exhausted = m.exhausted || m.settled || usedUp(m.remaining)
	m.natively.cover(truth.natively, m.remaining)
	return branch
}

func (a *Analyzer) caseTruth(m *switched, cond ast.Expr, value valued, rest *scope) decision {
	if m.settled || a.dynamic(m.subject) || a.dynamic(cond) || comparesDoubted(m.remaining, value) {
		return undecidable
	}
	relation := func(held, with types.Type) types.Truth {
		truth := a.looseRelation(held, with)
		if truth == types.MaybeTruthy && a.excludesText(rest, assigned(m.subject), held, with) {
			return types.AlwaysFalsy
		}
		return truth
	}
	d := certainly(a.related(m.remaining, value, false, relation))
	if d.truth != types.MaybeTruthy && (!m.remaining.certain() || !value.certain()) {
		d.natively = a.related(m.remaining, value, true, relation)
	}
	return d
}

func (a *Analyzer) narrowCase(m *switched, value types.Type, branch, rest *scope) {
	if isUnknown(m.remaining.typ) && fixedScalar(value) {
		a.refine(assigned(m.subject), branch, refinement{equal: value})
		a.rememberUnknown(assigned(m.subject), rest)
		return
	}
	a.refineCase(m.subject, m.remaining.each(func(t types.Type) types.Type { return a.matchingCase(t, value) }), branch)
	m.pass(a, value)
	a.refineCase(m.subject, m.remaining, rest)
}

func (m *switched) pass(a *Analyzer, value types.Type) {
	m.remaining = m.remaining.each(func(t types.Type) types.Type { return a.pastCase(t, value) })
}

func (a *Analyzer) refineCase(subject ast.Expr, to valued, s *scope) {
	if to.typ.Kind() != types.KindNever && !settled(to.typ) {
		return
	}
	native := a.withNativeOverflow(to)
	if native.Kind() != types.KindNever && !settled(native) {
		native = a.arena.Mixed(types.MixedAny)
	}
	a.refine(subject, s, refinement{to: a.orMissed(a.withOverflow(to), to.missable), native: a.orMissed(native, to.missable), exact: true})
}

func (a *Analyzer) matchingCase(subject, value types.Type) types.Type {
	if !settled(subject) {
		return subject
	}
	return a.looselyEqualTo(subject, value)
}

func (a *Analyzer) pastCase(subject, value types.Type) types.Type {
	if !settled(subject) {
		return subject
	}
	rest := a.filter(subject, func(atom types.Type) bool { return a.looselyEqual(atom, value) != types.AlwaysTruthy })
	if rest.Kind() == types.KindNever || !constantValue(value) {
		return rest
	}
	return a.check.Subtract(a.arena, rest, value, &a.cases)
}

func (a *Analyzer) checkCase(m *switched, c ast.Case, whole types.Type, value valued, d decision) {
	if m.settled || !a.reports(switchCaseCodes) || a.inTrait() || a.repeatsCase(m, c, whole, value.typ) || d.truth == types.MaybeTruthy {
		return
	}
	subject := m.remaining.typ
	if isBoolean(subject) && (checkedApart(c.Cond()) || a.truthOf(value.typ) == types.MaybeTruthy) {
		return
	}
	code, format := ImpossibleSwitchCase, msgImpossibleCase
	if d.truth == types.AlwaysTruthy {
		if c.ID() == m.last {
			return
		}
		code, format = RedundantSwitchCase, msgRedundantCase
	}
	a.reportWith(Issue{Code: code, Span: c.Span(), documented: d.truth != d.natively}, []any{fmt.Sprintf(format, value.typ.Describe(), subject.Describe())})
}

func (a *Analyzer) repeatsCase(m *switched, c ast.Case, subject, value types.Type) bool {
	if !caseLiteral(value) || a.dynamic(c.Cond()) {
		return false
	}
	for _, seen := range a.typeBuf[m.seen:] {
		if types.Equal(seen, value) || a.looselyEqual(seen, value) == types.AlwaysTruthy && !a.toldApart(subject, seen, value) {
			a.breach(DuplicateSwitchCase, c.Span(), msgDuplicateCase, value.Describe(), seen.Describe())
			return true
		}
	}
	a.typeBuf = append(a.typeBuf, value)
	return false
}

func (a *Analyzer) toldApart(subject, seen, value types.Type) bool {
	ar := a.arena
	for _, held := range [...]types.Type{ar.Null(), ar.False(), ar.True(), ar.IntLit(0), ar.IntLit(1), ar.IntLit(2), ar.StringLit(token.TextNone), ar.StringLit(string(rune(token.CharDigitZero))), ar.StringLit(string(rune(token.CharDigitZero) + 1)), ar.StringLit(noNumber), ar.Shape(types.ShapeSpec{})} {
		if a.atomsLooselyEqual(held, value) == types.AlwaysTruthy && a.atomsLooselyEqual(held, seen) == types.AlwaysFalsy && a.check.Contains(subject, held) {
			return true
		}
	}
	return seen.Kind() != value.Kind() && a.anyOf(subject, isObject)
}

func caseLiteral(t types.Type) bool { return constantValue(t) || t.Kind() == types.KindFloatLit }
