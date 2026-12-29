package types

import (
	"math"

	"github.com/stubbedev/phpkit/consteval"
)

type conversion struct {
	kept    kindSet
	plain   func(*Arena) Type
	convert func(*Arena, Type) Type
}

var (
	intConversion   = conversion{kept: intKinds, plain: (*Arena).Int, convert: (*Arena).intOf}
	floatConversion = conversion{kept: floatKinds, plain: (*Arena).Float, convert: (*Arena).floatOf}
)

// ToInt gives the type of (int) $value.
func (a *Arena) ToInt(t Type) Type { return a.converted(t, intConversion) }

// ToFloat gives the type of (float) $value.
func (a *Arena) ToFloat(t Type) Type { return a.converted(t, floatConversion) }

// ToBool gives the type of (bool) $value.
func (a *Arena) ToBool(t Type) Type {
	if t.IsNil() {
		return a.Bool()
	}
	switch Truthiness(t) {
	case AlwaysTruthy:
		return a.True()
	case AlwaysFalsy:
		return a.False()
	}
	return a.Bool()
}

func (a *Arena) converted(t Type, c conversion) Type {
	if t.IsNil() {
		return c.plain(a)
	}
	mark := len(a.parts)
	defer a.drop(mark)
	for atom := range t.Atoms() {
		switch {
		case atom.Kind() == KindNever, c.kept.has(atom.Kind()), atom.Kind() == KindTemplate && c.kept.has(atom.Bound().Kind()):
			a.parts = append(a.parts, atom)
		default:
			a.parts = append(a.parts, c.convert(a, atom))
		}
	}
	return a.Union(a.parts[mark:]...)
}

func (a *Arena) intOf(atom Type) Type {
	switch atom.Kind() {
	case KindFloatLit:
		return a.IntLit(consteval.FloatValue(atom.FloatValue()).IntCast())
	case KindFloat:
		r, ok := atom.FloatRange()
		if !ok || r.Min < math.MinInt64 || r.Max >= math.MaxInt64 {
			return a.Int()
		}
		return a.IntRange(Range{Min: int64(r.Min), Max: int64(r.Max), HasMin: true, HasMax: true})
	case KindStringLit, KindClassStringLit:
		v, _ := atom.StringValue()
		return a.IntLit(consteval.StringValue(v).IntCast())
	}
	return a.truthNumber(atom, a.IntLit(0), a.IntLit(1), a.Int)
}

func (a *Arena) floatOf(atom Type) Type {
	switch atom.Kind() {
	case KindIntLit:
		return a.FloatLit(float64(atom.IntValue()))
	case KindInt:
		r := atom.Range()
		if !r.HasMin && !r.HasMax {
			return a.Float()
		}
		low, high := int64(math.MinInt64), int64(math.MaxInt64)
		if r.HasMin {
			low = r.Min
		}
		if r.HasMax {
			high = r.Max
		}
		return a.FloatRange(FloatRange{Min: float64(low), Max: float64(high)})
	case KindStringLit, KindClassStringLit:
		v, _ := atom.StringValue()
		return a.FloatLit(consteval.StringValue(v).FloatCast())
	}
	return a.truthNumber(atom, a.FloatLit(0), a.FloatLit(1), a.Float)
}

func (a *Arena) truthNumber(atom, zero, one Type, plain func() Type) Type {
	if !boolKinds.has(atom.Kind()) && !arrayKinds.has(atom.Kind()) && atom.Kind() != KindNull {
		return plain()
	}
	switch atomTruth(atom) {
	case AlwaysTruthy:
		return one
	case AlwaysFalsy:
		return zero
	}
	return a.Union(zero, one)
}
