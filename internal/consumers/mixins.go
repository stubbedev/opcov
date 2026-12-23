package consumers

import (
	"iter"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
)

type mixinProperties struct {
	h          *index.Hierarchy
	properties []analyzer.PropertiesExtension
}

func (m mixinProperties) Property(dst *types.Arena, access analyzer.MemberAccess) (types.Type, bool) {
	for class := range lineage(access.Class) {
		for mixin := range class.Mixins() {
			for atom := range mixin.Atoms() {
				if atom.Kind() != types.KindNamed {
					continue
				}
				mixed, ok := m.h.Class(atom.Class())
				if !ok {
					continue
				}
				for _, properties := range m.properties {
					if t, ok := properties.Property(dst, analyzer.MemberAccess{Class: mixed, Receiver: atom, Name: access.Name}); ok {
						return t, true
					}
				}
			}
		}
	}
	return types.Type{}, false
}

func lineage(class codex.Class) iter.Seq[codex.ClassLike] {
	return func(yield func(codex.ClassLike) bool) {
		if yield(class.Decl()) {
			class.Ancestors()(yield)
		}
	}
}
