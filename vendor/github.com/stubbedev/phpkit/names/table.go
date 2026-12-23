package names

import (
	"cmp"
	"iter"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
)

type Symbol uint8

const (
	Class Symbol = iota
	Function
	Constant
	numSymbols
)

type Role uint8

const (
	Reference Role = iota
	Declaration
	Import
)

type Resolved struct {
	Name     string
	Symbol   Symbol
	Role     Role
	Fallback bool
}

func (r Resolved) Global() string { return lexer.LastSegment(r.Name) }

func (r Resolved) Effective() string {
	if r.Fallback {
		return r.Global()
	}
	return r.Name
}

type Table struct {
	entries     []entry
	text        string
	scopes      scopes
	imports     []importAt
	shapeLength uint32
}

func (t *Table) shape() string { return t.text[:t.shapeLength] }

type entry struct {
	id       ast.NodeID
	at       uint32
	length   uint32
	symbol   Symbol
	role     Role
	fallback bool
}

func (t *Table) resolved(e entry) Resolved {
	return Resolved{Name: t.text[e.at : e.at+e.length], Symbol: e.symbol, Role: e.role, Fallback: e.fallback}
}

func byID(e entry, id ast.NodeID) int { return cmp.Compare(e.id, id) }

func (t *Table) Lookup(id ast.NodeID) (Resolved, bool) {
	i, found := slices.BinarySearchFunc(t.entries, id, byID)
	if !found {
		return Resolved{}, false
	}
	return t.resolved(t.entries[i]), true
}

func NameOf[V ast.View[V]](t *Table, n V, src string) string {
	if r, ok := t.Lookup(n.ID()); ok {
		return r.Name
	}
	return n.Span().Text(src)
}

func (t *Table) Len() int { return len(t.entries) }

func (t *Table) All() iter.Seq2[ast.NodeID, Resolved] {
	return func(yield func(ast.NodeID, Resolved) bool) {
		for _, e := range t.entries {
			if !yield(e.id, t.resolved(e)) {
				return
			}
		}
	}
}
