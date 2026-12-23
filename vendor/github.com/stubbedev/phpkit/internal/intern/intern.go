package intern

import (
	"bytes"
	"hash/maphash"

	"github.com/stubbedev/phpkit/internal/packed"
)

const (
	initialSlots = 64
	loadNumer    = 3
	loadDenom    = 4
)

type slot struct {
	hash  uint64
	at    uint32
	epoch uint32
}

type Set struct {
	seed  maphash.Seed
	slots []slot
	used  int
	epoch uint32
}

func New() Set { return Set{seed: maphash.MakeSeed(), epoch: 1} }

func (s *Set) Empty() bool { return s.used == 0 }

func (s *Set) Reset() {
	if packed.Oversized(s.slots, s.used) {
		s.slots = nil
	}
	s.used = 0
	s.epoch++
	if s.epoch == 0 {
		clear(s.slots)
		s.epoch = 1
	}
}

func (s *Set) find(hash uint64) (int, bool) {
	mask := uint64(len(s.slots) - 1)
	for i := hash & mask; ; i = (i + 1) & mask {
		switch sl := &s.slots[i]; {
		case sl.epoch != s.epoch:
			return int(i), false
		case sl.hash == hash:
			return int(i), true
		}
	}
}

func (s *Set) grow() {
	old := s.slots
	s.slots = make([]slot, max(initialSlots, 2*len(old)))
	for _, sl := range old {
		if sl.epoch == s.epoch {
			i, _ := s.find(sl.hash)
			s.slots[i] = sl
		}
	}
}

func (s *Set) lookup(hash uint64) (int, bool) {
	if (s.used+1)*loadDenom > len(s.slots)*loadNumer {
		s.grow()
	}
	return s.find(hash)
}

func (s *Set) add(i int, hash uint64, at int) {
	s.slots[i] = slot{hash: hash, at: uint32(at), epoch: s.epoch}
	s.used++
}

func (s *Set) Dedupe(text []byte, start int) ([]byte, uint32) {
	added := text[start:]
	hash := maphash.Bytes(s.seed, added)
	i, ok := s.lookup(hash)
	if !ok {
		s.add(i, hash, start)
		return text, uint32(start)
	}
	if at := s.slots[i].at; int(at)+len(added) <= start && bytes.Equal(text[at:int(at)+len(added)], added) {
		return text[:start], at
	}
	return text, uint32(start)
}

func (s *Set) Keep(text []byte, start int) {
	hash := maphash.Bytes(s.seed, text[start:])
	if i, ok := s.lookup(hash); !ok {
		s.add(i, hash, start)
	}
}
