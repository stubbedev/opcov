package laravel

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	wherePrefix        = "where"
	accessorPrefix     = "get"
	accessorSuffix     = "Attribute"
	relationResultArg  = 2
	wordSeparator      = "_"
	relationCount      = "_count"
	dynamicWhereParam  = "parameters"
	encryptedCast      = "encrypted"
	queryMethod        = "query"
	newQueryMethod     = "newQuery"
	newModelQuery      = "newModelQuery"
	newQueryNoScopes   = "newQueryWithoutScopes"
	newQueryNoRelation = "newQueryWithoutRelationships"
	newQueryNoScope    = "newQueryWithoutScope"
	newQueryToRestore  = "newQueryForRestoration"
	withMethod         = "with"
	onMethod           = "on"
	onWriteConnection  = "onWriteConnection"
	getMethod          = "get"
	findMethod         = "find"
	findManyMethod     = "findMany"
	findOrFailMethod   = "findOrFail"
	findOrNewMethod    = "findOrNew"
	findOrMethod       = "findOr"
	hydrateMethod      = "hydrate"
	fromQueryMethod    = "fromQuery"
	chunkMethod        = "chunk"
	chunkByIDMethod    = "chunkById"
	chunkByIDDesc      = "chunkByIdDesc"
	chunkCallbackParam = 1
	chunkPageParam     = "page"
	chunkRowsParam     = "rows"
	newCollection      = "newCollection"
	modelTemplate      = "TModel"
)

const (
	castInt               = "int"
	castInteger           = "integer"
	castTimestamp         = "timestamp"
	castReal              = "real"
	castFloat             = "float"
	castDouble            = "double"
	castDecimal           = "decimal"
	castString            = "string"
	castBool              = "bool"
	castBoolean           = "boolean"
	castObject            = "object"
	castArray             = "array"
	castJSON              = "json"
	castCollection        = "collection"
	castDate              = "date"
	castDatetime          = "datetime"
	castImmutableDate     = "immutable_date"
	castImmutableDatetime = "immutable_datetime"
	castUsingMethod       = "castUsing"
	castGetMethod         = "get"
)

type castOf func(t typing, column discovery.Column) types.Type

func intCast(t typing, column discovery.Column) types.Type {
	if column.Type == discovery.ColumnInt || column.Type == discovery.ColumnNonNegativeInt {
		return t.originalType(column)
	}
	return t.arena.Int()
}
func floatCast(t typing, _ discovery.Column) types.Type   { return t.arena.Float() }
func decimalCast(t typing, _ discovery.Column) types.Type { return t.arena.String(types.Numeric) }
func stringCast(t typing, _ discovery.Column) types.Type  { return t.arena.String(0) }
func boolCast(t typing, _ discovery.Column) types.Type    { return t.arena.Bool() }
func objectCast(t typing, _ discovery.Column) types.Type {
	return t.arena.Named(token.TextStdClass, types.Exact)
}

func arrayCast(t typing, _ discovery.Column) types.Type {
	return t.arena.Array(t.benevolentKey(), t.arena.Mixed(types.MixedAny), types.MaybeEmpty)
}

func collectionCast(t typing, _ discovery.Column) types.Type {
	return t.mixedGeneric(discovery.ClassCollection)
}

func arrayObjectCast(t typing, _ discovery.Column) types.Type {
	return t.mixedGeneric(classArrayObject)
}

func stringableCast(t typing, _ discovery.Column) types.Type {
	return t.arena.Named(classStringable, types.Exact)
}

func carbonCast(t typing, _ discovery.Column) types.Type {
	return t.arena.Named(classCarbon, types.Exact)
}

func immutableCast(t typing, _ discovery.Column) types.Type {
	return t.arena.Named(classCarbonImmutable, types.Exact)
}

func asCollectionCast(t typing, _ discovery.Column) types.Type {
	collection := t.arena.Named(discovery.ClassCollection, types.Exact, t.benevolentKey(), t.arena.Mixed(types.MixedAny))
	return t.arena.Benevolent(collection, t.arena.Null())
}

func (t typing) benevolentKey() types.Type {
	return t.arena.Benevolent(t.arena.Int(), t.arena.String(0))
}

func (t typing) mixedGeneric(class string) types.Type {
	return t.arena.Named(class, types.Exact, t.arena.ArrayKey(), t.arena.Mixed(types.MixedAny))
}

var castTypes = map[string]castOf{
	castInt: intCast, castInteger: intCast, castTimestamp: intCast,
	castReal: floatCast, castFloat: floatCast, castDouble: floatCast,
	castDecimal: decimalCast, castString: stringCast, castBool: boolCast, castBoolean: boolCast, castObject: objectCast,
	castArray: arrayCast, castJSON: arrayCast, castCollection: collectionCast,
	castDate: carbonCast, castDatetime: carbonCast, castImmutableDate: immutableCast, castImmutableDatetime: immutableCast,
	discovery.ClassAsArrayObject: arrayObjectCast, discovery.ClassAsEncryptedArrayObject: arrayObjectCast,
	discovery.ClassAsCollection: asCollectionCast, discovery.ClassAsEncryptedCollection: asCollectionCast,
	discovery.ClassAsStringable: stringableCast,
}

var modelQueries = [...]string{
	queryMethod, newQueryMethod, newModelQuery, newQueryNoScopes, newQueryNoRelation, newQueryNoScope, newQueryToRestore,
	withMethod, onMethod, onWriteConnection,
}

func (r *resolver) eloquentReturns() []extension.Return {
	return []extension.Return{
		{On: extension.Callees(classModel, modelQueries[:]...), Of: r.query},
		{On: slices.Concat(
			extension.Callees(classEloquentBuilder, collectedFinds[:]...),
			extension.Callees(classEloquentBuilder, hydrateMethod, fromQueryMethod),
			extension.Callees(classRelation, collectedFinds[:]...),
		), Of: r.collectedRows},
	}
}

func (r *resolver) eloquentParameterTypes() []extension.ParameterType {
	return []extension.ParameterType{
		{On: extension.Callees(classEloquentBuilder, chunkMethod, chunkByIDMethod, chunkByIDDesc), Of: r.chunkCallback},
	}
}

func (r *resolver) chunkCallback(c analyzer.Call, param int) (types.Type, bool) {
	if param != chunkCallbackParam {
		return types.Type{}, false
	}
	model := r.concreteArg(c.Receiver, classEloquentBuilder)
	if model.Kind() != types.KindNamed {
		return types.Type{}, false
	}
	k, ok := r.cb.Class(model.Class())
	if !ok {
		return types.Type{}, false
	}
	dst := c.Arena
	return dst.Callable(types.CallableSpec{Signature: true, Params: []types.Type{
		dst.Param(types.ParamSpec{Type: dst.Import(r.collectionOf(k, model)), Name: chunkRowsParam}),
		dst.Param(types.ParamSpec{Type: dst.Int(), Name: chunkPageParam}),
	}, Return: dst.Mixed(types.MixedAny)}), true
}

var collectedFinds = [...]string{getMethod, findMethod, findManyMethod, findOrFailMethod, findOrNewMethod, findOrMethod}

func (r *resolver) collectedRows(c analyzer.Call) (types.Type, bool) {
	return r.modelCollections(c.Arena, c.Returns)
}

func (r *resolver) modelCollections(dst *types.Arena, t types.Type) (types.Type, bool) {
	replaced := false
	out := dst.Map(t, func(atom types.Type) (types.Type, bool) {
		model, ok := r.collectedModel(atom)
		if !ok {
			return types.Type{}, false
		}
		var collections []types.Type
		for related := range model.Atoms() {
			switch related.Kind() {
			case types.KindNamed:
				collections = append(collections, r.modelCollectionOf(related.Class(), related))
			case types.KindIntersection:
				classed := r.withoutObjectShapes(related)
				for part := range related.Elems() {
					if part.Kind() == types.KindNamed {
						collections = append(collections, r.modelCollectionOf(part.Class(), classed))
					}
				}
			}
		}
		if len(collections) == 0 {
			return atom, true
		}
		replaced = true
		return dst.Import(r.arena.Union(collections...)), true
	})
	return out, replaced
}

func (r *resolver) collectedModel(atom types.Type) (types.Type, bool) {
	if atom.Kind() != types.KindNamed {
		return types.Type{}, false
	}
	lifted := atom
	if !strings.EqualFold(atom.Class(), classEloquentCollect) {
		var ok bool
		if lifted, ok = r.cb.Lift(r.arena, atom, classEloquentCollect); !ok {
			return types.Type{}, false
		}
	}
	if lifted.Len() != 2 {
		return types.Type{}, false
	}
	return lifted.At(1), true
}

func (r *resolver) withoutObjectShapes(intersection types.Type) types.Type {
	parts := make([]types.Type, 0, intersection.Len())
	for part := range intersection.Elems() {
		if part.Kind() != types.KindObject && part.Kind() != types.KindObjectShape {
			parts = append(parts, part)
		}
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return r.arena.Intersection(parts...)
}

func (r *resolver) modelCollectionOf(class string, model types.Type) types.Type {
	if k, ok := r.cb.Class(class); ok {
		return r.collectionOf(k, model)
	}
	return eloquentCollectionOf(r.arena, model)
}

func eloquentCollectionOf(dst *types.Arena, model types.Type) types.Type {
	return dst.Named(classEloquentCollect, types.Exact, dst.Int(), model)
}

func (r *resolver) collectionOf(k codex.Class, model types.Type) types.Type {
	return r.arena.Map(r.declaredCollection(k), func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindIntersection:
			return types.Type{}, false
		case types.KindNamed:
			if collection, ok := r.cb.Class(atom.Class()); ok && collection.Extends(classEnumerable) {
				return r.modelCollection(collection, model), true
			}
			if strings.EqualFold(atom.Class(), classEloquentCollect) {
				return eloquentCollectionOf(r.arena, model), true
			}
		}
		return r.arena.Map(atom, extension.Late(model)), true
	})
}

func (r *resolver) declaredCollection(k codex.Class) types.Type {
	look, ok := k.Method(newCollection)
	if !ok {
		return r.arena.Named(classEloquentCollect, types.Exact)
	}
	if strings.EqualFold(look.Declaring().Name(), classHasCollection) {
		if collection, ok := r.collectedBy(k); ok {
			return r.arena.Named(collection, types.Exact)
		}
	}
	if declared := look.Type(r.arena); !declared.IsNil() {
		return declared
	}
	return r.arena.Mixed(types.MixedAny)
}

func (r *resolver) collectedBy(k codex.Class) (string, bool) {
	for class := k; ; {
		if collection, ok := collectionAttribute(class.Decl()); ok {
			return lexer.TrimLeadingSeparator(collection), collection != token.TextNone
		}
		parent, ok := r.cb.Class(class.Decl().Parent())
		if !ok {
			return token.TextNone, false
		}
		class = parent
	}
}

func collectionAttribute(decl codex.ClassLike) (string, bool) {
	attr, ok := attributeNamed(decl.Attributes(), classCollectedBy)
	if !ok {
		return token.TextNone, false
	}
	for arg := range attr.Args().Elems() {
		if arg.Key().Kind() == types.KindIntLit {
			collection, _ := arg.Value().StringValue()
			return collection, true
		}
	}
	return token.TextNone, false
}

func (r *resolver) modelCollection(collection codex.Class, model types.Type) types.Type {
	templates := slices.Collect(collection.Decl().Templates())
	switch {
	case len(templates) == 2:
		return r.arena.Named(collection.Name(), types.Exact, r.arena.Int(), model)
	case len(templates) == 1 && templates[0].Name() == modelTemplate:
		return r.arena.Named(collection.Name(), types.Exact, model)
	}
	return r.arena.Named(collection.Name(), types.Exact)
}

func (r *resolver) query(c analyzer.Call) (types.Type, bool) {
	k, ok := r.cb.Class(c.Callee.Class)
	if !ok {
		return types.Type{}, false
	}
	b := r.builder(k)
	if strings.EqualFold(b.Class(), classEloquentBuilder) {
		return types.Type{}, false
	}
	return c.Arena.Import(b), true
}

func (r *resolver) builder(k codex.Class) types.Type {
	return r.builders.Get(k.Name(), func() types.Type { return r.builderOf(k) })
}

func (r *resolver) builderOf(k codex.Class) types.Type {
	model := r.arena.Named(k.Name(), types.Exact)
	class := modelBuilder(r.cb, k, r.arena)
	if b, ok := r.cb.Class(class); ok && extension.Generic(b) {
		return r.arena.Named(b.Name(), types.Exact, model)
	}
	return r.arena.Named(class, types.Exact)
}

func (r *resolver) modelMethod(k codex.Class, name string) analyzer.ResolvedMethod {
	model := r.arena.Named(k.Name(), types.Exact)
	b := r.builder(k)
	target, typed := r.cb.Class(b.Class())
	if m, ok := r.scope(k, name); ok && (!typed || !declaresPublic(target, name)) {
		return returning(r.arena, m, b)
	}
	if typed {
		if m, ok := r.forward(target, name, r.onBuilder(target, b, model)); ok {
			return m
		}
	}
	if extension.HasPrefixFold(name, wherePrefix) {
		return analyzer.ResolvedMethod{Callable: extension.Variadic(r.arena, dynamicWhereParam, b)}
	}
	return analyzer.ResolvedMethod{}
}

func declaresPublic(k codex.Class, method string) bool {
	look, ok := k.Method(method)
	return ok && look.Member().Origin() != codex.PseudoMethod && look.Visibility() == symbols.Public
}

func (r *resolver) relationMethod(dst *types.Arena, x analyzer.MemberAccess) (analyzer.ResolvedMethod, bool) {
	if x.Receiver.Kind() != types.KindNamed {
		return analyzer.ResolvedMethod{}, false
	}
	lifted, ok := r.cb.Lift(dst, x.Receiver, classRelation)
	if !ok || lifted.Len() == 0 || lifted.At(0).Kind() != types.KindNamed {
		return analyzer.ResolvedMethod{}, false
	}
	model, ok := r.cb.Class(lifted.At(0).Class())
	if !ok || !model.Extends(classModel) {
		return analyzer.ResolvedMethod{}, false
	}
	m := r.methods.Get(model.Name(), x.Name, func() analyzer.ResolvedMethod { return r.method(model, x.Name) })
	if m.Callable.IsNil() {
		return analyzer.ResolvedMethod{}, false
	}
	if r.returnsBuilder(m.Callable) {
		return returning(dst, m, x.Receiver), true
	}
	return extension.ImportedMethod(dst, m)
}

func (r *resolver) returnsBuilder(callable types.Type) bool {
	ret := callable.Return()
	if ret.IsNil() {
		return false
	}
	for atom := range ret.Atoms() {
		if atom.Kind() != types.KindNamed || !r.cb.Extends(atom.Class(), classEloquentBuilder) {
			return false
		}
	}
	return true
}

func (r *resolver) onBuilder(target codex.Class, b, model types.Type) forwarding {
	own := target.Binding(r.arena, b)
	eloquent, ok := r.cb.Class(classEloquentBuilder)
	if !ok {
		return forwarding{bind: own, self: b, sig: through{target}}
	}
	ancestor := eloquent.Binding(r.arena, r.arena.Named(eloquent.Name(), types.Exact, model))
	return forwarding{self: b, hooked: r.arena.Named(eloquent.Name(), types.Exact, model), sig: through{eloquent}, bind: func(atom types.Type) (types.Type, bool) {
		if t, ok := own(atom); ok {
			return t, true
		}
		return ancestor(atom)
	}}
}

func (r *resolver) property(k codex.Class, name string) types.Type {
	if !k.Extends(classModel) {
		return r.mixedInProperty(k, name)
	}
	words := strings.ReplaceAll(name, wordSeparator, token.TextNone)
	if look, ok := k.Method(accessorPrefix + words + accessorSuffix); ok {
		t, _ := r.bound(look.Type(r.arena), r.plain(k))
		return t
	}
	if look, ok := k.Method(words); ok {
		if t := look.Type(r.arena); t.Kind() == types.KindNamed && r.cb.Extends(t.Class(), classAttribute) {
			if read := r.attributeType(k, look); !read.stored {
				return read.typ
			}
		}
	}
	if t := r.databaseProperty(k, name); !t.IsNil() {
		return t
	}
	if strings.HasSuffix(name, relationCount) {
		return r.relationCount(k, name)
	}
	if look, ok := k.Method(name); ok {
		return r.relation(k, look)
	}
	return types.Type{}
}

func (r *resolver) mixedInProperty(k codex.Class, name string) types.Type {
	for decl := range extension.Declarations(k) {
		for m := range decl.Mixins() {
			if m.Kind() != types.KindNamed {
				continue
			}
			model, ok := r.cb.Class(m.Class())
			if !ok || !model.Extends(classModel) {
				continue
			}
			if t := r.property(model, name); !t.IsNil() {
				return t
			}
		}
	}
	return types.Type{}
}

func (r *resolver) relationCount(k codex.Class, name string) types.Type {
	relation, _, _ := strings.Cut(name, relationCount)
	for _, method := range [...]string{strings.ReplaceAll(relation, wordSeparator, token.TextNone), relation} {
		if look, ok := k.Method(method); ok && look.Member().Origin() != codex.PseudoMethod && r.returnsRelation(look.Type(r.arena)) {
			return r.arena.IntRange(types.Range{HasMin: true})
		}
	}
	return types.Type{}
}

func (r *resolver) returnsRelation(t types.Type) bool {
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindNamed || !r.cb.Extends(atom.Class(), classRelation) {
			return false
		}
	}
	return true
}

func (r *resolver) concreteArg(t types.Type, ancestor string) types.Type {
	lifted, ok := r.cb.Lift(r.arena, t, ancestor)
	if !ok || lifted.Len() == 0 {
		return types.Type{}
	}
	arg := lifted.At(0)
	if types.HasTemplate(arg) || arg.Kind() == types.KindMixed {
		return types.Type{}
	}
	return arg
}

func CastType(dst *types.Arena, cb *codex.Codebase, cast string, column discovery.Column) types.Type {
	return typing{cb: cb, arena: dst}.castType(cast, column)
}

func (t typing) castType(cast string, column discovery.Column) types.Type {
	name, arguments := castName(cast), castArguments(cast)
	if of, ok := castTypes[name]; ok {
		return of(t, column)
	}
	k, ok := t.cb.Class(name)
	if !ok {
		return t.originalType(column)
	}
	if k.Decl().Kind() == symbols.Enum {
		return t.arena.Named(k.Name(), types.Exact)
	}
	self := t.arena.Named(k.Name(), types.Exact)
	if using, ok := t.castUsing(k, arguments); ok {
		k, self = t.castUsingObject(k, self, using)
	}
	switch {
	case k.Extends(classCastsAttributes):
		look, ok := k.Method(castGetMethod)
		if !ok {
			return types.Type{}
		}
		got, bound := t.bound(look.Type(t.arena), forwarding{bind: k.Binding(t.arena, self), self: self, sig: inherited{}})
		if !bound {
			return types.Type{}
		}
		if types.HasTemplate(got) {
			return t.arena.Mixed(types.MixedAny)
		}
		return got
	case k.Extends(classCastsInbound):
		return t.originalType(column)
	}
	return t.arena.Mixed(types.MixedAny)
}

func (t typing) castUsingObject(castable codex.Class, self, using types.Type) (codex.Class, types.Type) {
	for atom := range using.Atoms() {
		if atom.Kind() != types.KindNamed {
			continue
		}
		if k, ok := t.cb.Class(atom.Class()); ok {
			return k, atom
		}
	}
	return castable, self
}

// Caster gives the object that converts an attribute with the cast. It gives
// none when castUsing() may return something other than a known class.
func Caster(dst *types.Arena, cb *codex.Codebase, cast string) (types.Type, bool) {
	t := typing{cb: cb, arena: dst}
	k, ok := cb.Class(castName(cast))
	if !ok {
		return types.Type{}, false
	}
	using, ok := t.castUsing(k, castArguments(cast))
	if !ok {
		return dst.Named(k.Name(), types.Exact), true
	}
	casters := make([]types.Type, 0, using.NumAtoms())
	for atom := range using.Atoms() {
		caster, ok := casterObject(dst, atom)
		if !ok {
			return types.Type{}, false
		}
		casters = append(casters, caster)
	}
	return dst.Union(casters...), true
}

func casterObject(dst *types.Arena, using types.Type) (types.Type, bool) {
	switch using.Kind() {
	case types.KindNamed:
		return using, true
	case types.KindClassStringLit:
		return dst.Named(using.Class(), types.Exact), true
	case types.KindClassString:
		of := using.Of()
		return of, !of.IsNil() && of.Kind() == types.KindNamed
	}
	return types.Type{}, false
}

func (t typing) castUsing(castable codex.Class, arguments []string) (types.Type, bool) {
	if !castable.Extends(classCastable) {
		return types.Type{}, false
	}
	look, ok := castable.Method(castUsingMethod)
	if !ok {
		return types.Type{}, false
	}
	given := t.castUsingTemplates(look, arguments)
	return t.arena.Map(look.Type(t.arena), func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindTemplate {
			return types.Type{}, false
		}
		if bound, ok := given[atom.Name()]; ok {
			return bound, true
		}
		if bound := atom.Bound(); !bound.IsNil() {
			return bound, true
		}
		return t.arena.Mixed(types.MixedAny), true
	}), true
}

func (t typing) castUsingTemplates(look codex.Lookup, arguments []string) map[string]types.Type {
	given := map[string]types.Type{}
	for param := range look.Params() {
		for atom := range param.Type().Atoms() {
			if atom.Kind() != types.KindShape {
				continue
			}
			for item := range atom.Elems() {
				at := item.Key().IntValue()
				if item.Key().Kind() != types.KindIntLit || at < 0 || at >= int64(len(arguments)) {
					continue
				}
				t.bindCastArgument(given, item.Value(), arguments[at])
			}
		}
		break
	}
	return given
}

func (t typing) bindCastArgument(given map[string]types.Type, param types.Type, argument string) {
	switch param.Kind() {
	case types.KindTemplate:
		given[param.Name()] = t.arena.StringLit(argument)
	case types.KindClassString:
		of := param.Of()
		if of.IsNil() || of.Kind() != types.KindTemplate {
			return
		}
		if k, ok := t.cb.Class(argument); ok {
			given[of.Name()] = t.arena.Named(k.Name(), types.Exact)
		}
	}
}

func castName(cast string) string {
	for part := range strings.SplitSeq(cast, discovery.CastSeparator) {
		if part != encryptedCast {
			return part
		}
	}
	return cast
}

func castArguments(cast string) []string {
	_, arguments, ok := strings.Cut(cast, discovery.CastSeparator)
	if !ok {
		return nil
	}
	return strings.Split(arguments, discovery.CastArgumentSeparator)
}

func (r *resolver) relation(k codex.Class, look codex.Lookup) types.Type {
	declared := look.Type(r.arena)
	if declared.Len() > 0 {
		return r.related(declared)
	}
	model := r.app.models[strings.ToLower(look.Declaring().Name())]
	i := slices.IndexFunc(model.Relations, func(relation discovery.Relation) bool { return strings.EqualFold(relation.Method, look.Name()) })
	if i < 0 {
		return r.related(declared)
	}
	related, ok := r.cb.Class(model.Relations[i].Related)
	if !ok {
		return r.related(declared)
	}
	class := declared.Class()
	if declared.Kind() != types.KindNamed || !r.cb.Extends(class, classRelation) || strings.EqualFold(class, classRelation) {
		class = relationClasses[model.Relations[i].Kind]
	}
	return r.related(r.arena.Named(class, types.Exact, r.arena.Named(related.Name(), types.Exact), r.arena.Named(k.Name(), types.Exact)))
}

func (r *resolver) related(t types.Type) types.Type {
	if t.Kind() != types.KindNamed || !r.cb.Extends(t.Class(), classRelation) {
		return types.Type{}
	}
	lifted, ok := r.cb.Lift(r.arena, t, classRelation)
	if !ok || lifted.Len() <= relationResultArg {
		return types.Type{}
	}
	result := lifted.At(relationResultArg)
	if types.HasTemplate(result) {
		return types.Type{}
	}
	result, _ = r.modelCollections(r.arena, result)
	return result
}
