package analyzer

import (
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// steppedAtoms gives everything `++` and `--` make of a value: unlike `+ 1` they
// take strings that are no numbers, leave booleans alone, and make 1 of null or
// leave it.
func (a *Analyzer) steppedAtoms(op token.Kind, t types.Type) types.Type {
	if isUnknown(t) {
		return a.arena.Benevolent(a.steppedNull(op), a.arena.Bool(), a.arena.String(0), a.arena.Int(), a.arena.Float())
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range t.NumAtoms() {
		stepped := a.steppedAtom(op, t.Atom(i))
		a.typeBuf = append(a.typeBuf, stepped)
	}
	if !t.Benevolent() && !a.anyOf(t, stringLike) {
		return a.arena.Union(a.typeBuf[mark:]...)
	}
	return a.arena.Benevolent(a.typeBuf[mark:]...)
}

func (a *Analyzer) steppedNull(op token.Kind) types.Type {
	if op == token.Decrement {
		return a.arena.Null()
	}
	return a.arena.IntLit(1)
}

func (a *Analyzer) steppedAtom(op token.Kind, atom types.Type) types.Type {
	switch {
	case isNull(atom):
		return a.steppedNull(op)
	case isBoolean(atom):
		return atom
	case numericString(atom):
		return a.arena.Benevolent(a.arena.Int(), a.arena.Float())
	case stringLike(atom):
		return a.arena.Benevolent(a.arena.String(0), a.arena.Int(), a.arena.Float())
	}
	return a.operation(stepOperator(op), atom, a.arena.IntLit(1))
}
