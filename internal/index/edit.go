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
	if rebuild := x.rebuild(old, edited.source); rebuild != InPlace {
		return rebuild, edited.source.Tree.Close()
	}
	x.symbols.Set(old.Abs, edited.table)
	x.codebase.Set(old.Abs, edited.source.Scan)
	x.sources[i] = edited.source
	if err := old.Tree.Close(); err != nil {
		return 0, fmt.Errorf(errEdit, path, err)
	}
	return InPlace, nil
}

func (x *Index) rebuild(old, edited *Source) Rebuild {
	switch {
	case skeleton(old) != skeleton(edited):
		return Declarations
	case x.feedsFramework(edited) || declaresModelBodies(old) || declaresModelBodies(edited):
		return FrameworkFacts
	case !slices.Equal(old.includes, edited.includes) || !scripts.SameLoads(old.Parsed(), edited.Parsed()):
		return Includes
	case x.reachesUnscanned(edited):
		return Reaches
	}
	return InPlace
}

func (x *Index) DiffersInBodies(other *Index, paths []string) bool {
	if len(x.read) != len(other.read) || !slices.EqualFunc(x.sources, other.sources, func(a, b *Source) bool { return a.Abs == b.Abs }) {
		return false
	}
	if slices.ContainsFunc(paths, func(path string) bool { _, ok := x.Position(path); return !ok }) {
		return false
	}
	for i, source := range x.sources {
		if source.Src != other.sources[i].Src && x.rebuild(source, other.sources[i]) != InPlace {
			return false
		}
	}
	return true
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
