package consumers

import (
	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
)

type writtenProperties struct{ x *index.Index }

func (w writtenProperties) plugin() analyzer.Extensions {
	return analyzer.Extensions{PropertyTypes: []analyzer.PropertyTypeExtension{w}}
}

func (w writtenProperties) PropertyType(dst *types.Arena, access analyzer.MemberAccess, _ types.Type) (types.Type, bool) {
	return w.x.WrittenType(dst, access.Class.Name(), access.Name)
}

type keptDefaults struct{ x *index.Index }

func (k keptDefaults) plugin() analyzer.Extensions {
	return analyzer.Extensions{PropertyTypes: []analyzer.PropertyTypeExtension{k}}
}

func (k keptDefaults) PropertyType(dst *types.Arena, access analyzer.MemberAccess, _ types.Type) (types.Type, bool) {
	return k.x.StaticDefault(dst, access.Class.Name(), access.Name)
}
