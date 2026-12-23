package analyzer

import (
	"cmp"
	"math/bits"
	"slices"

	"github.com/stubbedev/phpkit/ast"
)

type loopTarget struct {
	breaks    int
	continues int
}

type jumps struct {
	returned int
	thrown   int
	from     int
}

const emptySet = 0

type flowVisit struct {
	write  uint32
	inputs bool
}

func (w *writeFlow) resolve() {
	base, order := uint32(0), uint32(0)
	for i := range w.names {
		w.names[i].base, w.names[i].order = base, order
		base += w.names[i].bits()
		order += w.names[i].targets
	}
	slices.SortStableFunc(w.reads, func(x, y valueFlow) int { return cmp.Compare(x.source, y.source) })
	w.placeItems()
	w.markers = base
	w.probes = base + uint32(len(w.writes))
	w.width = (int(w.probes) + len(w.bindings)*int(bindingStates) + wordBits - 1) / wordBits
	w.sources = slices.Grow(w.sources[:0], len(w.writes)*w.sourceWidth())[:len(w.writes)*w.sourceWidth()]
	clear(w.sources)
	w.open()
	w.run(rootFlow, w.open(), jumps{returned: emptySet, thrown: emptySet})
}

func (w *writeFlow) placeItems() {
	for i := range w.writes {
		if write := &w.writes[i]; write.kind == writeItem {
			slot, ok := w.offsets[nameOffset{name: write.name, key: write.key}]
			if !ok {
				slot = slotUnknown
			}
			write.slot = slot
		}
	}
}

func (w *writeFlow) sourceWidth() int { return (len(w.writes) + wordBits - 1) / wordBits }

func (w *writeFlow) sourcesOf(target uint32) []uint64 {
	width := w.sourceWidth()
	return w.sources[int(target)*width : (int(target)+1)*width]
}

func (w *writeFlow) eachSource(target uint32, each func(source uint32)) {
	for i, word := range w.sourcesOf(target) {
		for ; word != 0; word &= word - 1 {
			each(uint32(i*wordBits + bits.TrailingZeros64(word)))
		}
	}
}

func (v *variableWrite) visited(inputs bool) bool {
	seen := &v.spread
	if inputs {
		seen = &v.fed
	}
	before := *seen
	*seen = true
	return before
}

func (w *writeFlow) settleUses() {
	w.pending = w.pending[:0]
	for i, write := range w.writes {
		if write.used || w.names[write.name].escaped {
			w.pending = append(w.pending, flowVisit{uint32(i), false})
		}
		if w.names[write.name].escaped {
			w.pending = append(w.pending, flowVisit{uint32(i), true})
		}
	}
	for _, in := range w.inputs {
		if in.target == 0 {
			w.pending = append(w.pending, flowVisit{in.source, true})
		}
	}
	for len(w.pending) > 0 {
		at := w.pending[len(w.pending)-1]
		w.pending = w.pending[:len(w.pending)-1]
		if w.writes[at.write].visited(at.inputs) {
			continue
		}
		w.eachSource(at.write, func(source uint32) {
			w.writes[source].used = true
			w.pending = append(w.pending, flowVisit{source, false})
		})
		w.eachInput(at.write, func(source uint32) { w.pending = append(w.pending, flowVisit{source, true}) })
		if at.inputs {
			for item := w.writes[at.write].items; item != 0; item = w.writes[item-1].next {
				w.pending = append(w.pending, flowVisit{item - 1, true})
			}
		}
	}
	w.cover()
}

type valueUse uint8

const (
	valueUsed valueUse = iota
	valueUnused
	valueFeedsUnused
)

func (w *writeFlow) valueUse(name string, bound ast.NodeID) valueUse {
	n := &w.names[w.index[name]]
	for id := n.writes; id != 0; id = w.writes[id-1].next {
		write := &w.writes[id-1]
		switch {
		case write.target != bound:
			continue
		case n.escaped || write.used || write.covered:
			return valueUsed
		case write.observed:
			return valueFeedsUnused
		}
		return valueUnused
	}
	if n.named > 1 {
		return valueUsed
	}
	return valueUnused
}

func (w *writeFlow) eachInput(target uint32, each func(source uint32)) {
	for _, in := range w.inputs {
		if in.target == target+1 {
			each(in.source)
		}
	}
}

func (w *writeFlow) cover() {
	for i, write := range w.writes {
		if !write.observed && !write.used {
			w.pending = append(w.pending, flowVisit{uint32(i), false})
		}
	}
	covered := func(source uint32) {
		if !w.writes[source].covered {
			w.writes[source].covered = true
			w.pending = append(w.pending, flowVisit{source, false})
		}
	}
	for len(w.pending) > 0 {
		at := w.pending[len(w.pending)-1]
		w.pending = w.pending[:len(w.pending)-1]
		w.eachSource(at.write, covered)
		w.eachInput(at.write, func(source uint32) { w.eachSource(source, covered) })
	}
}

func (w *writeFlow) open() int {
	at := len(w.sets)
	w.sets = slices.Grow(w.sets, w.width)[:at+w.width]
	clear(w.sets[at:])
	return at
}

func (w *writeFlow) set(at int) []uint64 { return w.sets[at : at+w.width] }

func (w *writeFlow) copy(from int) int {
	at := w.open()
	copy(w.set(at), w.set(from))
	return at
}

func (w *writeFlow) assignSet(to, from int) { copy(w.set(to), w.set(from)) }

func (w *writeFlow) join(to, from int) (grown bool) {
	dst, src := w.set(to), w.set(from)
	for i, word := range src {
		grown = grown || word&^dst[i] != 0
		dst[i] |= word
	}
	return grown
}

func (w *writeFlow) has(set int, bit uint32) bool {
	return w.sets[set+int(bit/wordBits)]&(1<<(bit%wordBits)) != 0
}

func (w *writeFlow) put(set int, bit uint32) { w.sets[set+int(bit/wordBits)] |= 1 << (bit % wordBits) }

func (w *writeFlow) drop(set int, bit uint32) {
	w.sets[set+int(bit/wordBits)] &^= 1 << (bit % wordBits)
}

func (w *writeFlow) run(id uint32, live int, to jumps) {
	mark, targets := len(w.sets), len(w.targets)
	defer func() { w.sets, w.targets = w.sets[:mark], w.targets[:targets] }()
	n := w.nodes[id]
	switch n.kind {
	case flowSequence, flowDefault:
		for child := n.last; child != 0; child = w.nodes[child].prev {
			w.run(child, live, to)
		}
	case flowChoice:
		w.choice(n, live, to)
	case flowLoop, flowRepeat:
		w.runLoop(n, live, to)
	case flowBindings:
		w.runBindings(n, live, to)
	case flowSwitch:
		w.runSwitch(n, live, to)
	case flowTry:
		w.runTry(n, live, to)
	case flowArrow:
		w.runArrow(n, live)
	case flowReturn:
		w.assignSet(live, to.returned)
	case flowBreak, flowContinue:
		w.runJump(n, live, to)
	case flowThrow, flowStop:
		w.assignSet(live, to.thrown)
	case flowDoubt:
		w.doubt(live)
	case flowMayThrow:
		w.join(live, to.thrown)
	default:
		w.access(n, live)
	}
}

func (w *writeFlow) access(n flowNode, live int) {
	switch n.kind {
	case flowRead:
		w.observe(n.name, n.slot, n.reading(), live)
	case flowEscape:
		w.observe(n.name, slotWhole, 0, live)
		w.aliasBindings(n.name, live)
	case flowReadAll:
		for name := range w.names {
			w.names[name].read = true
			w.observe(uint32(name), slotWhole, 0, live)
		}
	case flowDoubtName:
		w.put(live, w.names[n.name].bit(slotDoubt, 0))
	case flowDiscard:
		w.discard(n.name, n.slot, live)
	case flowWrite:
		w.written(n.slot, live)
	}
}

func (w *writeFlow) observe(name, slot, target uint32, live int) {
	n := w.names[name]
	w.put(live, n.bit(slotContainer, target))
	if slot != slotWhole {
		w.put(live, n.bit(slot, target))
		return
	}
	for s := slotUnknown; s < n.slots; s++ {
		w.put(live, n.bit(s, target))
	}
}

func (w *writeFlow) kill(name uint32, live int) {
	n := w.names[name]
	for bit := range n.bits() {
		w.drop(live, n.base+bit)
	}
	for id := n.writes; id != 0; id = w.writes[id-1].next {
		w.drop(live, w.markers+id-1)
	}
}

func (w *writeFlow) killSlot(name, slot uint32, live int) {
	if slot == slotWhole {
		w.kill(name, live)
		return
	}
	n := w.names[name]
	for target := range n.targets + 1 {
		w.drop(live, n.bit(slot, target))
	}
	for id := n.writes; id != 0; id = w.writes[id-1].next {
		if w.writes[id-1].slot == slot {
			w.drop(live, w.markers+id-1)
		}
	}
}

func (w *writeFlow) discard(name, slot uint32, live int) {
	if slot == slotWhole {
		w.discardBindings(name, live)
	}
	w.killSlot(name, slot, live)
}

func (w *writeFlow) written(id uint32, live int) {
	write := &w.writes[id]
	w.observeWrite(id, live)
	for item := write.items; item != 0; item = w.writes[item-1].next {
		w.observeWrite(item-1, live)
	}
	w.overwriteBindings(id, live)
	if !write.replaces {
		return
	}
	w.killSlot(write.name, write.slot, live)
	w.put(live, w.markers+id)
}

func (w *writeFlow) observeWrite(id uint32, live int) {
	write := &w.writes[id]
	name := w.names[write.name]
	from, to := write.slot, write.slot+1
	switch {
	case write.slot == slotWhole:
		from, to = slotContainer, name.slots
	case write.slot == slotUnknown && write.kind != writeItem:
		to = name.slots
	}
	for target := range name.targets + 1 {
		for slot := from; slot < to; slot++ {
			if w.has(live, name.bit(slot, target)) {
				w.observed(id, name, target)
				break
			}
		}
	}
	write.doubtful = write.doubtful || w.has(live, name.bit(slotDoubt, 0))
	for other := name.writes; other != 0; other = w.writes[other-1].next {
		replacing := w.writes[other-1]
		if other-1 != id && other != write.parent && replacing.replaces && w.has(live, w.markers+other-1) &&
			(replacing.slot == slotWhole || replacing.slot == write.slot) {
			write.overwritten = true
		}
	}
}

func (w *writeFlow) observed(id uint32, name writtenName, target uint32) {
	w.writes[id].observed = true
	if target == 0 {
		w.writes[id].used = true
		return
	}
	w.sourcesOf(w.reads[name.order+target-1].target)[id/wordBits] |= 1 << (id % wordBits)
}

func (w *writeFlow) probe(binding int, state uint32) uint32 {
	return w.probes + uint32(binding)*bindingStates + state
}

func (w *writeFlow) runBindings(n flowNode, live int, to jumps) {
	for i, b := range w.bindings {
		name := w.names[w.writes[b.write].name]
		if b.loop == n.slot && w.anyRead(name, live) {
			w.put(live, w.probe(i, bindingLive))
		}
	}
	for child := n.last; child != 0; child = w.nodes[child].prev {
		w.run(child, live, to)
	}
	for i, b := range w.bindings {
		if b.loop == n.slot && w.has(live, w.probe(i, bindingLive)) {
			w.drop(live, w.probe(i, bindingLive))
			w.put(live, w.probe(i, bindingArmed))
		}
	}
}

func (w *writeFlow) anyRead(name writtenName, live int) bool {
	for slot := slotContainer; slot < name.slots; slot++ {
		for target := range name.targets + 1 {
			if w.has(live, name.bit(slot, target)) {
				return true
			}
		}
	}
	return false
}

func (w *writeFlow) overwriteBindings(id uint32, live int) {
	write := w.writes[id]
	for i := range w.bindings {
		b := &w.bindings[i]
		if w.writes[b.write].name != write.name || write.loop == b.loop {
			continue
		}
		b.overwrites = b.overwrites || w.has(live, w.probe(i, bindingArmed))
		if write.slot == slotWhole {
			w.dropBinding(i, live)
		}
	}
}

func (w *writeFlow) aliasBindings(name uint32, live int) {
	for i := range w.bindings {
		if b := &w.bindings[i]; w.writes[b.write].name == name {
			b.overwrites = b.overwrites || w.has(live, w.probe(i, bindingArmed))
		}
	}
}

func (w *writeFlow) discardBindings(name uint32, live int) {
	for i, b := range w.bindings {
		if w.writes[b.write].name == name {
			w.dropBinding(i, live)
		}
	}
}

func (w *writeFlow) dropBinding(binding int, live int) {
	w.drop(live, w.probe(binding, bindingLive))
	w.drop(live, w.probe(binding, bindingArmed))
}

func (w *writeFlow) doubt(live int) {
	for i, write := range w.writes {
		if marker := w.markers + uint32(i); w.has(live, marker) {
			w.drop(live, marker)
			w.put(live, w.names[write.name].bit(slotDoubt, 0))
		}
	}
}

func (w *writeFlow) choice(n flowNode, live int, to jumps) {
	next, joined := w.copy(live), w.open()
	for child := n.last; child != 0; child = w.nodes[child].prev {
		w.assignSet(live, next)
		w.run(child, live, to)
		w.join(joined, live)
	}
	w.assignSet(live, joined)
}

func (w *writeFlow) runLoop(n flowNode, live int, to jumps) {
	update := n.last
	body := w.nodes[update].prev
	cond := w.nodes[body].prev
	next, head, step := w.copy(live), w.open(), w.open()
	w.targets = append(w.targets, loopTarget{breaks: next, continues: step})
	for grown := true; grown; {
		w.assignSet(step, head)
		w.run(update, step, to)
		w.assignSet(live, step)
		w.run(body, live, to)
		if n.kind == flowRepeat {
			grown = w.repeats(head, live, next)
			continue
		}
		w.join(live, next)
		w.run(cond, live, to)
		grown = w.join(head, live)
	}
	if n.kind == flowLoop {
		w.assignSet(live, head)
	}
}

func (w *writeFlow) repeats(head, body, next int) bool {
	grown := w.join(head, body)
	return w.join(head, next) || grown
}

func (w *writeFlow) runSwitch(n flowNode, live int, to jumps) {
	next, unmatched := w.copy(live), w.copy(live)
	entries := len(w.sets)
	w.targets = append(w.targets, loopTarget{breaks: next, continues: next})
	subject := n.last
	for w.nodes[subject].prev != 0 {
		body := subject
		cond := w.nodes[body].prev
		w.run(body, live, to)
		w.copy(live)
		if w.nodes[cond].kind == flowDefault {
			w.assignSet(unmatched, live)
		}
		subject = w.nodes[cond].prev
	}
	entry := entries
	for body := n.last; body != subject; {
		cond := w.nodes[body].prev
		if w.nodes[cond].kind != flowDefault {
			w.join(unmatched, entry)
			w.run(cond, unmatched, to)
		}
		entry += w.width
		body = w.nodes[cond].prev
	}
	w.run(subject, unmatched, to)
	w.assignSet(live, unmatched)
}

func (w *writeFlow) runTry(n flowNode, live int, to jumps) {
	finally := n.last
	after := func(set int) int {
		at := w.copy(set)
		w.run(finally, at, to)
		return at
	}
	count := len(w.targets)
	inner := jumps{returned: after(to.returned), thrown: after(to.thrown), from: count}
	w.run(finally, live, to)
	normal := w.copy(live)
	destination := len(w.sets)
	for _, outer := range w.targets[to.from:count] {
		after(outer.breaks)
		after(outer.continues)
	}
	for range count - to.from {
		w.targets = append(w.targets, loopTarget{breaks: destination, continues: destination + w.width})
		destination += 2 * w.width
	}
	caught := inner
	caught.thrown = w.open()
	if n.slot == catchesSome {
		w.assignSet(caught.thrown, inner.thrown)
	}
	child := w.nodes[finally].prev
	for ; w.nodes[child].prev != 0; child = w.nodes[child].prev {
		w.assignSet(live, normal)
		w.run(child, live, inner)
		w.join(caught.thrown, live)
	}
	if n.slot != catchesEverything {
		w.doubt(caught.thrown)
	}
	w.assignSet(live, normal)
	w.run(child, live, caught)
}

func (w *writeFlow) runArrow(n flowNode, live int) {
	inner := w.open()
	param := n.last
	for ; w.nodes[param].prev != 0; param = w.nodes[param].prev {
		if output := w.nodes[param]; output.kind == flowRead {
			w.access(output, inner)
		}
	}
	outputs := w.copy(inner)
	w.run(param, inner, jumps{returned: outputs, thrown: emptySet, from: len(w.targets)})
	for param := n.last; w.nodes[param].prev != 0; param = w.nodes[param].prev {
		w.kill(w.nodes[param].name, inner)
	}
	for i, write := range w.writes {
		w.drop(inner, w.markers+uint32(i))
		w.drop(inner, w.names[write.name].bit(slotDoubt, 0))
	}
	w.join(live, inner)
}

func (w *writeFlow) runJump(n flowNode, live int, to jumps) {
	target := emptySet
	if at := len(w.targets) - int(n.slot); at >= to.from {
		target = w.targets[at].breaks
		if n.kind == flowContinue {
			target = w.targets[at].continues
		}
	}
	w.assignSet(live, target)
}
