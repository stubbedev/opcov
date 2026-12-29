package analyzer

import "github.com/stubbedev/phpkit/types"

const (
	inferredNesting  = 8
	inferredReadings = 16
)

// inferenceChain is what one analyzer has asked for that is not made yet, each because
// the one before asks for it. Those that rest on each other are a group. The last group
// is solved first, as the others wait for it.
//
// All of a group start from nothing in the same round, and each reading sees what the
// others gave in the round before. What they give in the end so depends on no order.
type inferenceChain struct {
	awaits    *keptInference
	places    map[inferredKey]int
	members   []groupMember
	groups    []inferenceGroup
	due       []dueReading
	unwinding bool
}

// inferenceGroup is what lies between where it starts and where the next one does: of
// the members, and of the due readings, which are a heap.
type inferenceGroup struct {
	members int
	due     int
	last    int
}

// groupMember holds what an inference gave in the rounds that changed it, and who read
// that. It is closed once nothing is known of it.
type groupMember struct {
	key       inferredKey
	needed    neededInference
	values    []roundValue
	readers   []groupReader
	readings  int
	due       int
	strict    bool
	holdsBack bool
	closed    bool
}

type roundValue struct {
	round int
	gives *inference
}

type groupReader struct {
	member  int
	reading int
}

type dueReading struct {
	round  int
	member int
}

// groupReading is the reading of a member in a round. It is stopped when something else is
// to be made first. Lent tells that it saw what is not certain yet.
type groupReading struct {
	member  int
	round   int
	again   int
	nested  int
	strict  bool
	lent    bool
	stopped bool
}

// uncertain tells whether what the reading does not know may be known once others give more.
func (r *groupReading) uncertain() bool { return r != nil && r.lent && !r.strict }

func (m *groupMember) last() *inference {
	if len(m.values) == 0 {
		return unmadeInference
	}
	return m.values[len(m.values)-1].gives
}

// until gives what was known after a round, and the next round that changed it.
func (m *groupMember) until(round int) (gives *inference, next int) {
	gives = unmadeInference
	for _, v := range m.values {
		if v.round > round {
			return gives, v.round
		}
		gives = v.gives
	}
	return gives, 0
}

func (c *inferenceChain) top() *inferenceGroup { return &c.groups[len(c.groups)-1] }

func (c *inferenceChain) push(key inferredKey, needed neededInference) {
	if c.places == nil {
		c.places = map[inferredKey]int{}
	}
	place := len(c.members)
	c.places[key] = place
	c.groups = append(c.groups, inferenceGroup{members: place, due: len(c.due)})
	c.members = append(c.members, groupMember{key: key, needed: needed})
	c.schedule(place, 1)
}

// drop lets go of the last group.
func (c *inferenceChain) drop() {
	g := *c.top()
	for i := range c.members[g.members:] {
		delete(c.places, c.members[g.members+i].key)
	}
	clear(c.members[g.members:])
	c.members, c.due, c.groups = c.members[:g.members], c.due[:g.due], c.groups[:len(c.groups)-1]
}

// merge makes one group of the last ones, back to that of the member.
func (c *inferenceChain) merge(place int) {
	at := len(c.groups) - 1
	last := c.groups[at].last
	for ; c.groups[at].members > place; at-- {
		last = max(last, c.groups[at-1].last)
	}
	if at == len(c.groups)-1 {
		return
	}
	from := c.groups[at+1].due
	c.groups = c.groups[:at+1]
	c.groups[at].last = last
	for i := from; i < len(c.due); i++ {
		c.rise(i)
	}
}

func (c *inferenceChain) schedule(place, round int) {
	m := &c.members[place]
	if m.closed || m.due != 0 && m.due <= round {
		return
	}
	m.due = round
	c.due = append(c.due, dueReading{round, place})
	c.rise(len(c.due) - 1)
}

// rise puts the due reading at a place of the last group where it belongs.
func (c *inferenceChain) rise(at int) {
	heap := c.due[c.top().due:]
	for at -= c.top().due; at > 0; {
		above := (at - 1) / 2
		if heap[above].round <= heap[at].round {
			return
		}
		heap[above], heap[at] = heap[at], heap[above]
		at = above
	}
}

// next gives the reading of the last group that is due first.
func (c *inferenceChain) next() (dueReading, bool) {
	for len(c.due) > c.top().due {
		if first := c.due[c.top().due]; c.members[first.member].due == first.round {
			return first, true
		}
		c.takeFirst()
	}
	return dueReading{}, false
}

func (c *inferenceChain) takeFirst() {
	heap := c.due[c.top().due:]
	last := len(heap) - 1
	heap[0] = heap[last]
	c.due, heap = c.due[:len(c.due)-1], heap[:last]
	for at := 0; ; {
		least := at
		for below := 2*at + 1; below <= 2*at+2 && below < len(heap); below++ {
			if heap[below].round < heap[least].round {
				least = below
			}
		}
		if least == at {
			return
		}
		heap[least], heap[at] = heap[at], heap[least]
		at = least
	}
}

// change notes what a member gives from a round on, for those who read it to be read again.
func (c *inferenceChain) change(place, round int, gives *inference) {
	m := &c.members[place]
	m.values = append(m.values, roundValue{round, gives})
	readers := m.readers
	m.readers = nil
	for _, r := range readers {
		if c.members[r.member].readings == r.reading {
			c.schedule(r.member, round+1)
		}
	}
}

// read gives what a member gave before the round of a reading, which is of the same group
// from then on. Where that is not known yet the reading is stopped.
func (c *inferenceChain) read(r *groupReading, place int) *inference {
	c.merge(place)
	if first, due := c.next(); due && first.round < r.round {
		r.stopped = true
		return nil
	}
	r.lent = true
	m := &c.members[place]
	reader := groupReader{member: r.member, reading: c.members[r.member].readings + 1}
	if n := len(m.readers); n == 0 || m.readers[n-1] != reader {
		m.readers = append(m.readers, reader)
	}
	gives, next := m.until(r.round - 1)
	if next != 0 && (r.again == 0 || next+1 < r.again) {
		r.again = next + 1
	}
	return gives
}

// confirm has the members read again that held something back, once nothing else is due.
// It tells whether there are any.
func (c *inferenceChain) confirm() bool {
	g := *c.top()
	found := false
	for i := g.members; i < len(c.members); i++ {
		if m := &c.members[i]; m.holdsBack && !m.closed {
			m.holdsBack, m.strict, found = false, true, true
			c.schedule(i, g.last+1)
		}
	}
	return found
}

// inferenceFor gives what the body or class gives. There is nothing when the reading that
// asks is to be made again later.
func (a *Analyzer) inferenceFor(needed neededInference) *inference {
	if a.inferred.stopped() {
		return nil
	}
	shared, r, key := a.inferences(), a.inferred.reading, needed.key()
	if a.inferred.chain == nil {
		a.inferred.chain = &inferenceChain{}
	}
	c := a.inferred.chain
	if made := shared.claim(c, key); made != nil {
		return made
	}
	if place, asked := c.places[key]; asked {
		return c.read(r, place)
	}
	c.push(key, needed)
	if r == nil {
		defer shared.leave(c, 0)
		a.solve(c, 0)
		return shared.settled(key)
	}
	if r.nested == inferredNesting {
		c.unwinding, r.stopped = true, true
		return nil
	}
	a.solve(c, r.nested+1)
	if c.unwinding {
		r.stopped = true
		return nil
	}
	if made := shared.settled(key); made != nil {
		return made
	}
	place, asked := c.places[key]
	if !asked {
		r.stopped = true
		return nil
	}
	return c.read(r, place)
}

// solve makes the last group, unless that becomes part of one before it. What is nested too
// deep is left for the first who asked.
func (a *Analyzer) solve(c *inferenceChain, nested int) {
	shared, groups := a.inferred.shared, len(c.groups)-1
	for len(c.groups) > groups {
		if c.unwinding {
			if nested > 0 {
				return
			}
			c.unwinding = false
		}
		if shared.settled(c.members[c.top().members].key) != nil {
			shared.leave(c, c.top().members)
			c.drop()
			continue
		}
		if due, ok := c.next(); ok {
			a.readMember(c, due, nested)
		} else if !c.confirm() {
			shared.settle(c)
			c.drop()
		}
	}
}

func (a *Analyzer) readMember(c *inferenceChain, due dueReading, nested int) {
	m := &c.members[due.member]
	if m.readings == inferredReadings {
		m.closed, m.due = true, 0
		c.top().last = max(c.top().last, due.round)
		c.change(due.member, due.round, &inference{})
		return
	}
	r := &groupReading{member: due.member, round: due.round, nested: nested, strict: m.strict}
	before := m.last()
	gives, holdsBack := a.makeInference(m.needed, r, before, len(m.values)+1)
	if r.stopped {
		return
	}
	m = &c.members[due.member]
	m.readings++
	m.due, m.holdsBack, m.closed = 0, holdsBack, gives.nothing()
	c.top().last = max(c.top().last, due.round)
	if gives != before {
		c.change(due.member, due.round, gives)
	}
	if r.again != 0 {
		c.schedule(due.member, r.again)
	}
}

func (a *Analyzer) makeInference(needed neededInference, r *groupReading, before *inference, change int) (gives *inference, holdsBack bool) {
	all := a.inferred.shared
	reader := all.borrow(a)
	defer all.giveBack(reader)
	reader.inferred = inferring{shared: all, chain: a.inferred.chain, reading: r, given: needed.body.given}
	if needed.body.ok {
		in := a.fileInput(needed.body.file())
		defer a.notingIn(in.Asks)()
		return reader.inferBody(needed.body, in, before, change)
	}
	inputs := a.classInputs(needed.class)
	defer a.notingIn(inputs[0].Asks)()
	return reader.inferClass(needed.class, inputs, before)
}

// nothing tells whether an inference that is made gives no type at all.
func (i *inference) nothing() bool { return i.typ.IsNil() && len(i.slots) == 0 }

// unmadeInference stands for each that is not read yet: nothing comes out of it.
var unmadeInference = &inference{typ: neverApart(), unmade: true}

func neverApart() types.Type {
	arena := types.NewArena()
	never := arena.Never()
	arena.Freeze()
	return never
}
