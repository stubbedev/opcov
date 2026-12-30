package names

import (
	"cmp"
	"slices"
	"sort"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const relativePrefix = "namespace" + string(separator)

type span struct{ at, length uint32 }

func (s span) in(text string) string { return text[s.at : s.at+s.length] }

type importAt struct {
	symbol Symbol
	key    span
	target span
	at     uint32
}

type scope struct {
	start     uint32
	namespace span
	imports   span
}

type scopes []scope

func (s scopes) at(offset uint32) scope {
	i, _ := slices.BinarySearchFunc(s, offset+1, func(sc scope, offset uint32) int { return cmp.Compare(sc.start, offset) })
	return s[i-1]
}

type view struct {
	text    string
	imports []importAt
}

type resolution struct{ head, tail string }

func (r resolution) appendTo(dst []byte) []byte {
	if r.head != token.TextNone {
		dst = append(append(dst, r.head...), separator)
	}
	return append(dst, r.tail...)
}

func (r resolution) String() string {
	if r.head == token.TextNone {
		return r.tail
	}
	return r.head + string(separator) + r.tail
}

func (v view) qualify(sc scope, name string) resolution {
	return resolution{head: sc.namespace.in(v.text), tail: name}
}

type reference struct {
	text string
	form token.Kind
	sym  Symbol
	at   uint32
}

func formOf(text string) token.Kind {
	switch {
	case strings.HasPrefix(text, string(separator)):
		return token.NameFullyQualified
	case len(text) > len(relativePrefix) && token.EqualFoldASCII(text[:len(relativePrefix)], relativePrefix):
		return token.NameRelative
	case strings.IndexByte(text, separator) >= 0:
		return token.NameQualified
	}
	return token.Identifier
}

func (v view) resolve(sc scope, ref reference) (resolution, bool) {
	text := ref.text
	switch ref.form {
	case token.NameFullyQualified:
		return resolution{tail: text[1:]}, false
	case token.NameRelative:
		return v.qualify(sc, text[strings.IndexByte(text, separator)+1:]), false
	case token.NameQualified:
		first := strings.IndexByte(text, separator)
		if target, ok := v.imported(sc, Class, text[:first], ref.at); ok {
			return resolution{head: target, tail: text[first+1:]}, false
		}
		return v.qualify(sc, text), false
	}
	if target, ok := v.imported(sc, ref.sym, text, ref.at); ok {
		return resolution{tail: target}, false
	}
	return v.qualify(sc, text), ref.sym != Class && sc.namespace.length > 0
}

func (v view) imported(sc scope, sym Symbol, alias string, at uint32) (string, bool) {
	if sc.imports.length == 0 {
		return token.TextNone, false
	}
	list := v.imports[sc.imports.at : sc.imports.at+sc.imports.length]
	order := func(imp importAt) int {
		return cmp.Or(cmp.Compare(imp.symbol, sym), compareAlias(imp.key.in(v.text), alias, sym))
	}
	end := sort.Search(len(list), func(i int) bool { return order(list[i]) > 0 })
	for _, imp := range slices.Backward(list[:end]) {
		if order(imp) != 0 {
			break
		}
		if imp.at <= at {
			return imp.target.in(v.text), true
		}
	}
	return token.TextNone, false
}

func compareAlias(key, alias string, sym Symbol) int {
	if sym == Constant {
		return strings.Compare(key, alias)
	}
	return token.CompareFoldASCII(key, alias)
}

func byKey(text string) func(a, b importAt) int {
	return func(a, b importAt) int {
		return cmp.Or(cmp.Compare(a.symbol, b.symbol), strings.Compare(a.key.in(text), b.key.in(text)))
	}
}

func appendKey[T string | []byte](dst []byte, alias T, sym Symbol) []byte {
	if sym == Constant {
		return append(dst, alias...)
	}
	return token.AppendLowerASCII(dst, alias)
}

func (t *Table) view() view { return view{t.text, t.imports} }

// Class gives the full name that a class name has when it is written at an offset, as in a
// docblock.
func (t *Table) Class(name string, at uint32) string {
	res, _ := t.view().resolve(t.scopes.at(at), reference{text: name, form: formOf(name), sym: Class, at: at})
	return res.String()
}

// Imported gives the full name that a use statement gives to a name written at an offset.
func (t *Table) Imported(of Symbol, name string, at uint32) (string, bool) {
	return t.view().imported(t.scopes.at(at), of, name, at)
}

// Namespace gives the namespace at an offset, without a leading separator.
func (t *Table) Namespace(at uint32) string { return t.scopes.at(at).namespace.in(t.text) }
