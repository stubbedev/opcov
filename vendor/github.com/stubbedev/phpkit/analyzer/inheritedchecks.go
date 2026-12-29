package analyzer

import (
	"iter"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// inheritance is what a check seeks among the members of a class, inherited ones too.
type inheritance uint8

const (
	ambiguousInheritance inheritance = iota
	unfinishedInheritance
	unsetInheritance
	hookedInheritance
	taggedInheritance
	usedInheritance
	referredInheritance
	inheritances
)

type inheritedCheck struct {
	class string
	of    inheritance
}

// unchecked gives the members of a class to look at for what it is told of: of those that it
// has just as its parent, only the ones that matter for that in each heir of the parent.
func (a *Analyzer) unchecked(k codex.Class, of inheritance) iter.Seq[codex.Lookup] {
	return func(yield func(codex.Lookup) bool) {
		if base, ok := k.Base(); ok {
			k.Beyond(a.handsDown(base, of))(yield)
			return
		}
		k.Members()(yield)
	}
}

func (a *Analyzer) handsDown(k codex.Class, of inheritance) []codex.Lookup {
	check := inheritedCheck{class: k.Name(), of: of}
	found, known := a.handedDown[check]
	if !known {
		for look := range a.unchecked(k, of) {
			if a.concerns(k, look, of) {
				found = append(found, look)
			}
		}
		a.handedDown[check] = found
	}
	return found
}

func (a *Analyzer) concerns(k codex.Class, look codex.Lookup, of inheritance) bool {
	m := look.Member()
	switch of {
	case ambiguousInheritance:
		_, ambiguous := a.otherConstant(k, look)
		return ambiguous
	case unfinishedInheritance:
		return a.unfinished(k, look)
	case unsetInheritance:
		return m.Kind() == symbols.Property && (m.Flags()&symbols.Promoted != 0 || a.staysUnset(m) || a.awaitsValue(look))
	case hookedInheritance:
		return m.Stated()&codex.HookedProperty != 0
	case taggedInheritance:
		return m.Origin() != codex.Declared
	case usedInheritance:
		return m.Kind() == symbols.Method && look.Declaring().Kind() == symbols.Trait
	case referredInheritance:
		return m.Kind() == symbols.Method && m.Flags()&symbols.ByRef != 0
	}
	return false
}

func (a *Analyzer) unfinished(k codex.Class, look codex.Lookup) bool {
	switch look.Member().Kind() {
	case symbols.Method:
		return look.Abstract()
	case symbols.Property:
		needs := a.hooksLacked(k, look)
		return needs.getter != token.TextNone || needs.setter != token.TextNone
	}
	return false
}
