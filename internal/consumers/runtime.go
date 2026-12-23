package consumers

import (
	"slices"

	"github.com/stubbedev/phpkit/analyzer"

	"github.com/stubbedev/opcov/internal/index"
)

func Runtime(x *index.Index) []analyzer.Extender {
	untyped := []analyzer.Extender{returnedClasses{x: x}.plugin, writtenProperties{x: x}.plugin}
	app, ok := x.Application()
	if !ok {
		return untyped
	}
	laravel, attributes := app.Extend(x.Codebase()), attributeTypes{h: x.Hierarchy()}.plugin
	mixins := func() analyzer.Extensions {
		return analyzer.Extensions{Properties: []analyzer.PropertiesExtension{mixinProperties{h: x.Hierarchy(), properties: slices.Concat(laravel().Properties, attributes().Properties)}}}
	}
	return append(untyped, laravel, attributes, mixins, factoryRelations{}.plugin, modelClosures{h: x.Hierarchy()}.plugin)
}
