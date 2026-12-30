package discovery

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	tableProperty        = "table"
	fillableProperty     = "fillable"
	guardedProperty      = "guarded"
	castsName            = "casts"
	primaryKeyProperty   = "primaryKey"
	keyTypeProperty      = "keyType"
	incrementingProperty = "incrementing"
	timestampsProperty   = "timestamps"
	createdAtConstant    = "CREATED_AT"
	updatedAtConstant    = "UPDATED_AT"
	deletedAtConstant    = "DELETED_AT"
)

type ModelField uint8

const (
	FieldTable ModelField = iota
	FieldPrimaryKey
	FieldKeyType
	FieldIncrementing
	FieldTimestamps
	FieldCasts
	FieldCreatedAt
	FieldUpdatedAt
	FieldDeletedAt
	NumModelFields
)

var modelFieldNames = [NumModelFields]string{
	FieldTable: tableProperty, FieldPrimaryKey: primaryKeyProperty, FieldKeyType: keyTypeProperty,
	FieldIncrementing: incrementingProperty, FieldTimestamps: timestampsProperty, FieldCasts: castsName,
	FieldCreatedAt: createdAtConstant, FieldUpdatedAt: updatedAtConstant, FieldDeletedAt: deletedAtConstant,
}

func (f ModelField) Name() string { return modelFieldNames[f] }

func (f ModelField) Constant() bool { return f >= FieldCreatedAt }

func modelField(name string, constant bool) (ModelField, bool) {
	for f := range NumModelFields {
		if f.Constant() == constant && f.Name() == name {
			return f, true
		}
	}
	return 0, false
}

type ModelFields uint16

func (s ModelFields) Has(f ModelField) bool { return s&(1<<f) != 0 }

func (s ModelFields) with(f ModelField) ModelFields { return s | 1<<f }

func (s ModelFields) without(f ModelField) ModelFields { return s &^ (1 << f) }

type RelationKind uint8

const (
	HasOne RelationKind = iota
	HasMany
	BelongsTo
	BelongsToMany
	HasOneThrough
	HasManyThrough
	MorphTo
	MorphOne
	MorphMany
	MorphToMany
	MorphedByMany
	NumRelationKinds
)

const (
	relationHasOne         = "hasOne"
	relationHasMany        = "hasMany"
	relationBelongsTo      = "belongsTo"
	relationBelongsToMany  = "belongsToMany"
	relationHasOneThrough  = "hasOneThrough"
	relationHasManyThrough = "hasManyThrough"
	relationMorphTo        = "morphTo"
	relationMorphOne       = "morphOne"
	relationMorphMany      = "morphMany"
	relationMorphToMany    = "morphToMany"
	relationMorphedByMany  = "morphedByMany"
	relationRelatedParam   = "related"
)

var relationNames = [NumRelationKinds]string{
	HasOne:         relationHasOne,
	HasMany:        relationHasMany,
	BelongsTo:      relationBelongsTo,
	BelongsToMany:  relationBelongsToMany,
	HasOneThrough:  relationHasOneThrough,
	HasManyThrough: relationHasManyThrough,
	MorphTo:        relationMorphTo,
	MorphOne:       relationMorphOne,
	MorphMany:      relationMorphMany,
	MorphToMany:    relationMorphToMany,
	MorphedByMany:  relationMorphedByMany,
}

func (k RelationKind) String() string { return relationNames[k] }

func relationKind(method string) (RelationKind, bool) {
	for k, name := range relationNames {
		if strings.EqualFold(method, name) {
			return RelationKind(k), true
		}
	}
	return 0, false
}

type Relation struct {
	Method  string
	Kind    RelationKind
	Related string
}

// UnreadCast is a cast that was not understood.
type UnreadCast struct {
	Attribute string
	Expr      ast.NodeID
	Caster    CasterCall
}

// CastTable are the casts of a model. Partial tells that there may be others.
type CastTable struct {
	Casts   map[string]string
	Unread  []UnreadCast
	Partial bool
}

// Read reports whether every cast the table can hold is in Casts or Unread.
func (t CastTable) Read() bool { return t.Casts != nil && !t.Partial }

// Model is what the class of an Eloquent model says of its table.
type Model struct {
	Table              string
	PrimaryKey         string
	KeyType            string
	Incrementing       bool
	Timestamps         bool
	CreatedAt          string
	UpdatedAt          string
	DeletedAt          string
	Fillable           []string
	Guarded            []string
	Casts              map[string]string
	UnreadCasts        []UnreadCast
	MethodCasts        CastTable
	FirstReturnedCasts CastTable
	Relations          []Relation
	Read               ModelFields
	Unread             ModelFields
}

func ModelOf(f *phpfile.File, decl symbols.ClassDecl, version token.Version) (Model, bool) {
	in := consteval.New(f.Src, f.Names, consteval.Options{File: consteval.StringValue(f.Name), IndexRule: consteval.IndexRuleFor(version)})
	r := modelReader{f: f, in: &in}
	var m Model
	found := false
	for _, member := range decl.Members.All() {
		switch member.Kind() {
		case ast.KindProperty:
			found = r.property(&m, ast.Narrow[ast.Property](member)) || found
		case ast.KindMethod:
			found = r.method(&m, ast.Narrow[ast.Method](member)) || found
		case ast.KindClassConst:
			found = r.constant(&m, ast.Narrow[ast.ClassConst](member)) || found
		}
	}
	return m, found
}

type modelReader struct {
	f  *phpfile.File
	in *consteval.Evaluator
}

func (r modelReader) property(m *Model, p ast.Property) bool {
	found := false
	for _, item := range p.Items().All() {
		name := r.f.Variable(item.Var())
		if field, ok := modelField(name, false); ok {
			m.Unread = m.Unread.with(field)
			if !item.Default().IsNil() {
				r.field(m, field, item.Default())
			}
			found = true
			continue
		}
		if item.Default().IsNil() {
			continue
		}
		value := r.in.Eval(item.Default())
		switch name {
		case fillableProperty:
			m.Fillable = texts(value)
		case guardedProperty:
			m.Guarded = texts(value)
		default:
			continue
		}
		found = true
	}
	return found
}

func (r modelReader) constant(m *Model, c ast.ClassConst) bool {
	found := false
	for _, item := range c.Items().All() {
		field, ok := modelField(item.Name().Span().Text(r.f.Src), true)
		if !ok {
			continue
		}
		m.Unread = m.Unread.with(field)
		r.field(m, field, item.Value())
		found = true
	}
	return found
}

func (r modelReader) field(m *Model, field ModelField, x ast.Expr) {
	v := r.in.Eval(x)
	text, isText := v.Text()
	known := isText
	switch field {
	case FieldTable:
		m.Table, known = strings.Clone(text), isText || v.Kind() == consteval.Null
	case FieldPrimaryKey:
		m.PrimaryKey = strings.Clone(text)
	case FieldKeyType:
		m.KeyType = strings.Clone(text)
	case FieldIncrementing:
		m.Incrementing, known = v.Bool()
	case FieldTimestamps:
		m.Timestamps, known = v.Bool()
	case FieldCreatedAt, FieldUpdatedAt, FieldDeletedAt:
		known = isText || v.Kind() == consteval.Null
		*m.dateColumn(field) = strings.Clone(text)
	case FieldCasts:
		table := r.castMap(x, v)
		m.Casts, m.UnreadCasts, known = table.Casts, table.Unread, !table.Partial
	}
	if known {
		m.Read, m.Unread = m.Read.with(field), m.Unread.without(field)
	}
}

func (m *Model) dateColumn(field ModelField) *string {
	switch field {
	case FieldCreatedAt:
		return &m.CreatedAt
	case FieldUpdatedAt:
		return &m.UpdatedAt
	}
	return &m.DeletedAt
}

func (r *modelReader) method(m *Model, method ast.Method) bool {
	if method.Body().IsNil() {
		return false
	}
	name := method.Name().Span().Text(r.f.Src)
	if strings.EqualFold(name, castsName) {
		return r.casts(m, method)
	}
	for _, s := range method.Body().Stmts().All() {
		ret, ok := ast.As[ast.Return](s)
		if !ok || ret.Value().IsNil() {
			continue
		}
		if relation, ok := r.relation(name, ret.Value()); ok {
			m.Relations = append(m.Relations, relation)
			return true
		}
	}
	return false
}

func (r modelReader) casts(m *Model, method ast.Method) bool {
	var first ast.Return
	ast.Walk(method.Body().Node(), func(n ast.Node) bool {
		if ret, ok := ast.As[ast.Return](n); ok && first.IsNil() {
			first = ret
		}
		return first.IsNil()
	})
	var own []ast.Expr
	ast.Walk(method.Body().Node(), func(n ast.Node) bool {
		if ret, ok := ast.As[ast.Return](n); ok && !ret.Value().IsNil() {
			own = append(own, ret.Value())
		}
		return !nestedFunction(n)
	})
	if len(own) == 0 {
		return false
	}
	if !first.Value().IsNil() && first.Value().Kind() == ast.KindArray {
		m.FirstReturnedCasts = r.castMap(first.Value(), r.in.Eval(first.Value()))
	}
	m.MethodCasts = CastTable{Casts: map[string]string{}, Partial: len(own) > 1}
	for _, x := range own {
		table := r.castMap(x, r.in.Eval(x))
		m.MethodCasts.overlay(table)
	}
	return true
}

func nestedFunction(n ast.Node) bool {
	if _, ok := symbols.ClassDeclOf(n); ok {
		return true
	}
	switch n.Kind() {
	case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
		return true
	}
	return false
}

func (t *CastTable) overlay(other CastTable) {
	for attribute, cast := range other.Casts {
		t.Unread = slices.DeleteFunc(t.Unread, func(u UnreadCast) bool { return u.Attribute == attribute })
		t.Casts[attribute] = cast
	}
	for _, u := range other.Unread {
		delete(t.Casts, u.Attribute)
		t.Unread = append(slices.DeleteFunc(t.Unread, func(known UnreadCast) bool { return known.Attribute == u.Attribute }), u)
	}
	t.Partial = t.Partial || other.Partial
}

func (r modelReader) relation(method string, x ast.Expr) (Relation, bool) {
	for {
		call, ok := ast.As[ast.MethodCall](x)
		if !ok {
			return Relation{}, false
		}
		if !r.f.IsThis(call.Object()) {
			x = call.Object()
			continue
		}
		kind, ok := relationKind(r.f.Identifier(call.Name()))
		if !ok {
			return Relation{}, false
		}
		relation := Relation{Method: strings.Clone(method), Kind: kind}
		if kind == MorphTo {
			return relation, true
		}
		if x, ok := call.Args().Find(0, relationRelatedParam, r.f.Src); ok {
			if related, ok := r.in.Eval(x).Text(); ok {
				relation.Related = strings.Clone(related)
			}
		}
		return relation, true
	}
}

func texts(v consteval.Value) []string {
	if v.Kind() != consteval.Array {
		return nil
	}
	out := make([]string, 0, v.Items().Len())
	for _, item := range v.Items().All() {
		if s, ok := item.Value.Text(); ok {
			out = append(out, strings.Clone(s))
		}
	}
	return out
}

func (r modelReader) castMap(x ast.Expr, v consteval.Value) CastTable {
	if v.Kind() != consteval.Array {
		return CastTable{Partial: true}
	}
	casts := make(map[string]string, v.Items().Len())
	var unread []UnreadCast
	for _, item := range v.Items().All() {
		key, isKey := item.Key.StringCast()
		if !isKey {
			continue
		}
		if value, isText := item.Value.Text(); isText {
			casts[strings.Clone(key)] = strings.Clone(value)
			continue
		}
		u := UnreadCast{Attribute: strings.Clone(key)}
		if expr, ok := r.itemExpr(x, key); ok {
			u.Expr = expr.ID()
			u.Caster = r.casterCall(expr)
		}
		unread = append(unread, u)
	}
	return CastTable{Casts: casts, Unread: unread, Partial: !v.Complete()}
}

func (r modelReader) itemExpr(x ast.Expr, key string) (ast.Expr, bool) {
	var found ast.Expr
	array, ok := ast.As[ast.Array](x)
	if !ok {
		return found, false
	}
	for _, item := range array.Items().All() {
		if item.Unpack() {
			if _, overrides := r.in.Eval(item.Value()).Lookup(key); overrides {
				found = ast.Expr{}
			}
			continue
		}
		if item.Key().IsNil() {
			continue
		}
		if name, ok := r.in.Eval(item.Key()).StringCast(); ok && name == key {
			found = item.Value()
		}
	}
	return found, !found.IsNil()
}
