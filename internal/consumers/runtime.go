package consumers

import (
	"github.com/stubbedev/phpkit/analyzer"

	"github.com/stubbedev/opcov/internal/index"
)

func Runtime(x *index.Index) []analyzer.Extender {
	untyped := []analyzer.Extender{returnedClasses{x: x}.plugin, writtenProperties{x: x}.plugin}
	app, ok := x.Application()
	if !ok {
		return untyped
	}
	return append(untyped, app.Extend(x.Codebase()), attributeTypes{h: x.Hierarchy()}.plugin, factoryRelations{}.plugin, modelClosures{h: x.Hierarchy()}.plugin)
}
