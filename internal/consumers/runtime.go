package consumers

import (
	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/plugins/laravel"

	"github.com/stubbedev/opcov/internal/index"
)

func Runtime(x *index.Index) []analyzer.Plugin {
	returned := returnedClasses{x: x}.plugin
	app, ok := x.Application()
	if !ok {
		return []analyzer.Plugin{returned}
	}
	return []analyzer.Plugin{returned, laravel.Plugin(x.Codebase(), app), attributeTypes{h: x.Hierarchy()}.plugin, factoryRelations{}.plugin}
}
