package consumers

import (
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
	"github.com/stubbedev/opcov/internal/views"
)

type memberRef struct{ class, method string }

func refOf(class, method string) memberRef {
	return memberRef{strings.ToLower(class), strings.ToLower(method)}
}

type handler struct {
	at    memberRef
	class string
	event string
}

type framework struct {
	h              *index.Hierarchy
	analysedClass  func(class string) string
	observers      map[string][]string
	closures       map[memberRef][]hookedModel
	dispatched     []dispatchedEvent
	commands       map[string]command
	handlers       []handler
	listeners      map[string]bool
	creatorMethods map[string][]string
	gate           gate
	routes         routes.Table
	global         routes.GlobalMiddleware
	pest           *pestCases
	queue          queue
	extensions     []ruleExtension
	scopes         []globalScope
	resolvers      []registeredName
	providers      map[memberRef][]providerReach
	registry       registry
	through        sync.Map
	servers        map[string]primitives
	narrowed       map[int]*facts
	supply         func() *supply
	views          *views.Catalog
	listening      map[string]listening
	configuration  scripts.Configuration
	data           func() []dataClass
	checkers       sync.Pool
}

func newFramework(h *index.Hierarchy, catalog *views.Catalog, all []*hooks) *framework {
	f := &framework{
		h: h, observers: map[string][]string{}, closures: map[memberRef][]hookedModel{}, commands: map[string]command{}, listeners: map[string]bool{},
		creatorMethods: map[string][]string{}, gate: mergeGates(all), queue: mergeQueues(all), registry: newRegistry(),
		views: catalog, listening: map[string]listening{},
	}
	for _, c := range creators {
		f.creatorMethods[c.used] = f.methodsOf(c.used)
	}
	subscribers := map[string]bool{}
	for _, found := range all {
		for _, o := range found.observers {
			if o.provider != "" && !h.Is(o.provider, classEventProvider) {
				continue
			}
			key := strings.ToLower(o.observer)
			f.observers[key] = append(f.observers[key], o.model)
		}
		for _, c := range found.closures {
			key := refOf(c.owner, c.method)
			f.closures[key] = append(f.closures[key], hookedModel{model: c.model, events: []string{c.event}, resolution: target.Typed})
		}
		f.dispatched = append(f.dispatched, found.dispatched...)
		for _, l := range found.listening {
			f.listening[strings.ToLower(l.class)] = l
		}
		f.extensions = append(f.extensions, found.extensions...)
		f.scopes = append(f.scopes, found.scopes...)
		f.resolvers = append(f.resolvers, found.resolvers...)
		for _, c := range found.commands {
			key := strings.ToLower(c.class)
			if kept, ok := f.commands[key]; !ok || c.from < kept.from {
				f.commands[key] = c
			}
		}
		for _, r := range found.registrations {
			if h.Is(r.provider, classEventProvider) {
				class, method, ok := strings.Cut(r.listener, routes.ActionSeparator)
				if !ok {
					method = f.entryMethod(class, methodHandle)
				}
				f.listen(class, method, r.event)
			}
		}
		for _, s := range found.subscriptions {
			if h.Is(s.provider, classEventProvider) {
				subscribers[strings.ToLower(s.subscriber)] = true
			}
		}
	}
	for _, found := range all {
		for _, s := range found.subscribed {
			if subscribers[strings.ToLower(s.subscriber)] {
				f.listen(s.class, s.method, s.event)
			}
		}
	}
	f.servers = f.primitivesOf(all)
	f.data = sync.OnceValue(f.dataClasses)
	f.checkers.New = func() any { return types.NewChecker(h.Codebase()) }
	return f
}

func (f *framework) listen(class, method, event string) {
	f.handlers = append(f.handlers, handler{at: refOf(class, method), class: class, event: event})
	f.listeners[strings.ToLower(class)] = true
}

func (f *framework) entryMethod(class, method string) string {
	if strings.EqualFold(method, methodHandle) {
		if _, ok := f.h.Declaring(target.Method, class, methodHandle); !ok {
			if _, invoked := f.h.Declaring(target.Method, class, token.TextInvoke); invoked {
				return token.TextInvoke
			}
		}
	}
	return method
}

func (f *framework) hookName(class, method string) string {
	if !strings.EqualFold(method, token.TextInvoke) {
		return method
	}
	if _, ok := f.h.Declaring(target.Method, class, methodHandle); ok {
		return method
	}
	return methodHandle
}

type hooked struct {
	requires []string
	members  []string
}

func listed(list []string, wanted string) bool {
	return slices.ContainsFunc(list, func(name string) bool { return strings.EqualFold(name, wanted) })
}

func (f *framework) basedOn(class, ancestor string) bool {
	return f.h.Exists(ancestor) && (f.h.Is(class, ancestor) || f.h.UsesTrait(class, ancestor))
}

func (f *framework) hooked(hooks []hooked, class, method string) bool {
	return slices.ContainsFunc(hooks, func(h hooked) bool {
		return listed(h.members, method) && !slices.ContainsFunc(h.requires, func(ancestor string) bool { return !f.basedOn(class, ancestor) })
	})
}

func (f *framework) classify(name string) event {
	switch {
	case strings.Contains(name, eventWildcard):
		return event{kind: eventPattern, name: name}
	case f.h.Exists(name):
		k, _ := f.h.Class(name)
		return event{kind: eventClass, name: k.Name()}
	}
	return event{kind: eventNamed, name: name}
}

func (f *framework) listens(class, method string) []event {
	var found []event
	for _, h := range f.handlers {
		if h.at.method != strings.ToLower(method) {
			continue
		}
		declaring, ok := f.h.Declaring(target.Method, h.class, method)
		if ok && strings.EqualFold(declaring, class) {
			found = append(found, f.classify(h.event))
		}
	}
	return found
}

func (f *framework) listenedAnywhere(class string) bool { return f.listeners[strings.ToLower(class)] }

func (f *framework) busJob(class string) bool {
	if f.h.UsesTrait(class, classBusDispatchable) || f.queue.scheduled[strings.ToLower(class)] {
		return true
	}
	return f.basedOn(class, classShouldQueue) &&
		!slices.ContainsFunc(wrappedJobs, func(wrapper string) bool { return f.basedOn(class, wrapper) }) &&
		!f.listenedAnywhere(class)
}

func (f *framework) heardAs(listens []event, name string) (target.Resolution, bool) {
	best, found := target.Resolution(0), false
	for _, e := range listens {
		if !e.hears(f.h, name) {
			continue
		}
		r := target.Typed
		if e.kind == eventAny {
			r = target.ByName
		}
		if !found || r < best {
			best, found = r, true
		}
	}
	return best, found
}

func queriedModels(h *index.Hierarchy, dst *types.Arena, t types.Type, this string) Classes {
	if t.IsNil() {
		return unknownClasses()
	}
	open := classesOf(t, this, readObjects).Open
	var models []string
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindNamed {
			continue
		}
		k, ok := h.Class(atom.Class())
		if !ok {
			continue
		}
		for _, q := range queriedTemplates {
			found, ok := templatedModels(h, dst, k, atom, q, this)
			if !ok {
				continue
			}
			open = open || found.Open
			models = append(models, found.Known...)
		}
	}
	return Classes{Known: sortedSet(models), Open: open}
}

func templatedModels(h *index.Hierarchy, dst *types.Arena, k codex.Class, atom types.Type, q queried, this string) (Classes, bool) {
	arg, ok := templateArgument(h, dst, k, atom, q)
	if !ok {
		return Classes{}, false
	}
	found := classesOf(arg, this, readObjects)
	concrete := slices.DeleteFunc(slices.Clone(found.Known), func(name string) bool { return strings.EqualFold(name, index.EloquentModel) })
	return Classes{Known: concrete, Open: found.Open || len(concrete) == 0}, true
}

type queried struct{ ancestor, template string }

func templateArgument(h *index.Hierarchy, dst *types.Arena, k codex.Class, named types.Type, q queried) (types.Type, bool) {
	ancestor, ok := h.Class(q.ancestor)
	if !ok {
		return types.Type{}, false
	}
	at := templateIndex(ancestor.Decl(), q.template)
	if at < 0 {
		return types.Type{}, false
	}
	if strings.EqualFold(k.Name(), ancestor.Name()) {
		if at >= named.Len() {
			return types.Type{}, false
		}
		return named.At(at), true
	}
	args, ok := k.ArgsOf(ancestor.Name())
	if !ok || at >= len(args) {
		return types.Type{}, false
	}
	return dst.Map(args[at], k.Binding(dst, named)), true
}

func templateIndex(decl codex.ClassLike, name string) int {
	at := 0
	for t := range decl.Templates() {
		if t.Name() == name {
			return at
		}
		at++
	}
	return -1
}
