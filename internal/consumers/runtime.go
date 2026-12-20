package consumers

import (
	"errors"
	"fmt"

	"github.com/stubbedev/phpkit/analyzer"
	discovery "github.com/stubbedev/phpkit/laravel"
	"github.com/stubbedev/phpkit/plugins/laravel"

	"github.com/stubbedev/opcov/internal/index"
)

const errRuntime = "discover the Laravel runtime of %s: %w"

func Runtime(x *index.Index) (func() analyzer.Extensions, error) {
	p := x.Project()
	sources := make([]string, len(x.Sources()))
	for i, source := range x.Sources() {
		sources[i] = source.Abs
	}
	app, err := laravel.Discover(p.FS(), p.Autoload(), sources)
	if errors.Is(err, discovery.ErrNotLaravel) {
		return func() analyzer.Extensions { return analyzer.Extensions{} }, nil
	}
	if err != nil {
		return nil, fmt.Errorf(errRuntime, p.Root(), err)
	}
	return func() analyzer.Extensions { return laravel.Extensions(x.Codebase(), app) }, nil
}
