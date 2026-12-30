package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

type replacedValue struct {
	assign ast.Span
	target ast.Expr
	name   string
	valued
}

func (a *Analyzer) replaces(as ast.Assign, s *scope) {
	if a.flow.optional == 0 {
		return
	}
	at := as.Span()
	for target := as.Target(); ; {
		if name, ok := a.stateKey(target); ok {
			if before, ok := a.valueBefore(target, name, s); ok {
				a.replacedAt(replacedValue{at, target, name, before})
			}
		}
		d, ok := ast.As[ast.ArrayDimFetch](target)
		if !ok {
			return
		}
		target = d.Array()
	}
}

func (a *Analyzer) valueBefore(target ast.Expr, name string, s *scope) (valued, bool) {
	if held, ok := s.get(name); ok {
		return held.valued, !held.maybe
	}
	if target.Kind() == ast.KindVariable {
		return valued{}, false
	}
	return a.quietly(target, s), true
}

func (a *Analyzer) replacedAt(r replacedValue) {
	i := slices.IndexFunc(a.flow.replaced, func(known replacedValue) bool { return known.assign == r.assign && known.name == r.name })
	if i < 0 {
		a.flow.replaced = append(a.flow.replaced, r)
		return
	}
	a.flow.replaced[i] = r
}

func (a *Analyzer) optionalOperand(operand ast.Expr, s *scope) types.Type {
	a.flow.optional++
	t := a.expr(operand, s)
	a.flow.optional--
	return t
}

// replacedBefore takes what an operand replaced as it was in the scope in which it is skipped.
func (a *Analyzer) replacedBefore(operand ast.Expr, skipped *scope) {
	for i := range a.flow.replaced {
		r := &a.flow.replaced[i]
		if !assignedIn(operand, r) {
			continue
		}
		if held, ok := a.valueBefore(r.target, r.name, skipped); ok {
			a.flow.replaced[i].valued = held
		}
	}
}

func assignedIn(operand ast.Expr, r *replacedValue) bool {
	at := operand.Span()
	return at.Start <= r.assign.Start && r.assign.End <= at.End
}

func (a *Analyzer) restoreReplaced(operand ast.Expr, s *scope) {
	for i := range a.flow.replaced {
		r := &a.flow.replaced[i]
		if at := s.find(r.name); at >= 0 && assignedIn(operand, r) {
			s.vars.edit(at).valued = r.valued
		}
	}
}
