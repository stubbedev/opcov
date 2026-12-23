package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// ordering is a comparison with < or <=, which > and >= become by swapping
// their operands.
type ordering struct {
	op          token.Kind
	left, right ast.Expr
}

func orderingOf(op token.Kind, left, right ast.Expr) ordering {
	if op == token.GreaterThan || op == token.IsGreaterOrEqual {
		return ordering{flipped[op], right, left}
	}
	return ordering{op, left, right}
}

func (o ordering) swapped() ordering { return ordering{o.op, o.right, o.left} }

func (o ordering) otherwise() ordering {
	if o.op == token.LessThan {
		return ordering{token.IsSmallerOrEqual, o.left, o.right}
	}
	return ordering{token.LessThan, o.left, o.right}
}

func (a *Analyzer) appendOrdering(o ordering) {
	a.keyBuf = a.appendBinary(a.keyBuf[:0], o.op, o.left, o.right)
}

func (a *Analyzer) orderingHeld(o ordering, s *scope) (held, known bool) {
	a.appendOrdering(o)
	if !s.holdsPath(a.keyBuf) {
		return false, false
	}
	t, _ := s.get(string(a.keyBuf))
	return t.typ.Kind() == types.KindTrue, t.typ.Kind() != types.KindBool
}

func (a *Analyzer) rememberOrdering(b ast.Binary, s *scope, truthy bool) {
	if !settledOperand(b.Left()) || !settledOperand(b.Right()) {
		return
	}
	a.appendOrdering(orderingOf(b.Op(), b.Left(), b.Right()))
	s.narrowPath(a.arena.TextOf(a.keyBuf), documented(a.arena.BoolLit(truthy)))
}

func settledOperand(e ast.Expr) bool {
	return e.Kind() == ast.KindVariable || pathable(e) && !throughCall(e)
}

// heldOrdering gives what an earlier test showed of a comparison. A test of
// integers also decides the comparisons that follow from the order they have;
// NAN has none.
func (a *Analyzer) heldOrdering(op token.Kind, left, right ast.Expr, l, r types.Type, s *scope) (types.Type, bool) {
	o := orderingOf(op, left, right)
	if held, known := a.orderingHeld(o, s); known {
		return a.arena.BoolLit(held), true
	}
	if !a.allOf(l, isInt) || !a.allOf(r, isInt) {
		return types.Type{}, false
	}
	if held, known := a.orderingHeld(o.swapped().otherwise(), s); known {
		return a.arena.BoolLit(!held), true
	}
	weaker := o.op == token.IsSmallerOrEqual
	if held, known := a.orderingHeld(o.otherwise(), s); known && held == weaker {
		return a.arena.BoolLit(weaker), true
	}
	if held, known := a.orderingHeld(o.swapped(), s); known && held != weaker {
		return a.arena.BoolLit(weaker), true
	}
	return types.Type{}, false
}
