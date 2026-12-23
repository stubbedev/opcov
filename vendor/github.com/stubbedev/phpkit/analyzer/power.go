package analyzer

import (
	"math"

	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) integerPower(base, exponent types.Type) types.Type {
	if !base.IsUnion() && !exponent.IsUnion() {
		if r, ok := a.powerRange(base.Range(), exponent.Range()); ok {
			return r
		}
	}
	if r := exponent.Range(); !exponent.IsUnion() && r.HasMin && r.HasMax && r.Min == r.Max {
		switch r.Min {
		case 0:
			return a.arena.IntLit(1)
		case 1:
			return base
		}
	}
	return a.arena.Benevolent(a.arena.Int(), a.arena.Float())
}

func (a *Analyzer) powerRange(base, exponent types.Range) (types.Type, bool) {
	switch {
	case !base.HasMin && !base.HasMax, !exponent.HasMin, exponent.Min < 0:
		return types.Type{}, false
	case exponent.HasMax && exponent.Max == 0:
		return a.arena.IntLit(1), true
	case base.HasMin && base.Min >= 0:
		out, ok := naturalPower(base, exponent)
		return a.arena.IntRange(out), ok
	case !exponent.HasMax, exponent.Max-exponent.Min >= types.ScalarsLimit:
		return types.Type{}, false
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range exponent.Max - exponent.Min + 1 {
		power, ok := signedPower(base, exponent.Min+i)
		if !ok {
			return types.Type{}, false
		}
		a.typeBuf = append(a.typeBuf, a.arena.IntRange(power))
	}
	return a.arena.Union(a.typeBuf[mark:]...), true
}

func naturalPower(base, exponent types.Range) (types.Range, bool) {
	out := types.Range{HasMin: true}
	var ok bool
	if base.Min > 0 {
		if out.Min, ok = powChecked(base.Min, exponent.Min); !ok {
			return out, false
		}
	}
	switch {
	case !base.HasMax, base.Max > 1 && !exponent.HasMax:
		return out, true
	case base.Max == 0 && exponent.Min > 0:
		out.Max = 0
	case base.Max <= 1:
		out.Max = 1
	default:
		if out.Max, ok = powChecked(base.Max, exponent.Max); !ok {
			return out, false
		}
	}
	out.HasMax = true
	return out, true
}

func signedPower(base types.Range, exponent int64) (types.Range, bool) {
	switch {
	case exponent == 0:
		return types.Range{Min: 1, Max: 1, HasMin: true, HasMax: true}, true
	case exponent%2 != 0:
	case base.HasMax && base.Max <= 0:
		base = types.Range{Min: base.Max, HasMin: true, Max: base.Min, HasMax: base.HasMin}
	case base.HasMin && base.Min == math.MinInt64:
		return types.Range{}, false
	default:
		base = types.Range{HasMin: true, Max: max(-base.Min, base.Max), HasMax: base.HasMin && base.HasMax}
	}
	out, ok := types.Range{HasMin: base.HasMin, HasMax: base.HasMax}, true
	if base.HasMin {
		out.Min, ok = powChecked(base.Min, exponent)
	}
	if ok && base.HasMax {
		out.Max, ok = powChecked(base.Max, exponent)
	}
	return out, ok
}
