package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/symbols"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

type channel uint8

const (
	commandChannel channel = iota
	eventChannel
	jobChannel
	viewChannel
	livewireChannel
)

func (c channel) namesObjects() bool { return c == eventChannel }

type eventKind uint8

const (
	eventClass eventKind = iota
	eventNamed
	eventPattern
	eventAny
)

type event struct {
	kind eventKind
	name string
}

func (e event) heardOnCreation() bool { return e.kind == eventClass || e.kind == eventPattern }

func (e event) hears(h *index.Hierarchy, name string) bool {
	switch e.kind {
	case eventClass:
		if strings.EqualFold(name, e.name) {
			return true
		}
		k, ok := h.Class(e.name)
		return ok && k.Decl().Kind() == symbols.Interface && h.Exists(name) && h.Is(name, e.name)
	case eventNamed:
		return e.name == name
	case eventPattern:
		return matchesPattern(e.name, name)
	}
	return true
}

func matchesPattern(pattern, name string) bool {
	parts := strings.Split(pattern, eventWildcard)
	rest, ok := strings.CutPrefix(name, parts[0])
	if !ok {
		return false
	}
	last := len(parts) - 1
	if last == 0 {
		return rest == ""
	}
	for _, part := range parts[1:last] {
		at := strings.Index(rest, part)
		if at < 0 {
			return false
		}
		rest = rest[at+len(part):]
	}
	return strings.HasSuffix(rest, parts[last])
}

type creator struct {
	used   string
	names  channel
	naming bool
}

type caller struct {
	channel  channel
	function string
	class    string
	methods  []string
}

type modelCalls struct{ instance, query []string }

type modelEvent struct {
	name  string
	calls []modelCalls
}

func callsOf(name string) ([]modelCalls, bool) {
	i := slices.IndexFunc(modelEvents, func(e modelEvent) bool { return e.name == name })
	if i < 0 {
		return nil, false
	}
	return modelEvents[i].calls, true
}

type calling uint8

const (
	onObject calling = iota
	onClass
)

type side uint8

const (
	instanceSide side = iota
	querySide
)

type occurrence interface{ occurs() }

type created struct{ classes []string }

type called struct {
	member    string
	calling   calling
	receivers Classes
	query     Classes
	scope     index.Scope
}

type named struct {
	channel    channel
	names      []string
	resolution target.Resolution
}

type instantiates struct{ classes Classes }

type readProperty struct {
	member    string
	receivers Classes
}

type forwarded struct {
	member    string
	calling   calling
	receivers Classes
}

func (created) occurs()      {}
func (called) occurs()       {}
func (named) occurs()        {}
func (instantiates) occurs() {}
func (readProperty) occurs() {}
func (forwarded) occurs()    {}

type occasion interface {
	reached(f *framework, o occurrence) (target.Resolution, bool)
	needles(f *framework) []string
}

type runs struct{ class, method string }

type heard struct{ event event }

type announced struct {
	channel channel
	event   event
}

type call struct {
	side    side
	class   string
	members []string
}

type instantiated struct {
	owner     string
	method    string
	basename  string
	relations []string
}

type cause interface{ causes() }

type jobCause struct{}

type commandCause struct{ name string }

type modelHookCause struct{ model string }

type listenerCause struct{ event event }

func (jobCause) causes()       {}
func (commandCause) causes()   {}
func (modelHookCause) causes() {}
func (listenerCause) causes()  {}

type trigger struct {
	cause      cause
	occasions  []occasion
	resolution target.Resolution
}

func (t trigger) members(wanted side) []string {
	var members []string
	for _, o := range t.occasions {
		if c, ok := o.(call); ok && c.side == wanted {
			members = append(members, c.members...)
		}
	}
	return members
}

type armed struct {
	target  string
	trigger trigger
}

func (a armed) reached(f *framework, o occurrence) (target.Resolution, bool) {
	best, found := target.Resolution(0), false
	for _, occasion := range a.trigger.occasions {
		if r, ok := occasion.reached(f, o); ok && (!found || r < best) {
			best, found = r, true
		}
	}
	return best.Max(a.trigger.resolution), found
}

func anyIs(h *index.Hierarchy, classes Classes, class string) (target.Resolution, bool) {
	trait := h.IsTrait(class)
	return classes.matching(func(candidate string) bool {
		if !h.Exists(class) || !h.Exists(candidate) {
			return false
		}
		if trait {
			return h.UsesTrait(candidate, class)
		}
		return h.Is(candidate, class)
	})
}

func (r runs) creates(h *index.Hierarchy, class string) bool {
	if !h.Is(class, r.class) {
		return false
	}
	declaring, ok := h.Declaring(target.Method, class, r.method)
	return ok && strings.EqualFold(declaring, r.class)
}

func createdBy(f *framework, o occurrence, creates func(string) bool) (target.Resolution, bool) {
	c, ok := o.(created)
	if !ok {
		return 0, false
	}
	return target.Typed, slices.ContainsFunc(c.classes, func(class string) bool { return f.h.Exists(class) && creates(class) })
}

func (r runs) reached(f *framework, o occurrence) (target.Resolution, bool) {
	return createdBy(f, o, func(class string) bool { return r.creates(f.h, class) })
}

func (h heard) reached(f *framework, o occurrence) (target.Resolution, bool) {
	return createdBy(f, o, func(class string) bool { return h.event.hears(f.h, class) })
}

func creationNeedles(f *framework) []string {
	needles := []string{newWord}
	for _, c := range creators {
		needles = append(needles, f.creatorMethods[c.used]...)
	}
	return needles
}

func (runs) needles(f *framework) []string  { return creationNeedles(f) }
func (heard) needles(f *framework) []string { return creationNeedles(f) }

func (a announced) reached(f *framework, o occurrence) (target.Resolution, bool) {
	n, ok := o.(named)
	if !ok || n.channel != a.channel {
		return 0, false
	}
	if a.event.kind == eventAny {
		return target.ByName, true
	}
	return n.resolution, slices.ContainsFunc(n.names, func(name string) bool { return a.event.hears(f.h, name) })
}

func (a announced) needles(f *framework) []string {
	var needles []string
	for _, c := range callers {
		if c.channel != a.channel {
			continue
		}
		if c.function != "" {
			needles = append(needles, c.function)
		}
		needles = append(needles, c.methods...)
	}
	for _, c := range creators {
		if c.naming && c.names == a.channel {
			needles = append(needles, f.creatorMethods[c.used]...)
		}
	}
	return needles
}

func (c call) reached(f *framework, o occurrence) (target.Resolution, bool) {
	at, ok := o.(called)
	if !ok || !listed(c.members, at.member) {
		return 0, false
	}
	on := at.query
	if c.side == instanceSide {
		if at.calling == onClass {
			return 0, false
		}
		on = at.receivers
	}
	return anyIs(f.h, on, c.class)
}

func (c call) needles(*framework) []string { return c.members }

type items uint8

const (
	itemValue items = iota
	itemEach
)

type passedSlot interface {
	classes(p passes) (Classes, bool)
}

type argumentSlot struct {
	position int
	items    items
}

type originSlot struct{}

func (a argumentSlot) classes(p passes) (Classes, bool) {
	if a.position >= len(p.arguments) {
		return Classes{}, false
	}
	if a.items == itemEach {
		return p.arguments[a.position].each, true
	}
	return p.arguments[a.position].classes, true
}

func (originSlot) classes(p passes) (Classes, bool) { return p.origin, true }

type passing struct {
	class   string
	edge    edge
	members []string
	at      passedSlot
	passed  string
}

func (p passing) reached(f *framework, o occurrence) (target.Resolution, bool) {
	at, ok := o.(passes)
	if !ok || !p.edge.opens(at.calling) || !listed(p.members, at.member) {
		return 0, false
	}
	called, ok := anyIs(f.h, at.receivers, p.class)
	if !ok {
		return 0, false
	}
	classes, ok := p.at.classes(at)
	if !ok {
		return 0, false
	}
	reached, ok := anyIs(f.h, classes, p.passed)
	if !ok {
		return 0, false
	}
	_, calledUnknown := called.Unknown()
	if _, reachedUnknown := reached.Unknown(); calledUnknown && reachedUnknown {
		return 0, false
	}
	return reached.Max(called), true
}

func (p passing) needles(*framework) []string { return p.members }

func (i instantiated) instantiates(h *index.Hierarchy, candidate string) bool {
	if !h.Is(candidate, index.EloquentModel) || !declares(h, candidate, i.owner, i.method) {
		return false
	}
	if i.basename == "" {
		return true
	}
	k, ok := h.Class(candidate)
	if !ok {
		return false
	}
	for ancestor := range k.Ancestors() {
		if ancestor.Kind() == symbols.Trait && strings.EqualFold(index.ShortName(ancestor.Name()), i.basename) {
			return true
		}
	}
	return false
}

func (i instantiated) reached(f *framework, o occurrence) (target.Resolution, bool) {
	instantiating := func(classes Classes) (target.Resolution, bool) {
		return classes.matching(func(candidate string) bool { return i.instantiates(f.h, candidate) })
	}
	switch at := o.(type) {
	case created:
		return instantiating(knownClasses(at.classes...))
	case called:
		if at.calling == onClass {
			return instantiating(at.receivers)
		}
	case instantiates:
		return instantiating(at.classes)
	}
	return fetchedModels(f, o, retrieving, instantiating)
}

func (i instantiated) needles(f *framework) []string {
	needles := slices.Concat(retrieving, i.relations, relationDefinitions, []string{newWord})
	for _, model := range f.h.Descendants(index.EloquentModel) {
		if !declares(f.h, model, i.owner, "") {
			continue
		}
		k, _ := f.h.Class(model)
		for m := range k.Members() {
			if m.Member().Kind() != symbols.Method {
				continue
			}
			needles = append(needles, m.Name())
			if scope, ok := strings.CutPrefix(m.Name(), index.PrefixScope); ok && scope != "" {
				needles = append(needles, scope)
			}
		}
	}
	return needles
}

func declares(h *index.Hierarchy, candidate, owner, method string) bool {
	if !h.Exists(candidate) || !h.Exists(owner) {
		return false
	}
	if h.IsTrait(owner) {
		return h.UsesTrait(candidate, owner)
	}
	if !h.Is(candidate, owner) {
		return false
	}
	if method == "" {
		return true
	}
	declaring, ok := h.Declaring(target.Method, candidate, method)
	return ok && (strings.EqualFold(declaring, owner) || h.IsTrait(declaring))
}

func (f *framework) methodsOf(class string) []string {
	k, ok := f.h.Class(class)
	if !ok {
		return nil
	}
	var methods []string
	for m := range k.Decl().Members() {
		if m.Kind() == symbols.Method {
			methods = append(methods, m.Name())
		}
	}
	return methods
}

func (f *framework) triggers(t target.Target, changed []changes.LineRange) []trigger {
	switch {
	case t.Kind == target.View:
		return f.viewTriggers(t.Member)
	case t.Kind == target.Property && t.Class != "":
		return f.commandSettingTriggers(t.Class, t.Member)
	}
	if t.Kind != target.Method && t.Kind != target.Function {
		return nil
	}
	registered := f.registeredTriggers(t, changed)
	if t.Class == "" {
		return registered
	}
	return append(registered, f.memberTriggers(t)...)
}

func (f *framework) memberTriggers(t target.Target) []trigger {
	class, method := t.Class, t.Member
	_, private := f.h.Private(target.Method, class, method)
	listens := f.listens(class, method)
	found := heardEvents(listens)
	found = append(found, f.modelHooks(class, method, !private, listens)...)
	found = append(found, f.boots(class, method)...)
	found = append(found, f.abilities(class, method)...)
	found = append(found, f.requests(t)...)
	found = append(found, f.serialisations(class, method)...)
	found = append(found, f.viewMemberTriggers(class, method, !private)...)
	if private {
		return found
	}
	found = append(found, f.metHooks(class, method)...)
	found = append(found, f.ruleCreations(class, method)...)
	found = append(found, f.ruleExtensions(class, method)...)
	found = append(found, f.serializedHooks(class, method)...)
	found = append(found, f.attributeHooks(class, method)...)
	found = append(found, f.factoryTriggers(class, method)...)
	found = append(found, f.relationTriggers(class, method)...)
	found = append(found, f.scopeTriggers(class, method)...)
	found = append(found, f.localScopeTriggers(class, method)...)
	found = append(found, f.pruneTriggers(class, method)...)
	found = append(found, f.served(class, method)...)
	found = append(found, f.dataTriggers(class, method)...)
	found = append(found, f.jobs(class, method)...)
	found = append(found, f.queuedListeners(class, method)...)
	found = append(found, f.middleware(class, method)...)
	found = append(found, f.passedThrough(class, method)...)
	found = append(found, f.messages(class, method)...)
	return append(found, f.commandRuns(class, method)...)
}

func heardEvents(listens []event) []trigger {
	found := make([]trigger, 0, len(listens))
	for _, e := range listens {
		occasions := []occasion{announced{channel: eventChannel, event: e}}
		if e.heardOnCreation() {
			occasions = append([]occasion{heard{event: e}}, occasions...)
		}
		found = append(found, trigger{cause: listenerCause{event: e}, occasions: occasions, resolution: target.Typed})
	}
	return found
}

func (f *framework) jobs(class, method string) []trigger {
	if !f.busJob(class) || !f.queueHooked(jobHooks, class, f.hookName(class, method)) {
		return nil
	}
	return []trigger{{cause: jobCause{}, occasions: []occasion{
		runs{class: class, method: method},
		announced{channel: jobChannel, event: event{kind: eventClass, name: class}},
	}, resolution: target.Typed}}
}

func (f *framework) queuedListeners(class, method string) []trigger {
	if !f.basedOn(class, classShouldQueue) || !f.queueHooked(listenerHooks, class, method) {
		return nil
	}
	return heardEvents(f.handledBy(class))
}

func (f *framework) handledBy(class string) []event {
	var found []event
	seen := map[event]bool{}
	for _, h := range f.handlers {
		if !strings.EqualFold(h.class, class) {
			continue
		}
		if e := f.classify(h.event); !seen[e] {
			seen[e] = true
			found = append(found, e)
		}
	}
	return found
}

func (f *framework) commandRuns(class, method string) []trigger {
	if !f.h.Is(class, classCommand) || !f.hooked(commandHooks, class, f.hookName(class, method)) {
		return nil
	}
	return f.commandTriggers(class)
}

func (f *framework) commandSettingTriggers(class, property string) []trigger {
	if !f.h.Is(class, classCommand) {
		return nil
	}
	var found []trigger
	for _, command := range append([]string{class}, f.h.Descendants(class)...) {
		declaring, ok := f.h.Declaring(target.Property, command, property)
		if ok && strings.EqualFold(declaring, class) && f.hooked(commandSettings, command, property) {
			found = append(found, f.commandTriggers(command)...)
		}
	}
	return found
}

func (f *framework) commandTriggers(class string) []trigger {
	c, ok := f.commands[strings.ToLower(class)]
	if !ok {
		return nil
	}
	return []trigger{{cause: commandCause{name: c.name}, occasions: []occasion{
		announced{channel: commandChannel, event: event{kind: eventClass, name: class}},
		announced{channel: commandChannel, event: event{kind: eventNamed, name: c.name}},
	}, resolution: target.Typed}}
}

type hookedModel struct {
	model      string
	events     []string
	resolution target.Resolution
}

func (f *framework) modelHooks(class, method string, shared bool, listens []event) []trigger {
	var hooked []hookedModel
	if shared {
		for _, model := range f.observers[strings.ToLower(class)] {
			hooked = append(hooked, hookedModel{model: model, events: []string{method}, resolution: target.Typed})
		}
	}
	hooked = append(hooked, f.closures[refOf(class, method)]...)
	hooked = append(hooked, f.listenedModels(listens)...)
	for _, d := range f.dispatched {
		if r, ok := f.heardAs(listens, d.eventClass); ok {
			hooked = append(hooked, hookedModel{model: d.model, events: []string{d.event}, resolution: r})
		}
	}
	var found []trigger
	for _, m := range hooked {
		calls := modelCallsOn(m.model, m.events)
		occasions := slices.Clone(calls)
		if slices.ContainsFunc(calls, func(o occasion) bool { return callsMember(o, instanceSide, methodTouch) }) {
			occasions = append(occasions, f.touchingChildren(m.model)...)
		}
		if slices.ContainsFunc(calls, func(o occasion) bool { return callsMember(o, querySide, methodCreate) }) {
			occasions = append(occasions, f.factoryCreates(m.model)...)
		}
		if len(occasions) > 0 {
			found = append(found, trigger{cause: modelHookCause{model: m.model}, occasions: occasions, resolution: m.resolution})
		}
	}
	return found
}

func (f *framework) listenedModels(listens []event) []hookedModel {
	var hooked []hookedModel
	for _, e := range listens {
		switch e.kind {
		case eventClass:
		case eventAny:
			hooked = append(hooked, hookedModel{model: index.EloquentModel, events: modelEventNames(func(string) bool { return true }), resolution: target.ByName})
		case eventNamed, eventPattern:
			if e.kind == eventNamed && !strings.HasPrefix(e.name, eloquentEvent) {
				continue
			}
			for _, model := range f.h.Descendants(index.EloquentModel) {
				fired := modelEventNames(func(name string) bool { return e.hears(f.h, eloquentEvent+name+eloquentEventSeparator+model) })
				if len(fired) > 0 {
					hooked = append(hooked, hookedModel{model: model, events: fired, resolution: target.Typed})
				}
			}
		}
	}
	return hooked
}

func modelEventNames(wanted func(name string) bool) []string {
	var names []string
	for _, e := range modelEvents {
		if wanted(e.name) {
			names = append(names, e.name)
		}
	}
	return names
}

func callsMember(o occasion, on side, member string) bool {
	c, ok := o.(call)
	return ok && c.side == on && slices.Contains(c.members, member)
}

func modelCallsOn(model string, events []string) []occasion {
	var instance, query []string
	for _, name := range events {
		calls, _ := callsOf(name)
		for _, c := range calls {
			instance = append(instance, c.instance...)
			query = append(query, c.query...)
		}
	}
	var occasions []occasion
	for _, s := range []struct {
		side    side
		members []string
	}{{instanceSide, sortedSet(instance)}, {querySide, sortedSet(query)}} {
		if len(s.members) > 0 {
			occasions = append(occasions, call{side: s.side, class: model, members: s.members})
		}
	}
	return occasions
}

func (f *framework) boots(class, method string) []trigger {
	if !f.h.Is(class, index.EloquentModel) && !f.h.IsTrait(class) {
		return nil
	}
	look, ok := f.h.Lookup(target.Method, class, method)
	if !ok {
		return nil
	}
	name, static := look.Name(), look.Member().Flags()&symbols.Static != 0
	attributed := func(wanted string) bool {
		for attribute := range look.Member().Attributes() {
			if strings.EqualFold(attribute.Name(), wanted) {
				return true
			}
		}
		return false
	}
	i := instantiated{owner: class, method: method}
	switch rest, booted := strings.CutPrefix(name, prefixBoot); {
	case static && listed(modelBooting, name) && f.h.Is(class, index.EloquentModel):
	case static && attributed(eloquentBoot) || attributed(eloquentInitialize):
	case static && booted && rest != "":
		i.basename = rest
	default:
		initialized, ok := strings.CutPrefix(name, prefixInitialize)
		if !ok || initialized == "" {
			return nil
		}
		i.basename = initialized
	}
	i.relations = f.fetchingRelations(func(related string) bool { return declares(f.h, related, class, "") })
	return []trigger{{occasions: append(f.factoryMakes(class), i), resolution: target.Typed}}
}

func (f *framework) fetchingRelations(fetched func(model string) bool) []string {
	var found []string
	for _, model := range f.h.Descendants(index.EloquentModel) {
		k, _ := f.h.Class(model)
		for look := range k.Members() {
			if slices.ContainsFunc(relationshipOf(f.h, look).related, fetched) {
				found = append(found, look.Name())
			}
		}
	}
	return sortedSet(found)
}
