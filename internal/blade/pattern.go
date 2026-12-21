package blade

import (
	"bytes"
	"math"
	"slices"
)

const backtrackingBudget = 20_000_000

type byteSet [4]uint64

func (s byteSet) with(character byte) byteSet {
	s[character>>6] |= 1 << (character & 63)
	return s
}

func (s byteSet) between(from, to byte) byteSet {
	for character := int(from); character <= int(to); character++ {
		s = s.with(byte(character))
	}
	return s
}

func setOf(characters string) byteSet {
	var set byteSet
	for index := range len(characters) {
		set = set.with(characters[index])
	}
	return set
}

func wordSet() byteSet {
	return byteSet{}.between('a', 'z').between('A', 'Z').between('0', '9').with('_')
}

func spaceSet() byteSet { return setOf(asciiWhitespace) }

func digitSet() byteSet { return byteSet{}.between('0', '9') }

func alphaSet() byteSet { return byteSet{}.between('a', 'z').between('A', 'Z') }

func (s byteSet) union(other byteSet) byteSet {
	for lane := range s {
		s[lane] |= other[lane]
	}
	return s
}

func (s byteSet) negate() byteSet {
	for lane := range s {
		s[lane] = ^s[lane]
	}
	return s
}

func (s byteSet) folded() byteSet {
	set := s
	for character := byte('a'); character <= 'z'; character++ {
		upper := upperASCII(character)
		if s.has(character) || s.has(upper) {
			set = set.with(character).with(upper)
		}
	}
	return set
}

func (s byteSet) has(character byte) bool { return s[character>>6]&(1<<(character&63)) != 0 }

type greed uint8

const (
	greedy greed = iota
	lazy
	possessive
)

type polarity uint8

const (
	positive polarity = iota
	negative
)

type anchorKind uint8

const (
	inputStart anchorKind = iota
	lineStart
	subjectEnd
	wordBoundary
	nonWordBoundary
)

type span struct {
	start, end int
	set        bool
}

type captures []span

func (c captures) clone() captures { return slices.Clone(c) }

func (c captures) rangeOf(index int) (int, int, bool) {
	if index >= len(c) || !c[index].set {
		return 0, 0, false
	}
	return c[index].start, c[index].end, true
}

func (c captures) whole() (int, int) {
	start, end, _ := c.rangeOf(0)
	return start, end
}

func (c captures) text(value text, index int) (text, bool) {
	start, end, ok := c.rangeOf(index)
	if !ok {
		return text{}, false
	}
	return value.slice(start, end), true
}

func (c captures) optional(value text, index int) *text {
	captured, ok := c.text(value, index)
	if !ok {
		return nil
	}
	return &captured
}

func (c captures) orEmpty(value text, index int) text {
	captured, _ := c.text(value, index)
	return captured
}

func (c captures) matched(index int) bool {
	start, end, ok := c.rangeOf(index)
	return ok && start != end
}

type continuation func(end int, found captures) (bool, error)

type node interface {
	match(m *matcher, at int, found captures, next continuation) (bool, error)
	firstSet() (set byteSet, nullable, known bool)
	collect(groups []node) []node
}

type literalNode []byte

type foldedNode []byte

type classNode byteSet

type seqNode []node

type altNode []node

type repeatNode struct {
	inner    node
	min, max int
	greed    greed
}

type groupNode struct {
	index int
	inner node
}

type atomicNode struct{ inner node }

type aheadNode struct {
	polarity polarity
	inner    node
}

type behindNode struct {
	polarity polarity
	set      byteSet
}

type recurseNode int

type anchorNode anchorKind

func lit(value string) node { return literalNode(value) }

func ilit(value string) node { return foldedNode(bytes.ToLower([]byte(value))) }

func class(set byteSet) node { return classNode(set) }

func oneOf(characters string) node { return classNode(setOf(characters)) }

func noneOf(characters string) node { return classNode(setOf(characters).negate()) }

func spaceClass() node { return classNode(spaceSet()) }

func wordClass() node { return classNode(wordSet()) }

func anyByte() node { return classNode(byteSet{}.negate()) }

func dot() node { return classNode(setOf("\n").negate()) }

func seq(nodes ...node) node { return seqNode(nodes) }

func alt(nodes ...node) node { return altNode(nodes) }

func group(index int, inner node) node { return groupNode{index: index, inner: inner} }

func atomic(inner node) node { return atomicNode{inner: inner} }

func notAhead(inner node) node { return aheadNode{polarity: negative, inner: inner} }

func behind(set byteSet) node { return behindNode{polarity: positive, set: set} }

func notBehind(set byteSet) node { return behindNode{polarity: negative, set: set} }

func recurse(index int) node { return recurseNode(index) }

func anchor(kind anchorKind) node { return anchorNode(kind) }

func repeat(inner node, low, high int, kind greed) node {
	return repeatNode{inner: inner, min: low, max: high, greed: kind}
}

func star(inner node) node { return repeat(inner, 0, math.MaxInt, greedy) }

func plus(inner node) node { return repeat(inner, 1, math.MaxInt, greedy) }

func opt(inner node) node { return repeat(inner, 0, 1, greedy) }

func lazyStar(inner node) node { return repeat(inner, 0, math.MaxInt, lazy) }

func lazyPlus(inner node) node { return repeat(inner, 1, math.MaxInt, lazy) }

func possessivePlus(inner node) node { return repeat(inner, 1, math.MaxInt, possessive) }

type pattern struct {
	root     node
	groups   []node
	first    byteSet
	hasFirst bool
}

func newPattern(root node) *pattern {
	set, nullable, known := root.firstSet()
	return &pattern{root: root, groups: root.collect(nil), first: set, hasFirst: known && !nullable}
}

func (p *pattern) at(haystack []byte, start int) (captures, bool, error) {
	engine := &matcher{haystack: haystack, groups: p.groups, budget: backtrackingBudget}
	var result captures
	initial := make(captures, max(len(p.groups), 1))
	matched, err := engine.run(p.root, start, initial, func(end int, found captures) (bool, error) {
		result = found.clone()
		result[0] = span{start: start, end: end, set: true}
		return true, nil
	})
	if err != nil || !matched {
		return nil, false, err
	}
	return result, true, nil
}

func (p *pattern) find(haystack []byte, from int) (captures, bool, error) {
	for start := from; start <= len(haystack); start++ {
		if p.hasFirst {
			offset := slices.IndexFunc(haystack[start:], p.first.has)
			if offset < 0 {
				return nil, false, nil
			}
			start += offset
		}
		found, ok, err := p.at(haystack, start)
		if err != nil || ok {
			return found, ok, err
		}
	}
	return nil, false, nil
}

func (p *pattern) isMatch(haystack []byte) (bool, error) {
	_, ok, err := p.find(haystack, 0)
	return ok, err
}

func (p *pattern) all(haystack []byte) ([]captures, error) {
	var found []captures
	start := 0
	for {
		matched, ok, err := p.find(haystack, start)
		if err != nil {
			return nil, err
		}
		if !ok {
			return found, nil
		}
		wholeStart, wholeEnd := matched.whole()
		start = wholeEnd
		if wholeStart == wholeEnd {
			start++
		}
		found = append(found, matched)
	}
}

func (p *pattern) replace(value text, replacement func(captures) (text, error)) (text, error) {
	matches, err := p.all(value.bytes)
	if err != nil {
		return text{}, err
	}
	var replaced text
	copied := 0
	for _, found := range matches {
		start, end := found.whole()
		replaced.push(value.slice(copied, start))
		piece, err := replacement(found)
		if err != nil {
			return text{}, err
		}
		replaced.push(piece)
		copied = end
	}
	replaced.push(value.from(copied))
	return replaced, nil
}

func (n literalNode) collect(groups []node) []node { return groups }
func (n foldedNode) collect(groups []node) []node  { return groups }
func (n classNode) collect(groups []node) []node   { return groups }
func (n recurseNode) collect(groups []node) []node { return groups }
func (n anchorNode) collect(groups []node) []node  { return groups }

func (n seqNode) collect(groups []node) []node { return collectAll(n, groups) }

func (n altNode) collect(groups []node) []node { return collectAll(n, groups) }

func collectAll(nodes []node, groups []node) []node {
	for _, inner := range nodes {
		groups = inner.collect(groups)
	}
	return groups
}

func (n repeatNode) collect(groups []node) []node { return n.inner.collect(groups) }

func (n groupNode) collect(groups []node) []node {
	if len(groups) <= n.index {
		groups = append(groups, make([]node, n.index+1-len(groups))...)
	}
	groups[n.index] = n.inner
	return n.inner.collect(groups)
}

func (n atomicNode) collect(groups []node) []node { return n.inner.collect(groups) }
func (n aheadNode) collect(groups []node) []node  { return n.inner.collect(groups) }
func (behindNode) collect(groups []node) []node   { return groups }

func (n literalNode) firstSet() (byteSet, bool, bool) {
	if len(n) == 0 {
		return byteSet{}, true, true
	}
	return byteSet{}.with(n[0]), false, true
}

func (n foldedNode) firstSet() (byteSet, bool, bool) {
	if len(n) == 0 {
		return byteSet{}, true, true
	}
	return byteSet{}.with(n[0]).folded(), false, true
}

func (n classNode) firstSet() (byteSet, bool, bool) { return byteSet(n), false, true }

func (n seqNode) firstSet() (byteSet, bool, bool) {
	var set byteSet
	for _, inner := range n {
		innerSet, nullable, known := inner.firstSet()
		if !known {
			return byteSet{}, false, false
		}
		set = set.union(innerSet)
		if !nullable {
			return set, false, true
		}
	}
	return set, true, true
}

func (n altNode) firstSet() (byteSet, bool, bool) {
	var set byteSet
	anyNullable := false
	for _, inner := range n {
		innerSet, nullable, known := inner.firstSet()
		if !known {
			return byteSet{}, false, false
		}
		set = set.union(innerSet)
		anyNullable = anyNullable || nullable
	}
	return set, anyNullable, true
}

func (n repeatNode) firstSet() (byteSet, bool, bool) {
	set, nullable, known := n.inner.firstSet()
	return set, nullable || n.min == 0, known
}

func (n groupNode) firstSet() (byteSet, bool, bool)  { return n.inner.firstSet() }
func (n atomicNode) firstSet() (byteSet, bool, bool) { return n.inner.firstSet() }
func (n aheadNode) firstSet() (byteSet, bool, bool)  { return byteSet{}, true, true }
func (n behindNode) firstSet() (byteSet, bool, bool) { return byteSet{}, true, true }
func (n anchorNode) firstSet() (byteSet, bool, bool) { return byteSet{}, true, true }
func (n recurseNode) firstSet() (byteSet, bool, bool) {
	return byteSet{}, false, false
}

type matcher struct {
	haystack []byte
	groups   []node
	budget   uint64
}

func (m *matcher) tick() error {
	if m.budget == 0 {
		return ErrBacktracking
	}
	m.budget--
	return nil
}

func (m *matcher) run(n node, at int, found captures, next continuation) (bool, error) {
	if err := m.tick(); err != nil {
		return false, err
	}
	return n.match(m, at, found, next)
}

func (m *matcher) isWord(at int) bool {
	return at >= 0 && at < len(m.haystack) && isWordByte(m.haystack[at])
}

func (n literalNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	if !bytes.HasPrefix(m.haystack[at:], n) {
		return false, nil
	}
	return next(at+len(n), found)
}

func (n foldedNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	end := at + len(n)
	if end > len(m.haystack) || !equalFoldASCII(m.haystack[at:end], n) {
		return false, nil
	}
	return next(end, found)
}

func equalFoldASCII(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if upperASCII(left[index]) != upperASCII(right[index]) {
			return false
		}
	}
	return true
}

func (n classNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	if at >= len(m.haystack) || !byteSet(n).has(m.haystack[at]) {
		return false, nil
	}
	return next(at+1, found)
}

func (n seqNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	if len(n) == 0 {
		return next(at, found)
	}
	rest := n[1:]
	return m.run(n[0], at, found, func(end int, inner captures) (bool, error) {
		return rest.match(m, end, inner, next)
	})
}

func (n altNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	for _, inner := range n {
		matched, err := m.run(inner, at, found, next)
		if err != nil || matched {
			return matched, err
		}
	}
	return false, nil
}

func (n groupNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	return m.run(n.inner, at, found, func(end int, inner captures) (bool, error) {
		previous := inner[n.index]
		inner[n.index] = span{start: at, end: end, set: true}
		matched, err := next(end, inner)
		if err != nil || matched {
			return matched, err
		}
		inner[n.index] = previous
		return false, nil
	})
}

type foundEnd struct {
	end   int
	found captures
}

func (m *matcher) first(n node, at int, found captures) (foundEnd, bool, error) {
	var result foundEnd
	matched, err := m.run(n, at, found.clone(), func(end int, inner captures) (bool, error) {
		result = foundEnd{end: end, found: inner.clone()}
		return true, nil
	})
	return result, matched, err
}

func (n atomicNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	result, matched, err := m.first(n.inner, at, found)
	if err != nil || !matched {
		return false, err
	}
	return next(result.end, result.found)
}

func (n aheadNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	_, matched, err := m.first(n.inner, at, found)
	if err != nil {
		return false, err
	}
	if matched != (n.polarity == positive) {
		return false, nil
	}
	return next(at, found)
}

func (n behindNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	matched := at > 0 && n.set.has(m.haystack[at-1])
	if matched != (n.polarity == positive) {
		return false, nil
	}
	return next(at, found)
}

func (n recurseNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	if int(n) >= len(m.groups) || m.groups[n] == nil {
		return false, nil
	}
	return m.run(m.groups[n], at, found, next)
}

func (n anchorNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	if !m.anchored(anchorKind(n), at) {
		return false, nil
	}
	return next(at, found)
}

func (m *matcher) anchored(kind anchorKind, at int) bool {
	length := len(m.haystack)
	switch kind {
	case inputStart:
		return at == 0
	case subjectEnd:
		return at == length || (at+1 == length && m.haystack[at] == '\n')
	case lineStart:
		return at == 0 || (at <= length && m.haystack[at-1] == '\n')
	case wordBoundary:
		return m.isWord(at-1) != m.isWord(at)
	case nonWordBoundary:
		return m.isWord(at-1) == m.isWord(at)
	}
	return false
}

func (n repeatNode) match(m *matcher, at int, found captures, next continuation) (bool, error) {
	set, isClass := n.inner.(classNode)
	switch {
	case n.greed == possessive:
		return m.possessive(n, at, found, next)
	case isClass:
		return m.repeatClass(byteSet(set), n, at, found, next)
	}
	return m.repeat(n, 0, at, found, next)
}

func (m *matcher) repeatClass(set byteSet, n repeatNode, at int, found captures, next continuation) (bool, error) {
	rest := m.haystack[at:]
	accepts := func(count int) bool { return count < len(rest) && set.has(rest[count]) }
	if n.greed == lazy {
		for count := range n.min {
			if !accepts(count) {
				return false, nil
			}
		}
		for count := n.min; ; count++ {
			if err := m.tick(); err != nil {
				return false, err
			}
			matched, err := next(at+count, found)
			if err != nil || matched {
				return matched, err
			}
			if count >= n.max || !accepts(count) {
				return false, nil
			}
		}
	}
	available := 0
	for available < n.max && accepts(available) {
		available++
	}
	if available < n.min {
		return false, nil
	}
	for count := available; count >= n.min; count-- {
		if err := m.tick(); err != nil {
			return false, err
		}
		matched, err := next(at+count, found)
		if err != nil || matched {
			return matched, err
		}
	}
	return false, nil
}

func (m *matcher) possessive(n repeatNode, at int, found captures, next continuation) (bool, error) {
	position, count, current := at, 0, found.clone()
	for count < n.max {
		result, matched, err := m.first(n.inner, position, current)
		if err != nil {
			return false, err
		}
		if !matched || result.end == position {
			break
		}
		position, current = result.end, result.found
		count++
	}
	if count < n.min {
		return false, nil
	}
	return next(position, current)
}

func (m *matcher) repeat(n repeatNode, count, at int, found captures, next continuation) (bool, error) {
	more := count < n.max
	enough := count >= n.min
	again := func(end int, inner captures) (bool, error) {
		if end == at && enough {
			return false, nil
		}
		return m.repeat(n, count+1, end, inner, next)
	}
	if n.greed == lazy {
		if enough {
			matched, err := next(at, found)
			if err != nil || matched {
				return matched, err
			}
		}
		if !more {
			return false, nil
		}
		return m.run(n.inner, at, found, again)
	}
	if more {
		matched, err := m.run(n.inner, at, found, again)
		if err != nil || matched {
			return matched, err
		}
	}
	if enough {
		return next(at, found)
	}
	return false, nil
}
