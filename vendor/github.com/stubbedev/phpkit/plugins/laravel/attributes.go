package laravel

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	eloquentConcerns  = `Illuminate\Database\Eloquent\Concerns\`
	defaultPrimaryKey = "id"
	keyTypeInt        = "int"
	keyTypeString     = "string"
	createdAtDefault  = "created_at"
	updatedAtDefault  = "updated_at"
	deletedAtDefault  = "deleted_at"
	deletedAtGetter   = "getDeletedAtColumn"
	softDeletesTrait  = `Illuminate\Database\Eloquent\SoftDeletes`
	uniqueIDsMethod   = "uniqueIds"
	optionalUniqueIDs = eloquentConcerns + "HasUniqueIds"
	keyTypeGetter     = "getKeyType"
	incrementingGet   = "getIncrementing"
	keyNameGetter     = "getKeyName"
	tableGetter       = "getTable"
	castsGetter       = "getCasts"
	datesGetter       = "getDates"
	timestampsGetter  = "usesTimestamps"
	createdAtGetter   = "getCreatedAtColumn"
	updatedAtGetter   = "getUpdatedAtColumn"
)

var modelGetters = [...]string{
	keyTypeGetter, incrementingGet, keyNameGetter, tableGetter, castsGetter, datesGetter, timestampsGetter,
	createdAtGetter, updatedAtGetter, deletedAtGetter, uniqueIDsMethod,
}

type eloquentModel struct {
	table        string
	key          string
	keyType      string
	incrementing bool
	timestamps   bool
	createdAt    string
	updatedAt    string
	deletedAt    string
	softDeletes  bool
	casts        map[string]string
	unreadCasts  []discovery.UnreadCast
}

type eloquentModels struct {
	cb  *codex.Codebase
	app *App
}

func (m eloquentModels) resolve(k codex.Class) (eloquentModel, bool) {
	for _, getter := range modelGetters {
		if look, ok := k.Method(getter); ok && !laravelOwn(look.Declaring().Name()) {
			return eloquentModel{}, false
		}
	}
	var out eloquentModel
	for f := range discovery.NumModelFields {
		source, ok := m.source(k, f)
		if !ok || !out.set(k, f, source) {
			return eloquentModel{}, false
		}
	}
	_, out.softDeletes = k.Method(deletedAtGetter)
	if unique, ok := k.Method(uniqueIDsMethod); ok && !strings.EqualFold(unique.Declaring().Name(), classModel) && !strings.EqualFold(unique.Declaring().Name(), optionalUniqueIDs) {
		out.keyType, out.incrementing = keyTypeString, false
	}
	return out, true
}

func (m eloquentModels) source(k codex.Class, f discovery.ModelField) (discovery.Model, bool) {
	look, ok := k.Property(f.Name())
	if f.Constant() {
		look, ok = k.Constant(f.Name())
	}
	if !ok || laravelOwn(look.Declaring().Name()) {
		return laravelDefaults, true
	}
	model, ok := m.app.models[strings.ToLower(look.Declaring().Name())]
	return model, ok && model.Read.Has(f)
}

func laravelOwn(class string) bool {
	return strings.EqualFold(class, classModel) || strings.EqualFold(class, softDeletesTrait) ||
		len(class) > len(eloquentConcerns) && strings.EqualFold(class[:len(eloquentConcerns)], eloquentConcerns)
}

func (out *eloquentModel) set(k codex.Class, f discovery.ModelField, model discovery.Model) bool {
	switch f {
	case discovery.FieldTable:
		out.table = model.Table
		if out.table != token.TextNone {
			return true
		}
		table, ok := discovery.DefaultTable(k.Name())
		out.table = table
		return ok
	case discovery.FieldPrimaryKey:
		out.key = model.PrimaryKey
	case discovery.FieldKeyType:
		out.keyType = model.KeyType
	case discovery.FieldIncrementing:
		out.incrementing = model.Incrementing
	case discovery.FieldTimestamps:
		out.timestamps = model.Timestamps
	case discovery.FieldCasts:
		out.casts, out.unreadCasts = model.Casts, model.UnreadCasts
	case discovery.FieldCreatedAt:
		out.createdAt = model.CreatedAt
	case discovery.FieldUpdatedAt:
		out.updatedAt = model.UpdatedAt
	case discovery.FieldDeletedAt:
		out.deletedAt = model.DeletedAt
	}
	return true
}

var laravelDefaults = discovery.Model{
	PrimaryKey: defaultPrimaryKey, KeyType: keyTypeInt, Incrementing: true, Timestamps: true,
	CreatedAt: createdAtDefault, UpdatedAt: updatedAtDefault, DeletedAt: deletedAtDefault,
}

func (m eloquentModels) keys(class string) (discovery.ModelKey, discovery.Presence) {
	k, ok := m.cb.Class(class)
	if !ok || !k.Extends(classModel) || k.Decl().Flags()&symbols.Abstract != 0 {
		return discovery.ModelKey{}, discovery.Missing
	}
	model, ok := m.resolve(k)
	if !ok {
		return discovery.ModelKey{}, discovery.Unknown
	}
	foreign, ok := discovery.ForeignKey(k.Name(), model.key)
	if !ok {
		return discovery.ModelKey{}, discovery.Unknown
	}
	return discovery.ModelKey{Table: model.table, Key: model.key, ForeignKey: foreign}, discovery.Present
}

func (m eloquentModel) cast(name string) (string, discovery.Presence) {
	if cast, presence := castIn(m.casts, m.unreadCasts, name); presence != discovery.Missing {
		return cast, presence
	}
	if m.incrementing && name == m.key {
		return m.keyType, discovery.Present
	}
	return token.TextNone, discovery.Missing
}

func castIn(casts map[string]string, unread []discovery.UnreadCast, name string) (string, discovery.Presence) {
	if slices.ContainsFunc(unread, func(cast discovery.UnreadCast) bool { return cast.Attribute == name }) {
		return token.TextNone, discovery.Unknown
	}
	if cast, ok := casts[name]; ok {
		return cast, discovery.Present
	}
	return token.TextNone, discovery.Missing
}

func (r *resolver) cast(k codex.Class, m eloquentModel, name string) (string, discovery.Presence) {
	if look, ok := k.Method(castsMethod); ok {
		if cast, presence := r.methodCast(look, name); presence != discovery.Missing {
			return cast, presence
		}
	}
	return m.cast(name)
}

func (r *resolver) methodCast(look codex.Lookup, name string) (string, discovery.Presence) {
	if r.options&ParseModelCastsMethod != 0 {
		return r.firstReturnedCast(look, name)
	}
	if declared := look.Type(r.arena); declared.Kind() == types.KindShape {
		return declaredCast(declared, name)
	}
	casts := r.returnedCasts(look)
	if !casts.Read() {
		return token.TextNone, discovery.Unknown
	}
	return castIn(casts.Casts, casts.Unread, name)
}

func (r *resolver) returnedCasts(look codex.Lookup) discovery.CastTable {
	return r.app.models[strings.ToLower(look.Declaring().Name())].MethodCasts
}

func (r *resolver) firstReturnedCast(look codex.Lookup, name string) (string, discovery.Presence) {
	casts := r.app.models[strings.ToLower(look.Declaring().Name())].FirstReturnedCasts
	if casts.Partial {
		return token.TextNone, discovery.Missing
	}
	if i := slices.IndexFunc(casts.Unread, func(cast discovery.UnreadCast) bool { return cast.Attribute == name }); i >= 0 && casts.Unread[i].Caster != (discovery.CasterCall{}) {
		return r.casterCast(casts.Unread[i].Caster)
	}
	return castIn(casts.Casts, casts.Unread, name)
}

func (r *resolver) casterCast(call discovery.CasterCall) (string, discovery.Presence) {
	k, ok := r.cb.Class(call.Class)
	if !ok {
		return token.TextNone, discovery.Unknown
	}
	builder, ok := k.Method(call.Method)
	if !ok {
		return token.TextNone, discovery.Unknown
	}
	returned := builder.Type(r.arena)
	if returned.IsNil() {
		return token.TextNone, discovery.Unknown
	}
	return castText(returned), discovery.Present
}

func declaredCast(casts types.Type, name string) (string, discovery.Presence) {
	for item := range casts.Elems() {
		if key, ok := item.Key().StringValue(); !ok || key != name {
			continue
		}
		return castText(item.Value()), discovery.Present
	}
	return token.TextNone, discovery.Missing
}

func castText(t types.Type) string {
	if cast, ok := t.StringValue(); ok {
		return cast
	}
	return t.String()
}

func (m eloquentModel) date(name string) bool {
	if m.timestamps && name != token.TextNone && (name == m.createdAt || name == m.updatedAt) {
		return true
	}
	return m.softDeletes && name == m.deletedAt
}

func (r *resolver) databaseProperty(k codex.Class, name string) types.Type {
	if k.Decl().Flags()&symbols.Abstract != 0 {
		return types.Type{}
	}
	m, ok := r.eloquent.resolve(k)
	if !ok {
		return types.Type{}
	}
	column, presence := r.schema.Column(m.table, name)
	switch {
	case presence != discovery.Present && name == m.key:
		return r.keyType(m.keyType)
	case presence == discovery.Missing && r.schema.Creates(m.table):
		return types.Type{}
	}
	t, converted := r.converted(k, m, name, column)
	if presence != discovery.Present {
		if !converted || t.IsNil() || t.Kind() == types.KindMixed || r.hidesCasts(k) {
			return types.Type{}
		}
		return r.arena.Benevolent(t, r.arena.Null())
	}
	if !converted {
		t = r.columnType(column)
	}
	if t.IsNil() || !column.Nullable {
		return t
	}
	return r.arena.Union(t, r.arena.Null())
}

func (r *resolver) hidesCasts(k codex.Class) bool {
	look, ok := k.Method(castsMethod)
	switch {
	case !ok || laravelOwn(look.Declaring().Name()):
		return false
	case r.options&ParseModelCastsMethod != 0:
		return r.app.models[strings.ToLower(look.Declaring().Name())].FirstReturnedCasts.Partial
	}
	return look.Type(r.arena).Kind() != types.KindShape && !r.returnedCasts(look).Read()
}

func (r *resolver) converted(k codex.Class, m eloquentModel, name string, column discovery.Column) (types.Type, bool) {
	switch cast, presence := r.cast(k, m, name); {
	case presence == discovery.Unknown:
		return types.Type{}, true
	case presence == discovery.Present:
		return r.castType(cast, column), true
	case m.date(name):
		return r.arena.Named(classCarbon, types.Exact), true
	}
	return types.Type{}, false
}

func (r *resolver) keyType(keyType string) types.Type {
	switch keyType {
	case keyTypeInt:
		return r.arena.Int()
	case keyTypeString:
		return r.arena.String(0)
	}
	return types.Type{}
}

func (r *resolver) columnType(c discovery.Column) types.Type {
	switch c.Type {
	case discovery.ColumnEnum, discovery.ColumnSet:
		if len(c.Options) == 0 {
			return r.arena.String(0)
		}
		options := make([]types.Type, len(c.Options))
		for i, o := range c.Options {
			options[i] = r.arena.StringLit(o)
		}
		return r.arena.Union(options...)
	}
	return r.originalType(c)
}

func (t typing) originalType(c discovery.Column) types.Type {
	switch c.Type {
	case discovery.ColumnMixed:
		return t.arena.Mixed(types.MixedAny)
	case discovery.ColumnInt:
		return t.arena.Int()
	case discovery.ColumnNonNegativeInt:
		return t.arena.IntRange(types.Range{Min: 0, HasMin: true})
	case discovery.ColumnString:
		return t.arena.String(0)
	case discovery.ColumnBool:
		return t.arena.Bool()
	case discovery.ColumnFloat:
		return t.arena.Float()
	}
	return types.Type{}
}
