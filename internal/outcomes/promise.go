package outcomes

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	supportCollection = `Illuminate\Support\Collection`
	lazyCollection    = `Illuminate\Support\LazyCollection`
	enumeratesValues  = `Illuminate\Support\Traits\EnumeratesValues`
	queryBuilder      = `Illuminate\Database\Query\Builder`

	isEmptyMethod     = "isempty"
	isNotEmptyMethod  = "isnotempty"
	countMethod       = "count"
	firstMethod       = "first"
	lastMethod        = "last"
	allMethod         = "all"
	toArrayMethod     = "toarray"
	keysMethod        = "keys"
	valuesMethod      = "values"
	keyByMethod       = "keyby"
	mapMethod         = "map"
	groupByMethod     = "groupby"
	chunkMethod       = "chunk"
	getMethod         = "get"
	getIteratorMethod = "getiterator"

	collectionTemplates = 2
	nestedKeyMarks      = ".*"
)

type promise struct {
	rows  bool
	items bool
	typed bool
	fresh bool
}

func (p promise) meet(other promise) promise {
	return promise{rows: p.rows && other.rows, items: p.items && other.items, typed: p.typed && other.typed, fresh: p.fresh && other.fresh}
}

func (p promise) empty() bool { return !p.rows && !p.items && !p.typed }

func (p promise) shared() promise {
	p.fresh = false
	return p
}

func (p promise) copied() promise {
	p.fresh = !p.items
	return p
}

func (p promise) nested() promise {
	return promise{rows: p.rows, items: true, typed: p.typed && !p.items}
}

func (p promise) element() promise { return promise{rows: p.items, typed: p.items && p.typed} }

type family struct {
	class     string
	declarers []string
	replays   bool
}

var families = []family{
	{class: supportCollection, declarers: []string{supportCollection, index.EloquentCollection, enumeratesValues}, replays: true},
	{class: lazyCollection, declarers: []string{lazyCollection, enumeratesValues}},
}

type retention uint8

const (
	readsRows retention = iota + 1
	keepsRows
	keysRows
	mapsRows
	groupsRows
	chunksRows
)

var collectionMethods = map[string]retention{
	isEmptyMethod: readsRows, isNotEmptyMethod: readsRows, countMethod: readsRows, firstMethod: readsRows, lastMethod: readsRows,
	allMethod: readsRows, toArrayMethod: readsRows, valuesMethod: keepsRows, keyByMethod: keepsRows,
	keysMethod: keysRows, mapMethod: mapsRows, groupByMethod: groupsRows, chunkMethod: chunksRows,
}

func (f *file) kept(retained retention, held promise, call ast.MethodCall) promise {
	switch retained {
	case keepsRows:
		return held.copied()
	case keysRows:
		return promise{rows: held.rows, fresh: true}
	case mapsRows:
		_, typed := f.mapped(call)
		return promise{rows: held.rows, typed: typed, fresh: true}
	case groupsRows:
		if f.groupsEveryRow(call) {
			return held.nested()
		}
	case chunksRows:
		chunks := held.nested()
		chunks.rows = held.rows && f.positive(call.Args().Args())
		return chunks
	}
	return promise{}
}

var itemReaders = map[string]bool{toArrayMethod: true, keyByMethod: true, groupByMethod: true}

func (f *file) methodName(call ast.MethodCall) string {
	return strings.ToLower(ast.MethodName(f.source.Src, call.Expr()))
}

func (f *file) familyOf(object ast.Expr) (family, bool) {
	classes, typed := f.objectClasses(object)
	if !typed {
		return family{}, false
	}
	at := slices.IndexFunc(families, func(of family) bool {
		return !slices.ContainsFunc(classes, func(class string) bool { return !f.x.Hierarchy().Is(class, of.class) })
	})
	if at < 0 {
		return family{}, false
	}
	return families[at], true
}

func (f *file) frameworkDeclares(of family, method string) bool {
	hierarchy := f.x.Hierarchy()
	return !slices.ContainsFunc(hierarchy.Runtimes(of.class), func(runtime string) bool {
		declaring, declared := hierarchy.Declaring(target.Method, runtime, method)
		return !declared || !slices.ContainsFunc(of.declarers, func(class string) bool { return strings.EqualFold(class, declaring) })
	})
}

func (f *file) collectionCall(call ast.MethodCall) retention {
	if ast.ArgsOf(call.Node()).RestPlaceholder() {
		return 0
	}
	name := f.methodName(call)
	retained := collectionMethods[name]
	if retained == 0 {
		return 0
	}
	of, isCollection := f.familyOf(call.Object())
	if !isCollection || !f.frameworkDeclares(of, name) {
		return 0
	}
	return retained
}

func (f *file) iterates(subject ast.Expr) bool {
	of, isCollection := f.familyOf(subject)
	return isCollection && f.frameworkDeclares(of, getIteratorMethod)
}

func (f *file) guards(call ast.MethodCall) (nonEmptyWhen, isGuard bool) {
	name := f.methodName(call)
	if name != isEmptyMethod && name != isNotEmptyMethod || f.collectionCall(call) == 0 {
		return false, false
	}
	of, _ := f.familyOf(call.Object())
	return name == isNotEmptyMethod, of.replays && f.frameworkDeclares(of, isEmptyMethod)
}

func (f *file) positive(args ast.Nodes[ast.Arg]) bool {
	if args.Len() == 0 || args.At(0).Unpack() || !args.At(0).Name().IsNil() {
		return false
	}
	size := args.At(0).Value()
	bounds, integer := integerBounds(f.result.TypeOf(size.ID()))
	return integer && bounds.HasMin && bounds.Min > 0 && f.trusted(size, everyDoubt)
}

func (f *file) mapped(call ast.MethodCall) (types.Type, bool) {
	args := call.Args().Args()
	if args.Len() != 1 || args.At(0).Unpack() {
		return types.Type{}, false
	}
	callback := args.At(0).Value()
	s, isClosure := f.functions[callback.ID()]
	if !isClosure || f.generator(callback) || len(s.returns) == 0 || f.returnsOf(s) != 0 {
		return types.Type{}, false
	}
	closure := f.result.TypeOf(callback.ID())
	if closure.IsNil() || closure.Kind() != types.KindCallable || !closure.HasSignature() {
		return types.Type{}, false
	}
	return closure.Return(), true
}

func (f *file) generator(callback ast.Expr) bool {
	yields := false
	codex.WalkOwnCode(callback.Node(), func(n ast.Node) bool {
		yields = yields || n.Kind() == ast.KindYield || n.Kind() == ast.KindYieldFrom
		return !yields
	})
	return yields
}

func (f *file) groupsEveryRow(call ast.MethodCall) bool {
	args := call.Args().Args()
	if args.Len() == 0 || !args.At(0).Name().IsNil() {
		return false
	}
	key := f.result.TypeOf(args.At(0).Value().ID())
	if key.IsNil() || key.Kind() != types.KindStringLit || key.Literal() == "" || strings.ContainsAny(key.Literal(), nestedKeyMarks) {
		return false
	}
	models, typed := f.itemClasses(call.Object())
	return typed && !slices.ContainsFunc(models, func(model string) bool {
		return !consumers.NeverReadsArray(f.x.Hierarchy(), model, key.Literal())
	})
}

func (f *file) itemOf(collection types.Type) types.Type {
	var items []types.Type
	for _, atom := range atoms(collection) {
		if atom.Kind() != types.KindNamed || atom.Len() != collectionTemplates {
			return types.Type{}
		}
		item := atom.At(collectionTemplates - 1)
		if item.Kind() == types.KindTemplate {
			item = item.Bound()
		}
		items = append(items, f.arena.Import(item))
	}
	if len(items) == 0 {
		return types.Type{}
	}
	return f.arena.Union(items...)
}

func (f *file) classesIn(item types.Type) ([]string, bool) {
	if item.IsNil() {
		return nil, false
	}
	var classes []string
	for _, held := range atoms(item) {
		if held.Kind() != types.KindNamed {
			return nil, false
		}
		classes = append(classes, held.Class())
	}
	return classes, len(classes) > 0
}

func (f *file) itemClasses(collection ast.Expr) ([]string, bool) {
	return f.classesIn(f.itemOf(f.result.TypeOf(collection.ID())))
}

func (f *file) quietItems(collection ast.Expr) bool {
	classes, typed := f.itemClasses(collection)
	return typed && !slices.ContainsFunc(classes, func(class string) bool {
		return slices.ContainsFunc(f.x.Hierarchy().Runtimes(class), f.runsProjectCode)
	})
}

func (f *file) runsProjectCode(class string) bool {
	declared, exists := f.x.Codebase().Class(class)
	if !exists {
		return true
	}
	for look := range declared.Members() {
		if look.Member().Kind() == symbols.Method && f.project(look.Member()) {
			return true
		}
	}
	casts, declares := declared.Property(index.CastsProperty)
	return declares && f.namesClass(casts.Member().Value())
}

func (f *file) namesClass(value types.Type) bool {
	named := false
	value.Walk(func(t types.Type) bool {
		switch t.Kind() {
		case types.KindStringLit, types.KindClassStringLit:
			caster, _, _ := strings.Cut(t.Literal(), index.CastArguments)
			named = named || f.x.Hierarchy().Exists(caster)
		case types.KindMixed:
			named = true
		}
		return !named
	})
	return named
}

func (f *file) fetched(call ast.MethodCall) promise {
	if f.methodName(call) != getMethod {
		return promise{}
	}
	fetches := func(class string) bool {
		return f.everyRuntimeDeclares(class, getMethod, index.EloquentBuilder) || f.everyRuntimeDeclares(class, getMethod, queryBuilder)
	}
	if !f.everyBuilder(call.Object(), fetches) {
		return promise{}
	}
	return promise{typed: true, fresh: true}
}
