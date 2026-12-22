package outcomes

import (
	"math"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

type received struct {
	call ast.MethodCall
	held promise
}

func (f *file) refinements() inferredReturns {
	refined := inferredReturns{}
	for id, on := range f.receivers {
		returned, known := f.refinement(on)
		if !known {
			continue
		}
		refined[on.call.Span()] = inferredReturn{callees: f.result.Callees(id), returned: []types.Type{returned}}
	}
	return refined
}

func (f *file) promisesResult(n ast.Node) bool {
	on, isCollectionCall := f.receivers[n.ID()]
	if !isCollectionCall {
		return false
	}
	_, known := f.refinement(on)
	return known
}

func (f *file) refinement(on received) (types.Type, bool) {
	name := f.methodName(on.call)
	switch name {
	case mapMethod:
		return f.mappedCollection(on.call)
	case pluckMethod:
		return f.pluckedCollection(on.call)
	}
	if !on.held.rows {
		return types.Type{}, false
	}
	switch name {
	case isEmptyMethod:
		return f.arena.False(), true
	case isNotEmptyMethod:
		return f.arena.True(), true
	case countMethod:
		return f.arena.IntRange(types.Range{Min: 1, Max: math.MaxInt64, HasMin: true}), on.call.Args().Args().Len() == 0
	case firstMethod, lastMethod:
		item := f.itemOf(f.result.TypeOf(on.call.Object().ID()))
		return item, !item.IsNil() && (on.held.typed || on.held.items) && on.call.Args().Args().Len() == 0
	case allMethod, toArrayMethod:
		return f.filled(f.result.TypeOf(on.call.ID()))
	}
	return types.Type{}, false
}

func (f *file) mappedCollection(call ast.MethodCall) (types.Type, bool) {
	item, typed := f.mapped(call)
	if !typed {
		return types.Type{}, false
	}
	return f.holding(f.result.TypeOf(call.ID()), item)
}

func (f *file) holding(collection, item types.Type) (types.Type, bool) {
	if collection.NumAtoms() != 1 || collection.Kind() != types.KindNamed || collection.Len() != collectionTemplates {
		return types.Type{}, false
	}
	return f.arena.Named(collection.Class(), collection.Late(), f.arena.Import(collection.At(0)), f.arena.Import(item)), true
}

func (f *file) filled(array types.Type) (types.Type, bool) {
	var arrays []types.Type
	for _, atom := range atoms(array) {
		if atom.Kind() != types.KindArray {
			return types.Type{}, false
		}
		arrays = append(arrays, f.arena.Array(f.arena.Import(atom.Key()), f.arena.Import(atom.Value()), types.NonEmptySize))
	}
	return f.arena.Union(arrays...), len(arrays) > 0
}
