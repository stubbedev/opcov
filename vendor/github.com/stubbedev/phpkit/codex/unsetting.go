package codex

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// PropertyMethods are those that PHP calls to read, write, test and unset a property that
// is not there.
var PropertyMethods = [...]string{token.TextGet, token.TextSet, token.TextIssetMethod, token.TextUnsetMethod}

type unsettingKey struct{}

func (unsettingKey) sameFrom(old, now source) bool {
	return len(old.aliases)+len(now.aliases) == 0 && slices.Equal(old.file.unsetFacts(), now.file.unsetFacts())
}

// unsetting holds the properties that any code unsets, and the lower-case names of the
// classes and traits that have one of PropertyMethods or are above one that does. Looked
// counts the names that were gone through to find them.
type unsetting struct {
	unset    map[string]struct{}
	accessed map[string]struct{}
	looked   int
}

// unsetAsk is a class that MayBeUnset was asked about with a property, or SubclassAccesses
// with token.TextNone.
type unsetAsk struct{ class, property string }

func (u unsetAsk) hash() ask {
	return ofUnset.of(ofClass.about(u.class)).member(symbols.Property, u.property)
}

func (u *unsetting) answer(ask unsetAsk) bool {
	if ask.property == token.TextNone {
		_, accessed := u.accessed[token.ToLowerASCII(ask.class)]
		return accessed
	}
	_, named := u.unset[ask.property]
	_, computed := u.unset[token.TextNone]
	return named || computed
}

// MayBeUnset tells whether any code may unset a property of the name, which the class has.
// Set and Remove name the class when they change that. What code says that is not read yet
// is not known.
func (c *Codebase) MayBeUnset(class, property string) bool {
	return c.askUnset(unsetAsk{class: class, property: property})
}

// SubclassAccesses tells whether the class or a subtype of it may have a method that PHP
// calls for a property that is not there. Set and Remove name the class when they change
// that.
func (c *Codebase) SubclassAccesses(class string) bool { return c.askUnset(unsetAsk{class: class}) }

func (c *Codebase) askUnset(ask unsetAsk) bool {
	if c.d.supplying {
		return true
	}
	is := c.d.unsetting().answer(ask)
	c.note(ask.hash())
	c.d.derived.noteUnset(ask, is)
	return is
}

func (d *derived) noteUnset(ask unsetAsk, is bool) {
	d.lock.Lock()
	defer d.lock.Unlock()
	if d.unset == nil {
		d.unset = map[unsetAsk]bool{}
	}
	d.unset[ask] = is
}

// unsetFact is what a file adds to unsetting: a property that it unsets, a class or trait
// that has one of PropertyMethods, or one that shares its answer with another: a trait with
// its user, a class with its supertype and an alias with what it stands for.
type unsetFact struct {
	kind       unsetFactKind
	name, with string
}

type unsetFactKind uint8

const (
	unsetsProperty unsetFactKind = iota
	hasAccessor
	passesOn
)

func (c *declarations) unsetting() *unsetting {
	return c.derived.once(unsettingKey{}, func() any {
		held := &unsetting{unset: map[string]struct{}{}, accessed: map[string]struct{}{}}
		var accessors []string
		passed := map[string][]string{}
		add := func(fact unsetFact) {
			switch fact.kind {
			case unsetsProperty:
				held.unset[fact.name] = struct{}{}
			case hasAccessor:
				accessors = append(accessors, fact.name)
			case passesOn:
				passed[fact.name] = append(passed[fact.name], fact.with)
			}
		}
		c.builtins.eachUnsetFact(add)
		for _, s := range c.files {
			s.file.eachUnsetFact(add)
			c.eachAliasFact(s, add)
		}
		for len(accessors) > 0 {
			held.looked++
			name := accessors[len(accessors)-1]
			accessors = accessors[:len(accessors)-1]
			if _, known := held.accessed[name]; !known {
				held.accessed[name] = struct{}{}
				accessors = append(accessors, passed[name]...)
			}
		}
		return held
	}).(*unsetting)
}

func (f *File) eachUnsetFact(visit func(unsetFact)) {
	if f == nil {
		return
	}
	for name := range f.UnsetNames() {
		visit(unsetFact{kind: unsetsProperty, name: name})
	}
	for class := range f.Classes() {
		name := token.ToLowerASCII(class.Name())
		if class.hasAccessor() {
			visit(unsetFact{kind: hasAccessor, name: name})
		}
		for trait := range class.Traits() {
			visit(unsetFact{kind: passesOn, name: token.ToLowerASCII(trait), with: name})
		}
		for supertype := range class.supertypes {
			visit(unsetFact{kind: passesOn, name: name, with: token.ToLowerASCII(supertype)})
		}
	}
}

func (c *declarations) eachAliasFact(s source, visit func(unsetFact)) {
	if len(s.aliases) == 0 {
		return
	}
	if table, ok := c.index.Table(s.path); ok {
		for alias := range table.Aliases() {
			visit(unsetFact{kind: passesOn, name: token.ToLowerASCII(alias.Name()), with: token.ToLowerASCII(alias.Original())})
		}
	}
}

func (c ClassLike) hasAccessor() bool {
	for m := range c.members() {
		if m.Kind() == symbols.Method && slices.ContainsFunc(PropertyMethods[:], func(name string) bool { return strings.EqualFold(name, m.Name()) }) {
			return true
		}
	}
	return false
}

func (f *File) unsetFacts() []unsetFact {
	var facts []unsetFact
	f.eachUnsetFact(func(fact unsetFact) { facts = append(facts, fact) })
	slices.SortFunc(facts, func(x, y unsetFact) int {
		return cmp.Or(cmp.Compare(x.kind, y.kind), cmp.Compare(x.name, y.name), cmp.Compare(x.with, y.with))
	})
	return facts
}

// invalidateUnset adds the classes of which MayBeUnset or SubclassAccesses tells something
// else once a file changed. What an alias stood for before is not kept.
func (c *declarations) invalidateUnset(old, now source, changed []string) []string {
	if len(c.derived.unset) == 0 || (unsettingKey{}).sameFrom(old, now) {
		return changed
	}
	held := c.unsetting()
	concerned := map[string]struct{}{}
	for ask, was := range c.derived.unset {
		if held.answer(ask) != was {
			concerned[token.ToLowerASCII(ask.class)] = struct{}{}
			delete(c.derived.unset, ask)
			c.answered = append(c.answered, ask.hash())
		}
	}
	for _, key := range slices.Sorted(maps.Keys(concerned)) {
		changed = c.invalidate(key, changed)
	}
	return changed
}
