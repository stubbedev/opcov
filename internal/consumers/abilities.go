package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	classAuthorizableContract = `Illuminate\Contracts\Auth\Access\Authorizable`
	classAuthorizable         = `Illuminate\Foundation\Auth\Access\Authorizable`
	classRoute                = `Illuminate\Routing\Route`
	classRouteRegistrar       = `Illuminate\Routing\RouteRegistrar`
	classRouter               = `Illuminate\Routing\Router`
	classController           = `Illuminate\Routing\Controller`
	classAuthorize            = `Illuminate\Auth\Middleware\Authorize`
	classControllerMiddleware = `Illuminate\Routing\Controllers\Middleware`
	classHasMiddleware        = `Illuminate\Routing\Controllers\HasMiddleware`

	middlewareCan        = "can"
	middlewareParameters = ":"
	middlewareJoiner     = ","
	quotes               = `"'`
)

var (
	gateChecks       = []string{"allows", "denies", "check", "any", "none", "authorize", "inspect", "raw"}
	userChecks       = []string{"can", "canAny", "cant", "cannot"}
	contractChecks   = []string{"can"}
	authorizeChecks  = []string{"authorize"}
	authorizeForUser = []string{"authorizeForUser"}
	authorizeAll     = []string{"authorizeResource"}
	routeCan         = []string{"can"}
	middlewareCalls  = []string{"middleware"}
	constructorCalls = []string{token.TextConstructor}
	unambiguous      = []string{"allows", "denies", "authorize", "authorizeForUser", "authorizeResource", "canAny", "cannot", "cant"}
	returnedChecks   = middlewareCalls
)

type edge uint8

const (
	classEdge edge = iota
	objectEdge
)

func (e edge) opens(c calling) bool {
	return e == classEdge && c == onClass || e == objectEdge && c == onObject
}

type formKind uint8

const (
	directForm formKind = iota
	guessedForm
	resourceForm
	routeCanForm
	middlewareForm
)

type bound uint8

const (
	boundToRoute bound = iota
	boundToController
)

type form struct {
	kind    formKind
	ability int
	subject int
	bound   bound
}

type check struct {
	class   string
	edge    edge
	members []string
	form    form
}

var (
	direct = form{kind: directForm, ability: 0, subject: 1}

	checks = []check{
		{class: classGateFacade, edge: classEdge, members: gateChecks, form: direct},
		{class: classGateContract, edge: objectEdge, members: gateChecks, form: direct},
		{class: classAuthorizableContract, edge: objectEdge, members: contractChecks, form: direct},
		{class: classAuthorizable, edge: objectEdge, members: userChecks, form: direct},
		{class: classAuthorizesRequests, edge: objectEdge, members: authorizeChecks, form: form{kind: guessedForm, ability: 0, subject: 1}},
		{class: classAuthorizesRequests, edge: objectEdge, members: authorizeForUser, form: form{kind: guessedForm, ability: 1, subject: 2}},
		{class: classAuthorizesRequests, edge: objectEdge, members: authorizeAll, form: form{kind: resourceForm}},
		{class: classRoute, edge: objectEdge, members: routeCan, form: form{kind: routeCanForm}},
		{class: classRouteRegistrar, edge: objectEdge, members: routeCan, form: form{kind: routeCanForm}},
		{class: scripts.RouteFacade, edge: classEdge, members: routeCan, form: form{kind: routeCanForm}},
		{class: classRoute, edge: objectEdge, members: middlewareCalls, form: form{kind: middlewareForm, bound: boundToRoute}},
		{class: classRouteRegistrar, edge: objectEdge, members: middlewareCalls, form: form{kind: middlewareForm, bound: boundToRoute}},
		{class: scripts.RouteFacade, edge: classEdge, members: middlewareCalls, form: form{kind: middlewareForm, bound: boundToRoute}},
		{class: classRouter, edge: objectEdge, members: middlewareCalls, form: form{kind: middlewareForm, bound: boundToRoute}},
		{class: classController, edge: objectEdge, members: middlewareCalls, form: form{kind: middlewareForm, bound: boundToController}},
		{class: classHasMiddleware, edge: classEdge, members: middlewareCalls, form: form{kind: middlewareForm, bound: boundToController}},
		{class: classControllerMiddleware, edge: classEdge, members: constructorCalls, form: form{kind: middlewareForm, bound: boundToController}},
	}
)

func passedTo(member string) bool {
	return listed(throughCalls, member) || listed(messagingPassed, member) || listed(dataCreates, member) || listed(selectorMembers, member) || strings.EqualFold(member, methodMixin) || slices.ContainsFunc(checks, func(c check) bool { return listed(c.members, member) })
}

func returnsPassed(method string) bool { return listed(returnedChecks, method) }

type passed struct {
	strings []string
	classes Classes
	first   Classes
	each    Classes
	payload payload
}

func (p passed) forCopy(user, parent string) passed {
	p.classes = p.classes.forCopy(user, parent)
	p.first = p.first.forCopy(user, parent)
	p.each = p.each.forCopy(user, parent)
	return p
}

func (p passed) subjects() Classes { return union(p.classes, p.first) }

func union(left, right Classes) Classes {
	return Classes{Known: sortedSet(slices.Concat(left.Known, right.Known)), Open: left.Open || right.Open}
}

type passes struct {
	member    string
	calling   calling
	receivers Classes
	origin    Classes
	arguments []passed
	open      bool
	within    string
	scope     string
}

func (passes) occurs() {}

type abilities struct {
	names []string
	open  bool
}

func unknownAbilities() abilities { return abilities{open: true} }

func abilitiesOf(names []string) abilities { return abilities{names: names, open: len(names) == 0} }

type asked struct {
	abilities abilities
	subjects  Classes
}

func subjectAt(arguments []passed, at int) Classes {
	if at >= len(arguments) {
		return Classes{}
	}
	return arguments[at].subjects()
}

func models(h *index.Hierarchy, names []string, controller string) Classes {
	if len(names) == 0 {
		return Classes{}
	}
	first := strings.TrimSpace(names[0])
	if strings.Contains(first, nsSeparator) {
		return knownClasses(strings.TrimLeft(first, nsSeparator))
	}
	if len(first) > 1 && strings.ContainsAny(first[:1], quotes) && first[len(first)-1] == first[0] {
		return Classes{}
	}
	var bound []string
	if controller != "" {
		bound = boundByActions(h, controller, first)
	}
	if len(bound) == 0 {
		return unknownClasses()
	}
	return knownClasses(bound...)
}

func middlewareCheck(h *index.Hierarchy, middleware, controller string) (asked, bool) {
	name, parameters, ok := strings.Cut(middleware, middlewareParameters)
	if !ok {
		return asked{}, false
	}
	name = strings.TrimLeft(name, nsSeparator)
	if !strings.EqualFold(name, middlewareCan) && !strings.EqualFold(name, classAuthorize) {
		return asked{}, false
	}
	split := strings.Split(parameters, middlewareJoiner)
	return asked{abilities: abilitiesOf(split[:1]), subjects: models(h, split[1:], controller)}, true
}

type reachKind uint8

const (
	reachPolicy reachKind = iota
	reachBefore
	reachDefined
	reachEvery
)

type abilityCheck struct {
	kind      reachKind
	class     string
	method    string
	abilities []abilityName
}

func (abilityCheck) needles(*framework) []string {
	needles := []string{newWord}
	for _, c := range checks {
		needles = append(needles, c.members...)
	}
	return needles
}

func (a abilityCheck) guessed(f *framework, argument passed, within, scope string) (abilities, bool) {
	objects := slices.ContainsFunc(argument.classes.Known, f.h.Exists) ||
		slices.ContainsFunc(argument.strings, func(name string) bool { return strings.Contains(name, nsSeparator) })
	if !objects {
		return unknownAbilities(), argument.classes.Open && len(argument.strings) == 0
	}
	if within == "" {
		return abilities{}, false
	}
	if scope == "" {
		return unknownAbilities(), true
	}
	pairs, ok := f.gate.resourceAbilities(f.h, scope)
	if !ok {
		return unknownAbilities(), true
	}
	ability := within
	if i := slices.IndexFunc(pairs, func(p abilityPair) bool { return p.key == within }); i >= 0 {
		ability = pairs[i].ability
	}
	return abilitiesOf([]string{ability}), true
}

func (a abilityCheck) asked(f *framework, c form, o passes) []asked {
	switch c.kind {
	case directForm:
		if c.ability >= len(o.arguments) {
			return nil
		}
		return []asked{{abilities: abilitiesOf(o.arguments[c.ability].strings), subjects: subjectAt(o.arguments, c.subject)}}
	case guessedForm:
		if c.ability >= len(o.arguments) {
			return nil
		}
		argument := o.arguments[c.ability]
		var found []asked
		named := slices.DeleteFunc(slices.Clone(argument.strings), func(name string) bool { return strings.Contains(name, nsSeparator) })
		if len(named) > 0 {
			found = append(found, asked{abilities: abilitiesOf(named), subjects: subjectAt(o.arguments, c.subject)})
		}
		if guessed, ok := a.guessed(f, argument, o.within, o.scope); ok {
			found = append(found, asked{abilities: guessed, subjects: argument.subjects()})
		}
		return found
	case resourceForm:
		all := unknownAbilities()
		if o.scope != "" {
			if pairs, ok := f.gate.resourceAbilities(f.h, o.scope); ok {
				names := make([]string, len(pairs))
				for i, p := range pairs {
					names[i] = p.ability
				}
				all = abilitiesOf(names)
			}
		}
		return []asked{{abilities: all, subjects: subjectAt(o.arguments, 0)}}
	case routeCanForm:
		if len(o.arguments) == 0 {
			return nil
		}
		subjects := Classes{}
		if len(o.arguments) > 1 {
			subjects = unknownClasses()
			if second := o.arguments[1]; len(second.strings) > 0 {
				subjects = models(f.h, second.strings, "")
			}
		}
		return []asked{{abilities: abilitiesOf(o.arguments[0].strings), subjects: subjects}}
	}
	controller := ""
	if c.bound == boundToController {
		controller = o.scope
	}
	if len(o.arguments) == 0 {
		return nil
	}
	var found []asked
	for _, middleware := range o.arguments[0].strings {
		if a, ok := middlewareCheck(f.h, middleware, controller); ok {
			found = append(found, a)
		}
	}
	return found
}

func subjectsReach(h *index.Hierarchy, subjects Classes, each func(subject string) (target.Resolution, bool)) (target.Resolution, bool) {
	best, ok := target.Resolution(0), false
	for _, subject := range subjects.Known {
		if !h.Exists(subject) {
			continue
		}
		if r, hit := each(subject); hit && (!ok || r < best) {
			best, ok = r, true
		}
	}
	if ok {
		return best, true
	}
	return target.Unresolved(target.UnknownReceiver), subjects.Open
}

func namedMethod(asked abilities, matches func(method string) bool) (target.Resolution, bool) {
	if slices.ContainsFunc(asked.names, func(ability string) bool { return matches(abilityMethod(ability)) }) {
		return target.Typed, true
	}
	return target.Unresolved(target.UnknownName), asked.open
}

func (a abilityCheck) defined(f *framework, q asked, registered abilityName) (target.Resolution, bool) {
	name, ok := registered.resolved(f.h)
	if !ok {
		return target.ByName, true
	}
	var ability target.Resolution
	switch {
	case slices.Contains(q.abilities.names, name):
		ability = target.Typed
	case q.abilities.open:
		ability = target.Unresolved(target.UnknownName)
	default:
		return 0, false
	}
	if len(q.subjects.Known) == 0 && !q.subjects.Open {
		return ability, true
	}
	unshadowed, ok := subjectsReach(f.h, q.subjects, func(subject string) (target.Resolution, bool) {
		taken, ok := f.gate.takesOver(f.h, subject, name)
		switch {
		case !ok:
			return target.Typed, true
		case taken == target.Typed:
			return 0, false
		}
		return target.ByName, true
	})
	if !ok {
		return 0, false
	}
	return ability.Max(unshadowed), true
}

func (a abilityCheck) everyDefined(f *framework, q asked, registered []abilityName) (target.Resolution, bool) {
	best, ok := target.Resolution(0), false
	for _, r := range registered {
		if found, hit := a.defined(f, q, r); hit && (!ok || found < best) {
			best, ok = found, true
		}
	}
	return best, ok
}

func (a abilityCheck) throughPolicy(f *framework, q asked, matches func(method string) bool) (target.Resolution, bool) {
	ability, ok := namedMethod(q.abilities, matches)
	if !ok {
		return 0, false
	}
	subject, ok := subjectsReach(f.h, q.subjects, func(subject string) (target.Resolution, bool) {
		return f.gate.policyReaches(f.h, subject, a.class)
	})
	if !ok {
		return 0, false
	}
	return ability.Max(subject), true
}

func (a abilityCheck) reach(f *framework, q asked, weak bool) (target.Resolution, bool) {
	if weak && q.abilities.open {
		return 0, false
	}
	switch a.kind {
	case reachPolicy:
		return a.throughPolicy(f, q, func(method string) bool { return strings.EqualFold(method, a.method) })
	case reachBefore:
		policy, viaPolicy := a.throughPolicy(f, q, func(method string) bool { return publicMethod(f.h, a.class, method) })
		definition, viaDefinition := a.everyDefined(f, q, f.gate.abilitiesThroughPolicy(a.class))
		switch {
		case viaPolicy && viaDefinition:
			return min(policy, definition), true
		case viaPolicy:
			return policy, true
		}
		return definition, viaDefinition
	case reachDefined:
		return a.everyDefined(f, q, a.abilities)
	}
	return target.Typed, !weak || slices.ContainsFunc(q.abilities.names, func(ability string) bool { return f.gate.defines(f.h, ability) })
}

func (a abilityCheck) reached(f *framework, o occurrence) (target.Resolution, bool) {
	p, ok := o.(passes)
	if !ok {
		return 0, false
	}
	best, found := target.Resolution(0), false
	for _, c := range checks {
		if !c.edge.opens(p.calling) || !listed(c.members, p.member) {
			continue
		}
		called, ok := anyIs(f.h, p.receivers, c.class)
		if !ok {
			continue
		}
		_, unknown := called.Unknown()
		weak := unknown && !listed(unambiguous, p.member)
		for _, q := range a.asked(f, c.form, p) {
			r, hit := a.reach(f, q, weak)
			if !hit {
				continue
			}
			if r = r.Max(called); !found || r < best {
				best, found = r, true
			}
		}
	}
	return best, found
}

func (f *framework) abilities(class, method string) []trigger {
	if !publicMethod(f.h, class, method) {
		return nil
	}
	var reaches []occasion
	policy := f.gate.mayBePolicy(f.h, class)
	switch {
	case strings.EqualFold(method, methodBefore):
		if policy || len(f.gate.abilitiesThroughPolicy(class)) > 0 {
			reaches = append(reaches, abilityCheck{kind: reachBefore, class: class})
		}
	case policy:
		reaches = append(reaches, abilityCheck{kind: reachPolicy, class: class, method: method})
	}
	if registered := f.gate.abilitiesCalling(f.h, class, method); len(registered) > 0 {
		reaches = append(reaches, abilityCheck{kind: reachDefined, abilities: registered})
	}
	if f.gate.intercepts(f.h, class, method) {
		reaches = append(reaches, abilityCheck{kind: reachEvery})
	}
	if len(reaches) == 0 {
		return nil
	}
	return []trigger{{occasions: reaches, resolution: target.Typed}}
}
