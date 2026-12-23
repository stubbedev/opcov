package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
)

const classMakesHTTPRequests = `Illuminate\Foundation\Testing\Concerns\MakesHttpRequests`

type sender interface {
	sentBy(f *framework) Classes
	forCopy(user, parent string) sender
}

type objectSender struct{ receivers Classes }

type pestSender struct{ function, file string }

func (s objectSender) sentBy(*framework) Classes { return s.receivers }

func (s objectSender) forCopy(user, parent string) sender {
	return objectSender{receivers: s.receivers.forCopy(user, parent)}
}

func (s pestSender) sentBy(f *framework) Classes {
	if fromPestPlugin(s.function) || f.pest.declares(s.function) {
		return knownClasses(f.pest.testCase(s.file))
	}
	return unknownClasses()
}

func (s pestSender) forCopy(string, string) sender { return s }

type RequestUse struct {
	Member  string
	Sender  sender
	Request routes.Request
}

type Mocking uint8

const (
	MocksClasses Mocking = iota
	MocksFacadeRoots
)

func (m Mocking) receivers(h *index.Hierarchy, mocked Classes) Classes {
	if m == MocksFacadeRoots {
		return mocked.facadeRoots(h)
	}
	return mocked
}

type ExpectedUse struct {
	Member    string
	Receivers Classes
	Mocking   Mocking
}

func (r RequestUse) appendWords(words []string) []string {
	return append(words, strings.ToLower(r.Member))
}

func (r ExpectedUse) appendWords(words []string) []string {
	return append(words, strings.ToLower(r.Member))
}

func (r RequestUse) forCopy(user, parent string) Reference {
	r.Sender = r.Sender.forCopy(user, parent)
	return r
}

func (r ExpectedUse) forCopy(user, parent string) Reference {
	r.Receivers = r.Receivers.forCopy(user, parent)
	return r
}

type requested struct{ selected []routes.Selected }

func (requested) occurs() {}

func (f *framework) requestedRoutes(r RequestUse) []occurrence {
	if sent, ok := anyIs(f.h, r.Sender.sentBy(f), classMakesHTTPRequests); !ok || sent != target.Typed {
		return nil
	}
	return []occurrence{requested{selected: f.routes.Selected(r.Request)}}
}

type routeUse struct{ routes []routes.Route }

func (u routeUse) reached(_ *framework, o occurrence) (target.Resolution, bool) {
	at, ok := o.(requested)
	if !ok {
		return 0, false
	}
	best, found := target.Resolution(0), false
	for _, s := range at.selected {
		if !slices.ContainsFunc(u.routes, func(route routes.Route) bool { return route.Compare(s.Route) == 0 }) {
			continue
		}
		if !found || s.Resolution < best {
			best, found = s.Resolution, true
		}
	}
	return best, found
}

func (routeUse) needles(*framework) []string { return routes.RequestMembers() }

func (f *framework) requests(member target.Target) []trigger {
	entries := f.routes.Entering(member)
	if len(entries) == 0 {
		return nil
	}
	entered := make([]routes.Route, 0, len(entries))
	for _, entry := range entries {
		entered = append(entered, entry.Route)
	}
	slices.SortFunc(entered, routes.Route.Compare)
	entered = slices.CompactFunc(entered, func(a, b routes.Route) bool { return a.Compare(b) == 0 })
	return []trigger{{occasions: []occasion{routeUse{routes: entered}}, resolution: target.Typed}}
}
