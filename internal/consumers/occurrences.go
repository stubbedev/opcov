package consumers

import (
	"slices"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

func (f *framework) occurrences(r Reference, scope index.Scope) []occurrence {
	switch r := r.(type) {
	case PassedUse:
		return []occurrence{passes{member: r.Member, calling: r.Calling, receivers: r.Receivers, origin: r.Origin, arguments: r.Arguments, open: r.Open, within: r.Within, scope: scope.Class}}
	case ForwardedUse:
		return []occurrence{r.forwarded(f.h, scope)}
	case NewUse:
		return []occurrence{created{classes: r.Classes.Known}}
	case StaticUse:
		found := []occurrence{called{member: r.Member, calling: onClass, receivers: r.Receivers, query: r.Receivers, scope: scope}}
		found = append(found, f.namedByMethod(r.Member, r.Receivers, r.Argument)...)
		found = append(found, f.handedByMethod(r.Member, r.Receivers, r.Argument, scope)...)
		return append(found, f.creations(r.Member, r.Receivers)...)
	case MethodUse:
		found := []occurrence{called{member: r.Member, calling: onObject, receivers: r.Receivers, query: r.Query, scope: scope}}
		found = append(found, f.namedByMethod(r.Member, r.Receivers, r.Argument)...)
		found = append(found, f.handedByMethod(r.Member, r.Receivers, r.Argument, scope)...)
		if !listed(relationDefinitions, r.Member) {
			return found
		}
		models := slices.DeleteFunc(slices.Clone(r.Argument.names), func(class string) bool {
			return !f.h.Exists(class) || !f.h.Is(class, index.EloquentModel)
		})
		if len(models) > 0 {
			found = append(found, instantiates{classes: knownClasses(models...)})
		}
		return found
	case FunctionUse:
		found := f.named(r.Argument, func(c caller) (target.Resolution, bool) {
			return target.Typed, c.function != "" && listed(r.Candidates, c.function)
		})
		return append(found, f.handedByFunction(r.Candidates, r.Argument, scope)...)
	case RequestUse:
		return f.requestedRoutes(r)
	case HandedUse:
		return []occurrence{met{moment: r.Moment, classes: r.Classes, scope: scope}}
	case RuledUse:
		return []occurrence{ruled{name: r.Name}}
	case SerializedUse:
		return []occurrence{serialized{models: r.Models}}
	case RelationUse:
		return []occurrence{relationNamed{models: r.Models, path: r.Path}}
	case ServedUse:
		return []occurrence{served{servers: r.Servers}}
	case PropertyUse:
		return []occurrence{readProperty{member: r.Member, receivers: r.Receivers}}
	case AttributeUse:
		return []occurrence{accessedAttribute{models: r.Models, key: r.Key, access: r.Access}}
	}
	return nil
}

func (f *framework) namedByMethod(member string, receivers Classes, arg argument) []occurrence {
	return f.named(arg, func(c caller) (target.Resolution, bool) {
		if c.class == "" || !listed(c.methods, member) {
			return 0, false
		}
		return anyIs(f.h, receivers, c.class)
	})
}

type announcement struct {
	channel    channel
	resolution target.Resolution
}

func (f *framework) named(arg argument, callee func(caller) (target.Resolution, bool)) []occurrence {
	var channels []announcement
	for _, c := range callers {
		r, ok := callee(c)
		if !ok {
			continue
		}
		i := slices.IndexFunc(channels, func(a announcement) bool { return a.channel == c.channel })
		if i < 0 {
			channels = append(channels, announcement{channel: c.channel, resolution: r})
			continue
		}
		channels[i].resolution = min(channels[i].resolution, r)
	}
	var found []occurrence
	for _, a := range channels {
		if !a.channel.namesObjects() || len(arg.objects) == 0 {
			found = append(found, named{channel: a.channel, names: arg.names, resolution: a.resolution})
			continue
		}
		found = append(found, named{channel: a.channel, names: slices.Concat(arg.names, arg.objects), resolution: a.resolution})
		var held []string
		for _, object := range arg.objects {
			held = append(held, f.h.Descendants(object)...)
		}
		if len(held) > 0 {
			found = append(found, named{channel: a.channel, names: held, resolution: a.resolution.Max(target.ByName)})
		}
	}
	return found
}

func (f *framework) creations(member string, receivers Classes) []occurrence {
	var found []occurrence
	var all []string
	for _, c := range creators {
		if !listed(f.creatorMethods[c.used], member) {
			continue
		}
		by := slices.DeleteFunc(slices.Clone(receivers.Known), func(class string) bool { return !f.h.UsesTrait(class, c.used) })
		if len(by) == 0 {
			continue
		}
		if c.naming {
			found = append(found, named{channel: c.names, names: by, resolution: target.Typed})
		}
		all = append(all, by...)
	}
	if len(all) > 0 {
		found = append(found, created{classes: sortedSet(all)})
	}
	return found
}
