package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const via = " via "

type memberKey struct {
	kind   target.Kind
	member string
}

type declared struct {
	named    string
	target   target.Target
	audience index.Audience
}

type match struct {
	target     string
	resolution target.Resolution
	triggered  bool
}

type matcher struct {
	h       *index.Hierarchy
	f       *framework
	members map[memberKey][]declared
	globals map[memberKey]target.Target
	armed   []armed
}

func newMatcher(f *framework, targets []target.Target, changed ChangedLines) *matcher {
	h := f.h
	m := &matcher{h: h, f: f, members: map[memberKey][]declared{}, globals: map[memberKey]target.Target{}}
	for _, t := range targets {
		named := t.String()
		t.Class = f.analysedClass(t.Class)
		for _, tr := range f.triggers(t, changed[named]) {
			m.armed = append(m.armed, armed{target: named, trigger: tr})
		}
		key := memberKey{t.Kind, t.Key()}
		if t.Kind.Global() {
			m.globals[key] = t
			continue
		}
		m.members[key] = append(m.members[key], declared{named: named, target: t, audience: h.Audience(t.Kind, t.Class, t.Member)})
	}
	return m
}

func (m *matcher) bound(kind target.Kind, receiver, member string) (string, bool) {
	return m.h.Declaring(kind, receiver, member)
}

func (m *matcher) receiverReaches(kind target.Kind, receiver, class, member string) bool {
	if m.h.IsTrait(class) {
		return m.h.UsesTrait(receiver, class)
	}
	if m.h.Is(class, receiver) {
		return true
	}
	if !m.h.Is(receiver, class) {
		return false
	}
	declaring, ok := m.bound(kind, receiver, member)
	return ok && (m.h.Is(class, declaring) || m.h.UsesTrait(class, declaring))
}

func (m *matcher) forwarded(kind target.Kind, receiver, member string) string {
	if kind != target.Method {
		return receiver
	}
	if _, declared := m.bound(kind, receiver, member); declared {
		return receiver
	}
	if builder, ok := m.h.Builder(receiver); ok {
		return builder
	}
	return receiver
}

func (m *matcher) reaches(dispatch Dispatch, kind target.Kind, receiver, class, member string) bool {
	if !m.h.Exists(class) || !m.h.Exists(receiver) {
		return false
	}
	receiver = m.forwarded(kind, receiver, member)
	if dispatch == Late {
		return m.receiverReaches(kind, receiver, class, member)
	}
	bound, ok := m.bound(kind, receiver, member)
	if !ok {
		return false
	}
	if strings.EqualFold(bound, class) {
		return true
	}
	copied, ok := traitUser(m.h, receiver, bound)
	return ok && strings.EqualFold(copied, class)
}

func (m *matcher) resolution(dispatch Dispatch, kind target.Kind, receiver, class, member string) (target.Resolution, bool) {
	if !m.reaches(dispatch, kind, receiver, class, member) {
		return 0, false
	}
	undetermined := dispatch == Late && kind == target.Method && !m.h.IsTrait(class) &&
		!m.h.Is(receiver, class) && m.severalBodies(receiver, member)
	if undetermined {
		return target.Dispatched, true
	}
	return target.Typed, true
}

func (m *matcher) severalBodies(receiver, member string) bool {
	if m.h.Instantiable(receiver) {
		return false
	}
	var bodies []string
	for _, class := range m.h.Descendants(receiver) {
		if !m.h.Instantiable(class) {
			continue
		}
		if declaring, ok := m.h.Declaring(target.Method, class, member); ok {
			bodies = append(bodies, strings.ToLower(declaring))
		}
	}
	return len(sortedSet(bodies)) > 1
}

func traitUser(h *index.Hierarchy, receiver, used string) (string, bool) {
	if !h.IsTrait(used) {
		return "", false
	}
	for class, ok := h.Class(receiver); ok; class, ok = h.Class(class.Decl().Parent()) {
		for trait := range class.Decl().Traits() {
			if strings.EqualFold(trait, used) || h.UsesTrait(trait, used) {
				return class.Name(), true
			}
		}
		if class.Decl().Parent() == "" {
			break
		}
	}
	return "", false
}

func (m *matcher) memberUse(kind target.Kind, member string, receivers Classes, dispatch Dispatch, scope index.Scope) []match {
	return m.memberUseAdmitting(kind, member, receivers, dispatch, scope, func(string) bool { return true })
}

func (m *matcher) memberUseAdmitting(kind target.Kind, member string, receivers Classes, dispatch Dispatch, scope index.Scope, admits func(class string) bool) []match {
	var found []match
	for _, d := range m.members[memberKey{kind, kind.MemberKey(member)}] {
		if !m.h.Sees(scope, d.audience) {
			continue
		}
		resolution, ok := receivers.resolving(func(receiver string) (target.Resolution, bool) {
			return m.resolution(dispatch, kind, receiver, d.target.Class, member)
		})
		if !ok {
			continue
		}
		if _, unresolved := resolution.Unknown(); unresolved && !admits(d.target.Class) {
			continue
		}
		found = append(found, match{target: d.named, resolution: resolution})
	}
	return found
}

func (m *matcher) anyUse(kind target.Kind, receivers Classes, dispatch Dispatch, scope index.Scope) []match {
	var found []match
	for key, all := range m.members {
		if key.kind != kind {
			continue
		}
		for _, d := range all {
			if !m.h.Sees(scope, d.audience) {
				continue
			}
			reached, ok := receivers.matching(func(receiver string) bool {
				return m.reaches(dispatch, kind, receiver, d.target.Class, d.target.Member)
			})
			if ok {
				found = append(found, match{target: d.named, resolution: reached.Max(target.Unresolved(target.UnknownName))})
			}
		}
	}
	return found
}

func (m *matcher) globalUse(kind target.Kind, candidates []string) []match {
	for _, candidate := range candidates {
		if t, ok := m.globals[memberKey{kind, kind.MemberKey(candidate)}]; ok {
			return []match{{target: t.String(), resolution: target.Typed}}
		}
	}
	return nil
}

func (m *matcher) triggered(reference Reference, scope index.Scope) []match {
	if len(m.armed) == 0 {
		return nil
	}
	var found []match
	for _, o := range m.f.occurrences(reference, scope) {
		for _, a := range m.armed {
			if r, ok := a.reached(m.f, o); ok {
				found = append(found, match{target: a.target, resolution: r, triggered: true})
			}
		}
	}
	return found
}

func (m *matcher) facadeRoots(receivers Classes) Classes {
	if len(receivers.facadeRoots(m.h).Known) == 0 {
		return Classes{}
	}
	return m.f.supply().container.facadeRoots(receivers)
}

func (m *matcher) withFacadeRoots(receivers Classes) Classes {
	return receivers.and(m.facadeRoots(receivers))
}

func (m *matcher) matches(reference Reference, scope index.Scope) []match {
	return append(m.memberMatches(reference, scope), m.triggered(reference, scope)...)
}

func (m *matcher) memberMatches(reference Reference, scope index.Scope) []match {
	switch r := reference.(type) {
	case FunctionUse:
		return m.globalUse(target.Function, r.Candidates)
	case ConstantUse:
		return m.globalUse(target.GlobalConstant, r.Candidates)
	case MethodUse:
		return m.memberUse(target.Method, r.Member, m.withFacadeRoots(r.Receivers), r.Dispatch, scope)
	case StaticUse:
		return slices.Concat(
			m.memberUse(target.Method, r.Member, r.Receivers, r.Dispatch, scope),
			m.memberUse(target.Method, r.Member, m.facadeRoots(r.Receivers), Late, scope),
		)
	case NewUse:
		var found []match
		for _, member := range []string{token.TextConstructor, token.TextDestructor} {
			admits := func(class string) bool { return r.mayRun(m.h, class, member) }
			found = append(found, m.memberUseAdmitting(target.Method, member, r.Classes, r.Dispatch, scope, admits)...)
		}
		return found
	case ClassConstantUse:
		return m.memberUse(target.Constant, r.Member, r.Classes, r.Dispatch, scope)
	case PropertyUse:
		return m.memberUse(target.Property, r.Member, r.Receivers, r.Dispatch, scope)
	case AnyUse:
		receivers := r.Receivers
		if r.Kind == target.Method {
			receivers = m.withFacadeRoots(receivers)
		}
		return m.anyUse(r.Kind, receivers, r.Dispatch, scope)
	case MagicUse:
		return m.magicUse(r, scope)
	case ExpectedUse:
		return m.memberUse(target.Method, r.Member, r.Mocking.receivers(m.h, r.Receivers), Exact, scope)
	case PassedUse, RequestUse, HandedUse, SerializedUse, RuledUse, AttributeUse, RelationUse, ServedUse, ForwardedUse:
		return nil
	}
	panic(reference)
}

func (m *matcher) namesMembers() bool { return len(m.members) > 0 }

func isImplied(name string) bool {
	return slices.ContainsFunc(impliedMethods, func(method string) bool { return strings.EqualFold(method, name) })
}

func (m *matcher) implied() bool {
	for key := range m.members {
		if key.kind == target.Method && isImplied(key.member) {
			return true
		}
	}
	for _, a := range m.armed {
		for _, o := range a.trigger.occasions {
			if slices.ContainsFunc(o.needles(m.f), isImplied) {
				return true
			}
		}
	}
	return false
}

func (m *matcher) wants(reference Reference, needles map[string]bool) bool {
	return slices.ContainsFunc(reference.words(), func(word string) bool { return word == "" || needles[word] })
}

func (m *matcher) needles() map[string]bool {
	needles := map[string]bool{}
	for key := range m.members {
		needles[strings.ToLower(index.ShortName(key.member))] = true
		if key.kind == target.Method {
			for _, word := range fold.Get(impliedWords, key.member) {
				needles[strings.ToLower(word)] = true
			}
		}
	}
	for key := range m.globals {
		needles[strings.ToLower(index.ShortName(key.member))] = true
	}
	for _, a := range m.armed {
		for _, o := range a.trigger.occasions {
			for _, needle := range o.needles(m.f) {
				needles[strings.ToLower(needle)] = true
			}
		}
	}
	delete(needles, "")
	return needles
}

func (m *matcher) attributed(found string, using string) string {
	if using == "" {
		return found
	}
	parsed, err := target.Parse(found)
	if err != nil || parsed.Class == "" || !m.h.Is(using, parsed.Class) && !m.h.UsesTrait(using, parsed.Class) {
		return found
	}
	return found + via + using
}
