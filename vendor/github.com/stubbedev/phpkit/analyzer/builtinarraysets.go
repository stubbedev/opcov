package analyzer

import (
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const comparedItemsLimit = 4096

type comparedArrays struct {
	keys, values, intersects bool
}

func (o comparedArrays) returns(c Call) (types.Type, bool) {
	if shape, ok := o.shape(c); ok {
		return shape, true
	}
	return arrayKeptFirst(c)
}

func (o comparedArrays) shape(c Call) (types.Type, bool) {
	if len(c.Args) < 2 || spreads(c.args) {
		return types.Type{}, false
	}
	given := c.Args[0]
	if given.Kind() != types.KindShape || given.Unsealed() {
		return types.Type{}, false
	}
	compared := 0
	for i, other := range c.Args[1:] {
		if t, ok := c.arg(i + 1); !ok || !c.from.allOf(t, isArray) {
			return types.Type{}, false
		}
		compared += given.Len() * max(other.Len(), 1)
	}
	if compared > comparedItemsLimit {
		return types.Type{}, false
	}
	a := c.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	changed := false
	for item := range given.Elems() {
		kept := o.keeps(c, item)
		if kept == trinaryNo {
			changed = true
			continue
		}
		if kept == trinaryMaybe && !item.Optional() {
			changed = true
			item = c.Arena.ShapeItem(item.Key(), item.Value(), true)
		}
		a.typeBuf = append(a.typeBuf, item)
	}
	if !changed {
		return given, true
	}
	return c.Arena.Shape(types.ShapeSpec{Items: a.typeBuf[mark:], UnorderedKeys: !given.KeyOrderKnown()}), true
}

func (o comparedArrays) keeps(c Call, item types.Type) trinary {
	kept := trinaryYes
	for _, other := range c.Args[1:] {
		held := o.holds(c, other, item)
		if !o.intersects {
			held = held.not()
		}
		kept = min(kept, held)
	}
	return kept
}

func (o comparedArrays) holds(c Call, other, item types.Type) trinary {
	if other.Kind() != types.KindShape {
		key, value := c.from.keyValue(other)
		return min(o.same(item, key, value), trinaryMaybe)
	}
	held := trinaryNo
	for candidate := range other.Elems() {
		same := o.same(item, candidate.Key(), candidate.Value())
		if candidate.Optional() {
			same = min(same, trinaryMaybe)
		}
		held = max(held, same)
	}
	if !other.Unsealed() {
		return held
	}
	return max(held, min(o.same(item, other.Key(), other.Value()), trinaryMaybe))
}

func (o comparedArrays) same(item, key, value types.Type) trinary {
	same := trinaryYes
	if o.keys {
		same = sameText(item.Key(), key)
	}
	if o.values {
		same = min(same, sameText(item.Value(), value))
	}
	return same
}

func sameText(x, y types.Type) trinary {
	if x.IsNil() || y.IsNil() {
		return trinaryMaybe
	}
	equal, differ := false, false
	for left := range x.Atoms() {
		for right := range y.Atoms() {
			l, okLeft := literalText(left)
			r, okRight := literalText(right)
			if !okLeft || !okRight {
				return trinaryMaybe
			}
			equal = equal || l == r
			differ = differ || l != r
		}
	}
	switch {
	case !equal:
		return trinaryNo
	case differ:
		return trinaryMaybe
	}
	return trinaryYes
}

func literalText(t types.Type) (string, bool) {
	value, ok := t.ScalarValue()
	if !ok || isFloat(t) && t.FloatValue() == 0 {
		return token.TextNone, false
	}
	return value.StringCast()
}
