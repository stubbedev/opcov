package codex

import (
	"strings"

	"github.com/stubbedev/phpkit/symbols"
)

// Shows tells whether the code of a class may use a member of this one that has a visibility,
// which for a write to a property may be another than for a read.
func (k Class) Shows(look Lookup, v symbols.Visibility, to Class) bool {
	owner := look.Declaring()
	switch {
	case v == symbols.Public:
		return true
	case to == (Class{}):
		return false
	case owner.Kind() == symbols.Trait:
		return to.Extends(owner.Name()) || k.Extends(to.Name())
	case v == symbols.Private:
		return strings.EqualFold(to.Name(), owner.Name())
	case to.Extends(owner.Name()) || k.by.Extends(owner.Name(), to.Name()):
		return true
	}
	for ancestor := range k.Ancestors() {
		if to.Extends(ancestor.Name()) && ancestor.Declares(k.by, look.Member().Kind(), look.Name()) {
			return true
		}
	}
	return false
}

// Declares tells whether the class itself declares a member, to who then rests on what it has.
func (c ClassLike) Declares(by MemberReader, kind symbols.MemberKind, name string) bool {
	for m := range c.Members(by) {
		if m.Kind() == kind && kind.CompareName(m.Name(), name) == 0 {
			return true
		}
	}
	return false
}
