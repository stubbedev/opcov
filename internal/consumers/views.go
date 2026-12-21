package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
	"github.com/stubbedev/opcov/internal/views"
)

const (
	classFactoryContract  = `Illuminate\Contracts\View\Factory`
	classResponseFactory  = `Illuminate\Contracts\Routing\ResponseFactory`
	classLivewireOn       = `Livewire\Attributes\On`
	classLivewireComputed = `Livewire\Attributes\Computed`
	propertyListeners     = "listeners"
	methodGetListeners    = "getListeners"
	methodResolve         = "resolve"
	methodResolveView     = "resolveView"
	composingPrefix       = "composing: "
	composedSeparator     = ", "
	placeholderOpen       = '{'
	placeholderClose      = '}'
)

var viewCallers = []caller{
	{channel: viewChannel, function: functionView},
	{channel: viewChannel, class: classViewFacade, methods: []string{"make", "first", "renderWhen", "renderUnless", "renderEach"}},
	{channel: viewChannel, class: classFactoryContract, methods: []string{"make", "first"}},
	{channel: viewChannel, class: views.ClassFactory, methods: []string{"make", "first", "renderWhen", "renderUnless", "renderEach", "startComponent"}},
	{channel: viewChannel, class: classResponseFactory, methods: []string{"view"}},
	{channel: viewChannel, class: classMailable, methods: mailed},
	{channel: viewChannel, class: classMailMessage, methods: mailed},
	{channel: livewireChannel, class: views.ClassLivewireComponent, methods: []string{methodDispatch}},
}

type handledEvent struct{ event, handler string }

type listening struct {
	class   string
	events  []handledEvent
	unknown bool
}

func (s *hookScan) livewireListeners(m ast.Method) {
	if s.class == "" || !strings.EqualFold(s.method, methodGetListeners) || m.Body().IsNil() {
		return
	}
	found := listening{class: s.class, unknown: true}
	defer func() { s.found.listening = append(s.found.listening, found) }()
	value, ok := returnedValue(m.Body())
	if !ok {
		return
	}
	array, ok := ast.As[ast.Array](value)
	if !ok {
		return
	}
	var events []handledEvent
	for _, item := range array.Items().All() {
		if item.IsNil() || item.Unpack() {
			return
		}
		handler, ok := ast.StringValue(item.Value(), s.source.Src)
		if !ok {
			return
		}
		event := handler
		if !item.Key().IsNil() {
			if event, ok = ast.StringValue(item.Key(), s.source.Src); !ok {
				return
			}
		}
		events = append(events, handledEvent{event: event, handler: handler})
	}
	found = listening{class: s.class, events: events}
}

type viewUse struct{ class, property string }

func (v viewUse) reached(f *framework, o occurrence) (target.Resolution, bool) {
	r, ok := o.(readProperty)
	if !ok || r.member != v.property {
		return 0, false
	}
	return anyIs(f.h, r.receivers, v.class)
}

func (v viewUse) needles(*framework) []string { return []string{v.property} }

func (f *framework) viewTriggers(name string) []trigger {
	var occasions []occasion
	for _, alias := range f.views.Aliases(name) {
		for _, class := range f.views.Renderers(alias) {
			occasions = append(occasions, call{side: instanceSide, class: class, members: []string{methodResolveView, methodRender}})
		}
		occasions = append(occasions, announced{channel: viewChannel, event: event{kind: eventNamed, name: alias}})
	}
	return []trigger{{occasions: occasions, resolution: target.Typed}}
}

func normalizedView(view string) string {
	return strings.ReplaceAll(view, viewPathSeparator, viewNameSeparator)
}

func (f *framework) composed(composer views.Composer) []occasion {
	if !composer.Listed {
		return []occasion{announced{channel: viewChannel, event: event{kind: eventAny}}}
	}
	var occasions []occasion
	for _, view := range composer.Views {
		pattern := normalizedView(view)
		for _, name := range f.views.Rendering(func(rendered string) bool { return matchesPattern(pattern, rendered) }) {
			occasions = append(occasions, announced{channel: viewChannel, event: event{kind: eventNamed, name: name}})
		}
		occasions = append(occasions, announced{channel: viewChannel, event: event{kind: eventPattern, name: pattern}})
	}
	return occasions
}

func (f *framework) composers(class, method string) []trigger {
	var found []trigger
	for _, composer := range f.views.Composers() {
		callback := composer.Callback
		if callback.Kind != views.ClassCallback {
			continue
		}
		runs := strings.EqualFold(method, token.TextConstructor)
		if !runs && strings.EqualFold(method, callback.Method) {
			declaring, ok := f.h.Declaring(target.Method, callback.Class, callback.Method)
			runs = ok && strings.EqualFold(declaring, class)
		}
		if !runs || !f.h.Exists(callback.Class) || !f.h.Is(callback.Class, class) {
			continue
		}
		label := eventWildcard
		if composer.Listed {
			label = strings.Join(composer.Views, composedSeparator)
		}
		found = append(found, trigger{
			cause:      listenerCause{event: event{kind: eventNamed, name: composingPrefix + label}},
			occasions:  f.composed(composer),
			resolution: target.Typed,
		})
	}
	return found
}

func (f *framework) components(class, method string) []trigger {
	if !f.basedOn(class, views.ClassBladeComponent) {
		return nil
	}
	c := call{side: querySide, class: class, members: []string{methodResolve}}
	switch {
	case strings.EqualFold(method, token.TextConstructor):
	case strings.EqualFold(method, methodRender):
		c = call{side: instanceSide, class: class, members: []string{methodResolveView}}
	default:
		return nil
	}
	return []trigger{{occasions: []occasion{c}, resolution: target.Typed}}
}

func (f *framework) attributeValues(class, method, attribute string) ([]string, bool) {
	look, ok := f.h.Lookup(target.Method, class, method)
	if !ok {
		return nil, false
	}
	var values []string
	found := false
	for declared := range look.Member().Attributes() {
		if !strings.EqualFold(declared.Name(), attribute) {
			continue
		}
		found = true
		for _, argument := range shapeItems(declared.Args()) {
			values = append(values, literalTexts(argument)...)
			break
		}
	}
	return values, found
}

func (f *framework) livewire(class string) bool {
	return f.h.Exists(views.ClassLivewireComponent) && (f.h.Is(class, views.ClassLivewireComponent) || f.h.IsTrait(class))
}

func listenedEvent(name string) event {
	if !strings.ContainsRune(name, placeholderOpen) {
		return event{kind: eventNamed, name: name}
	}
	var pattern strings.Builder
	inside := false
	for _, r := range name {
		switch {
		case r == placeholderOpen:
			inside = true
			pattern.WriteString(eventWildcard)
		case r == placeholderClose:
			inside = false
		case !inside:
			pattern.WriteRune(r)
		}
	}
	return event{kind: eventPattern, name: pattern.String()}
}

func (f *framework) legacyListeners(class, method string) []string {
	look, ok := f.h.Lookup(target.Property, class, propertyListeners)
	if !ok {
		return nil
	}
	defaults := look.Member().Value()
	if defaults.IsNil() {
		return nil
	}
	var events []string
	for key, value := range arrayItems(defaults) {
		for _, handler := range literalTexts(value) {
			if !strings.EqualFold(handler, method) {
				continue
			}
			if named, ok := literalText(key); ok {
				events = append(events, named)
				continue
			}
			events = append(events, handler)
		}
	}
	return events
}

func (f *framework) livewireListeners(class, method string, shared bool) []trigger {
	if !f.livewire(class) {
		return nil
	}
	attributed, hasAttribute := f.attributeValues(class, method, classLivewireOn)
	var legacy []string
	open := false
	switch l, ok := f.listening[strings.ToLower(class)]; {
	case ok && l.unknown:
		open = shared
	case ok:
		for _, e := range l.events {
			if strings.EqualFold(e.handler, method) {
				legacy = append(legacy, e.event)
			}
		}
	default:
		legacy = f.legacyListeners(class, method)
	}
	if !hasAttribute && len(legacy) == 0 && !open {
		return nil
	}
	events := sortedSet(slices.Concat(attributed, legacy))
	occasions := []occasion{announced{channel: livewireChannel, event: event{kind: eventAny}}}
	if len(events) > 0 && !open {
		occasions = occasions[:0]
		for _, name := range events {
			occasions = append(occasions, announced{channel: livewireChannel, event: listenedEvent(name)})
		}
	}
	return []trigger{{cause: listenerCause{event: event{kind: eventNamed, name: strings.Join(events, composedSeparator)}}, occasions: occasions, resolution: target.Typed}}
}

func (f *framework) computed(class, method string) []trigger {
	if !f.livewire(class) {
		return nil
	}
	if _, ok := f.attributeValues(class, method, classLivewireComputed); !ok {
		return nil
	}
	return []trigger{{occasions: []occasion{viewUse{class: class, property: method}}, resolution: target.Typed}}
}

func (f *framework) viewMemberTriggers(class, method string, shared bool) []trigger {
	found := slices.Concat(f.components(class, method), f.livewireListeners(class, method, shared), f.computed(class, method))
	if shared {
		found = append(found, f.composers(class, method)...)
	}
	return found
}

type viewSlot struct {
	class    string
	position int
	name     string
}

var (
	contentSlots = contentViewSlots()
	routeSlots   = []viewSlot{{class: laravelRouter, position: 1, name: parameterView}, {class: classRouteFacade, position: 1, name: parameterView}}
)

func contentViewSlots() []viewSlot {
	slots := make([]viewSlot, len(contentViews))
	for position, name := range contentViews {
		slots[position] = viewSlot{class: classContent, position: position, name: name}
	}
	return slots
}

func (c *collector) renderedByArguments(classes Classes, list ast.ArgList, slots []viewSlot) []Reference {
	renders := slices.ContainsFunc(slots, func(slot viewSlot) bool {
		return c.h.Exists(slot.class) && slices.ContainsFunc(classes.Known, func(known string) bool { return c.h.Is(known, slot.class) })
	})
	if !renders {
		return nil
	}
	var names []string
	for _, slot := range slots {
		if value, ok := scripts.Argument(list, c.source.Src, slot.position, slot.name); ok {
			names = append(names, literalTexts(c.typeOf(value.ID()))...)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return []Reference{MethodUse{Member: methodMake, Receivers: knownClasses(views.ClassFactory), Query: knownClasses(), Dispatch: Late, Argument: argument{names: sortedSet(names)}}}
}
