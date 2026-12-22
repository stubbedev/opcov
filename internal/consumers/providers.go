package consumers

import (
	"cmp"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/markdown"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	laravelDeferrableProvider = `Illuminate\Contracts\Support\DeferrableProvider`
	methodProvides            = "provides"
	methodWhen                = index.MethodWhen
	methodRegister            = "register"
	methodBoot                = "boot"
	everyRequestAndCommand    = "every request and command"
	deferredService           = "a service it defers"
	conditionalRegistration   = ", if its conditional registration runs"
)

var (
	bootingCallbacks = []string{"booting", "booted"}
	deferralMethods  = []string{methodProvides, methodWhen}
)

type phase uint8

const (
	phaseRegister phase = iota
	phaseBoot
	phaseCount
)

var phaseMethods = [phaseCount]string{phaseRegister: methodRegister, phaseBoot: methodBoot}

func (p phase) MarshalText() ([]byte, error) { return []byte(phaseMethods[p]), nil }

type deferredLoad struct {
	Services *[]string `json:"services"`
	Events   []string  `json:"events,omitempty"`
}

type providerLoad struct {
	Deferred deferredLoad `json:"deferred"`
}

type providerEntry struct {
	kinded
	Provider   string             `json:"provider"`
	Phase      phase              `json:"phase"`
	Registered scripts.Registered `json:"registered,omitempty"`
	Load       *providerLoad      `json:"load,omitempty"`
}

func (providerEntry) kind() entryKind { return entryProvider }

func (e providerEntry) compareSame(other EntryPoint) int {
	o := other.(providerEntry)
	return cmp.Or(cmp.Compare(e.Provider, o.Provider), cmp.Compare(e.Phase, o.Phase), cmp.Compare(e.Registered, o.Registered))
}

func (e providerEntry) Describe() string {
	when := everyRequestAndCommand
	if e.Load != nil {
		resolved := deferredService
		if services := e.Load.Deferred.Services; services != nil {
			resolved = markdown.Codes(*services)
		}
		when = "when " + resolved + " is resolved"
		if events := e.Load.Deferred.Events; len(events) > 0 {
			when += " or " + markdown.Codes(events) + " fires"
		}
	}
	described := when + ", as service provider " + markdown.Code(e.Provider+"::"+phaseMethods[e.Phase])
	if e.Registered == scripts.Conditionally {
		described += conditionalRegistration
	}
	return described
}

type booting struct{ owner, runs memberRef }

type deferral struct {
	class  string
	method string
	listed []string
}

func (s *hookScan) providerMethod(m ast.Method) {
	if s.class == "" || m.Body().IsNil() || !listed(deferralMethods, s.method) {
		return
	}
	value, ok := returnedValue(m.Body())
	if !ok {
		return
	}
	if names, ok := s.listedNames(value); ok {
		s.found.deferrals = append(s.found.deferrals, deferral{class: s.class, method: s.method, listed: names})
	}
}

func (s *hookScan) listedNames(e ast.Expr) ([]string, bool) {
	list, ok := ast.As[ast.Array](e)
	if !ok {
		return nil, false
	}
	names := make([]string, 0, list.Items().Len())
	for _, item := range list.Items().All() {
		if item.IsNil() || !item.Key().IsNil() || item.Unpack() {
			return nil, false
		}
		name, ok := s.text(item.Value())
		if !ok {
			return nil, false
		}
		names = append(names, name)
	}
	return names, true
}

func (s *hookScan) bootingCallback(call ast.MethodCall) {
	name, ok := memberName(call.Name(), s.source.Src)
	if !ok || s.class == "" || s.method == "" || !listed(bootingCallbacks, name) || !codex.IsThis(call.Object(), s.source.Src) || call.Args().Args().Len() == 0 {
		return
	}
	pair, ok := ast.As[ast.Array](call.Args().Args().At(0).Value())
	if !ok || pair.Items().Len() != 2 || pair.Items().At(0).IsNil() || pair.Items().At(1).IsNil() || !codex.IsThis(pair.Items().At(0).Value(), s.source.Src) {
		return
	}
	if method, ok := ast.StringValue(pair.Items().At(1).Value(), s.source.Src); ok {
		s.found.bootings = append(s.found.bootings, booting{owner: refOf(s.class, s.method), runs: refOf(s.class, method)})
	}
}

type providerReach struct {
	provider   string
	registered scripts.Registered
	phase      phase
	load       *providerLoad
}

func (f *framework) reachProviders(registered []scripts.Provider, all []*hooks) map[memberRef][]providerReach {
	lists := map[memberRef][]string{}
	var bootings []booting
	for _, found := range all {
		for _, d := range found.deferrals {
			lists[refOf(d.class, d.method)] = d.listed
		}
		bootings = append(bootings, found.bootings...)
	}
	reached := map[memberRef][]providerReach{}
	for _, r := range registered {
		k, ok := f.h.Class(r.Class)
		if !ok {
			continue
		}
		provider := k.Name()
		load := f.providerLoad(provider, lists)
		for p, method := range phaseMethods {
			if declaring, ok := f.h.Declaring(target.Method, provider, method); ok {
				at := refOf(declaring, method)
				reached[at] = append(reached[at], providerReach{provider: provider, registered: r.Registered, phase: phase(p), load: load})
			}
		}
	}
	for _, b := range bootings {
		reached[b.runs] = append(reached[b.runs], reached[b.owner]...)
	}
	return reached
}

func (f *framework) providerLoad(provider string, lists map[memberRef][]string) *providerLoad {
	if !f.basedOn(provider, laravelDeferrableProvider) {
		return nil
	}
	listedBy := func(method string) ([]string, bool) {
		declaring, ok := f.h.Declaring(target.Method, provider, method)
		if !ok {
			return nil, false
		}
		found, ok := lists[refOf(declaring, method)]
		canonical := make([]string, len(found))
		for i, class := range found {
			canonical[i] = f.h.Canonical(class)
		}
		return canonical, ok
	}
	load := &providerLoad{}
	if services, ok := listedBy(methodProvides); ok {
		load.Deferred.Services = &services
	}
	load.Deferred.Events, _ = listedBy(methodWhen)
	return load
}

func (f *framework) deferredLoads(at memberRef) []trigger {
	var found []trigger
	for _, r := range f.providers[at] {
		if r.load == nil {
			continue
		}
		var occasions []occasion
		if services := r.load.Deferred.Services; services != nil {
			for _, service := range *services {
				occasions = append(occasions, meets{moment: momentResolved, runs: runs{class: service}, subject: everyInstance})
			}
		}
		for _, name := range r.load.Deferred.Events {
			e := f.classify(name)
			occasions = append(occasions, announced{channel: eventChannel, event: e})
			if e.heardOnCreation() {
				occasions = append(occasions, heard{event: e})
			}
		}
		if len(occasions) > 0 {
			found = append(found, trigger{occasions: occasions, resolution: target.Typed})
		}
	}
	return found
}

func (f *framework) providerEntries(member target.Target) []EntryPoint {
	var entries []EntryPoint
	for _, r := range f.providers[refOf(member.Class, member.Member)] {
		entries = append(entries, providerEntry{kinded: kindOf(entryProvider), Provider: r.provider, Phase: r.phase, Registered: r.registered, Load: r.load})
	}
	return entries
}
