package types

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
)

// Watch notes which of some classes the types of an arena name.
type Watch struct {
	names map[string]int
	at    map[uint32]int
	seen  []bool
	lower []byte
}

func (w *Watch) sight(at uint32, text []byte) {
	i, known := w.at[at]
	if !known {
		class := text
		if end := strings.Index(string(text), token.TextDoubleColon); end >= 0 {
			class = text[:end]
		}
		w.lower = token.AppendLowerASCII(w.lower[:0], string(class))
		if i, known = w.names[string(w.lower)]; !known {
			i = unwatched
		}
		w.at[at] = i
	}
	if i != unwatched {
		w.seen[i] = true
	}
}

const unwatched = -1

// NewWatch notes nothing until an arena is given it.
func NewWatch(classes []string) *Watch {
	w := &Watch{names: make(map[string]int, len(classes)), at: map[uint32]int{}, seen: make([]bool, len(classes))}
	for i, class := range classes {
		w.names[token.ToLowerASCII(class)] = i
	}
	return w
}

// Sighted reports whether the arena was asked to name class i.
func (w *Watch) Sighted(i int) bool { return w.seen[i] }

// Watch has the arena tell w which classes it is asked to name, and gives what
// it told before. Without a watch it tells nobody.
func (a *Arena) Watch(w *Watch) *Watch {
	outer := a.watch
	a.watch = w
	return outer
}

// Renaming puts one class in place of another.
type Renaming struct{ from, short, to string }

func Rename(from, to string) Renaming {
	return Renaming{from: from, short: from[strings.LastIndexByte(from, token.CharBackslash)+1:], to: to}
}

// Text gives a text with the class renamed. It has none when the class is only
// a part of the text, as what was made of its name may not follow the new one.
func (r Renaming) Text(text string) (string, bool) {
	rest, named := strings.CutPrefix(text, r.from)
	if named && (rest == token.TextNone || strings.HasPrefix(rest, token.TextDoubleColon)) && !strings.Contains(rest, r.from) {
		return r.to + rest, true
	}
	return text, !strings.Contains(text, r.from)
}

// Rename gives the type with the class renamed. It gives none for a type that
// holds the name of the class as a value.
func (a *Arena) Rename(t Type, r Renaming) (Type, bool) {
	if t.IsNil() {
		return t, true
	}
	src := *t.n()
	n, f, changed := src, layouts[src.kind], false
	if n.kind == KindStringLit || n.kind == KindClassStringLit {
		return t, !strings.Contains(t.text(), r.short)
	}
	for _, field := range [...]struct {
		has fields
		at  *uint32
	}{{typeA, &n.a}, {typeB, &n.b}, {typeE | originE, &n.e}} {
		if !f.has(field.has) || *field.at == 0 {
			continue
		}
		child, ok := a.Rename(t.child(*field.at), r)
		if !ok {
			return t, false
		}
		changed = changed || uint32(child.id) != *field.at
		*field.at = uint32(child.id)
	}
	for _, field := range [...]struct {
		has        fields
		at, length *uint32
	}{{textAB, &n.a, &n.b}, {textCD, &n.c, &n.d}} {
		if !f.has(field.has) {
			continue
		}
		held := a.str(*field.at, *field.length)
		text, ok := r.Text(held)
		if !ok {
			return t, false
		}
		if text != held {
			changed = true
			*field.at, *field.length = a.intern(text)
		}
	}
	mark := len(a.parts)
	defer a.drop(mark)
	if f.has(listCD) {
		for _, id := range t.all() {
			child, ok := a.Rename(a.Type(id), r)
			if !ok {
				return t, false
			}
			changed = changed || child.id != id
			a.parts = append(a.parts, child)
		}
	}
	switch {
	case !changed:
		return t, true
	case n.kind == KindUnion && t.Benevolent():
		return a.Benevolent(a.parts[mark:]...), true
	case n.kind == KindUnion:
		return a.Union(a.parts[mark:]...), true
	case f.has(listCD):
		return a.withList(n, a.parts[mark:]), true
	}
	return a.add(n), true
}
