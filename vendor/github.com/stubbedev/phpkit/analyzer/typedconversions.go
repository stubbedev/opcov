package analyzer

import (
	"iter"
	"math"

	"github.com/stubbedev/phpkit/types"
)

type convertibility uint8

const (
	neverConverts convertibility = iota
	maybeConverts
	alwaysConverts
)

type scalarTarget struct {
	declared func(types.Type) bool
	accepts  func(*Analyzer, types.Type) convertibility
	convert  func(*types.Arena, types.Type) types.Type
}

var scalarTargets = [...]scalarTarget{
	{isInt, integerFrom, (*types.Arena).ToInt},
	{isFloat, floatFrom, (*types.Arena).ToFloat},
	{isString, textFrom, func(ar *types.Arena, _ types.Type) types.Type { return ar.String(0) }},
	{func(t types.Type) bool { return t.Kind() == types.KindBool }, whenScalar, (*types.Arena).ToBool},
}

func whenScalar(_ *Analyzer, given types.Type) convertibility {
	if isScalar(given) {
		return alwaysConverts
	}
	return neverConverts
}

func integerFrom(_ *Analyzer, given types.Type) convertibility {
	switch {
	case isBoolean(given):
		return alwaysConverts
	case given.Kind() == types.KindFloatLit:
		f := given.FloatValue()
		switch {
		case math.IsNaN(f) || f < math.MinInt64 || f >= firstAboveIntegers:
			return neverConverts
		case math.Trunc(f) == f:
			return alwaysConverts
		}
		return maybeConverts
	case !isScalar(given) || nonNumericText(given):
		return neverConverts
	}
	return maybeConverts
}

func floatFrom(_ *Analyzer, given types.Type) convertibility {
	switch {
	case isInt(given) || isBoolean(given) || numericText(given):
		return alwaysConverts
	case !isScalar(given) || nonNumericText(given):
		return neverConverts
	}
	return maybeConverts
}

func textFrom(a *Analyzer, given types.Type) convertibility {
	if given.Kind() == types.KindNamed && a.convertible(given) {
		return alwaysConverts
	}
	return whenScalar(a, given)
}

func (a *Analyzer) keptAs(native, given types.Type) types.Type {
	if native.IsNil() || given.IsNil() {
		return given
	}
	native = a.expand(native)
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range given.Atoms() {
		before := len(a.typeBuf)
		if !isUnknown(atom) && !a.check.Contains(native, atom) {
			for converted := range a.conversions(native, atom) {
				a.typeBuf = append(a.typeBuf, converted)
			}
		}
		if len(a.typeBuf) == before {
			a.typeBuf = append(a.typeBuf, atom)
		}
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) conversions(native, given types.Type) iter.Seq[types.Type] {
	return func(yield func(types.Type) bool) {
		if a.strictTypes {
			if isInt(given) && a.anyOf(native, isFloat) {
				yield(a.arena.ToFloat(given))
			}
			return
		}
		for _, target := range scalarTargets {
			if !a.anyOf(native, target.declared) {
				continue
			}
			accepted := target.accepts(a, given)
			if accepted != neverConverts && !yield(target.convert(a.arena, given)) || accepted == alwaysConverts {
				return
			}
		}
	}
}
