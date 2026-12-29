package analyzer

import (
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionArrayFilter = "array_filter"
	functionArrayAny    = "array_any"
	functionArrayAll    = "array_all"
	functionArrayWalk   = "array_walk"
)

const (
	arrayFilterUseBoth = 1
	arrayFilterUseKey  = 2
)

const (
	iteratedArg      = 0
	iterationCallArg = 1
	filterModeArg    = 2
	mapperArg        = 0
	mappedArgs       = 1
	walkExtraArg     = 2
	deepestLeaves    = 8
)

type closureParams struct {
	arg   int
	types func(c Call) ([]types.Type, bool)
	known func(c Call) int
}

var builtinClosureParams = map[string]closureParams{
	functionArrayFilter:  {iterationCallArg, filteredParams, func(c Call) int { return min(c.knownIterated(), 1) }},
	functionArrayFind:    {iterationCallArg, valueKeyParams, Call.knownIterated},
	functionArrayFindKey: {iterationCallArg, valueKeyParams, Call.knownIterated},
	functionArrayAny:     {iterationCallArg, valueKeyParams, Call.knownIterated},
	functionArrayAll:     {iterationCallArg, valueKeyParams, Call.knownIterated},
	functionArrayWalk: {iterationCallArg, func(c Call) ([]types.Type, bool) {
		key, value, ok := c.iterated()
		return c.walkedParams(key, value, ok)
	}, Call.knownWalked},
	functionArrayWalkRecursive: {iterationCallArg, func(c Call) ([]types.Type, bool) {
		key, value, ok := c.iterated()
		if ok {
			key, value = c.from.leaves(key, value, 0)
		}
		return c.walkedParams(key, value, ok)
	}, Call.knownLeaves},
	functionArrayMap: {mapperArg, mappedParams, knownMapped},
}

type builtinClosureTyping struct{}

func (builtinClosureTyping) Callees() []Callee { return calleesOf(builtinClosureParams) }

func (builtinClosureTyping) ClosureParams(c Call, arg int) ([]types.Type, bool) {
	typing := builtinClosureParams[c.Callee.Name]
	ordered, ok := c.inParameterOrder()
	if !ok || ordered.position(c.args[arg]) != typing.arg {
		return nil, false
	}
	return typing.types(ordered)
}

func (c Call) iterated() (key, value types.Type, ok bool) {
	if iteratedArg >= len(c.Args) {
		return types.Type{}, types.Type{}, false
	}
	key, value = c.from.iterate(c.from.orMixed(c.Args[iteratedArg]))
	return key, value, true
}

// leaves gives the values that are no arrays, however deep the arrays nest,
// and their keys.
func (a *Analyzer) leaves(key, value types.Type, depth int) (keys, values types.Type) {
	if depth == deepestLeaves || isUnknown(value) {
		return a.arena.ArrayKey(), a.arena.Mixed(types.MixedAny)
	}
	keys, values = a.arena.Never(), a.arena.Never()
	for atom := range value.Atoms() {
		k, v := key, atom
		if isArray(atom) {
			k, v = a.iterate(atom)
			k, v = a.leaves(k, v, depth+1)
		}
		keys, values = a.arena.Union(keys, k), a.arena.Union(values, v)
	}
	return keys, values
}

func mappedParams(c Call) ([]types.Type, bool) {
	a := c.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := mappedArgs; i < len(c.Args); i++ {
		if !c.args[i].unpack {
			a.typeBuf = append(a.typeBuf, c.Args[i])
			continue
		}
		for atom := range c.Args[i].Atoms() {
			if types.IsSealedShape(atom) {
				for item := range atom.Elems() {
					a.typeBuf = append(a.typeBuf, item.Value())
				}
			}
		}
	}
	arrays := a.typeBuf[mark:]
	longest, sized := 0, true
	for _, array := range arrays {
		size, ok := a.largestSize(array)
		longest, sized = max(longest, size), sized && ok
	}
	values := make([]types.Type, len(arrays))
	for i, array := range arrays {
		_, values[i] = a.iterate(a.orMixed(array))
		if size, _ := a.largestSize(array); sized && size < longest {
			values[i] = a.arena.Union(values[i], a.arena.Null())
		}
	}
	return values, true
}

func (a *Analyzer) largestSize(array types.Type) (int, bool) {
	if array.IsNil() || !a.allOf(array, types.IsSealedShape) {
		return 0, false
	}
	size := 0
	for shape := range array.Atoms() {
		size = max(size, shape.Len())
	}
	return size, true
}

func filteredParams(c Call) ([]types.Type, bool) {
	key, value, ok := c.iterated()
	if !ok {
		return nil, false
	}
	if mode, ok := c.intArg(filterModeArg); ok {
		switch mode {
		case arrayFilterUseKey:
			return []types.Type{key}, true
		case arrayFilterUseBoth:
			return []types.Type{value, key}, true
		}
	}
	return []types.Type{value}, true
}

func valueKeyParams(c Call) ([]types.Type, bool) {
	key, value, ok := c.iterated()
	if !ok {
		return nil, false
	}
	return []types.Type{value, key}, true
}

func (c Call) walkedParams(key, value types.Type, ok bool) ([]types.Type, bool) {
	if !ok {
		return nil, false
	}
	params := []types.Type{value, key}
	if extra, ok := c.arg(walkExtraArg); ok {
		params = append(params, extra)
	}
	return params, true
}

const valueAndKey = 2

func (a *Analyzer) knownClosureParams(d declared, i int, args []argument) (int, bool) {
	if d.kind != FunctionCall || !d.ok || d.member.File().Path() != builtins.Path || args[i].name != token.TextNone {
		return 0, false
	}
	typing, ok := builtinClosureParams[d.member.Name()]
	if !ok || typing.arg != i {
		return 0, false
	}
	c := a.hookCall(Call{Kind: d.kind, Callee: d.callee()}, args, d.at)
	defer a.dropCall(c)
	return typing.known(c), true
}

func (c Call) knownIterated() int {
	if len(c.Args) == iterationCallArg+1 && isUnknown(c.Args[iteratedArg]) {
		return 0
	}
	return valueAndKey
}

func (c Call) knownWalked() int {
	if c.from.allOf(c.Args[iteratedArg], isArray) {
		return valueAndKey
	}
	return 0
}

func (c Call) knownLeaves() int {
	if c.knownWalked() == 0 {
		return 0
	}
	key, value := c.from.iterate(c.Args[iteratedArg])
	if _, leaves := c.from.leaves(key, value, 0); c.from.anyOf(leaves, mightBeArray) {
		return 0
	}
	return valueAndKey
}

func mightBeArray(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindMixed, types.KindIterable, types.KindCallable, types.KindTemplate:
		return true
	}
	return false
}

func knownMapped(c Call) int {
	known := 0
	for _, array := range c.Args[mappedArgs:] {
		if !isUnknown(array) {
			known++
		}
	}
	return known
}
