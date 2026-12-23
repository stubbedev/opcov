package evaluate

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/types"
)

const (
	alternatives = 64
	mostChosen   = 1 << 10
	mostHeld     = 1 << 16
)

type Kind uint8

const (
	Null Kind = iota
	Bool
	Int
	Text
	Array
	Object
	Dispatcher
	Closure
	Method
	Function
	Unknown
)

type KeyKind uint8

const (
	IntKey KeyKind = iota
	TextKey
	UnknownKey
)

type Key struct {
	Kind KeyKind
	Int  int64
	Text string
}

type Entry struct {
	Key   Key
	Value Possible
}

type Value struct {
	Kind    Kind
	Int     int64
	Text    string
	Class   string
	Method  string
	Events  []string
	Entries []Entry
	id      string
	size    int
	chosen  int
}

func (v Value) identified() Value {
	var b strings.Builder
	b.WriteByte(byte('a' + v.Kind))
	b.WriteString(strconv.FormatInt(v.Int, 10))
	for _, text := range append([]string{v.Text, v.Class, v.Method}, v.Events...) {
		b.WriteString(strconv.Quote(text))
	}
	for _, entry := range v.Entries {
		b.WriteByte('[')
		b.WriteByte(byte('0' + entry.Key.Kind))
		b.WriteString(strconv.FormatInt(entry.Key.Int, 10))
		b.WriteString(strconv.Quote(entry.Key.Text))
		for _, value := range entry.Value.values {
			b.WriteString(value.id)
		}
		b.WriteByte(']')
	}
	v.id = b.String()
	return v
}

type Possible struct{ values []Value }

func Of(v Value) Possible {
	v.size, v.chosen = 1, 0
	for _, entry := range v.Entries {
		v.size += 1 + entry.Value.size()
		v.chosen += entry.Value.chosen()
	}
	if v.size > mostHeld || v.chosen > mostChosen {
		return unknown
	}
	return Possible{values: []Value{v.identified()}}
}

func (p Possible) size() int {
	size := 0
	for _, v := range p.values {
		size += v.size
	}
	return size
}

func (p Possible) chosen() int {
	if len(p.values) == 1 {
		return p.values[0].chosen
	}
	return p.size()
}

func TextOf(text string) Possible { return Of(Value{Kind: Text, Text: text}) }

func ObjectOf(class string) Possible { return Of(Value{Kind: Object, Class: class}) }

func arrayOf(entries []Entry) Possible { return Of(Value{Kind: Array, Entries: entries}) }

func boolOf(set bool) Possible {
	v := Value{Kind: Bool}
	if set {
		v.Int = 1
	}
	return Of(v)
}

var (
	unknown    = Possible{values: []Value{Value{Kind: Unknown, size: 1}.identified()}}
	null       = Of(Value{Kind: Null})
	dispatcher = Of(Value{Kind: Dispatcher})
)

func UnknownValue() Possible { return unknown }

func DispatcherValue() Possible { return dispatcher }

func (p Possible) Values() []Value { return p.values }

func (p Possible) IsEmpty() bool { return len(p.values) == 0 }

func (p Possible) Has(kind Kind) bool {
	return slices.ContainsFunc(p.values, func(v Value) bool { return v.Kind == kind })
}

func (p Possible) HasBool(set bool) bool {
	return slices.ContainsFunc(p.values, func(v Value) bool { return v.Kind == Bool && (v.Int == 1) == set })
}

func (p Possible) id() string {
	var b strings.Builder
	for _, v := range p.values {
		b.WriteString(v.id)
	}
	return b.String()
}

func (p Possible) equals(other Possible) bool {
	return slices.EqualFunc(p.values, other.values, func(a, b Value) bool { return a.id == b.id })
}

func (p Possible) Or(other Possible) Possible {
	either := p.union(other)
	if either.fits() {
		return either
	}
	if known := unknown.union(either.collapsed()); known.fits() {
		return known
	}
	return unknown
}

func (p Possible) union(other Possible) Possible {
	switch {
	case p.IsEmpty():
		return other
	case other.IsEmpty() || p.equals(other):
		return p
	}
	values := slices.Concat(p.values, other.values)
	slices.SortFunc(values, func(a, b Value) int { return cmp.Compare(a.id, b.id) })
	return Possible{values: slices.CompactFunc(values, func(a, b Value) bool { return a.id == b.id })}
}

func (p Possible) fits() bool { return len(p.values) <= alternatives && p.chosen() <= mostChosen }

func (p Possible) collapsed() Possible {
	var entries []Entry
	for _, v := range p.values {
		for _, entry := range v.Entries {
			entries = inserted(entries, entry.Key, entry.Value)
		}
	}
	return p.without(Array).union(arrayOf(entries))
}

func (p Possible) mapped(apply func(Value) Possible) Possible {
	var found Possible
	for _, v := range p.values {
		found = found.Or(apply(v))
	}
	return found
}

func (p Possible) without(kind Kind) Possible {
	return Possible{values: slices.DeleteFunc(slices.Clone(p.values), func(v Value) bool { return v.Kind == kind })}
}

func inserted(entries []Entry, key Key, value Possible) []Entry {
	next := slices.Clone(entries)
	if at := slices.IndexFunc(next, func(e Entry) bool { return e.Key == key }); at >= 0 {
		next[at].Value = next[at].Value.Or(value)
		return next
	}
	return append(next, Entry{Key: key, Value: value})
}

func pushed(entries []Entry, value Possible) []Entry {
	return inserted(entries, nextKey(entries), value)
}

func nextKey(entries []Entry) Key {
	next := int64(0)
	for _, e := range entries {
		if e.Key.Kind == IntKey && e.Key.Int >= next && e.Key.Int < math.MaxInt64 {
			next = e.Key.Int + 1
		}
	}
	return Key{Int: next}
}

func textKey(text string) Key {
	if index, err := strconv.ParseInt(text, 10, 64); err == nil && strconv.FormatInt(index, 10) == text {
		return Key{Int: index}
	}
	return Key{Kind: TextKey, Text: text}
}

func (v Value) key() Key {
	switch v.Kind {
	case Int, Bool:
		return Key{Int: v.Int}
	case Text:
		return textKey(v.Text)
	case Null:
		return Key{Kind: TextKey}
	}
	return Key{Kind: UnknownKey}
}

func (k Key) Value() Possible {
	switch k.Kind {
	case IntKey:
		return Of(Value{Kind: Int, Int: k.Int})
	case TextKey:
		return TextOf(k.Text)
	}
	return unknown
}

func (p Possible) at(index Possible) Possible {
	return p.mapped(func(v Value) Possible {
		switch v.Kind {
		case Null:
			return null
		case Array:
			return index.mapped(func(i Value) Possible { return v.Element(i.key()) })
		}
		return unknown
	})
}

func (v Value) Element(key Key) Possible {
	var found Possible
	for _, e := range v.Entries {
		if key.Kind == UnknownKey || e.Key.Kind == UnknownKey || e.Key == key {
			found = found.Or(e.Value)
		}
	}
	if found.IsEmpty() {
		return null
	}
	return found
}

type place []*Possible

func placed(entries []Entry, path place, value Possible) []Entry {
	first, rest := path[0], path[1:]
	keys := []Key{nextKey(entries)}
	if first != nil {
		keys = keys[:0]
		for _, v := range first.values {
			keys = append(keys, v.key())
		}
	}
	for _, key := range keys {
		written := value
		if len(rest) > 0 {
			var existing Possible
			if at := slices.IndexFunc(entries, func(e Entry) bool { return e.Key == key }); at >= 0 {
				existing = entries[at].Value
			}
			written = existing.placing(rest, value)
		}
		entries = written.replacing(entries, key, len(keys) == 1 && key.Kind != UnknownKey)
	}
	return entries
}

func (p Possible) replacing(entries []Entry, key Key, always bool) []Entry {
	if always {
		entries = slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return e.Key == key })
	}
	return inserted(entries, key, p)
}

func (p Possible) placing(path place, value Possible) Possible {
	written := p.mapped(func(v Value) Possible {
		if v.Kind != Array {
			return Of(v)
		}
		return arrayOf(placed(v.Entries, path, value))
	})
	if !written.Has(Array) {
		written = written.without(Null).Or(arrayOf(placed(nil, path, value)))
	}
	return written
}

type numbering uint8

const (
	renumbered numbering = iota
	keepsKeys
)

func merged(arrays []Possible, n numbering) Possible {
	result := arrayOf(nil)
	for _, array := range arrays {
		result = result.mapped(func(left Value) Possible {
			if left.Kind != Array {
				return unknown
			}
			return array.mapped(func(right Value) Possible {
				switch right.Kind {
				case Null:
					return Of(left)
				case Array:
					return arrayOf(combined(left.Entries, right.Entries, n))
				}
				return unknown
			})
		})
	}
	return result
}

func combined(entries, added []Entry, n numbering) []Entry {
	for _, e := range added {
		if e.Key.Kind == IntKey && n == renumbered {
			entries = pushed(entries, e.Value)
		} else {
			entries = inserted(entries, e.Key, e.Value)
		}
	}
	return entries
}

func (v Value) spelled() (string, bool) {
	switch v.Kind {
	case Text:
		return v.Text, true
	case Int:
		return strconv.FormatInt(v.Int, 10), true
	case Null:
		return "", true
	case Bool:
		return strings.Repeat("1", int(v.Int)), true
	}
	return "", false
}

func concatenated(left, right Possible) Possible {
	return left.mapped(func(l Value) Possible {
		return right.mapped(func(r Value) Possible {
			first, ok := l.spelled()
			second, known := r.spelled()
			if !ok || !known {
				return unknown
			}
			return TextOf(first + second)
		})
	})
}

func OfType(t types.Type) Possible {
	if t.IsNil() {
		return unknown
	}
	var found Possible
	for atom := range t.Atoms() {
		found = found.Or(ofAtom(atom))
	}
	return found
}

func ofAtom(t types.Type) Possible {
	switch t.Kind() {
	case types.KindNull, types.KindVoid:
		return null
	case types.KindNever:
		return Possible{}
	case types.KindTrue, types.KindFalse:
		return boolOf(t.Kind() == types.KindTrue)
	case types.KindBool:
		return boolOf(true).Or(boolOf(false))
	case types.KindIntLit:
		return Of(Value{Kind: Int, Int: t.IntValue()})
	case types.KindStringLit:
		return TextOf(t.Literal())
	case types.KindClassStringLit:
		return TextOf(t.Class())
	case types.KindNamed:
		return ObjectOf(t.Class())
	case types.KindShape:
		var entries []Entry
		for item := range t.Elems() {
			value := OfType(item.Value())
			for _, key := range OfType(item.Key()).values {
				entries = inserted(entries, key.key(), value)
			}
		}
		return arrayOf(entries)
	case types.KindList:
		return arrayOf([]Entry{{Key: Key{Kind: UnknownKey}, Value: OfType(t.Value())}})
	case types.KindArray:
		var entries []Entry
		value := OfType(t.Value())
		for _, key := range OfType(t.Key()).values {
			entries = inserted(entries, key.key(), value)
		}
		return arrayOf(entries)
	}
	return unknown
}

type variable struct {
	name     string
	property bool
}

type state struct {
	values map[variable]Possible
	ended  bool
}

func (s *state) fork() *state { return &state{values: maps.Clone(s.values), ended: s.ended} }

func (s *state) equals(other *state) bool {
	return maps.EqualFunc(s.values, other.values, Possible.equals)
}

func (s *state) properties() map[string]Possible {
	found := map[string]Possible{}
	for at, value := range s.values {
		if at.property {
			found[at.name] = value
		}
	}
	return found
}
