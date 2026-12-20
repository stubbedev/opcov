package filter

import (
	"iter"
	"strings"
)

const (
	rootComponent    = "/"
	currentComponent = "."
	parentComponent  = ".."
	asciiUpperFirst  = 'A'
	asciiUpperLast   = 'Z'
	asciiLowerFirst  = 'a'
	asciiLowerLast   = 'z'
	asciiDigitFirst  = '0'
	asciiDigitLast   = '9'
	asciiCaseOffset  = asciiLowerFirst - asciiUpperFirst
)

type pathNode struct {
	entry    string
	hasEntry bool
	children map[string]*pathNode
}

type pathSet struct {
	sensitivity CaseSensitivity
	root        pathNode
}

func newPathSet(sensitivity CaseSensitivity) pathSet {
	return pathSet{sensitivity: sensitivity}
}

func (s *pathSet) isEmpty() bool {
	return len(s.root.children) == 0
}

func (s *pathSet) insert(path string) {
	node := &s.root
	for component := range components(path) {
		key := s.sensitivity.fold(component)
		child, found := node.children[key]
		if !found {
			if node.children == nil {
				node.children = make(map[string]*pathNode)
			}
			child = &pathNode{}
			node.children[key] = child
		}
		node = child
	}
	if !node.hasEntry {
		node.entry = path
		node.hasEntry = true
	}
}

func (s *pathSet) firstContaining(file string) (string, bool) {
	node := &s.root
	for component := range components(file) {
		child, found := node.children[s.sensitivity.fold(component)]
		if !found {
			return none, false
		}
		if child.hasEntry {
			return child.entry, true
		}
		node = child
	}
	return none, false
}

func (c CaseSensitivity) fold(component string) string {
	if c == Insensitive {
		return asciiLower(component)
	}
	return component
}

func asciiLower(text string) string {
	folded := []byte(text)
	for i, b := range folded {
		if asciiUpperFirst <= b && b <= asciiUpperLast {
			folded[i] = b + asciiCaseOffset
		}
	}
	return string(folded)
}

func components(path string) iter.Seq[string] {
	return func(yield func(string) bool) {
		rest, absolute := strings.CutPrefix(path, rootComponent)
		if absolute && !yield(rootComponent) {
			return
		}
		first := true
		for segment := range strings.SplitSeq(rest, rootComponent) {
			leading := first && !absolute
			first = false
			if len(segment) == 0 || (segment == currentComponent && !leading) {
				continue
			}
			if !yield(segment) {
				return
			}
		}
	}
}
