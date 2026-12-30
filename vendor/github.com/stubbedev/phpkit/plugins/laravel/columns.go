package laravel

import (
	"slices"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	valueMethod       = "value"
	valueOrFailMethod = "valueOrFail"
	soleValueMethod   = "soleValue"
	pluckMethod       = "pluck"
	maxMethod         = "max"
	minMethod         = "min"
	sumMethod         = "sum"
	avgMethod         = "avg"
	averageMethod     = "average"
	deleteMethod      = "delete"
	forceDeleteMethod = "forceDelete"
	getKeyMethod      = "getKey"
	getOriginalMethod = "getOriginal"
	selectMethod      = "select"
	selectWriteMethod = "selectFromWriteConnection"
	selectOneMethod   = "selectOne"
	pluckKeyArg       = 1
)

// columnReturns are the methods whose result is as the columns they name.
func (r *resolver) columnReturns() []extension.Return {
	return []extension.Return{
		{On: extension.Callees(classEloquentBuilder, valueMethod), Of: r.untyped(r.columnOrNull)},
		{On: extension.Callees(classEloquentBuilder, valueOrFailMethod, soleValueMethod), Of: r.untyped(r.namedColumn)},
		{On: extension.Callees(classEloquentBuilder, pluckMethod), Of: r.pluckedColumn},
		{On: extension.Callees(classEloquentBuilder, deleteMethod, forceDeleteMethod), Of: r.untyped(affectedRows)},
		{On: extension.Callees(classQueryBuilder, maxMethod, minMethod), Of: r.untyped(r.extremeColumn)},
		{On: extension.Callees(classQueryBuilder, sumMethod), Of: r.untyped(summedColumn)},
		{On: extension.Callees(classQueryBuilder, avgMethod, averageMethod), Of: r.untyped(averagedColumn)},
		{On: extension.Callees(classModel, getKeyMethod), Of: r.untyped(r.modelKey)},
		{On: extension.Callees(classModel, getOriginalMethod), Of: r.untyped(r.columnOrNull)},
		{On: slices.Concat(
			extension.Callees(classConnection, selectMethod, selectWriteMethod), extension.Callees(classDBFacade, selectMethod, selectWriteMethod),
		), Of: selectedRows},
		{On: slices.Concat(extension.Callees(classConnection, selectOneMethod), extension.Callees(classDBFacade, selectOneMethod)), Of: r.untyped(selectedRow)},
	}
}

// untyped leaves the methods alone that an override or a tag gives a type.
func (r *resolver) untyped(of func(analyzer.Call) (types.Type, bool)) func(analyzer.Call) (types.Type, bool) {
	return func(c analyzer.Call) (types.Type, bool) {
		if !c.Returns.IsNil() && c.Returns.Kind() != types.KindMixed {
			return types.Type{}, false
		}
		return of(c)
	}
}

// queried is the model a builder, a relation or a model itself asks for.
func (r *resolver) queried(t types.Type) (codex.Class, bool) {
	if t.IsNil() || t.Kind() != types.KindNamed {
		return codex.Class{}, false
	}
	k, ok := r.cb.Class(t.Class())
	if ok && k.Extends(classModel) {
		return k, true
	}
	for _, ancestor := range [...]string{classEloquentBuilder, classRelation} {
		if model := r.concreteArg(t, ancestor); !model.IsNil() && model.Kind() == types.KindNamed {
			k, ok := r.cb.Class(model.Class())
			return k, ok && k.Extends(classModel)
		}
	}
	return codex.Class{}, false
}

// column is the attribute that the first argument names, when the table of the
// model has a column for it.
func (r *resolver) column(c analyzer.Call) (types.Type, bool) {
	k, name, ok := r.columnNamed(c)
	if !ok || r.databaseProperty(k, name).IsNil() {
		return types.Type{}, false
	}
	return extension.Imported(c.Arena, r.props.Get(k.Name(), name, func() types.Type { return r.property(k, name) }))
}

func (r *resolver) columnNamed(c analyzer.Call) (codex.Class, string, bool) {
	k, ok := r.queried(c.Receiver)
	arg := extension.Arg(c, 0)
	if !ok || arg.IsNil() {
		return codex.Class{}, token.TextNone, false
	}
	name, ok := extension.Text(arg)
	return k, name, ok
}

func (r *resolver) namedColumn(c analyzer.Call) (types.Type, bool) { return r.column(c) }

func (r *resolver) columnOrNull(c analyzer.Call) (types.Type, bool) {
	t, ok := r.column(c)
	if !ok || len(c.Args) != 1 {
		return types.Type{}, false
	}
	return c.Arena.Union(t, c.Arena.Null()), true
}

func (r *resolver) pluckedColumn(c analyzer.Call) (types.Type, bool) {
	t, ok := r.column(c)
	if !ok || c.Returns.IsNil() || c.Returns.Kind() != types.KindNamed || c.Returns.Len() != 2 {
		return types.Type{}, false
	}
	key := c.Arena.Int()
	if len(c.Args) > pluckKeyArg {
		key = c.Arena.ArrayKey()
	}
	return c.Arena.Named(c.Returns.Class(), types.Exact, key, t), true
}

func affectedRows(c analyzer.Call) (types.Type, bool) { return c.Arena.Int(), true }

// extremeColumn is what the database gives for the greatest or least value. The
// drivers agree on the type of whole numbers and text alone.
func (r *resolver) extremeColumn(c analyzer.Call) (types.Type, bool) {
	k, name, ok := r.columnNamed(c)
	if !ok {
		return types.Type{}, false
	}
	m, ok := r.eloquent.resolve(k)
	if !ok {
		return types.Type{}, false
	}
	column, presence := r.schema.Column(m.table, name)
	if presence != discovery.Present {
		return types.Type{}, false
	}
	switch column.Type {
	case discovery.ColumnInt, discovery.ColumnNonNegativeInt, discovery.ColumnString:
		return c.Arena.Benevolent(c.Arena.Import(r.originalType(column)), c.Arena.Null()), true
	}
	return types.Type{}, false
}

func summedColumn(c analyzer.Call) (types.Type, bool) {
	return c.Arena.Benevolent(c.Arena.Int(), c.Arena.Float(), c.Arena.String(types.Numeric)), true
}

func averagedColumn(c analyzer.Call) (types.Type, bool) {
	return c.Arena.Benevolent(c.Arena.Int(), c.Arena.Float(), c.Arena.String(types.Numeric), c.Arena.Null()), true
}

func (r *resolver) modelKey(c analyzer.Call) (types.Type, bool) {
	k, ok := r.queried(c.Receiver)
	if !ok {
		return types.Type{}, false
	}
	m, ok := r.eloquent.resolve(k)
	if !ok {
		return types.Type{}, false
	}
	return extension.Imported(c.Arena, r.props.Get(k.Name(), m.key, func() types.Type { return r.property(k, m.key) }))
}

func selectedRows(c analyzer.Call) (types.Type, bool) {
	return c.Arena.List(row(c.Arena), types.MaybeEmpty), true
}

func selectedRow(c analyzer.Call) (types.Type, bool) {
	return c.Arena.Union(row(c.Arena), c.Arena.Null()), true
}

func row(dst *types.Arena) types.Type { return dst.Named(token.TextStdClass, types.Exact) }
