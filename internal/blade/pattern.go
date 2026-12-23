package blade

import (
	"bytes"
	"math"
	"slices"
	"sync"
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

func (s byteSet) meets(other byteSet) bool {
	for lane := range s {
		if s[lane]&other[lane] != 0 {
			return true
		}
	}
	return false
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

type continuation int

const accepting continuation = 0

type node interface {
	match(m *matcher, at int, next continuation) (bool, error)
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
	start    byteSet
	starts   bool
}

type runNode struct {
	set      byteSet
	min, max int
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

func seq(nodes ...node) node {
	for index, inner := range nodes[:len(nodes)-1] {
		if run, ok := runOf(inner); ok && run.settles(nodes[index+1:]) {
			nodes[index] = run
		}
	}
	return seqNode(nodes)
}

func runOf(n node) (runNode, bool) {
	repeated, ok := n.(*repeatNode)
	if !ok || repeated.greed != greedy {
		return runNode{}, false
	}
	set, ok := repeated.inner.(classNode)
	return runNode{set: byteSet(set), min: repeated.min, max: repeated.max}, ok
}

func (n runNode) settles(rest seqNode) bool {
	next, nullable, known := rest.firstSet()
	return known && !nullable && !n.set.meets(next)
}

func alt(nodes ...node) node { return altNode(nodes) }

func group(index int, inner node) node { return groupNode{index: index, inner: inner} }

func atomic(inner node) node {
	if run, ok := runOf(inner); ok {
		return run
	}
	return atomicNode{inner: inner}
}

func notAhead(inner node) node { return aheadNode{polarity: negative, inner: inner} }

func behind(set byteSet) node { return behindNode{polarity: positive, set: set} }

func notBehind(set byteSet) node { return behindNode{polarity: negative, set: set} }

func recurse(index int) node { return recurseNode(index) }

func anchor(kind anchorKind) node { return anchorNode(kind) }

func repeat(inner node, low, high int, kind greed) node {
	set, nullable, known := inner.firstSet()
	return &repeatNode{inner: inner, min: low, max: high, greed: kind, start: set, starts: known && !nullable}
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
	prefix   []byte
	first    byteSet
	hasFirst bool
	matchers sync.Pool
}

func newPattern(root node) *pattern {
	set, nullable, known := root.firstSet()
	p := &pattern{root: root, groups: root.collect(nil), prefix: prefixOf(root), first: set, hasFirst: known && !nullable}
	p.matchers.New = func() any {
		return &matcher{groups: p.groups, found: make(captures, max(len(p.groups), 1)), frames: []frame{{resumes: accept}}}
	}
	return p
}

func prefixOf(n node) []byte {
	switch n := n.(type) {
	case literalNode:
		return n
	case groupNode:
		return prefixOf(n.inner)
	case atomicNode:
		return prefixOf(n.inner)
	case *repeatNode:
		if n.min > 0 {
			return prefixOf(n.inner)
		}
	case seqNode:
		for _, inner := range n {
			if !zeroWidth(inner) {
				return prefixOf(inner)
			}
		}
	}
	return nil
}

func zeroWidth(n node) bool {
	switch n.(type) {
	case aheadNode, behindNode, anchorNode:
		return true
	}
	return false
}

func (p *pattern) candidate(haystack []byte, from int) (int, bool) {
	offset := 0
	switch {
	case len(p.prefix) > 0:
		offset = bytes.Index(haystack[from:], p.prefix)
	case p.hasFirst:
		offset = slices.IndexFunc(haystack[from:], p.first.has)
	}
	return from + offset, offset >= 0
}

func (p *pattern) matcher(haystack []byte) *matcher {
	m := p.matchers.Get().(*matcher)
	m.haystack = haystack
	return m
}

func (p *pattern) release(m *matcher) {
	m.haystack = nil
	p.matchers.Put(m)
}

func (m *matcher) search(p *pattern, at int) (bool, error) {
	for start := at; start <= len(m.haystack); start++ {
		candidate, ok := p.candidate(m.haystack, start)
		if !ok {
			return false, nil
		}
		start, m.budget = candidate, backtrackingBudget
		clear(m.found)
		m.frames, m.saved = m.frames[:1], m.saved[:0]
		matched, err := m.run(p.root, start, accepting)
		if err != nil {
			return false, err
		}
		if matched {
			m.found[0] = span{start: start, end: m.end, set: true}
			return true, nil
		}
	}
	return false, nil
}

func (p *pattern) find(haystack []byte) (captures, bool, error) {
	m := p.matcher(haystack)
	defer p.release(m)
	matched, err := m.search(p, 0)
	if err != nil || !matched {
		return nil, false, err
	}
	return slices.Clone(m.found), true, nil
}

func (p *pattern) isMatch(haystack []byte) (bool, error) {
	m := p.matcher(haystack)
	defer p.release(m)
	return m.search(p, 0)
}

func (p *pattern) all(haystack []byte) ([]captures, error) {
	start, ok := p.candidate(haystack, 0)
	if !ok {
		return nil, nil
	}
	m := p.matcher(haystack)
	defer p.release(m)
	var spans captures
	for {
		matched, err := m.search(p, start)
		if err != nil {
			return nil, err
		}
		if !matched {
			break
		}
		spans = append(spans, m.found...)
		wholeStart, wholeEnd := m.found.whole()
		start = wholeEnd
		if wholeStart == wholeEnd {
			start++
		}
	}
	return slices.Collect(slices.Chunk(spans, len(m.found))), nil
}

func (p *pattern) replace(value text, replacement func(captures) (text, error)) (text, error) {
	matches, err := p.all(value.bytes)
	if err != nil {
		return text{}, err
	}
	if len(matches) == 0 {
		return value.clip(), nil
	}
	pieces := make([]text, 0, 2*len(matches)+1)
	copied := 0
	for _, found := range matches {
		start, end := found.whole()
		piece, err := replacement(found)
		if err != nil {
			return text{}, err
		}
		pieces = append(pieces, value.slice(copied, start), piece)
		copied = end
	}
	return concat(append(pieces, value.from(copied))...), nil
}

func (n literalNode) collect(groups []node) []node { return groups }
func (n foldedNode) collect(groups []node) []node  { return groups }
func (n classNode) collect(groups []node) []node   { return groups }
func (n runNode) collect(groups []node) []node     { return groups }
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

func (n *repeatNode) collect(groups []node) []node { return n.inner.collect(groups) }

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

func (n *repeatNode) firstSet() (byteSet, bool, bool) {
	set, nullable, known := n.inner.firstSet()
	return set, nullable || n.min == 0, known
}

func (n runNode) firstSet() (byteSet, bool, bool)    { return n.set, n.min == 0, true }
func (n groupNode) firstSet() (byteSet, bool, bool)  { return n.inner.firstSet() }
func (n atomicNode) firstSet() (byteSet, bool, bool) { return n.inner.firstSet() }
func (n aheadNode) firstSet() (byteSet, bool, bool)  { return byteSet{}, true, true }
func (n behindNode) firstSet() (byteSet, bool, bool) { return byteSet{}, true, true }
func (n anchorNode) firstSet() (byteSet, bool, bool) { return byteSet{}, true, true }
func (n recurseNode) firstSet() (byteSet, bool, bool) {
	return byteSet{}, false, false
}

type resumption uint8

const (
	accept resumption = iota
	continueSequence
	closeGroup
	repeatAgain
)

// frame is what remains to be matched once a node has matched. A frame refers
// to the one after it by its position on the matcher's stack.
type frame struct {
	resumes  resumption
	rest     seqNode
	repeated *repeatNode
	count    int
	group    int
	at       int
	next     continuation
}

type matcher struct {
	haystack []byte
	groups   []node
	budget   uint64
	found    captures
	saved    captures
	frames   []frame
	end      int
}

func (m *matcher) then(n node, at int, after frame) (bool, error) {
	pushed := len(m.frames)
	m.frames = append(m.frames, after)
	matched, err := m.run(n, at, continuation(pushed))
	m.frames = m.frames[:pushed]
	return matched, err
}

func (m *matcher) resume(next continuation, end int) (bool, error) {
	f := m.frames[next]
	switch f.resumes {
	case continueSequence:
		return f.rest.match(m, end, f.next)
	case closeGroup:
		previous := m.found[f.group]
		m.found[f.group] = span{start: f.at, end: end, set: true}
		matched, err := m.resume(f.next, end)
		if !matched {
			m.found[f.group] = previous
		}
		return matched, err
	case repeatAgain:
		if end == f.at && f.count >= f.repeated.min {
			return false, nil
		}
		return m.repeat(f.repeated, f.count+1, end, f.next)
	case accept:
	}
	m.end = end
	return true, nil
}

func (m *matcher) save() int {
	mark := len(m.saved)
	m.saved = append(m.saved, m.found...)
	return mark
}

func (m *matcher) restore(mark int) { copy(m.found, m.saved[mark:]) }

func (m *matcher) discard(mark int) { m.saved = m.saved[:mark] }

func (m *matcher) tick() error {
	if m.budget == 0 {
		return ErrBacktracking
	}
	m.budget--
	return nil
}

func (m *matcher) run(n node, at int, next continuation) (bool, error) {
	if err := m.tick(); err != nil {
		return false, err
	}
	return n.match(m, at, next)
}

func (m *matcher) isWord(at int) bool {
	return at >= 0 && at < len(m.haystack) && isWordByte(m.haystack[at])
}

func (m *matcher) step(n node, at int) (end int, matched, single bool) {
	switch n := n.(type) {
	case literalNode:
		return at + len(n), bytes.HasPrefix(m.haystack[at:], n), true
	case foldedNode:
		end := at + len(n)
		return end, end <= len(m.haystack) && equalFoldASCII(m.haystack[at:end], n), true
	case classNode:
		return at + 1, at < len(m.haystack) && byteSet(n).has(m.haystack[at]), true
	case runNode:
		end := at
		for end < len(m.haystack) && end-at < n.max && n.set.has(m.haystack[end]) {
			end++
		}
		return end, end-at >= n.min, true
	case behindNode:
		return at, (at > 0 && n.set.has(m.haystack[at-1])) == (n.polarity == positive), true
	case anchorNode:
		return at, m.anchored(anchorKind(n), at), true
	}
	return at, false, false
}

func (m *matcher) single(n node, at int, next continuation) (bool, error) {
	end, matched, _ := m.step(n, at)
	if !matched {
		return false, nil
	}
	return m.resume(next, end)
}

func (n literalNode) match(m *matcher, at int, next continuation) (bool, error) {
	return m.single(n, at, next)
}

func (n foldedNode) match(m *matcher, at int, next continuation) (bool, error) {
	return m.single(n, at, next)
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

func (n classNode) match(m *matcher, at int, next continuation) (bool, error) {
	return m.single(n, at, next)
}

func (n runNode) match(m *matcher, at int, next continuation) (bool, error) {
	return m.single(n, at, next)
}

func (n seqNode) match(m *matcher, at int, next continuation) (bool, error) {
	for len(n) > 0 {
		end, matched, single := m.step(n[0], at)
		if !single {
			break
		}
		if err := m.tick(); err != nil || !matched {
			return false, err
		}
		at, n = end, n[1:]
	}
	switch len(n) {
	case 0:
		return m.resume(next, at)
	case 1:
		return m.run(n[0], at, next)
	}
	return m.then(n[0], at, frame{resumes: continueSequence, rest: n[1:], next: next})
}

func (n altNode) match(m *matcher, at int, next continuation) (bool, error) {
	for _, inner := range n {
		matched, err := m.run(inner, at, next)
		if err != nil || matched {
			return matched, err
		}
	}
	return false, nil
}

func (n groupNode) match(m *matcher, at int, next continuation) (bool, error) {
	return m.then(n.inner, at, frame{resumes: closeGroup, group: n.index, at: at, next: next})
}

func (n atomicNode) match(m *matcher, at int, next continuation) (bool, error) {
	before := m.save()
	defer m.discard(before)
	matched, err := m.run(n.inner, at, accepting)
	if err != nil || !matched {
		return false, err
	}
	matched, err = m.resume(next, m.end)
	if !matched {
		m.restore(before)
	}
	return matched, err
}

func (n aheadNode) match(m *matcher, at int, next continuation) (bool, error) {
	before := m.save()
	matched, err := m.run(n.inner, at, accepting)
	m.restore(before)
	m.discard(before)
	if err != nil || matched != (n.polarity == positive) {
		return false, err
	}
	return m.resume(next, at)
}

func (n behindNode) match(m *matcher, at int, next continuation) (bool, error) {
	return m.single(n, at, next)
}

func (n recurseNode) match(m *matcher, at int, next continuation) (bool, error) {
	if int(n) >= len(m.groups) || m.groups[n] == nil {
		return false, nil
	}
	return m.run(m.groups[n], at, next)
}

func (n anchorNode) match(m *matcher, at int, next continuation) (bool, error) {
	return m.single(n, at, next)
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

func (n *repeatNode) match(m *matcher, at int, next continuation) (bool, error) {
	set, isClass := n.inner.(classNode)
	switch {
	case n.greed == possessive:
		return m.possessive(n, at, next)
	case isClass:
		return m.repeatClass(byteSet(set), n, at, next)
	}
	return m.repeat(n, 0, at, next)
}

func (m *matcher) repeatClass(set byteSet, n *repeatNode, at int, next continuation) (bool, error) {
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
			matched, err := m.resume(next, at+count)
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
		matched, err := m.resume(next, at+count)
		if err != nil || matched {
			return matched, err
		}
	}
	return false, nil
}

func (m *matcher) possessive(n *repeatNode, at int, next continuation) (bool, error) {
	before := m.save()
	defer m.discard(before)
	position, count := at, 0
	for count < n.max {
		round := m.save()
		matched, err := m.run(n.inner, position, accepting)
		if err != nil {
			return false, err
		}
		stays := !matched || m.end == position
		if stays {
			m.restore(round)
		}
		m.discard(round)
		if stays {
			break
		}
		position = m.end
		count++
	}
	if count >= n.min {
		if matched, err := m.resume(next, position); err != nil || matched {
			return matched, err
		}
	}
	m.restore(before)
	return false, nil
}

func (n *repeatNode) reaches(haystack []byte, at int) bool {
	return !n.starts || at < len(haystack) && n.start.has(haystack[at])
}

func (m *matcher) repeat(n *repeatNode, count, at int, next continuation) (bool, error) {
	more := count < n.max && n.reaches(m.haystack, at)
	enough := count >= n.min
	if !more {
		if !enough {
			return false, nil
		}
		return m.resume(next, at)
	}
	again := frame{resumes: repeatAgain, repeated: n, count: count, at: at, next: next}
	if n.greed == lazy {
		if enough {
			matched, err := m.resume(next, at)
			if err != nil || matched {
				return matched, err
			}
		}
		return m.then(n.inner, at, again)
	}
	matched, err := m.then(n.inner, at, again)
	if err != nil || matched {
		return matched, err
	}
	if enough {
		return m.resume(next, at)
	}
	return false, nil
}
