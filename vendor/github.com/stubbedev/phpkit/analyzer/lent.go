package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type lentValue struct {
	lambda ast.NodeID
	left   types.Type
}

func (a *Analyzer) lentFirst(params ast.Nodes[ast.Param], body ast.Node) string {
	if params.Len() == 0 {
		return token.TextNone
	}
	first := params.At(0)
	name := ast.VariableName(a.src.Text, first.Var())
	if !first.ByRef() || first.Variadic() || generates(body) == generatorYes || a.rebinds(body, name) {
		return token.TextNone
	}
	return name
}

func (a *Analyzer) noteLeft(lambda ast.Expr, lent string, exit *scope) {
	if lent == token.TextNone {
		return
	}
	left := lentValue{lambda: lambda.ID()}
	if v, ok := exit.get(lent); ok && !v.maybe && !exit.exited {
		left.left = v.typ
	}
	if i := a.lentBy(lambda); i >= 0 {
		a.lent[i] = left
		return
	}
	a.lent = append(a.lent, left)
}

func (a *Analyzer) lentBy(lambda ast.Expr) int {
	return slices.IndexFunc(a.lent, func(l lentValue) bool { return !lambda.IsNil() && l.lambda == lambda.ID() })
}

func (a *Analyzer) leftBy(callback argument, s *scope) (types.Type, bool) {
	if i := a.lentBy(a.held(callback.value, s)); i >= 0 {
		return a.lent[i].left, !a.lent[i].left.IsNil()
	}
	if callback.typ.IsNil() {
		return types.Type{}, false
	}
	left := a.arena.Never()
	for atom := range callback.typ.Atoms() {
		callee, ok := a.knownCallee(atom)
		if !ok {
			return types.Type{}, false
		}
		params := a.calleeParams(callee)
		if len(params) == 0 || params[0].flags&symbols.ByRef == 0 || params[0].written.IsNil() || !a.known(params[0].written) {
			return types.Type{}, false
		}
		left = a.arena.Union(left, params[0].written)
	}
	return left, true
}

func (a *Analyzer) rebinds(body ast.Node, name string) bool {
	found := false
	bound := func(e ast.Expr) {
		v, ok := ast.As[ast.Variable](e)
		found = found || ok && ast.VariableName(a.src.Text, v) == name
	}
	ast.Walk(body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindAssign:
			if as := ast.Narrow[ast.Assign](n); as.ByRef() {
				bound(as.Target())
			}
		case ast.KindForeach:
			if loop := ast.Narrow[ast.Foreach](n); loop.ByRef() {
				bound(loop.Value())
			}
		case ast.KindArrayItem:
			if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
				bound(item.Value())
			}
		case ast.KindGlobal:
			for _, v := range ast.Narrow[ast.Global](n).Vars().All() {
				bound(v)
			}
		case ast.KindStatic:
			for _, v := range ast.Narrow[ast.Static](n).Vars().All() {
				bound(v.Var().Expr())
			}
		case ast.KindUnset:
			for _, v := range ast.Narrow[ast.Unset](n).Vars().All() {
				bound(v)
			}
		case ast.KindVariableVariable, ast.KindInclude, ast.KindEval:
			found = true
		case ast.KindClosure, ast.KindFunctionDecl:
			return false
		}
		return !found && !isDeclaration(n)
	})
	return found
}
