package analyzer

import (
	"errors"
	"iter"
	"math"
	"strconv"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	rangeStepAt           = 2
	rangeDefaultStep      = 1
	rangeSizeLimit        = 0x2000000
	rangeLengthThreshold  = 50
	rangeIntegerStepLimit = 1 << 63
)

type rangeInput uint8

const (
	rangeLong rangeInput = iota
	rangeDouble
	rangeCharacter
	rangeDigit
)

type rangeBound struct {
	input  rangeInput
	long   int64
	double float64
}

type rangeStep struct {
	long     int64
	double   float64
	fraction bool
	negative bool
}

type rangeVerdict uint8

const (
	rangeAccepted rangeVerdict = iota
	rangeUndecided
	rangeRejected
)

func rangeReturn(c Call) (types.Type, bool) {
	if len(c.Args) < 2 {
		return types.Type{}, false
	}
	ar, a := c.Arena, c.from
	start, end, step := c.Args[0], c.Args[1], ar.IntLit(rangeDefaultStep)
	if len(c.Args) > rangeStepAt {
		step = c.Args[rangeStepAt]
	}
	version := a.cb.Version()
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	var values []types.Type
	combinations, throwing := 0, 0
	skipped, undecided := false, false
	for s := range constantScalars(start) {
		if !rangeBoundAtom(s) {
			skipped = true
			continue
		}
		for e := range constantScalars(end) {
			if !rangeBoundAtom(e) {
				skipped = true
				continue
			}
			for st := range constantScalars(step) {
				if !rangeStepAtom(st) {
					skipped = true
					continue
				}
				combinations++
				r := rangeArgs{start: s, end: e, step: st}
				if length, ok := r.length(); ok && length > arrayCountLimit {
					if version >= token.PHP83 && r.negativeStepOnIncreasing() {
						throwing++
						continue
					}
					a.typeBuf = append(a.typeBuf, r.longType(ar, version, step, nil))
					continue
				}
				var ok bool
				values, ok = r.callIn(version, ar, values[:0])
				switch {
				case !ok && r.rejects(version, rangeRejected) != rangeRejected:
					undecided = true
					if version < token.PHP80 {
						a.typeBuf = append(a.typeBuf, ar.False())
					}
				case !ok && version >= token.PHP80:
					throwing++
				case !ok:
					a.typeBuf = append(a.typeBuf, ar.False())
				case len(values) > rangeLengthThreshold:
					a.typeBuf = append(a.typeBuf, r.longType(ar, version, step, values))
				default:
					a.typeBuf = append(a.typeBuf, constantList(ar, values))
				}
			}
		}
	}
	if !undecided && !skipped {
		switch {
		case len(a.typeBuf) > mark:
			return ar.Union(a.typeBuf[mark:]...), true
		case combinations > 0 && throwing == combinations:
			return ar.Never(), true
		}
	}
	a.typeBuf = append(a.typeBuf, a.generalRange(start, end, step))
	return ar.Union(a.typeBuf[mark:]...), true
}

type rangeArgs struct {
	start, end, step types.Type
}

func constantScalars(t types.Type) iter.Seq[types.Type] {
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case types.KindIntLit, types.KindFloatLit, types.KindStringLit, types.KindClassStringLit,
			types.KindTrue, types.KindFalse, types.KindBool, types.KindNull:
		default:
			return func(func(types.Type) bool) {}
		}
	}
	return t.Atoms()
}

func rangeBoundAtom(atom types.Type) bool {
	_, text := atom.StringValue()
	return text || rangeStepAtom(atom)
}

func rangeStepAtom(atom types.Type) bool {
	return atom.Kind() == types.KindIntLit || atom.Kind() == types.KindFloatLit
}

func constantList(ar *types.Arena, values []types.Type) types.Type {
	items := make([]types.Type, len(values))
	for i, v := range values {
		items[i] = ar.ShapeItem(ar.IntLit(int64(i)), v, false)
	}
	return ar.Shape(types.ShapeSpec{Items: items, List: true})
}

func (a *Analyzer) generalRange(start, end, step types.Type) types.Type {
	ar := a.arena
	hull := ar.Union(start, end)
	flags, text := types.StringFlagsOf(hull)
	var value types.Type
	switch {
	case a.allOf(hull, isInt) && a.allOf(step, isInt):
		value = ar.IntRange(bounds(hull))
	case a.allOf(hull, isFloat):
		value = ar.Float()
	case text && flags&types.Numeric != 0 && a.cb.Version() >= token.PHP83 && a.mayBeDigits(start) && a.mayBeDigits(end):
		value = ar.Union(ar.Int(), ar.Float(), ar.String(types.Numeric))
	case a.allOf(hull, isNumber), text && flags&types.Numeric != 0:
		value = ar.Union(ar.Int(), ar.Float())
	case text:
		value = ar.String(0)
	default:
		value = ar.Benevolent(ar.Int(), ar.Float(), ar.String(0))
	}
	return ar.List(value, types.NonEmptySize)
}

// mayBeDigits tells whether a bound may be a text of one digit. Between two of them range() gives
// texts since PHP 8.3.
func (a *Analyzer) mayBeDigits(bound types.Type) bool {
	return a.anyOf(bound, func(t types.Type) bool {
		text, literal := t.StringValue()
		return literal && len(text) == 1 || !literal && isString(t)
	})
}

func (r rangeArgs) longType(ar *types.Arena, version token.Version, steps types.Type, values []types.Type) types.Type {
	start, end, step := r.start, r.end, r.step
	if version < token.PHP83 && (start.Kind() == types.KindFloatLit || end.Kind() == types.KindFloatLit || step.Kind() == types.KindFloatLit) {
		return floatList(ar, start, end)
	}
	var low, high types.Type
	switch {
	case len(values) > 0:
		first, last := values[0], values[len(values)-1]
		if first.Kind() == types.KindStringLit || last.Kind() == types.KindStringLit {
			return ar.List(ar.String(types.NonEmpty|types.Literal), types.NonEmptySize)
		}
		if first.Kind() == types.KindFloatLit || last.Kind() == types.KindFloatLit {
			return floatList(ar, first, last)
		}
		low, high = first, last
		if start.Kind() == types.KindIntLit && end.Kind() == types.KindIntLit {
			low, high = start, end
		}
	case start.Kind() == types.KindFloatLit || end.Kind() == types.KindFloatLit:
		return floatList(ar, start, end)
	case start.Kind() != types.KindIntLit || end.Kind() != types.KindIntLit:
		return ar.List(ar.Union(moreSpecific(ar, start), moreSpecific(ar, end), moreSpecific(ar, steps)), types.NonEmptySize)
	case step.Kind() == types.KindFloatLit && math.Floor(step.FloatValue()) != step.FloatValue():
		return floatList(ar, start, end)
	default:
		low, high = start, end
	}
	x, y := low.IntValue(), high.IntValue()
	lo, hi := min(x, y), max(x, y)
	value := ar.IntRange(types.Range{Min: lo, Max: hi, HasMin: true, HasMax: true})
	if start.Kind() != types.KindIntLit || end.Kind() != types.KindIntLit || step.Kind() != types.KindIntLit ||
		step.IntValue() == math.MinInt64 || lo < 0 && hi > math.MaxInt64+lo {
		return ar.List(value, types.NonEmptySize)
	}
	stride := step.IntValue()
	if stride < 0 {
		stride = -stride
	}
	return ar.BoundedList(ar.IntRange(types.Range{Max: (hi - lo) / stride, HasMin: true, HasMax: true}), value, types.NonEmptySize)
}

func floatList(ar *types.Arena, start, end types.Type) types.Type {
	if _, text := start.StringValue(); text {
		return ar.List(ar.Float(), types.NonEmptySize)
	}
	if _, text := end.StringValue(); text {
		return ar.List(ar.Float(), types.NonEmptySize)
	}
	x, y := rangeNumber(start), rangeNumber(end)
	return ar.List(ar.FloatRange(types.FloatRange{Min: min(x, y), Max: max(x, y)}), types.NonEmptySize)
}

func moreSpecific(ar *types.Arena, t types.Type) types.Type {
	return ar.Map(t, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindClassStringLit:
			return ar.ClassString(types.AnyClass, types.Type{}), true
		case types.KindStringLit:
			if atom.Literal() == token.TextNone {
				return ar.String(types.Literal), true
			}
			flags, _ := types.StringFlagsOf(atom)
			return ar.String(flags &^ (types.DecimalInt | types.NonDecimalInt)), true
		}
		return ar.Generalize(atom), true
	})
}

// callIn gives the values that range() gives in a version.
func (r rangeArgs) callIn(version token.Version, ar *types.Arena, dst []types.Type) ([]types.Type, bool) {
	if version < token.PHP83 {
		return r.callBefore83(ar, dst)
	}
	return r.call(ar, dst)
}

// callBefore83 looks at the types of the arguments alone, so that a number and a text are taken as
// integers, and one digit is a number like any other.
func (r rangeArgs) callBefore83(ar *types.Arena, dst []types.Type) ([]types.Type, bool) {
	st, stepped := rangeStepOf(r.step)
	st.negative = false
	first, texts := r.start.StringValue()
	last, text := r.end.StringValue()
	texts = texts && text && first != token.TextNone && last != token.TextNone
	floats := r.step.Kind() == types.KindFloatLit
	if texts {
		s, startNumber := numericValue(first)
		e, endNumber := numericValue(last)
		floats = floats || s.input == rangeDouble || e.input == rangeDouble
		if !floats && !startNumber && !endNumber {
			if !stepped {
				return dst, false
			}
			return characterRange(ar, first[0], last[0], st, dst)
		}
	}
	start, _ := r.start.ScalarValue()
	end, _ := r.end.ScalarValue()
	if floats || !texts && (r.start.Kind() == types.KindFloatLit || r.end.Kind() == types.KindFloatLit) {
		s, e := start.FloatCast(), end.FloatCast()
		if math.IsInf(s, 0) || math.IsInf(e, 0) || !stepped && s != e {
			return dst, false
		}
		return doubleRange(ar, s, e, st, dst)
	}
	if !stepped {
		return dst, false
	}
	return longRange(ar, start.IntCast(), end.IntCast(), st, dst)
}

func (r rangeArgs) call(ar *types.Arena, dst []types.Type) ([]types.Type, bool) {
	start, end := r.start, r.end
	st, ok := rangeStepOf(r.step)
	if !ok {
		return dst, false
	}
	s, ok := rangeBoundOf(start)
	if !ok {
		return dst, false
	}
	e, ok := rangeBoundOf(end)
	if !ok {
		return dst, false
	}
	if s.input >= rangeCharacter || e.input >= rangeCharacter {
		switch {
		case s.input < rangeCharacter:
			e.input = rangeLong
		case e.input < rangeCharacter:
			s.input = rangeLong
		case st.fraction:
			s.input, e.input = rangeLong, rangeLong
		default:
			return characterRange(ar, leadingByte(start), leadingByte(end), st, dst)
		}
	}
	if s.input == rangeDouble || e.input == rangeDouble || st.fraction {
		return doubleRange(ar, s.double, e.double, st, dst)
	}
	return longRange(ar, s.long, e.long, st, dst)
}

func rangeStepOf(step types.Type) (rangeStep, bool) {
	if step.Kind() == types.KindIntLit {
		v := step.IntValue()
		if v == math.MinInt64 {
			return rangeStep{}, false
		}
		s := rangeStep{long: v, negative: v < 0}
		if s.negative {
			s.long = -v
		}
		s.double = float64(s.long)
		return s, s.long != 0
	}
	d := step.FloatValue()
	if math.IsInf(d, 0) || math.IsNaN(d) {
		return rangeStep{}, false
	}
	s := rangeStep{double: d, negative: d < 0}
	if s.negative {
		s.double = -d
	}
	if s.double >= rangeIntegerStepLimit {
		s.fraction = true
	} else {
		s.long = int64(s.double)
		s.fraction = float64(s.long) != s.double
	}
	return s, s.double != 0
}

func rangeBoundOf(bound types.Type) (rangeBound, bool) {
	switch bound.Kind() {
	case types.KindIntLit:
		v := bound.IntValue()
		return rangeBound{input: rangeLong, long: v, double: float64(v)}, true
	case types.KindFloatLit:
		return finiteBound(bound.FloatValue())
	}
	text, _ := bound.StringValue()
	if text == token.TextNone {
		return rangeBound{input: rangeLong}, true
	}
	n, ok := numericValue(text)
	switch {
	case !ok:
		return rangeBound{input: rangeCharacter}, true
	case n.input == rangeDouble:
		return finiteBound(n.double)
	case len(text) == 1:
		n.input = rangeDigit
	}
	return n, true
}

func finiteBound(v float64) (rangeBound, bool) {
	return rangeBound{input: rangeDouble, double: v}, !math.IsInf(v, 0) && !math.IsNaN(v)
}

func numericValue(text string) (rangeBound, bool) {
	if !lexer.IsNumeric(text) {
		return rangeBound{}, false
	}
	text = lexer.TrimNumericSpace(text)
	if v, err := strconv.ParseInt(text, 10, 64); err == nil {
		return rangeBound{input: rangeLong, long: v, double: float64(v)}, true
	}
	v, err := strconv.ParseFloat(text, 64)
	return rangeBound{input: rangeDouble, double: v}, err == nil || errors.Is(err, strconv.ErrRange)
}

func leadingByte(t types.Type) byte {
	text, _ := t.StringValue()
	return text[0]
}

func characterRange(ar *types.Arena, low, high byte, st rangeStep, dst []types.Type) ([]types.Type, bool) {
	lo, hi := int64(low), int64(high)
	switch {
	case lo > hi:
		if lo-hi < st.long {
			return dst, false
		}
		for v := lo; v >= hi; v -= st.long {
			dst = append(dst, ar.StringLit(string([]byte{byte(v)})))
			if v-st.long < 0 {
				break
			}
		}
	case hi > lo:
		if st.negative || hi-lo < st.long {
			return dst, false
		}
		for v := lo; v <= hi; v += st.long {
			dst = append(dst, ar.StringLit(string([]byte{byte(v)})))
			if v+st.long > math.MaxUint8 {
				break
			}
		}
	default:
		dst = append(dst, ar.StringLit(string([]byte{low})))
	}
	return dst, true
}

func doubleRange(ar *types.Arena, start, end float64, st rangeStep, dst []types.Type) ([]types.Type, bool) {
	switch {
	case start > end:
		if start-end < st.double {
			return dst, false
		}
		size := uint32(math.Round((start-end)/st.double + 1))
		for i, v := uint32(0), start; i < size && v >= end; i, v = i+1, start-float64(i+1)*st.double {
			dst = append(dst, ar.FloatLit(v))
		}
	case end > start:
		if st.negative || end-start < st.double {
			return dst, false
		}
		size := uint32(math.Round((end-start)/st.double + 1))
		for i, v := uint32(0), start; i < size && v <= end; i, v = i+1, start+float64(i+1)*st.double {
			dst = append(dst, ar.FloatLit(v))
		}
	default:
		dst = append(dst, ar.FloatLit(start))
	}
	return dst, true
}

func longRange(ar *types.Arena, start, end int64, st rangeStep, dst []types.Type) ([]types.Type, bool) {
	step := uint64(st.long)
	switch {
	case start > end:
		span := uint64(start) - uint64(end)
		if span < step {
			return dst, false
		}
		for i := range span/step + 1 {
			dst = append(dst, ar.IntLit(int64(uint64(start)-i*step)))
		}
	case end > start:
		span := uint64(end) - uint64(start)
		if st.negative || span < step {
			return dst, false
		}
		for i := range span/step + 1 {
			dst = append(dst, ar.IntLit(int64(uint64(start)+i*step)))
		}
	default:
		dst = append(dst, ar.IntLit(start))
	}
	return dst, true
}

func rangeNumber(t types.Type) float64 {
	switch t.Kind() {
	case types.KindIntLit:
		return float64(t.IntValue())
	case types.KindFloatLit:
		return t.FloatValue()
	}
	text, _ := t.StringValue()
	n, _ := numericValue(text)
	return n.double
}

func (r rangeArgs) characters() bool { return nonNumericText(r.start) && nonNumericText(r.end) }

func nonNumericText(t types.Type) bool {
	text, ok := t.StringValue()
	return ok && !lexer.IsNumeric(text)
}

func numericText(t types.Type) bool {
	text, ok := t.StringValue()
	return ok && lexer.IsNumeric(text)
}

func (r rangeArgs) length() (float64, bool) {
	if r.characters() {
		return 0, false
	}
	stride := math.Abs(rangeNumber(r.step))
	if stride == 0 {
		return 0, false
	}
	length := math.Abs(rangeNumber(r.end)-rangeNumber(r.start)) / stride
	if math.IsInf(length, 0) || math.IsNaN(length) {
		return 0, false
	}
	return math.Floor(length) + 1, true
}

func (a *Analyzer) rangeMightThrow(r rangeArgs) bool {
	length, ok := r.length()
	switch {
	case !ok && !r.characters(), ok && length >= rangeSizeLimit:
		return true
	}
	runtime := rangeUndecided
	if !ok || length <= arrayCountLimit {
		mark := len(a.typeBuf)
		values, accepted := r.callIn(a.cb.Version(), a.arena, a.typeBuf)
		a.typeBuf = values[:mark]
		runtime = rangeAccepted
		if !accepted {
			runtime = rangeRejected
		}
	}
	return r.rejects(a.cb.Version(), runtime) != rangeAccepted
}

func (r rangeArgs) rejects(version token.Version, runtime rangeVerdict) rangeVerdict {
	if version < token.PHP83 {
		return r.rejectsBefore83()
	}
	d := rangeNumber(r.step)
	switch {
	case math.IsInf(d, 0), math.IsNaN(d), d == 0, r.step.Kind() == types.KindIntLit && r.step.IntValue() == math.MinInt64:
		return rangeRejected
	case r.negativeStepOnIncreasing():
		return rangeRejected
	case runtime != rangeUndecided:
		return runtime
	case imprecise(r.start), imprecise(r.end), imprecise(r.step):
		return rangeUndecided
	}
	return r.rejectsBefore83()
}

func (r rangeArgs) rejectsBefore83() rangeVerdict {
	start, end, step := r.start, r.end, r.step
	_, startText := start.StringValue()
	_, endText := end.StringValue()
	if startText || endText {
		return rangeUndecided
	}
	if isIntLit(start) && isIntLit(end) && isIntLit(step) && (beyondPrecise(start) || beyondPrecise(end) || beyondPrecise(step)) {
		return rangeUndecided
	}
	s, e, d := rangeNumber(start), rangeNumber(end), math.Abs(rangeNumber(step))
	switch {
	case math.IsInf(s, 0), math.IsNaN(s), math.IsInf(e, 0), math.IsNaN(e), math.IsNaN(d), s == e:
		return rangeUndecided
	case d == 0, math.Abs(e-s) < d:
		return rangeRejected
	}
	return rangeAccepted
}

func (r rangeArgs) negativeStepOnIncreasing() bool {
	if rangeNumber(r.step) >= 0 {
		return false
	}
	if !floatStep(r.step) && character(r.start) && character(r.end) {
		return leadingByte(r.start) < leadingByte(r.end)
	}
	return rangeNumber(r.start) < rangeNumber(r.end)
}

func floatStep(step types.Type) bool {
	if step.Kind() != types.KindFloatLit {
		return false
	}
	d := step.FloatValue()
	return math.Floor(d) != d || math.Abs(d) >= rangeIntegerStepLimit
}

func character(t types.Type) bool {
	text, ok := t.StringValue()
	return ok && text != token.TextNone && (len(text) == 1 || !lexer.IsNumeric(text))
}

func imprecise(t types.Type) bool {
	_, text := t.StringValue()
	return !text && beyondPrecise(t)
}

func beyondPrecise(t types.Type) bool {
	if t.Kind() == types.KindIntLit {
		v := t.IntValue()
		return v < -types.PreciseIntLimit || v > types.PreciseIntLimit
	}
	return math.Abs(rangeNumber(t)) > types.PreciseIntLimit
}
