package consumers

import (
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	relationColumns        = ":"
	relationNesting        = "."
	relationAlias          = "as"
	eloquentTouches        = `Illuminate\Database\Eloquent\Attributes\Touches`
	propertyTouches        = "touches"
	parameterRelated       = "related"
	parameterRelations     = "relations"
	parameterMorphRelation = "relation"
	methodTouch            = "touch"
	magicPrefix            = "__"
	relationNamePosition   = 1
	morphMapPosition       = 1
)

type relationNaming uint8

const (
	namesRelations relationNaming = iota + 1
	namesFirstRelation
	namesMorphMap
	namesBelongsTo
	namesAttachedTo
)

var (
	relationParameters     = []string{parameterRelations, parameterMorphRelation}
	relationNameParameters = []string{"relationshipName", "relationship"}
	relationNamings        = func() map[string]relationNaming {
		named := map[string]relationNaming{}
		for naming, methods := range map[relationNaming][]string{
			namesRelations: {"with", "load", "loadMissing", "withCount", "loadCount"},
			namesFirstRelation: {
				"withOnly", "has", "orHas", "doesntHave", "orDoesntHave", "whereHas", "withWhereHas", "orWhereHas", "whereDoesntHave", "orWhereDoesntHave",
				"hasMorph", "orHasMorph", "doesntHaveMorph", "orDoesntHaveMorph", "whereHasMorph", "orWhereHasMorph", "whereDoesntHaveMorph", "orWhereDoesntHaveMorph",
				"whereRelation", "withWhereRelation", "orWhereRelation", "whereDoesntHaveRelation", "orWhereDoesntHaveRelation",
				"whereMorphRelation", "orWhereMorphRelation", "whereMorphDoesntHaveRelation", "orWhereMorphDoesntHaveRelation",
				"whereMorphedTo", "whereNotMorphedTo", "orWhereMorphedTo", "orWhereNotMorphedTo",
				"withAggregate", "withMax", "withMin", "withSum", "withAvg", "withExists",
				"loadAggregate", "loadMax", "loadMin", "loadSum", "loadAvg", "loadExists",
			},
			namesMorphMap:   {"loadMorph", "loadMorphAggregate", "loadMorphCount", "loadMorphMax", "loadMorphMin", "loadMorphSum", "loadMorphAvg"},
			namesBelongsTo:  {"whereBelongsTo", "orWhereBelongsTo"},
			namesAttachedTo: {"whereAttachedTo", "orWhereAttachedTo"},
		} {
			for _, method := range methods {
				named[strings.ToLower(method)] = naming
			}
		}
		return named
	}()
	touchingEvents    = []string{"saved", "deleted", "restored"}
	lifecyclePrefixes = []string{prefixBoot, prefixInitialize, index.PrefixScope}
)

func (n relationNaming) models() modelKinds {
	if n == namesBelongsTo || n == namesAttachedTo {
		return modelInstances | modelQueries
	}
	return modelInstances | modelQueries | modelCollections
}

type relationPath []string

func pathOf(written string) relationPath {
	named, _, _ := strings.Cut(written, relationColumns)
	words := strings.Fields(named)
	if len(words) != 1 && (len(words) != 3 || !strings.EqualFold(words[1], relationAlias)) {
		return nil
	}
	steps := strings.Split(words[0], relationNesting)
	if slices.Contains(steps, "") {
		return nil
	}
	return steps
}

func keyPath(key attributeKey) relationPath {
	if !key.named {
		return nil
	}
	return relationPath{key.name}
}

func relationPaths(t types.Type) []relationPath {
	if t.IsNil() {
		return []relationPath{nil}
	}
	var paths []relationPath
	for atom := range t.Atoms() {
		if text, ok := literalText(atom); ok {
			paths = append(paths, pathOf(text))
			continue
		}
		switch atom.Kind() {
		case types.KindShape, types.KindList, types.KindArray:
			if atom.Kind() == types.KindShape && atom.Unsealed() {
				paths = append(paths, nil)
			}
			for key, value := range arrayItems(atom) {
				switch text, named := literalText(key); {
				case named:
					paths = append(paths, pathOf(text))
				case key.IsNil() || key.Kind() == types.KindInt || key.Kind() == types.KindIntLit:
					paths = append(paths, relationPaths(value)...)
				default:
					paths = append(paths, nil)
				}
			}
		case types.KindNull, types.KindCallable, types.KindNever:
		case types.KindNamed:
			if !strings.EqualFold(atom.Class(), token.TextClosure) {
				paths = append(paths, nil)
			}
		default:
			paths = append(paths, nil)
		}
	}
	return paths
}

type RelationUse struct {
	Models Classes
	Path   relationPath
}

func (r RelationUse) appendWords(words []string) []string {
	if r.Path == nil {
		return append(words, unknownAttribute)
	}
	for _, step := range r.Path {
		words = append(words, strings.ToLower(step))
	}
	return words
}

func (r RelationUse) forCopy(user, parent string) Reference {
	r.Models = r.Models.forCopy(user, parent)
	return r
}

func relationUses(models Classes, paths []relationPath) []Reference {
	slices.SortFunc(paths, slices.Compare)
	paths = slices.CompactFunc(paths, slices.Equal)
	found := make([]Reference, len(paths))
	for i, path := range paths {
		found[i] = RelationUse{Models: models, Path: path}
	}
	return found
}

func (c *collector) methodRelations(object ast.Expr, member string, args ast.ArgList) []Reference {
	receiver := c.typeOf(object.ID())
	found := c.factoryRelations(receiver, member, args)
	naming, ok := fold.Lookup(relationNamings, member)
	if !ok {
		return found
	}
	if models, ok := c.eloquentModels(receiver, naming.models()); ok {
		found = append(found, c.relationsNamed(naming, models, args)...)
	}
	return found
}

func (c *collector) staticRelations(classes Classes, member string, args ast.ArgList) []Reference {
	naming, ok := fold.Lookup(relationNamings, member)
	models := c.modelClasses(classes)
	if !ok || len(models.Known) == 0 && !models.Open {
		return nil
	}
	return c.relationsNamed(naming, models, args)
}

func (c *collector) relationsNamed(naming relationNaming, models Classes, args ast.ArgList) []Reference {
	switch naming {
	case namesRelations:
		return relationUses(models, c.writtenPaths(args, everyPosition))
	case namesFirstRelation:
		return relationUses(models, c.writtenPaths(args, firstPosition))
	case namesMorphMap:
		return append(relationUses(models, c.writtenPaths(args, firstPosition)), c.morphed(args)...)
	case namesBelongsTo, namesAttachedTo:
		return relationUses(models, c.belonging(naming, args))
	}
	panic(naming)
}

func (c *collector) writtenPaths(args ast.ArgList, wanted positions) []relationPath {
	var paths []relationPath
	for _, t := range c.argumentTypes(args, relationParameters, wanted) {
		paths = append(paths, relationPaths(t)...)
	}
	return paths
}

func (c *collector) morphed(args ast.ArgList) []Reference {
	given, ok := scripts.Argument(args, c.source.Src, morphMapPosition, parameterRelations)
	if !ok {
		return nil
	}
	unknown := RelationUse{Models: unknownClasses()}
	byModel := c.typeOf(given.ID())
	if byModel.IsNil() {
		return []Reference{unknown}
	}
	var found []Reference
	for atom := range byModel.Atoms() {
		if atom.Kind() != types.KindShape && atom.Kind() != types.KindArray {
			found = append(found, unknown)
			continue
		}
		for key, value := range arrayItems(atom) {
			models := unknownClasses()
			if class, ok := literalText(key); ok {
				models = knownClasses(class)
			}
			found = append(found, relationUses(models, relationPaths(value))...)
		}
	}
	return found
}

func (c *collector) belonging(naming relationNaming, args ast.ArgList) []relationPath {
	if named := c.namedPaths(args); named != nil {
		return named
	}
	given, ok := scripts.Argument(args, c.source.Src, 0, parameterRelated)
	if naming == namesAttachedTo || !ok {
		return []relationPath{nil}
	}
	related, eloquent := c.eloquentModels(c.typeOf(given.ID()), modelInstances|modelCollections)
	var paths []relationPath
	if related.Open || !eloquent {
		paths = append(paths, nil)
	}
	for _, model := range related.Known {
		paths = append(paths, relationPath{camel(index.ShortName(model))})
	}
	return paths
}

func (c *collector) namedPaths(args ast.ArgList) []relationPath {
	var paths []relationPath
	for _, key := range c.namedKeys(args, relationNamePosition, relationNameParameters) {
		paths = append(paths, keyPath(key))
	}
	return paths
}

func (c *collector) factoryRelations(receiver types.Type, member string, args ast.ArgList) []Reference {
	relation, ok := factoryRelation(member)
	if !ok {
		return nil
	}
	models, ok := c.eloquentModels(receiver, modelFactories)
	if !ok {
		return nil
	}
	if relation == "" {
		paths := c.namedPaths(args)
		if paths == nil {
			paths = []relationPath{nil}
		}
		return relationUses(models, paths)
	}
	declares := func(factory string) bool {
		_, declared := c.h.Lookup(target.Method, factory, member)
		return declared
	}
	if slices.ContainsFunc(classesOf(receiver, c.this(), readObjects).Known, declares) {
		return nil
	}
	return relationUses(models, []relationPath{{camel(relation)}})
}

func camel(name string) string { return lowerFirst(studly(name)) }

func lowerFirst(word string) string {
	first, size := utf8.DecodeRuneInString(word)
	if size == 0 {
		return word
	}
	return string(unicode.ToLower(first)) + word[size:]
}

type relationKind uint8

const (
	noRelation relationKind = iota
	possibleRelation
	typedRelation
)

type relationship struct {
	kind    relationKind
	related []string
}

func relationshipOf(h *index.Hierarchy, look codex.Lookup) relationship {
	member := look.Member()
	if member.Kind() != symbols.Method || member.Origin() == codex.PseudoMethod {
		return relationship{}
	}
	var related []string
	if inferred, ok := h.Related(look.Declaring().Name(), look.Name()); ok {
		related = []string{h.Canonical(inferred.Model)}
	}
	dst := types.NewArena()
	declared := look.Type(dst)
	if !declared.IsNil() {
		for atom := range declared.Atoms() {
			k, ok := h.Class(atom.Class())
			if atom.Kind() != types.KindNamed || !ok || !h.Exists(index.EloquentRelation) || !h.Is(atom.Class(), index.EloquentRelation) {
				continue
			}
			if named, ok := templatedModels(h, dst, k, atom, relationModels, ""); ok && len(named.Known) > 0 {
				return relationship{kind: typedRelation, related: named.Known}
			}
			return relationship{kind: typedRelation, related: related}
		}
		return relationship{}
	}
	if related != nil {
		return relationship{kind: typedRelation, related: related}
	}
	for param := range member.Params() {
		if param.Flags()&(symbols.Optional|symbols.Variadic) == 0 {
			return relationship{}
		}
	}
	if _, framework := h.Declaring(target.Method, index.EloquentModel, look.Name()); framework {
		return relationship{}
	}
	return relationship{kind: possibleRelation}
}

func relatedClasses(h *index.Hierarchy, models Classes, relation string) Classes {
	found := Classes{Open: models.Open}
	add := func(r relationship) {
		found.Known = append(found.Known, r.related...)
		found.Open = found.Open || r.kind == possibleRelation || r.kind == typedRelation && len(r.related) == 0
	}
	for _, model := range models.Known {
		if relation != "" {
			if look, ok := h.Lookup(target.Method, model, relation); ok {
				add(relationshipOf(h, look))
			}
			continue
		}
		if k, ok := h.Class(model); ok {
			for look := range k.Members() {
				add(relationshipOf(h, look))
			}
		}
	}
	return found.with(found.Known)
}

type relationStep struct {
	name     string
	on, next Classes
}

type relationNamed struct {
	unnamed bool
	steps   func() []relationStep
}

func namedRelation(h *index.Hierarchy, models Classes, path relationPath) relationNamed {
	return relationNamed{unnamed: path == nil, steps: sync.OnceValue(func() []relationStep { return followRelation(h, models, path) })}
}

func followRelation(h *index.Hierarchy, models Classes, path relationPath) []relationStep {
	if path == nil {
		return []relationStep{{on: models, next: relatedClasses(h, models, "")}}
	}
	var steps []relationStep
	for _, name := range path {
		next := relatedClasses(h, models, name)
		steps = append(steps, relationStep{name: name, on: models, next: next})
		if len(next.Known) == 0 {
			break
		}
		models = next
	}
	return steps
}

func (relationNamed) occurs() {}

func (r relationNamed) reached(reaches func(relationStep) (target.Resolution, bool)) (target.Resolution, bool) {
	best, found := target.Resolution(0), false
	for _, step := range r.steps() {
		if reached, ok := reaches(step); ok && (!found || reached < best) {
			best, found = reached, true
		}
	}
	if r.unnamed {
		best = target.Unresolved(target.UnknownName)
	}
	return best, found
}

func fetchedModels(f *framework, o occurrence, methods []string, fetches func(Classes) (target.Resolution, bool)) (target.Resolution, bool) {
	switch at := o.(type) {
	case called:
		if listed(methods, at.member) {
			return fetches(at.query)
		}
	case accessedAttribute:
		if at.key.named && at.access.meets(attributeGet) {
			return fetches(relatedClasses(f.h, at.models, at.key.name))
		}
	case relationNamed:
		return at.reached(func(step relationStep) (target.Resolution, bool) { return fetches(step.next) })
	}
	return 0, false
}

type modelRelation struct {
	owner string
	name  string
	sure  target.Resolution
}

func (m modelRelation) reached(f *framework, o occurrence) (target.Resolution, bool) {
	owned := func(models Classes) (target.Resolution, bool) {
		return models.matching(func(candidate string) bool { return declares(f.h, candidate, m.owner, m.name) })
	}
	switch at := o.(type) {
	case accessedAttribute:
		if !at.access.meets(attributeGet) || at.key.named && !strings.EqualFold(at.key.name, m.name) {
			return 0, false
		}
		sure := m.sure
		if !at.key.named {
			sure = target.Unresolved(target.UnknownName)
		}
		r, ok := owned(at.models)
		return r.Max(sure), ok
	case relationNamed:
		r, ok := at.reached(func(step relationStep) (target.Resolution, bool) {
			if step.name != "" && !strings.EqualFold(step.name, m.name) {
				return 0, false
			}
			return owned(step.on)
		})
		return r.Max(m.sure), ok
	}
	return 0, false
}

func (m modelRelation) needles(*framework) []string { return []string{m.name, unknownAttribute} }

func (f *framework) relationTriggers(class, method string) []trigger {
	if !f.basedOn(class, index.EloquentModel) && !f.h.IsTrait(class) {
		return nil
	}
	look, ok := f.h.Lookup(target.Method, class, method)
	if !ok || look.Member().Flags()&symbols.Static != 0 || accessorNamed(look) || strings.HasPrefix(look.Name(), magicPrefix) {
		return nil
	}
	name := look.Name()
	if slices.ContainsFunc(lifecyclePrefixes, func(prefix string) bool { return len(name) > len(prefix) && strings.HasPrefix(name, prefix) }) {
		return nil
	}
	sure := target.Typed
	switch relationshipOf(f.h, look).kind {
	case noRelation:
		return nil
	case possibleRelation:
		sure = target.ByName
	case typedRelation:
	}
	occasions := []occasion{modelRelation{owner: class, name: name, sure: sure}}
	if slices.Contains(f.touched(class), name) {
		occasions = append(occasions, modelCallsOn(class, touchingEvents)...)
	}
	return []trigger{{occasions: occasions, resolution: target.Typed}}
}

func (f *framework) touched(model string) []string {
	return f.listedOn(model, propertyTouches, eloquentTouches)
}

func (f *framework) touchingChildren(model string) []occasion {
	var occasions []occasion
	for _, child := range f.h.Descendants(index.EloquentModel) {
		touches := slices.ContainsFunc(f.touched(child), func(relation string) bool {
			return slices.ContainsFunc(relatedClasses(f.h, knownClasses(child), relation).Known, func(related string) bool {
				return f.h.Exists(related) && f.h.Is(related, model)
			})
		})
		if touches {
			occasions = append(occasions, modelCallsOn(child, touchingEvents)...)
		}
	}
	return occasions
}
