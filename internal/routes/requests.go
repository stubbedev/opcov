package routes

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	optionalParameter = "?"
	schemeSeparator   = "://"
	queryStarts       = "?#"
)

type Piece struct {
	text string
	hole bool
}

func Text(text string) Piece { return Piece{text: text} }

var Hole = Piece{hole: true}

func comparePieces(a, b []Piece) int {
	return slices.CompareFunc(a, b, func(a, b Piece) int {
		return cmp.Or(cmp.Compare(boolOrder(a.hole), boolOrder(b.hole)), cmp.Compare(a.text, b.text))
	})
}

func boolOrder(b bool) int {
	if b {
		return 1
	}
	return 0
}

func StartsQuery(text string) bool { return strings.IndexAny(text, queryStarts) == 0 }

func Literal(pieces []Piece) bool {
	return !slices.ContainsFunc(pieces, func(p Piece) bool { return p.hole })
}

func Normalized(pieces []Piece) []Piece {
	var merged []Piece
	for _, piece := range pieces {
		if len(merged) > 0 {
			last := &merged[len(merged)-1]
			if !last.hole && !piece.hole {
				last.text += piece.text
				continue
			}
			if last.hole && piece.hole {
				continue
			}
		}
		merged = append(merged, piece)
	}
	var kept []Piece
	for _, piece := range merged {
		if cut := strings.IndexAny(piece.text, queryStarts); !piece.hole && cut >= 0 {
			kept = append(kept, Text(piece.text[:cut]))
			break
		}
		kept = append(kept, piece)
	}
	if len(kept) > 0 && !kept[0].hole {
		if _, after, schemed := strings.Cut(kept[0].text, schemeSeparator); schemed {
			if slash := strings.Index(after, pathSeparator); slash >= 0 {
				kept[0] = Text(after[slash:])
			} else {
				kept = kept[1:]
				if len(kept) > 0 && kept[0].hole {
					kept = kept[1:]
				}
				if len(kept) > 0 {
					kept = append([]Piece{Hole}, kept...)
				}
			}
		}
	}
	if first := slices.IndexFunc(kept, func(p Piece) bool { return !p.hole }); first >= 0 {
		kept[first].text = strings.TrimLeft(kept[first].text, pathSeparator)
	}
	if last := len(kept) - 1; last >= 0 && !kept[last].hole {
		kept[last].text = strings.TrimRight(kept[last].text, pathSeparator)
	}
	return slices.DeleteFunc(kept, func(p Piece) bool { return !p.hole && p.text == token.TextNone })
}

type label struct {
	char     rune
	nonSlash bool
	any      bool
}

func (l label) meets(other label) bool {
	switch {
	case l.any || other.any:
		return true
	case l.nonSlash && other.nonSlash:
		return true
	case l.nonSlash:
		return other.char != '/'
	case other.nonSlash:
		return l.char != '/'
	}
	return l.char == other.char
}

type edge struct {
	label label
	to    int
}

type automaton struct {
	edges [][]edge
	empty [][]int
}

func (a *automaton) state() int {
	a.edges = append(a.edges, nil)
	a.empty = append(a.empty, nil)
	return len(a.edges) - 1
}

func (a *automaton) edge(from int, l label, to int) {
	a.edges[from] = append(a.edges[from], edge{l, to})
}

func (a *automaton) skip(from, to int) { a.empty[from] = append(a.empty[from], to) }

func (a *automaton) literal(from int, text string) int {
	current := from
	for _, char := range text {
		next := a.state()
		a.edge(current, label{char: char}, next)
		current = next
	}
	return current
}

func (a *automaton) parameter(from int) int {
	inside := a.state()
	a.edge(from, label{nonSlash: true}, inside)
	a.edge(inside, label{nonSlash: true}, inside)
	return inside
}

func (a *automaton) closure(states ...int) []int {
	reached := map[int]bool{}
	pending := states
	for len(pending) > 0 {
		state := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if reached[state] {
			continue
		}
		reached[state] = true
		pending = append(pending, a.empty[state]...)
	}
	found := make([]int, 0, len(reached))
	for state := range reached {
		found = append(found, state)
	}
	slices.Sort(found)
	return found
}

func routeAutomaton(uri string) (*automaton, int) {
	a := &automaton{}
	start := a.state()
	if uri == fallbackURI {
		a.edge(start, label{any: true}, start)
		return a, start
	}
	current, rest := start, uri
	for {
		open := strings.Index(rest, wildcardOpen)
		if open < 0 {
			break
		}
		before, after := rest[:open], rest[open:]
		end := strings.Index(after, wildcardClose)
		if end < 0 {
			break
		}
		parameter := after[1:end]
		rest = after[end+1:]
		if !strings.HasSuffix(parameter, optionalParameter) {
			current = a.parameter(a.literal(current, before))
			continue
		}
		required, separated := strings.CutSuffix(before, pathSeparator)
		current = a.literal(current, required)
		finish := a.state()
		a.skip(current, finish)
		from := current
		if separated {
			from = a.literal(current, pathSeparator)
		}
		inside := a.parameter(from)
		a.skip(inside, finish)
		current = finish
	}
	return a, a.literal(current, rest)
}

func requestAutomaton(pieces []Piece) (*automaton, int) {
	a := &automaton{}
	current := a.state()
	for _, piece := range pieces {
		if !piece.hole {
			current = a.literal(current, piece.text)
			continue
		}
		next := a.state()
		a.edge(current, label{any: true}, current)
		a.skip(current, next)
		current = next
	}
	return a, current
}

type pair struct{ left, right int }

func admits(uri string, pieces []Piece) bool {
	route, routeEnd := routeAutomaton(strings.Trim(uri, pathSeparator))
	request, requestEnd := requestAutomaton(pieces)
	seen := map[pair]bool{}
	var pending []pair
	for _, left := range route.closure(0) {
		for _, right := range request.closure(0) {
			pending = append(pending, pair{left, right})
		}
	}
	for len(pending) > 0 {
		p := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[p] {
			continue
		}
		seen[p] = true
		if p.left == routeEnd && p.right == requestEnd {
			return true
		}
		for _, l := range route.edges[p.left] {
			for _, r := range request.edges[p.right] {
				if !l.label.meets(r.label) {
					continue
				}
				for _, left := range route.closure(l.to) {
					for _, right := range request.closure(r.to) {
						pending = append(pending, pair{left, right})
					}
				}
			}
		}
	}
	return false
}

type DestinationKind uint8

const (
	ToName DestinationKind = iota
	ToAction
	ToPath
	ToUnknown
)

type Destination struct {
	Kind   DestinationKind
	Name   string
	Action Action
	Pieces []Piece
}

func CompareDestinations(a, b Destination) int {
	return cmp.Or(
		cmp.Compare(a.Kind, b.Kind),
		cmp.Compare(a.Name, b.Name),
		cmp.Compare(a.Action.Class, b.Action.Class),
		cmp.Compare(a.Action.Method, b.Action.Method),
		comparePieces(a.Pieces, b.Pieces),
	)
}

type Aimed struct {
	Destination Destination
	Resolution  target.Resolution
}

type Sending struct {
	Verb         string
	VerbArgument bool
}

var requestMembers = map[string]Sending{
	"get": {Verb: verbGet}, "getjson": {Verb: verbGet},
	"post": {Verb: verbPost}, "postjson": {Verb: verbPost},
	"put": {Verb: verbPut}, "putjson": {Verb: verbPut},
	"patch": {Verb: verbPatch}, "patchjson": {Verb: verbPatch},
	"delete": {Verb: verbDelete}, "deletejson": {Verb: verbDelete},
	"options": {Verb: verbOptions}, "optionsjson": {Verb: verbOptions},
	"head":  {Verb: verbHead},
	"query": {Verb: verbQuery}, "queryjson": {Verb: verbQuery},
	"json": {VerbArgument: true}, "call": {VerbArgument: true},
}

func Sends(member string) (Sending, bool) {
	s, ok := fold.Lookup(requestMembers, member)
	return s, ok
}

func RequestMembers() []string { return slices.Sorted(maps.Keys(requestMembers)) }

type Request struct {
	Verbs        []string
	Destinations []Aimed
}

type Selected struct {
	Route      Route
	Resolution target.Resolution
}

func (r Request) answeredBy(d Declared) bool {
	return len(r.Verbs) == 0 || slices.ContainsFunc(r.Verbs, func(verb string) bool {
		return slices.ContainsFunc(d.Route.Methods, func(method string) bool { return strings.EqualFold(method, verb) })
	})
}

type slotKey struct {
	domain *string
	uri    string
}

func compareSlotKeys(a, b slotKey) int {
	return cmp.Or(compareOptional(a.domain, b.domain), cmp.Compare(a.uri, b.uri))
}

type slot struct {
	key      slotKey
	first    int
	last     Precedence
	declared Declared
}

func chosen(candidates []Declared, pieces []Piece) ([]Declared, bool) {
	if len(candidates) == 1 {
		return candidates, true
	}
	if !Literal(pieces) {
		return candidates, false
	}
	var slots []*slot
	var group *Precedence
	for _, d := range candidates {
		if d.Precedence == nil {
			return candidates, false
		}
		if group == nil {
			group = d.Precedence
		}
		if group.File != d.Precedence.File || group.Context != d.Precedence.Context {
			return candidates, false
		}
		key := slotKey{domain: d.Route.Domain, uri: d.Route.URI}
		at := slices.IndexFunc(slots, func(s *slot) bool { return compareSlotKeys(s.key, key) == 0 })
		if at < 0 {
			slots = append(slots, &slot{key: key, first: d.Precedence.Position, last: *d.Precedence, declared: d})
			continue
		}
		s := slots[at]
		s.first = min(s.first, d.Precedence.Position)
		if d.Precedence.Position >= s.last.Position {
			s.last, s.declared = *d.Precedence, d
		}
	}
	if len(slots) == 0 {
		return candidates, false
	}
	best := slices.MinFunc(slots, func(a, b *slot) int { return cmp.Or(cmp.Compare(a.first, b.first), compareSlotKeys(a.key, b.key)) })
	return []Declared{best.declared}, true
}

type selection []Selected

func (s *selection) keep(route Route, r target.Resolution) {
	at := slices.IndexFunc(*s, func(kept Selected) bool { return kept.Route.Compare(route) == 0 })
	if at < 0 {
		*s = append(*s, Selected{Route: route, Resolution: r})
		return
	}
	(*s)[at].Resolution = min((*s)[at].Resolution, r)
}

func (t Table) Selected(r Request) []Selected {
	var found selection
	for _, aimed := range r.Destinations {
		d := aimed.Destination
		switch d.Kind {
		case ToName:
			for _, declared := range t.Named(d.Name) {
				if r.answeredBy(declared) {
					found.keep(declared.Route, aimed.Resolution)
				}
			}
		case ToAction:
			for _, declared := range t.declared {
				if r.answeredBy(declared) && declared.Action != nil &&
					strings.EqualFold(declared.Action.Class, d.Action.Class) && strings.EqualFold(declared.Action.Method, d.Action.Method) {
					found.keep(declared.Route, aimed.Resolution)
				}
			}
		case ToPath:
			var candidates []Declared
			for _, declared := range t.declared {
				if declared.Route.URI != unknownValue && r.answeredBy(declared) && admits(declared.Route.URI, d.Pieces) {
					candidates = append(candidates, declared)
				}
			}
			picked, decided := chosen(candidates, d.Pieces)
			for _, declared := range picked {
				resolution := target.ByName
				if decided && declared.Route.Domain == nil {
					resolution = aimed.Resolution
				}
				found.keep(declared.Route, resolution)
			}
		case ToUnknown:
			for _, declared := range t.declared {
				if r.answeredBy(declared) {
					found.keep(declared.Route, target.ByName)
				}
			}
		}
	}
	return found
}
