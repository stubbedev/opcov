package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
)

type usedMember struct {
	name string
	at   ast.Span
	used bool
}

// usedMembers are the private members of a kind, of which unused are not used
// yet.
type usedMembers struct {
	list   []usedMember
	unused int
	places map[string]int
}

func (m *usedMembers) reset() {
	*m = usedMembers{list: m.list[:0]}
}

func (m *usedMembers) add(name string, at ast.Span) {
	m.list = append(m.list, usedMember{name: name, at: at})
	m.unused++
}

func (m *usedMembers) index() {
	if len(m.list) > scannedNames {
		m.places = placesByName(len(m.list), func(i int) (string, bool) { return m.list[i].name, true })
	}
}

func (m *usedMembers) use(at int) {
	if !m.list[at].used {
		m.list[at].used = true
		m.unused--
	}
}

func (m *usedMembers) useAll() {
	for i := range m.list {
		m.use(i)
	}
}

func (m *usedMembers) named(name string) { m.useNamed(name, func(x, y string) bool { return x == y }) }

func (m *usedMembers) namedInAnyCase(name string) { m.useNamed(name, strings.EqualFold) }

func (m *usedMembers) useNamed(name string, same func(x, y string) bool) {
	if m.places != nil {
		at := placeOf(m.places, name)
		if at < 0 {
			return
		}
		if same(m.list[at].name, name) {
			m.use(at)
			return
		}
	}
	for i := range m.list {
		if same(m.list[i].name, name) {
			m.use(i)
		}
	}
}
