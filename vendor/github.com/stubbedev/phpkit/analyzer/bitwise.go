package analyzer

import (
	"math"
	"math/bits"

	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var bitwiseOps = [token.NumKinds]func(x, y int64) int64{
	token.Ampersand:  func(x, y int64) int64 { return x & y },
	token.BitwiseOr:  func(x, y int64) int64 { return x | y },
	token.BitwiseXor: func(x, y int64) int64 { return x ^ y },
}

func (a *Analyzer) bitwise(op token.Kind, l, r types.Type) types.Type {
	l, r = a.expand(l), a.expand(r)
	switch {
	case a.allOf(l, isTextLiteral) && a.allOf(r, isTextLiteral) && l.NumAtoms()*r.NumAtoms() <= types.ScalarsLimit:
		return a.bitwiseStrings(op, l, r)
	case a.allOf(l, isString) && a.allOf(r, isString):
		return a.arena.String(0)
	}
	l, r = a.bitwiseOperand(l), a.bitwiseOperand(r)
	switch {
	case a.anyOf(l, isArray) || a.anyOf(r, isArray):
		return types.Type{}
	case isUnknown(l) && (isUnknown(r) || a.anyOf(r, isString)) || isUnknown(r) && a.anyOf(l, isString):
		return a.arena.Benevolent(a.arena.Int(), a.arena.String(0))
	case a.anyOf(l, isString) || a.anyOf(r, isString):
		return types.Type{}
	}
	between := bitwiseRange(op, l, r)
	l, r = a.listedRange(l), a.listedRange(r)
	if !a.allOf(l, isIntLit) || !a.allOf(r, isIntLit) || l.NumAtoms()*r.NumAtoms() > types.ScalarsLimit {
		return a.arena.IntRange(between)
	}
	apply := bitwiseOps[op]
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range l.NumAtoms() {
		for j := range r.NumAtoms() {
			a.typeBuf = append(a.typeBuf, a.arena.IntLit(apply(l.Atom(i).IntValue(), r.Atom(j).IntValue())))
		}
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) listedRange(t types.Type) types.Type {
	r := t.Range()
	if t.Kind() != types.KindInt || !r.HasMin || !r.HasMax || uint64(r.Max)-uint64(r.Min) > types.ScalarsLimit {
		return t
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range r.Max - r.Min + 1 {
		a.typeBuf = append(a.typeBuf, a.arena.IntLit(r.Min+i))
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func bitwiseRange(op token.Kind, l, r types.Type) types.Range {
	left, right := l.Range(), r.Range()
	known, other := isInt(l) && left.HasMin && left.Min >= 0, isInt(r) && right.HasMin && right.Min >= 0
	switch {
	case op == token.Ampersand && known && other:
		out := types.Range{HasMin: true, Max: min(left.Max, right.Max), HasMax: left.HasMax || right.HasMax}
		if !left.HasMax {
			out.Max = right.Max
		} else if !right.HasMax {
			out.Max = left.Max
		}
		return out
	case op == token.Ampersand && known:
		return types.Range{HasMin: true, Max: left.Max, HasMax: left.HasMax}
	case op == token.Ampersand && other:
		return types.Range{HasMin: true, Max: right.Max, HasMax: right.HasMax}
	case op == token.Ampersand, !known, !other:
		return types.Range{}
	case !left.HasMax || !right.HasMax:
		return types.Range{HasMin: true}
	}
	return types.Range{HasMin: true, Max: math.MaxInt64 >> (63 - bits.Len64(uint64(max(left.Max, right.Max)))), HasMax: true}
}

func (a *Analyzer) shifted(op token.Kind, l, r types.Type) types.Type {
	if isUnknown(l) || isUnknown(r) {
		return a.arena.Benevolent(a.arena.Int(), a.arena.Float())
	}
	l, r = a.asNumber(l), a.asNumber(r)
	if !a.allOf(l, isInt) || !a.allOf(r, isInt) || l.NumAtoms()*r.NumAtoms() > types.ScalarsLimit {
		return a.arena.Int()
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for value := range l.Atoms() {
		for by := range r.Atoms() {
			distance, known := singleInt(by.Range())
			if !known {
				return a.arena.Int()
			}
			if distance < 0 {
				return types.Type{}
			}
			a.typeBuf = append(a.typeBuf, a.arena.IntRange(shiftedRange(op, value.Range(), distance)))
		}
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func shiftedRange(op token.Kind, value types.Range, by int64) types.Range {
	low, high := int64(math.MinInt64), int64(math.MaxInt64)
	if value.HasMin {
		low = value.Min
	}
	if value.HasMax {
		high = value.Max
	}
	if op == token.ShiftRight {
		return types.Range{Min: low >> by, HasMin: value.HasMin, Max: high >> by, HasMax: value.HasMax}
	}
	if low<<by>>by != low || high<<by>>by != high {
		return types.Range{}
	}
	return types.Range{Min: low << by, HasMin: value.HasMin, Max: high << by, HasMax: value.HasMax}
}

func (a *Analyzer) bitwiseStrings(op token.Kind, l, r types.Type) types.Type {
	apply := bitwiseOps[op]
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	var buf []byte
	for x := range l.Atoms() {
		for y := range r.Atoms() {
			left, right := x.Literal(), y.Literal()
			n := min(len(left), len(right))
			if op == token.BitwiseOr {
				n = max(len(left), len(right))
			}
			buf = buf[:0]
			for i := range n {
				buf = append(buf, byte(apply(int64(byteAt(left, i)), int64(byteAt(right, i)))))
			}
			a.typeBuf = append(a.typeBuf, a.arena.StringLit(string(buf)))
		}
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func byteAt(s string, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

func (a *Analyzer) bitwiseOperand(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindStringLit:
			if _, numeric := consteval.NumericString(atom.Literal()); !numeric {
				return types.Type{}, false
			}
		case types.KindTrue, types.KindFalse, types.KindBool, types.KindNull, types.KindFloatLit:
		default:
			return types.Type{}, false
		}
		return a.arena.ToInt(atom), true
	})
}
