package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgConditionalAlways  = "the condition %s in a type of %s is always true"
	msgConditionalNever   = "the condition %s in a type of %s is always false"
	msgConditionalSubject = "a conditional type of %s tests %s, which is not a template"
)

var conditionalCodes = codes(RedundantConditionalType, ImpossibleConditionalType, ForeignConditionalSubject, UnknownParamTag)

func (a *Analyzer) conditionalTypes(m codex.Member, owner subject, at ast.Span) {
	if !a.reports(conditionalCodes) {
		return
	}
	visit := func(t types.Type) bool {
		if t.Kind() == types.KindConditional {
			a.conditionalType(t, m, owner, at)
		}
		return true
	}
	for p := range m.Params() {
		p.DocType().Walk(visit)
		p.Out().Walk(visit)
		p.ClosureThis().Walk(visit)
	}
	m.DocType().Walk(visit)
}

func (a *Analyzer) conditionalType(t types.Type, m codex.Member, owner subject, at ast.Span) {
	tested := t.Subject()
	if tested.Kind() == types.KindParamRef {
		p, ok := parameterNamed(m, tested.Name())
		if !ok {
			a.breach(UnknownParamTag, at, msgUnknownParamTag, phpdoc.TagParam, tested.Name())
			return
		}
		tested = p.Type()
	} else {
		if tested.Late() != types.Exact {
			return
		}
		if !types.HasTemplate(tested) {
			a.breach(ForeignConditionalSubject, at, msgConditionalSubject, owner, tested)
			return
		}
	}
	truth := a.relation(a.templateBounds(a.orMixed(tested)), a.expand(t.Target()))
	if t.Negated() {
		truth = negate(truth)
	}
	switch truth {
	case types.AlwaysTruthy:
		a.breach(RedundantConditionalType, at, msgConditionalAlways, t, owner)
	case types.AlwaysFalsy:
		a.breach(ImpossibleConditionalType, at, msgConditionalNever, t, owner)
	}
}
