package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	noLinks = 0
	// memberLinks is set in the number of links of which a source reads a member.
	memberLinks    = 1
	linkNumberBits = 1
)

type link struct {
	fact
	mirrors  bool
	reverse  bool
	copies   bool
	position int32
	next     uint32
}

func (l *link) source() string {
	if l.reverse {
		return l.subject
	}
	return l.variable
}

func (l *link) matches(o *link) bool {
	return l.mirrors == o.mirrors && l.reverse == o.reverse && l.copies == o.copies && l.fact.matches(o.fact)
}

type linkTable struct{ entries []link }

func (t *linkTable) at(id uint32) *link { return &t.entries[id>>linkNumberBits-1] }

func (t *linkTable) prepend(id uint32, l link) uint32 {
	l.next = id
	t.entries = append(t.entries, l)
	number := uint32(len(t.entries))<<linkNumberBits | id&memberLinks
	if readsMember(l.source()) {
		number |= memberLinks
	}
	return number
}

func (t *linkTable) contains(id uint32, l *link) bool {
	for ; id != noLinks; id = t.at(id).next {
		if t.at(id).matches(l) {
			return true
		}
	}
	return false
}

// common gives the links of x that y has too.
func (t *linkTable) common(x, y uint32) uint32 {
	if t.within(x, y, noLinks) {
		return x
	}
	kept := uint32(noLinks)
	for ; x != noLinks; x = t.at(x).next {
		if t.contains(y, t.at(x)) {
			kept = t.prepend(kept, *t.at(x))
		}
	}
	return kept
}

func (t *linkTable) shared(x, y uint32) uint32 {
	for x != y {
		if x > y {
			x = t.at(x).next
		} else {
			y = t.at(y).next
		}
	}
	return x
}

func (t *linkTable) equal(x, y uint32) bool {
	end := t.shared(x, y)
	return t.within(x, y, end) && t.within(y, x, end)
}

func (t *linkTable) within(x, y, end uint32) bool {
	for ; x != end; x = t.at(x).next {
		if !t.contains(y, t.at(x)) {
			return false
		}
	}
	return true
}

func (t *linkTable) lists(x, end uint32, links []link) bool {
	for i := range links {
		if x == end || !t.at(x).matches(&links[i]) {
			return false
		}
		x = t.at(x).next
	}
	return x == end
}

func (t *linkTable) without(id uint32, dropped func(source string) bool) uint32 {
	end := uint32(noLinks)
	for at := id; at != noLinks; at = t.at(at).next {
		if dropped(t.at(at).source()) {
			end = at
		}
	}
	if end == noLinks {
		return id
	}
	kept := t.at(end).next
	for at := id; at != end; at = t.at(at).next {
		if l := *t.at(at); !dropped(l.source()) {
			kept = t.prepend(kept, l)
		}
	}
	return kept
}

func (s *scope) related() bool { return s.linked || len(s.facts) > 0 }

func (s *scope) link(name string, l link) {
	if i := s.find(name); i >= 0 {
		s.linkAt(i, l)
	}
}

func (s *scope) linkAt(i int, l link) {
	s.vars.names.link(l.source(), i)
	s.vars.relink(i, s.links.prepend(s.vars.at(i).links, l))
	s.linked = true
}

func (s *scope) sourceOf(l *link) int {
	name := l.source()
	if at := int(l.position); s.vars.holds(at) && s.vars.at(at).name == name {
		return at
	}
	i := s.find(name)
	if i >= 0 {
		l.position = int32(i)
	}
	return i
}

func (s *scope) dropLinks(dropped func(source string) bool) {
	for i, v := range s.vars.of(linkedVariable) {
		s.dropLinksOf(i, v, dropped)
	}
}

// dropLinksReading drops the links to the sources a key reaches of which dropped tells so.
func (s *scope) dropLinksReading(key string, dropped func(source string) bool) {
	if s.vars.count(linkedVariable) == 0 {
		return
	}
	if s.vars.count(linkedVariable) > scannedPaths {
		if place, ok := s.vars.names.place(key); ok {
			s.vars.names.sources.each(s.vars.names.sources.of(place), func(source int) { s.dropLinksTo(source, dropped) })
			return
		}
	}
	s.dropLinks(dropped)
}

// dropLinksReadingMember drops the links to the sources that may read a property or hold what
// a method gave of which dropped tells so, or to any for no name.
func (s *scope) dropLinksReadingMember(property string, dropped func(source string) bool) {
	if s.vars.count(memberLinked) == 0 {
		return
	}
	s.vars.names.index()
	if property == token.TextNone || s.vars.count(memberLinked) <= s.vars.names.numReadingMember(property) {
		for i, v := range s.vars.of(memberLinked) {
			s.dropLinksOf(i, v, dropped)
		}
		return
	}
	s.vars.names.readingMember(property, func(source int) { s.dropLinksTo(source, dropped) })
}

func (s *scope) dropLinksOf(i int, v *variable, dropped func(source string) bool) {
	if !s.keeps(v.name) {
		s.vars.relink(i, s.links.without(v.links, dropped))
	}
}

func (s *scope) dropLinksTo(source int, dropped func(source string) bool) {
	if source == missing || !dropped(s.vars.names.names[source]) {
		return
	}
	names := s.vars.names
	linked := names.linked.of(source)
	if int(linked.size) > s.vars.count(linkedVariable) {
		s.dropLinks(dropped)
		return
	}
	names.linked.each(linked, func(i int) {
		if s.vars.holds(i) {
			s.dropLinksOf(i, s.vars.at(i), dropped)
		}
	})
}

func (s *scope) copyLinks(from *scope) {
	if !from.linked {
		return
	}
	for i, v := range s.vars.all() {
		if outer, ok := from.get(v.name); ok && !v.path && outer.links != noLinks {
			s.vars.relink(i, s.links.without(outer.links, func(source string) bool {
				at := s.find(source)
				return at < 0 || s.vars.at(at).path
			}))
			s.linked = true
		}
	}
}

func (a *Analyzer) followLinks(s *scope, i int) {
	a.reached = append(a.reached, i)
	if len(a.reached) > 1 {
		return
	}
	a.marked = zeroed(a.marked, len(s.vars.names.names))
	for followed, backwards := 0, false; followed < len(a.reached); backwards = !backwards {
		from := followed
		for ; followed < len(a.reached); followed++ {
			a.followSources(s, a.reached[followed])
		}
		a.followFacts(s, a.reached[from:])
		a.followMirrors(s, backwards)
	}
	a.reached = a.reached[:0]
}

func (a *Analyzer) followFacts(s *scope, reached []int) {
	if len(s.facts) == 0 || !slices.ContainsFunc(reached, s.vars.names.tells) {
		return
	}
	places := a.places
	clear(places)
	for _, i := range reached {
		places[s.vars.at(i).name] = i
	}
	subject, i, held := token.TextNone, 0, false
	for k := range s.facts {
		f := &s.facts[k]
		if f.subject != subject {
			subject = f.subject
			i, held = places[subject]
		}
		if !held {
			continue
		}
		switch t := s.vars.at(i).typ; {
		case !f.guard.IsNil():
			if a.check.Contains(f.guard, t) {
				a.enforce(s, s.find(f.variable), *f)
			}
		case !s.vars.at(i).path && types.Truthiness(t) == ordered(f.truthy, !f.truthy):
			a.enforce(s, s.find(f.variable), *f)
		}
	}
}

func (a *Analyzer) followSources(s *scope, from int) {
	for at := s.vars.at(from).links; at != noLinks; at = s.links.at(at).next {
		l, held := s.links.at(at), s.vars.at(from).typ
		if l.reverse || held.IsNil() {
			continue
		}
		i, f := s.sourceOf(l), l.fact
		if l.mirrors && i >= 0 && !s.vars.at(i).maybe && types.Equal(s.vars.at(i).typ, held) || !a.check.Contains(l.guard, held) {
			continue
		}
		if l.mirrors {
			f.typ = a.reflected(mirroring{source: f.typ, held: held, tracked: i >= 0})
		}
		if i >= 0 && !s.vars.at(i).maybe && f.narrows {
			a.propagate(s, i, propagation{held: s.vars.at(i).valued, source: held, guard: l.guard, typ: f.typ, overflows: f.overflows})
		} else {
			a.enforce(s, i, f)
		}
	}
}

func (a *Analyzer) followMirrors(s *scope, backwards bool) {
	marked := 0
	for k := range s.vars.towards(backwards) {
		for at := s.vars.at(k).links; at != noLinks; at = s.links.at(at).next {
			l := s.links.at(at)
			if !l.reverse && !l.copies {
				continue
			}
			for ; marked < len(a.reached); marked++ {
				a.mark(a.reached[marked])
			}
			i := a.reachedSource(s, l)
			if i < 0 || s.vars.at(i).typ.IsNil() || types.Equal(s.vars.at(k).typ, l.typ) && !l.copies {
				continue
			}
			if l.copies {
				held := s.vars.at(i).typ
				a.propagate(s, k, propagation{held: s.vars.at(k).valued, source: held, guard: held, typ: held, overflows: s.vars.at(i).overflows})
				continue
			}
			a.propagate(s, k, propagation{held: s.vars.at(k).valued, source: s.vars.at(i).typ, guard: l.guard, typ: l.typ, overflows: l.overflows})
		}
	}
}

func (v *variable) implied() {
	if !v.path {
		v.by = narrowedByOther
	}
}

type propagation struct {
	held               valued
	source, guard, typ types.Type
	overflows          overflow
}

const recentPropagations = 4

type propagations struct {
	steps   [recentPropagations]propagation
	results [recentPropagations]valued
	next    int
}

func (a *Analyzer) propagate(s *scope, i int, p propagation) {
	if narrowed := a.propagated(p); narrowed != p.held {
		s.learn(i, narrowed)
		s.vars.edit(i).implied()
		a.settled(s, i, narrowed.typ)
	}
}

func (a *Analyzer) propagated(p propagation) valued {
	r := &a.propagations
	for i := range r.steps {
		if r.steps[i] == p {
			return r.results[i]
		}
	}
	at := r.next % recentPropagations
	r.steps[at], r.results[at], r.next = p, a.propagation(p), r.next+1
	return r.results[at]
}

func (a *Analyzer) propagation(p propagation) valued {
	if p.held.typ.IsNil() || !a.check.Contains(p.guard, p.source) {
		return p.held
	}
	narrowed := a.intersected(p.held, documented(p.typ).overflowing(p.overflows))
	if narrowed.overflows == p.held.overflows && a.check.Contains(narrowed.typ, p.held.typ) {
		return p.held
	}
	return narrowed
}

func (a *Analyzer) reachedSource(s *scope, l *link) int {
	if at := int(l.position); s.vars.holds(at) && s.vars.at(at).name == l.source() {
		if at < len(a.marked) && a.marked[at] {
			return at
		}
		return -1
	}
	i := slices.IndexFunc(a.reached, func(at int) bool { return s.vars.at(at).name == l.source() })
	if i < 0 {
		return -1
	}
	l.position = int32(a.reached[i])
	return a.reached[i]
}

func (a *Analyzer) mark(at int) {
	for len(a.marked) <= at {
		a.marked = append(a.marked, false)
	}
	a.marked[at] = true
}

type typePair struct{ x, y types.Type }

type doubledVariable struct {
	at     int
	joined valued
	other  valued
}

func (a *Analyzer) joinLinks(j joining) {
	dst, src := j.dst.own, j.src.own
	a.doubles = a.doubles[:0]
	if !dst.linked && !src.linked {
		return
	}
	dst.linked = true
	a.marked = zeroed(a.marked, len(dst.vars.names.names))
	for i, v := range j.dst.unjoined() {
		if v.path {
			continue
		}
		other, ok := j.dst.counterpart(i)
		if !ok || v.maybe || other.maybe {
			dst.vars.relink(i, noLinks)
			continue
		}
		own, theirs := *v, *other
		links := a.joinedLinks(own.links, theirs.links, dst, src)
		dst.vars.relink(i, links)
		if !j.narrows && links != noLinks && differ(own.valued, theirs.valued) && a.correlateSources(i, own, theirs, dst, src) {
			a.double(i, own.valued, theirs.valued)
		}
	}
}

func (a *Analyzer) double(i int, own, other valued) {
	a.doubles = append(a.doubles, doubledVariable{at: i, joined: a.joinedPair(own, other), other: other})
}

func differ(x, y valued) bool {
	return !x.typ.IsNil() && !y.typ.IsNil() && !x.keyedAlikeBy(y) && !types.Equal(x.typ, y.typ)
}

func (a *Analyzer) joinedPair(x, y valued) valued {
	if x == y {
		return x
	}
	pair := [2]valued{x, y}
	joined, ok := a.joinedPairs[pair]
	if !ok {
		joined = a.together(x, y, a.join)
		a.joinedPairs[pair] = joined
	}
	return a.withMixedOrigin(joined, x.typ, y.typ)
}

type mixedOrigin uint8

const (
	originOfLater mixedOrigin = iota
	originOfEarlier
	originOfBoth
)

func (a *Analyzer) withMixedOrigin(joined valued, x, y types.Type) valued {
	origin := y
	switch {
	case a.mixedOrigin == originOfBoth || !plainMixed(x) || !plainMixed(y):
		return joined
	case a.mixedOrigin == originOfEarlier:
		origin = x
	}
	if joined.typ.Explicit() == origin.Explicit() {
		return joined
	}
	return normalized(a.arena.WithOrigin(joined.typ, origin), joined.native).overflowing(joined.overflows)
}

func (a *Analyzer) joinedLinks(x, y uint32, own, other *scope) uint32 {
	if x == y {
		return x
	}
	end := own.links.shared(x, y)
	a.linkBuf = a.linkBuf[:0]
	a.surviveJoin(x, y, end, own, other)
	mark := len(a.linkBuf)
	a.surviveJoin(y, x, end, other, own)
	added := slices.DeleteFunc(a.linkBuf[mark:], func(l link) bool {
		return slices.ContainsFunc(a.linkBuf[:mark], func(o link) bool { return o.matches(&l) })
	})
	if len(added) == 0 && own.links.lists(x, end, a.linkBuf[:mark]) {
		return x
	}
	joined := end
	for _, l := range slices.Backward(a.linkBuf[:mark+len(added)]) {
		joined = own.links.prepend(joined, l)
	}
	return joined
}

func (a *Analyzer) surviveJoin(x, y, end uint32, held, other *scope) {
	asked := factGivers{held: held, other: other}
	for ; x != end; x = other.links.at(x).next {
		l := *other.links.at(x)
		if other.links.contains(y, &l) || a.survives(&l, &asked) {
			a.linkBuf = append(a.linkBuf, l)
		}
	}
}

func (a *Analyzer) survives(l *link, g *factGivers) bool {
	if !l.mirrors {
		return a.outlivesJoin(l.fact, g)
	}
	other := g.other
	l.copies = false
	subject, ok := other.get(l.subject)
	if !ok || subject.maybe || subject.typ.IsNil() {
		return false
	}
	if source, ok := other.get(l.variable); ok && !source.maybe && !source.typ.IsNil() {
		present := a.without(l.guard, types.KindNull)
		if known := a.mirrored(l.typ, present); present.Kind() != types.KindNever && a.check.Contains(known, source.typ) {
			l.typ, l.guard, l.mirrors = known, present, false
			return true
		}
	}
	l.guard = a.apartFrom(l.guard, subject.typ)
	return !l.guard.IsNil()
}

func (a *Analyzer) apartFrom(own, other types.Type) types.Type {
	if only := a.onlyIn(own, other); only.Kind() != types.KindNever {
		return only
	}
	return types.Type{}
}

func (a *Analyzer) onlyIn(own, other types.Type) types.Type {
	pair := typePair{own, other}
	only, ok := a.apart[pair]
	if !ok {
		only = a.check.Subtract(a.arena, own, other, &a.cases)
		if only.Kind() != types.KindNever && !a.check.Disjoint(only, other) {
			only = types.Type{}
		}
		a.apart[pair] = only
	}
	return only
}

func (a *Analyzer) correlateSources(i int, v, other variable, dst, src *scope) bool {
	doubled, implied := false, v.by.joined(other.by) == narrowedByOther
	for at := dst.vars.at(i).links; at != noLinks; at = dst.links.at(at).next {
		l := *dst.links.at(at)
		if l.reverse {
			continue
		}
		own := dst.sourceOf(&l)
		if own < 0 {
			continue
		}
		dst.links.at(at).position = l.position
		theirs := src.sourceOf(&l)
		if theirs < 0 {
			continue
		}
		x, y := dst.vars.at(own), src.vars.at(theirs)
		if x.maybe || y.maybe || !differ(x.valued, y.valued) {
			continue
		}
		there, here := a.apartFrom(x.typ, y.typ), a.apartFrom(y.typ, x.typ)
		dst.learnReverse(i, x.name, there, v.valued)
		dst.learnReverse(i, x.name, here, other.valued)
		if !l.mirrors && !x.path {
			dst.learnForward(i, x.name, a.apartFrom(v.typ, other.typ), x.valued)
			dst.learnForward(i, x.name, a.apartFrom(other.typ, v.typ), y.valued)
		}
		repeats := !there.IsNil() && !here.IsNil() && types.Equal(v.typ, x.typ) && types.Equal(other.typ, y.typ)
		switch {
		case !implied && !repeats || !dst.links.contains(v.links, &l) || !dst.links.contains(other.links, &l):
		case x.path && !a.marked[own]:
			a.marked[own] = true
		default:
			doubled = true
		}
	}
	return doubled
}

func (s *scope) learnReverse(i int, source string, guard types.Type, held valued) {
	s.learnApart(i, link{subject: source, variable: s.vars.at(i).name, typ: held.typ, overflows: held.overflows, guard: guard, narrows: true, reverse: true})
}

func (s *scope) learnForward(i int, source string, guard types.Type, held valued) {
	s.learnApart(i, link{subject: s.vars.at(i).name, variable: source, typ: held.typ, overflows: held.overflows, guard: guard, narrows: true})
}

func (s *scope) learnApart(i int, l link) {
	if !l.guard.IsNil() && !s.links.contains(s.vars.at(i).links, &l) {
		s.linkAt(i, l)
	}
}

func (a *Analyzer) swapDoubles(s *scope) {
	for i := range a.doubles {
		d, v := &a.doubles[i], s.vars.edit(a.doubles[i].at)
		d.other, v.valued = v.valued, d.other
	}
}

func (a *Analyzer) withoutLinked(s *scope, facts []fact, from int) []fact {
	if !s.linked {
		return facts
	}
	kept := slices.DeleteFunc(facts[from:], func(f fact) bool {
		return s.holdsLink(f.variable, f) || s.holdsLink(f.subject, f) ||
			a.sharesLastingOrigin(s, f)
	})
	return facts[:from+len(kept)]
}

// sharesLastingOrigin tells whether both sides of a fact copy one value that
// relates them as long as they live, which what a foreach binds does not.
func (a *Analyzer) sharesLastingOrigin(s *scope, f fact) bool {
	origin := a.mirroredOrigin(s, f.subject, f.guard)
	return origin == a.mirroredOrigin(s, f.variable, f.guard) && !s.boundByLoop(origin)
}

func (s *scope) boundByLoop(origin string) bool {
	return s.vars.any(anyVariable, func(v *variable) bool {
		return v.bound == boundByForeach && (v.name == origin || pathUnder(origin, v.name))
	})
}

func (s *scope) holdsLink(owner string, f fact) bool {
	v, _ := s.get(owner)
	for at := v.links; at != noLinks; at = s.links.at(at).next {
		if s.links.at(at).fact.matches(f) {
			return true
		}
	}
	return false
}

func (a *Analyzer) mirroredOrigin(s *scope, name string, guard types.Type) string {
	var covering types.Type
	for i := s.find(name); i >= 0; {
		next := -1
		for at := s.vars.at(i).links; at != noLinks; at = s.links.at(at).next {
			l := s.links.at(at)
			if l.mirrors && (guard.IsNil() || l.guard == covering || a.check.Contains(l.guard, guard)) {
				covering, name, next = l.guard, l.variable, s.sourceOf(l)
				break
			}
		}
		i = next
	}
	return name
}
