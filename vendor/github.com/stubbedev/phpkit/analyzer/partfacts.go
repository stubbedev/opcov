package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

const relatedPartsLimit = 8

type boundPart struct {
	variable string
	key      types.Type
}

// relateParts learns what the variables taken from one array tell about each
// other when its type is a choice of shapes: a part only one shape holds
// settles the other parts.
func (a *Analyzer) relateParts(target ast.Expr, value types.Type, s *scope) {
	if value.IsNil() || !value.IsUnion() || value.NumAtoms() > relatedPartsLimit || !a.allOf(value, isShape) {
		return
	}
	var held [relatedPartsLimit]boundPart
	parts := a.boundParts(target, value, held[:0], s)
	if len(parts) < 2 {
		return
	}
	facts := a.listed.over(s.facts)
	for i := range value.NumAtoms() {
		for _, telling := range parts {
			guard := a.partApart(value, i, telling.key)
			if guard.IsNil() {
				continue
			}
			for _, told := range parts {
				if told != telling && !facts.full() {
					a.addFact(facts, fact{subject: telling.variable, variable: told.variable, typ: a.destructured(value.Atom(i), told.key), guard: guard, narrows: true})
				}
			}
		}
	}
	s.facts = facts.facts
}

// boundParts lists the variables a destructuring binds to a literal key,
// leaving out one that holds something else than the part.
func (a *Analyzer) boundParts(target ast.Expr, value types.Type, parts []boundPart, s *scope) []boundPart {
	for i, item := range codex.Destructured(target).All() {
		if item.IsNil() || len(parts) == cap(parts) {
			continue
		}
		v, ok := ast.As[ast.Variable](item.Value())
		if !ok || item.ByRef() {
			continue
		}
		key := a.arena.IntLit(int64(i))
		if !item.Key().IsNil() {
			key = a.arena.CastKey(a.quietly(item.Key(), s).typ)
		}
		name := ast.VariableName(a.src.Text, v)
		parts = slices.DeleteFunc(parts, func(p boundPart) bool { return p.variable == name })
		if literalKey(key) && s.holdsAs(name, a.destructured(value, key)) {
			parts = append(parts, boundPart{name, key})
		}
	}
	return parts
}

// partApart gives the type a part has in one shape of a union when no other
// shape of the union allows it.
func (a *Analyzer) partApart(value types.Type, i int, key types.Type) types.Type {
	own := a.destructured(value.Atom(i), key)
	if own.IsNil() {
		return own
	}
	for j := range value.NumAtoms() {
		other := a.destructured(value.Atom(j), key)
		if j != i && (other.IsNil() || a.check.Intersect(a.arena, own, other).Kind() != types.KindNever) {
			return types.Type{}
		}
	}
	return own
}
