package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/evaluate"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	classHasEvents            = `Illuminate\Database\Eloquent\Concerns\HasEvents`
	methodFireModelEvent      = "fireModelEvent"
	methodFireCustomEvent     = "fireCustomModelEvent"
	methodAddObservableEvents = "addObservableEvents"
	methodObservableEvents    = "getObservableEvents"
	propertyObservables       = "observables"
)

type firing struct {
	class, method, event string
	customClass          bool
}

type observableEvent struct {
	class, event string
	unread       bool
}

type fired struct {
	firings     []firing
	observables []observableEvent
}

func (f fired) and(other fired) fired {
	return fired{firings: slices.Concat(f.firings, other.firings), observables: slices.Concat(f.observables, other.observables)}
}

func (s *hookScan) fires(call ast.MethodCall) {
	name, ok := codex.MemberName(call.Name(), s.source.Src)
	if !ok || s.class == "" || s.method == "" || !codex.IsThis(call.Object(), s.source.Src) {
		return
	}
	args := call.Args().Args()
	custom := strings.EqualFold(name, methodFireCustomEvent)
	switch {
	case custom || strings.EqualFold(name, methodFireModelEvent):
		if args.Len() == 0 {
			return
		}
		if event, ok := s.text(args.At(0).Value()); ok {
			s.found.fired.firings = append(s.found.fired.firings, firing{class: s.class, method: s.method, event: event, customClass: custom})
		}
	case strings.EqualFold(name, methodAddObservableEvents) && constructs(s.method):
		for _, arg := range args.All() {
			s.observes(arg.Value())
		}
	}
}

func constructs(method string) bool {
	return strings.EqualFold(method, token.TextConstructor) || strings.HasPrefix(strings.ToLower(method), prefixInitialize)
}

func (s *hookScan) observes(events ast.Expr) {
	if list, ok := ast.As[ast.Array](events); ok {
		for _, item := range list.Items().All() {
			if !item.IsNil() {
				s.observes(item.Value())
			}
		}
		return
	}
	event, ok := s.text(events)
	s.found.fired.observables = append(s.found.fired.observables, observableEvent{class: s.class, event: event, unread: !ok})
}

type observables struct {
	known []string
	open  bool
}

func (l *eventWiring) observables() map[string]observables {
	found := map[string]observables{}
	for _, model := range l.f.h.Descendants(index.EloquentModel) {
		declaring, ok := l.f.h.Declaring(target.Method, model, methodObservableEvents)
		if !ok || strings.EqualFold(declaring, classHasEvents) || strings.EqualFold(declaring, index.EloquentModel) {
			continue
		}
		var events observables
		for _, alternative := range l.called(model, methodObservableEvents).Values() {
			events.open = events.open || alternative.Kind != evaluate.Array
			for _, entry := range alternative.Entries {
				for _, event := range entry.Value.Values() {
					if event.Kind == evaluate.Text {
						events.known = append(events.known, event.Text)
					} else {
						events.open = true
					}
				}
			}
		}
		found[strings.ToLower(model)] = events
	}
	return found
}

func (f *framework) holds(model, class string) bool {
	return f.h.Is(model, class) || f.h.UsesTrait(model, class)
}

func (f *framework) observable(model, event string) (target.Resolution, bool) {
	if overridden, ok := f.listeners.observables[strings.ToLower(model)]; ok {
		if slices.Contains(overridden.known, event) {
			return target.Typed, true
		}
		return target.ByName, overridden.open
	}
	if declared, ok := f.h.Lookup(target.Property, model, propertyObservables); ok && slices.Contains(listedStrings(declared.Member().Value()), event) {
		return target.Typed, true
	}
	unread := false
	for _, o := range f.fired.observables {
		if !f.holds(model, o.class) {
			continue
		}
		if o.event == event && !o.unread {
			return target.Typed, true
		}
		unread = unread || o.unread
	}
	return target.UnresolvedName, unread
}

func (f *framework) firedBy(model, event string, customClass bool, r target.Resolution) []hookedModel {
	var methods []string
	for _, fires := range f.fired.firings {
		if fires.event == event && (customClass || !fires.customClass) && f.holds(model, fires.class) {
			methods = append(methods, fires.method)
		}
	}
	if len(methods) == 0 {
		return nil
	}
	return []hookedModel{{model: model, fires: sortedSet(methods), resolution: r}}
}

func (f *framework) customEvents(class, method string, shared bool, listens []heardEvent) []hookedModel {
	var found []hookedModel
	if _, standard := callsOf(method); shared && !standard {
		for _, model := range sortedSet(f.observers[strings.ToLower(class)]) {
			if r, ok := f.observable(model, method); ok {
				found = append(found, f.firedBy(model, method, false, r)...)
			}
		}
	}
	for _, e := range listens {
		event, model, ok := strings.Cut(strings.TrimPrefix(e.name, eloquentEvent), eloquentEventSeparator)
		if _, standard := callsOf(event); e.kind == eventNamed && strings.HasPrefix(e.name, eloquentEvent) && ok && !standard {
			found = append(found, f.firedBy(model, event, false, e.resolution)...)
		}
	}
	for _, d := range f.dispatched {
		if _, standard := callsOf(d.event); standard {
			continue
		}
		if r, ok := f.heardAs(listens, d.eventClass); ok {
			found = append(found, f.firedBy(d.model, d.event, true, r)...)
		}
	}
	return found
}
