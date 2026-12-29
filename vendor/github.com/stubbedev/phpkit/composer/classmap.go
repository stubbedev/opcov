package composer

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

type classEntry struct {
	class    span
	file     span
	base     pathBase
	phar     bool
	replaced bool
}

type classTable struct {
	src     string
	dirs    baseDirs
	entries []classEntry
	links   links
}

func scanClassTable(s entryScanner, dirs baseDirs) (classTable, bool) {
	t := classTable{src: s.src, dirs: dirs, entries: make([]classEntry, 0, s.lines())}
	for !s.skip(arrayEnd) {
		class, ok := s.key()
		if !ok {
			return classTable{}, false
		}
		file, ok := s.path()
		if !ok || !s.skip(entryEnd) {
			return classTable{}, false
		}
		if last := len(t.entries) - 1; last >= 0 && t.text(t.entries[last].class) >= t.text(class) {
			return classTable{}, false
		}
		t.entries = append(t.entries, classEntry{class: class, file: file.at, base: file.base, phar: file.phar})
	}
	return t, s.done()
}

func compareQuoted(lit, plain string) int {
	for {
		b := strings.IndexByte(lit, token.CharBackslash)
		if b < 0 {
			return strings.Compare(lit, plain)
		}
		if c := strings.Compare(lit[:b+1], plain[:min(b+1, len(plain))]); c != 0 {
			return c
		}
		lit, plain = lit[b+len(escapedBackslash):], plain[b+1:]
	}
}

func (t *classTable) text(lit span) string { return lit.in(t.src) }

func (t *classTable) find(class string) (int, bool) {
	return slices.BinarySearchFunc(t.entries, class, func(e classEntry, class string) int {
		return compareQuoted(t.text(e.class), class)
	})
}

func (t *classTable) class(e classEntry) string { return unquote(t.text(e.class)) }

func (t *classTable) file(e classEntry) string {
	return t.links.physical(t.dirs.resolve(entryPath{at: e.file, base: e.base, phar: e.phar}, t.src))
}

func (t *classTable) lookup(class string) (string, bool) {
	i, ok := t.find(class)
	if !ok {
		return token.TextNone, false
	}
	return t.file(t.entries[i]), true
}

func (t *classTable) replace(class string) {
	if i, ok := t.find(class); ok {
		t.entries[i].replaced = true
	}
}

func (t *classTable) live() iter.Seq[classEntry] {
	return func(yield func(classEntry) bool) {
		for _, e := range t.entries {
			if !e.replaced && !yield(e) {
				return
			}
		}
	}
}
