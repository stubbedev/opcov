package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	objectAliasPrefix     = "\\alias\\"
	objectAliasSeparator  = string(rune(token.CharBackslash))
	objectAliasClassLimit = 256
	aliasBuffer           = 8
	closedLinkLimit       = 32
	storedLinkLimit       = 32
	passingTwice          = 2
)

type aliasTrust struct {
	certain bool
	partly  bool
	apart   bool
}

func (t aliasTrust) through(next aliasTrust) aliasTrust {
	return aliasTrust{certain: t.certain && next.certain, partly: t.partly || next.partly, apart: t.apart || next.apart || t.partly && next.partly}
}

func (t aliasTrust) doubtful() bool { return t.partly || t.apart }

// keepsTrust tells whether going through more aliases of the same trust loses none of it.
func (t aliasTrust) keepsTrust() bool { return t.through(t) == t }

type objectAlias struct {
	at    int
	name  string
	side  string
	other string
	aliasTrust
}

type aliasedObject struct {
	key string
	aliasTrust
}

type aliasStacks struct {
	edges   []objectAlias
	classes []aliasedObject
	keys    []string
	// followed counts the objects of which the names were looked for to write what they hold or
	// to mark what they are.
	followed int
}

func (w *aliasStacks) reset() {
	w.edges, w.classes, w.keys = w.edges[:0], w.classes[:0], w.keys[:0]
}

func popped[T any](stack, top []T) []T { return stack[:len(stack)-len(top)] }

func aliasSides(name string) (side, other string, ok bool) {
	rest, ok := strings.CutPrefix(name, objectAliasPrefix)
	if !ok {
		return token.TextNone, token.TextNone, false
	}
	side, other, _ = strings.Cut(rest, objectAliasSeparator)
	return strings.TrimPrefix(side, token.TextVariablePrefix), strings.TrimPrefix(other, token.TextVariablePrefix), true
}

func isObjectAliasKey(name string) bool { return strings.HasPrefix(name, objectAliasPrefix) }

func (e objectAlias) across(side string) (string, bool) {
	switch side {
	case e.side:
		return e.other, true
	case e.other:
		return e.side, true
	}
	return token.TextNone, false
}

func (s *scope) pushAliases() []objectAlias {
	mark := len(s.aliases.edges)
	for i, v := range s.vars.of(markedVariable) {
		s.pushAlias(i, v)
	}
	return s.aliases.edges[mark:]
}

func (s *scope) pushAlias(at int, v *variable) {
	side, other, ok := aliasSides(v.name)
	if !ok {
		return
	}
	s.aliases.edges = append(s.aliases.edges, objectAlias{
		at:         at,
		name:       v.name,
		side:       side,
		other:      other,
		aliasTrust: aliasTrustOf(*v),
	})
}

// pushAliasesAround gives the aliases that name the variable a key starts with,
// which are all that replacing the key can break or go through.
func (s *scope) pushAliasesAround(key string) []objectAlias {
	root := labelEnd(key, 0)
	if root == 0 || root < len(key) && !strings.HasPrefix(key[root:], pathSeparator) && key[root] != token.CharLeftBracket {
		return s.pushAliases()
	}
	mark := len(s.aliases.edges)
	s.vars.marking(key[:root], s.pushAlias)
	return s.orderAliases(mark)
}

// pushAliasesReaching gives those of the aliases that name a variable that others lead to
// through any aliases, or all of them where that is less to look at.
func (s *scope) pushAliasesReaching(variable string, others []string) []objectAlias {
	place, ok := s.vars.placeRead(variable)
	if !ok {
		return s.pushAliasesAround(variable)
	}
	if edges, all := s.pushAliasesThrough(others, variable, int(s.vars.names.marks.of(place).size)); all {
		return edges
	}
	return s.pushAliasesAround(variable)
}

// pushAliasesJoined gives the aliases that lead anywhere from what a key starts with, or all
// aliases where those are many.
func (s *scope) pushAliasesJoined(key string) []objectAlias {
	if s.vars.manyPaths() {
		if edges, all := s.pushAliasesThrough([]string{aliasRoot(key)}, token.TextNone, s.vars.count(markedVariable)); all {
			return edges
		}
	}
	return s.pushAliases()
}

// aliasRoot gives the variable that a side of an alias is of, or the side where it starts
// with something else.
func aliasRoot(side string) string {
	if root, rest := splitLabel(side); root != token.TextNone && (rest == token.TextNone || within(rest)) {
		return root
	}
	return side
}

// pushAliasesThrough gives the aliases that some variables lead to through any aliases, or of
// those the ones that name the last variable, beyond which it does not go. It does not give
// all that there are where it has more to look at than a limit, or many variables.
func (s *scope) pushAliasesThrough(from []string, last string, limit int) ([]objectAlias, bool) {
	mark := len(s.aliases.edges)
	some := func() ([]objectAlias, bool) {
		s.aliases.edges = s.aliases.edges[:mark]
		return nil, false
	}
	var rootBuf [scannedPaths]string
	roots := append(rootBuf[:0], from...)
	for i := 0; i < len(roots); i++ {
		if roots[i] == last {
			continue
		}
		place, ok := s.vars.placeRead(roots[i])
		if limit -= int(s.vars.names.marks.of(place).size); !ok || limit < 0 || len(roots) > scannedPaths {
			return some()
		}
		kept := len(s.aliases.edges)
		for _, e := range s.pushAliasesAround(roots[i]) {
			side, other := aliasRoot(e.side), aliasRoot(e.other)
			if last == token.TextNone || side == last || other == last {
				s.aliases.edges[kept] = e
				kept++
			}
			for _, root := range [...]string{side, other} {
				if slices.Contains(roots, root) {
					continue
				}
				if len(roots) >= scannedPaths {
					return some()
				}
				roots = append(roots, root)
			}
		}
		s.aliases.edges = s.aliases.edges[:kept]
	}
	return s.orderAliases(mark), true
}

// pushAliasesTaken gives the aliases that lead from variables to each other, or from the
// properties of them, also through variables that are not among them. Of one with many aliases
// it asks for those to the variables and properties alone.
func (a *Analyzer) pushAliasesTaken(s *scope, taken, properties []string) []objectAlias {
	if !s.vars.manyPaths() {
		return s.pushAliases()
	}
	mark := len(s.aliases.edges)
	asked := len(taken) * (len(properties) + 1) * (len(properties) + 1)
	var rootBuf [scannedPaths]string
	roots := append(rootBuf[:0], taken...)
	for i := 0; i < len(roots); i++ {
		place, ok := s.vars.placeRead(roots[i])
		if !ok || len(roots) > len(taken)+scannedPaths {
			s.aliases.edges = s.aliases.edges[:mark]
			return s.pushAliases()
		}
		from := len(s.aliases.edges)
		if int(s.vars.names.marks.of(place).size) > max(asked, scannedPaths) {
			a.pushAliasesBetween(s, roots[i], taken, properties)
		} else {
			s.pushAliasesAround(roots[i])
		}
		for _, e := range s.aliases.edges[from:] {
			for _, side := range [...]string{e.side, e.other} {
				if root := aliasRoot(side); !slices.Contains(roots, root) {
					roots = append(roots, root)
				}
			}
		}
	}
	return s.orderAliases(mark)
}

// pushAliasesBetween gives the aliases of a variable or a property of it to some variables or
// a property of those.
func (a *Analyzer) pushAliasesBetween(s *scope, variable string, others, properties []string) {
	for own := -1; own < len(properties); own++ {
		for _, other := range others {
			for its := -1; its < len(properties); its++ {
				x, y := variable, other
				if own >= 0 {
					x = s.arena.Text(x, pathSeparator, properties[own])
				}
				if its >= 0 {
					y = s.arena.Text(y, pathSeparator, properties[its])
				}
				a.keyBuf = appendAlias(a.keyBuf[:0], x, y)
				if at := s.findKey(a.keyBuf); at >= 0 {
					s.pushAlias(at, s.vars.at(at))
				}
			}
		}
	}
}

// orderAliases puts the aliases from a mark on in the order they are held, each once.
func (s *scope) orderAliases(mark int) []objectAlias {
	edges := s.aliases.edges[mark:]
	slices.SortFunc(edges, func(x, y objectAlias) int { return x.at - y.at })
	edges = slices.CompactFunc(edges, func(x, y objectAlias) bool { return x.at == y.at })
	s.aliases.edges = s.aliases.edges[:mark+len(edges)]
	return edges
}

func (s *scope) popAliases(edges []objectAlias) { s.aliases.edges = popped(s.aliases.edges, edges) }

func aliasTrustOf(v variable) aliasTrust {
	return aliasTrust{certain: !v.maybe, partly: v.partly, apart: v.untracked}
}

func (s *scope) linkObjects(x, y string, trust aliasTrust) {
	if x == y {
		return
	}
	if x > y {
		x, y = y, x
	}
	name := s.arena.Text(objectAliasPrefix, token.TextVariablePrefix, x, objectAliasSeparator, token.TextVariablePrefix, y)
	s.put(variable{name: name, path: true, maybe: !trust.certain, partly: trust.partly, untracked: trust.apart})
}

func (s *scope) closeLinks(other *scope) {
	var ownBuf [aliasBuffer]objectAlias
	own := ownBuf[:0]
	mark := len(s.aliases.edges)
	for at, v := range s.vars.apartAs(&other.vars, markedVariable) {
		s.pushAlias(at, v)
	}
	edges := s.aliases.edges[mark:]
	for _, e := range edges {
		if !e.doubtful() && other.find(e.name) < 0 {
			own = append(own, e)
		}
	}
	s.popAliases(edges)
	for i := 1; i < len(own) && i < closedLinkLimit; i++ {
		for _, e := range own[:i] {
			for _, side := range [...]string{e.side, e.other} {
				x, _ := e.across(side)
				y, joins := own[i].across(side)
				if !joins || x == y || slices.ContainsFunc(own, func(o objectAlias) bool { met, ok := o.across(x); return ok && met == y }) {
					continue
				}
				trust := e.through(own[i].aliasTrust)
				s.linkObjects(x, y, trust)
				own = append(own, objectAlias{side: x, other: y, aliasTrust: trust})
			}
		}
	}
}

func splitPropertyPath(key string) (string, string, bool) {
	i := strings.LastIndex(key, pathSeparator)
	if i <= 0 {
		return token.TextNone, token.TextNone, false
	}
	name := key[i+len(pathSeparator):]
	if name == token.TextNone {
		return token.TextNone, token.TextNone, false
	}
	for j := range len(name) {
		if !lexer.IsLabelChar(name[j]) {
			return token.TextNone, token.TextNone, false
		}
	}
	return key[:i], name, true
}

func fetchedFrom(key, object string) (string, bool) {
	for from, ok := key, true; ok; from, _, ok = splitPropertyPath(from) {
		if from == object {
			return key[len(object):], true
		}
	}
	return token.TextNone, false
}

func (o aliasedObject) joins(object, names string) bool {
	return len(o.key) == len(object)+len(names) && o.key[:len(object)] == object && o.key[len(object):] == names
}

// goesRound tells whether a name leads back to its object once more than another one does,
// as names of an object that holds itself do without end.
func goesRound(class []aliasedObject, object, names string) bool {
	within := func(c aliasedObject) bool {
		inner, beneath := strings.CutPrefix(c.key, object)
		return readsThrough(object, c.key) || beneath && readsThrough(names, inner)
	}
	return slices.ContainsFunc(class, func(c aliasedObject) bool {
		return within(c) && slices.ContainsFunc(class, func(outer aliasedObject) bool { return outer.key != c.key && readsThrough(c.key, outer.key) })
	})
}

func (s *scope) pushAliasClass(key string, edges []objectAlias) []aliasedObject {
	return s.pushAliasClassUntil(key, edges, func(string) bool { return false })
}

func (s *scope) pushAliasClassUntil(key string, edges []objectAlias, last func(key string) bool) []aliasedObject {
	class, all := s.pushSomeNames(key, edges, last)
	if !all {
		s.anyObjectWritten()
	}
	return class
}

// pushSomeNames gives the names of an object, and whether these are all: it follows no more
// than a few.
func (s *scope) pushSomeNames(key string, edges []objectAlias, last func(key string) bool) (class []aliasedObject, all bool) {
	mark := len(s.aliases.classes)
	s.aliases.classes = append(s.aliases.classes, aliasedObject{key: key, certain: true})
	for i := mark; i < len(s.aliases.classes); i++ {
		member := s.aliases.classes[i]
		for prefix := member.key; ; {
			names := member.key[len(prefix):]
			for _, e := range edges {
				other, ok := e.across(prefix)
				if !ok {
					continue
				}
				class := s.aliases.classes[mark:]
				if slices.ContainsFunc(class, func(c aliasedObject) bool { return c.joins(other, names) }) || names != token.TextNone && goesRound(class, other, names) {
					continue
				}
				if len(class) >= objectAliasClassLimit {
					return class, false
				}
				joined := aliasedObject{key: s.arena.Text(other, names), aliasTrust: member.through(e.aliasTrust)}
				s.aliases.classes = append(s.aliases.classes, joined)
				if last(joined.key) {
					return s.aliases.classes[mark:], true
				}
			}
			outer, _, ok := splitPropertyPath(prefix)
			if !ok {
				break
			}
			prefix = outer
		}
	}
	return s.aliases.classes[mark:], true
}

// anyObjectWritten forgets what the properties of all objects hold, for a write to one
// with more names than are followed.
func (s *scope) anyObjectWritten() {
	s.forgetWhere(readsMember)
	s.propertiesWritten(readsMember)
}

func (s *scope) pushAliasesOf(key string) []aliasedObject {
	edges := s.pushAliasesJoined(key)
	class := s.pushAliasClass(key, edges)
	s.popAliases(edges)
	return class
}

// memberHeld gives what is known of a property of an object by any name that is certain to
// be of the same object.
func (a *Analyzer) memberHeld(object ast.Expr, property string, s *scope) (types.Type, bool) {
	if s.vars.count(pathVariable) == 0 {
		return types.Type{}, false
	}
	base, ok := a.objectPath(object)
	if !ok {
		return types.Type{}, false
	}
	a.keyBuf = appendMember(a.keyBuf[:0], base, token.TextNone, property)
	at := s.findKey(a.keyBuf)
	if at < 0 || s.vars.at(at).maybe {
		if at = a.sameMember(base, property, s); at == missing {
			return types.Type{}, false
		}
	}
	return a.heldAt(s.vars.at(at).name, s)
}

func appendMember(to []byte, object, names, property string) []byte {
	return append(append(append(append(to, object...), names...), pathSeparator...), property...)
}

// sameMember looks for a property of an object by the other names of the object, or among
// the paths that end with such a property. It looks at no more than a few of each, so that a
// read costs the same however many names there are.
func (a *Analyzer) sameMember(base, property string, s *scope) int {
	if s.vars.count(markedVariable) == 0 {
		return missing
	}
	if place, ok := s.vars.placeRead(base[:labelEnd(base, 0)]); ok {
		names := s.vars.names
		ending := names.ending.of(names.properties.find(property))
		if ending.size == 0 {
			return missing
		}
		if ending.size <= names.marks.of(place).size {
			for at, v := range s.vars.listed(&names.ending, ending) {
				object, _, _ := splitPropertyPath(v.name)
				if v.path && !v.maybe && a.surelySame(object, base, s) {
					return at
				}
			}
		}
	}
	return a.memberByLinks(base, property, s)
}

// objectBehind is the object that some names read of another one.
type objectBehind struct{ object, names string }

// memberByLinks looks for a property of an object by the names that links lead to one after
// another, of which it looks at a few in all.
func (a *Analyzer) memberByLinks(base, property string, s *scope) int {
	var queueBuf [scannedPaths]objectBehind
	queue := queueBuf[:0]
	for object, more := base, true; more && len(queue) < cap(queue); object, _, more = splitPropertyPath(object) {
		queue = append(queue, objectBehind{object, base[len(object):]})
	}
	for i, left := 0, scannedPaths; i < len(queue) && left > 0; i++ {
		from := queue[i]
		edges := s.pushFewAliases(from.object)
		s.popAliases(edges)
		for _, e := range edges {
			other, ok := e.across(from.object)
			if !ok {
				continue
			}
			if left--; left < 0 {
				break
			}
			to := objectBehind{other, from.names}
			if !e.certain || e.doubtful() || slices.Contains(queue, to) {
				continue
			}
			a.keyBuf = appendMember(a.keyBuf[:0], to.object, to.names, property)
			if held := s.findKey(a.keyBuf); held >= 0 && !s.vars.at(held).maybe {
				return held
			}
			for object, more := other, true; more && len(queue) < cap(queue); object, _, more = splitPropertyPath(object) {
				if object == other || from.names == token.TextNone {
					queue = append(queue, objectBehind{object, other[len(object):] + from.names})
				}
			}
		}
	}
	return missing
}

// pushFewAliases gives the last few aliases that name what a key reads.
func (s *scope) pushFewAliases(key string) []objectAlias {
	mark := len(s.aliases.edges)
	if place, ok := s.vars.placeRead(key); ok {
		for at, v := range s.vars.listed(&s.vars.names.marks, s.vars.names.marks.of(place)) {
			s.pushAlias(at, v)
		}
	} else {
		for at, v := range s.vars.of(markedVariable) {
			s.pushAlias(at, v)
		}
	}
	return s.aliases.edges[mark:]
}

// surelySame tells whether two paths are of one object, as they or what the same names are
// read of are linked.
func (a *Analyzer) surelySame(x, y string, s *scope) bool {
	for {
		a.keyBuf = appendAlias(a.keyBuf[:0], x, y)
		if at := s.findKey(a.keyBuf); at >= 0 {
			if trust := aliasTrustOf(*s.vars.at(at)); trust.certain && !trust.doubtful() {
				return true
			}
		}
		outerX, nameX, ok := splitPropertyPath(x)
		outerY, nameY, beneath := splitPropertyPath(y)
		if !ok || !beneath || nameX != nameY {
			return false
		}
		x, y = outerX, outerY
	}
}

// appendAlias appends the key of the link between two names, which is the same for either
// order of them.
func appendAlias(to []byte, x, y string) []byte {
	if x > y {
		x, y = y, x
	}
	to = append(append(append(to, objectAliasPrefix...), token.TextVariablePrefix...), x...)
	return append(append(append(to, objectAliasSeparator...), token.TextVariablePrefix...), y...)
}

func (s *scope) popAliasClass(class []aliasedObject) {
	s.aliases.classes = popped(s.aliases.classes, class)
}

// pushHeldObjects gives the names of an object, and those of all objects that its properties
// lead to. The names of each object are followed once, whichever of them it is held by.
func (s *scope) pushHeldObjects(key string, edges []objectAlias) []string {
	var queueBuf [aliasBuffer]string
	mark := len(s.aliases.keys)
	followed := func(key string) bool { return slices.Contains(s.aliases.keys[mark:], key) }
	for queue := append(queueBuf[:0], key); len(queue) > 0; queue = queue[1:] {
		if followed(queue[0]) {
			continue
		}
		s.aliases.followed++
		members := s.pushAliasClass(queue[0], edges)
		for _, m := range members {
			if !followed(m.key) {
				s.aliases.keys = append(s.aliases.keys, m.key)
			}
		}
		for _, e := range edges {
			for _, pair := range [...][2]string{{e.side, e.other}, {e.other, e.side}} {
				side, other := pair[0], pair[1]
				if !followed(other) && slices.ContainsFunc(members, func(m aliasedObject) bool { return heldIn(side, m.key) }) {
					queue = append(queue, other)
				}
			}
		}
		s.popAliasClass(members)
	}
	return s.aliases.keys[mark:]
}

func (s *scope) popKeys(keys []string) { s.aliases.keys = popped(s.aliases.keys, keys) }

func heldIn(key, object string) bool {
	names, ok := fetchedFrom(key, object)
	return ok && names != token.TextNone
}

type brokenAlias struct {
	side     string
	survivor aliasedObject
}

// reconnectObjects links what the changed keys were an alias of to one of them:
// to the last of those that serve alike, as code that assigns one after another
// comes to it last.
func (s *scope) reconnectObjects(edges []objectAlias, changed func(side string) bool) {
	var brokenBuf [aliasBuffer]brokenAlias
	broken := brokenBuf[:0]
	for _, e := range edges {
		if s.find(e.name) >= 0 {
			continue
		}
		side, survivor := e.side, e.other
		switch sideChanged, otherChanged := changed(side), changed(survivor); {
		case sideChanged == otherChanged:
			continue
		case otherChanged:
			side, survivor = survivor, side
		}
		broken = append(broken, brokenAlias{side: side, survivor: aliasedObject{key: survivor, aliasTrust: e.aliasTrust}})
	}
	for i, b := range broken {
		sameSide := func(other brokenAlias) bool { return other.side == b.side }
		if slices.ContainsFunc(broken[:i], sameSide) {
			continue
		}
		class := s.pushAliasClassUntil(b.side, edges, func(key string) bool { return !changed(key) })
		representative := class[len(class)-1]
		s.popAliasClass(class)
		if changed(representative.key) {
			continue
		}
		if representative.keepsTrust() {
			for _, other := range broken[i:] {
				if sameSide(other) && other.survivor.aliasTrust == representative.aliasTrust {
					representative = other.survivor
				}
			}
		}
		for _, other := range broken[i:] {
			if sameSide(other) {
				s.linkObjects(other.survivor.key, representative.key, other.survivor.through(representative.aliasTrust))
			}
		}
	}
}

func replacedBy(keys []string) func(side string) bool {
	return func(side string) bool {
		for from, ok := side, true; ok; from, _, ok = splitPropertyPath(from) {
			if slices.Contains(keys, from) {
				return true
			}
		}
		return false
	}
}

func (s *scope) replacing(key string, replace func()) {
	s.replacingAmong(s.pushAliasesAround(key), key, replace)
}

// replacingAmong replaces a key of which the edges are the aliases that matter, and gives
// those back.
func (s *scope) replacingAmong(edges []objectAlias, key string, replace func()) {
	replace()
	if len(edges) > 0 {
		s.reconnectObjects(edges, replacedBy([]string{key}))
	}
	s.popAliases(edges)
}

func (s *scope) writeObjectPath(key string, t valued, write func(key string, t valued)) {
	edges := s.pushAliasesJoined(key)
	object, name, property := splitPropertyPath(key)
	if property {
		s.forgetMethodResults(object)
		s.outdateProperty(object, name, t)
	}
	if len(edges) == 0 {
		write(key, t)
		return
	}
	mark := len(s.aliases.keys)
	s.aliases.keys = append(s.aliases.keys, key)
	if property {
		class := s.pushAliasClass(object, edges)
		for _, alias := range class[1:] {
			s.forgetMethodResults(alias.key)
			s.outdateProperty(alias.key, name, t)
			aliased := s.arena.Text(alias.key, pathSeparator, name)
			s.aliases.keys = append(s.aliases.keys, aliased)
			s.holderWritten(aliased)
			if held, ok := s.get(aliased); alias.certain && (ok && held.path && !held.maybe || s.refersInto(aliased)) {
				s.replacePath(aliased, t)
				s.doubtObject(aliased)
				continue
			}
			s.forgetPath(aliased)
		}
		s.popAliasClass(class)
	}
	write(key, t)
	written := s.aliases.keys[mark:]
	s.reconnectObjects(edges, replacedBy(written))
	s.popKeys(written)
	s.popAliases(edges)
}

// namedElsewhere tells whether another name may give the object that a path leads through.
func (s *scope) namedElsewhere(path string) bool {
	edges := s.pushAliasesJoined(path)
	s.popAliases(edges)
	return len(edges) > 0
}

// refersInto tells whether something refers to what a path holds or to something in it.
func (s *scope) refersInto(path string) bool {
	return s.references.live() > 0 && s.references.variable(s.vars.names.find(path)) != nil
}

func methodResult(rest string) bool {
	_, tail, ok := splitMember(rest)
	return ok && strings.HasPrefix(tail, token.TextLeftParen)
}

func (s *scope) mutateObject(key string, forgotten func(rest string) bool) {
	s.writeObject(key, token.TextNone, forgotten, valued{})
}

// writeObject forgets what forgotten tells of beneath an object. With a property that is
// among what reads it and what methods gave.
func (s *scope) writeObject(key, property string, forgotten func(rest string) bool, written valued) {
	edges := s.pushAliasesJoined(key)
	if s.holdsBinding(key, boundByForeach) {
		s.bind(key, boundByWrite)
	}
	forgotten = keepingMethodGuards(forgotten)
	s.forgetPaths(key, property, forgotten)
	s.slotsWrittenIn(key, forgotten)
	s.outdate(key, forgotten, written)
	if len(edges) == 0 {
		return
	}
	targets := s.pushHeldObjects(key, edges)
	for _, target := range targets[1:] {
		s.forgetPaths(target, property, forgotten)
		s.slotsWrittenIn(target, forgotten)
		s.outdate(target, forgotten, written)
	}
	s.reconnectObjects(edges, func(side string) bool {
		return slices.ContainsFunc(targets, func(t string) bool { return heldIn(side, t) })
	})
	s.popKeys(targets)
	s.popAliases(edges)
}

// mutateWhole forgets what is known beneath an object of which a method may have replaced
// anything. What a property held before it may still hold.
func (s *scope) mutateWhole(key string) {
	edges := s.pushAliasesAround(key)
	s.mutateObject(key, everyPath)
	for _, e := range edges {
		if s.find(e.name) < 0 && (heldIn(e.side, key) || heldIn(e.other, key)) {
			s.linkObjects(e.side, e.other, aliasTrust{partly: true})
		}
	}
	s.popAliases(edges)
}

func keepingMethodGuards(forgotten func(rest string) bool) func(rest string) bool {
	return func(rest string) bool { return !guardsMethodOf(rest) && forgotten(rest) }
}

func (a *Analyzer) linkObjectAlias(target, value ast.Expr, certain bool, s *scope) {
	v, ok := ast.As[ast.Variable](target)
	if !ok {
		return
	}
	name := ast.VariableName(a.src.Text, v)
	held, ok := s.get(name)
	if !ok || a.allOf(held.typ, a.cannotShare) {
		return
	}
	a.linkAssignedObject(name, value, certain, s)
}

// linkStoredObject links the objects that a property, an item or a literal array was
// given to the names they were given by.
func (a *Analyzer) linkStoredObject(target, value ast.Expr, held types.Type, certain bool, s *scope) {
	if value.Kind() != ast.KindArray && target.Kind() == ast.KindVariable || !a.anyOf(held, a.linksWithin) {
		return
	}
	if to, ok := a.objectHolder(target, s); ok && s.linksStored() {
		to.hooked = to.hooked || !certain
		a.linkStored(to, value, held, s)
		if !s.linksStored() {
			a.doubtProperties(s)
		}
	}
}

// filling keeps what the object of a target of ??= was known by where the target keeps it,
// and links it to the value where it may take that.
func (a *Analyzer) filling(as ast.Assign, held types.Type, taken bool, s *scope, write func()) {
	to, ok := a.objectHolder(as.Target(), s)
	if !ok {
		write()
		return
	}
	known := s.pushAliasesOf(to.key)
	write()
	for _, o := range known {
		if !readsThrough(o.key, to.key) {
			s.linkObjects(to.key, o.key, o.through(aliasTrust{certain: !taken, partly: taken}))
		}
	}
	s.popAliasClass(known)
	if taken {
		a.linkObjectAlias(as.Target(), as.Value(), false, s)
		a.linkStoredObject(as.Target(), as.Value(), held, false, s)
	}
}

// doubtProperties doubts what is known of the properties of all objects, as other names of
// them are not followed any more.
func (a *Analyzer) doubtProperties(s *scope) {
	if a.strict&StrictAliases != 0 {
		return
	}
	s.vars.undoubtedReading(token.TextNone, func(at int, _ *variable) {
		s.vars.doubt(at)
		a.flow.doubts = true
	})
}

// crowdedWritten doubts a property that is written where other names of its object may not
// be followed.
func (a *Analyzer) crowdedWritten(target ast.Expr, s *scope) {
	if a.strict&StrictAliases == 0 && target.Kind() == ast.KindPropertyFetch && !s.linksStored() {
		a.doubt(target, s)
	}
}

// linksWithin tells whether a type is one of an object or of a literal array with one.
func (a *Analyzer) linksWithin(held types.Type) bool {
	if held.Kind() != types.KindShape {
		return !a.cannotShare(held)
	}
	for item := range held.Elems() {
		if a.anyOf(item.Value(), a.linksWithin) {
			return true
		}
	}
	return false
}

// linksStored tells whether another name through a property or an item is followed.
// Every write to an object looks at all of them.
func (s *scope) linksStored() bool { return s.vars.count(markedVariable) < storedLinkLimit }

func (a *Analyzer) linkStored(to objectHolder, value ast.Expr, held types.Type, s *scope) {
	if !s.linksStored() {
		return
	}
	array, ok := ast.As[ast.Array](value)
	if !ok {
		a.linkAssignedObject(to.key, value, !to.hooked, s)
		return
	}
	if held.Kind() != types.KindShape || held.Unsealed() || held.Len() != array.Items().Len() {
		return
	}
	at := 0
	eachItem(array.Items(), func(item ast.ArrayItem, position int) {
		stored := held.At(at).Value()
		at++
		if key := s.itemKey(to.key, item, position, a.src.Text); namesOne(key) && !item.ByRef() && a.anyOf(stored, a.linksWithin) {
			a.linkStored(objectHolder{key: key, hooked: to.hooked}, item.Value(), stored, s)
		}
	})
}

func (a *Analyzer) linkAssignedObject(name string, value ast.Expr, certain bool, s *scope) {
	eachCarried(value, certain, func(value ast.Expr, certain bool) {
		if a.fluent.certain && a.fluent.call == value {
			s.linkObjects(name, a.fluent.object, aliasTrust{certain: certain, partly: !certain})
			return
		}
		if key, ok := a.stateKey(value); ok && readsThrough(key, name) {
			s.bind(name, boundUntraced)
			return
		}
		if held, ok := a.objectHolder(value, s); ok {
			s.linkObjects(name, held.key, aliasTrust{certain: certain && !held.hooked, partly: !certain})
		}
	})
}

// eachCarried gives the expressions whose object a value may be, and whether it is that
// one for certain: an assignment gives what its target holds then, and a clone is an
// object of its own.
func eachCarried(value ast.Expr, certain bool, visit func(from ast.Expr, certain bool)) {
	switch value.Kind() {
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](value)
		if as.Target().Kind() == ast.KindArrayDimFetch {
			eachCarried(as.Value(), false, visit)
			return
		}
		eachCarried(as.Target(), certain, visit)
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](value)
		then := t.Then()
		if then.IsNil() {
			then = t.Cond()
		}
		eachCarried(then, false, visit)
		eachCarried(t.Else(), false, visit)
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](value)
		if b.Op() != token.Coalesce {
			visit(value, certain)
			return
		}
		eachCarried(b.Left(), false, visit)
		eachCarried(b.Right(), false, visit)
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](value).Arms().All() {
			eachCarried(arm.Body(), false, visit)
		}
	case ast.KindCast:
		c := ast.Narrow[ast.Cast](value)
		if c.Token() != token.ObjectCast {
			visit(value, certain)
			return
		}
		eachCarried(c.Operand(), certain, visit)
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](value)
		if u.Op() != token.At {
			visit(value, certain)
			return
		}
		eachCarried(u.Operand(), certain, visit)
	default:
		visit(value, certain)
	}
}

// readsThrough tells whether a key names what another one holds, or something in it.
func readsThrough(key, name string) bool {
	rest, ok := strings.CutPrefix(key, name)
	return ok && (rest == token.TextNone || !lexer.IsLabelChar(rest[0]))
}

type objectHolder struct {
	key    string
	hooked bool
}

func (a *Analyzer) objectHolder(e ast.Expr, s *scope) (objectHolder, bool) {
	switch e.Kind() {
	case ast.KindVariable:
		name := ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e))
		return objectHolder{key: name}, true
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](e)
		name, ok := codex.PropertyName(p, a.src.Text)
		if !ok || p.Nullsafe() {
			break
		}
		held, ok := a.objectHolder(p.Object(), s)
		if !ok {
			break
		}
		a.quiet++
		holder := a.expr(p.Object(), s)
		a.quiet--
		if a.allProperties(holder, name, func(m codex.Member) bool { return m.Origin() == codex.Declared }) {
			held.key = s.arena.Text(held.key, pathSeparator, name)
			held.hooked = held.hooked || !a.allProperties(holder, name, func(m codex.Member) bool { return m.Stated()&(codex.GetHook|codex.SetHook) == 0 })
			return held, true
		}
	case ast.KindStaticPropertyFetch:
		if key, ok := a.pathOf(e); ok && !strings.Contains(key, objectAliasSeparator) {
			return objectHolder{key: key, hooked: true}, true
		}
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](e)
		if !s.linksStored() || d.Dim().IsNil() || d.Dim().Kind() != ast.KindLiteral {
			break
		}
		held, ok := a.objectHolder(d.Array(), s)
		if !ok {
			break
		}
		if array, known := s.get(held.key); !known || !a.allOf(array.typ, isArray) {
			break
		}
		held.key = s.arena.Text(held.key, dimOpen, d.Dim().Span().Text(a.src.Text), dimClose)
		return held, true
	}
	return objectHolder{}, false
}

func (a *Analyzer) allProperties(holder types.Type, name string, holds func(codex.Member) bool) bool {
	return holder.NumAtoms() > 0 && a.allOf(holder, func(atom types.Type) bool {
		if atom.Kind() != types.KindNamed {
			return false
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			return false
		}
		look, ok := a.reachedOn(k, name, codex.Class.Property).Property(name)
		return ok && holds(look.Member())
	})
}

func (a *Analyzer) cannotShare(t types.Type) bool {
	return cannotHoldObject(t) && (!a.followsResources() || !isResource(t))
}

func cannotHoldObject(t types.Type) bool {
	switch t.Kind() {
	case types.KindNull, types.KindResource, types.KindNever, types.KindVoid, types.KindScalar, types.KindNumeric, types.KindArrayKey:
		return true
	}
	return isScalar(t) || isArray(t) || isIntersection(t) && anyPart(t, cannotHoldObject)
}
