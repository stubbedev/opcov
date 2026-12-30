package pcre

import (
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/token"
)

const (
	searchBudget = 1 << 18
	pivotBudget  = 1 << 14
	runBudget    = 1 << 21
	backLimit    = 1 << 15
	// givenUp is far more than PHP's pcre.backtrack_limit of a million, which the
	// JIT compiler counts more rarely.
	givenUp      = 1 << 30
	mostRounds   = 64
	triedPivots  = 8
	growthRounds = 4
	leastGrowth  = 8
	severalWays  = 2
	mostEnds     = 5

	preferredChars = "a0 -/!\n"
)

// Runaway is an input on which a pattern tries a number of ways that grows
// exponentially with Times: Start, then Repeated that many times, then End. PHP gives
// up on it, and preg_match() returns false.
type Runaway struct {
	Start, Repeated, End string
	Times                int
}

// Input is the whole input that Start, Repeated and End make.
func (r Runaway) Input() string { return r.Start + strings.Repeat(r.Repeated, r.Times) + r.End }

// Exponential builds an input on which the pattern backtracks exponentially, which it
// found by matching ever longer ones in the way PCRE does. That it finds none proves
// nothing: the search is bounded, and leaves out patterns with recursion, conditions,
// verbs or references by name.
func Exponential(pattern string) (Runaway, bool) {
	body, modifiers, err := Split(pattern)
	if err != nil {
		return Runaway{}, false
	}
	p := newParser(body, modifiers)
	defer p.release()
	root, err := p.pattern()
	if err != nil || !p.loopsAround() {
		return Runaway{}, false
	}
	compiled, ok := p.compile(root, modifiers)
	if !ok {
		return Runaway{}, false
	}
	s := newSearch(compiled)
	defer s.release()
	return s.runaway()
}

// loopsAround tells whether an unbounded repetition holds another choice, without which
// there is one way only to match a text.
func (p *parser) loopsAround() bool {
	return slices.ContainsFunc(p.nodes, func(n node) bool {
		return n.kind == kindQuantified && n.max == unbounded && p.chooses(n.children[0])
	})
}

func (p *parser) chooses(n int) bool {
	nd := p.nodes[n]
	switch nd.kind {
	case kindToken, kindClass, kindNegatedClass:
		return false
	case kindAlternation:
		return true
	case kindQuantified:
		if nd.min != nd.max {
			return true
		}
	}
	return slices.ContainsFunc(nd.children, p.chooses)
}

type step struct {
	to   int32
	ways uint8
}

// search looks for a character that a loop comes back to in two ways over one text.
type search struct {
	runner
	budget  int
	moves   int
	steps   map[int32][]step
	pending []int32
	visits  []uint8
	accepts map[int32]bool
}

const entry = -1

var searches = sync.Pool{New: func() any { return &search{steps: map[int32][]step{}, accepts: map[int32]bool{}} }}

func newSearch(p program) *search {
	s := searches.Get().(*search)
	s.program, s.budget, s.moves = p, searchBudget, runBudget
	s.visits = slices.Grow(s.visits[:0], len(p.code))[:len(p.code)]
	return s
}

func (s *search) release() {
	clear(s.steps)
	clear(s.accepts)
	s.program = program{}
	searches.Put(s)
}

// after gives the characters that can follow one, and in how many ways: one or several.
func (s *search) after(from int32) []step {
	if known, ok := s.steps[from]; ok {
		return known
	}
	clear(s.visits)
	var found []step
	s.pending = append(s.pending[:0], from+1)
	if from != entry {
		s.pending[0] = s.code[from].next
	}
	for len(s.pending) > 0 {
		pc := s.pending[len(s.pending)-1]
		s.pending = s.pending[:len(s.pending)-1]
		if s.visits[pc] == severalWays {
			continue
		}
		s.visits[pc]++
		s.budget--
		switch in := s.code[pc]; in.op {
		case opChar:
			if s.visits[pc] == 1 {
				found = append(found, step{to: pc})
			}
		case opMatch:
			s.accepts[from] = true
		case opRefuse:
		case opSplit:
			s.pending = append(s.pending, in.other, in.next)
		case opLook, opNever:
			s.pending = append(s.pending, in.other)
		default:
			s.pending = append(s.pending, in.next)
		}
	}
	for i := range found {
		found[i].ways = s.visits[found[i].to]
	}
	s.steps[from] = found
	return found
}

type pair struct {
	one, other int32
	apart      bool
}

type reached struct {
	from pair
	by   charSet
}

func (s *search) runaway() (Runaway, bool) {
	tried := 0
	for pc := range int32(len(s.code)) {
		if s.budget <= 0 || s.moves <= 0 || tried == triedPivots {
			break
		}
		if s.code[pc].op != opChar {
			continue
		}
		start, ok := s.path(entry, func(at int32) bool { return at == pc })
		if !ok {
			continue
		}
		repeated, ok := s.twoWays(pc)
		if !ok {
			continue
		}
		tried++
		finish, ok := s.path(pc, func(at int32) bool { s.after(at); return s.accepts[at] })
		if !ok {
			continue
		}
		if r, ok := s.explodes(Runaway{Start: start, Repeated: repeated}, finish); ok {
			return r, true
		}
	}
	return Runaway{}, false
}

// path gives a shortest text that leads from one character to another that is wanted.
func (s *search) path(from int32, wanted func(int32) bool) (string, bool) {
	before := map[int32]int32{from: from}
	queue := []int32{from}
	for i := 0; i < len(queue); i++ {
		at := queue[i]
		if wanted(at) {
			var text []byte
			for ; at != from; at = before[at] {
				text = append(text, pick(s.code[at].set))
			}
			slices.Reverse(text)
			return string(text), true
		}
		for _, next := range s.after(at) {
			if _, seen := before[next.to]; !seen && !s.code[next.to].set.empty() {
				before[next.to] = at
				queue = append(queue, next.to)
			}
		}
	}
	return token.TextNone, false
}

// twoWays gives a text over which the loop comes back to the character in two ways.
func (s *search) twoWays(pivot int32) (string, bool) {
	first, wanted := pair{one: pivot, other: pivot}, pair{one: pivot, other: pivot, apart: true}
	before := map[pair]reached{first: {}}
	queue := []pair{first}
	for i, spent := 0, 0; i < len(queue) && spent < pivotBudget; i++ {
		at := queue[i]
		for _, one := range s.after(at.one) {
			for _, other := range s.after(at.other) {
				spent++
				s.budget--
				by := s.code[one.to].set.and(s.code[other.to].set)
				if by.empty() {
					continue
				}
				next := pair{one: min(one.to, other.to), other: max(one.to, other.to)}
				next.apart = at.apart || one.to != other.to || at.one == at.other && one.ways > 1
				if _, seen := before[next]; seen {
					continue
				}
				before[next] = reached{from: at, by: by}
				if next == wanted {
					var text []byte
					for ; next != first; next = before[next].from {
						text = append(text, pick(before[next].by))
					}
					slices.Reverse(text)
					return string(text), true
				}
				queue = append(queue, next)
			}
		}
	}
	return token.TextNone, false
}

func pick(s charSet) byte {
	for _, c := range []byte(preferredChars) {
		if s.has(c) {
			return c
		}
	}
	best := byte(0)
	for c := range byte(asciiChars) {
		if s.has(c) {
			best = c
			if isGraph(c) {
				break
			}
		}
	}
	return best
}

// explodes ends the text in ways that may keep the pattern from matching.
func (s *search) explodes(r Runaway, finish string) (Runaway, bool) {
	ends := make([]string, 0, mostEnds)
	at, following := map[int32]bool{entry: true}, map[int32]bool{}
	for _, c := range []byte(r.Start + r.Repeated + r.Repeated) {
		s.follow(following, at, c)
		at, following = following, at
	}
	if stop, ok := s.stop(at); ok {
		ends = append(ends, stop+finish, finish+stop, stop)
	}
	if finish != token.TextNone {
		ends = append(ends, finish[:len(finish)-1])
	}
	for _, r.End = range append(ends, token.TextNone) {
		if !s.holdsRequired(r.Start + r.Repeated + r.End) {
			continue
		}
		if times, ok := s.grows(r); ok {
			r.Times = times
			return r, true
		}
	}
	return r, false
}

// follow fills in the characters of the pattern that may match the next of the text, given
// those that may have matched the one before.
func (s *search) follow(following, at map[int32]bool, c byte) {
	clear(following)
	for from := range at {
		for _, to := range s.after(from) {
			s.budget--
			if s.code[to.to].set.has(c) {
				following[to.to] = true
			}
		}
	}
}

// stop gives a text of one or two characters after which no way goes on.
func (s *search) stop(at map[int32]bool) (string, bool) {
	expected := s.expected(at)
	if refused := expected.not(); !refused.empty() {
		return string(rune(pick(refused))), true
	}
	following := map[int32]bool{}
	for c := range byte(asciiChars) {
		if s.budget <= 0 {
			break
		}
		s.follow(following, at, c)
		if refused := s.expected(following).not(); !refused.empty() {
			return string([]byte{c, pick(refused)}), true
		}
	}
	return token.TextNone, false
}

func (s *search) expected(at map[int32]bool) charSet {
	var following charSet
	for from := range at {
		for _, to := range s.after(from) {
			following = following.or(s.code[to.to].set)
		}
	}
	return following
}

// holdsRequired tells whether the text has the last character that every match needs.
// PCRE looks for it before it tries anything.
func (s *search) holdsRequired(text string) bool {
	for pc := int32(len(s.code)) - 1; pc >= 0 && s.budget > 0; pc-- {
		if in := s.code[pc]; in.op != opChar || !in.set.single() || !s.required(in.set) {
			continue
		}
		return strings.ContainsFunc(text[1:], func(r rune) bool { return s.code[pc].set.has(byte(r)) })
	}
	return true
}

// required tells whether no match can do without the characters.
func (s *search) required(chars charSet) bool {
	seen := map[int32]bool{entry: true}
	queue := []int32{entry}
	for i := 0; i < len(queue); i++ {
		next := s.after(queue[i])
		if s.accepts[queue[i]] {
			return false
		}
		s.budget -= len(next)
		for _, to := range next {
			if !seen[to.to] && s.code[to.to].set != chars {
				seen[to.to] = true
				queue = append(queue, to.to)
			}
		}
	}
	return true
}

// grows matches ever longer inputs, and gives how often to repeat the text for PHP to
// give up.
func (s *search) grows(r Runaway) (int, bool) {
	var backs [mostRounds + 1]int
	input := append(s.subject[:0], r.Start...)
	for r.Times = 1; r.Times <= mostRounds && s.moves > 0; r.Times++ {
		input = append(append(input, r.Repeated...), r.End...)
		how, count := s.run(input, backLimit)
		input = input[:len(input)-len(r.End)]
		s.moves -= s.moved
		if how == outcomeMatch {
			return 0, false
		}
		backs[r.Times] = count
		if how == outcomeFail {
			continue
		}
		early, late := backs[max(r.Times-growthRounds, 0)], backs[r.Times-1]
		if count < backLimit || early*leastGrowth > count || r.Times <= growthRounds {
			return 0, false
		}
		each := math.Log2(float64(late)/float64(early)) / (growthRounds - 1)
		return r.Times + int(math.Ceil(math.Log2(givenUp/backLimit)/each)), true
	}
	return 0, false
}
