package graph

import (
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
)

type Link struct {
	From NodeID  `json:"from"`
	To   NodeID  `json:"to"`
	Via  *string `json:"via"`
}

func linkOf(e Edge) Link { return Link{From: e.From, To: e.To, Via: e.Via} }

type Risks struct {
	StopsResolving            []Link                    `json:"stops_resolving"`
	StartsResolving           []Link                    `json:"starts_resolving"`
	UntouchedSignatureCallers []Link                    `json:"untouched_signature_callers"`
	UnprovenUses              []Link                    `json:"unproven_uses"`
	UntypedUses               []consumers.UnresolvedUse `json:"untyped_uses"`
	BrokenRoutes              []routes.BrokenRoute      `json:"broken_routes"`
	Untested                  *[]NodeID                 `json:"untested"`
}

func risksOf(nodes []Node, edges []Edge, untypedUses []consumers.UnresolvedUse, broken []routes.BrokenRoute) Risks {
	byID := make(map[NodeID]Node, len(nodes))
	for _, n := range nodes {
		byID[n.ID] = n
	}
	risks := Risks{StopsResolving: []Link{}, StartsResolving: []Link{}, UntouchedSignatureCallers: []Link{}, UnprovenUses: []Link{}, UntypedUses: untypedUses, BrokenRoutes: append([]routes.BrokenRoute{}, broken...)}
	for _, e := range edges {
		link := linkOf(e)
		switch e.Change {
		case NoLongerResolves:
			risks.StopsResolving = append(risks.StopsResolving, link)
		case NowResolves:
			risks.StartsResolving = append(risks.StartsResolving, link)
		}
		if len(e.Head) == 0 {
			continue
		}
		to, toFound := byID[e.To]
		from, fromFound := byID[e.From]
		if toFound && fromFound && to.Change == SignatureChanged && from.Change == Unchanged {
			risks.UntouchedSignatureCallers = append(risks.UntouchedSignatureCallers, link)
		}
		if e.Resolution.ByName() && toFound && to.Depth == 0 {
			risks.UnprovenUses = append(risks.UnprovenUses, link)
		}
	}
	return risks
}

type Impact struct {
	Callers       int `json:"callers"`
	ProvenCallers int `json:"proven_callers"`
	EntryPoints   int `json:"entry_points"`
}

func reaching(start NodeID, edges []Edge, follows func(Edge) bool) map[NodeID]bool {
	callers := map[NodeID][]NodeID{}
	for _, e := range edges {
		if follows(e) {
			callers[e.To] = append(callers[e.To], e.From)
		}
	}
	reached := map[NodeID]bool{}
	pending := []NodeID{start}
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, caller := range callers[id] {
			if caller != start && !reached[caller] {
				reached[caller] = true
				pending = append(pending, caller)
			}
		}
	}
	return reached
}

func every(Edge) bool { return true }

func typed(e Edge) bool { return e.Resolution == target.Typed }

func impacts(nodes []Node, edges []Edge) []*Impact {
	entries := make(map[NodeID]int, len(nodes))
	for _, n := range nodes {
		entries[n.ID] = len(n.Entries)
	}
	found := make([]*Impact, len(nodes))
	for i, n := range nodes {
		if n.Depth != 0 {
			continue
		}
		callers := reaching(n.ID, edges, every)
		entryPoints := entries[n.ID]
		for caller := range callers {
			entryPoints += entries[caller]
		}
		found[i] = &Impact{Callers: len(callers), ProvenCallers: len(reaching(n.ID, edges, typed)), EntryPoints: entryPoints}
	}
	return found
}
