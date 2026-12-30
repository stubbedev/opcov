package analyzer

import (
	"iter"
	"math/bits"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	chunkBits    = 3
	chunkSize    = 1 << chunkBits
	chunkMask    = chunkSize - 1
	scannedPaths = 16
)

// variableSort tells variables apart that are looked for together. A variable
// can be of several sorts.
type variableSort uint8

const (
	anyVariable variableSort = iota
	pathVariable
	markedVariable
	linkedVariable
	memberLinked
	// undoubtedPath is of every path that is not doubted, and may be of others, so that
	// equal scopes may count it differently. It comes after the sorts they count alike.
	undoubtedPath
	// exposedVariable is of every variable that code outside of the body may refer to and
	// that is not doubted, or has a path that is not.
	exposedVariable
	numVariableSorts
)

func (v *variable) is(sort variableSort) bool {
	switch sort {
	case pathVariable:
		return v.path
	case markedVariable:
		return isMarked(v.name)
	case linkedVariable:
		return v.links != noLinks
	case memberLinked:
		return v.links&memberLinks != 0
	case undoubtedPath:
		return v.path && !v.doubted
	case exposedVariable:
		return v.exposed
	}
	return true
}

func isMarked(name string) bool { return strings.HasPrefix(name, token.TextNamespaceSeparator) }

// lambdaDrop is a kind of paths that a lambda does not take from the scope it is made in.
type lambdaDrop uint8

const (
	readsThis lambdaDrop = iota
	keptByReference
	numLambdaDrops
)

// variableChunk holds the variables of a run of numbers. Scopes share one until
// either writes to it. Joining the chunk it is joined with into it once more
// changes nothing, and relates none of its variables to others.
type variableChunk struct {
	vars     [chunkSize]variable
	held     [numVariableSorts]uint8
	settled  bool
	fleeting bool
	owners   int32
	joined   *variableChunk
	// without holds what is left of the chunk without the paths of a kind, once a scope that
	// shares it dropped those: each lambda does, and the scope it is made in keeps them.
	without [numLambdaDrops]*variableChunk
	// lacks tells that the chunk holds no path of a kind.
	lacks [numLambdaDrops]bool
	// memberless tells that no path of the chunk reads a member.
	memberless bool
	// doubted tells that each path of the chunk that reads a member is doubted.
	doubted bool
	// staticless tells that each path of the chunk that reads a static property is doubted.
	staticless bool
	// unclosed tells that nothing in the chunk is a closed resource.
	unclosed bool
}

// chunkPool keeps the chunks no scope holds. Those from written on were held
// since the pool was last wiped. Visited counts the variables looked at in
// search of some, copied the chunks copied to write to them, and
// passedFacts the facts looked at to drop some. Found is what the last
// search gave.
type chunkPool struct {
	spare       []*variableChunk
	written     int
	visited     int
	passedFacts int
	copied      int
	found       []int32
}

func (p *chunkPool) take() *variableChunk {
	n := len(p.spare)
	if n == 0 {
		return &variableChunk{owners: 1}
	}
	c := p.spare[n-1]
	p.spare, p.written = p.spare[:n-1], min(p.written, n-1)
	c.held, c.settled, c.fleeting, c.lacks, c.memberless, c.doubted, c.staticless, c.unclosed, c.owners = [numVariableSorts]uint8{}, false, false, [numLambdaDrops]bool{}, false, false, false, false, 1
	return c
}

func (p *chunkPool) leave(c *variableChunk) {
	if c == nil {
		return
	}
	if c.owners--; c.owners == 0 {
		p.part(c)
		p.spare = append(p.spare, c)
	}
}

func (p *chunkPool) wipe() {
	for _, c := range p.spare[p.written:] {
		clear(c.vars[:])
	}
	p.written = len(p.spare)
}

func (p *chunkPool) part(c *variableChunk) {
	joined := c.joined
	without := c.without
	c.joined, c.without = nil, [numLambdaDrops]*variableChunk{}
	p.leave(joined)
	for _, rest := range without {
		p.leave(rest)
	}
}

// join notes that c is joined with a chunk, unless c is written to again.
func (p *chunkPool) join(c, with *variableChunk) {
	with.owners++
	p.part(c)
	c.joined = with
}

// variables are what a scope holds, each at the number its name has.
type variables struct {
	chunks []*variableChunk
	names  *nameTable
	pool   *chunkPool
	counts [numVariableSorts]int32
	// touched holds the numbers that were written to while followed.
	touched  []int32
	followed bool
}

func (x *variables) touch(at int) {
	if x.followed && (len(x.touched) == 0 || x.touched[len(x.touched)-1] != int32(at)) {
		x.touched = append(x.touched, int32(at))
	}
}

func (x *variables) count(sort variableSort) int { return int(x.counts[sort]) }

func (x *variables) holds(at int) bool {
	k := at >> chunkBits
	return at >= 0 && k < len(x.chunks) && x.chunks[k] != nil && x.chunks[k].held[anyVariable]&(1<<(at&chunkMask)) != 0
}

func (x *variables) find(name string) int {
	if at := x.names.find(name); x.holds(at) {
		return at
	}
	return missing
}

func (x *variables) at(at int) *variable { return &x.chunks[at>>chunkBits].vars[at&chunkMask] }

// edit gives a variable to change, except for what makes it of a sort.
func (x *variables) edit(at int) *variable {
	x.touch(at)
	c := x.own(at >> chunkBits)
	v := &c.vars[at&chunkMask]
	x.sort(c, at, undoubtedPath, v.path)
	x.arm(at)
	return v
}

func (x *variables) doubt(at int) {
	x.edit(at).doubted = true
	x.sort(x.chunks[at>>chunkBits], at, undoubtedPath, false)
}

func (x *variables) own(k int) *variableChunk {
	c := x.chunks[k]
	if c.owners == 1 {
		c.settled, c.fleeting, c.lacks, c.memberless, c.doubted, c.staticless, c.unclosed = false, false, [numLambdaDrops]bool{}, false, false, false, false
		x.pool.part(c)
		return c
	}
	x.pool.copied++
	own := x.pool.take()
	own.vars, own.held = c.vars, c.held
	c.owners--
	x.chunks[k] = own
	return own
}

func (x *variables) put(v variable) int {
	at := x.names.number(v.name)
	k := at >> chunkBits
	for len(x.chunks) <= k {
		x.chunks = append(x.chunks, nil)
	}
	if x.chunks[k] == nil {
		x.chunks[k] = x.pool.take()
	}
	x.write(at, v)
	return at
}

func (x *variables) write(at int, v variable) {
	x.touch(at)
	c := x.own(at >> chunkBits)
	c.vars[at&chunkMask] = v
	for sort := range numVariableSorts {
		x.sort(c, at, sort, v.is(sort))
	}
	x.arm(at)
}

// arm lets the next call look at an exposed variable again, as it or a path of it is written.
func (x *variables) arm(at int) {
	if !x.names.exposed {
		return
	}
	if v := x.at(at); v.path {
		at = x.find(variableOf(v.name))
	}
	if at >= 0 && x.at(at).exposed {
		x.sort(x.own(at>>chunkBits), at, exposedVariable, true)
	}
}

// variableOf gives the variable that a path starts at.
func variableOf(path string) string { return path[:classNameEnd(path, 0)] }

func (x *variables) disarm(at int) { x.sort(x.own(at>>chunkBits), at, exposedVariable, false) }

// conceal makes copies of the exposed variables, which nothing else refers to.
func (x *variables) conceal() {
	if !x.names.exposed {
		return
	}
	for at, v := range x.all() {
		if v.exposed {
			x.edit(at).exposed = false
			x.disarm(at)
		}
	}
}

func (x *variables) sort(c *variableChunk, at int, sort variableSort, belongs bool) {
	bit := uint8(1) << (at & chunkMask)
	switch held := c.held[sort]&bit != 0; {
	case belongs && !held:
		c.held[sort] |= bit
		x.counts[sort]++
	case held && !belongs:
		c.held[sort] &^= bit
		x.counts[sort]--
	}
}

func (x *variables) relink(at int, links uint32) {
	if x.at(at).links == links {
		return
	}
	c := x.own(at >> chunkBits)
	c.vars[at&chunkMask].links = links
	v := &c.vars[at&chunkMask]
	x.sort(c, at, linkedVariable, v.is(linkedVariable))
	x.sort(c, at, memberLinked, v.is(memberLinked))
}

func (x *variables) putAll(vars []variable) {
	for _, v := range vars {
		x.put(v)
	}
}

func (x *variables) remove(at int) {
	x.touch(at)
	c := x.own(at >> chunkBits)
	for sort := range numVariableSorts {
		x.sort(c, at, sort, false)
	}
}

func (x *variables) drop(sort variableSort, dropped func(v *variable) bool) {
	for i, v := range x.of(sort) {
		if dropped(v) {
			x.remove(i)
		}
	}
}

// dropAs drops the paths of a kind that every lambda drops of what it takes over.
func (x *variables) dropAs(kind lambdaDrop, dropped func(name string) bool) {
	for k, c := range x.chunks {
		if c == nil || c.lacks[kind] || c.held[pathVariable] == 0 {
			continue
		}
		if c.without[kind] == nil {
			drop := uint8(0)
			for left := c.held[pathVariable]; left != 0; left &= left - 1 {
				x.pool.visited++
				if off := bits.TrailingZeros8(left); dropped(c.vars[off].name) {
					drop |= 1 << off
				}
			}
			if c.lacks[kind] = drop == 0; c.lacks[kind] {
				continue
			}
			x.pool.copied++
			rest := x.pool.take()
			rest.lacks[kind] = true
			rest.vars, rest.held = c.vars, c.held
			for sort := range rest.held {
				rest.held[sort] &^= drop
			}
			c.without[kind] = rest
		}
		x.takeWithout(k, kind)
	}
}

func (x *variables) takeWithout(k int, kind lambdaDrop) {
	c := x.chunks[k]
	rest := c.without[kind]
	for dropped := c.held[anyVariable] &^ rest.held[anyVariable]; dropped != 0; dropped &= dropped - 1 {
		x.touch(k<<chunkBits | bits.TrailingZeros8(dropped))
	}
	for sort := range numVariableSorts {
		x.counts[sort] -= int32(bits.OnesCount8(c.held[sort] &^ rest.held[sort]))
	}
	rest.owners++
	x.chunks[k] = rest
	x.pool.leave(c)
}

// dropPathsAlike drops the paths, but for exclusions, of which y holds the same and
// kept nothing in its place. A chunk shared with y goes as a whole if nothing of it stays.
func (x *variables) dropPathsAlike(y, kept *variables) {
	for k, c := range x.chunks {
		if c == nil {
			continue
		}
		drop, shared := uint8(0), c == y.chunk(k)
		if shared && c.fleeting && kept.chunk(k) == nil {
			x.leaveChunk(k)
			continue
		}
		x.pool.visited += bits.OnesCount8(c.held[pathVariable])
		for left := c.held[pathVariable]; left != 0; left &= left - 1 {
			off := bits.TrailingZeros8(left)
			at, v := k<<chunkBits|off, &c.vars[off]
			if !kept.holds(at) && (shared || y.holds(at) && *y.at(at) == *v) && !isExclusionKey(v.name) {
				drop |= 1 << off
			}
		}
		if drop == c.held[anyVariable] {
			if shared && kept.chunk(k) == nil {
				x.noteFleeting(k)
			}
			x.leaveChunk(k)
			continue
		}
		for ; drop != 0; drop &= drop - 1 {
			x.remove(k<<chunkBits | bits.TrailingZeros8(drop))
		}
	}
}

func (x *variables) leaveChunk(k int) {
	c := x.chunks[k]
	for left := c.held[anyVariable]; left != 0; left &= left - 1 {
		x.touch(k<<chunkBits | bits.TrailingZeros8(left))
	}
	for sort := range numVariableSorts {
		x.counts[sort] -= int32(bits.OnesCount8(c.held[sort]))
	}
	x.pool.leave(c)
	x.chunks[k] = nil
}

func (x *variables) any(sort variableSort, met func(v *variable) bool) bool {
	return x.index(sort, met) != missing
}

func (x *variables) index(sort variableSort, met func(v *variable) bool) int {
	for i, v := range x.of(sort) {
		if met(v) {
			return i
		}
	}
	return missing
}

func (x *variables) all() iter.Seq2[int, *variable] { return x.of(anyVariable) }

func (x *variables) of(sort variableSort) iter.Seq2[int, *variable] {
	return func(yield func(int, *variable) bool) {
		for k, left := 0, x.count(sort); left > 0 && k < len(x.chunks); k++ {
			if c := x.chunks[k]; c != nil && c.held[sort] != 0 {
				left -= bits.OnesCount8(c.held[sort])
				if !x.visit(k, sort, yield) {
					return
				}
			}
		}
	}
}

func (x *variables) visit(k int, sort variableSort, yield func(int, *variable) bool) bool {
	for left := x.chunks[k].held[sort]; left != 0; left &= left - 1 {
		x.pool.visited++
		off := bits.TrailingZeros8(left)
		if !yield(k<<chunkBits|off, &x.chunks[k].vars[off]) {
			return false
		}
	}
	return true
}

// towards gives the places of what x holds in order, or in reverse.
func (x *variables) towards(backwards bool) iter.Seq[int] {
	return func(yield func(int) bool) {
		places := len(x.chunks) << chunkBits
		for i := range places {
			if backwards {
				i = places - 1 - i
			}
			if x.holds(i) && !yield(i) {
				return
			}
		}
	}
}

func (x *variables) chunk(k int) *variableChunk {
	if k < len(x.chunks) {
		return x.chunks[k]
	}
	return nil
}

// apart gives what x holds in the chunks it does not share with y.
func (x *variables) apart(y *variables) iter.Seq2[int, *variable] { return x.apartAs(y, anyVariable) }

func (x *variables) apartAs(y *variables, sort variableSort) iter.Seq2[int, *variable] {
	return func(yield func(int, *variable) bool) {
		for k, c := range x.chunks {
			if c != nil && c != y.chunk(k) && !x.visit(k, sort, yield) {
				return
			}
		}
	}
}

// unjoined adds the chunks in which x or y holds what the other does not, but
// for those that are joined already and those of y of which nothing stays without x.
func (x *variables) unjoined(y *variables, chunks []int) []int {
	for k := range max(len(x.chunks), len(y.chunks)) {
		if own, other := x.chunk(k), y.chunk(k); own != other && (own == nil || own.joined == nil || own.joined != other) && (own != nil || !other.fleeting) {
			chunks = append(chunks, k)
		}
	}
	return chunks
}

// among gives what x holds in some chunks.
func (x *variables) among(chunks []int, sort variableSort) iter.Seq2[int, *variable] {
	return func(yield func(int, *variable) bool) {
		for _, k := range chunks {
			if x.chunk(k) != nil && !x.visit(k, sort, yield) {
				return
			}
		}
	}
}

// joinsAgain tells whether x and y may turn out joined in a chunk: x surely
// holds nothing there that y does not hold alike.
func (x *variables) joinsAgain(y *variables, k int) bool {
	own, other := x.chunk(k), y.chunk(k)
	if own == nil || other == nil || own.owners > 1 || own.held[anyVariable]&^other.held[anyVariable] != 0 ||
		(own.held[markedVariable]|other.held[markedVariable]|own.held[linkedVariable]|other.held[linkedVariable]) != 0 {
		return false
	}
	return x.visit(k, anyVariable, func(i int, v *variable) bool {
		with := y.at(i)
		return v.alias == 0 && with.alias == 0 && (v.maybe || !with.maybe && v.valued == with.valued)
	})
}

// noteFleeting notes whether nothing of what x holds in a chunk stays when it is
// joined with a scope that holds nothing there. Only paths are fleeting, and none that
// is marked, such as an exclusion.
func (x *variables) noteFleeting(k int) {
	c := x.chunk(k)
	paths := c.held[pathVariable] == c.held[anyVariable] && c.held[markedVariable]|c.held[linkedVariable] == 0
	c.fleeting = paths && x.visit(k, anyVariable, func(_ int, v *variable) bool { return !v.joinsAlone() && !v.holdsWrittenItems() })
}

// unsettle parts x from y where what they share does not join to itself.
func (x *variables) unsettle(y *variables) {
	for k, c := range x.chunks {
		if c == nil || c.settled || c != y.chunk(k) {
			continue
		}
		c.settled = x.visit(k, anyVariable, func(_ int, v *variable) bool { return v.settled() })
		if !c.settled {
			x.own(k)
		}
	}
}

func (x *variables) equal(y *variables) bool {
	for sort := range undoubtedPath {
		if x.counts[sort] != y.counts[sort] {
			return false
		}
	}
	for i, v := range x.apart(y) {
		if !y.holds(i) || *y.at(i) != *v {
			return false
		}
	}
	return true
}

func (x *variables) empty() {
	for _, c := range x.chunks {
		x.pool.leave(c)
	}
	clear(x.chunks)
	x.chunks, x.counts = x.chunks[:0], [numVariableSorts]int32{}
	x.touched, x.followed = x.touched[:0], false
}

func (x *variables) become(y *variables) {
	for _, c := range y.chunks {
		if c != nil {
			c.owners++
		}
	}
	x.empty()
	x.chunks, x.counts, x.names = append(x.chunks, y.chunks...), y.counts, y.names
	x.touched, x.followed = append(x.touched, y.touched...), y.followed
}

// readBy gives the paths a key may reach, and others, but not every item that
// is kept.
func (x *variables) readBy(key string, kept *keptItems, visit func(at int, v *variable)) {
	place, ok := x.placeRead(key)
	if !ok {
		x.eachPath(visit)
		return
	}
	held := x.heldPath(visit)
	x.names.mentions.each(x.names.mentions.of(place), held)
	x.names.marks.each(x.names.marks.of(place), held)
	if kept == nil {
		x.names.items.each(x.names.items.of(place), held)
		return
	}
	for _, offset := range kept.written {
		x.names.spellings(kept.container, offset, held)
	}
}

// under gives the paths that start with a key, and others.
func (x *variables) under(key string, visit func(at int, v *variable)) {
	place, ok := x.placeRead(key)
	if !ok {
		x.eachPath(visit)
		return
	}
	held := x.heldPath(visit)
	x.names.mentions.each(x.names.mentions.of(place), held)
	x.names.items.each(x.names.items.of(place), held)
}

// marking gives the marked paths that read a key, and others.
func (x *variables) marking(key string, visit func(at int, v *variable)) {
	if x.count(markedVariable) == 0 {
		return
	}
	if place, ok := x.placeRead(key); ok {
		x.names.marks.each(x.names.marks.of(place), x.heldPath(visit))
		return
	}
	for i, v := range x.of(markedVariable) {
		visit(i, v)
	}
}

// calledOn gives the paths that call something behind what a key reads, and others.
func (x *variables) calledOn(key string, visit func(at int, v *variable)) {
	if place, ok := x.placeRead(key); ok {
		x.names.calls.each(x.names.calls.of(place), x.heldPath(visit))
		return
	}
	x.eachPath(visit)
}

// ofClasses gives the paths that name a class, and others.
func (x *variables) ofClasses(visit func(at int, v *variable)) {
	if !x.manyPaths() {
		x.eachPath(visit)
		return
	}
	x.names.index()
	held := x.heldPath(visit)
	for _, at := range x.names.statics {
		held(at)
	}
}

// undoubtedStatic tells whether a path that is not doubted reads a static property.
func (x *variables) undoubtedStatic() bool {
	found := false
	reads := func(v *variable) bool { return !v.doubted && readsStatic(v.name) }
	if x.manyPaths() {
		x.ofClasses(func(_ int, v *variable) { found = found || reads(v) })
		return found
	}
	x.eachMeeting(undoubtedPath, func(c *variableChunk) *bool { return &c.staticless }, reads, func(int, *variable) { found = true })
	return found
}

// undoubtedReader tells whether a path that is not doubted may read a property, or one that
// is named at run time. For no name it asks for any property.
func (x *variables) undoubtedReader(property string) bool {
	if named, dynamic, ok := x.readersOf(property); ok {
		return named.size+dynamic.size > 0
	}
	found := false
	x.undoubtedOnProperty(property, func(int, *variable) bool {
		found = true
		return false
	})
	return found
}

// undoubtedReading gives the paths that undoubtedReader asks for.
func (x *variables) undoubtedReading(property string, visit func(at int, v *variable)) {
	undoubted := func(at int, v *variable) {
		if !v.doubted {
			visit(at, v)
		}
	}
	if named, dynamic, ok := x.readersOf(property); ok {
		held := x.heldPath(undoubted)
		x.names.readers.each(named, held)
		x.names.readers.each(dynamic, held)
		return
	}
	x.undoubtedOnProperty(property, func(at int, v *variable) bool {
		visit(at, v)
		return true
	})
}

// undoubtedOnProperty visits the paths that read a property and are not doubted until told to
// stop, and notes of the chunks where no such path reads a member that they hold none.
func (x *variables) undoubtedOnProperty(property string, visit func(at int, v *variable) bool) {
	for k, c := range x.chunks {
		if c == nil || c.memberless || c.doubted || c.held[undoubtedPath] == 0 {
			continue
		}
		doubted := true
		if !x.visit(k, undoubtedPath, func(at int, v *variable) bool {
			doubted = doubted && (v.doubted || !readsMember(v.name))
			return v.doubted || !readsProperty(v.name, property) || visit(at, v)
		}) {
			return
		}
		c.doubted = doubted
	}
}

// undoubtedUnder gives the paths under a key that are not doubted.
func (x *variables) undoubtedUnder(key string, visit func(at int)) {
	undoubted := func(at int, v *variable) {
		if !v.doubted && pathUnder(v.name, key) {
			visit(at)
		}
	}
	if x.count(undoubtedPath) > scannedPaths {
		x.readBy(key, nil, undoubted)
		return
	}
	for at, v := range x.of(undoubtedPath) {
		undoubted(at, v)
	}
}

// readersOf gives the names that may read a property where they are fewer than the paths
// that are not doubted.
func (x *variables) readersOf(property string) (named, dynamic numberList, ok bool) {
	undoubted := x.count(undoubtedPath)
	if undoubted <= scannedPaths || property == token.TextNone {
		return numberList{}, numberList{}, false
	}
	x.names.index()
	named = x.names.readers.of(x.names.properties.find(property))
	dynamic = x.names.readers.of(x.names.properties.find(token.TextVariablePrefix))
	return named, dynamic, int(named.size+dynamic.size) < undoubted
}

// readingMember gives the paths that may read a property or hold what a method gave, and
// others. For no name it gives those that may read any.
func (x *variables) readingMember(property string) []int32 {
	x.pool.found = x.pool.found[:0]
	found := func(at int, _ *variable) { x.pool.found = append(x.pool.found, int32(at)) }
	if property == token.TextNone || !x.manyPaths() || x.names.numReadingMember(property) >= x.count(pathVariable) {
		x.eachOnMember(found)
		return x.pool.found
	}
	x.names.readingMember(property, x.heldPath(found))
	slices.Sort(x.pool.found)
	x.pool.found = slices.Compact(x.pool.found)
	return x.pool.found
}

// eachOnMember visits the paths that read a member.
func (x *variables) eachOnMember(visit func(at int, v *variable)) {
	x.eachMeeting(pathVariable, func(c *variableChunk) *bool { return &c.memberless }, func(v *variable) bool { return readsMember(v.name) }, visit)
}

// eachMeeting visits the variables of a sort that meet a condition, and notes of the chunks
// that hold none that they do, so that those are not looked at again until written to.
func (x *variables) eachMeeting(sort variableSort, without func(c *variableChunk) *bool, met func(v *variable) bool, visit func(at int, v *variable)) {
	for k, c := range x.chunks {
		if c == nil || *without(c) || c.held[sort] == 0 {
			continue
		}
		none := true
		x.visit(k, sort, func(at int, v *variable) bool {
			if met(v) {
				none = false
				visit(at, v)
			}
			return true
		})
		*without(c) = none
	}
}

// anyReading tells whether any other name reads a variable.
func (x *variables) anyReading(name string) bool {
	place, ok := x.names.place(name)
	own := 0
	if x.names.find(name) != missing {
		own = 1
	}
	return !ok || x.names.numReading(place) > own
}

// fewerReadMember tells whether fewer names may read a property or hold what a method
// gave than read what a key does.
func (x *variables) fewerReadMember(property, key string) bool {
	if property == token.TextNone {
		return false
	}
	place, ok := x.placeRead(key)
	return ok && x.names.numReadingMember(property) < x.names.numReading(place)
}

// markedAs gives the marked paths of a kind, which the names of that kind tell of where there
// are too many paths to look at them all.
func (x *variables) markedAs(names func(t *nameTable) []int, kind func(name string) bool) iter.Seq2[int, *variable] {
	return func(yield func(int, *variable) bool) {
		if !x.manyPaths() {
			for at, v := range x.of(markedVariable) {
				if kind(v.name) && !yield(at, v) {
					return
				}
			}
			return
		}
		x.names.index()
		for _, at := range names(x.names) {
			x.pool.visited++
			if x.holds(at) && x.at(at).path && !yield(at, x.at(at)) {
				return
			}
		}
	}
}

func (x *variables) manyPaths() bool { return x.count(pathVariable) > scannedPaths }

// placeRead gives the place a key reads where there are too many paths to look
// at them all.
func (x *variables) placeRead(key string) (int, bool) {
	if !x.manyPaths() {
		return missing, false
	}
	return x.names.place(key)
}

func (x *variables) eachPath(visit func(at int, v *variable)) {
	for i, v := range x.of(pathVariable) {
		visit(i, v)
	}
}

// listed gives the paths held among the last few names of a list.
func (x *variables) listed(lists *numberLists, list numberList) iter.Seq2[int, *variable] {
	return func(yield func(int, *variable) bool) {
		for at, left := list.head, scannedPaths; at != 0 && left > 0; at, left = lists.entries[at-1].next, left-1 {
			x.pool.visited++
			if number := int(lists.entries[at-1].number); x.holds(number) && x.at(number).path && !yield(number, x.at(number)) {
				return
			}
		}
	}
}

func (x *variables) heldPath(visit func(at int, v *variable)) func(at int) {
	return func(at int) {
		x.pool.visited++
		if x.holds(at) && x.at(at).path {
			visit(at, x.at(at))
		}
	}
}
