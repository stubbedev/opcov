package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

const msgLoopVariableReassigned = "$%s counts the enclosing for loop and is set to %s inside it"

func (a *Analyzer) counterReassigned(target ast.Expr, value types.Type) {
	if a.quiet > 0 || !a.enabled.has(LoopVariableReassigned) || len(a.exits) == 0 {
		return
	}
	v, ok := ast.As[ast.Variable](target)
	if !ok || !a.anyOf(value, func(atom types.Type) bool { return atom.Kind() == types.KindIntLit }) {
		return
	}
	name := ast.VariableName(a.src.Text, v)
	for _, e := range a.exits[a.fn.exits:] {
		for _, init := range e.counters.All() {
			if as, ok := ast.As[ast.Assign](init); ok && as.Target().Kind() == ast.KindVariable && ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](as.Target())) == name {
				a.breach(LoopVariableReassigned, target.Span(), msgLoopVariableReassigned, name, value)
				return
			}
		}
	}
}
