package names

import (
	"cmp"
	"iter"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
)

// Symbol tells which kind of symbol a name stands for. Each kind has its own namespace.
type Symbol uint8

const (
	Class Symbol = iota
	Function
	Constant
	numSymbols
)

// Role tells whether a name declares, imports or refers.
type Role uint8

const (
	Reference Role = iota
	Declaration
	Import
)

// Resolved is what a name stands for. Fallback tells that PHP takes the global function or
// constant if there is none in the namespace.
type Resolved struct {
	Name     string
	Symbol   Symbol
	Role     Role
	Fallback bool
}

// Global is the name without its namespace, which PHP falls back to for functions and
// constants.
func (r Resolved) Global() string { return lexer.LastSegment(r.Name) }

// Effective is the name to look up where only the global one of a Fallback exists.
func (r Resolved) Effective() string {
	if r.Fallback {
		return r.Global()
	}
	return r.Name
}

// Table gives what the names of a file stand for.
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

// Lookup gives what the name in a node stands for.
func (t *Table) Lookup(id ast.NodeID) (Resolved, bool) {
	i, found := slices.BinarySearchFunc(t.entries, id, byID)
	if !found {
		return Resolved{}, false
	}
	return t.resolved(t.entries[i]), true
}

// NameOf gives the full name of a node, or its text where it has none.
func NameOf[V ast.View[V]](t *Table, n V, src string) string {
	if r, ok := t.Lookup(n.ID()); ok {
		return r.Name
	}
	return n.Span().Text(src)
}

// Len gives how many names the file has.
func (t *Table) Len() int { return len(t.entries) }

// All gives every name of the file with its node.
func (t *Table) All() iter.Seq2[ast.NodeID, Resolved] {
	return func(yield func(ast.NodeID, Resolved) bool) {
		for _, e := range t.entries {
			if !yield(e.id, t.resolved(e)) {
				return
			}
		}
	}
}
