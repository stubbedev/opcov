package analyzer

import (
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// throwsPartly tells whether an operation may throw for the kinds of values it is given,
// which leaves a result for the others alone.
func (a *Analyzer) throwsPartly(op token.Kind, l, r types.Type) bool {
	if a.infersAsPsalm() || !numericOperators[op] {
		return false
	}
	if op == token.Plus && a.eitherArrays(l, r) && !a.hasNoResult(op, l, r) {
		return true
	}
	if !a.infersUndeclared() {
		return false
	}
	if isUnknown(l) != isUnknown(r) {
		return !a.computesAlways(l) || !a.computesAlways(r)
	}
	return a.hasNoResult(op, l, r) || textOperators[op] && a.anyOf(l, isString) != a.anyOf(r, isString)
}

// eitherArrays tells whether a sum may be of two arrays or of two numbers.
func (a *Analyzer) eitherArrays(l, r types.Type) bool {
	return a.partlyArray(l) && (isUnknown(r) || a.partlyArray(r)) || isUnknown(l) && a.partlyArray(r)
}

func (a *Analyzer) computesAlways(t types.Type) bool {
	return isUnknown(t) || a.allOf(t, a.arithmeticOperand)
}

func (a *Analyzer) partialOperation(op token.Kind, l, r types.Type) types.Type {
	ar := a.arena
	left, right := a.operandNumbers(l), a.divisor(op, a.operandNumbers(r))
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	if op == token.Plus && a.mayBe(l, isArray) && a.mayBe(r, isArray) {
		a.typeBuf = append(a.typeBuf, a.arrayPlus(a.arraysOf(l), a.arraysOf(r)))
	}
	if left.Kind() != types.KindNever && right.Kind() != types.KindNever {
		a.typeBuf = append(a.typeBuf, a.computed(op, left, right))
	}
	if textOperators[op] && a.mayBe(l, isString) && a.mayBe(r, isString) {
		a.typeBuf = append(a.typeBuf, ar.String(0))
	}
	if len(a.typeBuf) == mark {
		return types.Type{}
	}
	if a.eitherArrays(l, r) {
		return a.resultOfBoth(l, r, a.typeBuf[mark:]...)
	}
	return ar.Benevolent(a.typeBuf[mark:]...)
}

var textOperators = [token.NumKinds]bool{token.Ampersand: true, token.BitwiseOr: true, token.BitwiseXor: true}

func (a *Analyzer) mayBe(t types.Type, test func(types.Type) bool) bool {
	return isUnknown(t) || a.anyOf(t, test)
}

func (a *Analyzer) arraysOf(t types.Type) types.Type {
	if isUnknown(t) {
		return a.arena.MixedArray(types.MaybeEmpty)
	}
	return a.filter(t, isArray)
}

// operandNumbers gives the numbers that PHP computes with for the values that it takes as
// operands, and never when it takes none.
func (a *Analyzer) operandNumbers(t types.Type) types.Type {
	if isUnknown(t) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindString, types.KindScalar, types.KindArrayKey:
			return a.arena.Union(a.arena.Int(), a.arena.Float()), true
		case types.KindStringLit:
			if number, ok := a.numericLiteral(lexer.LeadingNumber(atom.Literal())); ok {
				return number, true
			}
			return a.arena.Never(), true
		}
		if a.arithmeticOperand(atom) {
			return atom, true
		}
		return a.arena.Never(), true
	})
}

func (a *Analyzer) divisor(op token.Kind, t types.Type) types.Type {
	if !divides(op) || isUnknown(t) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch {
		case atom.Kind() == types.KindBool:
			return a.arena.True(), true
		case a.zeroDivisor(atom):
			return a.arena.Never(), true
		}
		return types.Type{}, false
	})
}
