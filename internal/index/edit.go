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

type Edited struct {
	Rebuild Rebuild
	Names   Names
}

func (x *Index) Edit(path string, contents []byte) (Edited, error) {
	i, ok := x.Position(path)
	if !ok {
		return Edited{Rebuild: NotASource}, nil
	}
	old := x.sources[i]
	edited, err := parse(path, old.Abs, string(contents), everything)
	if err != nil {
		return Edited{}, fmt.Errorf(errEdit, path, err)
	}
	if rebuild := x.rebuild(old, edited.source); rebuild != InPlace {
		return Edited{Rebuild: rebuild}, edited.source.Tree().Close()
	}
	before, after := map[classMember]string{}, map[classMember]string{}
	old.effects(before)
	written := x.writtenTypes(old)
	x.symbols.Set(old.Abs, edited.table)
	x.codebase.Set(old.Abs, edited.source.Scan)
	x.hierarchy.descent.edited(edited.source.Scan)
	edited.source.retain()
	x.sources[i], x.files[x.fileAt(old.Abs)] = edited.source, edited
	x.written.Delete(path)
	x.statics = x.newStaticState()
	if err := old.release(); err != nil {
		return Edited{}, fmt.Errorf(errEdit, path, err)
	}
	edited.source.effects(after)
	names := Names{}
	x.runningAny(altered(before, after), nil, names)
	x.writtenOtherwise(written, x.writtenTypes(edited.source), names)
	return Edited{Rebuild: InPlace, Names: names}, nil
}

func (x *Index) rebuild(old, edited *Source) Rebuild {
	switch {
	case skeleton(old) != skeleton(edited):
		return Declarations
	case x.extends(edited, frameworkBases) || declaresModelBodies(old) || declaresModelBodies(edited) ||
		!slices.Equal(old.registrations(), edited.registrations()) || !old.hooks().Same(edited.hooks()):
		return FrameworkFacts
	case x.rekeys(x.propertyWrites(old).statics, x.readPropertyWrites(edited).statics):
		return FrameworkFacts
	case !slices.Equal(old.includes, edited.includes) || !scripts.SameLoads(old.Parsed(), edited.Parsed()):
		return Includes
	case x.reachesUnscanned(edited):
		return Reaches
	}
	return InPlace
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
	for _, body := range functionBodies(s.Tree()) {
		b.WriteString(s.Src[at:body.Start])
		at = body.End
	}
	b.WriteString(s.Src[at:])
	return b.String()
}
