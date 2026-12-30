package laravel

import (
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"
)

const (
	flattenMethod  = "flatten"
	collapseMethod = "collapse"
	deepestItems   = 8
	proxyArguments = 3
	pathSeparator  = "."
	manyItems      = "*{"
	mapMethod      = "map"
	eachMethod     = "each"
	filterMethod   = "filter"
	rejectMethod   = "reject"
	skipUntil      = "skipUntil"
	skipWhile      = "skipWhile"
	sortByMethod   = "sortBy"
	sortByDesc     = "sortByDesc"
	takeUntil      = "takeUntil"
	takeWhile      = "takeWhile"
	uniqueMethod   = "unique"
	containsMethod = "contains"
	doesntContain  = "doesntContain"
	everyMethod    = "every"
	someMethod     = "some"
	firstMethod    = "first"
	lastMethod     = "last"
)

type proxyResult uint8

const (
	proxyMaps proxyResult = iota
	proxyKeeps
	proxyTells
	proxyPicks
	proxyFinds
	proxyAverages
)

// proxyMethods are what the methods give that a collection runs through a
// higher order proxy.
var proxyMethods = map[string]proxyResult{
	mapMethod: proxyMaps, eachMethod: proxyKeeps, filterMethod: proxyKeeps, rejectMethod: proxyKeeps, skipUntil: proxyKeeps, skipWhile: proxyKeeps,
	sortByMethod: proxyKeeps, sortByDesc: proxyKeeps, takeUntil: proxyKeeps, takeWhile: proxyKeeps, uniqueMethod: proxyKeeps,
	containsMethod: proxyTells, doesntContain: proxyTells, everyMethod: proxyTells, someMethod: proxyTells,
	firstMethod: proxyPicks, lastMethod: proxyPicks, maxMethod: proxyFinds, minMethod: proxyFinds, averageMethod: proxyAverages, avgMethod: proxyAverages,
}

func (r *resolver) collectionReturns() []extension.Return {
	return []extension.Return{
		{On: extension.Callees(classEnumerable, sumMethod), Of: r.untyped(r.itemSum)},
		{On: extension.Callees(classEnumerable, flattenMethod), Of: r.flattened},
		{On: extension.Callees(classEnumerable, collapseMethod), Of: r.collapsed},
		{On: extension.Callees(classEnumerable, pluckMethod), Of: r.pluckedItems},
	}
}

// itemsOf is what an enumerable holds.
func (r *resolver) itemsOf(dst *types.Arena, t types.Type) (key, value types.Type, ok bool) {
	if t.IsNil() || t.Kind() != types.KindNamed {
		return types.Type{}, types.Type{}, false
	}
	lifted := t
	if !strings.EqualFold(t.Class(), classEnumerable) {
		if lifted, ok = r.cb.Lift(dst, t, classEnumerable); !ok {
			return types.Type{}, types.Type{}, false
		}
	}
	if lifted.Len() != 2 {
		return types.Type{}, types.Type{}, false
	}
	return lifted.At(0), lifted.At(1), true
}

func (r *resolver) itemSum(c analyzer.Call) (types.Type, bool) {
	_, value, ok := r.itemsOf(c.Arena, c.Receiver)
	if !ok || len(c.Args) != 0 {
		return types.Type{}, false
	}
	whole := true
	for atom := range value.Atoms() {
		switch atom.Kind() {
		case types.KindInt, types.KindIntLit:
		case types.KindFloat, types.KindFloatLit:
			whole = false
		default:
			return types.Type{}, false
		}
	}
	if whole {
		return c.Arena.Benevolent(c.Arena.Int(), c.Arena.Float()), true
	}
	return c.Arena.Union(c.Arena.Int(), c.Arena.Float()), true
}

// holding is the collection a method gives, with the items known better.
func holding(c analyzer.Call, key, value types.Type) (types.Type, bool) {
	if c.Returns.IsNil() || c.Returns.Kind() != types.KindNamed || c.Returns.Len() != 2 {
		return types.Type{}, false
	}
	return c.Arena.Named(c.Returns.Class(), types.Exact, key, value), true
}

func (r *resolver) flattened(c analyzer.Call) (types.Type, bool) {
	_, value, ok := r.itemsOf(c.Arena, c.Receiver)
	if !ok || len(c.Args) != 0 {
		return types.Type{}, false
	}
	return holding(c, c.Arena.Int(), r.innermost(c, value, 0))
}

func (r *resolver) innermost(c analyzer.Call, value types.Type, depth int) types.Type {
	if depth == deepestItems {
		return c.Arena.Mixed(types.MixedAny)
	}
	var parts []types.Type
	for atom := range value.Atoms() {
		if _, inner, ok := r.nested(c, atom); ok {
			atom = r.innermost(c, inner, depth+1)
		}
		parts = append(parts, atom)
	}
	return c.Arena.Union(parts...)
}

// nested is what an array or a collection inside of a collection holds.
func (r *resolver) nested(c analyzer.Call, atom types.Type) (key, value types.Type, ok bool) {
	switch atom.Kind() {
	case types.KindArray, types.KindList, types.KindShape:
		key, value = c.Iterated(atom)
		return key, value, true
	case types.KindNamed:
		if r.cb.Extends(atom.Class(), discovery.ClassCollection) {
			return r.itemsOf(c.Arena, atom)
		}
	}
	return types.Type{}, types.Type{}, false
}

func (r *resolver) collapsed(c analyzer.Call) (types.Type, bool) {
	_, value, ok := r.itemsOf(c.Arena, c.Receiver)
	if !ok {
		return types.Type{}, false
	}
	var keys, values []types.Type
	for atom := range value.Atoms() {
		if atom.Kind() == types.KindMixed {
			return types.Type{}, false
		}
		if key, inner, ok := r.nested(c, atom); ok {
			keys, values = append(keys, c.Arena.Generalize(key)), append(values, inner)
		}
	}
	if len(values) == 0 {
		return types.Type{}, false
	}
	return holding(c, c.Arena.Union(keys...), c.Arena.Union(values...))
}

func (r *resolver) pluckedItems(c analyzer.Call) (types.Type, bool) {
	_, value, ok := r.itemsOf(c.Arena, c.Receiver)
	if !ok || len(c.Args) == 0 {
		return types.Type{}, false
	}
	path, ok := extension.Text(c.Args[0])
	if !ok {
		return types.Type{}, false
	}
	item, ok := dug(c, value, path, c.Arena.Null())
	if !ok {
		return types.Type{}, false
	}
	key := c.Arena.Int()
	if len(c.Args) > pluckKeyArg && c.Args[pluckKeyArg].Kind() != types.KindNull {
		key = c.Arena.ArrayKey()
	}
	return holding(c, key, item)
}

// proxied reads a property of every item through $collection->map and its
// likes.
func (r *resolver) proxied(dst *types.Arena, x analyzer.MemberAccess) (types.Type, bool) {
	if x.Receiver.Kind() != types.KindNamed || x.Receiver.Len() != proxyArguments {
		return types.Type{}, false
	}
	method, ok := extension.Text(x.Receiver.At(0))
	if !ok {
		return types.Type{}, false
	}
	result, ok := proxyMethods[method]
	if !ok {
		return types.Type{}, false
	}
	value, collection := x.Receiver.At(1), x.Receiver.At(2)
	switch result {
	case proxyKeeps:
		return collection, true
	case proxyTells:
		return dst.Bool(), true
	case proxyPicks:
		return dst.Union(value, dst.Null()), true
	case proxyAverages:
		return dst.Union(dst.Int(), dst.Float(), dst.Null()), true
	}
	read, ok := r.readProperty(dst, value, x.Name)
	if !ok {
		return types.Type{}, false
	}
	if result == proxyFinds {
		return dst.Union(read, dst.Null()), true
	}
	key, _, ok := r.itemsOf(dst, collection)
	if !ok {
		return types.Type{}, false
	}
	return dst.Named(r.mappedClass(collection), types.Exact, key, read), true
}

// mappedClass is the collection that map() gives: one of models becomes a plain
// one when the results are no models.
func (r *resolver) mappedClass(collection types.Type) string {
	if r.cb.Extends(collection.Class(), classEloquentCollect) || strings.EqualFold(collection.Class(), classEloquentCollect) {
		return discovery.ClassCollection
	}
	return collection.Class()
}

func (r *resolver) readProperty(dst *types.Arena, objects types.Type, name string) (types.Type, bool) {
	var parts []types.Type
	for atom := range objects.Atoms() {
		if atom.Kind() != types.KindNamed {
			return types.Type{}, false
		}
		k, ok := r.cb.Class(atom.Class())
		if !ok {
			return types.Type{}, false
		}
		t, ok := publicProperty(dst, k, atom, name)
		if !ok {
			t, ok = r.Property(dst, analyzer.MemberAccess{Class: k, Receiver: atom, Name: name})
		}
		if !ok {
			return types.Type{}, false
		}
		parts = append(parts, t)
	}
	return dst.Union(parts...), len(parts) > 0
}

func publicProperty(dst *types.Arena, k codex.Class, object types.Type, name string) (types.Type, bool) {
	look, ok := k.Property(name)
	if !ok || look.Visibility() != symbols.Public || look.Member().Flags()&symbols.Static != 0 {
		return types.Type{}, false
	}
	t := look.Type(dst)
	return dst.Map(t, extension.Bound(object, k.Binding(dst, object))), !t.IsNil()
}

// dug reads a path of keys the way data_get() does. It does not know the paths
// that read many items.
func dug(c analyzer.Call, target types.Type, path string, missing types.Type) (types.Type, bool) {
	if strings.ContainsAny(path, manyItems) {
		return types.Type{}, false
	}
	always := true
	for segment := range strings.SplitSeq(path, pathSeparator) {
		found, nullable := withoutNull(c.Arena, target)
		value, certain, ok := c.Column(found, segment)
		if !ok {
			return types.Type{}, false
		}
		if value.Kind() == types.KindNever {
			return missing, true
		}
		target, always = value, always && certain && !nullable
	}
	if always {
		return target, true
	}
	return c.Arena.Union(target, missing), true
}

func withoutNull(dst *types.Arena, t types.Type) (rest types.Type, nullable bool) {
	rest = dst.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindNull {
			return types.Type{}, false
		}
		nullable = true
		return dst.Never(), true
	})
	return rest, nullable
}
