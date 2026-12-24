package consumers

import (
	"cmp"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/evaluate"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const methodListens = "listens"

var beforeBooting = []string{token.TextConstructor, "register"}

type handlerKind uint8

const (
	resolvedHandler handlerKind = iota
	directHandler
	enclosingHandler
	functionHandler
)

type handler struct {
	class, method string
	kind          handlerKind
}

type listenerRegistration struct {
	event      event
	handler    handler
	resolution target.Resolution
}

type heardEvent struct {
	event
	resolution target.Resolution
}

type listeners struct {
	registrations []listenerRegistration
	observables   map[string]observables
}

type pendingSubscriber struct {
	subscriber evaluate.Possible
	resolution target.Resolution
}

type eventWiring struct {
	f          *framework
	providers  registeredProviders
	evaluator  *evaluate.Evaluator
	project    *index.Project
	added      map[listenerRegistration]bool
	discovery  discoverySettings
	subscribes []pendingSubscriber
}

func (f *framework) eventProviders(registered []scripts.Provider) []string {
	var found []string
	for _, provider := range registered {
		if f.h.Instantiable(provider.Class) && f.h.Is(provider.Class, evaluate.ClassEventProvider) {
			found = append(found, f.h.Canonical(provider.Class))
		}
	}
	return found
}

func (l *eventWiring) collect(announcing []*index.Source, cache *index.Source, discovered []string) listeners {
	for _, source := range announcing {
		if l.runs(source) {
			l.evaluator.Registrations(source)
		}
	}
	l.take(target.Typed)
	providers := l.f.eventProviders(l.providers.classes)
	for _, provider := range providers {
		held := l.evaluator.Properties(provider, beforeBooting...)
		for _, property := range []string{propertyListen, propertySubscribe} {
			if value, ok := held[property]; ok {
				l.evaluator.Assume(provider, property, value)
			}
		}
		l.take(target.Typed)
	}
	var cached evaluate.Possible
	if cache != nil {
		cached = l.evaluator.Returned(cache)
	}
	for _, provider := range providers {
		if cache != nil {
			l.mapped(cachedEvents(cached, provider))
		} else {
			l.providerListens(provider)
		}
		for _, listed := range l.property(provider, propertySubscribe).Values() {
			switch listed.Kind {
			case evaluate.Array:
				for _, entry := range listed.Entries {
					l.subscribes = append(l.subscribes, pendingSubscriber{subscriber: entry.Value})
				}
			case evaluate.Null:
			default:
				l.subscribes = append(l.subscribes, pendingSubscriber{subscriber: evaluate.Of(listed)})
			}
		}
	}
	l.subscribers()
	if cache == nil {
		l.discover(providers, discovered)
	} else if l.discovery.byFramework() {
		l.mapped(cachedEvents(cached, evaluate.ClassEventProvider))
	}
	found := listeners{registrations: make([]listenerRegistration, 0, len(l.added)), observables: l.observables()}
	for r := range l.added {
		found.registrations = append(found.registrations, r)
	}
	slices.SortFunc(found.registrations, listenerRegistration.compare)
	return found
}

func (r listenerRegistration) compare(other listenerRegistration) int {
	return cmp.Or(
		cmp.Compare(r.handler.class, other.handler.class), cmp.Compare(r.handler.method, other.handler.method), cmp.Compare(r.handler.kind, other.handler.kind),
		cmp.Compare(r.event.kind, other.event.kind), cmp.Compare(r.event.name, other.event.name), cmp.Compare(r.resolution, other.resolution),
	)
}

func (l *eventWiring) runs(source *index.Source) bool {
	declares := false
	for class := range source.Scan.Classes() {
		if l.providers.execution(class.Name()) != unregistered {
			return true
		}
		declares = true
	}
	return !declares
}

func (l *eventWiring) take(r target.Resolution) {
	for _, found := range l.evaluator.Take() {
		switch found.Registering {
		case evaluate.Listens:
			l.listen(found.Given[0], found.Given[1], r)
		case evaluate.Subscribes:
			l.subscribes = append(l.subscribes, pendingSubscriber{subscriber: found.Given[0], resolution: r})
		default:
			l.discovery.configure(found)
		}
	}
}

func (l *eventWiring) add(e event, h handler, r target.Resolution) {
	l.added[listenerRegistration{event: e, handler: h, resolution: r}] = true
}

func (l *eventWiring) listen(events, listener evaluate.Possible, r target.Resolution) {
	for _, event := range events.Values() {
		if event.Kind == evaluate.Closure {
			for _, class := range event.Events {
				for _, h := range handlersOf(event) {
					l.add(l.f.classify(class), h, r)
				}
			}
			continue
		}
		heard := l.f.eventsOf(event)
		for _, alternative := range listener.Values() {
			for _, h := range handlersOf(alternative) {
				for _, e := range heard {
					l.add(e, h, r)
				}
			}
		}
	}
}

func (f *framework) eventsOf(value evaluate.Value) []event {
	switch value.Kind {
	case evaluate.Text:
		return []event{f.classify(value.Text)}
	case evaluate.Int:
		return []event{{kind: eventNamed, name: strconv.FormatInt(value.Int, 10)}}
	case evaluate.Unknown, evaluate.Object:
		return []event{{kind: eventAny}}
	case evaluate.Array:
		var found []event
		for _, entry := range value.Entries {
			for _, element := range entry.Value.Values() {
				if element.Kind != evaluate.Array && element.Kind != evaluate.Object {
					found = append(found, f.eventsOf(element)...)
				}
			}
		}
		return found
	}
	return nil
}

func handlersOf(value evaluate.Value) []handler {
	switch value.Kind {
	case evaluate.Text:
		class, method, named := strings.Cut(value.Text, routes.ActionSeparator)
		if !named {
			method = methodHandle
		}
		return []handler{{class: strings.TrimPrefix(class, token.TextNamespaceSeparator), method: method}}
	case evaluate.Array:
		return pairedHandlers(value)
	case evaluate.Method:
		return []handler{{class: value.Class, method: value.Method, kind: directHandler}}
	case evaluate.Object:
		return []handler{{class: value.Class, method: token.TextInvoke, kind: directHandler}}
	case evaluate.Function:
		return []handler{{method: value.Method, kind: functionHandler}}
	case evaluate.Closure:
		switch {
		case value.Method == "":
			return nil
		case value.Class == "":
			return []handler{{method: value.Method, kind: functionHandler}}
		}
		return []handler{{class: value.Class, method: value.Method, kind: enclosingHandler}}
	case evaluate.Unknown:
		return []handler{{}}
	}
	return nil
}

func pairedHandlers(pair evaluate.Value) []handler {
	var found []handler
	methods := pair.Element(evaluate.Key{Int: 1}).Values()
	for _, callee := range pair.Element(evaluate.Key{}).Values() {
		var h handler
		switch callee.Kind {
		case evaluate.Text:
			h.class = strings.TrimPrefix(callee.Text, token.TextNamespaceSeparator)
		case evaluate.Object:
			h = handler{class: callee.Class, kind: directHandler}
		case evaluate.Unknown:
		default:
			continue
		}
		for _, method := range methods {
			if method.Kind == evaluate.Text || method.Kind == evaluate.Unknown {
				h.method = method.Text
				found = append(found, h)
			}
		}
	}
	return found
}

func (l *eventWiring) property(class, name string) evaluate.Possible {
	if value, ok := l.evaluator.Property(class, name); ok {
		return value
	}
	return evaluate.UnknownValue()
}

func (l *eventWiring) called(class, method string) evaluate.Possible {
	if returned, ok := l.evaluator.Call(class, method); ok {
		return returned
	}
	return evaluate.UnknownValue()
}

func (l *eventWiring) providerListens(provider string) {
	declaring, ok := l.f.h.Declaring(target.Method, provider, methodListens)
	switch {
	case !ok:
	case strings.EqualFold(declaring, evaluate.ClassEventProvider):
		l.mapped(l.property(provider, propertyListen))
	default:
		l.mapped(l.called(provider, methodListens))
	}
}

func cachedEvents(cache evaluate.Possible, provider string) evaluate.Possible {
	var found evaluate.Possible
	for _, alternative := range cache.Values() {
		if alternative.Kind != evaluate.Array {
			found = found.Or(evaluate.UnknownValue())
			continue
		}
		for _, entry := range alternative.Entries {
			if entry.Key.Kind == evaluate.UnknownKey || entry.Key.Kind == evaluate.TextKey && strings.EqualFold(entry.Key.Text, provider) {
				found = found.Or(entry.Value)
			}
		}
	}
	return found
}

func (l *eventWiring) mapped(mapping evaluate.Possible) {
	for _, alternative := range mapping.Values() {
		switch alternative.Kind {
		case evaluate.Unknown:
			l.listen(evaluate.UnknownValue(), evaluate.UnknownValue(), target.Typed)
		case evaluate.Array:
			for _, entry := range alternative.Entries {
				for _, listed := range entry.Value.Values() {
					switch listed.Kind {
					case evaluate.Unknown:
						l.listen(entry.Key.Value(), evaluate.UnknownValue(), target.Typed)
					case evaluate.Array:
						for _, listener := range listed.Entries {
							l.listen(entry.Key.Value(), listener.Value, target.Typed)
						}
					}
				}
			}
		}
	}
}

func (l *eventWiring) subscribers() {
	done := map[string]target.Resolution{}
	open := false
	for len(l.subscribes) > 0 {
		last := len(l.subscribes) - 1
		next := l.subscribes[last]
		l.subscribes = l.subscribes[:last]
		alternatives := next.subscriber.Values()
		if len(alternatives) > 1 {
			next.resolution = next.resolution.Max(target.ByName)
		}
		for _, alternative := range alternatives {
			class := alternative.Class
			switch alternative.Kind {
			case evaluate.Unknown:
				open = true
				continue
			case evaluate.Text:
				class = alternative.Text
			case evaluate.Object:
			default:
				continue
			}
			if class = l.f.h.Canonical(class); !l.f.h.Exists(class) {
				continue
			}
			if previous, ok := done[class]; ok && previous <= next.resolution {
				continue
			}
			done[class] = next.resolution
			l.subscribe(class, next.resolution)
		}
		if len(l.subscribes) == 0 && open {
			open = false
			for _, class := range l.potentialSubscribers() {
				if _, ok := done[class]; !ok {
					l.subscribes = append(l.subscribes, pendingSubscriber{subscriber: evaluate.TextOf(class), resolution: target.ByName})
				}
			}
		}
	}
}

func (l *eventWiring) potentialSubscribers() []string {
	var found []string
	for _, class := range l.f.h.Classes() {
		if l.f.h.Declares(class) && l.f.h.Instantiable(class) && publicMethod(l.f.h, class, evaluate.MethodSubscribe) {
			found = append(found, class)
		}
	}
	return found
}

func (l *eventWiring) subscribe(subscriber string, r target.Resolution) {
	returned, ok := l.evaluator.Call(subscriber, evaluate.MethodSubscribe, evaluate.DispatcherValue())
	l.take(r)
	if !ok {
		l.add(event{kind: eventAny}, handler{class: subscriber}, target.ByName)
		return
	}
	for _, alternative := range returned.Values() {
		switch alternative.Kind {
		case evaluate.Unknown:
			l.add(event{kind: eventAny}, handler{}, target.ByName)
		case evaluate.Array:
			for _, entry := range alternative.Entries {
				for _, listed := range entry.Value.Values() {
					l.subscribed(subscriber, entry.Key.Value(), listed, r)
				}
			}
		}
	}
}

func (l *eventWiring) subscribed(subscriber string, events evaluate.Possible, listed evaluate.Value, r target.Resolution) {
	listeners := []evaluate.Value{listed}
	if listed.Kind == evaluate.Array {
		listeners = nil
		for _, entry := range listed.Entries {
			listeners = append(listeners, entry.Value.Values()...)
		}
	}
	for _, listener := range listeners {
		handlers := handlersOf(listener)
		if listener.Kind == evaluate.Text {
			if _, ok := l.f.h.Declaring(target.Method, subscriber, listener.Text); ok {
				handlers = []handler{{class: subscriber, method: listener.Text}}
			}
		}
		for _, h := range handlers {
			for _, key := range events.Values() {
				for _, e := range l.f.eventsOf(key) {
					l.add(e, h, r)
				}
			}
		}
	}
}

func (h handler) reaches(f *framework, class, method string) (target.Resolution, bool) {
	declares := func(name string) bool {
		declaring, ok := f.h.Declaring(target.Method, h.class, name)
		return ok && strings.EqualFold(declaring, class)
	}
	switch {
	case h.kind == functionHandler:
		return 0, false
	case h.kind == enclosingHandler:
		return target.Typed, strings.EqualFold(h.class, class) && strings.EqualFold(h.method, method)
	case h.class == "":
		return target.ByName, h.method == "" || strings.EqualFold(h.method, method) || h.kind == resolvedHandler && strings.EqualFold(method, token.TextInvoke)
	case h.method == "":
		return target.ByName, declares(method)
	}
	invoked := h.method
	if _, ok := f.h.Lookup(target.Method, h.class, invoked); !ok && h.kind == resolvedHandler {
		invoked = token.TextInvoke
	}
	return target.Typed, strings.EqualFold(invoked, method) && declares(invoked)
}

func (h handler) reachesFunction(function string) (target.Resolution, bool) {
	if h == (handler{}) {
		return target.ByName, true
	}
	return target.Typed, h.kind == functionHandler && strings.EqualFold(h.method, function)
}

func (l listeners) heard(reached func(handler) (target.Resolution, bool)) []heardEvent {
	best := map[event]target.Resolution{}
	var found []heardEvent
	for _, r := range l.registrations {
		reaches, ok := reached(r.handler)
		if !ok {
			continue
		}
		resolution := reaches.Max(r.resolution)
		if kept, ok := best[r.event]; !ok {
			found = append(found, heardEvent{event: r.event})
		} else if kept <= resolution {
			continue
		}
		best[r.event] = resolution
	}
	for i, e := range found {
		found[i].resolution = best[e.event]
	}
	return found
}

func (f *framework) listens(t target.Target) []heardEvent {
	if t.Class == "" {
		return f.listeners.heard(func(h handler) (target.Resolution, bool) { return h.reachesFunction(t.Member) })
	}
	_, private := f.h.Private(target.Method, t.Class, t.Member)
	return f.listeners.heard(func(h handler) (target.Resolution, bool) {
		if private && h.kind != enclosingHandler {
			return 0, false
		}
		return h.reaches(f, t.Class, t.Member)
	})
}

func (f *framework) handledBy(class string) []heardEvent {
	k, ok := f.h.Class(class)
	if !ok {
		return nil
	}
	return f.listeners.heard(func(h handler) (target.Resolution, bool) {
		best, found := target.Resolution(0), false
		for look := range k.Members() {
			if look.Member().Kind() != symbols.Method {
				continue
			}
			if r, ok := h.reaches(f, class, look.Name()); ok && (!found || r < best) {
				best, found = r, true
			}
		}
		return best, found
	})
}

type parsedFiles struct {
	x        *index.Index
	readable func(class string) bool
	sources  map[string]*index.Source
	releases []func() error
	untyped  []Untyped
}

func (p *parsedFiles) class(class string) (*index.Source, bool) {
	k, ok := p.x.Hierarchy().Class(class)
	if !ok {
		return nil, false
	}
	abs := k.Decl().File().Path()
	if source, ok := p.x.Source(p.x.Project().Relative(abs)); ok {
		return source, true
	}
	if !p.readable(class) {
		return nil, false
	}
	source, ok, err := p.file(abs)
	if err != nil {
		p.untyped = append(p.untyped, Untyped{Path: p.x.Project().Relative(abs), Error: err.Error()})
	}
	return source, ok
}

func (p *parsedFiles) file(abs string) (*index.Source, bool, error) {
	if source, ok := p.sources[abs]; ok {
		return source, source != nil, nil
	}
	source, release, err := p.x.ParsedFile(abs)
	p.sources[abs] = source
	if err != nil {
		return nil, false, err
	}
	p.releases = append(p.releases, release)
	return source, true, nil
}

func (p *parsedFiles) close() {
	for _, release := range p.releases {
		if err := release(); err != nil {
			p.untyped = append(p.untyped, Untyped{Error: err.Error()})
		}
	}
}

func (s *Searcher) typeOf(source *index.Source) evaluate.TypeOf {
	_, result := s.inspect(source, s.analyzers)
	if result == nil {
		return func(ast.Expr) types.Type { return types.Type{} }
	}
	return func(e ast.Expr) types.Type { return result.TypeOf(e.ID()) }
}

func (s *Searcher) listenersOf(f *framework) *storedListeners {
	if s.heldListeners != "" {
		return listenersCodec().Thaw(s.heldListeners)
	}
	found, untyped := s.newListeners(f)
	s.listened = &storedListeners{found: found, untyped: untyped}
	return s.listened
}

func (s *Searcher) newListeners(f *framework) (found listeners, untyped []Untyped) {
	providers := s.providers()
	files := &parsedFiles{x: s.x, readable: providers.runs, sources: map[string]*index.Source{}}
	project, layout := s.x.Project(), s.x.Layout()
	wiring := &eventWiring{
		f: f, providers: providers, project: project, added: map[listenerRegistration]bool{},
		evaluator: evaluate.New(evaluate.Context{Hierarchy: f.h, App: layout.App(), Base: layout.Base(), Parsed: files.class, Inspect: s.typeOf}),
	}
	var announcing []*index.Source
	for i, scanned := range s.hooks {
		if scanned.announces {
			announcing = append(announcing, s.x.Sources()[i])
		}
	}
	events := layout.EventsCache(project)
	cache, _, err := files.file(events)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		files.untyped = append(files.untyped, Untyped{Path: project.Relative(events), Error: err.Error()})
	}
	found = wiring.collect(announcing, cache, []string{path.Join(layout.App(), directoryListeners)})
	files.close()
	return found, files.untyped
}
