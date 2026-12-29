package consumers

import (
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/target"
)

type heldClass struct {
	class string
	exact bool
	fresh bool
}

type propertyRead struct {
	slot  propertySlot
	class string
}

type supply struct {
	h            *index.Hierarchy
	container    *container
	makings      []making
	writes       map[string]*propertyWrites
	everywhere   propertyWrites
	restored     map[string]bool
	through      func() *propertyWrites
	disturbances func() *disturbances
	getters      map[memberRef]string
	attributed   map[parameterRef][]parameterAttribute
	uses         map[parameterRef]parameterUse
	forwarded    map[string][]string
	wiredOf      func(class string) wired
	accesses     func(property string) []propertyAccess
	resolvedBy   map[string]Classes
	filled       sync.Map
	configured   sync.Map
}

type propertyAccess struct {
	receivers Classes
	called    accessedBy
}

func (s *Searcher) newSupply() *supply {
	sources := s.x.Sources()
	wirings := s.wired()
	declared := map[string]int{}
	found := &supply{
		h: s.x.Hierarchy(), writes: map[string]*propertyWrites{}, everywhere: *newPropertyWrites(), restored: map[string]bool{}, getters: map[memberRef]string{},
		attributed: map[parameterRef][]parameterAttribute{}, uses: map[parameterRef]parameterUse{}, forwarded: map[string][]string{},
	}
	for i, w := range wirings {
		found.merge(w)
		for class := range w.writes {
			declared[class] = i
		}
	}
	parallel.For(len(sources), func(i int) {
		if wirings[i].typed {
			s.facts(i)
		}
	})
	for i, w := range wirings {
		if w.typed {
			found.makings = append(found.makings, s.facts(i).wired.makings...)
		}
	}
	found.disturbances = sync.OnceValue(func() *disturbances { return s.disturbances(wirings, found) })
	found.through = sync.OnceValue(func() *propertyWrites { return s.writtenThrough(wirings) })
	found.container = s.container()
	found.wiredOf = func(class string) wired {
		if i, ok := declared[strings.ToLower(class)]; ok {
			return s.facts(i).wired
		}
		return wired{}
	}
	found.accesses = s.accesses
	found.resolvedBy = s.resolvedBy()
	return found
}

func (s *Searcher) accesses(property string) []propertyAccess {
	var found []propertyAccess
	needles := map[string]bool{strings.ToLower(property): true}
	var mentioning []int
	for i, source := range s.x.Sources() {
		if mentions(source.Lowered(), needles) {
			mentioning = append(mentioning, i)
		}
	}
	parallel.For(len(mentioning), func(i int) { s.facts(mentioning[i]) })
	for _, i := range mentioning {
		for _, entry := range s.facts(i).resolved {
			switch r := entry.reference.(type) {
			case PropertyUse:
				if r.Member == property {
					found = append(found, accessesBy(entry, r.Receivers, r.Called)...)
				}
			case AnyUse:
				if r.Kind == target.Property && !r.Receivers.Open {
					found = append(found, accessesBy(entry, r.Receivers, accessedBy{})...)
				}
			}
		}
	}
	return found
}

func accessesBy(entry resolved, receivers Classes, called accessedBy) []propertyAccess {
	if len(entry.copies) == 0 {
		return []propertyAccess{{receivers: receivers, called: called}}
	}
	found := make([]propertyAccess, len(entry.copies))
	for i, c := range entry.copies {
		found[i] = propertyAccess{receivers: receivers.forCopy(c.user, c.parent), called: called}
	}
	return found
}

func (s *supply) merge(w *wiring) {
	s.makings = append(s.makings, w.makings...)
	maps.Copy(s.writes, w.writes)
	s.everywhere.any = s.everywhere.any || w.everywhere.any
	for name := range w.everywhere.names {
		s.everywhere.names[name] = true
	}
	for _, class := range w.restored {
		s.restored[class] = true
	}
	maps.Copy(s.getters, w.getters)
	maps.Copy(s.attributed, w.attributed)
	maps.Copy(s.uses, w.uses)
	maps.Copy(s.forwarded, w.forwarded)
}

func (s *supply) runtimes(class string) []string {
	return slices.DeleteFunc(s.h.Runtimes(class), func(runtime string) bool { return !s.h.Instantiable(runtime) })
}

func (s *supply) holds(r propertyRead) []heldClass {
	if found, ok := s.filled.Load(r); ok {
		return found.([]heldClass)
	}
	found := s.fills(r)
	s.filled.Store(r, found)
	return found
}

func (s *supply) fills(r propertyRead) []heldClass {
	property, ok := s.h.Lookup(target.Property, r.class, r.slot.property)
	if !ok || s.h.IsTrait(property.Declaring().Name()) || property.Member().Flags()&symbols.Static != 0 {
		return nil
	}
	runtimes := s.runtimes(r.class)
	if s.rewritten(property, r.class, runtimes) {
		return nil
	}
	private := property.Member().SetVisibility() == symbols.Private
	readonly := isReadonly(property)
	var found []heldClass
	for _, runtime := range runtimes {
		f := filling{s: s, runtime: runtime, slot: r.slot, private: private}
		constructor, ok := s.h.Lookup(target.Method, runtime, token.TextConstructor)
		if !ok {
			continue
		}
		held, ok := f.by(constructor, func(at int) ([]heldClass, bool) { return s.injected(runtime, constructor, at) })
		if !ok {
			return nil
		}
		for _, h := range held {
			h.exact, h.fresh = h.exact && readonly, h.fresh && readonly
			if !slices.Contains(found, h) {
				found = append(found, h)
			}
		}
	}
	return found
}

func isReadonly(property codex.Lookup) bool {
	return (property.Member().Flags()|property.Declaring().Flags())&symbols.Readonly != 0
}

func (s *supply) rewritten(property codex.Lookup, class string, runtimes []string) bool {
	name, m := bareName(property.Name()), property.Member()
	if s.everywhere.covers(name) || m.SetVisibility() == symbols.Public && !isReadonly(property) {
		return true
	}
	scopes := map[string]bool{}
	if m.SetVisibility() == symbols.Private {
		s.withTraits(property.Declaring(), scopes)
	} else {
		for _, runtime := range runtimes {
			k, _ := s.h.Class(runtime)
			scopes[k.Name()] = true
			for ancestor := range k.Ancestors() {
				scopes[ancestor.Name()] = true
			}
		}
	}
	for scope := range scopes {
		if s.rewrites(scope, name) {
			return true
		}
	}
	return s.disturbed(property, class, runtimes)
}

func (s *supply) withTraits(class codex.ClassLike, scopes map[string]bool) {
	scopes[class.Name()] = true
	for used := range class.Traits() {
		if k, ok := s.h.Class(used); ok && !scopes[k.Name()] {
			s.withTraits(k.Decl(), scopes)
		}
	}
}

func (s *supply) rewrites(class, property string) bool {
	k, ok := s.h.Class(class)
	if !ok {
		return true
	}
	writes, scanned := s.writes[strings.ToLower(class)]
	if scanned && writes.covers(property) {
		return true
	}
	for m := range k.Decl().Members(codex.Unnoted{}) {
		if m.Kind() != symbols.Method {
			continue
		}
		body := m.Body(codex.Unnoted{})
		if lends(body, property) || !scanned && (body.Flags()&codex.WritesAnyProperty != 0 || slices.Contains(slices.Collect(body.WritesAnywhere()), property)) {
			return true
		}
	}
	return false
}

type given func(at int) ([]heldClass, bool)

type filling struct {
	s       *supply
	runtime string
	slot    propertySlot
	private bool
}

func (f filling) by(constructor codex.Lookup, passed given) ([]heldClass, bool) {
	declaring := constructor.Declaring()
	if f.s.h.IsTrait(declaring.Name()) {
		return nil, false
	}
	m := constructor.Member()
	value := func(at int) ([]heldClass, bool) { return f.s.value(declaring.Name(), m, at, passed) }
	var found []heldClass
	if !f.private || strings.EqualFold(declaring.Name(), f.slot.class) {
		written, ok := f.written(declaring.Name(), m, value)
		if !ok {
			return nil, false
		}
		found = written
	}
	if parent, handed, calls := f.s.parentConstructor(declaring); calls {
		above, ok := f.by(parent, func(at int) ([]heldClass, bool) {
			if at >= len(handed) || f.s.uses[parameterOf(declaring.Name(), handed[at])].read {
				return nil, false
			}
			position := positionOf(m, handed[at])
			if position < 0 {
				return nil, false
			}
			return value(position)
		})
		if !ok {
			return nil, false
		}
		found = append(found, above...)
	}
	return found, true
}

func (s *supply) parentConstructor(declaring codex.ClassLike) (parent codex.Lookup, handed []string, calls bool) {
	handed, calls = s.forwarded[strings.ToLower(declaring.Name())]
	if !calls || declaring.Parent() == "" {
		return codex.Lookup{}, nil, false
	}
	parent, ok := s.h.Lookup(target.Method, declaring.Parent(), token.TextConstructor)
	return parent, handed, ok
}

func positionOf(constructor codex.Member, parameter string) int {
	return slices.IndexFunc(slices.Collect(constructor.Params()), func(param codex.Param) bool { return bareName(param.Name()) == parameter })
}

func (f filling) written(class string, constructor codex.Member, value func(at int) ([]heldClass, bool)) ([]heldClass, bool) {
	var found []heldClass
	at := 0
	for param := range constructor.Params() {
		if param.Flags()&symbols.Promoted != 0 && bareName(param.Name()) == f.slot.property {
			held, ok := value(at)
			if !ok {
				return nil, false
			}
			found = append(found, held...)
		}
		at++
	}
	writes, declared := f.s.writes[strings.ToLower(class)]
	if !declared || writes.constructed[f.slot.property] == 0 {
		return found, true
	}
	if writes.constructed[f.slot.property] == 1 {
		for stored := range constructor.Body(codex.Unnoted{}).Stores() {
			if stored.Property == f.slot.property {
				held, ok := value(stored.Param)
				return append(found, held...), ok
			}
		}
	}
	for _, stored := range f.s.wiredOf(class).stores {
		if stored.property != f.slot.property || !strings.EqualFold(stored.class, class) {
			continue
		}
		if stored.value.Open {
			return nil, false
		}
		found = append(found, heldClasses(stored.value)...)
	}
	return found, true
}

func heldClasses(classes Classes) []heldClass {
	held := make([]heldClass, len(classes.Known))
	for i, class := range classes.Known {
		held[i] = heldClass{class: class}
	}
	return held
}

func (s *supply) value(class string, constructor codex.Member, at int, passed given) ([]heldClass, bool) {
	param := constructor.Param(at)
	if held, ok := passed(at); ok {
		handedOnce := s.uses[parameterOf(class, bareName(param.Name()))] == (parameterUse{handed: 1})
		kept := make([]heldClass, len(held))
		for i, h := range held {
			h.fresh = h.fresh && handedOnce
			kept[i] = h
		}
		return kept, true
	}
	declared := classesOf(param.Type(), class, readObjects)
	return heldClasses(declared), !declared.Open
}

func (s *supply) injected(runtime string, constructor codex.Lookup, at int) ([]heldClass, bool) {
	t := constructor.Member().Param(at).Type()
	if t.IsNil() || t.Kind() != types.KindNamed || t.Late() != types.Exact {
		return nil, false
	}
	found, decided := s.decided(runtime, constructor, at)
	needs := s.h.Canonical(t.Class())
	switch {
	case found.listed || !s.container.within(found.classes, needs):
		return nil, false
	case len(found.classes) > 0:
		held := make([]heldClass, len(found.classes))
		for i, class := range found.classes {
			held[i] = heldClass{class: class}
		}
		return held, true
	case decided || !s.container.builds(needs):
		return nil, false
	}
	return []heldClass{{class: needs, exact: true, fresh: !s.container.shares(needs)}}, true
}

func (s *supply) decided(runtime string, constructor codex.Lookup, at int) (resolution, bool) {
	m := constructor.Member()
	param := m.Param(at)
	name, t := bareName(param.Name()), param.Type()
	if param.Flags()&symbols.Variadic != 0 ||
		slices.ContainsFunc(s.makings, func(made making) bool { return made.builds(s.h, runtime) && made.gives(s.h, m, at) }) {
		return resolution{}, true
	}
	for _, attribute := range s.attributed[parameterOf(constructor.Declaring().Name(), name)] {
		if !s.h.Exists(attribute.class) || s.h.Is(attribute.class, contextualAttribute) {
			found, _ := s.attributes(attribute)
			return found, true
		}
	}
	needs := token.TextVariablePrefix + name
	if !t.IsNil() && t.Kind() == types.KindNamed && t.Late() == types.Exact {
		needs = s.h.Canonical(t.Class())
	}
	if !s.container.binds(runtime, needs) {
		return resolution{}, false
	}
	found, ok := s.container.received(runtime, needs)
	if !ok {
		return resolution{}, true
	}
	return found, true
}

func (s *supply) attributes(attribute parameterAttribute) (resolution, bool) {
	if found, handled, ok := s.container.handles(attribute.class); handled {
		return found, ok
	}
	switch {
	case strings.EqualFold(attribute.class, attributeGive):
		if attribute.text == "" {
			return resolution{}, false
		}
		return s.container.made(attribute.text, nil)
	case strings.EqualFold(attribute.class, attributeTag):
		return s.container.produces("", product{tag: attribute.text}, nil)
	}
	resolved, read := s.resolvedBy[strings.ToLower(attribute.class)]
	return resolution{classes: resolved.Known}, read && !resolved.Open
}

func (s *supply) narrowed(r propertyRead) (Classes, Dispatch, bool) {
	held := s.holds(r)
	if len(held) == 0 {
		return Classes{}, Late, false
	}
	classes := make([]string, len(held))
	for i, h := range held {
		classes[i] = h.class
	}
	if len(held) == 1 && held[0].exact {
		return knownClasses(classes...), Exact, true
	}
	return knownClasses(classes...), Late, true
}

func (s *supply) state(r propertyRead) heldState {
	if found, ok := s.configured.Load(r); ok {
		return found.(heldState)
	}
	found := s.configures(r)
	s.configured.Store(r, found)
	return found
}

func (s *supply) configures(r propertyRead) heldState {
	held := s.holds(r)
	if len(held) != 1 || !held[0].fresh {
		return nil
	}
	class := held[0].class
	state := heldState{}
	for i, runtime := range s.runtimes(r.class) {
		constructor, ok := s.h.Lookup(target.Method, runtime, token.TextConstructor)
		if !ok {
			return nil
		}
		set := s.settled(class, s.configuring(constructor, r.slot))
		if i == 0 {
			state = set
			continue
		}
		for slot, classes := range state {
			if also, ok := set[slot]; ok {
				state[slot] = sortedSet(append(slices.Clone(classes), also...))
			} else {
				delete(state, slot)
			}
		}
	}
	if len(state) == 0 {
		return nil
	}
	for _, access := range s.accesses(r.slot.property) {
		if access.called.configuring || !s.reaches(access.receivers, r.slot.class) {
			continue
		}
		for slot := range state {
			if access.called.method == "" || !keepsProperty(s.h, class, access.called.method, slot.property) {
				delete(state, slot)
			}
		}
	}
	if len(state) == 0 {
		return nil
	}
	return state
}

func (s *supply) reaches(receivers Classes, class string) bool {
	return receivers.Open || slices.ContainsFunc(receivers.Known, func(receiver string) bool { return s.h.Is(receiver, class) || s.h.Is(class, receiver) })
}

func (s *supply) configuring(constructor codex.Lookup, slot propertySlot) []configuring {
	declaring := constructor.Declaring()
	facts := s.wiredOf(declaring.Name())
	var found []configuring
	if parent, _, calls := s.parentConstructor(declaring); calls && facts.delegates[strings.ToLower(declaring.Name())] {
		found = s.configuring(parent, slot)
	}
	for _, c := range facts.configures {
		if c.property == slot.property && strings.EqualFold(c.class, declaring.Name()) {
			found = append(found, c)
		}
	}
	return found
}

func (s *supply) settled(class string, calls []configuring) heldState {
	state := heldState{}
	for _, c := range calls {
		for slot, at := range s.stored(class, c) {
			if at < len(c.arguments) && !c.arguments[at].Open && len(c.arguments[at].Known) > 0 {
				state[slot] = append(state[slot], c.arguments[at].Known...)
			}
		}
	}
	for slot := range state {
		spoils := func(c configuring) bool {
			at, sets := s.stored(class, c)[slot]
			if sets {
				return at >= len(c.arguments) || c.arguments[at].Open || len(c.arguments[at].Known) == 0
			}
			return !keepsProperty(s.h, class, c.member, slot.property)
		}
		if slices.ContainsFunc(calls, spoils) {
			delete(state, slot)
		}
	}
	return state
}

func (s *supply) stored(class string, c configuring) map[propertySlot]int {
	found, ok := s.h.Lookup(target.Method, class, c.member)
	if !ok {
		return nil
	}
	stored := map[propertySlot]int{}
	for property, at := range s.storedBy(class, found.Member(), nil) {
		if slot, ok := slotOf(s.h, class, property); ok && storesProperty(s.h, class, memberCall{member: c.member}, slot) {
			stored[slot] = at
		}
	}
	return stored
}

func (s *supply) storedBy(class string, m codex.Member, through []codex.Member) map[string]int {
	stored := map[string]int{}
	if slices.Contains(through, m) {
		return stored
	}
	body := m.Body(codex.Unnoted{})
	for p := range body.Passes() {
		if called, ok := s.h.Lookup(target.Method, class, p.Method); ok {
			for property, at := range s.storedBy(class, called.Member(), append(through, m)) {
				if at == p.Arg {
					stored[property] = p.Param
				}
			}
		}
	}
	for direct := range body.Stores() {
		stored[direct.Property] = direct.Param
	}
	return stored
}

func (s *supply) getter(class, method string) (propertySlot, bool) {
	found, ok := s.h.Lookup(target.Method, class, method)
	if !ok {
		return propertySlot{}, false
	}
	declaring := found.Declaring().Name()
	property, ok := s.getters[refOf(declaring, method)]
	if !ok || slices.ContainsFunc(s.h.Descendants(class), func(below string) bool {
		overriding, ok := s.h.Declaring(target.Method, below, method)
		return ok && !strings.EqualFold(overriding, declaring)
	}) {
		return propertySlot{}, false
	}
	return slotOf(s.h, declaring, property)
}

type accessedBy struct {
	method      string
	configuring bool
}

type gotten struct {
	state  receiverState
	method string
}

func (f *framework) narrow(r MethodUse) MethodUse {
	track := r.track()
	if track.got.method != "" {
		if slot, ok := f.supply().getter(track.got.state.class, track.got.method); ok {
			if classes, ok := track.got.state.kept(f)[slot]; ok {
				r.Receivers = knownClasses(classes...)
			}
		}
		return r
	}
	if track.held.read == (propertyRead{}) {
		return r
	}
	if classes, dispatch, ok := f.supply().narrowed(track.held.read); ok {
		r.Receivers, r.Dispatch = classes, dispatch
	}
	return r
}
