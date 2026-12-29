package consteval

import (
	"math"
	"slices"

	"github.com/stubbedev/phpkit/token"
)

const (
	scannedItems = 32
	noSlot       = -1
)

// IndexRule tells which key an item without one gets after a negative one: 0 before PHP 8.0, and
// the next one since.
type IndexRule uint8

const (
	IndexRuleUnknown IndexRule = iota
	IndexRuleFromZero
	IndexRuleAfterLargest
)

// IndexRuleFor gives the key that an item without one gets in a version of PHP.
func IndexRuleFor(v token.Version) IndexRule {
	if v < token.PHP80 {
		return IndexRuleFromZero
	}
	return IndexRuleAfterLargest
}

// ArrayBuilder makes an array as PHP does: with its keys normalized, and numbers for items that
// have none.
type ArrayBuilder struct {
	items         []Item
	index         map[itemKey]int
	partial       bool
	unknown       bool
	rule          IndexRule
	hasIntKey     bool
	largestIntKey int64
	undecided     bool
	shared        bool
}

// NewArrayBuilder makes an empty array with room for size items.
func NewArrayBuilder(size int, rule IndexRule) ArrayBuilder {
	return ArrayBuilder{items: make([]Item, 0, size), rule: rule}
}

// NewArrayBuilderFrom starts from the items of v. Null counts as empty, and anything else as
// an array of unknown items.
func NewArrayBuilderFrom(v Value, rule IndexRule) ArrayBuilder {
	if v.kind == Null {
		return NewArrayBuilder(0, rule)
	}
	if v.kind != Array {
		return ArrayBuilder{partial: true, rule: rule}
	}
	b := ArrayBuilder{items: slices.Clone(v.items), partial: v.partial, rule: rule}
	for _, item := range v.items {
		b.unknown = b.unknown || item.Key.kind == Unknown
		b.noteKey(item.Key)
	}
	if len(b.items) > scannedItems {
		b.indexItems()
	}
	return b
}

func (b *ArrayBuilder) noteKey(key Value) {
	if key.kind == Int && (!b.hasIntKey || key.num > b.largestIntKey) {
		b.hasIntKey, b.largestIntKey = true, key.num
	}
}

func (b *ArrayBuilder) nextIndex() (int64, bool) {
	switch {
	case !b.hasIntKey:
		return 0, true
	case b.largestIntKey == math.MaxInt64:
		return 0, false
	case b.largestIntKey+1 >= 0 || b.rule == IndexRuleAfterLargest:
		return b.largestIntKey + 1, true
	case b.rule == IndexRuleFromZero:
		return 0, true
	}
	b.undecided = true
	return 0, false
}

func (b *ArrayBuilder) certain() bool { return !b.partial && !b.unknown }

func (b *ArrayBuilder) find(key Value) (int, bool) {
	if b.index != nil {
		i, ok := b.index[key.key()]
		return i, ok
	}
	for i := range b.items {
		if sameKey(b.items[i].Key, key) {
			return i, true
		}
	}
	return 0, false
}

func (b *ArrayBuilder) own() {
	if b.shared {
		b.items, b.shared = slices.Clone(b.items), false
	}
}

func (b *ArrayBuilder) place(key Value) int {
	b.own()
	b.noteKey(key)
	if i, ok := b.find(key); ok {
		return i
	}
	b.items = append(b.items, Item{Key: key})
	switch {
	case b.index != nil:
		b.index[key.key()] = len(b.items) - 1
	case len(b.items) > scannedItems:
		b.indexItems()
	}
	return len(b.items) - 1
}

func (b *ArrayBuilder) indexItems() {
	b.index = make(map[itemKey]int, cap(b.items))
	for i, item := range b.items {
		if item.Key.kind != Unknown {
			b.index[item.Key.key()] = i
		}
	}
}

func (b *ArrayBuilder) set(key, value Value) { b.items[b.place(key)].Value = value }

func (b *ArrayBuilder) placeUnknown() int {
	b.own()
	b.items = append(b.items, Item{Key: Value{kind: Unknown}})
	b.unknown = true
	return len(b.items) - 1
}

func (b *ArrayBuilder) nextSlot() int {
	if !b.certain() {
		return b.placeUnknown()
	}
	next, ok := b.nextIndex()
	if !ok {
		return b.placeUnknown()
	}
	return b.place(IntValue(next))
}

func (b *ArrayBuilder) slot(key Value) int {
	if key.kind == Unknown {
		return b.placeUnknown()
	}
	key = arrayKey(key)
	if key.kind != Int && key.kind != String {
		b.partial = true
		return noSlot
	}
	return b.place(key)
}

// Push adds an item without a key, as $array[] does.
func (b *ArrayBuilder) Push(value Value) { b.items[b.nextSlot()].Value = value }

func (b *ArrayBuilder) pushUnknown(value Value) { b.items[b.placeUnknown()].Value = value }

// Set gives the item at key a value.
func (b *ArrayBuilder) Set(key, value Value) {
	if i := b.slot(key); i != noSlot {
		b.items[i].Value = value
	}
}

// Merge adds the items of an array as ... does in an array: text keys replace, numbers are
// counted on.
func (b *ArrayBuilder) Merge(from Value) {
	if from.kind != Array {
		b.partial = true
		return
	}
	b.partial = b.partial || from.partial
	for _, item := range from.items {
		switch item.Key.kind {
		case Unknown:
			b.pushUnknown(item.Value)
		case Int:
			b.Push(item.Value)
		default:
			b.set(item.Key, item.Value)
		}
	}
}

// Value gives the array built so far. The builder may go on.
func (b *ArrayBuilder) Value() Value {
	b.shared = true
	return arrayValue(b.items, b.partial)
}

func listValue(values ...Value) Value {
	b := NewArrayBuilder(len(values), IndexRuleUnknown)
	for _, v := range values {
		b.Push(v)
	}
	return b.Value()
}
