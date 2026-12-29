package types

import (
	"iter"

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

// BinaryOperator gives the operator that a token stands for between two values.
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

// Binary gives the type of l op r, and false where the operands do not tell it.
func (a *Arena) Binary(op Operator, l, r Type) (Type, bool) {
	if op == Concatenation {
		return a.Concat(l, r), true
	}
	return a.fold(op, l, r)
}

// ResultOf gives what an operator makes of two numbers, and false if one is no number.
func (a *Arena) ResultOf(op Operator, l, r Type) (Type, bool) {
	if !within(l, operandKinds) || !within(r, operandKinds) {
		return Type{}, false
	}
	switch op {
	case Remainder, LeftShift, RightShift:
		return a.Int(), true
	case Difference, Product, Quotient, Power:
		return a.Benevolent(a.Int(), a.Float()), true
	case Sum:
		if within(l, scalarKinds) || within(r, scalarKinds) {
			return a.Benevolent(a.Int(), a.Float()), true
		}
	}
	if within(l, intKinds) && within(r, intKinds) {
		return a.Int(), true
	}
	return a.Mixed(MixedAny), true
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
			t, ok := a.ScalarLiteral(v)
			if !ok {
				return Type{}, false
			}
			a.parts = append(a.parts, t)
		}
	}
	return a.Union(a.parts[mark:]...), true
}

// MapConstants applies a function to each value of a type that has only constant scalars.
func (a *Arena) MapConstants(t Type, apply func(consteval.Value) (consteval.Value, bool)) (mapped Type, constant bool) {
	if !t.Constant() {
		return Type{}, false
	}
	mark := len(a.parts)
	defer a.drop(mark)
	for value := range t.Constants() {
		v, ok := apply(value)
		if !ok {
			return Type{}, true
		}
		literal, ok := a.ScalarLiteral(v)
		if !ok {
			return Type{}, true
		}
		a.parts = append(a.parts, literal)
	}
	return a.Union(a.parts[mark:]...), true
}

// Constant tells whether Constants gives all values of the type.
func (t Type) Constant() bool { return !t.IsNil() && allAtoms(t, constantScalar) }

// Constants gives the constant scalars among the values of the type, both for bool.
func (t Type) Constants() iter.Seq[consteval.Value] {
	return func(yield func(consteval.Value) bool) {
		for atom := range t.Atoms() {
			if atom.Kind() == KindBool {
				if !yield(consteval.BoolValue(false)) || !yield(consteval.BoolValue(true)) {
					return
				}
			} else if value, ok := atom.constantValue(); ok && !yield(value) {
				return
			}
		}
	}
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

// ScalarValue gives the one value that the type has, when it is a constant scalar.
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

// ScalarLiteral gives the type that has only the value v, which must be a scalar.
func (a *Arena) ScalarLiteral(v consteval.Value) (Type, bool) {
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
