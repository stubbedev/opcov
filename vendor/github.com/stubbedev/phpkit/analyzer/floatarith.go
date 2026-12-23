package analyzer

import (
	"cmp"
	"iter"
	"math"
	"slices"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type floatInterval struct {
	min, max float64
	infinite bool
}

type numberSet struct {
	ints   []types.Range
	floats []floatInterval
	nan    bool
}

func (a *Analyzer) numbersOf(t types.Type) numberSet {
	var n numberSet
	mark, floats := len(a.rangeBuf), len(a.floatBuf)
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case types.KindIntLit, types.KindInt:
			a.rangeBuf = append(a.rangeBuf, atom.Range())
		case types.KindFloatLit:
			if v := atom.FloatValue(); math.IsNaN(v) {
				n.nan = true
			} else {
				a.floatBuf = append(a.floatBuf, floatInterval{min: v, max: v, infinite: true})
			}
		case types.KindFloat:
			r, ranged := atom.FloatRange()
			if !ranged {
				r, n.nan = types.FloatRange{Min: math.Inf(-1), Max: math.Inf(1)}, true
			}
			a.floatBuf = append(a.floatBuf, floatInterval{min: r.Min, max: r.Max, infinite: true})
		}
	}
	n.ints, n.floats = slices.Clip(a.rangeBuf[mark:]), slices.Clip(a.floatBuf[floats:])
	return n
}

func (n numberSet) members() int {
	count := len(n.ints) + len(n.floats)
	if n.nan {
		count++
	}
	return count
}

func (n numberSet) empty() bool { return n.members() == 0 }

func (n numberSet) hasFloatRange() bool {
	for _, f := range n.floats {
		if f.min < f.max && !(n.nan && math.IsInf(f.min, -1) && math.IsInf(f.max, 1)) {
			return true
		}
	}
	return false
}

func (n numberSet) hull() numberSet {
	out := numberSet{nan: n.nan}
	if len(n.ints) > 0 {
		h := n.ints[0]
		for _, r := range n.ints[1:] {
			h.Min, h.HasMin = min(h.Min, r.Min), h.HasMin && r.HasMin
			h.Max, h.HasMax = max(h.Max, r.Max), h.HasMax && r.HasMax
		}
		out.ints = []types.Range{h}
	}
	if len(n.floats) > 0 {
		h := n.floats[0]
		for _, f := range n.floats[1:] {
			h.min, h.max = min(h.min, f.min), max(h.max, f.max)
		}
		out.floats = []floatInterval{h}
	}
	return out
}

func intFloats(r types.Range) floatInterval {
	f := floatInterval{min: math.Inf(-1), max: math.Inf(1)}
	if r.HasMin {
		f.min = float64(r.Min)
	}
	if r.HasMax {
		f.max = float64(r.Max)
	}
	return f
}

func integerDivisors(f floatInterval) []floatInterval {
	if f.min > 0 || f.max < 0 {
		return []floatInterval{f}
	}
	var out []floatInterval
	if f.min < 0 {
		out = append(out, floatInterval{min: f.min, max: -1})
	}
	out = append(out, floatInterval{})
	if f.max > 0 {
		out = append(out, floatInterval{min: 1, max: f.max})
	}
	return out
}

func (a *Analyzer) numberOperands(l, r types.Type) (numberSet, numberSet) {
	a.rangeBuf, a.floatBuf = a.rangeBuf[:0], a.floatBuf[:0]
	left, right := a.numbersOf(l), a.numbersOf(r)
	if left.members()*right.members() > types.ScalarsLimit {
		return left.hull(), right.hull()
	}
	return left, right
}

func (a *Analyzer) floatArithmetic(op token.Kind, l, r types.Type) types.Type {
	left, right := a.numberOperands(l, r)
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.operandFloats(op, left, right, a.typeBuf)
	return a.floatsOf(left, right, a.typeBuf[mark:])
}

func (a *Analyzer) operandFloats(op token.Kind, left, right numberSet, dst []types.Type) []types.Type {
	for _, li := range left.ints {
		for _, rf := range right.floats {
			dst = a.calculateFloats(op, intFloats(li), rf, dst)
		}
	}
	for _, lf := range left.floats {
		for _, ri := range right.ints {
			divisors := []floatInterval{intFloats(ri)}
			if op == token.Slash {
				divisors = integerDivisors(divisors[0])
			}
			for _, d := range divisors {
				dst = a.calculateFloats(op, lf, d, dst)
			}
		}
		for _, rf := range right.floats {
			dst = a.calculateFloats(op, lf, rf, dst)
		}
	}
	if left.nan && !right.empty() || right.nan && !left.empty() {
		dst = append(dst, a.arena.FloatLit(math.NaN()))
	}
	return dst
}

func (a *Analyzer) floatsOf(left, right numberSet, parts []types.Type) types.Type {
	if len(parts) == 0 {
		return a.arena.Never()
	}
	floats := a.arena.Union(parts...)
	if r, ranged := floats.FloatRange(); ranged && !left.hasFloatRange() && !right.hasFloatRange() && math.IsInf(r.Min, -1) && math.IsInf(r.Max, 1) {
		return a.arena.Float()
	}
	return floats
}

func (a *Analyzer) division(l, r types.Type) types.Type {
	left, right := a.numberOperands(l, r)
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, li := range left.ints {
		for _, ri := range right.ints {
			a.typeBuf = append(a.typeBuf, a.integerQuotient(li, ri))
		}
	}
	ints := a.arena.Union(a.typeBuf[mark:]...)
	a.typeBuf = a.typeBuf[:mark]
	for _, li := range left.ints {
		for _, ri := range right.ints {
			a.typeBuf = a.integerQuotientFloats(li, ri, a.typeBuf)
		}
	}
	a.typeBuf = a.operandFloats(token.Slash, left, right, a.typeBuf)
	floats := a.floatsOf(left, right, a.typeBuf[mark:])
	if !left.hasFloats() && !right.hasFloats() && (left.anyInt() || right.anyInt() || types.Equal(ints, a.arena.Int())) {
		return a.arena.Benevolent(ints, floats)
	}
	return a.arena.Union(ints, floats)
}

func (n numberSet) hasFloats() bool { return len(n.floats) > 0 || n.nan }

func (n numberSet) anyInt() bool {
	for _, r := range n.ints {
		if !r.HasMin && !r.HasMax {
			return true
		}
	}
	return false
}

const signedDivisors = 2

func quotientDivisors(out []types.Range, divisor types.Range) []types.Range {
	if !divisor.HasMin || divisor.Min < 0 {
		negative := types.Range{Min: divisor.Min, HasMin: divisor.HasMin, Max: -1, HasMax: true}
		if divisor.HasMax {
			negative.Max = min(divisor.Max, -1)
		}
		out = append(out, negative)
	}
	if !divisor.HasMax || divisor.Max > 0 {
		positive := types.Range{Min: 1, HasMin: true, Max: divisor.Max, HasMax: divisor.HasMax}
		if divisor.HasMin {
			positive.Min = max(divisor.Min, 1)
		}
		out = append(out, positive)
	}
	return slices.DeleteFunc(out, func(d types.Range) bool { return d.HasMin && d.HasMax && d.Min > d.Max })
}

func singleInt(r types.Range) (int64, bool) { return r.Min, r.HasMin && r.HasMax && r.Min == r.Max }

func (a *Analyzer) integerQuotient(dividend, divisor types.Range) types.Type {
	if x, ok := singleInt(dividend); ok {
		if y, ok := singleInt(divisor); ok && y != 0 {
			if v, _ := intOperation(token.Slash, x, y); !v.overflowed {
				return a.arena.IntLit(v.int)
			}
			return a.arena.Never()
		}
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	var buf [signedDivisors]types.Range
	for _, d := range quotientDivisors(buf[:0], divisor) {
		low, high := quotientBound{infinity: 1}, quotientBound{infinity: -1}
		for _, n := range [...]quotientBound{lowerBound(dividend), upperBound(dividend)} {
			for _, m := range [...]quotientBound{lowerBound(d), upperBound(d)} {
				floor, ceil := divideBound(n, m)
				low, high = minBound(low, ceil), maxBound(high, floor)
			}
		}
		if low.infinity == 0 && high.infinity == 0 && low.value > high.value {
			continue
		}
		a.typeBuf = append(a.typeBuf, a.arena.IntRange(types.Range{
			Min: low.value, HasMin: low.infinity == 0, Max: high.value, HasMax: high.infinity == 0,
		}))
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) integerQuotientFloats(dividend, divisor types.Range, dst []types.Type) []types.Type {
	if x, ok := singleInt(dividend); ok {
		if y, ok := singleInt(divisor); ok && y != 0 {
			if v, _ := intOperation(token.Slash, x, y); v.overflowed {
				return append(dst, a.arena.FloatLit(v.float))
			}
			return dst
		}
	}
	var buf [signedDivisors]types.Range
	for _, d := range quotientDivisors(buf[:0], divisor) {
		dst = a.calculateFloats(token.Slash, intFloats(dividend), intFloats(d), dst)
	}
	if a.cb.Version() >= token.PHP80 || divisor.HasMin && divisor.Min > 0 || divisor.HasMax && divisor.Max < 0 {
		return dst
	}
	if !dividend.HasMax || dividend.Max > 0 {
		dst = append(dst, a.arena.FloatLit(math.Inf(1)))
	}
	if !dividend.HasMin || dividend.Min < 0 {
		dst = append(dst, a.arena.FloatLit(math.Inf(-1)))
	}
	if (!dividend.HasMin || dividend.Min <= 0) && (!dividend.HasMax || dividend.Max >= 0) {
		dst = append(dst, a.arena.FloatLit(math.NaN()))
	}
	return dst
}

type quotientBound struct {
	value    int64
	infinity int
}

func lowerBound(r types.Range) quotientBound {
	if !r.HasMin {
		return quotientBound{infinity: -1}
	}
	return quotientBound{value: r.Min}
}

func upperBound(r types.Range) quotientBound {
	if !r.HasMax {
		return quotientBound{infinity: 1}
	}
	return quotientBound{value: r.Max}
}

func (b quotientBound) sign() int {
	if b.infinity != 0 {
		return b.infinity
	}
	return cmp.Compare(b.value, 0)
}

func compareBounds(x, y quotientBound) int {
	return cmp.Or(cmp.Compare(x.infinity, y.infinity), cmp.Compare(x.value, y.value))
}

func minBound(x, y quotientBound) quotientBound {
	if compareBounds(y, x) < 0 {
		return y
	}
	return x
}

func maxBound(x, y quotientBound) quotientBound {
	if compareBounds(y, x) > 0 {
		return y
	}
	return x
}

func divideBound(numerator, divisor quotientBound) (quotientBound, quotientBound) {
	same := numerator.sign() > 0 == (divisor.sign() > 0)
	switch {
	case divisor.infinity != 0 && numerator.sign() == 0:
		return quotientBound{}, quotientBound{}
	case divisor.infinity != 0 && same:
		return quotientBound{}, quotientBound{value: 1}
	case divisor.infinity != 0:
		return quotientBound{value: -1}, quotientBound{}
	case numerator.infinity != 0 && same:
		return quotientBound{infinity: 1}, quotientBound{infinity: 1}
	case numerator.infinity != 0:
		return quotientBound{infinity: -1}, quotientBound{infinity: -1}
	case numerator.value == math.MinInt64 && divisor.value == -1:
		return quotientBound{value: math.MaxInt64}, quotientBound{infinity: 1}
	}
	n, d := numerator.value, divisor.value
	q := n / d
	switch {
	case q*d == n:
		return quotientBound{value: q}, quotientBound{value: q}
	case n < 0 != (d < 0):
		return quotientBound{value: q - 1}, quotientBound{value: q}
	}
	return quotientBound{value: q}, quotientBound{value: q + 1}
}

func (a *Analyzer) calculateFloats(op token.Kind, left, right floatInterval, dst []types.Type) []types.Type {
	ar := a.arena
	leftZero := left.min <= 0 && left.max >= 0
	rightZero := right.min <= 0 && right.max >= 0
	leftNegative := left.infinite && math.IsInf(left.min, -1)
	leftPositive := left.infinite && math.IsInf(left.max, 1)
	rightNegative := right.infinite && math.IsInf(right.min, -1)
	rightPositive := right.infinite && math.IsInf(right.max, 1)
	leftInfinite, rightInfinite := leftNegative || leftPositive, rightNegative || rightPositive
	var spans [2]floatInterval
	divisors := append(spans[:0], right)
	var nan bool
	switch op {
	case token.Plus:
		nan = leftPositive && rightNegative || leftNegative && rightPositive
	case token.Minus:
		nan = leftPositive && rightPositive || leftNegative && rightNegative
	case token.Asterisk:
		nan = leftZero && rightInfinite || rightZero && leftInfinite
	default:
		nan = leftInfinite && rightInfinite
		if rightZero {
			divisors = divisors[:0]
			if right.min < 0 {
				divisors = append(divisors, floatInterval{min: right.min, max: -math.SmallestNonzeroFloat64})
			}
			if right.max > 0 {
				divisors = append(divisors, floatInterval{min: math.SmallestNonzeroFloat64, max: right.max})
			}
			if a.cb.Version() < token.PHP80 {
				nan = nan || leftZero
				if left.min < 0 || left.max > 0 {
					dst = append(dst, ar.FloatRange(types.FloatRange{Min: math.Inf(-1), Max: math.Inf(1)}))
				}
			}
		}
	}
	for _, d := range divisors {
		low, high, found := math.Inf(1), math.Inf(-1), false
		for _, x := range [...]float64{left.min, left.max} {
			for _, y := range [...]float64{d.min, d.max} {
				if corner := calculateFloat(op, x, y); !math.IsNaN(corner) {
					low, high, found = min(low, corner), max(high, corner), true
					continue
				}
				for xv := range innerNeighbours(x, left.min, left.max) {
					for yv := range innerNeighbours(y, d.min, d.max) {
						if corner := calculateFloat(op, xv, yv); !math.IsNaN(corner) {
							low, high, found = min(low, corner), max(high, corner), true
						}
					}
				}
			}
		}
		if found {
			dst = append(dst, ar.FloatRange(types.FloatRange{Min: low, Max: high}))
		}
	}
	if nan {
		dst = append(dst, ar.FloatLit(math.NaN()))
	}
	return dst
}

func calculateFloat(op token.Kind, x, y float64) float64 {
	switch op {
	case token.Plus:
		return x + y
	case token.Minus:
		return x - y
	case token.Asterisk:
		return x * y
	}
	return x / y
}

func innerNeighbours(bound, low, high float64) iter.Seq[float64] {
	return func(yield func(float64) bool) {
		if !yield(bound) || low == high {
			return
		}
		switch {
		case math.IsInf(bound, 1):
			yield(math.MaxFloat64)
		case math.IsInf(bound, -1):
			yield(-math.MaxFloat64)
		case bound == 0 && bound == low:
			yield(math.SmallestNonzeroFloat64)
		case bound == 0:
			yield(-math.SmallestNonzeroFloat64)
		}
	}
}

func (a *Analyzer) negatedFloats(t types.Type) types.Type {
	ar := a.arena
	a.rangeBuf, a.floatBuf = a.rangeBuf[:0], a.floatBuf[:0]
	n := a.numbersOf(t)
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, f := range n.floats {
		switch {
		case n.nan && math.IsInf(f.min, -1) && math.IsInf(f.max, 1):
			return ar.Float()
		case f.min == f.max:
			a.typeBuf = append(a.typeBuf, ar.FloatLit(-f.min))
		default:
			a.typeBuf = append(a.typeBuf, ar.FloatRange(types.FloatRange{Min: -f.max, Max: -f.min}))
		}
	}
	if n.nan {
		a.typeBuf = append(a.typeBuf, ar.FloatLit(math.NaN()))
	}
	return ar.Union(a.typeBuf[mark:]...)
}
