package consumers

import (
	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/plugins/laravel"

	"github.com/stubbedev/opcov/internal/index"
)

func Runtime(x *index.Index) []analyzer.Plugin {
	untyped := []analyzer.Plugin{returnedClasses{x: x}.plugin, writtenProperties{x: x}.plugin}
	app, ok := x.Application()
	if !ok {
		return untyped
	}
	return append(untyped, laravel.Plugin(x.Codebase(), app), attributeTypes{h: x.Hierarchy()}.plugin, factoryRelations{}.plugin)
}
