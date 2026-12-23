package scripts

import (
	"maps"
	"slices"
	"strings"
	"sync"
)

// CallSites are the calls one script makes to any of the methods.
type CallSites struct {
	methods []string
	calls   []callSite
}

type siteMemo struct {
	mu    sync.Mutex
	known []CallSites
	asked []CallSites
	grown bool
}

func find(sites []CallSites, methods []string) (CallSites, bool) {
	at := slices.IndexFunc(sites, func(s CallSites) bool { return slices.Equal(s.methods, methods) })
	if at < 0 {
		return CallSites{}, false
	}
	return sites[at], true
}

func (p Parsed) callSites(methods map[string]bool) []callSite {
	wanted := slices.Sorted(maps.Keys(methods))
	memo := p.sites
	memo.mu.Lock()
	defer memo.mu.Unlock()
	if found, ok := find(memo.asked, wanted); ok {
		return found.calls
	}
	found, ok := find(memo.known, wanted)
	if !ok {
		found, memo.grown = CallSites{methods: wanted}, true
		if slices.ContainsFunc(wanted, func(method string) bool { return strings.Contains(p.lowered(), method) }) {
			found.calls = collect(p, methods).calls
		}
	}
	memo.asked = append(memo.asked, found)
	return found.calls
}

// CallSites returns the calls that were asked for, and whether any of them had
// to be collected.
func (p Parsed) CallSites() (asked []CallSites, collected bool) {
	p.sites.mu.Lock()
	defer p.sites.mu.Unlock()
	return p.sites.asked, p.sites.grown
}
