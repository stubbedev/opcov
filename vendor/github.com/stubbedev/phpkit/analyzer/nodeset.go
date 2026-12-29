package analyzer

import "github.com/stubbedev/phpkit/ast"

// nodeSet is a set of nodes of a tree that is emptied at the cost of what it
// holds.
type nodeSet struct {
	held  []ast.NodeID
	words []uint64
}

func (s *nodeSet) add(id ast.NodeID) {
	word := int(id / wordBits)
	if word >= len(s.words) {
		s.words = append(s.words, make([]uint64, word+1-len(s.words))...)
	}
	s.words[word] |= 1 << (id % wordBits)
	s.held = append(s.held, id)
}

func (s *nodeSet) has(id ast.NodeID) bool {
	word := int(id / wordBits)
	return word < len(s.words) && s.words[word]&(1<<(id%wordBits)) != 0
}

func (s *nodeSet) reset() {
	for _, id := range s.held {
		s.words[id/wordBits] = 0
	}
	s.held = s.held[:0]
}
