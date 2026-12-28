package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const nextOffset = 1

type offsetTarget struct {
	ast.ArrayDimFetch
	tracked bool
}

func (a *Analyzer) offsetTarget(d ast.ArrayDimFetch, key types.Type, s *scope) offsetTarget {
	_, tracked := a.pathType(d.Expr(), s)
	return offsetTarget{d, tracked || !d.Dim().IsNil() && (a.staysWithin(d, key, s) || a.iteratesTracked(d, key, s))}
}

func (a *Analyzer) staysWithin(d ast.ArrayDimFetch, key types.Type, s *scope) bool {
	if sum, ok := ast.As[ast.Binary](d.Dim()); ok {
		switch sum.Op() {
		case token.Plus:
			return a.followsTracked(d, sum.Left(), sum.Right(), s) || a.followsTracked(d, sum.Right(), sum.Left(), s)
		case token.Minus:
			return a.countOf(sum.Left(), d.Array()) && sum.Right().Kind() == ast.KindLiteral && a.allOf(key, nonNegative)
		}
		return false
	}
	name, args, ok := a.calledFunction(d.Dim())
	if !ok {
		return false
	}
	switch name {
	case functionArrayKeyFirst, functionArrayKeyLast:
		return a.passesArray(args, d)
	case functionArraySearch:
		return args.Args().Len() > 1 && a.samePath(args.Args().At(1).Value(), d.Array())
	}
	return false
}

// holdsEdge tells whether the offset is the first or last key of the array it is
// in, which holds something there unless it is empty.
func (a *Analyzer) holdsEdge(d ast.ArrayDimFetch, array types.Type) bool {
	name, args, ok := a.calledFunction(d.Dim())
	return ok && (name == functionArrayKeyFirst || name == functionArrayKeyLast) && a.passesArray(args, d) &&
		a.allOf(array, isArray) && types.Truthiness(array) == types.AlwaysTruthy
}

func (a *Analyzer) passesArray(args ast.ArgList, d ast.ArrayDimFetch) bool {
	return args.Args().Len() > 0 && a.samePath(args.Args().At(0).Value(), d.Array())
}

func nonNegative(atom types.Type) bool {
	bounds, ok := intBounds(atom)
	return ok && bounds.HasMin && bounds.Min >= 0
}

func (a *Analyzer) iteratesTracked(d ast.ArrayDimFetch, key types.Type, s *scope) bool {
	v, ok := ast.As[ast.Variable](d.Dim())
	if !ok || !a.allOf(key, nonNegative) || !s.holdsBinding(ast.VariableName(a.src.Text, v), boundByForeach) {
		return false
	}
	outermost := d
	for {
		inner, nested := ast.As[ast.ArrayDimFetch](outermost.Array())
		if !nested {
			_, tracked := a.pathType(outermost.Expr(), s)
			return tracked
		}
		outermost = inner
	}
}

func (a *Analyzer) followsTracked(d ast.ArrayDimFetch, index, step ast.Expr, s *scope) bool {
	v, ok := ast.As[ast.Variable](index)
	by, literal := ast.As[ast.Literal](step)
	if !ok || !literal || !a.narrowable(d.Array()) {
		return false
	}
	if t := codex.LiteralType(a.arena, by, a.src.Text); t.Kind() != types.KindIntLit || t.IntValue() != nextOffset {
		return false
	}
	_, tracked := s.get(a.variableDim(a.pathKey(d.Array()), v))
	return tracked
}

func (a *Analyzer) countOf(e, array ast.Expr) bool {
	counted, ok := a.counted(e)
	return ok && a.samePath(counted, array)
}

func (a *Analyzer) samePath(e, other ast.Expr) bool {
	return a.narrowable(e) && a.narrowable(other) && a.pathKey(e) == a.pathKey(other)
}
