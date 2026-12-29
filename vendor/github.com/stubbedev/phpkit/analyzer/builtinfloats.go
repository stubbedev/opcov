package analyzer

import (
	"math"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionHrtime       = "hrtime"
	functionMicrotime    = "microtime"
	functionTimeOfDay    = "gettimeofday"
	timeSeconds          = "sec"
	timeMicroseconds     = "usec"
	timeMinutesWest      = "minuteswest"
	timeDaylightSaving   = "dsttime"
	functionSqrt         = "sqrt"
	functionFmod         = "fmod"
	functionCeil         = "ceil"
	functionFloor        = "floor"
	hrtimeNanosecondsMax = 999999999
	roundPrecisionAt     = 1
)

type trinary uint8

const (
	trinaryNo trinary = iota
	trinaryMaybe
	trinaryYes
)

func (t trinary) not() trinary { return trinaryYes - t }

func (t trinary) truth() types.Truth {
	switch t {
	case trinaryYes:
		return types.AlwaysTruthy
	case trinaryNo:
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

func trinaryOf(t types.Truth) trinary {
	switch t {
	case types.AlwaysTruthy:
		return trinaryYes
	case types.AlwaysFalsy:
		return trinaryNo
	}
	return trinaryMaybe
}

func isTrue(t types.Type) trinary  { return likelihood(t, types.KindTrue) }
func isFalse(t types.Type) trinary { return likelihood(t, types.KindFalse) }

func likelihood(t types.Type, literal types.Kind) trinary {
	if isUnknown(t) {
		return trinaryMaybe
	}
	all, any := true, false
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case literal:
			any = true
		case types.KindBool, types.KindMixed:
			all, any = false, true
		default:
			all = false
		}
	}
	switch {
	case all:
		return trinaryYes
	case any:
		return trinaryMaybe
	}
	return trinaryNo
}

func hrtime(c Call) (types.Type, bool) {
	ar := c.Arena
	items := []types.Type{
		ar.ShapeItem(ar.IntLit(0), ar.IntRange(types.Range{Min: 1, HasMin: true}), false),
		ar.ShapeItem(ar.IntLit(1), ar.IntRange(types.Range{Max: hrtimeNanosecondsMax, HasMin: true, HasMax: true}), false),
	}
	parts := ar.Shape(types.ShapeSpec{Items: items, List: true})
	number := ar.Benevolent(ar.IntRange(types.Range{Min: 1, HasMin: true}), ar.FloatRange(types.FloatRange{Min: 1, Max: math.Inf(1)}))
	if read, known := c.clockRead(parts, number); known {
		return read, true
	}
	return ar.Union(parts, number), true
}

func microtime(c Call) (types.Type, bool) {
	ar := c.Arena
	return c.wallClockRead(ar.String(types.NonFalsy), ar.FloatRange(types.FloatRange{Min: 0, Max: math.Inf(1)})), true
}

var timeOfDayParts = [...]string{timeSeconds, timeMicroseconds, timeMinutesWest, timeDaylightSaving}

func timeOfDay(c Call) (types.Type, bool) {
	ar := c.Arena
	var items [len(timeOfDayParts)]types.Type
	for i, part := range timeOfDayParts {
		items[i] = ar.ShapeItem(ar.StringLit(part), ar.Int(), false)
	}
	return c.wallClockRead(ar.Shape(types.ShapeSpec{Items: items[:]}), ar.Float()), true
}

// clockRead gives what a clock that is told whether to give a number gives, where the
// argument tells which.
func (c Call) clockRead(parts, number types.Type) (types.Type, bool) {
	if len(c.Args) == 0 {
		return parts, true
	}
	yes, no := isTrue(c.Args[0]), isFalse(c.Args[0])
	switch {
	case yes > no:
		return number, true
	case no > yes:
		return parts, true
	}
	return types.Type{}, false
}

func (c Call) wallClockRead(parts, number types.Type) types.Type {
	read, known := c.clockRead(parts, number)
	switch {
	case known:
		return read
	case isUnknown(c.Args[0]):
		return c.Arena.Benevolent(parts, number)
	}
	return c.Arena.Union(parts, number)
}

func (a *Analyzer) toFloat(t types.Type) types.Type {
	ar := a.arena
	return ar.Map(t, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindIntLit:
			return ar.FloatLit(float64(atom.IntValue())), true
		case types.KindInt:
			r := atom.Range()
			if !r.HasMin && !r.HasMax {
				return ar.Float(), true
			}
			low, high := int64(math.MinInt64), int64(math.MaxInt64)
			if r.HasMin {
				low = r.Min
			}
			if r.HasMax {
				high = r.Max
			}
			return ar.FloatRange(types.FloatRange{Min: float64(low), Max: float64(high)}), true
		}
		return types.Type{}, false
	})
}

func (a *Analyzer) floatMembers(t types.Type) (types.Type, bool) {
	if !a.allOf(t, isNumber) {
		return types.Type{}, false
	}
	floats := a.toFloat(t)
	return floats, a.allOf(floats, func(atom types.Type) bool {
		_, ranged := atom.FloatRange()
		return atom.Kind() == types.KindFloatLit || ranged
	})
}

func squareRoot(c Call) (types.Type, bool) {
	n, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	floats, ok := c.from.floatMembers(n)
	if !ok {
		return types.Type{}, false
	}
	ar := c.Arena
	parts := make([]types.Type, 0, floats.NumAtoms())
	for atom := range floats.Atoms() {
		if atom.Kind() == types.KindFloatLit {
			parts = append(parts, ar.FloatLit(math.Sqrt(atom.FloatValue())))
			continue
		}
		r, _ := atom.FloatRange()
		if r.Min < 0 {
			parts = append(parts, ar.FloatLit(math.NaN()))
		}
		if r.Max >= 0 {
			parts = append(parts, ar.FloatRange(types.FloatRange{Min: math.Sqrt(max(r.Min, 0)), Max: math.Sqrt(r.Max)}))
		}
	}
	return ar.Union(parts...), true
}

func remainder(c Call) (types.Type, bool) {
	if len(c.Args) < 2 {
		return types.Type{}, false
	}
	dividends, okLeft := c.from.floatMembers(c.Args[0])
	divisors, okRight := c.from.floatMembers(c.Args[1])
	if !okLeft || !okRight {
		return types.Type{}, false
	}
	ar := c.Arena
	parts := make([]types.Type, 0, dividends.NumAtoms()*divisors.NumAtoms())
	for left := range dividends.Atoms() {
		for right := range divisors.Atoms() {
			if left.Kind() == types.KindFloatLit && right.Kind() == types.KindFloatLit {
				parts = append(parts, ar.FloatLit(math.Mod(left.FloatValue(), right.FloatValue())))
				continue
			}
			parts = append(parts, remainderRange(ar, left, right))
		}
	}
	return ar.Union(parts...), true
}

func remainderRange(ar *types.Arena, dividend, divisor types.Type) types.Type {
	left, okLeft := dividend.FloatRange()
	right, okRight := divisor.FloatRange()
	if !okLeft || !okRight {
		return ar.FloatLit(math.NaN())
	}
	var parts []types.Type
	if math.IsInf(left.Min, 0) || math.IsInf(left.Max, 0) || right.Min <= 0 && right.Max >= 0 {
		parts = append(parts, ar.FloatLit(math.NaN()))
	}
	finite := left.Min < left.Max || !math.IsInf(left.Min, 0)
	nonZero := right.Min < 0 || right.Max > 0
	if finite && nonZero {
		magnitude := max(math.Abs(right.Min), math.Abs(right.Max))
		var low, high float64
		if left.Min < 0 {
			low = -min(-left.Min, magnitude)
		}
		if left.Max > 0 {
			high = min(left.Max, magnitude)
		}
		parts = append(parts, ar.FloatRange(types.FloatRange{Min: low, Max: high}))
	}
	return ar.Union(parts...)
}

type rounding struct {
	low, high func(float64) float64
}

func roundReturn(c Call) (types.Type, bool) {
	r := rounding{low: math.Floor, high: math.Ceil}
	if precision, ok := c.arg(roundPrecisionAt); len(c.Args) > roundPrecisionAt && (!ok || precision.Kind() != types.KindIntLit || precision.IntValue() != 0) {
		r = rounding{low: towardNegative, high: towardPositive}
	}
	return r.returns(c)
}

func towardNegative(v float64) float64 {
	if v < 0 {
		return math.Inf(-1)
	}
	return 0
}

func towardPositive(v float64) float64 {
	if v > 0 {
		return math.Inf(1)
	}
	return 0
}

func (r rounding) returns(c Call) (types.Type, bool) {
	ar, a := c.Arena, c.from
	stricter := a.cb.Version() >= token.PHP80
	if len(c.Args) == 0 {
		if stricter {
			return ar.Never(), true
		}
		return ar.Null(), true
	}
	first := c.Args[0]
	switch {
	case isUnknown(first):
		return types.Type{}, false
	case stricter && a.check.Disjoint(a.roundable(), first):
		return ar.Never(), true
	case !stricter && a.allOf(first, isArray):
		return ar.False(), true
	case !a.allOf(first, isNumber):
		return ar.Float(), true
	}
	floats := a.toFloat(first)
	parts := make([]types.Type, 0, floats.NumAtoms())
	for atom := range floats.Atoms() {
		bounds, ranged := atom.FloatRange()
		if !ranged {
			return ar.Float(), true
		}
		parts = append(parts, ar.FloatRange(types.FloatRange{Min: r.low(bounds.Min), Max: r.high(bounds.Max)}))
	}
	return ar.Union(parts...), true
}

func (a *Analyzer) roundable() types.Type {
	ar := a.arena
	if a.strictTypes {
		return ar.Union(ar.Int(), ar.Float())
	}
	return ar.Union(ar.Int(), ar.Float(), ar.String(types.Numeric), ar.Null(), ar.Bool())
}
