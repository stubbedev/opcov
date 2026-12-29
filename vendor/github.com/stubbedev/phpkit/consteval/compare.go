package consteval

import (
	"cmp"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

func identical(left, right Value) (bool, bool) {
	if !left.determinate() || !right.determinate() {
		return false, false
	}
	if left.kind != right.kind {
		return false, true
	}
	switch left.kind {
	case Array:
		return identicalArrays(left, right)
	case Float:
		l, _ := left.Float()
		r, _ := right.Float()
		return l == r, true
	}
	return left.text == right.text && left.num == right.num, true
}

func identicalArrays(left, right Value) (bool, bool) {
	if !left.Complete() || !right.Complete() {
		return false, false
	}
	if len(left.items) != len(right.items) {
		return false, true
	}
	for i, item := range left.items {
		if !sameKey(item.Key, right.items[i].Key) {
			return false, true
		}
		if same, known := identical(item.Value, right.items[i].Value); !known || !same {
			return same, known
		}
	}
	return true, true
}

// LooselyEqual compares as == does, and tells whether the result is known.
func LooselyEqual(left, right Value) (bool, bool) {
	if !left.determinate() || !right.determinate() {
		return false, false
	}
	switch leftArray, rightArray := left.kind == Array, right.kind == Array; {
	case leftArray && rightArray:
		return looseArraysEqual(left, right)
	case leftArray || rightArray:
		return looseArrayScalarEqual(left, right)
	}
	order, known := LooseOrder(left, right)
	return order == 0, known
}

func looseArrayScalarEqual(left, right Value) (bool, bool) {
	l, leftKnown := left.BoolCast()
	r, rightKnown := right.BoolCast()
	if !leftKnown || !rightKnown {
		return false, false
	}
	return boolOrNull(left, right) && l == r, true
}

func boolOrNull(values ...Value) bool {
	for _, v := range values {
		if v.kind == Null || v.kind == Bool {
			return true
		}
	}
	return false
}

func looseArraysEqual(left, right Value) (bool, bool) {
	if !left.Complete() || !right.Complete() {
		return false, false
	}
	if len(left.items) != len(right.items) {
		return false, true
	}
	for _, item := range left.items {
		other, found := right.item(item.Key)
		if !found {
			return false, true
		}
		if same, known := LooselyEqual(item.Value, other); !known || !same {
			return same, known
		}
	}
	return true, true
}

func (v Value) item(key Value) (Value, bool) {
	for _, item := range v.items {
		if sameKey(item.Key, key) {
			return item.Value, true
		}
	}
	return Value{}, false
}

// LooseOrder compares as <=> does, and tells whether the result is known.
func LooseOrder(left, right Value) (int, bool) {
	if !left.scalar() || !right.scalar() {
		return 0, false
	}
	if left.kind == String && right.kind != Bool {
		return stringCompare(left.text, right), true
	}
	if right.kind == String && left.kind != Bool {
		return -stringCompare(right.text, left), true
	}
	if boolOrNull(left, right) {
		l, _ := left.BoolCast()
		r, _ := right.BoolCast()
		return boolCompare(l, r), true
	}
	return cmp.Compare(left.FloatCast(), right.FloatCast()), true
}

func stringCompare(text string, other Value) int {
	if other.kind == Null {
		return strings.Compare(text, token.TextNone)
	}
	num, numeric := NumericString(text)
	if other.kind != String {
		if numeric {
			return cmp.Compare(num.FloatCast(), other.FloatCast())
		}
		s, _ := other.StringCast()
		return strings.Compare(text, s)
	}
	if otherNum, otherNumeric := NumericString(other.text); numeric && otherNumeric {
		return cmp.Compare(num.FloatCast(), otherNum.FloatCast())
	}
	return strings.Compare(text, other.text)
}

func boolCompare(left, right bool) int {
	switch {
	case left == right:
		return 0
	case left:
		return 1
	}
	return -1
}
