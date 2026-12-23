package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	classAuthFacade      = `Illuminate\Support\Facades\Auth`
	classAuthFactory     = `Illuminate\Contracts\Auth\Factory`
	classGuard           = `Illuminate\Contracts\Auth\Guard`
	classAuthenticatable = `Illuminate\Contracts\Auth\Authenticatable`
	functionAuth         = "auth"
	methodUser           = "user"
	paramGuard           = "guard"
	paramGuardName       = "name"
	optionModel          = "model"
	eloquentProvider     = "eloquent"
)

var builtGuards = []string{"session", "token"}

var driverRegistrars = func() []string {
	var names []string
	for name, r := range registrars {
		switch r.kind {
		case registersDrivers, registersGuards, registersUserProviders:
			names = append(names, name)
		}
	}
	return names
}()

type evidence uint8

const (
	modelsKnown evidence = iota
	modelsUnread
	modelsUndecided
)

type userModels struct {
	classes  []string
	evidence evidence
}

func (m userModels) and(other userModels) userModels {
	return userModels{classes: sortedSet(slices.Concat(m.classes, other.classes)), evidence: max(m.evidence, other.evidence)}
}

func (m userModels) settled() userModels {
	if m.evidence == modelsKnown && len(m.classes) == 0 {
		return userModels{evidence: modelsUndecided}
	}
	return m
}

type guardedUsers struct {
	named map[string]userModels
	every userModels
}

func (g guardedUsers) of(guard types.Type) userModels {
	name, ok := literalText(guard)
	if !ok {
		return g.every
	}
	return g.named[name].settled()
}

func (s *Searcher) readGuards() guardedUsers {
	reading := guardReading{h: s.x.Hierarchy(), configuration: s.x.Configuration()}
	for _, d := range s.authDrivers() {
		names := reading.names(d)
		if names.any.reached {
			return guardedUsers{every: userModels{evidence: modelsUndecided}}
		}
		for _, driver := range names.named {
			if d.kind == registersUserProviders {
				reading.providers = append(reading.providers, driver.name)
			} else {
				reading.guards = append(reading.guards, driver.name)
			}
		}
	}
	found := guardedUsers{named: map[string]userModels{}}
	if scripts.Undecided(reading.configuration.Get(authInstances.collection)) {
		found.every.evidence = modelsUndecided
	}
	for _, guard := range reading.configuration.Entries(authInstances.collection) {
		name, ok := guard.Key.Text()
		if !ok {
			found.every.evidence = modelsUndecided
			continue
		}
		found.named[name] = found.named[name].and(reading.models(guard.Value))
		found.every = found.every.and(found.named[name])
	}
	found.every = found.every.settled()
	return found
}

func (s *Searcher) namesDriver(i int) bool {
	if _, template := s.x.Views().Template(s.x.Sources()[i].Path); template {
		return false
	}
	text := s.x.Sources()[i].Lowered()
	if !strings.Contains(text, functionAuth) {
		return false
	}
	scanned := s.surveys[i].hooks()
	return scanned.drives || scanned.computes && slices.ContainsFunc(driverRegistrars, func(name string) bool { return strings.Contains(text, name) })
}

func (s *Searcher) namingDrivers() []int {
	named := make([]bool, len(s.surveys))
	parallel.For(len(named), func(i int) { named[i] = s.namesDriver(i) })
	var naming []int
	for i, names := range named {
		if names {
			naming = append(naming, i)
		}
	}
	return naming
}

func (s *Searcher) mayMoveGuards(edited int, names index.Names) bool {
	return slices.ContainsFunc(s.namingDrivers(), func(i int) bool { return i == edited || names.MentionedIn(s.x.Sources()[i].Src) })
}

func (s *Searcher) authDrivers() []registeredDriver {
	naming := s.namingDrivers()
	analyzers := s.pool(slices.Concat([]analyzer.Extender{s.containerTypes}, s.plugins))
	drivers := make([][]registeredDriver, len(naming))
	parallel.For(len(naming), func(i int) {
		for _, entry := range s.analyse(s.x.Sources()[naming[i]], analyzers, surroundings{}).registered.entries {
			if family, ok := familyOf(s.x.Hierarchy(), entry.driver.manager); ok && family == &authFamily {
				drivers[i] = append(drivers[i], entry.driver)
			}
		}
	})
	return slices.Concat(drivers...)
}

type guardReading struct {
	selecting
	guards    []string
	providers []string
}

func (r guardReading) models(guard consteval.Value) userModels {
	driver, _ := scripts.Option(guard, optionDriver)
	if name, ok := driver.Text(); !ok || !slices.Contains(builtGuards, name) || slices.Contains(r.guards, name) {
		return userModels{evidence: modelsUndecided}
	}
	name, ok := r.guardProvider(guard).Text()
	if !ok || scripts.Undecided(r.configuration.Get(userProviders)) {
		return userModels{evidence: modelsUndecided}
	}
	var found userModels
	for _, item := range r.configuration.Entries(userProviders) {
		if at, ok := item.Key.Text(); !ok {
			return userModels{evidence: modelsUndecided}
		} else if at == name {
			found = found.and(r.model(item.Value))
		}
	}
	return found.settled()
}

func (r guardReading) model(provider consteval.Value) userModels {
	driver, _ := scripts.Option(provider, optionDriver)
	if name, ok := driver.Text(); !ok || name != eloquentProvider || slices.Contains(r.providers, name) {
		return userModels{evidence: modelsUndecided}
	}
	model, _ := scripts.Option(provider, optionModel)
	class, ok := model.Text()
	switch {
	case !ok:
		return userModels{evidence: modelsUnread}
	case !r.h.Exists(class):
		return userModels{evidence: modelsUndecided}
	}
	return userModels{classes: []string{r.h.Canonical(class)}}
}

func (s *Searcher) guardTypes() analyzer.Extensions {
	if !s.x.Hierarchy().Exists(classGuard) {
		return analyzer.Extensions{}
	}
	t := userTypes{h: s.x.Hierarchy(), users: s.guards}
	return analyzer.Extensions{
		ReturnTypes: extension.ReturnTypes([]extension.Return{
			{On: []analyzer.Callee{{Name: functionAuth}}, Of: t.chosen(paramGuard)},
			{On: slices.Concat(extension.Callees(classAuthFactory, authFamily.selectors...), extension.Callees(classAuthFacade, authFamily.selectors...)), Of: t.chosen(paramGuardName)},
			{On: extension.Callees(classAuthFacade, methodUser), Of: t.current},
			{On: extension.Callees(classGuard, methodUser), Of: t.guarded},
			{On: extension.Callees(laravelRequest, methodUser), Of: t.requested},
		}),
		Methods: []analyzer.MethodsExtension{t},
	}
}

type userTypes struct {
	h     *index.Hierarchy
	users func() guardedUsers
}

func (t userTypes) Method(dst *types.Arena, x analyzer.MemberAccess) (analyzer.ResolvedMethod, bool) {
	if !strings.EqualFold(x.Name, methodUser) || !t.h.Is(x.Class.Name(), classAuthFactory) {
		return analyzer.ResolvedMethod{}, false
	}
	models := t.users().every
	if models.evidence != modelsKnown {
		return analyzer.ResolvedMethod{}, false
	}
	return analyzer.ResolvedMethod{Callable: dst.Callable(types.CallableSpec{Form: types.Closure, Signature: true, Return: nullable(dst, models.classes)})}, true
}

func (t userTypes) current(c analyzer.Call) (types.Type, bool) {
	return authenticated(c.Arena, t.users().every)
}

func (t userTypes) guarded(c analyzer.Call) (types.Type, bool) {
	if !t.frameworks(c.Receiver) {
		return types.Type{}, false
	}
	if chosen := chosenModels(c.Receiver); len(chosen) > 0 {
		return nullable(c.Arena, chosen), true
	}
	return authenticated(c.Arena, t.users().every)
}

func (t userTypes) requested(c analyzer.Call) (types.Type, bool) {
	models := t.users().of(extension.ArgNamed(c, 0, paramGuard))
	switch {
	case !t.frameworks(c.Receiver) || models.evidence == modelsUnread:
		return types.Type{}, false
	case models.evidence == modelsUndecided:
		return c.Arena.Mixed(types.MixedAny), true
	}
	return nullable(c.Arena, models.classes), true
}

func (t userTypes) frameworks(receiver types.Type) bool {
	for atom := range receiver.Atoms() {
		if atom.Kind() != types.KindNamed {
			continue
		}
		if declaring, ok := t.h.Declaring(target.Method, atom.Class(), methodUser); ok && !scripts.IsFramework(declaring) {
			return false
		}
	}
	return true
}

func (t userTypes) chosen(parameter string) func(analyzer.Call) (types.Type, bool) {
	return func(c analyzer.Call) (types.Type, bool) {
		models := t.users().of(extension.ArgNamed(c, 0, parameter))
		if models.evidence == modelsUnread {
			return types.Type{}, false
		}
		var guards []types.Type
		for atom := range c.Returns.Atoms() {
			switch {
			case atom.Kind() != types.KindNamed || !t.h.Is(atom.Class(), classGuard):
				return types.Type{}, false
			case models.evidence == modelsUndecided:
				guards = append(guards, c.Arena.Named(atom.Class(), types.Exact))
			default:
				guards = append(guards, c.Arena.Named(atom.Class(), types.Exact, objectOf(c.Arena, models.classes)))
			}
		}
		return c.Arena.Union(guards...), len(guards) > 0
	}
}

func chosenModels(guard types.Type) []string {
	var models []string
	for atom := range guard.Atoms() {
		if model, ok := extension.TypeArg(atom); ok {
			models = append(models, classesOf(model, "", readObjects).Known...)
		}
	}
	return sortedSet(models)
}

func authenticated(dst *types.Arena, models userModels) (types.Type, bool) {
	switch models.evidence {
	case modelsUnread:
		return types.Type{}, false
	case modelsUndecided:
		return dst.Union(dst.Named(classAuthenticatable, types.Exact), dst.Null()), true
	}
	return nullable(dst, models.classes), true
}

func nullable(dst *types.Arena, classes []string) types.Type {
	return dst.Union(objectOf(dst, classes), dst.Null())
}
