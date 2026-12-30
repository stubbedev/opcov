package analyzer

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	extractedKey     = "\\extract\\"
	createdKey       = "\\created\\"
	bufferKey        = "\\ob_get_level\\"
	pathSeparator    = token.TextObjectOperator
	dimOpen          = string(rune(token.CharLeftBracket))
	appendedOffset   = dimOpen + string(rune(token.CharRightBracket))
	dimClose         = string(rune(token.CharRightBracket))
	quotes           = string(rune(token.CharSingleQuote)) + string(rune(token.CharDoubleQuote))
	relatedVariables = 32
	interpolating    = string(rune(token.CharBackslash)) + token.TextVariablePrefix
)

type binding uint8

const (
	boundByWrite binding = iota
	boundByParameter
	boundByVariadic
	boundByForeach
	boundUntraced
	boundByTest
	boundByPresence
	boundByKeyTest
	boundByAbsence
	boundByCapture
)

func (b binding) passed() bool { return b == boundByParameter || b == boundByVariadic }

func (b binding) tested() bool {
	return b == boundByTest || b == boundByPresence || b == boundByAbsence
}

type narrowing uint8

const (
	unnarrowed narrowing = iota
	narrowedDirectly
	narrowedPartlyByOther
	narrowedByOther
)

func (n narrowing) joined(other narrowing) narrowing {
	switch low, high := min(n, other), max(n, other); {
	case low == narrowedDirectly && high == narrowedByOther:
		return narrowedPartlyByOther
	case high == narrowedDirectly:
		return unnarrowed
	default:
		return high
	}
}

// byOther tells whether a variable has its type on some way from something else than a test of it.
func (n narrowing) byOther() bool { return n >= narrowedPartlyByOther }

type variable struct {
	name string
	valued
	origin    ast.Expr
	since     ast.NodeID
	alias     uint32
	links     uint32
	mixed     uint32
	taken     types.ID
	partly    bool
	maybe     bool
	path      bool
	excluded  bool
	untracked bool
	exposed   bool
	escaped   bool
	bound     binding
	by        narrowing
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
	// native is the type of a path as far as PHP itself holds it to one, in the arena of the analyzer.
	native types.ID
}

// fact gives the fact that a variable holds what it does, of which it is left open when.
func (v *variable) fact() fact {
	return fact{variable: v.name, typ: v.typ, overflows: v.overflows, path: v.path}
}

// factOf gives the fact that a variable or a path holds what it does.
func (a *Analyzer) factOf(v *variable) fact {
	f := v.fact()
	if v.path && !v.native.IsNil() {
		f.native = a.arena.Import(v.native).ID()
	}
	return f
}

// widenNative lets what a fact tells natively be a type as well.
func (a *Analyzer) widenNative(f *fact, native types.Type) {
	if f.native != 0 {
		f.native = a.join(a.arena.Type(f.native), native).ID()
	}
}

// alsoFrom makes a fact hold for what another one that says the same is from as well.
func (a *Analyzer) alsoFrom(f, other *fact) {
	f.overflows |= other.overflows
	a.widenNative(f, a.arena.Type(other.native))
}

type guard struct {
	subject    string
	typ        types.Type
	tellsPaths bool
}

type teller struct {
	subject string
	truthy  bool
	scalar  bool
}

type scope struct {
	vars       variables
	facts      []fact
	setters    []setterPath
	effects    []evaluation
	references *referenceTable
	made       madeSlot
	kept       []keptItems
	referred   *referencePool
	piled
	links   *linkTable
	aliases *aliasStacks
	arena   *types.Arena
	watched watchedCaptures
	linked  bool
	exited  bool
	// ended tells that a file was included that always exits. The code after it is analysed as
	// any other, for elsewhere it may be another file.
	ended bool
	exclusion
}

func (s *scope) find(name string) int { return s.vars.find(name) }

func (s *scope) findLabelled(label, path string) int {
	return s.vars.find(packed.Text(s.vars.names.labelledKey(label, path)))
}

func labelled(name, label string) (path string, ok bool) {
	path, ok = strings.CutPrefix(name, label)
	if !ok {
		return token.TextNone, false
	}
	return strings.CutPrefix(path, token.TextVariablePrefix)
}

func (s *scope) holdsPath(key []byte) bool {
	i := s.findKey(key)
	return i >= 0 && s.vars.at(i).path
}

func (s *scope) has(key []byte) bool { return s.findKey(key) >= 0 }

func (s *scope) findKey(key []byte) int { return s.vars.find(packed.Text(key)) }

func (s *scope) surelyHolds(name string) bool {
	held, ok := s.get(name)
	return ok && !held.maybe
}

func (s *scope) get(name string) (variable, bool) {
	i := s.find(name)
	if i < 0 {
		return variable{}, false
	}
	return *s.vars.at(i), true
}

func (s *scope) set(name string, t valued) {
	s.variableWritten(name)
	s.renew(name, t)
}

// renew makes a variable hold what is learned of it other than by a write to it.
func (s *scope) renew(name string, t valued) {
	s.doubtItems(name)
	s.replacing(name, func() { s.setVariable(name, t) })
}

func (s *scope) extend(name string, t valued) {
	s.variableWritten(name)
	items := s.itemStates(name)
	s.replacing(name, func() { s.setVariable(name, t) })
	s.vars.putAll(items)
}

func (s *scope) setVariable(name string, t valued) {
	s.forgetReading(name)
	s.unlink(name)
	s.noteWritten(name, t)
	i := s.find(name)
	if i < 0 {
		s.vars.put(variable{name: name, valued: t})
		return
	}
	held := s.vars.at(i)
	alias := held.alias
	s.vars.put(variable{name: name, valued: t, since: held.since, alias: alias, exposed: held.exposed, escaped: held.escaped})
	if alias == 0 {
		return
	}
	var nameBuf [aliasBuffer]string
	aliases := nameBuf[:0]
	for j, v := range s.vars.all() {
		if j != i && v.alias == alias {
			s.vars.relink(j, noLinks)
			v = s.vars.edit(j)
			v.valued, v.maybe, v.bound = t, false, boundByWrite
			s.noteWritten(v.name, t)
			aliases = append(aliases, v.name)
		}
	}
	for _, name := range aliases {
		s.forgetReading(name)
		s.unlink(name)
	}
}

func (s *scope) names() []string {
	names := make([]string, 0, s.vars.count(anyVariable))
	for _, v := range s.vars.all() {
		if !v.path && v.name != token.TextThis {
			names = append(names, v.name)
		}
	}
	return names
}

func (s *scope) bind(name string, by binding) {
	if i := s.find(name); i >= 0 {
		s.vars.edit(i).bound = by
	}
}

func (s *scope) holdsBinding(name string, by binding) bool {
	v, ok := s.get(name)
	return ok && v.bound == by
}

func (s *scope) holdsPassed(name string) bool {
	v, ok := s.get(name)
	return ok && v.bound.passed()
}

func (s *scope) possibly(name string) { s.vars.edit(s.find(name)).maybe = true }

func (s *scope) dropNative(name string) {
	if i := s.find(name); i >= 0 {
		s.vars.edit(i).native = types.Type{}
	}
}

func (s *scope) assigned(name string, at ast.NodeID) {
	if i := s.find(name); i >= 0 {
		s.vars.edit(i).since = at
	}
}

func (s *scope) hold(name string, origin ast.Expr) {
	if i := s.find(name); i >= 0 {
		s.vars.edit(i).origin = origin
	}
}

// forgetReading forgets every path that reads a name.
func (s *scope) forgetReading(name string) {
	reads := func(key string) bool { return pathUnder(key, name) || indexedBy(key, name) }
	if name != token.TextThis || len(s.kept) > 0 || !s.vars.manyPaths() {
		s.forgetReached(name, reads)
		return
	}
	s.vars.dropAs(readsThis, reads)
	s.dropLinksReading(name, reads)
	s.forgetRelatedTo(name, reads)
}

func indexedBy(key, name string) bool {
	return indexedWhere(key, name, func(rest string) bool { return rest == token.TextNone || !lexer.IsLabelChar(rest[0]) })
}

func indexedWhere(key, name string, matches func(rest string) bool) bool {
	if strings.Contains(name, token.TextDoubleColon) {
		return indexedByStatic(key, name, matches)
	}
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

func indexedByStatic(key, property string, matches func(rest string) bool) bool {
	for rest := key; ; {
		before, after, found := strings.Cut(rest, property)
		if !found {
			return false
		}
		if before != token.TextNone && !inClassName(before[len(before)-1]) && matches(after) {
			return true
		}
		rest = after
	}
}

func inClassName(c byte) bool {
	return lexer.IsLabelChar(c) || c == token.CharBackslash || c == token.CharDollar
}

func (s *scope) setPath(key string, t valued) {
	s.writeObjectPath(key, t, s.replacePath)
}

func (s *scope) replacePath(key string, t valued) {
	s.forgetReading(key)
	s.unlink(key)
	s.put(variable{name: key, valued: t, path: true})
}

func (s *scope) narrowPath(key string, t valued) int {
	return s.put(variable{name: key, valued: t, path: true})
}

func (s *scope) narrowTested(key string, t valued) int {
	by := boundByTest
	if held, ok := s.get(key); ok && held.bound != boundByAbsence {
		by = held.bound
	}
	i := s.narrowPath(key, t)
	if by.tested() {
		s.vars.edit(i).bound = by
	}
	return i
}

func (s *scope) narrowPresent(key string, t valued) int {
	i := s.narrowTested(key, t)
	if s.vars.at(i).bound == boundByTest {
		s.vars.edit(i).bound = boundByPresence
	}
	return i
}

func (s *scope) tracks(path string) bool {
	held, ok := s.get(path)
	return ok && !held.untracked
}

func (s *scope) untrack(path string) {
	if i := s.find(path); i >= 0 {
		s.vars.edit(i).untracked = true
	}
}

func (s *scope) track(path string) {
	if i := s.find(path); i >= 0 {
		s.vars.edit(i).untracked = false
	}
}

func (s *scope) presentPath(path string) {
	if i := s.find(path); i >= 0 && s.vars.at(i).bound == boundByTest {
		s.vars.edit(i).bound = boundByPresence
	}
}

func (s *scope) indexes(path string) bool {
	return s.vars.any(pathVariable, func(v *variable) bool {
		return v.bound == boundByPresence && !v.untracked && literalItemOf(path, v.name)
	})
}

func (s *scope) rewritePath(key string, t valued) {
	s.forget(key)
	s.narrowPath(key, t)
}

func (s *scope) dropPath(key string) {
	s.replacing(key, func() { s.forgetPath(key) })
}

func (s *scope) forgetPath(key string) {
	s.forgetReading(key)
	s.unlink(key)
	if i := s.find(key); i >= 0 && s.vars.at(i).path {
		s.vars.remove(i)
	}
	s.forgetSetters(func(known string) bool { return known == key })
}

func (s *scope) put(v variable) int {
	s.forgetSetters(func(key string) bool { return key == v.name })
	if v.path {
		s.noteUntraced(v.name)
	}
	return s.vars.put(v)
}

func (s *scope) forget(name string) {
	s.forgetPaths(name, token.TextNone, everyPath)
}

// holdsSubject tells whether there may be a fact about a variable that is held.
func (s *scope) holdsSubject() bool {
	for i := range s.vars.all() {
		if s.vars.names.tells(i) {
			return true
		}
	}
	return false
}

func (s *scope) copyFacts(from *scope) {
	if len(from.facts) == 0 || !s.holdsSubject() {
		return
	}
	for _, f := range from.facts {
		if !f.path && s.find(f.subject) >= 0 && s.find(f.variable) >= 0 {
			s.vars.names.tell(&f)
			s.facts = append(s.facts, f)
		}
	}
}

func everyPath(string) bool { return true }

func (s *scope) forgetPaths(key, property string, forgotten func(rest string) bool) {
	reaches := func(rest string) bool { return within(rest) && forgotten(rest) }
	under := func(name string) bool {
		return pathUnder(name, key) && forgotten(name[len(key):]) || indexedWhere(name, key, reaches)
	}
	if !s.vars.fewerReadMember(property, key) {
		s.forgetReached(key, under)
		return
	}
	s.vars.names.readingMember(property, s.vars.heldPath(s.dropping(under)))
	s.dropLinksReadingMember(property, under)
	s.forgetRelatedTo(key, under)
}

func (s *scope) forgetWhere(forgotten func(key string) bool) {
	s.forgetPathsWhere(forgotten)
	s.forgetRelated(forgotten)
}

func (s *scope) forgetPathsWhere(forgotten func(key string) bool) {
	s.vars.drop(pathVariable, func(v *variable) bool { return forgotten(v.name) })
	s.dropLinks(forgotten)
}

// forgetReached forgets the paths a key reaches of which forgotten tells so.
func (s *scope) forgetReached(key string, forgotten func(key string) bool) {
	s.dropPathsReading(key, forgotten)
	s.dropLinksReading(key, forgotten)
	s.forgetRelatedTo(key, forgotten)
}

func (s *scope) dropPathsReading(key string, dropped func(name string) bool) {
	var kept *keptItems
	for i := range s.kept {
		if s.kept[i].container == key {
			kept = &s.kept[i]
		}
	}
	s.vars.readBy(key, kept, s.dropping(dropped))
}

func (s *scope) dropping(dropped func(name string) bool) func(at int, v *variable) {
	return func(at int, v *variable) {
		if dropped(v.name) && !s.keeps(v.name) {
			s.vars.remove(at)
		}
	}
}

// forgetRelatedTo is forgetRelated for what lies under a key or reads what it names.
func (s *scope) forgetRelatedTo(key string, forgotten func(key string) bool) {
	s.forgetSetters(forgotten)
	if len(s.facts) <= searchedFacts || s.vars.names.tellsReading(key) {
		s.forgetFacts(forgotten)
	}
}

func (s *scope) forgetRelated(forgotten func(key string) bool) {
	s.forgetSetters(forgotten)
	s.forgetFacts(forgotten)
}

func (s *scope) forgetFacts(forgotten func(key string) bool) {
	about, gone := token.TextNone, false
	s.dropFacts(func(f *fact) bool {
		if f.subject != about {
			about, gone = f.subject, forgotten(f.subject)
		}
		return gone || f.path && forgotten(f.variable)
	})
}

// checksResource tells whether a path holds whether a resource is open, which any
// call may change by closing it.
func checksResource(key string) bool {
	called, _, call := strings.Cut(key, token.TextLeftParen)
	return call && strings.EqualFold(lexer.TrimLeadingSeparator(called), functionIsResource)
}

func (s *scope) forgetStatics() {
	if !s.vars.manyPaths() && s.vars.count(linkedVariable) <= scannedPaths {
		s.forgetPathsWhere(readsStatic)
		s.forgetRelatedToStatics()
		return
	}
	names := s.vars.names
	names.index()
	for _, at := range names.statics {
		if !readsStatic(names.names[at]) {
			continue
		}
		if s.vars.holds(at) && s.vars.at(at).path {
			s.vars.remove(at)
		}
		s.dropLinksTo(at, readsStatic)
	}
	s.forgetRelatedToStatics()
}

func (s *scope) forgetRelatedToStatics() {
	s.forgetSetters(readsStatic)
	if s.vars.names.tellsStatics {
		s.forgetFacts(readsStatic)
	}
}

func (s *scope) forgetMethodResults(object string) {
	forgotten := func(key string) bool {
		return pathUnder(key, object) && methodResult(key[len(object):]) || isExclusionKey(key) && indexedWhere(key, object, methodResult)
	}
	s.vars.calledOn(object, s.dropping(forgotten))
	s.dropLinksReading(object, forgotten)
	s.forgetRelated(forgotten)
}

func readsStatic(key string) bool {
	return readsStaticWhere(key, func(string, string) bool { return true })
}

func readsStaticWhere(key string, matches func(owner, member string) bool) bool {
	for rest := key; ; {
		before, member, found := strings.Cut(rest, token.TextDoubleColon)
		if !found {
			return false
		}
		if _, tail := splitLabel(member); namesProperty(member) || strings.HasPrefix(tail, token.TextLeftParen) {
			owner := len(before)
			for owner > 0 && inClassName(before[owner-1]) {
				owner--
			}
			if matches(before[owner:], member) {
				return true
			}
		}
		rest = member
	}
}

func pathUnder(name, key string) bool { return strings.HasPrefix(name, key) && within(name[len(key):]) }

func literalItemOf(name, key string) bool {
	return strings.HasPrefix(key, name) && strings.HasPrefix(key[len(name):], dimOpen) && len(key) > len(name)+len(dimOpen) &&
		(strings.IndexByte(quotes, key[len(name)+len(dimOpen)]) >= 0 || token.IsDigit(key[len(name)+len(dimOpen)]))
}

func within(rest string) bool {
	return strings.HasPrefix(rest, pathSeparator) || strings.HasPrefix(rest, dimOpen)
}

// extracted tells whether code ran that may have set variables of any name.
func (s *scope) extracted() bool { return s.find(extractedKey) >= 0 }

func (s *scope) extract() { s.put(variable{name: extractedKey, path: true}) }

// mayHold tells whether code ran that may have set a variable that is not held.
func (s *scope) mayHold(name string) bool { return s.extracted() || s.find(extractedKey+name) >= 0 }

func (s *scope) maySet(name string) {
	s.put(variable{name: s.arena.Text(extractedKey, name), path: true})
}

// creates tells whether an unknown callee was given a variable that was never written, which
// PHP creates for a parameter by reference.
func (s *scope) creates() bool { return s.find(createdKey) >= 0 }

func (s *scope) create() { s.put(variable{name: createdKey, path: true}) }

func (s *scope) buffering() (types.Type, bool) {
	v, ok := s.get(bufferKey)
	return v.typ, ok
}

func (s *scope) buffer(level types.Type) {
	s.put(variable{name: bufferKey, valued: certain(level), path: true})
}

func (s *scope) unlink(name string) {
	if s.vars.count(linkedVariable) > 0 {
		s.dropLinksTo(s.vars.names.find(name), func(source string) bool { return source == name })
	}
	if len(s.facts) <= searchedFacts || s.vars.names.tellsOf(name, asName) {
		s.dropFacts(func(f *fact) bool { return f.subject == name || f.variable == name })
	}
}

func (s *scope) forgetFactsOn(object string) {
	s.dropFacts(func(f *fact) bool {
		rest, ok := strings.CutPrefix(f.subject, object)
		return ok && strings.HasPrefix(rest, pathSeparator)
	})
}

// withoutFacts gives the facts that are not gone, of which it asks once for each, in order.
func (s *scope) dropFacts(gone func(f *fact) bool) {
	s.vars.pool.passedFacts += len(s.facts)
	kept := 0
	for i := range s.facts {
		if gone(&s.facts[i]) {
			continue
		}
		if kept < i {
			s.facts[kept] = s.facts[i]
		}
		kept++
	}
	clear(s.facts[kept:])
	s.facts = s.facts[:kept]
}

func learn(facts []fact, subject string, truthy bool, then, otherwise *scope) []fact {
	if then.exited || otherwise.exited {
		return facts
	}
	for _, v := range then.vars.apart(&otherwise.vars) {
		if v.path || v.maybe {
			continue
		}
		if other, ok := otherwise.get(v.name); !ok || other.maybe {
			f := v.fact()
			f.subject, f.truthy = subject, truthy
			facts = append(facts, f)
		}
	}
	return facts
}

// side is one of two joined scopes, seen from what the two do not share.
type side struct {
	own, other  *scope
	chunks      []int
	kept        []uint8
	changedOnly bool
}

// unjoined gives what may join to something else than what is held already.
func (x side) unjoined() iter.Seq2[int, *variable] {
	return x.own.vars.among(x.chunks, anyVariable)
}

func (x side) apart() iter.Seq2[int, *variable] { return x.own.vars.apart(&x.other.vars) }

func (x side) counterpart(i int) (*variable, bool) {
	if !x.other.vars.holds(i) {
		return nil, false
	}
	return x.other.vars.at(i), true
}

func (x side) keeps(i int) bool { return x.kept[i>>chunkBits]&(1<<(i&chunkMask)) != 0 }

func (x side) keep(i int) { x.kept[i>>chunkBits] |= 1 << (i & chunkMask) }

type joining struct {
	dst, src side
	narrows  bool
}

func (a *Analyzer) pairUp(dst, src *scope) joining {
	ours, theirs := len(dst.vars.chunks), len(src.vars.chunks)
	a.keptBits = zeroed(a.keptBits, ours+theirs)
	j := joining{dst: side{own: dst, other: src, chunks: a.unjoined, kept: a.keptBits[:ours]}, src: side{own: src, other: dst, chunks: a.unjoined, kept: a.keptBits[ours:]}, narrows: true}
	differing := 0
	for i, v := range j.dst.unjoined() {
		other, ok := j.dst.counterpart(i)
		if !ok {
			j.narrows = false
			continue
		}
		if v.maybe || other.maybe {
			j.narrows = j.narrows && v.maybe
			continue
		}
		if v.valued != other.valued {
			differing++
		}
		joined := a.joinedPair(v.valued, other.valued).typ
		if types.Equal(joined, v.typ) {
			j.dst.keep(i)
		} else {
			j.narrows = false
		}
		if types.Equal(joined, other.typ) {
			j.src.keep(i)
		}
	}
	for i, v := range j.src.unjoined() {
		j.narrows = j.narrows && (dst.vars.holds(i) || !v.joinsAlone())
	}
	many := differing > relatedVariables
	j.dst.changedOnly, j.src.changedOnly = many, many
	return j
}

func (v *variable) passed() bool { return v.taken != 0 }

func (v *variable) holdsWrittenItems() bool {
	return v.path && !survivesJoin(v.name) && v.typ.Kind() == types.KindArray && v.typ.Value().Joined() && v.native.Kind() == types.KindArray && !strings.Contains(v.name, dimOpen)
}

// writtenItems gives what a property holds after two branches of which one wrote items to it.
// Unless it is declared to be an array, what it held in the other one may be anything.
func (a *Analyzer) writtenItems(v *variable, s *scope) types.Type {
	if declared := a.declaredOn(v.name, s); !declared.IsNil() && a.allOf(declared, isArray) {
		return a.arena.Array(v.typ.Key(), v.typ.Value(), types.MaybeEmpty)
	}
	return a.arena.UnionInMixed(v.typ, a.arena.Mixed(types.MixedAny))
}

// declaredOn gives the declared type of the property that a path names, or nil for one of a
// class or an object that is not known.
func (a *Analyzer) declaredOn(path string, s *scope) types.Type {
	if owner, member, static := strings.Cut(path, token.TextDoubleColon); static {
		if !a.fn.inClass || !strings.EqualFold(owner, token.TextSelf) && !strings.EqualFold(owner, token.TextStatic) {
			return types.Type{}
		}
		look, ok := a.fn.class.Property(strings.TrimPrefix(member, token.TextVariablePrefix))
		if !ok {
			return types.Type{}
		}
		return a.expand(a.memberType(look))
	}
	root, rest := splitLabel(path)
	name, tail, _ := splitMember(rest)
	held, ok := s.get(root)
	if !ok || tail != token.TextNone {
		return types.Type{}
	}
	return a.propertyOfEach(held.typ, name)
}

func (v *variable) joinsAlone() bool {
	return (!v.path || survivesJoin(v.name)) && !superglobals[v.name]
}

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
	for i, subject := range x.unjoined() {
		theirs, ok := x.counterpart(i)
		if !ok || subject.maybe || theirs.maybe || a.tellsMargin(subject) {
			continue
		}
		if mine, other := types.Truthiness(subject.typ), types.Truthiness(theirs.typ); mine != types.MaybeTruthy && other != types.MaybeTruthy && mine != other {
			a.tellers = append(a.tellers, teller{subject: subject.name, truthy: mine == types.AlwaysTruthy, scalar: fixedScalar(subject.typ)})
		}
		if subject.typ.IsNil() || isUnknown(theirs.typ) && theirs.typ.Subtracted().IsNil() || types.Equal(subject.typ, theirs.typ) || subject.keyedAlikeBy(theirs.valued) {
			continue
		}
		only := a.onlyIn(subject.typ, theirs.typ)
		switch {
		case only.IsNil():
			a.guardExclusion(subject.name, subject.typ, theirs.typ)
		case only.Kind() != types.KindNever:
			a.guards = append(a.guards, guard{subject.name, only, !subject.path && (fixedScalar(theirs.typ) || types.IsEmptyShape(theirs.typ))})
		}
	}
	a.guardExclusions(x)
	a.guardedFacts(facts, a.guards[mark:], x)
	if len(a.tellers) == 0 || facts.full() {
		return
	}
	for i, v := range x.apart() {
		if v.maybe || v.path && v.typ.IsNil() || a.tellsMargin(v) {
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
				f := a.factOf(v)
				f.subject, f.truthy = t.subject, t.truthy
				a.addFact(facts, f)
			}
		}
	}
}

func (a *Analyzer) guardedFacts(facts *factList, guards []guard, x side) {
	if len(guards) == 0 || facts.full() {
		return
	}
	for i, v := range x.apart() {
		if v.maybe || x.changedOnly && x.keeps(i) || v.path && v.typ.IsNil() || a.tellsMargin(v) {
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
				f := a.factOf(v)
				f.subject, f.guard, f.narrows = g.subject, g.typ, v.path || shared && !theirs.maybe
				a.addFact(facts, f)
			}
		}
	}
}

func (a *Analyzer) addFact(facts *factList, f fact) {
	oldest, held := 0, 0
	for i := a.firstAbout(facts, f); i != noFact; i = facts.after(f, i) {
		known := &facts.facts[i]
		if held++; held == 1 {
			oldest = i
		}
		switch {
		case !types.Equal(known.typ, f.typ):
			continue
		case f.guard.IsNil(), a.check.Contains(known.guard, f.guard):
			a.alsoFrom(known, &f)
			return
		case a.check.Contains(f.guard, known.guard):
			known.guard = f.guard
			a.alsoFrom(known, &f)
			return
		}
	}
	if held >= factsPerPairLimit {
		facts.remove(oldest)
	}
	if facts.full() {
		return
	}
	a.names.tell(&f)
	facts.append(f)
}

// firstAbout gives the first fact about what f is about, or noFact.
func (a *Analyzer) firstAbout(facts *factList, f fact) int {
	if len(facts.facts) > searchedFacts && (!a.names.tellsOf(f.variable, asName) || !a.names.tellsOf(f.subject, asSubject)) {
		return noFact
	}
	return facts.after(f, noFact)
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

// zeroed gives a buffer n zero values, and allocates only when it has to grow.
// Appending what make gives allocates each time in a build that is instrumented.
func zeroed[T any](buf []T, n int) []T {
	buf = slices.Grow(buf[:0], n)[:n]
	clear(buf)
	return buf
}

func (a *Analyzer) joinFacts(own, other *scope) []fact {
	alike := alikeFacts(own.facts, other.facts)
	facts, held := own.facts, len(own.facts)
	matched := zeroed(a.matched, held)
	a.matched = matched
	next, ours, asked := alike, a.listed.over(facts), factGivers{held: other, other: own}
	for at := alike; at < len(other.facts); at++ {
		f := other.facts[at]
		if i := ours.matching(f, next); i != noFact {
			next = i + 1
			if matched[i] == 0 {
				matched[i] = int32(at) + 1
			}
		} else if a.outlivesJoin(f, &asked) {
			facts = append(facts, f)
		}
	}
	joined := facts[:alike]
	asked = factGivers{held: own, other: other}
	for at := alike; at < held; at++ {
		f := facts[at]
		i := int(matched[at]) - 1
		switch {
		case i == noFact && !a.outlivesJoin(f, &asked):
			continue
		case i != noFact && other.facts[i].typ != f.typ:
			f.typ = a.arena.WithoutPrefix(f.typ)
		}
		if i != noFact {
			a.alsoFrom(&f, &other.facts[i])
		}
		joined = append(joined, f)
	}
	switch {
	case held == len(facts):
		return joined
	case len(joined) == 0:
		return append(joined, facts[held:]...)
	}
	all := a.listed.over(joined)
	for _, f := range facts[held:] {
		a.addFact(all, f)
	}
	return all.facts
}

// alikeFacts gives how many facts two lists start with that are the same, as those do that
// were known before the ways parted.
func alikeFacts(x, y []fact) int {
	n := 0
	for n < len(x) && n < len(y) && x[n] == y[n] {
		n++
	}
	return n
}

// factGivers are the scope that holds a fact and the one it is joined with, and
// what both hold of the variable asked about last, which many facts in a row are
// about.
type factGivers struct {
	held, other     *scope
	variable        string
	byHeld, byOther types.Type
}

func (g *factGivers) seek(variable string) {
	if g.variable != variable {
		g.variable, g.byHeld, g.byOther = variable, g.held.surely(variable), g.other.surely(variable)
	}
}

// surely gives the type of a variable that a scope is sure to hold.
func (s *scope) surely(name string) types.Type {
	if held, ok := s.get(name); ok && !held.maybe {
		return held.typ
	}
	return types.Type{}
}

func (a *Analyzer) outlivesJoin(f fact, g *factGivers) bool {
	a.factsWeighed++
	g.seek(f.variable)
	given := a.givenBy(f, g.byOther)
	switch {
	case given && !a.givenBy(f, g.byHeld), isExclusionKey(f.subject) && a.onlyExcluded(g.other, f.subject, f.guard):
		return true
	case given:
		return false
	}
	subject := g.other.surely(f.subject)
	return !subject.IsNil() && (a.rulesOut(subject, f) || a.ruledOut(g.other, f.subject, f.guard))
}

func (a *Analyzer) givenBy(f fact, held types.Type) bool {
	return !held.IsNil() && !f.typ.IsNil() && a.check.Absorbs(a.arena, f.typ, held)
}

func (a *Analyzer) rulesOut(held types.Type, f fact) bool {
	if f.guard.IsNil() {
		return types.Truthiness(held) == ordered(!f.truthy, f.truthy)
	}
	if held.Searched() || f.guard.Searched() {
		return a.check.Disjoint(held, f.guard)
	}
	pair := typePair{held, f.guard}
	out, ok := a.ruledOutBy[pair]
	if !ok {
		out = a.check.Disjoint(held, f.guard)
		a.ruledOutBy[pair] = out
	}
	return out
}

func (f fact) matches(o fact) bool {
	return f == o || f.about(o) && types.Equal(f.typ, o.typ) && types.Equal(f.guard, o.guard)
}

func (f fact) about(o fact) bool {
	return f.truthy == o.truthy && f.narrows == o.narrows && f.path == o.path && f.subject == o.subject && f.variable == o.variable && f.guard.IsNil() == o.guard.IsNil()
}

func (a *Analyzer) when(s *scope, subject string, truthy bool) {
	a.enforceAbout(s, subject, func(f *fact) bool { return f.guard.IsNil() && f.truthy == truthy })
}

func (a *Analyzer) guarded(s *scope, at int, t types.Type) {
	if s.linked {
		a.followLinks(s, at)
		return
	}
	if !s.vars.names.tells(at) {
		return
	}
	a.enforceAbout(s, s.vars.at(at).name, func(f *fact) bool { return !f.guard.IsNil() && a.check.Contains(f.guard, t) })
}

func (a *Analyzer) enforce(s *scope, i int, f fact) {
	switch {
	case i < 0 && f.path:
		s.narrowPath(f.variable, normalized(f.typ, a.arena.Type(f.native)).overflowing(f.overflows))
	case i < 0:
	case s.vars.at(i).maybe:
		a.learnedFrom(s, i, s.vars.at(i).learned(f.typ).overflowing(f.overflows))
	case f.narrows && !s.vars.at(i).typ.IsNil():
		a.learnedFrom(s, i, a.intersected(s.vars.at(i).valued, documented(f.typ).overflowing(f.overflows)))
	}
}

func (a *Analyzer) unsetName(name string, s *scope) {
	s.replacing(name, func() {
		if s.sharesSlot(name) {
			s.detach(name)
		}
		s.replaceSlots(name)
		a.replaceObject(name, s)
		s.letGo(name)
		s.forgetVariable(name)
	})
}

func (s *scope) forgetVariable(name string) {
	s.forgetReading(name)
	s.unlink(name)
	if i := s.find(name); i >= 0 {
		s.vars.remove(i)
	}
}

// enter gives the scope a body starts with, whose names are numbered apart from
// those of the body around it, until leaveBody.
func (a *Analyzer) enterBody() *scope {
	a.outerNames = append(a.outerNames, a.names)
	if n := len(a.spareNames); n > 0 {
		a.names, a.spareNames = a.spareNames[n-1], a.spareNames[:n-1]
	} else {
		a.names = newNameTable()
	}
	return a.fresh()
}

func (a *Analyzer) leaveBody(s *scope) {
	a.release(s)
	a.names.reset()
	a.spareNames = append(a.spareNames, a.names)
	outer := len(a.outerNames) - 1
	a.names, a.outerNames = a.outerNames[outer], a.outerNames[:outer]
}

func (a *Analyzer) fresh() *scope {
	n := len(a.spare)
	if n == 0 {
		return &scope{vars: variables{names: a.names, pool: &a.chunks}, referred: &a.references, links: &a.links, aliases: &a.aliases, arena: a.arena}
	}
	s := a.spare[n-1]
	a.spare = a.spare[:n-1]
	s.vars.names = a.names
	s.facts, s.setters, s.effects = s.facts[:0], s.setters[:0], s.effects[:0]
	s.kept = s.kept[:0]
	s.exited, s.ended, s.exclusion, s.linked, s.made, s.watched = false, false, exclusion{}, false, madeSlot{}, watchedCaptures{}
	return s
}

func (a *Analyzer) clone(s *scope) *scope {
	c := a.fresh()
	c.vars.become(&s.vars)
	c.facts, c.setters = append(c.facts, s.facts...), append(c.setters, s.setters...)
	c.effects = append(c.effects, s.effects...)
	c.shareReferences(s.references)
	c.exited, c.ended, c.exclusion, c.linked, c.made, c.watched = s.exited, s.ended, s.exclusion, s.linked, s.made, s.watched
	return c
}

func (a *Analyzer) release(s *scope) {
	s.vars.empty()
	s.shareReferences(nil)
	a.spare = append(a.spare, s)
}

func (a *Analyzer) replace(s, with *scope) {
	s.vars, with.vars = with.vars, s.vars
	s.facts, with.facts = with.facts, s.facts
	s.setters, with.setters = with.setters, s.setters
	s.effects, with.effects = with.effects, s.effects
	s.references, with.references = with.references, s.references
	s.exited, s.ended, s.exclusion, s.linked, s.made = with.exited, with.ended, with.exclusion, with.linked, with.made
	a.release(with)
}

func (a *Analyzer) absorbWith(origin mixedOrigin, dst, src *scope) {
	outer := a.mixedOrigin
	a.mixedOrigin = origin
	a.absorb(dst, src)
	a.mixedOrigin = outer
}

// absorbEarlier joins a scope with what was held at the same place when it was read before. That is
// no other way to it, so that nothing in it tells which value a variable has.
func (a *Analyzer) absorbEarlier(dst, earlier *scope) {
	a.sameWay = true
	a.absorb(dst, earlier)
	a.sameWay = false
}

func (a *Analyzer) absorb(dst, src *scope) {
	defer a.arena.Relate().Done()
	defer a.check.Relate().Done()
	for _, taken := range src.effects {
		if !slices.ContainsFunc(dst.effects, func(held evaluation) bool { return held.id == taken.id }) {
			dst.effects = append(dst.effects, taken)
		}
	}
	if src.exited {
		dst.byTag = dst.exited && (dst.byTag || src.byTag)
		return
	}
	dst.ended = src.ended && (dst.exited || dst.ended)
	if !dst.exited {
		a.joinDocumented(dst, src)
	}
	switch {
	case !dst.exited && src.dead > dst.dead:
		dst.joinNatives(src, a.join)
		return
	case dst.exited, dst.dead > src.dead:
		if !dst.exited {
			src.joinNatives(dst, a.join)
		}
		dst.exclusion, dst.linked, dst.made, dst.watched = src.exclusion, src.linked, src.made, src.watched
		dst.vars.become(&src.vars)
		dst.facts, dst.setters, dst.exited = append(dst.facts[:0], src.facts...), append(dst.setters[:0], src.setters...), false
		dst.shareReferences(src.references)
		return
	}
	made, sameSlot := dst.sameSlotMade(src)
	dst.vars.unsettle(&src.vars)
	a.unjoined = dst.vars.unjoined(&src.vars, a.unjoined[:0])
	a.shareExclusions(dst, src)
	a.joinReferences(dst, src)
	dst.setters = a.joinSetters(dst, src)
	if a.followsValues() {
		dst.closeLinks(src)
		src.closeLinks(dst)
	}
	j := a.pairUp(dst, src)
	j.narrows = j.narrows || a.sameWay
	a.joinLinks(j)
	dst.facts = a.joinFacts(dst, src)
	if !j.narrows {
		a.relateJoined(j)
	}
	for _, k := range a.unjoined {
		if dst.vars.chunk(k) == nil {
			src.vars.noteFleeting(k)
		}
		if dst.vars.joinsAgain(&src.vars, k) {
			a.chunks.join(dst.vars.chunk(k), src.vars.chunk(k))
		}
	}
	doubles := a.doubles
	for i, v := range j.dst.unjoined() {
		joined := *v
		other, ok := j.dst.counterpart(i)
		switch {
		case ok:
			if len(doubles) > 0 && doubles[0].at == i {
				joined.valued, doubles = doubles[0].joined, doubles[1:]
			} else {
				joined.valued = a.joinedPair(v.valued, other.valued)
			}
			a.joinHeld(&joined, v, other)
		case v.holdsWrittenItems():
			joined.typ = a.writtenItems(v, dst)
		case !v.joinsAlone():
			dst.vars.remove(i)
			continue
		default:
			joined.maybe, joined.partly = true, v.partly || isLinkKey(v.name)
		}
		if joined != *v {
			dst.vars.write(i, joined)
		}
	}
	for i, v := range j.src.unjoined() {
		if dst.vars.holds(i) {
			continue
		}
		joined := *v
		joined.links = noLinks
		switch {
		case v.holdsWrittenItems():
			joined.typ = a.writtenItems(v, src)
		case v.joinsAlone():
			joined.maybe, joined.partly = true, v.partly || isLinkKey(v.name)
		default:
			continue
		}
		dst.vars.put(joined)
	}
	a.settleReferences(dst)
	if dst.made = (madeSlot{}); sameSlot {
		dst.noteMade(int(made.by)-1, made.before)
	}
}

// joinHeld joins what two scopes know of a variable apart from its type.
func (a *Analyzer) joinHeld(joined, own, other *variable) {
	if own.path && isHandedKey(own.name) {
		joined.valued = a.handedJoined(own, other)
	}
	if a.keptApart(own, other) {
		joined.typ = a.arena.Unjoined(joined.typ)
	}
	joined.partly = own.partly || other.partly || partlyKey(own, other)
	joined.untracked = own.untracked || other.untracked
	joined.doubted = own.doubted || other.doubted
	joined.valued = joined.missing(own.missesWith(other.valued))
	joined.exposed, joined.escaped = own.exposed || other.exposed, own.escaped || other.escaped
	joined.maybe, joined.by = own.maybe || other.maybe, own.by.joined(other.by)
	joined.mixed = a.flow.mixed.joined(own.mixed, other.mixed)
	if !other.passed() {
		joined.taken = 0
	}
	if own.bound != other.bound {
		joined.bound = boundByWrite
	}
	if own.alias != other.alias {
		joined.alias = 0
	}
	joined.since = max(own.since, other.since)
	if own.origin != other.origin {
		joined.origin = ast.Expr{}
	}
}

// settled tells whether joining the variable with itself changes nothing.
func (v *variable) settled() bool {
	return v.by != narrowedDirectly && (v.path || !v.maybe || v.links == noLinks)
}

func (a *Analyzer) keptApart(v, other *variable) bool {
	return a.infersAsPsalm() && !v.path && v.since == other.since && !v.typ.Joined() && !other.typ.Joined()
}

func (s *scope) joinNatives(excluded *scope, join func(x, y types.Type) types.Type) {
	if excluded.nativeDead > s.nativeDead {
		return
	}
	for i, v := range s.vars.apart(&excluded.vars) {
		if other, ok := excluded.get(v.name); ok && other.native != v.native {
			s.vars.edit(i).valued = normalized(v.typ, join(v.native, other.native)).overflowing(v.overflows | other.overflows)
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

// living gives a copy of the scope as if it had not been left.
func (a *Analyzer) living(s *scope) *scope {
	live := a.clone(s)
	live.exited = false
	return live
}
