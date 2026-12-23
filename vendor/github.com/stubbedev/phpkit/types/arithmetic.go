package types

import (
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"
)

var binaryTokens = [numOperators]token.Kind{
	Concatenation: token.Dot,
	Sum:           token.Plus,
	Difference:    token.Minus,
	Product:       token.Asterisk,
	Quotient:      token.Slash,
	Remainder:     token.Percent,
	Power:         token.Pow,
	LeftShift:     token.ShiftLeft,
	RightShift:    token.ShiftRight,
	BitwiseAnd:    token.Ampersand,
	BitwiseOr:     token.BitwiseOr,
	BitwiseXor:    token.BitwiseXor,
}

func BinaryOperator(op token.Kind) (Operator, bool) {
	op = op.Canonical()
	for o, k := range binaryTokens {
		if k == op && Operator(o).Binary() {
			return Operator(o), true
		}
	}
	return 0, false
}

func (op Operator) Binary() bool { return binaryTokens[op] != token.Invalid }

func (a *Arena) Binary(op Operator, l, r Type) (Type, bool) {
	if op == Concatenation {
		return a.Concat(l, r), true
	}
	return a.fold(op, l, r)
}

func (a *Arena) fold(op Operator, l, r Type) (Type, bool) {
	if l.NumAtoms()*r.NumAtoms() > ScalarsLimit {
		return Type{}, false
	}
	mark := len(a.parts)
	defer a.drop(mark)
	for x := range l.NumAtoms() {
		left, ok := l.Atom(x).ScalarValue()
		if !ok {
			return Type{}, false
		}
		for y := range r.NumAtoms() {
			right, ok := r.Atom(y).ScalarValue()
			if !ok {
				return Type{}, false
			}
			v, ok := consteval.Binary(binaryTokens[op], left, right)
			if !ok {
				return Type{}, false
			}
			t, ok := a.scalarLiteral(v)
			if !ok {
				return Type{}, false
			}
			a.parts = append(a.parts, t)
		}
	}
	return a.Union(a.parts[mark:]...), true
}

func (a *Arena) MapConstants(t Type, apply func(consteval.Value) (consteval.Value, bool)) (mapped Type, constant bool) {
	if t.IsNil() || !allAtoms(t, constantScalar) {
		return Type{}, false
	}
	mark := len(a.parts)
	defer a.drop(mark)
	for i := range t.NumAtoms() {
		values := [2]consteval.Value{consteval.BoolValue(false), consteval.BoolValue(true)}
		held := values[:]
		if atom := t.Atom(i); atom.Kind() != KindBool {
			held = held[:1]
			held[0], _ = atom.constantValue()
		}
		for _, value := range held {
			v, ok := apply(value)
			if !ok {
				return Type{}, true
			}
			literal, ok := a.scalarLiteral(v)
			if !ok {
				return Type{}, true
			}
			a.parts = append(a.parts, literal)
		}
	}
	return a.Union(a.parts[mark:]...), true
}

func constantScalar(t Type) bool {
	_, ok := t.constantValue()
	return ok || t.Kind() == KindBool
}

func (t Type) constantValue() (consteval.Value, bool) {
	if t.Kind() == KindClassStringLit {
		return consteval.StringValue(t.Class()), true
	}
	return t.ScalarValue()
}

func (t Type) ScalarValue() (consteval.Value, bool) {
	switch t.Kind() {
	case KindNull:
		return consteval.Value{}, true
	case KindTrue, KindFalse:
		return consteval.BoolValue(t.Kind() == KindTrue), true
	case KindIntLit:
		return consteval.IntValue(t.IntValue()), true
	case KindFloatLit:
		return consteval.FloatValue(t.FloatValue()), true
	case KindStringLit:
		return consteval.StringValue(t.Literal()), true
	}
	return consteval.Value{}, false
}

func (a *Arena) scalarLiteral(v consteval.Value) (Type, bool) {
	switch v.Kind() {
	case consteval.Null:
		return a.Null(), true
	case consteval.Bool:
		b, _ := v.Bool()
		return a.BoolLit(b), true
	case consteval.Int:
		n, _ := v.Int()
		return a.IntLit(n), true
	case consteval.Float:
		f, _ := v.Float()
		return a.FloatLit(f), true
	case consteval.String:
		s, _ := v.Text()
		return a.StringLit(s), true
	}
	return Type{}, false
}
