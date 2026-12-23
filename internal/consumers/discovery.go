package consumers

import (
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/evaluate"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	classShouldBeDiscovered  = `Illuminate\Contracts\Events\ShouldBeDiscovered`
	methodShouldBeDiscovered = "shouldBeDiscovered"
	methodShouldDiscover     = "shouldDiscoverEvents"
	methodDiscoverWithin     = "discoverEventsWithin"
	directoryListeners       = "Listeners"
)

type discoveryPaths struct {
	patterns []string
	unknown  bool
}

func pathsOf(value evaluate.Possible) discoveryPaths {
	var paths discoveryPaths
	for _, alternative := range value.Values() {
		switch alternative.Kind {
		case evaluate.Text:
			paths.patterns = append(paths.patterns, alternative.Text)
		case evaluate.Array:
			for _, entry := range alternative.Entries {
				for _, element := range entry.Value.Values() {
					paths.patterns = append(paths.patterns, element.Text)
					paths.unknown = paths.unknown || element.Kind != evaluate.Text
				}
			}
		case evaluate.Null:
		default:
			paths.unknown = true
		}
	}
	return paths
}

func (p discoveryPaths) and(other discoveryPaths) discoveryPaths {
	return discoveryPaths{patterns: slices.Concat(p.patterns, other.patterns), unknown: p.unknown || other.unknown}
}

func (p discoveryPaths) contain(root, file string) bool {
	parts := strings.Split(file, token.TextPathSeparator)
	return p.unknown || slices.ContainsFunc(p.patterns, func(pattern string) bool {
		if !path.IsAbs(pattern) {
			pattern = path.Join(root, pattern)
		}
		wanted := strings.Split(path.Clean(pattern), token.TextPathSeparator)
		if len(parts) <= len(wanted) {
			return false
		}
		for i, part := range wanted {
			if !matchesPattern(part, parts[i]) {
				return false
			}
		}
		return true
	})
}

type discoverySettings struct {
	configured, disabled, guessed bool
	paths                         *discoveryPaths
}

func (d discoverySettings) byFramework() bool { return d.configured && !d.disabled }

func (d *discoverySettings) configure(found evaluate.Found) {
	switch found.Registering {
	case evaluate.DisablesDiscovery:
		d.disabled = true
	case evaluate.Configures:
		d.configured = true
	case evaluate.GuessesClassNames:
		d.guessed = true
	case evaluate.SetsDiscoveryPaths:
		paths := pathsOf(found.Given[0])
		d.paths = &paths
	case evaluate.AddsDiscoveryPaths:
		paths := pathsOf(found.Given[0])
		if d.paths != nil {
			paths = d.paths.and(paths)
		}
		d.paths = &paths
	case evaluate.WithEvents:
		d.configured = true
		discover := found.Given[0]
		d.disabled = d.disabled || discover.HasBool(false)
		if slices.ContainsFunc(discover.Values(), func(v evaluate.Value) bool { return v.Kind != evaluate.Bool }) {
			paths := pathsOf(discover)
			d.paths = &paths
		}
	}
}

func certainly(value evaluate.Possible) (target.Resolution, bool) {
	if !value.HasBool(true) {
		return target.ByName, value.Has(evaluate.Unknown)
	}
	if len(value.Values()) > 1 {
		return target.ByName, true
	}
	return target.Typed, true
}

func (l *eventWiring) discover(providers, defaults []string) {
	paths := discoveryPaths{patterns: defaults}
	if l.discovery.paths != nil {
		paths = *l.discovery.paths
	}
	for _, provider := range providers {
		if within, r, ok := l.providerDiscovery(provider, paths); ok {
			l.discovered(within, r)
		}
	}
	if l.discovery.byFramework() {
		l.discovered(paths, target.Typed)
	}
}

func (l *eventWiring) providerDiscovery(provider string, paths discoveryPaths) (discoveryPaths, target.Resolution, bool) {
	should, ok := l.f.h.Declaring(target.Method, provider, methodShouldDiscover)
	within, discovers := l.f.h.Declaring(target.Method, provider, methodDiscoverWithin)
	if !ok || !discovers || strings.EqualFold(should, evaluate.ClassEventProvider) {
		return discoveryPaths{}, 0, false
	}
	r, ok := certainly(l.called(provider, methodShouldDiscover))
	if ok && !strings.EqualFold(within, evaluate.ClassEventProvider) {
		paths = pathsOf(l.called(provider, methodDiscoverWithin))
	}
	return paths, r, ok
}

func (l *eventWiring) discovered(paths discoveryPaths, r target.Resolution) {
	if paths.unknown || l.discovery.guessed {
		r = target.ByName
	}
	for _, class := range l.f.h.Classes() {
		declared, ok := l.f.h.Declaration(class)
		if !ok || !l.f.h.Declares(class) || declared.Kind() != symbols.Class || !l.f.h.Instantiable(class) || !paths.contain(l.project.Root(), declared.File().Path()) {
			continue
		}
		certain, discoverable := target.Typed, true
		if l.f.basedOn(class, classShouldBeDiscovered) {
			should := l.called(class, methodShouldBeDiscovered)
			if certain, discoverable = certainly(should); !discoverable && !should.HasBool(false) {
				certain, discoverable = target.ByName, true
			}
		}
		if discoverable {
			l.discoveredMethods(class, r.Max(certain))
		}
	}
}

func (l *eventWiring) discoveredMethods(class string, r target.Resolution) {
	k, _ := l.f.h.Class(class)
	for look := range k.Members() {
		m := look.Member()
		if m.Kind() != symbols.Method || m.Visibility() != symbols.Public || !strings.HasPrefix(m.Name(), methodHandle) && m.Name() != token.TextInvoke {
			continue
		}
		for param := range m.Params() {
			for _, name := range classesOf(param.Type(), class, readObjects).Known {
				l.add(l.f.classify(name), handler{class: class, method: m.Name()}, r)
			}
			break
		}
	}
}
