package consumers

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	errUnnamedBinding = "line %d binds a container key opcov cannot read to a class it cannot read, so a facade call may reach a class not listed"

	methodTagged    = "tagged"
	methodOffsetGet = "offsetGet"
	serviceClosure  = 1
)

var (
	subscribing = []string{"resolving", "afterResolving"}
	observing   = []string{"beforeResolving"}
	rebound     = []string{"rebinding"}
)

func (s *Searcher) scanWirings() []*wiring {
	sources, h, takers := s.x.Sources(), s.x.Hierarchy(), s.takers()
	parallel.For(len(sources), func(i int) {
		switch {
		case s.wirings[i] != nil:
		case s.wiringData[i] != "":
			s.wirings[i] = wiringCodec().Thaw(s.wiringData[i])
		default:
			s.wirings[i] = scanWiring(sources[i], h, takers)
		}
	})
	return s.wirings
}

func (s *Searcher) providers() registeredProviders {
	return registeredProviders{h: s.x.Hierarchy(), classes: s.x.Providers()}
}

func (s *Searcher) newContainer() *container {
	return newContainer(s.providers(), s.bindings())
}

func (s *Searcher) unnamedBindings() []Untyped {
	if len(s.x.Hierarchy().Facades()) == 0 {
		return nil
	}
	var found []Untyped
	bound := s.bindings()
	for i, source := range s.x.Sources() {
		for _, unnamed := range bound[i].unnamed {
			if unnamed.concrete.Open {
				lines := index.NewLines(source.Src)
				found = append(found, Untyped{Path: source.Path, Error: fmt.Sprintf(errUnnamedBinding, lines.Line(unnamed.at))})
			}
		}
	}
	return found
}

func (s *Searcher) readBindings() []bindings {
	wirings := s.wired()
	bound := make([]bindings, len(wirings))
	analyzers := s.plainAnalyzers()
	parallel.For(len(wirings), func(i int) {
		bound[i] = wirings[i].bindings
		if bound[i].unread {
			bound[i] = bound[i].with(s.typedBindings(i, analyzers))
		}
		bound[i] = s.keyed(bound[i])
	})
	return slices.Concat(bound, s.providedBindings(analyzers))
}

func (s *Searcher) providedBindings(analyzers *sync.Pool) []bindings {
	sources, wirings := s.x.ProviderSources(), s.provided()
	unbound := newContainer(s.providers(), nil)
	aliases := containerTypes{table: func() *container { return unbound }}
	aliased := s.pool(slices.Concat([]analyzer.Extender{aliases.extensions}, s.plugins))
	bound := make([]bindings, len(sources))
	parallel.For(len(sources), func(i int) {
		bound[i] = wirings[i].bindings
		if bound[i].unread {
			bound[i].altered = slices.Concat(bound[i].altered, s.analyse(sources[i], analyzers, surroundings{}).wired.altered)
		}
		bound[i].bound = s.typedProducts(sources[i], bound[i].bound, aliased)
		bound[i] = s.keyed(bound[i])
		bound[i].opaque, bound[i].untagged, bound[i].unnamed = false, false, nil
	})
	return bound
}

func (s *Searcher) typedProducts(source *index.Source, bound []containerBinding, analyzers *sync.Pool) []containerBinding {
	unread := func(b containerBinding) bool { return len(b.product.returned) > 0 }
	if !slices.ContainsFunc(bound, unread) {
		return bound
	}
	_, result := s.inspect(source, analyzers)
	if result == nil {
		return bound
	}
	typed := slices.Clone(bound)
	for i, b := range typed {
		var classes Classes
		for _, value := range b.product.returned {
			classes = classes.and(classesOf(result.TypeOf(value.ID()), b.owner, readObjects))
		}
		if !classes.Open && len(classes.Known) == 1 {
			typed[i].product = product{class: classes.Known[0], built: true}
		}
	}
	return typed
}

func (s *Searcher) keyed(b bindings) bindings {
	for _, kept := range b.kept {
		initial, keys, ok := s.x.StaticTexts(kept.key)
		first, literal := literalText(initial)
		if !ok || !literal {
			concrete := unknownClasses()
			if kept.product.class != "" {
				concrete = knownClasses(kept.product.class)
			}
			b.opaque, b.unnamed = true, append(slices.Clone(b.unnamed), unnamedBinding{concrete: concrete, at: kept.at})
			continue
		}
		if keys = sortedSet(append(keys, first)); kept.extends || len(keys) > 1 {
			b.altered = append(slices.Clone(b.altered), keys...)
			continue
		}
		kept.abstract = first
		b.bound = append(slices.Clone(b.bound), kept.containerBinding)
	}
	return b
}

func (s *Searcher) scanProvided() []*wiring {
	sources, takers := s.x.ProviderSources(), s.takers()
	wirings := make([]*wiring, len(sources))
	parallel.For(len(sources), func(i int) { wirings[i] = scanWiring(sources[i], s.x.Hierarchy(), takers) })
	return wirings
}

func (s *Searcher) typedBindings(i int, analyzers *sync.Pool) bindings {
	source := s.x.Sources()[i]
	if _, template := s.x.Views().Template(source.Path); template {
		return bindings{opaque: true}
	}
	typed := s.analyse(source, analyzers, surroundings{}).wired
	read := typed.bindings
	read.opaque = read.opaque || slices.ContainsFunc(typed.builders, func(at uint32) bool { return !s.wirings[i].given[at] })
	return read
}

func (b bindings) with(typed bindings) bindings {
	b.altered = slices.Concat(b.altered, typed.altered)
	b.unnamed = slices.Concat(b.unnamed, typed.unnamed)
	b.opaque = b.opaque || typed.opaque
	return b
}

func (s *Searcher) resolvedBy() map[string]Classes {
	found, _ := s.attributes()
	return found
}

func (s *Searcher) readAttributes() (map[string]Classes, []Untyped) {
	resolved := map[string]Classes{}
	var unread []Untyped
	for _, w := range s.wired() {
		for _, attributes := range w.attributed {
			for _, attribute := range attributes {
				at := strings.ToLower(attribute.class)
				if _, ok := resolved[at]; ok || !s.x.Hierarchy().Is(attribute.class, contextualAttribute) {
					continue
				}
				classes, err := s.resolvedByAttribute(attribute.class)
				if err != nil {
					unread = append(unread, Untyped{Path: attribute.class, Error: err.Error()})
				}
				resolved[at] = classes
			}
		}
	}
	return resolved, unread
}

func (s *Searcher) resolvedByAttribute(attribute string) (Classes, error) {
	found, ok := s.x.Hierarchy().Lookup(target.Method, attribute, methodResolve)
	if !ok {
		return unknownClasses(), nil
	}
	declaring := found.Declaring().Name()
	if declared := classesOf(found.Member().Type(), declaring, readObjects); !declared.Open {
		return declared, nil
	}
	source, release, err := s.x.Parsed(declaring)
	if err != nil {
		return unknownClasses(), err
	}
	_, result := s.inspect(source, s.analyzers)
	if result == nil {
		return unknownClasses(), release()
	}
	resolved := Classes{}
	ast.Walk(source.Tree().Program().Node(), func(n ast.Node) bool {
		method, ok := ast.As[ast.Method](n)
		if !ok {
			return true
		}
		if method.Span() == found.Member().Span() && !method.Body().IsNil() {
			for _, value := range returnsOf(method.Body().Node()) {
				resolved = resolved.and(classesOf(result.TypeOf(value.ID()), declaring, readObjects))
			}
		}
		return false
	})
	return resolved, release()
}

func (s *Searcher) containerTypes() analyzer.Extensions {
	if !s.x.Hierarchy().Exists(laravelContainer) {
		return analyzer.Extensions{}
	}
	return containerTypes{table: s.container}.extensions()
}

func (t containerTypes) extensions() analyzer.Extensions {
	on := func(methods ...string) []analyzer.Callee {
		return slices.Concat(extension.Callees(laravelContainer, methods...), extension.Callees(laravelAppFacade, methods...))
	}
	resolves := slices.Concat([]analyzer.Callee{{Name: functionApp}, {Name: functionMake}}, on(methodMake, "makeWith", functionMake, methodGet, methodOffsetGet))
	return analyzer.Extensions{
		ReturnTypes: extension.ReturnTypes([]extension.Return{{On: resolves, Of: t.made}, {On: on(methodTagged), Of: t.tagged}}),
		Properties:  []analyzer.PropertiesExtension{t},
		ClosureParams: []analyzer.ClosureParamsExtension{containerCallbacks{containerTypes: t, on: on(slices.Concat(
			slices.Collect(maps.Keys(index.Binders)), []string{methodExtend}, subscribing, observing, rebound,
		)...)}},
	}
}

type containerTypes struct{ table func() *container }

func (t containerTypes) made(c analyzer.Call) (types.Type, bool) {
	abstract := extension.Arg(c, 0)
	if abstract.IsNil() {
		return types.Type{}, false
	}
	var classes []string
	for atom := range abstract.Atoms() {
		text, ok := literalText(atom)
		if !ok {
			return types.Type{}, false
		}
		made, ok := t.resolves(text)
		if _, named := t.table().spelled(text); !ok && !named {
			return c.Arena.Mixed(types.MixedAny), true
		}
		if !ok {
			return types.Type{}, false
		}
		classes = append(classes, made...)
	}
	return objectOf(c.Arena, classes), true
}

func (t containerTypes) resolves(abstract string) ([]string, bool) {
	table := t.table()
	if _, named := table.spelled(abstract); named && !table.opaque && !table.decides(abstract) {
		return nil, false
	}
	made, ok := table.made(abstract, nil)
	return made.classes, ok && !made.listed
}

func (t containerTypes) tagged(c analyzer.Call) (types.Type, bool) {
	tag, ok := literalText(extension.Arg(c, 0))
	if !ok {
		return types.Type{}, false
	}
	classes, ok := t.table().taggedWith(tag)
	if !ok {
		return types.Type{}, false
	}
	return c.Arena.Iterable(c.Arena.Mixed(types.MixedAny), objectOf(c.Arena, classes)), true
}

func (t containerTypes) Property(dst *types.Arena, x analyzer.MemberAccess) (types.Type, bool) {
	if !x.Class.Extends(laravelContainer) {
		return types.Type{}, false
	}
	classes, ok := t.resolves(x.Name)
	if !ok {
		return types.Type{}, false
	}
	return objectOf(dst, classes), true
}

func objectOf(dst *types.Arena, classes []string) types.Type {
	made := make([]types.Type, len(classes))
	for i, class := range classes {
		made[i] = dst.Named(class, types.Exact)
	}
	return dst.Union(made...)
}

type containerCallbacks struct {
	containerTypes
	on []analyzer.Callee
}

func (t containerCallbacks) Callees() []analyzer.Callee { return t.on }

func (t containerCallbacks) ClosureParams(c analyzer.Call, arg int) ([]types.Type, bool) {
	application := t.application(c)
	_, binds := fold.Lookup(index.Binders, c.Callee.Name)
	if binds && arg <= serviceClosure {
		return []types.Type{application, c.Arena.MixedArray(types.MaybeEmpty)}, true
	}
	if arg != serviceClosure {
		return nil, false
	}
	abstract, ok := literalText(extension.Arg(c, 0))
	if !ok {
		return nil, false
	}
	switch service := t.service(c, abstract); {
	case listed(observing, c.Callee.Name):
		return []types.Type{c.Arena.String(0), c.Arena.MixedArray(types.MaybeEmpty), application}, true
	case listed(rebound, c.Callee.Name):
		return []types.Type{application, service}, true
	default:
		return []types.Type{service, application}, true
	}
}

func (t containerCallbacks) application(c analyzer.Call) types.Type {
	if made, ok := t.table().made(scripts.ApplicationKey, nil); ok {
		return objectOf(c.Arena, made.classes)
	}
	return c.Arena.Named(laravelContainer, types.Exact)
}

func (t containerCallbacks) service(c analyzer.Call, abstract string) types.Type {
	table := t.table()
	resolve := func(abstract string) (resolution, bool) { return table.made(abstract, nil) }
	if strings.EqualFold(c.Callee.Name, methodExtend) {
		resolve = table.extenderInput
	}
	made, ok := resolve(abstract)
	if !ok || made.listed {
		return c.Arena.Mixed(types.MixedAny)
	}
	return objectOf(c.Arena, made.classes)
}
