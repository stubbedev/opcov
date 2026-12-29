package pcre

import (
	"bytes"

	"github.com/stubbedev/phpkit/token"
)

// alternative is a way that is left to try, or, with a slot, what the slot held before.
type alternative struct {
	pc, at int32
	slot   int32
}

const noSlot = -1

// runner matches as PCRE does, by trying one way after the other, and counts how
// often it goes back.
type runner struct {
	program
	subject []byte
	left    []alternative
	held    []int32
	moved   int
}

type outcome uint8

const (
	outcomeMatch outcome = iota
	outcomeFail
	outcomeLimit
)

// run matches from the start of the subject and gives how often it went back, at most
// the limit.
func (r *runner) run(subject []byte, limit int) (outcome, int) {
	r.subject, r.left = subject, r.left[:0]
	groups := groupSlots * (r.captures + 1)
	if need := int(r.slots + groups); cap(r.held) < need {
		r.held = make([]int32, need)
	}
	r.held = r.held[:r.slots+groups]
	for i := range r.held {
		r.held[i] = noSlot
	}
	backs := 0
	pc, at := int32(0), int32(0)
	for r.moved = 1; ; r.moved++ {
		if r.moved > limit*movesPerBack {
			return outcomeLimit, backs
		}
		if r.code[pc].op == opMatch {
			return outcomeMatch, backs
		}
		next, position, ok := r.step(pc, at)
		if ok {
			pc, at = next, position
			continue
		}
		way, found := r.back(0)
		if !found {
			return outcomeFail, backs
		}
		if backs++; backs >= limit {
			return outcomeLimit, backs
		}
		pc, at = way.pc, way.at
	}
}

const movesPerBack = 64

func (r *runner) back(floor int) (alternative, bool) {
	for len(r.left) > floor {
		way := r.left[len(r.left)-1]
		r.left = r.left[:len(r.left)-1]
		if way.slot == noSlot {
			return way, true
		}
		r.held[way.slot] = way.at
	}
	return alternative{}, false
}

func (r *runner) hold(slot, value int32) {
	r.left = append(r.left, alternative{slot: slot, at: r.held[slot]})
	r.held[slot] = value
}

func (r *runner) step(pc, at int32) (next, position int32, ok bool) {
	in := &r.code[pc]
	switch in.op {
	case opChar:
		return in.next, at + 1, int(at) < len(r.subject) && in.set.has(r.subject[at])
	case opSplit:
		r.left = append(r.left, alternative{pc: in.other, at: at, slot: noSlot})
	case opEnter:
		r.hold(in.slot, at)
	case opAgain:
		if r.held[in.slot] == at {
			return in.other, at, true
		}
	case opAssert:
		return in.next, at, r.asserts(in.anchor, int(at))
	case opCut:
		r.hold(in.slot, int32(len(r.left)))
	case opCommit:
		r.commit(int(r.held[in.slot]))
	case opLook:
		r.hold(in.slot, int32(len(r.left)))
		r.hold(in.slot+1, at)
	case opFound:
		position = r.held[in.slot+1]
		r.commit(int(r.held[in.slot]))
		return in.next, position, true
	case opNever:
		r.left = append(r.left, alternative{pc: in.other, at: at, slot: noSlot})
		r.hold(in.slot, int32(len(r.left)))
	case opRefuse:
		r.refuse(int(r.held[in.slot]))
		return 0, 0, false
	case opBack:
		return in.next, at - in.slot, at >= in.slot
	case opOpen:
		r.hold(r.groupSlot(in.slot, groupOpened), at)
	case opClose:
		r.hold(r.groupSlot(in.slot, groupFrom), r.held[r.groupSlot(in.slot, groupOpened)])
		r.hold(r.groupSlot(in.slot, groupTo), at)
	case opGroup:
		return r.referred(in, at)
	}
	return in.next, at, true
}

// commit forgets the ways left since the floor, but not what the slots held.
func (r *runner) commit(floor int) {
	kept := r.left[:floor]
	for _, way := range r.left[floor:] {
		if way.slot != noSlot {
			kept = append(kept, way)
		}
	}
	r.left = kept
}

// refuse gives the slots back what they held at the floor, and forgets the ways left
// since then and the one before, which goes on where the assertion holds.
func (r *runner) refuse(floor int) {
	for i := len(r.left) - 1; i >= floor; i-- {
		if way := r.left[i]; way.slot != noSlot {
			r.held[way.slot] = way.at
		}
	}
	r.left = r.left[:floor-1]
}

// A group keeps where it was opened apart, as a reference within it means what it matched
// in the round before.
const (
	groupOpened = iota
	groupFrom
	groupTo
	groupSlots
)

func (r *runner) groupSlot(group, part int32) int32 { return r.slots + groupSlots*group + part }

func (r *runner) referred(in *instruction, at int32) (next, position int32, ok bool) {
	from, to := r.held[r.groupSlot(in.slot, groupFrom)], r.held[r.groupSlot(in.slot, groupTo)]
	if to == noSlot {
		return 0, 0, false
	}
	text, end := r.subject[from:to], at+to-from
	if int(end) > len(r.subject) {
		return 0, 0, false
	}
	given := r.subject[at:end]
	return in.next, end, bytes.Equal(given, text) || in.fold && bytes.EqualFold(given, text)
}

func (r *runner) asserts(anchor byte, at int) bool {
	last := len(r.subject)
	switch anchor {
	case anchorSubject:
		return at == 0
	case anchorSubjectEnd:
		return at == last
	case anchorLastLine:
		return at == last || at == last-1 && r.subject[at] == token.CharNewline
	case token.CharCaret:
		return at == 0 || at < last && r.subject[at-1] == token.CharNewline
	case token.CharDollar:
		return at == last || r.subject[at] == token.CharNewline
	case anchorBoundary, anchorInside:
		before, after := at > 0 && isWord(r.subject[at-1]), at < last && isWord(r.subject[at])
		return (before != after) == (anchor == anchorBoundary)
	}
	return false
}
