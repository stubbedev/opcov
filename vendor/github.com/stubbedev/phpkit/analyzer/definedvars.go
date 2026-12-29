package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// definedVariables gives get_defined_vars() a shape of the variables of the function. An
// arrow function has only those of the outer ones that it names, and a file has those of
// whoever includes it. Of too many variables only the names are known to be strings.
func definedVariables(c Call) (types.Type, bool) {
	a := c.from
	if c.scope == nil || a.fn.lambda == arrowLambda || a.fn.body.IsNil() || a.infersAsPsalm() {
		return types.Type{}, false
	}
	unsealed := c.scope.creates() || a.createsUnnamed()
	if c.scope.vars.count(anyVariable) > types.ShapeLimit {
		key := c.Arena.String(0)
		if unsealed {
			key = c.Arena.ArrayKey()
		}
		return c.Arena.Array(key, c.Arena.Mixed(types.MixedAny), types.MaybeEmpty), true
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, v := range c.scope.vars.all() {
		if !v.path && v.name != token.TextThis {
			a.typeBuf = append(a.typeBuf, c.Arena.ShapeItem(c.keyOf(c.Arena.StringLit(v.name)), a.definedValue(v), v.maybe))
		}
	}
	return c.Arena.Shape(types.ShapeSpec{Items: a.typeBuf[mark:], Unsealed: unsealed}), true
}

// definedValue gives the type of a variable. One that holds what get_defined_vars() gave
// before is mixed, or it would hold itself once more in each round of a loop, and so is one
// of a wide type, for each call may hold what all calls before it gave.
func (a *Analyzer) definedValue(v *variable) types.Type {
	if v.typ.WiderThan(types.ShapeLimit) || mentionsAtom(v.typ, func(atom types.Type) bool { return atom.Kind() == types.KindShape && holdsKey(atom, v.name) }) {
		return a.arena.Mixed(types.MixedAny)
	}
	return a.itemHolding(v)
}

// itemHolding gives the type of an item that holds what a variable does. No item is doubted,
// so that one of a doubted variable is mixed.
func (a *Analyzer) itemHolding(v *variable) types.Type {
	if v.doubted {
		return a.arena.Mixed(types.MixedAny)
	}
	return a.orMixed(v.typ)
}

// createsUnnamed tells whether the function has code that may create variables it does not
// name.
func (a *Analyzer) createsUnnamed() bool {
	if a.fn.creatingKnown {
		return a.fn.creating
	}
	found := false
	ast.WalkOwnCode(a.functionRoot(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindFunctionDecl, ast.KindClosure:
			return false
		case ast.KindVariableVariable, ast.KindInclude, ast.KindEval:
			found = true
		case ast.KindCall:
			found = found || a.writesByName(ast.Narrow[ast.Call](n))
		}
		return !found
	})
	a.fn.creating, a.fn.creatingKnown = found, true
	return found
}

func holdsKey(shape types.Type, name string) bool {
	for item := range shape.Elems() {
		if key, ok := item.Key().StringValue(); ok && key == name {
			return true
		}
	}
	return false
}
