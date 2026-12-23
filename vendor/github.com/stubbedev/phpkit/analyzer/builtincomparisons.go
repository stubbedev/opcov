package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type compared uint8

const (
	comparesValues compared = iota
	comparesKeys
)

// comparators lists the callbacks that end the arguments of the functions that
// take any number of arrays before them.
var comparators = map[string][]compared{
	functionArrayDiffUkey:         {comparesKeys},
	functionArrayDiffUassoc:       {comparesKeys},
	functionArrayUdiff:            {comparesValues},
	functionArrayUdiffAssoc:       {comparesValues},
	functionArrayUdiffUassoc:      {comparesValues, comparesKeys},
	functionArrayIntersectUkey:    {comparesKeys},
	functionArrayIntersectUassoc:  {comparesKeys},
	functionArrayUintersect:       {comparesValues},
	functionArrayUintersectAssoc:  {comparesValues},
	functionArrayUintersectUassoc: {comparesValues, comparesKeys},
}

// comparedTypes gives what a callback compares: PHP hands it entries of any of
// the arrays, in either order.
func (a *Analyzer) comparedTypes(arrays []types.Type, by compared) types.Type {
	all := a.arena.Never()
	for _, array := range arrays {
		array = a.orMixed(array)
		if !a.anyOf(array, func(atom types.Type) bool { return isArray(atom) || isUnknown(atom) }) {
			continue
		}
		key, value := a.iterate(array)
		if by == comparesKeys {
			value = key
		}
		all = a.arena.Union(all, value)
	}
	return all
}

type comparatorTyping struct{}

func (comparatorTyping) Callees() []Callee { return calleesOf(comparators) }

func (comparatorTyping) ClosureParams(c Call, arg int) ([]types.Type, bool) {
	arrays := 0
	for arrays < min(arg, len(c.Args)) && !c.args[arrays].unpack && c.from.allOf(c.from.orMixed(c.Args[arrays]), isArray) {
		arrays++
	}
	callbacks := comparators[c.Callee.Name]
	if arrays == 0 || arg-arrays >= len(callbacks) {
		return nil, false
	}
	t := c.from.comparedTypes(c.Args[:arrays], callbacks[arg-arrays])
	return []types.Type{t, t}, true
}

// comparatorParams spells out the variadic parameter of a function of
// comparators for the number of arguments given.
func (a *Analyzer) comparatorParams(fn codex.Member, params []parameter, args ast.ArgList, given []argument) []parameter {
	callbacks, ok := comparators[fn.Name()]
	if !ok || args.RestPlaceholder() {
		return params
	}
	arrays := make([]types.Type, 0, len(given))
	for _, arg := range given {
		if arg.unpack || arg.name != token.TextNone {
			return params
		}
		arrays = append(arrays, arg.typ)
	}
	arrays = arrays[:max(1, len(given)-len(callbacks))]
	mark := len(a.signed)
	a.signed = append(a.signed, params[0])
	rest := params[len(params)-1]
	for range arrays[1:] {
		a.signed = append(a.signed, parameter{name: rest.name, typ: a.arena.MixedArray(types.MaybeEmpty)})
	}
	for _, by := range callbacks {
		operand := a.arena.Param(types.ParamSpec{Type: a.comparedTypes(arrays, by)})
		a.signed = append(a.signed, parameter{
			name: rest.name,
			typ:  a.arena.Callable(types.CallableSpec{Signature: true, Params: []types.Type{operand, operand}, Return: a.arena.Int()}),
		})
	}
	return a.signed[mark:len(a.signed):len(a.signed)]
}
