package analyzer

import "github.com/stubbedev/phpkit/types"

// shapesMerged writes an intersection of shapes as the one shape that has the
// keys of all of them, which is how Psalm reads it.
func (a *Analyzer) shapesMerged(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if !isIntersection(atom) || !allPartsShaped(atom) {
			return types.Type{}, false
		}
		var merged types.Type
		sealed := true
		for part := range atom.Elems() {
			sealed = sealed && !part.Unsealed()
			merged = a.check.Intersect(a.arena, merged, a.opened(part))
		}
		if merged.Kind() != types.KindShape {
			return types.Type{}, false
		}
		if sealed {
			spec := merged.Spec()
			spec.Unsealed, spec.RestKey, spec.RestValue = false, types.Type{}, types.Type{}
			merged = a.arena.Shape(spec)
		}
		return merged, true
	})
}

func allPartsShaped(intersection types.Type) bool {
	return !anyPart(intersection, func(part types.Type) bool { return part.Kind() != types.KindShape })
}

func (a *Analyzer) opened(shape types.Type) types.Type {
	spec := shape.Spec()
	spec.List, spec.Unsealed, spec.UnorderedKeys = false, true, true
	return a.arena.Shape(spec)
}

func (a *Analyzer) mergesShapes(intersection types.Type) bool {
	return a.infersFromValidParts() && a.expand(a.arena.Import(intersection)).Kind() == types.KindShape
}
