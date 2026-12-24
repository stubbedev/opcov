package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/types"
)

const noLinks = 0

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

func (t *linkTable) at(id uint32) *link { return &t.entries[id-1] }

func (t *linkTable) prepend(id uint32, l link) uint32 {
	l.next = id
	t.entries = append(t.entries, l)
	return uint32(len(t.entries))
}

func (t *linkTable) contains(id uint32, l *link) bool {
	for ; id != noLinks; id = t.at(id).next {
		if t.at(id).matches(l) {
			return true
		}
	}
	return false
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
	s.vars[i].links, s.linked = s.links.prepend(s.vars[i].links, l), true
}

func (s *scope) sourceOf(l *link) int {
	name := l.source()
	if at := int(l.position); at < len(s.vars) && s.vars[at].name == name {
		return at
	}
	i := s.find(name)
	if i >= 0 {
		l.position = int32(i)
	}
	return i
}

func (s *scope) dropLinks(dropped func(source string) bool) {
	if !s.linked {
		return
	}
	for i := range s.vars {
		if v := &s.vars[i]; v.links != noLinks {
			v.links = s.links.without(v.links, dropped)
		}
	}
}

func (s *scope) copyLinks(from *scope) {
	if !from.linked {
		return
	}
	in := scopeCursor{scope: from}
	for i := range s.vars {
		v := &s.vars[i]
		if outer, ok := in.get(v.name); ok && !v.path && outer.links != noLinks {
			v.links, s.linked = s.links.without(outer.links, func(source string) bool {
				at := s.find(source)
				return at < 0 || s.vars[at].path
			}), true
		}
	}
}

func (a *Analyzer) followLinks(s *scope, i int) {
	a.reached = append(a.reached, i)
	if len(a.reached) > 1 {
		return
	}
	a.marked = append(a.marked[:0], make([]bool, len(s.vars))...)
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
	if len(s.facts) == 0 {
		return
	}
	places := a.places
	clear(places)
	for _, i := range reached {
		places[s.vars[i].name] = i
	}
	in := scopeCursor{scope: s}
	for _, f := range s.facts {
		i, ok := places[f.subject]
		if !ok {
			continue
		}
		switch held := s.vars[i].typ; {
		case !f.guard.IsNil():
			if a.check.Contains(f.guard, held) {
				a.enforce(s, in.find(f.variable), f)
			}
		case !s.vars[i].path && types.Truthiness(held) == ordered(f.truthy, !f.truthy):
			a.assume(s, in.find(f.variable), f)
		}
	}
}

func (a *Analyzer) followSources(s *scope, from int) {
	for at := s.vars[from].links; at != noLinks; at = s.links.at(at).next {
		l, held := s.links.at(at), s.vars[from].typ
		if l.reverse || held.IsNil() || !a.check.Contains(l.guard, held) {
			continue
		}
		i, f := s.sourceOf(l), l.fact
		if l.mirrors {
			if i >= 0 && !s.vars[i].maybe && !s.vars[i].typ.IsNil() && types.Equal(s.vars[i].typ, held) {
				continue
			}
			f.typ = a.reflected(mirroring{source: f.typ, held: held, tracked: i >= 0})
		}
		if i >= 0 && !s.vars[i].maybe && f.narrows {
			a.propagate(s, i, propagation{held: s.vars[i].valued, source: held, guard: l.guard, typ: f.typ})
		} else {
			a.enforce(s, i, f)
		}
	}
}

func (a *Analyzer) followMirrors(s *scope, backwards bool) {
	marked := 0
	for k := range s.vars {
		if backwards {
			k = len(s.vars) - 1 - k
		}
		for at := s.vars[k].links; at != noLinks; at = s.links.at(at).next {
			l := s.links.at(at)
			if !l.reverse && !l.copies {
				continue
			}
			for ; marked < len(a.reached); marked++ {
				a.mark(a.reached[marked])
			}
			i := a.reachedSource(s, l)
			if i < 0 || s.vars[i].typ.IsNil() || types.Equal(s.vars[k].typ, l.typ) && !l.copies {
				continue
			}
			if l.copies {
				held := s.vars[i].typ
				a.propagate(s, k, propagation{held: s.vars[k].valued, source: held, guard: held, typ: held})
				continue
			}
			a.propagate(s, k, propagation{held: s.vars[k].valued, source: s.vars[i].typ, guard: l.guard, typ: l.typ})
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
}

const recentPropagations = 4

type propagations struct {
	steps   [recentPropagations]propagation
	results [recentPropagations]valued
	next    int
}

func (a *Analyzer) propagate(s *scope, i int, p propagation) {
	if narrowed := a.propagated(p); narrowed != p.held {
		s.vars[i].valued = narrowed
		s.vars[i].implied()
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
	t := a.check.Intersect(a.arena, p.held.typ, p.typ)
	if a.check.Contains(t, p.held.typ) {
		return p.held
	}
	return p.held.learned(t)
}

func (a *Analyzer) reachedSource(s *scope, l *link) int {
	if at := int(l.position); at < len(s.vars) && s.vars[at].name == l.source() {
		if at < len(a.marked) && a.marked[at] {
			return at
		}
		return -1
	}
	i := slices.IndexFunc(a.reached, func(at int) bool { return s.vars[at].name == l.source() })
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

func (a *Analyzer) joinLinks(dst, src *scope) {
	a.doubles = a.doubles[:0]
	if !dst.linked && !src.linked {
		return
	}
	dst.linked = true
	a.marked = append(a.marked[:0], make([]bool, len(dst.vars))...)
	in := scopeCursor{scope: src}
	for i := range dst.vars {
		v := &dst.vars[i]
		if v.path {
			continue
		}
		other, ok := in.get(v.name)
		if !ok || v.maybe || other.maybe {
			v.links = noLinks
			continue
		}
		own := *v
		v.links = a.joinedLinks(v.links, other.links, dst, src)
		if v.links != noLinks && differ(v.valued, other.valued) && a.correlateSources(i, own, other, dst, src) {
			a.double(i, v.valued, other.valued)
		}
	}
	a.doubleImplied(dst, src)
}

func (a *Analyzer) double(i int, own, other valued) {
	a.doubles = append(a.doubles, doubledVariable{at: i, joined: a.joinedPair(own, other), other: other})
}

func (a *Analyzer) doubleImplied(dst, src *scope) {
	places, hidden, implied := a.places, a.doubles, 0
	clear(places)
	a.elsewhere = slices.Grow(a.elsewhere[:0], len(dst.vars))[:len(dst.vars)]
	in := scopeCursor{scope: src}
	for i := range dst.vars {
		v := &dst.vars[i]
		j := in.find(v.name)
		if j < 0 || v.maybe || src.vars[j].maybe || !differ(v.valued, src.vars[j].valued) {
			continue
		}
		places[v.name], a.elsewhere[i] = i, j
		if len(hidden) > 0 && hidden[0].at == i {
			hidden = hidden[1:]
		} else if v.by.joined(src.vars[j].by) == narrowedByOther {
			implied++
		}
	}
	if implied == 0 {
		return
	}
	linked, next := len(a.doubles), 0
	theirs := a.listed.over(src.facts)
	for _, f := range dst.facts {
		i, ok := places[f.variable]
		if _, differs := places[f.subject]; !ok || !differs || f.guard.IsNil() || !f.narrows {
			continue
		}
		v, other := &dst.vars[i], &src.vars[a.elsewhere[i]]
		if v.by.joined(other.by) != narrowedByOther || slices.ContainsFunc(a.doubles[:linked], func(d doubledVariable) bool { return d.at == i }) {
			continue
		}
		if at := theirs.matching(f, next); at != noFact {
			next = at + 1
			a.double(i, v.valued, other.valued)
			delete(places, f.variable)
		}
	}
	slices.SortFunc(a.doubles, func(x, y doubledVariable) int { return x.at - y.at })
}

func differ(x, y valued) bool {
	return !x.typ.IsNil() && !y.typ.IsNil() && !types.Equal(x.typ, y.typ)
}

func (a *Analyzer) joinedPair(x, y valued) valued {
	pair := [2]valued{x, y}
	joined, ok := a.joinedPairs[pair]
	if !ok {
		joined = x.with(y, a.join)
		a.joinedPairs[pair] = joined
	}
	return joined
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
	joined := end
	for _, l := range slices.Backward(a.linkBuf[:mark+len(added)]) {
		joined = own.links.prepend(joined, l)
	}
	return joined
}

func (a *Analyzer) surviveJoin(x, y, end uint32, held, other *scope) {
	for ; x != end; x = other.links.at(x).next {
		l := *other.links.at(x)
		if other.links.contains(y, &l) || a.survives(&l, held, other) {
			a.linkBuf = append(a.linkBuf, l)
		}
	}
}

func (a *Analyzer) survives(l *link, held, other *scope) bool {
	if !l.mirrors {
		return a.outlivesJoin(l.fact, held, other)
	}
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
	pair := typePair{own, other}
	only, ok := a.apart[pair]
	if !ok {
		only = a.check.Subtract(a.arena, own, other, &a.cases)
		if only.Kind() == types.KindNever || a.check.Intersect(a.arena, only, other).Kind() != types.KindNever {
			only = types.Type{}
		}
		a.apart[pair] = only
	}
	return only
}

func (a *Analyzer) correlateSources(i int, v, other variable, dst, src *scope) bool {
	doubled, implied := false, v.by.joined(other.by) == narrowedByOther
	for at := dst.vars[i].links; at != noLinks; at = dst.links.at(at).next {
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
		x, y := dst.vars[own], src.vars[theirs]
		if x.maybe || y.maybe || !differ(x.valued, y.valued) {
			continue
		}
		there, here := a.apartFrom(x.typ, y.typ), a.apartFrom(y.typ, x.typ)
		dst.learnReverse(i, x.name, there, v.typ)
		dst.learnReverse(i, x.name, here, other.typ)
		if !l.mirrors && !x.path {
			dst.learnForward(i, x.name, a.apartFrom(v.typ, other.typ), x.typ)
			dst.learnForward(i, x.name, a.apartFrom(other.typ, v.typ), y.typ)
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

func (s *scope) learnReverse(i int, source string, guard, typ types.Type) {
	s.learnApart(i, link{subject: source, variable: s.vars[i].name, typ: typ, guard: guard, narrows: true, reverse: true})
}

func (s *scope) learnForward(i int, source string, guard, typ types.Type) {
	s.learnApart(i, link{subject: s.vars[i].name, variable: source, typ: typ, guard: guard, narrows: true})
}

func (s *scope) learnApart(i int, l link) {
	if !l.guard.IsNil() && !s.links.contains(s.vars[i].links, &l) {
		s.linkAt(i, l)
	}
}

func (a *Analyzer) swapDoubles(s *scope) {
	for i := range a.doubles {
		d, v := &a.doubles[i], &s.vars[a.doubles[i].at]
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
	return slices.ContainsFunc(s.vars, func(v variable) bool {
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
		for at := s.vars[i].links; at != noLinks; at = s.links.at(at).next {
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
