package outcomes

import (
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var (
	overflowingOperators = map[token.Kind]bool{
		token.Plus: true, token.Minus: true, token.Asterisk: true, token.Slash: true, token.Pow: true, token.Increment: true, token.Decrement: true,
		token.PlusEqual: true, token.MinusEqual: true, token.MulEqual: true, token.DivEqual: true, token.PowEqual: true,
	}
	keepingOperators = map[token.Kind]bool{
		token.BooleanAnd: true, token.And: true, token.BooleanOr: true, token.Or: true, token.Xor: true, token.Bang: true, token.BoolCast: true, token.Equals: true, token.Coalesce: true, token.CoalesceEqual: true,
	}
	shiftingOperators = map[token.Kind]bool{
		token.Plus: true, token.Minus: true, token.Increment: true, token.Decrement: true, token.PlusEqual: true, token.MinusEqual: true,
	}
	textOperators        = map[token.Kind]bool{token.StringCast: true, token.Dot: true, token.ConcatEqual: true}
	steps                = map[token.Kind]bool{token.Increment: true, token.Decrement: true}
	overflowingFunctions = map[string]bool{"abs": true, "array_product": true, "array_sum": true}
	keyFunctions         = map[string]bool{"array_key_first": true, "array_key_last": true, "array_rand": true, "array_search": true, "key": true}
)

func (d doubt) operated(op token.Kind) doubt {
	if d&converted == 0 || keepingOperators[op] || shiftingOperators[op] {
		return d
	}
	if textOperators[op] {
		return d &^ converted
	}
	return everyDoubt
}

func (f *file) computed(e ast.Expr, op token.Kind, operands doubt) doubt {
	found := operands.operated(op)
	if overflowingOperators[op] && mayOverflow(f.result.TypeOf(e.ID())) {
		found |= converted
	}
	return found
}

func mayOverflow(t types.Type) bool {
	return slices.ContainsFunc(atoms(t), func(atom types.Type) bool {
		bounds := atom.Range()
		return atom.Kind() == types.KindInt && (!bounds.HasMin || !bounds.HasMax || bounds.Min == math.MinInt64 || bounds.Max == math.MaxInt64)
	})
}

func (f *file) step(operand ast.Expr, op token.Kind, s *scope) {
	if _, plain := dims(operand); plain && steps[op] {
		f.write(operand, s, func() taint { return taint{self: converted} })
	}
}

func mayBeNumericKey(key types.Type) bool {
	return key.IsNil() || slices.ContainsFunc(atoms(key), func(atom types.Type) bool { return atom.Kind() == types.KindString })
}

func (f *file) keyTaint(subject ast.Expr) taint {
	found := taint{self: f.taint(subject).whole()}
	if slices.ContainsFunc(atoms(f.result.TypeOf(subject.ID())), holdsNumericKey) {
		found.self |= converted
	}
	return found
}

func holdsNumericKey(subject types.Type) bool {
	switch subject.Kind() {
	case types.KindList:
		return false
	case types.KindShape:
		return subject.Unsealed() && mayBeNumericKey(subject.Key())
	case types.KindArray:
		return mayBeNumericKey(subject.Key())
	}
	return true
}

func (f *file) convertedResult(n ast.Node, returned types.Type) doubt {
	call, isCall := ast.As[ast.Call](n)
	if !isCall {
		return 0
	}
	name, named := f.functionName(call)
	name = strings.ToLower(name)
	if named && (overflowingFunctions[name] && mayOverflow(returned) || keyFunctions[name] && mayBeNumericKey(returned)) {
		return converted
	}
	return 0
}

func (f *file) assignedTaint(assign ast.Assign) taint {
	value := f.taint(assign.Value())
	value.self = f.computed(assign.Expr(), assign.Op(), value.self)
	return value
}
