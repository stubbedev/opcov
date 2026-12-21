package index

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/hostfs"

	"github.com/stubbedev/opcov/internal/scripts"
)

type Rebuild uint8

const (
	InPlace Rebuild = iota
	NotASource
	Declarations
	FrameworkFacts
	Includes
	Reaches
)

var rebuildReasons = [...]string{
	InPlace:        "edited in place",
	NotASource:     "not an indexed project source",
	Declarations:   "its declarations changed",
	FrameworkFacts: "its body feeds the framework facts",
	Includes:       "it changed which files it includes",
	Reaches:        "it reaches a class the index has not scanned",
}

func (r Rebuild) String() string { return rebuildReasons[r] }

var frameworkBases = []string{EloquentModel, EloquentBuilder, scripts.ServiceProvider, ClassFacade}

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
	if x.feedsFramework(edited.source) || declaresModelBodies(old) || declaresModelBodies(edited.source) {
		return FrameworkFacts, edited.source.Tree.Close()
	}
	if !slices.Equal(old.includes, edited.source.includes) || !scripts.SameLoads(old.Parsed(), edited.source.Parsed()) {
		return Includes, edited.source.Tree.Close()
	}
	if x.reachesUnscanned(edited.source) {
		return Reaches, edited.source.Tree.Close()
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
	if slices.Contains(x.followed, s.Abs) {
		return true
	}
	for class := range s.Scan.Classes() {
		if slices.ContainsFunc(frameworkBases, func(base string) bool { return x.hierarchy.Is(class.Name(), base) }) {
			return true
		}
	}
	return false
}

func (x *Index) reachesUnscanned(s *Source) bool {
	return slices.ContainsFunc(s.References, func(class string) bool {
		if _, known := x.codebase.Class(class); known {
			return false
		}
		_, found := x.project.ClassFile(class)
		return found
	})
}

func (x *Index) Reads(abs string) bool { return x.read[hostfs.Key(abs)] }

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
