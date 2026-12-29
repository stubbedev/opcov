package analyzer

import "github.com/stubbedev/phpkit/types"

// relateConditionalParams gives a parameter whose type is conditional on another one the
// types of both branches, and notes which of them holds for what the other one is.
func (a *Analyzer) relateConditionalParams(params []parameter, s *scope) {
	for _, p := range params {
		held, _ := s.get(p.name)
		if held.typ.Kind() != types.KindConditional || held.typ.Subject().Kind() != types.KindParamRef {
			continue
		}
		conditional := held.typ
		s.set(p.name, held.each(a.branches))
		s.bind(p.name, boundAs(p.flags))
		subject := conditional.Subject().Name()
		of, ok := s.get(subject)
		if !ok || subject == p.name {
			continue
		}
		within, apart := whereHeld(conditional)
		target := a.expand(conditional.Target())
		a.addFacts(s, []fact{
			{subject: subject, variable: p.name, typ: a.branches(within), guard: target, narrows: true},
			{subject: subject, variable: p.name, typ: a.branches(apart), guard: a.check.Subtract(a.arena, a.branches(of.typ), target, &a.cases), narrows: true},
		})
	}
}
