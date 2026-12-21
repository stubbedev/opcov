package consumers

import (
	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/plugins/laravel"

	"github.com/stubbedev/opcov/internal/index"
)

func Runtime(x *index.Index) []analyzer.Plugin {
	app, ok := x.Application()
	if !ok {
		return nil
	}
	return []analyzer.Plugin{laravel.Plugin(x.Codebase(), app), attributeTypes{h: x.Hierarchy()}.plugin, factoryRelations{}.plugin}
}
