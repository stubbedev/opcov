package index

import (
	"fmt"
	"slices"
	"strings"
)

type Rebuild uint8

const (
	InPlace Rebuild = iota
	NotASource
	Declarations
	FrameworkFacts
)

var rebuildReasons = [...]string{
	InPlace:        "edited in place",
	NotASource:     "not an indexed project source",
	Declarations:   "its declarations changed",
	FrameworkFacts: "its body feeds the framework facts",
}

func (r Rebuild) String() string { return rebuildReasons[r] }

var frameworkBases = []string{eloquentModel, eloquentBuilder, serviceProvider, facade}

const errEdit = "cannot edit %s: %w"

func (x *Index) Edit(path string, contents []byte) (Rebuild, error) {
	i, ok := x.Position(path)
	if !ok {
		return NotASource, nil
	}
	old := x.sources[i]
	edited, err := parse(path, old.Abs, string(contents), everything)
	if err != nil {
		return 0, fmt.Errorf(errEdit, path, err)
	}
	if skeleton(old) != skeleton(edited.source) {
		return Declarations, edited.source.Tree.Close()
	}
	if x.feedsFramework(edited.source) {
		return FrameworkFacts, edited.source.Tree.Close()
	}
	x.symbols.Set(old.Abs, edited.table)
	x.codebase.Set(old.Abs, edited.source.Scan)
	x.sources[i] = edited.source
	if err := old.Tree.Close(); err != nil {
		return 0, fmt.Errorf(errEdit, path, err)
	}
	return InPlace, nil
}

func (x *Index) feedsFramework(s *Source) bool {
	for class := range s.Scan.Classes() {
		if slices.ContainsFunc(frameworkBases, func(base string) bool { return x.hierarchy.Is(class.Name(), base) }) {
			return true
		}
	}
	return false
}

func skeleton(s *Source) string {
	var b strings.Builder
	at := uint32(0)
	for _, body := range functionBodies(s.Tree) {
		b.WriteString(s.Src[at:body.Start])
		at = body.End
	}
	b.WriteString(s.Src[at:])
	return b.String()
}
