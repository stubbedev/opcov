package consteval

import (
	"iter"
	"math"
	"path"
	"slices"
	"strconv"

	"github.com/stubbedev/phpkit/token"
)

type Kind uint8

const (
	Null Kind = iota
	Bool
	Int
	String
	Path
	ThisFile
	Composite
	Array
	Float
	Unknown
	numKinds
)

const (
	maxText   = 1 << 18
	maxWeight = 1 << 15
)

const (
	pathName      = "path"
	thisFileName  = "this file"
	compositeName = "composite"
	unknownName   = "unknown"
)

var kindNames = [numKinds]string{
	Null: token.TextNull, Bool: token.TextBool, Int: token.TextInt, String: token.TextString, Path: pathName, ThisFile: thisFileName,
	Composite: compositeName, Array: token.TextArray, Float: token.TextFloat, Unknown: unknownName,
}

func (k Kind) String() string { return kindNames[k] }

// Value is what an expression is worth, as far as it is known: of the Kind Unknown where it is
// not. The zero Value is null.
type Value struct {
	kind    Kind
	partial bool
	weight  uint32
	text    string
	num     int64
	items   []Item
	parts   *[]Part
}

type Item struct {
	Key   Value
	Value Value
}

// Kind tells which of the other methods has the value.
func (v Value) Kind() Kind { return v.kind }

func (v Value) Text() (string, bool) { return v.text, v.kind == String }

// Path gives a path relative to the directory of the file, as __DIR__ . '/x' makes.
func (v Value) Path() (string, bool) { return path.Clean(v.text), v.kind == Path }

func (v Value) Int() (int64, bool) { return v.num, v.kind == Int }

func (v Value) Bool() (bool, bool) { return v.num != 0, v.kind == Bool }

func (v Value) Float() (float64, bool) { return math.Float64frombits(uint64(v.num)), v.kind == Float }

// Items gives the items of an array in order.
func (v Value) Items() Items { return Items{v.items} }

// Items are the items of an array in order.
type Items struct{ items []Item }

func (l Items) Len() int { return len(l.items) }

func (l Items) At(i int) Item { return l.items[i] }

func (l Items) All() iter.Seq2[int, Item] { return slices.All(l.items) }

// Complete tells whether an array has no items but those of Items.
func (v Value) Complete() bool {
	if v.partial {
		return false
	}
	for _, item := range v.items {
		if item.Key.kind == Unknown {
			return false
		}
	}
	return true
}

// Known tells whether nothing in the value is unknown.
func (v Value) Known() bool {
	if v.kind == Unknown || !v.Complete() {
		return false
	}
	for _, item := range v.items {
		if !item.Value.Known() {
			return false
		}
	}
	return true
}

func (v Value) determinate() bool {
	switch v.kind {
	case Unknown, Path, ThisFile, Composite:
		return false
	}
	return true
}

// Lookup gives the item of an array under a key, which may be the text of a number.
func (v Value) Lookup(key string) (Value, bool) { return v.item(arrayKey(StringValue(key))) }

type itemKey struct {
	kind Kind
	text string
	num  int64
}

func (v Value) key() itemKey { return itemKey{v.kind, v.text, v.num} }

func sameKey(a, b Value) bool { return a.kind == b.kind && a.num == b.num && a.text == b.text }

func StringValue(s string) Value { return Value{kind: String, text: s} }

func IntValue(n int64) Value { return Value{kind: Int, num: n} }

func BoolValue(b bool) Value {
	if b {
		return Value{kind: Bool, num: 1}
	}
	return Value{kind: Bool}
}

func FloatValue(f float64) Value { return Value{kind: Float, num: int64(math.Float64bits(f))} }

func (v Value) entryWeight() int { return int(v.weight) + 1 }

func arrayValue(items []Item, partial bool) Value {
	weight := 0
	for _, item := range items {
		weight += item.Value.entryWeight()
	}
	if weight > math.MaxUint32 {
		return UnknownValue()
	}
	return Value{kind: Array, partial: partial, weight: uint32(weight), items: items}
}

func pathValue(p string) Value { return Value{kind: Path, text: p} }

func (v Value) concatText() (string, bool) {
	switch v.kind {
	case Null:
		return token.TextNone, true
	case Bool:
		if v.num != 0 {
			return trueText, true
		}
		return token.TextNone, true
	case Int:
		return strconv.FormatInt(v.num, decimal), true
	case Float:
		f, _ := v.Float()
		return floatText(f), true
	case String:
		return v.text, true
	}
	return token.TextNone, false
}

func arrayKey(k Value) Value {
	switch k.kind {
	case Null:
		return StringValue(token.TextNone)
	case Bool:
		return IntValue(k.num)
	case Float:
		f, _ := k.Float()
		return IntValue(int64(f))
	case String:
		if n, ok := canonicalInt(k.text); ok {
			return IntValue(n)
		}
	}
	return k
}

func canonicalInt(s string) (int64, bool) {
	digits := s
	if digits != token.TextNone && digits[0] == token.CharMinus {
		digits = digits[1:]
	}
	if digits == token.TextNone || (digits[0] == token.CharDigitZero && len(s) > 1) {
		return 0, false
	}
	for i := range len(digits) {
		if !token.IsDigit(digits[i]) {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s, decimal, 64)
	return n, err == nil
}
