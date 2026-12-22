package consumers

import (
	"slices"

	"github.com/stubbedev/phpkit/consteval"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	userProviders     = "auth.providers"
	userProvider      = "auth.defaults.provider"
	optionProvider    = "provider"
	propertyDriverKey = "driverKey"
)

type decision struct {
	resolution target.Resolution
	reached    bool
}

func decided(r target.Resolution) decision { return decision{resolution: r, reached: true} }

func (d decision) or(other decision) decision {
	if !d.reached || other.reached && other.resolution < d.resolution {
		return other
	}
	return d
}

type instanceName struct {
	name       string
	resolution target.Resolution
}

type instanceChoice struct {
	any   decision
	named []instanceName
}

func unknownChoice() instanceChoice { return instanceChoice{any: decided(target.ByName)} }

func (c instanceChoice) of(name string) decision {
	found := c.any
	for _, instance := range c.named {
		if instance.name == name {
			found = found.or(decided(instance.resolution))
		}
	}
	return found
}

func (c instanceChoice) matching(value consteval.Value) decision {
	if text, ok := value.Text(); ok {
		return c.of(text)
	}
	if scripts.Undecided(value) && (len(c.named) > 0 || c.any.reached) {
		return decided(target.ByName)
	}
	return c.any
}

type fixedDecision struct {
	member   string
	decision decision
}

type selection struct {
	family   *managerFamily
	manager  string
	chosen   instanceChoice
	fallback decision
	fixed    []fixedDecision
}

func (s selection) possibly() decision {
	if s.chosen.any.reached || len(s.chosen.named) > 0 || s.fallback.reached {
		return decided(target.ByName)
	}
	return decision{}
}

func (s selection) named(names []string) decision {
	var found decision
	for _, name := range names {
		found = found.or(s.chosen.of(name))
	}
	return found
}

type selecting struct {
	h             *index.Hierarchy
	configuration scripts.Configuration
	methods       managerMethods
}

func (s selecting) assumed(key, assumed string) consteval.Value {
	value := s.configuration.Get(key)
	if value.Kind() == consteval.Null {
		return consteval.StringValue(assumed)
	}
	return value
}

func (s selecting) instancesBy(collection string, by func(name string, item consteval.Value) decision) instanceChoice {
	var chosen instanceChoice
	if scripts.Undecided(s.configuration.Get(collection)) {
		chosen = unknownChoice()
	}
	for _, item := range s.configuration.Entries(collection) {
		name, _ := item.Key.Text()
		if d := by(name, item.Value); d.reached {
			chosen.named = append(chosen.named, instanceName{name: name, resolution: d.resolution})
		}
	}
	return chosen
}

func (s selecting) drivenBy(collection, option string, drivers instanceChoice) instanceChoice {
	return s.instancesBy(collection, func(_ string, item consteval.Value) decision {
		driver, _ := scripts.Option(item, option)
		return drivers.matching(driver)
	})
}

func (s selecting) guardsProvidedBy(drivers instanceChoice) instanceChoice {
	providers := s.drivenBy(userProviders, optionDriver, drivers)
	return s.instancesBy(authInstances.collection, func(_ string, guard consteval.Value) decision {
		return providers.matching(s.guardProvider(guard))
	})
}

func (s selecting) guardProvider(guard consteval.Value) consteval.Value {
	provider, given := scripts.Option(guard, optionProvider)
	if !given || provider.Kind() == consteval.Null {
		return s.configuration.Get(userProvider)
	}
	return provider
}

func (s selecting) instances(family *managerFamily, manager string, drivers instanceChoice) instanceChoice {
	switch i := family.instances.(type) {
	case configuredInstances:
		if !i.alsoByName {
			return s.drivenBy(i.collection, i.driver, drivers)
		}
		return s.instancesBy(i.collection, func(name string, item consteval.Value) decision {
			driver, _ := scripts.Option(item, i.driver)
			return drivers.of(name).or(drivers.matching(driver))
		})
	case clientInstances:
		return instanceChoice{any: drivers.matching(s.assumed(i.key, i.assumed))}
	case declaredInstances:
		declaring, ok := s.h.Declaring(target.Method, manager, methodInstanceConfig)
		if collection, read := s.methods.instances[refOf(declaring, methodInstanceConfig)]; ok && read {
			return s.drivenBy(collection, s.driverKey(manager), drivers)
		}
		return unknownChoice()
	}
	return drivers
}

func (s selecting) driverKey(manager string) string {
	if property, ok := s.h.Lookup(target.Property, manager, propertyDriverKey); ok {
		if key, ok := literalText(property.Member().Value()); ok {
			return key
		}
	}
	return optionDriver
}

func (s selecting) declaredDefault(manager string) (consteval.Value, bool) {
	for _, method := range defaultMethods {
		declaring, ok := s.h.Declaring(target.Method, manager, method)
		if !ok {
			continue
		}
		if found, ok := s.methods.defaults[refOf(declaring, method)]; ok {
			if found.key != "" {
				return s.configuration.Get(found.key), true
			}
			return consteval.StringValue(found.literal), true
		}
	}
	return consteval.Value{}, false
}

func (s selecting) fallback(family *managerFamily, manager string, chosen instanceChoice) decision {
	key := ""
	switch i := family.instances.(type) {
	case configuredInstances:
		return chosen.matching(s.configuration.Get(i.fallback))
	case clientInstances:
		return chosen.any
	case driverInstances:
		key = i.fallback
	}
	if declared, ok := s.declaredDefault(manager); ok {
		return chosen.matching(declared)
	}
	if key != "" {
		return chosen.matching(s.configuration.Get(key))
	}
	return selection{chosen: chosen}.possibly()
}

func (s selecting) selection(family *managerFamily, manager string, chosen instanceChoice) selection {
	found := selection{family: family, manager: manager, chosen: chosen, fallback: s.fallback(family, manager, chosen)}
	for _, fixed := range family.fixed {
		if d := chosen.matching(s.assumed(fixed.key, fixed.assumed)); d.reached {
			found.fixed = append(found.fixed, fixedDecision{member: fixed.member, decision: d})
		}
	}
	return found
}

func (s selecting) logChannel(channel string) selection {
	return s.selection(&logFamily, logFamily.manager, instanceChoice{named: []instanceName{{name: channel, resolution: target.Typed}}})
}

func (s selecting) names(d registeredDriver) instanceChoice {
	if d.name != nil {
		return instanceChoice{named: []instanceName{{name: *d.name, resolution: target.Typed}}}
	}
	if d.configKey == "" {
		return unknownChoice()
	}
	name := s.configuration.Get(d.configKey)
	if text, ok := name.Text(); ok {
		return instanceChoice{named: []instanceName{{name: text, resolution: target.Typed}}}
	}
	if scripts.Undecided(name) {
		return unknownChoice()
	}
	return instanceChoice{}
}

func (s selecting) registered(d registeredDriver, names instanceChoice) selection {
	manager := d.manager
	family, _ := familyOf(s.h, manager)
	if d.kind == registersUserProviders {
		return s.selection(family, manager, s.guardsProvidedBy(names))
	}
	return s.selection(family, manager, s.instances(family, manager, names))
}

type selects struct{ selection selection }

func (s selects) manages(f *framework, receivers Classes) bool {
	return slices.ContainsFunc(receivers.Known, func(class string) bool {
		return f.anyForwarding(class, func(reached string) bool {
			return f.h.Exists(s.selection.manager) && f.h.Is(reached, s.selection.manager)
		})
	})
}

func (s selects) passed(f *framework, o passes) decision {
	if s.selection.family.connectsJobs && o.calling == onObject && listed(reroutingMembers, o.member) {
		for _, holder := range throughHolders {
			if _, ok := anyIs(f.h, o.receivers, holder); ok {
				return s.selected(o)
			}
		}
	}
	if !listed(s.selection.family.selectors, o.member) || !s.manages(f, o.receivers) {
		return decision{}
	}
	if len(o.arguments) == 0 && !o.open {
		return s.selection.fallback
	}
	return s.selected(o)
}

func (s selects) selected(o passes) decision {
	if len(o.arguments) == 0 || len(o.arguments[0].strings) == 0 {
		return s.selection.possibly()
	}
	return s.selection.named(o.arguments[0].strings)
}

func (s selects) connected(f *framework, jobs []string) decision {
	var found decision
	if !s.selection.family.connectsJobs {
		return found
	}
	for _, job := range jobs {
		if !f.basedOn(job, classShouldQueue) {
			continue
		}
		by := s.selection.fallback
		if property, ok := f.h.Lookup(target.Property, job, propertyConnection); ok {
			if connection, ok := literalText(property.Member().Value()); ok {
				by = s.selection.chosen.of(connection)
			}
		}
		found = found.or(by)
	}
	return found
}

func (s selects) decide(f *framework, o occurrence) decision {
	switch at := o.(type) {
	case passes:
		return s.passed(f, at)
	case created:
		return s.connected(f, at.classes)
	case called:
		for _, fixed := range s.selection.fixed {
			if listed([]string{fixed.member}, at.member) && s.manages(f, at.receivers) {
				return fixed.decision
			}
		}
		if listed(s.selection.family.forwarded, at.member) && s.manages(f, at.receivers) {
			return s.selection.fallback
		}
	case forwarded:
		if !listed(s.selection.family.selectors, at.member) && s.manages(f, at.receivers) {
			return s.selection.fallback
		}
	}
	return decision{}
}

func (s selects) reached(f *framework, o occurrence) (target.Resolution, bool) {
	d := s.decide(f, o)
	return d.resolution, d.reached
}

func (s selects) needles(f *framework) []string {
	needles := append(s.selection.family.needles(), forwardedWord, index.ShortName(s.selection.manager))
	return append(needles, f.forwardingTo(func(class string) bool { return f.h.Is(class, s.selection.manager) })...)
}
