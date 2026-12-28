package analyzer

import (
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/internal/nearest"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	extractedKey      = "\\extract\\"
	bufferKey         = "\\ob_get_level\\"
	pathSeparator     = token.TextObjectOperator
	dimOpen           = string(rune(token.CharLeftBracket))
	appendedOffset    = dimOpen + string(rune(token.CharRightBracket))
	dimClose          = string(rune(token.CharRightBracket))
	quotes            = string(rune(token.CharSingleQuote)) + string(rune(token.CharDoubleQuote))
	searchedSiblings  = 32
	searchedVariables = 32
	relatedVariables  = 32
	interpolating     = string(rune(token.CharBackslash)) + token.TextVariablePrefix
)

type binding uint8

const (
	boundByWrite binding = iota
	boundByParameter
	boundByForeach
	boundByTest
	boundByPresence
	boundByKeyTest
)

func (b binding) tested() bool { return b == boundByTest || b == boundByPresence }

type narrowing uint8

const (
	unnarrowed narrowing = iota
	narrowedDirectly
	narrowedByOther
)

func (n narrowing) joined(other narrowing) narrowing {
	if n == narrowedDirectly || other == narrowedDirectly {
		return unnarrowed
	}
	return max(n, other)
}

type variable struct {
	name string
	valued
	origin ast.Expr
	alias  uint32
	links  uint32
	mixed  uint32
	passed bool
	partly bool
	maybe  bool
	path   bool
	bound  binding
	by     narrowing
}

type fact struct {
	subject   string
	variable  string
	typ       types.Type
	guard     types.Type
	overflows overflow
	truthy    bool
	narrows   bool
	path      bool
}

type guard struct {
	subject    string
	typ        types.Type
	tellsPaths bool
}

// teller is a variable that is true in one of two joined scopes and false in
// the other.
type teller struct {
	subject string
	truthy  bool
	scalar  bool
}

const documentedDead = 1

type scope struct {
	vars       []variable
	facts      []fact
	setters    []setterPath
	effects    []evaluation
	references []slotReference
	links      *linkTable
	aliases    *aliasStacks
	arena      *types.Arena
	linked     bool
	exited     bool
	dead       uint8
	nativeDead uint8
}

func (s *scope) find(name string) int { return s.findNear(name, 0) }

func (s *scope) findNear(name string, near int) int {
	return nearest.Index(len(s.vars), near, func(at int) bool { return s.vars[at].name == name })
}

func (s *scope) holdsPath(key []byte) bool {
	return slices.ContainsFunc(s.vars, func(v variable) bool { return v.path && v.name == string(key) })
}

type scopeCursor struct {
	scope  *scope
	next   int
	places map[string]int
}

// cursorOver gives a cursor that finds a variable the scope does not hold as
// cheaply as one it holds.
func (a *Analyzer) cursorOver(s *scope) scopeCursor {
	c := scopeCursor{scope: s}
	if len(s.vars) > searchedVariables {
		c.places = a.variablePlaces
		clear(c.places)
		for i := range s.vars {
			c.places[s.vars[i].name] = i
		}
	}
	return c
}

func (c *scopeCursor) find(name string) int {
	if last := c.next - 1; last >= 0 && last < len(c.scope.vars) && c.scope.vars[last].name == name {
		return last
	}
	i := missing
	switch {
	case c.next < len(c.scope.vars) && c.scope.vars[c.next].name == name:
		i = c.next
	case c.places == nil:
		i = c.scope.findNear(name, c.next)
	default:
		if at, ok := c.places[name]; ok {
			i = at
		}
	}
	if i >= 0 {
		c.next = i + 1
	}
	return i
}

func (c *scopeCursor) get(name string) (variable, bool) {
	i := c.find(name)
	if i < 0 {
		return variable{}, false
	}
	return c.scope.vars[i], true
}

func (s *scope) has(key []byte) bool { return s.findKey(key) >= 0 }

func (s *scope) findKey(key []byte) int {
	return slices.IndexFunc(s.vars, func(v variable) bool { return v.name == string(key) })
}

func (s *scope) surelyHolds(name string) bool {
	held, ok := s.get(name)
	return ok && !held.maybe
}

func (s *scope) get(name string) (variable, bool) {
	i := s.find(name)
	if i < 0 {
		return variable{}, false
	}
	return s.vars[i], true
}

func (s *scope) set(name string, t valued) {
	s.doubtItems(name)
	s.extend(name, t)
}

// extend sets a variable to its array with items added to it: what refers to
// an item the array held still does.
func (s *scope) extend(name string, t valued) {
	s.replacing(name, func() { s.setVariable(name, t) })
}

func (s *scope) setVariable(name string, t valued) {
	s.forget(name)
	s.forgetIndexed(name)
	s.unlink(name)
	i := s.find(name)
	if i < 0 {
		s.vars = append(s.vars, variable{name: name, valued: t})
		return
	}
	alias := s.vars[i].alias
	s.vars[i] = variable{name: name, valued: t, alias: alias}
	if alias == 0 {
		return
	}
	var nameBuf [aliasBuffer]string
	aliases := nameBuf[:0]
	for j := range s.vars {
		if v := &s.vars[j]; j != i && v.alias == alias {
			v.valued, v.maybe, v.bound, v.links = t, false, boundByWrite, noLinks
			aliases = append(aliases, v.name)
		}
	}
	for _, name := range aliases {
		s.forget(name)
		s.forgetIndexed(name)
		s.dropLinks(func(source string) bool { return source == name })
	}
}

func (s *scope) names() []string {
	names := make([]string, 0, len(s.vars))
	for _, v := range s.vars {
		if !v.path && v.name != token.TextThis {
			names = append(names, v.name)
		}
	}
	return names
}

func (s *scope) bind(name string, by binding) {
	if i := s.find(name); i >= 0 {
		s.vars[i].bound = by
	}
}

func (s *scope) holdsBinding(name string, by binding) bool {
	v, ok := s.get(name)
	return ok && v.bound == by
}

func (s *scope) possibly(name string) { s.vars[s.find(name)].maybe = true }

func (s *scope) dropNative(name string) {
	if i := s.find(name); i >= 0 {
		s.vars[i].native = types.Type{}
	}
}

func (s *scope) hold(name string, origin ast.Expr) {
	if i := s.find(name); i >= 0 {
		s.vars[i].origin = origin
	}
}

func (s *scope) forgetIndexed(name string) {
	s.vars = slices.DeleteFunc(s.vars, func(v variable) bool { return v.path && indexedBy(v.name, name) })
	s.forgetSetters(func(key string) bool { return indexedBy(key, name) })
	s.dropLinks(func(source string) bool { return indexedBy(source, name) })
	if len(s.facts) > 0 {
		s.facts = slices.DeleteFunc(s.facts, func(f fact) bool { return f.path && indexedBy(f.variable, name) || indexedBy(f.subject, name) })
	}
}

func indexedBy(key, name string) bool {
	return indexedWhere(key, name, func(rest string) bool { return rest == token.TextNone || !lexer.IsLabelChar(rest[0]) })
}

func indexedWhere(key, name string, matches func(rest string) bool) bool {
	for rest := key; ; {
		_, after, found := strings.Cut(rest, token.TextVariablePrefix)
		if !found {
			return false
		}
		if operand, ok := strings.CutPrefix(after, name); ok && matches(operand) {
			return true
		}
		rest = after
	}
}

func (s *scope) setPath(key string, t valued) {
	s.writeObjectPath(key, t, s.replacePath)
}

func (s *scope) replacePath(key string, t valued) {
	s.forget(key)
	s.forgetIndexed(key)
	s.unlink(key)
	s.put(variable{name: key, valued: t, path: true})
}

func (s *scope) narrowPath(key string, t valued) int {
	return s.put(variable{name: key, valued: t, path: true})
}

// narrowTested narrows a path a condition tested, which says that it can be
// read but not, as a write of it does, that something can be written beneath it.
func (s *scope) narrowTested(key string, t valued) int {
	by := boundByTest
	if held, ok := s.get(key); ok {
		by = held.bound
	}
	i := s.narrowPath(key, t)
	if by.tested() {
		s.vars[i].bound = by
	}
	return i
}

func (s *scope) narrowPresent(key string, t valued) int {
	i := s.narrowTested(key, t)
	if s.vars[i].bound == boundByTest {
		s.vars[i].bound = boundByPresence
	}
	return i
}

func (s *scope) rewritePath(key string, t valued) {
	s.forget(key)
	s.narrowPath(key, t)
}

func (s *scope) dropPath(key string) {
	s.replacing(key, func() { s.forgetPath(key) })
}

func (s *scope) forgetPath(key string) {
	s.forget(key)
	s.forgetIndexed(key)
	s.unlink(key)
	s.vars = slices.DeleteFunc(s.vars, func(v variable) bool { return v.path && v.name == key })
	s.forgetSetters(func(known string) bool { return known == key })
}

func (s *scope) put(v variable) int {
	s.forgetSetters(func(key string) bool { return key == v.name })
	if i := s.find(v.name); i >= 0 {
		s.vars[i] = v
		return i
	}
	s.vars = append(s.vars, v)
	return len(s.vars) - 1
}

func (s *scope) forget(name string) {
	s.forgetPaths(name, everyPath)
}

func (s *scope) copyFacts(from *scope) {
	for _, f := range from.facts {
		if !f.path && s.find(f.subject) >= 0 && s.find(f.variable) >= 0 {
			s.facts = append(s.facts, f)
		}
	}
}

func everyPath(string) bool { return true }

func (s *scope) forgetPaths(key string, forgotten func(rest string) bool) {
	reaches := func(rest string) bool { return within(rest) && forgotten(rest) }
	under := func(name string) bool {
		return pathUnder(name, key) && forgotten(name[len(key):]) || indexedWhere(name, key, reaches)
	}
	s.forgetWhere(under)
}

func (s *scope) forgetWhere(forgotten func(key string) bool) {
	s.vars = slices.DeleteFunc(s.vars, func(v variable) bool { return v.path && forgotten(v.name) })
	s.forgetSetters(forgotten)
	s.dropLinks(forgotten)
	if len(s.facts) > 0 {
		s.facts = slices.DeleteFunc(s.facts, func(f fact) bool { return f.path && forgotten(f.variable) || forgotten(f.subject) })
	}
}

// checksResource tells whether a path holds whether a resource is open, which any
// call may change by closing it.
func checksResource(key string) bool {
	called, _, call := strings.Cut(key, token.TextLeftParen)
	return call && strings.EqualFold(lexer.TrimLeadingSeparator(called), functionIsResource)
}

func (s *scope) forgetStatics() { s.forgetWhere(readsStatic) }

func (s *scope) forgetMethodResults(object string) {
	s.forgetWhere(func(key string) bool { return pathUnder(key, object) && methodResult(key[len(object):]) })
}

func readsStatic(key string) bool {
	for rest := key; ; {
		_, member, found := strings.Cut(rest, token.TextDoubleColon)
		if !found {
			return false
		}
		if _, tail := splitLabel(member); strings.HasPrefix(member, token.TextVariablePrefix) || strings.HasPrefix(tail, token.TextLeftParen) {
			return true
		}
		rest = member
	}
}

func pathUnder(name, key string) bool { return strings.HasPrefix(name, key) && within(name[len(key):]) }

func within(rest string) bool {
	return strings.HasPrefix(rest, pathSeparator) || strings.HasPrefix(rest, dimOpen)
}

func (s *scope) extracted() bool { return s.find(extractedKey) >= 0 }

func (s *scope) extract() { s.put(variable{name: extractedKey, path: true}) }

func (s *scope) buffering() (types.Type, bool) {
	v, ok := s.get(bufferKey)
	return v.typ, ok
}

func (s *scope) buffer(level types.Type) {
	s.put(variable{name: bufferKey, valued: certain(level), path: true})
}

func (s *scope) unlink(name string) {
	s.dropLinks(func(source string) bool { return source == name })
	if len(s.facts) == 0 {
		return
	}
	s.facts = slices.DeleteFunc(s.facts, func(f fact) bool { return f.subject == name || f.variable == name })
}

func (s *scope) forgetFactsOn(object string) {
	s.facts = slices.DeleteFunc(s.facts, func(f fact) bool {
		rest, ok := strings.CutPrefix(f.subject, object)
		return ok && strings.HasPrefix(rest, pathSeparator)
	})
}

func learn(facts []fact, subject string, truthy bool, then, otherwise *scope) []fact {
	if then.exited || otherwise.exited {
		return facts
	}
	in := scopeCursor{scope: otherwise}
	for _, v := range then.vars {
		if v.path || v.maybe {
			continue
		}
		if other, ok := in.get(v.name); !ok || other.maybe {
			facts = append(facts, fact{subject: subject, variable: v.name, typ: v.typ, overflows: v.overflows, truthy: truthy})
		}
	}
	return facts
}

const missing = -1

// counterpart is where the other of two joined scopes holds a variable, and
// whether the join leaves the variable the type it has.
type counterpart struct {
	at   int32
	kept bool
}

// side is one of two joined scopes seen beside the other. When many of their
// variables differ, only those the join changes are related with others.
type side struct {
	own, other   *scope
	counterparts []counterpart
	changedOnly  bool
}

func (x side) counterpart(i int) (variable, bool) {
	at := x.counterparts[i].at
	if at == missing {
		return variable{}, false
	}
	return x.other.vars[at], true
}

// joining holds both sides of a join. The source only narrows the destination
// when the join changes no variable of it, and nothing is learned then.
type joining struct {
	dst, src side
	narrows  bool
}

func (a *Analyzer) pairUp(dst, src *scope) joining {
	size := len(dst.vars) + len(src.vars)
	a.counterparts = slices.Grow(a.counterparts[:0], size)[:size]
	ours, theirs := a.counterparts[:len(dst.vars)], a.counterparts[len(dst.vars):]
	for i := range theirs {
		theirs[i] = counterpart{at: missing}
	}
	in, differing, narrows := a.cursorOver(src), 0, true
	for i, v := range dst.vars {
		at := in.find(v.name)
		ours[i] = counterpart{at: int32(at)}
		if at == missing {
			narrows = false
			continue
		}
		other := src.vars[at]
		theirs[at].at = int32(i)
		if v.maybe || other.maybe {
			narrows = narrows && v.maybe
			continue
		}
		if v.valued != other.valued {
			differing++
		}
		joined := a.joinedPair(v.valued, other.valued).typ
		ours[i].kept, theirs[at].kept = types.Equal(joined, v.typ), types.Equal(joined, other.typ)
		narrows = narrows && ours[i].kept
	}
	for i, v := range src.vars {
		narrows = narrows && (theirs[i].at != missing || !v.joinsAlone())
	}
	many := differing > relatedVariables
	return joining{side{dst, src, ours, many}, side{src, dst, theirs, many}, narrows}
}

// joinsAlone tells whether a variable only one of two joined scopes holds is
// in what they join to.
func (v variable) joinsAlone() bool {
	return (!v.path || survivesJoin(v.name)) && !superglobals[v.name]
}

// relateJoined learns what the variables of two joined scopes tell about each other.
func (a *Analyzer) relateJoined(j joining) {
	dst := j.dst.own
	joined := len(dst.facts)
	a.swapDoubles(dst)
	facts := a.listed.over(dst.facts)
	a.correlate(facts, j.dst)
	a.correlate(facts, j.src)
	dst.facts = a.withoutLinked(dst, facts.facts, joined)
}

func (a *Analyzer) correlate(facts *factList, x side) {
	if facts.full() {
		return
	}
	mark := len(a.guards)
	defer func() { a.guards = a.guards[:mark] }()
	a.tellers = a.tellers[:0]
	for i, subject := range x.own.vars {
		theirs, ok := x.counterpart(i)
		if !ok || subject.maybe || theirs.maybe {
			continue
		}
		if mine, other := types.Truthiness(subject.typ), types.Truthiness(theirs.typ); mine != types.MaybeTruthy && other != types.MaybeTruthy && mine != other {
			a.tellers = append(a.tellers, teller{subject: subject.name, truthy: mine == types.AlwaysTruthy, scalar: fixedScalar(subject.typ)})
		}
		if subject.typ.IsNil() || isUnknown(theirs.typ) && theirs.typ.Subtracted().IsNil() || types.Equal(subject.typ, theirs.typ) {
			continue
		}
		only := a.onlyIn(subject.typ, theirs.typ)
		switch {
		case only.IsNil():
			a.guardInstance(subject.name, subject.typ, theirs.typ)
		case only.Kind() != types.KindNever:
			a.guards = append(a.guards, guard{subject.name, only, !subject.path && (fixedScalar(theirs.typ) || types.IsEmptyShape(theirs.typ))})
		}
	}
	a.guardExclusions(x.own, x.other)
	a.guardedFacts(facts, a.guards[mark:], x)
	if len(a.tellers) == 0 {
		return
	}
	for i, v := range x.own.vars {
		if v.maybe || v.path && v.typ.IsNil() {
			continue
		}
		if theirs, ok := x.counterpart(i); ok && !theirs.maybe {
			continue
		}
		for _, t := range a.tellers {
			if facts.full() {
				return
			}
			if t.subject != v.name && (!v.path || t.scalar) {
				a.addFact(facts, fact{subject: t.subject, variable: v.name, typ: v.typ, overflows: v.overflows, truthy: t.truthy, path: v.path})
			}
		}
	}
}

func (a *Analyzer) guardedFacts(facts *factList, guards []guard, x side) {
	if len(guards) == 0 {
		return
	}
	for i, v := range x.own.vars {
		if v.maybe || x.changedOnly && x.counterparts[i].kept || v.path && v.typ.IsNil() {
			continue
		}
		theirs, shared := x.counterpart(i)
		if shared && (v.path || !theirs.maybe) && types.Equal(theirs.typ, v.typ) {
			continue
		}
		for _, g := range guards {
			if facts.full() {
				return
			}
			if g.subject != v.name && (!v.path || g.tellsPaths || isExclusionKey(v.name) || !shared && pathUnder(v.name, g.subject)) {
				a.addFact(facts, fact{subject: g.subject, variable: v.name, typ: v.typ, overflows: v.overflows, guard: g.typ, narrows: v.path || shared && !theirs.maybe, path: v.path})
			}
		}
	}
}

func (a *Analyzer) addFact(facts *factList, f fact) {
	oldest, held := 0, 0
	for i := facts.after(f, noFact); i != noFact; i = facts.after(f, i) {
		known := &facts.facts[i]
		if held++; held == 1 {
			oldest = i
		}
		switch {
		case !types.Equal(known.typ, f.typ):
			continue
		case f.guard.IsNil(), a.check.Contains(known.guard, f.guard):
			known.overflows |= f.overflows
			return
		case a.check.Contains(f.guard, known.guard):
			known.guard, known.overflows = f.guard, known.overflows|f.overflows
			return
		}
	}
	if held >= factsPerPairLimit {
		facts.remove(oldest)
	}
	if facts.full() {
		return
	}
	facts.append(f)
}

func (a *Analyzer) addFacts(s *scope, learned []fact) {
	if len(learned) == 0 {
		return
	}
	facts := a.listed.over(s.facts)
	for _, f := range learned {
		a.addFact(facts, f)
	}
	s.facts = facts.facts
}

func (a *Analyzer) joinFacts(own, other *scope) []fact {
	facts, held := own.facts, len(own.facts)
	next, ours := 0, a.listed.over(facts)
	for _, f := range other.facts {
		if i := ours.matching(f, next); i != noFact {
			next = i + 1
		} else if a.outlivesJoin(f, other, own) {
			facts = append(facts, f)
		}
	}
	joined := facts[:0]
	next, theirs := 0, a.listed.over(other.facts)
	for _, f := range facts[:held] {
		i := theirs.matching(f, next)
		if i != noFact {
			next = i + 1
		}
		switch {
		case i == noFact && !a.outlivesJoin(f, own, other):
			continue
		case i != noFact && other.facts[i].typ != f.typ:
			f.typ = a.arena.WithoutPrefix(f.typ)
		}
		if i != noFact {
			f.overflows |= other.facts[i].overflows
		}
		joined = append(joined, f)
	}
	if held == len(facts) {
		return joined
	}
	all := a.listed.over(joined)
	for _, f := range facts[held:] {
		a.addFact(all, f)
	}
	return all.facts
}

func (a *Analyzer) outlivesJoin(f fact, held, other *scope) bool {
	if isExclusionKey(f.subject) && a.isOfExcluded(other, f.subject) {
		return true
	}
	if a.givenBy(f, other) {
		return !a.givenBy(f, held)
	}
	subject, ok := other.get(f.subject)
	return ok && !subject.maybe && !subject.typ.IsNil() && (a.rulesOut(subject.typ, f) || a.ruledOut(other, f.subject, f.guard))
}

func (a *Analyzer) givenBy(f fact, s *scope) bool {
	held, ok := s.get(f.variable)
	if !ok || held.maybe || held.typ.IsNil() || f.typ.IsNil() {
		return false
	}
	return types.Equal(held.typ, f.typ) || a.check.Contains(f.typ, held.typ) && types.Equal(a.arena.Union(f.typ, held.typ), f.typ)
}

func (a *Analyzer) rulesOut(held types.Type, f fact) bool {
	if f.guard.IsNil() {
		return types.Truthiness(held) == ordered(!f.truthy, f.truthy)
	}
	return a.check.Intersect(a.arena, held, f.guard).Kind() == types.KindNever
}

func (f fact) matches(o fact) bool {
	return f == o || f.about(o) && types.Equal(f.typ, o.typ) && types.Equal(f.guard, o.guard)
}

func (f fact) about(o fact) bool {
	return f.truthy == o.truthy && f.narrows == o.narrows && f.path == o.path && f.subject == o.subject && f.variable == o.variable && f.guard.IsNil() == o.guard.IsNil()
}

func (a *Analyzer) when(s *scope, subject string, truthy bool) {
	for _, f := range s.facts {
		if f.subject != subject || !f.guard.IsNil() || f.truthy != truthy {
			continue
		}
		a.enforce(s, s.find(f.variable), f)
	}
}

func (a *Analyzer) guarded(s *scope, at int, t types.Type) {
	if s.linked {
		a.followLinks(s, at)
		return
	}
	subject := s.vars[at].name
	for _, f := range s.facts {
		if f.subject != subject || f.guard.IsNil() || !a.check.Contains(f.guard, t) {
			continue
		}
		a.enforce(s, s.find(f.variable), f)
	}
}

func (a *Analyzer) enforce(s *scope, i int, f fact) {
	switch {
	case i < 0 && f.path:
		s.narrowPath(f.variable, documented(f.typ).overflowing(f.overflows))
	case i < 0:
	case s.vars[i].maybe:
		a.learnedFrom(s, i, s.vars[i].learned(f.typ).overflowing(f.overflows))
	case f.narrows && !s.vars[i].typ.IsNil():
		a.learnedFrom(s, i, a.intersected(s.vars[i].valued, documented(f.typ).overflowing(f.overflows)))
	}
}

func (s *scope) unset(name string) {
	s.replacing(name, func() {
		s.replaceSlots(name)
		s.letGo(name)
		s.forgetVariable(name)
	})
}

func (s *scope) forgetVariable(name string) {
	s.forget(name)
	s.forgetIndexed(name)
	s.unlink(name)
	if i := s.find(name); i >= 0 {
		s.vars = slices.Delete(s.vars, i, i+1)
	}
}

func (a *Analyzer) fresh() *scope {
	n := len(a.spare)
	if n == 0 {
		return &scope{links: &a.links, aliases: &a.aliases, arena: a.arena}
	}
	s := a.spare[n-1]
	a.spare = a.spare[:n-1]
	s.vars, s.facts, s.setters, s.effects = s.vars[:0], s.facts[:0], s.setters[:0], s.effects[:0]
	s.references = s.references[:0]
	s.exited, s.dead, s.nativeDead, s.linked = false, 0, 0, false
	return s
}

func (a *Analyzer) clone(s *scope) *scope {
	c := a.fresh()
	c.vars, c.facts, c.setters = append(c.vars, s.vars...), append(c.facts, s.facts...), append(c.setters, s.setters...)
	c.effects, c.references = append(c.effects, s.effects...), append(c.references, s.references...)
	c.exited, c.dead, c.nativeDead, c.linked = s.exited, s.dead, s.nativeDead, s.linked
	return c
}

func (a *Analyzer) release(s *scope) { a.spare = append(a.spare, s) }

func (a *Analyzer) replace(s, with *scope) {
	s.vars, with.vars = with.vars, s.vars
	s.facts, with.facts = with.facts, s.facts
	s.setters, with.setters = with.setters, s.setters
	s.effects, with.effects = with.effects, s.effects
	s.references, with.references = with.references, s.references
	s.exited, s.dead, s.nativeDead, s.linked = with.exited, with.dead, with.nativeDead, with.linked
	a.release(with)
}

func (a *Analyzer) absorb(dst, src *scope) {
	for _, taken := range src.effects {
		if !slices.ContainsFunc(dst.effects, func(held evaluation) bool { return held.id == taken.id }) {
			dst.effects = append(dst.effects, taken)
		}
	}
	switch {
	case src.exited:
		return
	case !dst.exited && src.dead > dst.dead:
		dst.joinNatives(src, a.join)
		return
	case dst.exited, dst.dead > src.dead:
		if !dst.exited {
			src.joinNatives(dst, a.join)
		}
		dst.dead, dst.nativeDead, dst.linked = src.dead, src.nativeDead, src.linked
		dst.vars, dst.facts, dst.setters, dst.exited = append(dst.vars[:0], src.vars...), append(dst.facts[:0], src.facts...), append(dst.setters[:0], src.setters...), false
		dst.references = append(dst.references[:0], src.references...)
		return
	}
	a.shareExclusions(dst, src)
	a.joinReferences(dst, src)
	dst.setters = a.joinSetters(dst, src)
	j := a.pairUp(dst, src)
	a.joinLinks(j)
	dst.facts = a.joinFacts(dst, src)
	if !j.narrows {
		a.relateJoined(j)
	}
	kept, doubles := dst.vars[:0], a.doubles
	for i, v := range dst.vars {
		other, ok := j.dst.counterpart(i)
		switch {
		case ok:
			v.partly = v.partly || other.partly || partlyKey(&v, &other)
			if len(doubles) > 0 && doubles[0].at == i {
				v.valued, doubles = doubles[0].joined, doubles[1:]
			} else {
				v.valued = a.joinedPair(v.valued, other.valued)
			}
			v.maybe, v.by = v.maybe || other.maybe, v.by.joined(other.by)
			v.mixed, v.passed = a.flow.mixed.joined(v.mixed, other.mixed), v.passed && other.passed
			if v.bound != other.bound {
				v.bound = boundByWrite
			}
			if v.alias != other.alias {
				v.alias = 0
			}
			if v.origin != other.origin {
				v.origin = ast.Expr{}
			}
		case !v.joinsAlone():
			continue
		default:
			v.maybe = true
		}
		kept = append(kept, v)
	}
	dst.vars = kept
	for i, v := range src.vars {
		if j.src.counterparts[i].at == missing && v.joinsAlone() {
			v.maybe, v.links = true, noLinks
			dst.vars = append(dst.vars, v)
		}
	}
	a.settleReferences(dst)
}

func (s *scope) joinNatives(excluded *scope, join func(x, y types.Type) types.Type) {
	if excluded.nativeDead > s.nativeDead {
		return
	}
	in := scopeCursor{scope: excluded}
	for i := range s.vars {
		v := &s.vars[i]
		if other, ok := in.get(v.name); ok && other.native != v.native {
			v.valued = normalized(v.typ, join(v.native, other.native)).overflowing(v.overflows | other.overflows)
		}
	}
}

func (a *Analyzer) join(x, y types.Type) types.Type {
	if t, ok := indistinct(x, y); ok {
		return t
	}
	return a.arena.Widen(x, y)
}

func (a *Analyzer) either(x, y types.Type) types.Type {
	if t, ok := indistinct(x, y); ok {
		return t
	}
	return a.arena.Union(x, y)
}

func indistinct(x, y types.Type) (types.Type, bool) {
	switch {
	case x == y:
		return x, true
	case x.IsNil() || y.IsNil():
		return types.Type{}, true
	}
	return types.Type{}, false
}

func (a *Analyzer) absorbLive(dst, src *scope) {
	exited := src.exited
	src.exited = false
	a.absorb(dst, src)
	src.exited = exited
}

type dimWrite struct {
	container string
	array     types.Type
	key       types.Type
}

func (a *Analyzer) rewriteOffset(w dimWrite, s *scope, write func()) {
	mark := len(a.siblings)
	defer func() { a.siblings = a.siblings[:mark] }()
	if !a.anyOf(w.array, isObject) && (literalKey(w.key) || a.allOf(w.array, isArray)) {
		for _, v := range s.vars {
			if v.path && w.leaves(v.name) {
				a.siblings = append(a.siblings, v)
			}
		}
	}
	write()
	a.restoreSiblings(s, a.siblings[mark:])
}

func (a *Analyzer) restoreSiblings(s *scope, siblings []variable) {
	if len(siblings) <= searchedSiblings {
		for _, v := range siblings {
			s.put(v)
		}
		return
	}
	places := a.siblingPlaces
	clear(places)
	for i := range s.vars {
		places[s.vars[i].name] = i
	}
	s.forgetSetters(func(key string) bool {
		return slices.ContainsFunc(siblings, func(v variable) bool { return v.name == key })
	})
	for _, v := range siblings {
		if i, ok := places[v.name]; ok {
			s.vars[i] = v
		} else {
			s.vars = append(s.vars, v)
		}
	}
}

func (w dimWrite) leaves(path string) bool {
	rest, ok := strings.CutPrefix(path, w.container)
	if !ok {
		return false
	}
	rest, ok = strings.CutPrefix(rest, dimOpen)
	if !ok {
		return false
	}
	operand, rest, ok := strings.Cut(rest, dimClose)
	if !ok || rest != token.TextNone {
		return false
	}
	offset, ok := plainOffset(operand)
	if !ok {
		return false
	}
	for atom := range w.key.Atoms() {
		if written, ok := literalText(atom); !ok || written == offset {
			return false
		}
	}
	return !w.key.IsNil()
}

func plainOffset(operand string) (string, bool) {
	if operand != token.TextNone && (token.IsDigit(operand[0]) || strings.IndexByte(printfSigns, operand[0]) >= 0) {
		if n, err := strconv.ParseInt(operand, decimalBase, 64); err == nil {
			return operand, strconv.FormatInt(n, decimalBase) == operand
		}
	}
	if len(operand) < len(quotes) || operand[0] != operand[len(operand)-1] || !strings.ContainsRune(quotes, rune(operand[0])) {
		return token.TextNone, false
	}
	text := operand[1 : len(operand)-1]
	return text, !strings.ContainsAny(text, interpolating)
}
