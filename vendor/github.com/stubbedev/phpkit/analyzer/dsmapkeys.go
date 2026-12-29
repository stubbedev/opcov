package analyzer

import (
	"math"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	methodPutAll = "putAll"
	methodMerge  = "merge"
)

func (a *Analyzer) copiedIntoMap(t types.Type) types.Type {
	if t.IsNil() {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if !isArray(atom) || atom.Kind() == types.KindList {
			return atom, true
		}
		key, value := a.keyValue(atom)
		kept := a.arena.Map(key, a.mapKey)
		if types.Equal(kept, key) {
			return atom, true
		}
		size := types.MaybeEmpty
		if atom.NonEmpty() {
			size = types.NonEmptySize
		}
		return a.arena.Array(kept, value, size), true
	})
}

func copiesArrayKeys(d declared) bool {
	if !d.ok || d.kind != MethodCall || d.look.Declaring().Name() != token.TextDsMap {
		return false
	}
	switch d.look.Name() {
	case token.TextConstructor, methodPutAll, methodMerge:
		return true
	}
	return false
}

func (a *Analyzer) mapKey(key types.Type) (types.Type, bool) {
	if isInt(key) && !withinInts(0, math.MaxUint32)(key) {
		return a.arena.Int(), true
	}
	return key, true
}
