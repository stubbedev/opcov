package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

type lentValue struct {
	lambda ast.NodeID
	left   valued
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
	a.lent = lentValue{lambda: lambda.ID()}
	if lent == token.TextNone || exit.exited {
		return
	}
	if v, ok := exit.get(lent); ok && !v.maybe {
		a.lent.left = v.valued
	}
}

func (a *Analyzer) leftBy(lambda ast.Expr) (left valued, known bool) {
	if lambda.IsNil() || a.lent.lambda != lambda.ID() || a.lent.left.typ.IsNil() {
		return valued{}, false
	}
	return a.lent.left, true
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
