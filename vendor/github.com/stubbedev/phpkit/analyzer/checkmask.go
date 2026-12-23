package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const msgIntMaskComparison = "the bits %d are compared by value, which only matches one exact set of bits"

var equalityOperators = [token.NumKinds]bool{token.IsIdentical: true, token.IsNotIdentical: true, token.IsEqual: true, token.IsNotEqual: true}

func (a *Analyzer) comparedMask(op token.Kind, left, right ast.Expr, l, r types.Type, at ast.Span, s *scope) {
	if equalityOperators[op] || comparisonOperators[op] {
		a.maskAmbiguity(left, l, r, equalityOperators[op], at, s)
		a.maskAmbiguity(right, r, l, equalityOperators[op], at, s)
	}
}

func (a *Analyzer) maskAmbiguity(mask ast.Expr, held, other types.Type, allBits bool, at ast.Span, s *scope) {
	if a.quiet > 0 || !a.enabled.has(IntMaskComparison) {
		return
	}
	bits, ok := a.maskBits(mask, held, s)
	if ok && a.anyOf(other, func(atom types.Type) bool {
		return atom.Kind() == types.KindInt ||
			atom.Kind() == types.KindIntLit && atom.IntValue() != 0 && (!allBits || atom.IntValue() != bits)
	}) {
		a.breach(IntMaskComparison, at, msgIntMaskComparison, bits)
	}
}

func (a *Analyzer) maskBits(e ast.Expr, held types.Type, s *scope) (int64, bool) {
	v, ok := ast.As[ast.Variable](e)
	if !ok || a.fn.member == (codex.Member{}) {
		return 0, false
	}
	name := ast.VariableName(a.src.Text, v)
	if !s.holdsBinding(name, boundByParameter) {
		return 0, false
	}
	for p := range a.fn.member.Params() {
		if p.Name() != name || !mentionsAtom(p.DocType(), isIntMask) {
			continue
		}
		if declared := a.expand(p.DocType()); !types.Equal(a.without(declared, types.KindNull), a.without(held, types.KindNull)) {
			return 0, false
		}
		return allBits(held)
	}
	return 0, false
}

func isIntMask(t types.Type) bool {
	return t.Kind() == types.KindOperator && (t.Operator() == types.IntMask || t.Operator() == types.IntMaskOf)
}

func allBits(mask types.Type) (int64, bool) {
	bits := int64(0)
	for atom := range mask.Atoms() {
		switch atom.Kind() {
		case types.KindIntLit:
			bits |= atom.IntValue()
		case types.KindInt:
			if !atom.Range().HasMax {
				return 0, false
			}
			bits |= atom.Range().Max
		case types.KindNull:
		default:
			return 0, false
		}
	}
	return bits, true
}
