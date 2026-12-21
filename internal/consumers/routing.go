package consumers

import (
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/scripts"
)

func declaredRoutes(x *index.Index, all []*hooks, names routes.MiddlewareNames) []routes.Declared {
	var sources []routes.ScriptSource
	for i, source := range x.Sources() {
		if script := all[i].routes; !script.Empty() {
			sources = append(sources, routes.ScriptSource{Path: source.Abs, Script: script})
		}
	}
	return routes.Declare(routes.Declaring{
		Sources: sources, Loaded: x.Loaded(), Names: names, Classes: x.Hierarchy(), Scope: x.Project(),
	})
}

func middlewareConfiguration(x *index.Index) routes.Configuration {
	h := x.Hierarchy()
	if bootstrap, ok := x.Source(scripts.BootstrapScript); ok {
		if configuration, configured := routes.Configured(bootstrap.Parsed(), h); configured {
			return configuration
		}
	}
	var kernels []string
	for _, class := range h.Classes() {
		if h.Instantiable(class) && h.Is(class, routes.HTTPKernel) {
			kernels = append(kernels, class)
		}
	}
	slices.SortFunc(kernels, strings.Compare)
	var files []scripts.Parsed
	for _, kernel := range kernels {
		abs, ok := x.Project().ClassFile(kernel)
		if !ok {
			continue
		}
		if source, ok := x.Source(x.Project().Relative(abs)); ok {
			files = append(files, source.Parsed())
		}
	}
	return routes.Kernel(kernels, files)
}

func (s *Searcher) Routes() routes.Table { return s.framework().routes }

func (s *Searcher) Listed() *routes.Routes { return s.listed }

func (s *Searcher) Route(listed routes.Routes) error {
	if err := routes.Check(listed, s.x.Hierarchy(), s.x.Project()); err != nil {
		return err
	}
	s.listed = &listed
	s.framework = sync.OnceValue(s.newFramework)
	return nil
}
