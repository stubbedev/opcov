package analyzer

import (
	"fmt"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

const (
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
}

func (a *Analyzer) switchStmt(sw ast.Switch, s *scope) {
	subject := a.evaluate(sw.Subject(), s)
	matched := switched{subject: sw.Subject(), remaining: subject.each(a.namingFinals), seen: len(a.typeBuf), last: lastCase(sw.Cases()), conditions: subject.typ.Kind() == types.KindTrue}
	defer func() { a.typeBuf = a.typeBuf[:matched.seen] }()
	a.exits = append(a.exits, exit{})
	rest := a.clone(s)
	rest.exited = false
	after := a.fresh()
	after.exited = true
	for _, c := range sw.Cases().All() {
		branch := a.caseBranch(&matched, c, subject.typ, rest)
		a.absorb(branch, after)
		a.block(c.Stmts(), branch)
		a.replace(after, branch)
	}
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
	if c.Cond().IsNil() {
		m.exhausted, m.natively.exhausted = true, true
		return a.clone(rest)
	}
	value := a.evaluate(c.Cond(), rest)
	a.caseMatches(subject, value.typ, c.Span())
	truth := a.caseTruth(m, c.Cond(), value)
	a.checkCase(m, c, value, truth)
	branch := a.clone(rest)
	switch {
	case m.conditions:
		a.narrow(c.Cond(), branch, true)
		a.narrow(c.Cond(), rest, false)
	case !caseLiteral(value.typ):
	case a.narrowable(assigned(m.subject)):
		a.narrowCase(m, value.typ, branch, rest)
	case !a.dynamic(m.subject) && !a.dynamic(c.Cond()):
		m.pass(a, value.typ)
	}
	if !m.conditions {
		a.narrowProbed(m.subject, c.Cond(), value.typ, branch, rest)
		a.sizeMatched(m.subject, value.typ, branch)
		a.definesCompared(m.subject, c.Cond(), branch)
		a.definesCompared(m.subject, c.Cond(), rest)
	}
	m.settled = m.settled || truth.truth == types.AlwaysTruthy
	m.exhausted = m.exhausted || m.settled || m.remaining.typ.Kind() == types.KindNever
	m.natively.cover(truth.natively, m.remaining.native)
	return branch
}

func (a *Analyzer) caseTruth(m *switched, cond ast.Expr, value valued) decision {
	if m.settled || a.dynamic(m.subject) || a.dynamic(cond) {
		return undecidable
	}
	d := certainly(a.related(m.remaining, value, false, a.looseRelation))
	if d.truth != types.MaybeTruthy && (!m.remaining.certain() || !value.certain()) {
		d.natively = a.related(m.remaining, value, true, a.looseRelation)
	}
	return d
}

func (a *Analyzer) narrowCase(m *switched, value types.Type, branch, rest *scope) {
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
	a.refine(subject, s, refinement{to: a.withOverflow(to), native: native, exact: true})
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

func (a *Analyzer) checkCase(m *switched, c ast.Case, value valued, d decision) {
	if m.settled || !a.reports(switchCaseCodes) || a.inTrait() || a.repeatsCase(m, c, value.typ) || d.truth == types.MaybeTruthy {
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

func (a *Analyzer) repeatsCase(m *switched, c ast.Case, value types.Type) bool {
	if !caseLiteral(value) || a.dynamic(c.Cond()) {
		return false
	}
	for _, seen := range a.typeBuf[m.seen:] {
		if types.Equal(seen, value) || a.looselyEqual(seen, value) == types.AlwaysTruthy {
			a.breach(DuplicateSwitchCase, c.Span(), msgDuplicateCase, value.Describe(), seen.Describe())
			return true
		}
	}
	a.typeBuf = append(a.typeBuf, value)
	return false
}

func caseLiteral(t types.Type) bool { return constantValue(t) || t.Kind() == types.KindFloatLit }
