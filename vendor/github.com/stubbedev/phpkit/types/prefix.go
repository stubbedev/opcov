package types

import "github.com/stubbedev/phpkit/token"

const PrefixLimit = 128

var prefixable = kinds(KindString, KindClassString)

// Prefix gives the text that every string of the type starts with, and false when none is
// known.
func (t Type) Prefix() (string, bool) {
	prefix := token.TextNone
	for at := range t.NumAtoms() {
		held := t.Atom(at).heldPrefix()
		if at > 0 {
			held = commonPrefix(prefix, held)
		}
		if held == token.TextNone {
			return held, false
		}
		prefix = held
	}
	return prefix, prefix != token.TextNone
}

func (t Type) typedPrefix() string {
	if !t.has(flagPrefixed) {
		return token.TextNone
	}
	n := t.n()
	return t.a.str(n.c, n.d)
}

func (t Type) heldPrefix() string {
	if text, ok := t.StringValue(); ok {
		return text
	}
	return t.typedPrefix()
}

func commonPrefix(x, y string) string {
	n := min(len(x), len(y))
	for i := range n {
		if x[i] != y[i] {
			return x[:i]
		}
	}
	return x[:n]
}

func (a *Arena) prefixedString(f StringFlags, first, rest string) Type {
	n := node{kind: KindString, a: uint32(normalFlags(f))}
	a.setPrefix(&n, first, rest)
	return a.add(n)
}

func (a *Arena) setPrefix(n *node, first, rest string) {
	first = first[:min(len(first), PrefixLimit)]
	rest = rest[:min(len(rest), PrefixLimit-len(first))]
	n.flags &^= flagPrefixed
	n.c, n.d = a.intern(first, rest)
	if n.d > 0 {
		n.flags |= flagPrefixed
	}
}

func (a *Arena) withPrefix(atom Type, prefix string) Type {
	if !prefixable.has(atom.Kind()) || !atom.has(flagPrefixed) && prefix == token.TextNone {
		return atom
	}
	n := *atom.n()
	a.setPrefix(&n, prefix, token.TextNone)
	return a.add(n)
}

func (a *Arena) reprefixed(t Type, prefix func(atom Type) string) Type {
	t = a.Import(t)
	if !t.IsUnion() {
		return a.withPrefix(t, prefix(t))
	}
	mark := len(a.scratch)
	defer a.truncate(mark)
	for at := range t.NumAtoms() {
		atom := t.Atom(at)
		a.scratch = append(a.scratch, a.withPrefix(atom, prefix(atom)).id)
	}
	n := *t.n()
	n.flags &^= flagPrefixed
	return a.withIDs(n, a.scratch[mark:])
}

// Prefixed gives the strings of t that start with prefix.
func (a *Arena) Prefixed(t Type, prefix string) Type {
	if prefix == token.TextNone {
		return a.Import(t)
	}
	return a.reprefixed(t, func(atom Type) string {
		if held := atom.heldPrefix(); len(held) > len(prefix) {
			return held
		}
		return prefix
	})
}

func (a *Arena) WithoutPrefix(t Type) Type {
	if !t.has(flagPrefixed) {
		return a.Import(t)
	}
	return a.reprefixed(t, func(Type) string { return token.TextNone })
}

func (a *Arena) sharedPrefix(joined, x, y Type) Type {
	if (x.n().flags|y.n().flags)&flagPrefixed == 0 || !prefixable.has(joined.Kind()) {
		return joined
	}
	return a.withPrefix(joined, commonPrefix(x.heldPrefix(), y.heldPrefix()))
}
