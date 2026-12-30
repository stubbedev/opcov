package discovery

import (
	"cmp"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/token"
)

const (
	schemaParamTable    = "table"
	schemaParamCallback = "callback"
	schemaParamFrom     = "from"
	schemaParamTo       = "to"
	schemaParamType     = "type"
	schemaParamName     = "name"
)

const (
	migrationsDir    = "migrations"
	schemaFacade     = `Illuminate\Support\Facades\Schema`
	schemaAlias      = "Schema"
	blueprintClass   = `Illuminate\Database\Schema\Blueprint`
	connectionMethod = "connection"
	setConnection    = "setConnection"
	createMethod     = "create"
	tableMethod      = "table"
	dropMethod       = "drop"
	dropIfExists     = "dropIfExists"
	renameMethod     = "rename"
	nullableMethod   = "nullable"
	unsignedMethod   = "unsigned"
	trueConstant     = "true"
	foreignIDFor     = "foreignIdFor"
	foreignUUIDFor   = "foreignUuidFor"
	foreignULIDFor   = "foreignUlidFor"
	typeSuffix       = "_type"
	keySeparator     = "_"
	defaultKey       = "id"

	rememberTokenColumn = "remember_token"
	createdAtColumn     = "created_at"
	updatedAtColumn     = "updated_at"
	deletedAtColumn     = "deleted_at"
	uuidColumn          = "uuid"
	ulidColumn          = "ulid"
	ipAddressColumn     = "ip_address"
	macAddressColumn    = "mac_address"

	softDeletesMethod         = "softDeletes"
	softDeletesTzMethod       = "softDeletesTz"
	softDeletesDatetimeMethod = "softDeletesDatetime"
	dropSoftDeletesMethod     = "dropSoftDeletes"
	dropSoftDeletesTzMethod   = "dropSoftDeletesTz"
	ipAddressMethod           = "ipAddress"
	macAddressMethod          = "macAddress"

	blueprintRememberToken        = "remembertoken"
	blueprintDropRememberToken    = "dropremembertoken"
	blueprintTimestamps           = "timestamps"
	blueprintTimestampsTz         = "timestampstz"
	blueprintDatetimes            = "datetimes"
	blueprintNullableTimestamps   = "nullabletimestamps"
	blueprintNullableTimestampsTz = "nullabletimestampstz"
	blueprintDropTimestamps       = "droptimestamps"
	blueprintDropTimestampsTz     = "droptimestampstz"

	blueprintAddColumn                = "addcolumn"
	blueprintInteger                  = "integer"
	blueprintTinyInteger              = "tinyinteger"
	blueprintSmallInteger             = "smallinteger"
	blueprintMediumInteger            = "mediuminteger"
	blueprintBigInteger               = "biginteger"
	blueprintYear                     = "year"
	blueprintIncrements               = "increments"
	blueprintID                       = "id"
	blueprintUnsignedBigInteger       = "unsignedbiginteger"
	blueprintUnsignedInteger          = "unsignedinteger"
	blueprintUnsignedMediumInteger    = "unsignedmediuminteger"
	blueprintUnsignedSmallInteger     = "unsignedsmallinteger"
	blueprintUnsignedTinyInteger      = "unsignedtinyinteger"
	blueprintIntegerIncrements        = "integerincrements"
	blueprintMediumIncrements         = "mediumincrements"
	blueprintSmallIncrements          = "smallincrements"
	blueprintTinyIncrements           = "tinyincrements"
	blueprintBigIncrements            = "bigincrements"
	blueprintForeignID                = "foreignid"
	blueprintChar                     = "char"
	blueprintDateTimeTz               = "datetimetz"
	blueprintDate                     = "date"
	blueprintDateTime                 = "datetime"
	blueprintForeignULID              = "foreignulid"
	blueprintForeignUUID              = "foreignuuid"
	blueprintIPAddress                = "ipaddress"
	blueprintJSON                     = "json"
	blueprintJSONB                    = "jsonb"
	blueprintLineString               = "linestring"
	blueprintLongText                 = "longtext"
	blueprintMacAddress               = "macaddress"
	blueprintMediumText               = "mediumtext"
	blueprintMultiLineString          = "multilinestring"
	blueprintString                   = "string"
	blueprintText                     = "text"
	blueprintTime                     = "time"
	blueprintTimestamp                = "timestamp"
	blueprintTimestampTz              = "timestamptz"
	blueprintTimeTz                   = "timetz"
	blueprintULID                     = "ulid"
	blueprintUUID                     = "uuid"
	blueprintBinary                   = "binary"
	blueprintBoolean                  = "boolean"
	blueprintGeometry                 = "geometry"
	blueprintGeometryCollection       = "geometrycollection"
	blueprintMultiPoint               = "multipoint"
	blueprintMultiPolygon             = "multipolygon"
	blueprintMultiPolygonZ            = "multipolygonz"
	blueprintPoint                    = "point"
	blueprintPolygon                  = "polygon"
	blueprintComputed                 = "computed"
	blueprintDouble                   = "double"
	blueprintFloat                    = "float"
	blueprintUnsignedDecimal          = "unsigneddecimal"
	blueprintDecimal                  = "decimal"
	blueprintAfter                    = "after"
	blueprintDropColumn               = "dropcolumn"
	blueprintDropIfExists             = "dropifexists"
	blueprintDropSoftDeletes          = "dropsoftdeletes"
	blueprintDropSoftDeletesTz        = "dropsoftdeletestz"
	blueprintRemoveColumn             = "removecolumn"
	blueprintDrop                     = "drop"
	blueprintDropForeign              = "dropforeign"
	blueprintDropFullText             = "dropfulltext"
	blueprintDropIndex                = "dropindex"
	blueprintDropPrimary              = "dropprimary"
	blueprintDropUnique               = "dropunique"
	blueprintForeign                  = "foreign"
	blueprintFullText                 = "fulltext"
	blueprintIndex                    = "index"
	blueprintPrimary                  = "primary"
	blueprintRawIndex                 = "rawindex"
	blueprintRenameIndex              = "renameindex"
	blueprintSpatialIndex             = "spatialindex"
	blueprintUnique                   = "unique"
	blueprintDropSpatialIndex         = "dropspatialindex"
	blueprintVectorIndex              = "vectorindex"
	blueprintDropMorphs               = "dropmorphs"
	blueprintEnum                     = "enum"
	blueprintMorphs                   = "morphs"
	blueprintNullableMorphs           = "nullablemorphs"
	blueprintNullableNumericMorphs    = "nullablenumericmorphs"
	blueprintNullableULIDMorphs       = "nullableulidmorphs"
	blueprintNullableUUIDMorphs       = "nullableuuidmorphs"
	blueprintNumericMorphs            = "numericmorphs"
	blueprintRename                   = "rename"
	blueprintRenameColumn             = "renamecolumn"
	blueprintSet                      = "set"
	blueprintSoftDeletesTz            = "softdeletestz"
	blueprintSoftDeletesDatetime      = "softdeletesdatetime"
	blueprintSoftDeletes              = "softdeletes"
	blueprintULIDMorphs               = "ulidmorphs"
	blueprintEngine                   = "engine"
	blueprintCharset                  = "charset"
	blueprintCollation                = "collation"
	blueprintComment                  = "comment"
	blueprintTemporary                = "temporary"
	blueprintInnoDB                   = "innodb"
	blueprintDropForeignIDFor         = "dropforeignidfor"
	blueprintDropConstrainedForeignID = "dropconstrainedforeignid"
	blueprintStartingValue            = "startingvalue"
	blueprintTinyText                 = "tinytext"
	blueprintGeography                = "geography"
	blueprintVector                   = "vector"
	blueprintTSVector                 = "tsvector"
	blueprintRawColumn                = "rawcolumn"
	blueprintDropDatetimes            = "dropdatetimes"
	blueprintUUIDMorphs               = "uuidmorphs"
)

type ColumnType uint8

const (
	ColumnMixed ColumnType = iota
	ColumnInt
	ColumnNonNegativeInt
	ColumnString
	ColumnBool
	ColumnFloat
	ColumnEnum
	ColumnSet
)

type Column struct {
	Type     ColumnType
	Nullable bool
	Options  []string
}

// Presence tells whether something is there, or that it is not known.
type Presence uint8

const (
	Missing Presence = iota
	Present
	Unknown
)

type ModelKey struct {
	Table      string
	Key        string
	ForeignKey string
}

// ModelKeys gives the table and the keys of a model, which foreignIdFor() reads.
type ModelKeys func(class string) (ModelKey, Presence)

type schemaColumn struct {
	Column
	unknown bool
}

type schemaTable struct {
	columns   map[string]schemaColumn
	unknown   bool
	createdIn runSlot
}

// Schema is the tables that migrations make.
type Schema struct {
	tables map[string]schemaTable
	open   bool
}

// Creates reports whether the migrations leave a table of that name.
func (s Schema) Creates(table string) bool {
	_, ok := s.tables[table]
	return ok
}

func (s Schema) Column(table, column string) (Column, Presence) {
	t, ok := s.tables[table]
	switch {
	case !ok && s.open || t.unknown:
		return Column{}, Unknown
	case !ok:
		return Column{}, Missing
	}
	c, ok := t.columns[column]
	switch {
	case !ok:
		return Column{}, Missing
	case c.unknown:
		return Column{}, Unknown
	}
	return c.Column, Present
}

type opKind uint8

const (
	opCreate opKind = iota
	opCheck
	opDropAllTables
	opUnnamedTable
	opDropTable
	opRenameTable
	opSetColumn
	opForeignKey
	opDropColumn
	opRenameColumn
	opUnknownTable
	opRawTable
	opUnknownSchema
)

type op struct {
	kind     opKind
	table    string
	name     string
	to       string
	column   Column
	model    string
	keyed    bool
	byID     bool
	unsigned bool
	negated  bool
	when     runSlot
	slot     runSlot
}

// Migrations are the migrations of an application in the order in which they run.
type Migrations struct {
	ops   []op
	slots runSlot
}

func MigrationsDir(root string) string { return filepath.Join(root, databaseDir, migrationsDir) }

// ReadMigrations reads the migrations in the directories, in the order Laravel
// runs them. A directory that does not exist has none.
func ReadMigrations(fsys fs.FS, dirs ...string) (Migrations, error) {
	var paths []string
	for _, dir := range dirs {
		found, err := migrationFiles(fsys, dir)
		if err != nil {
			return Migrations{}, err
		}
		paths = append(paths, found...)
	}
	slices.SortFunc(paths, func(a, b string) int {
		return cmp.Or(strings.Compare(filepath.Base(a), filepath.Base(b)), strings.Compare(a, b))
	})
	var r migrationReader
	for _, path := range slices.Compact(paths) {
		src, err := hostfs.ReadString(fsys, path)
		if err != nil {
			return Migrations{}, hostfs.ReadError(path, err)
		}
		if err := phpfile.Inspect(path, src, r.file); err != nil {
			return Migrations{}, err
		}
	}
	return Migrations{ops: r.ops, slots: r.slots}, nil
}

// WithUnread gives the migrations as part of those that run: what the others do
// to the schema is not known.
func (m Migrations) WithUnread() Migrations {
	m.ops = append(slices.Clip(m.ops), op{kind: opUnknownSchema, when: alwaysRuns})
	return m
}

func migrationFiles(fsys fs.FS, dir string) ([]string, error) {
	if isSource(dir) {
		return []string{dir}, nil
	}
	var paths []string
	err := hostfs.Walk(fsys, dir, func(abs string, isDir bool) bool {
		if !isDir && isSource(abs) {
			paths = append(paths, strings.Clone(abs))
		}
		return true
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, hostfs.ListError(dir, err)
	}
	return paths, nil
}

func isSource(path string) bool {
	return strings.EqualFold(filepath.Ext(path), token.TextSourceExtension)
}

type migrationReader struct {
	f         *phpfile.File
	ops       []op
	methods   map[string]ast.Method
	blueprint blueprint
	when      runSlot
	slots     runSlot
	depth     int
}

func (r *migrationReader) emit(o op) {
	o.when = r.when
	r.ops = append(r.ops, o)
}

func (r *migrationReader) file(f *phpfile.File) {
	r.when = alwaysRuns
	if len(f.Tree.Errors) > 0 {
		r.emit(op{kind: opUnknownSchema})
		return
	}
	r.f = f
	ast.Walk(f.Tree.Program().Node(), func(n ast.Node) bool {
		if c, ok := ast.As[ast.ClassDecl](n); ok {
			r.migration(c)
			return false
		}
		return true
	})
}

func (r *migrationReader) statement(call ast.ArgList, name string) bool {
	switch name {
	case createMethod:
		r.alterTable(call, true)
	case tableMethod:
		r.alterTable(call, false)
	case dropMethod, dropIfExists:
		r.onTable(call, op{kind: opDropTable})
	case dropAllTablesMethod:
		r.emit(op{kind: opDropAllTables})
	case dropColumnsMethod:
		if table, ok := r.literalArg(call, 0, schemaParamTable); ok {
			columns, _ := call.Find(1, schemaParamColumns, r.f.Src)
			r.dropColumns(table, columns)
		} else {
			r.emit(op{kind: opUnknownSchema})
		}
	case whenHasColumn, whenDoesntHaveColumn:
		r.onTable(call, op{kind: opUnknownTable})
	case renameMethod:
		from, fromOK := r.literalArg(call, 0, schemaParamFrom)
		to, toOK := r.literalArg(call, 1, schemaParamTo)
		if !fromOK || !toOK {
			r.emit(op{kind: opUnknownSchema})
			return true
		}
		r.emit(op{kind: opRenameTable, table: from, to: to})
	default:
		return false
	}
	return true
}

func (r *migrationReader) onTable(call ast.ArgList, o op) {
	table, ok := r.literalArg(call, 0, schemaParamTable)
	if !ok {
		r.emit(op{kind: opUnknownSchema})
		return
	}
	o.table = table
	r.emit(o)
}

func (r *migrationReader) schemaCall(x ast.Expr) (ast.ArgList, string, bool) {
	if call, ok := ast.As[ast.StaticCall](x); ok && r.isSchema(call.Class()) {
		return call.Args(), r.f.Identifier(call.Name()), true
	}
	call, ok := ast.As[ast.MethodCall](x)
	if !ok {
		return ast.ArgList{}, token.TextNone, false
	}
	if !r.buildsSchema(call.Object()) && !r.takesBlueprint(call.Args()) {
		return ast.ArgList{}, token.TextNone, false
	}
	return call.Args(), r.f.Identifier(call.Name()), true
}

func (r *migrationReader) buildsSchema(x ast.Expr) bool {
	if r.calls(x, getSchemaBuilderMethod) {
		return true
	}
	conn, ok := ast.As[ast.StaticCall](x)
	return ok && r.isSchema(conn.Class()) && (r.calls(x, connectionMethod) || r.calls(x, setConnection))
}

func (r *migrationReader) isSchema(class ast.Expr) bool {
	name := r.f.ClassName(class)
	return strings.EqualFold(name, schemaFacade) || strings.EqualFold(name, schemaAlias)
}

func (r *migrationReader) literalArg(args ast.ArgList, position int, name string) (string, bool) {
	x, ok := args.Find(position, name, r.f.Src)
	if !ok {
		return token.TextNone, false
	}
	return r.literal(x)
}

func (r *migrationReader) literal(x ast.Expr) (string, bool) {
	s, ok := ast.StringValue(x, r.f.Src)
	return strings.Clone(s), ok
}

func (r *migrationReader) alterTable(args ast.ArgList, creating bool) {
	table, ok := r.literalArg(args, 0, schemaParamTable)
	if !ok {
		kind := opUnknownSchema
		if creating {
			kind = opUnnamedTable
		}
		r.emit(op{kind: kind})
		return
	}
	if creating {
		r.emit(op{kind: opCreate, table: table})
	}
	callback, _ := args.Find(1, schemaParamCallback, r.f.Src)
	r.altered(blueprint{table: table}, callback)
}

func (r *migrationReader) altered(b blueprint, callback ast.Expr) string {
	if !callback.IsNil() {
		if param, ok := closureParam(callback); ok && (param.Type().IsNil() || r.declaresBlueprint(param)) {
			b.param = r.f.Variable(param.Var())
			return r.blueprintBody(b, callback)
		}
	}
	r.emit(op{kind: opUnknownTable, table: b.table})
	return b.table
}

type columnCall struct {
	outer    ast.MethodCall
	first    ast.MethodCall
	method   string
	nullable bool
	unsigned bool
	first0   ast.Expr
	second   ast.Expr
}

func (r *migrationReader) columnCall(x ast.Expr) bool {
	outer, ok := ast.As[ast.MethodCall](x)
	if !ok {
		return false
	}
	c := columnCall{outer: outer, first: outer}
	root := x
	for {
		call, ok := ast.As[ast.MethodCall](root)
		if !ok {
			break
		}
		switch r.f.Identifier(call.Name()) {
		case nullableMethod:
			c.nullable = c.nullable || nullableArgument(r.f, call)
		case unsignedMethod:
			c.unsigned = true
		}
		c.first = call
		root = call.Object()
	}
	v, ok := ast.As[ast.Variable](root)
	if !ok || r.f.Variable(v) != r.blueprint.param {
		return false
	}
	c.method = r.f.Identifier(c.first.Name())
	if args := c.first.Args().Args(); args.Len() > 0 {
		c.first0 = args.At(0).Value()
		if args.Len() > 1 {
			c.second = args.At(1).Value()
		}
	}
	r.blueprint.table = r.column(r.blueprint.table, c)
	return true
}

func nullableArgument(f *phpfile.File, call ast.MethodCall) bool {
	args := call.Args().Args()
	if args.Len() == 0 {
		return true
	}
	fetch, ok := ast.As[ast.ConstFetch](args.At(0).Value())
	return !ok || strings.EqualFold(fetch.Span().Text(f.Src), trueConstant)
}

func (r *migrationReader) column(table string, c columnCall) string {
	method := strings.ToLower(c.method)
	switch {
	case c.method == foreignIDFor || c.method == foreignUUIDFor || c.method == foreignULIDFor:
		r.foreignKey(table, c)
		return table
	case slices.Contains(keepsColumns[:], method):
		return table
	case c.first0.IsNil() && (method == blueprintDrop || method == blueprintDropIfExists):
		r.emit(op{kind: opDropTable, table: table})
		return table
	case method == blueprintDropColumn || method == blueprintRemoveColumn:
		for _, arg := range c.first.Args().Args().All() {
			r.dropColumns(table, arg.Value())
		}
		return table
	case r.unnamed(table, method):
		return table
	case method == blueprintAfter:
		return r.altered(blueprint{table: table}, c.second)
	case method == blueprintRename:
		to, ok := r.literalArg(c.outer.Args(), 0, schemaParamTo)
		if !ok {
			r.emit(op{kind: opUnknownSchema})
			return table
		}
		r.emit(op{kind: opRenameTable, table: table, to: to})
		return to
	}
	name, ok := r.literal(c.first0)
	if c.first0.IsNil() {
		name, ok = defaultColumns[c.method]
	}
	if method == blueprintAddColumn {
		method, name, ok = r.addedColumn(c.first.Args())
	}
	if !ok || !r.alter(table, method, name, c) {
		r.emit(op{kind: opUnknownTable, table: table})
	}
	return table
}

func (r *migrationReader) addedColumn(args ast.ArgList) (string, string, bool) {
	method, typed := r.literalArg(args, 0, schemaParamType)
	name, named := r.literalArg(args, 1, schemaParamName)
	return strings.ToLower(method), name, typed && named
}

func (r *migrationReader) dropColumns(table string, x ast.Expr) {
	list, ok := ast.As[ast.Array](x)
	if !ok {
		r.dropColumn(table, x)
		return
	}
	for _, item := range list.Items().All() {
		r.dropColumn(table, item.Value())
	}
}

func (r *migrationReader) dropColumn(table string, x ast.Expr) {
	name, ok := r.literal(x)
	if !ok {
		r.emit(op{kind: opUnknownTable, table: table})
		return
	}
	r.emit(op{kind: opDropColumn, table: table, name: name})
}

func (r *migrationReader) unnamed(table, method string) bool {
	switch method {
	case blueprintRememberToken:
		r.emit(op{kind: opSetColumn, table: table, name: rememberTokenColumn, column: Column{Type: ColumnString, Nullable: true}})
	case blueprintDropRememberToken:
		r.emit(op{kind: opDropColumn, table: table, name: rememberTokenColumn})
	case blueprintTimestamps, blueprintTimestampsTz, blueprintDatetimes, blueprintNullableTimestamps, blueprintNullableTimestampsTz:
		r.emit(op{kind: opSetColumn, table: table, name: createdAtColumn, column: Column{Type: ColumnString, Nullable: true}})
		r.emit(op{kind: opSetColumn, table: table, name: updatedAtColumn, column: Column{Type: ColumnString, Nullable: true}})
	case blueprintDropTimestamps, blueprintDropTimestampsTz, blueprintDropDatetimes:
		r.emit(op{kind: opDropColumn, table: table, name: createdAtColumn})
		r.emit(op{kind: opDropColumn, table: table, name: updatedAtColumn})
	default:
		return false
	}
	return true
}

var defaultColumns = map[string]string{
	softDeletesMethod: deletedAtColumn, softDeletesTzMethod: deletedAtColumn, softDeletesDatetimeMethod: deletedAtColumn,
	dropSoftDeletesMethod: deletedAtColumn, dropSoftDeletesTzMethod: deletedAtColumn,
	uuidColumn: uuidColumn, defaultKey: defaultKey, ulidColumn: ulidColumn,
	ipAddressMethod: ipAddressColumn, macAddressMethod: macAddressColumn,
}

func (r *migrationReader) foreignKey(table string, c columnCall) {
	o := op{kind: opForeignKey, table: table, column: Column{Nullable: c.nullable}, unsigned: c.unsigned}
	if fetch, ok := ast.As[ast.ClassConstFetch](c.first0); ok {
		o.model = r.f.ClassName(fetch.Class())
	} else if s, ok := r.literal(c.first0); ok {
		o.model = s
	}
	if o.model == token.TextNone {
		r.emit(op{kind: opUnknownTable, table: table})
		return
	}
	o.model = strings.Clone(strings.TrimPrefix(o.model, token.TextNamespaceSeparator))
	if name, ok := r.literal(c.second); ok {
		o.name, o.keyed = name, true
	}
	o.byID = c.method == foreignIDFor
	if !o.byID {
		o.column.Type = ColumnString
	}
	r.emit(o)
}

var columnTypes = map[string]ColumnType{
	blueprintIncrements: ColumnNonNegativeInt, blueprintID: ColumnNonNegativeInt, blueprintUnsignedBigInteger: ColumnNonNegativeInt,
	blueprintUnsignedInteger: ColumnNonNegativeInt, blueprintUnsignedMediumInteger: ColumnNonNegativeInt,
	blueprintUnsignedSmallInteger: ColumnNonNegativeInt, blueprintUnsignedTinyInteger: ColumnNonNegativeInt,
	blueprintIntegerIncrements: ColumnNonNegativeInt, blueprintMediumIncrements: ColumnNonNegativeInt,
	blueprintSmallIncrements: ColumnNonNegativeInt, blueprintTinyIncrements: ColumnNonNegativeInt,
	blueprintBigIncrements: ColumnNonNegativeInt, blueprintForeignID: ColumnNonNegativeInt,
	blueprintChar: ColumnString, blueprintDateTimeTz: ColumnString, blueprintDate: ColumnString, blueprintDateTime: ColumnString,
	blueprintForeignULID: ColumnString, blueprintForeignUUID: ColumnString, blueprintIPAddress: ColumnString,
	blueprintJSON: ColumnString, blueprintJSONB: ColumnString, blueprintLineString: ColumnString, blueprintLongText: ColumnString,
	blueprintMacAddress: ColumnString, blueprintMediumText: ColumnString, blueprintMultiLineString: ColumnString,
	blueprintString: ColumnString, blueprintText: ColumnString, blueprintTime: ColumnString, blueprintTimestamp: ColumnString,
	blueprintTimestampTz: ColumnString, blueprintTimeTz: ColumnString, blueprintULID: ColumnString, blueprintUUID: ColumnString,
	blueprintBinary:   ColumnString,
	blueprintBoolean:  ColumnBool,
	blueprintGeometry: ColumnMixed, blueprintGeometryCollection: ColumnMixed, blueprintMultiPoint: ColumnMixed,
	blueprintMultiPolygon: ColumnMixed, blueprintMultiPolygonZ: ColumnMixed, blueprintPoint: ColumnMixed,
	blueprintPolygon: ColumnMixed, blueprintComputed: ColumnMixed,
	blueprintTinyText: ColumnMixed, blueprintGeography: ColumnMixed, blueprintVector: ColumnMixed, blueprintTSVector: ColumnMixed,
	blueprintRawColumn: ColumnMixed,
	blueprintDouble:    ColumnFloat, blueprintFloat: ColumnFloat, blueprintUnsignedDecimal: ColumnFloat, blueprintDecimal: ColumnFloat,
}

var integerTypes = [...]string{blueprintInteger, blueprintTinyInteger, blueprintSmallInteger, blueprintMediumInteger, blueprintBigInteger, blueprintYear}

var droppers = [...]string{
	blueprintDropSoftDeletes, blueprintDropSoftDeletesTz, blueprintDropConstrainedForeignID,
}

var keepsColumns = [...]string{
	blueprintEngine, blueprintCharset, blueprintCollation, blueprintComment, blueprintTemporary, blueprintInnoDB,
	blueprintDropForeignIDFor, blueprintStartingValue,
	blueprintDropForeign, blueprintDropFullText, blueprintDropIndex, blueprintDropPrimary, blueprintDropUnique, blueprintForeign,
	blueprintFullText, blueprintIndex, blueprintPrimary, blueprintRawIndex, blueprintRenameIndex, blueprintSpatialIndex,
	blueprintUnique, blueprintDropSpatialIndex, blueprintVectorIndex,
}

type morph struct {
	id       ColumnType
	nullable bool
}

var morphs = map[string]morph{
	blueprintMorphs:                {id: ColumnInt},
	blueprintNullableMorphs:        {id: ColumnInt, nullable: true},
	blueprintNullableNumericMorphs: {id: ColumnNonNegativeInt, nullable: true},
	blueprintNullableULIDMorphs:    {id: ColumnString, nullable: true},
	blueprintNullableUUIDMorphs:    {id: ColumnString, nullable: true},
	blueprintNumericMorphs:         {id: ColumnNonNegativeInt},
	blueprintULIDMorphs:            {id: ColumnString},
	blueprintUUIDMorphs:            {id: ColumnString},
}

func (r *migrationReader) alter(table, method, name string, c columnCall) bool {
	set := func(column Column) { r.emit(op{kind: opSetColumn, table: table, name: name, column: column}) }
	if m, ok := morphs[method]; ok {
		nullable := c.nullable || m.nullable
		r.emit(op{kind: opSetColumn, table: table, name: name + typeSuffix, column: Column{Type: ColumnString, Nullable: nullable}})
		r.emit(op{kind: opSetColumn, table: table, name: name + keySeparator + defaultKey, column: Column{Type: m.id, Nullable: nullable}})
		return true
	}
	if t, ok := columnTypes[method]; ok {
		set(Column{Type: t, Nullable: c.nullable})
		return true
	}
	switch {
	case slices.Contains(integerTypes[:], method):
		t := ColumnInt
		if c.unsigned {
			t = ColumnNonNegativeInt
		}
		set(Column{Type: t, Nullable: c.nullable})
	case method == blueprintSoftDeletes || method == blueprintSoftDeletesTz || method == blueprintSoftDeletesDatetime:
		set(Column{Type: ColumnString, Nullable: true})
	case slices.Contains(droppers[:], method):
		r.emit(op{kind: opDropColumn, table: table, name: name})
	case method == blueprintDropMorphs:
		r.emit(op{kind: opDropColumn, table: table, name: name + typeSuffix})
		r.emit(op{kind: opDropColumn, table: table, name: name + keySeparator + defaultKey})
	case method == blueprintEnum:
		set(Column{Type: ColumnEnum, Nullable: c.nullable, Options: r.options(c.second)})
	case method == blueprintSet:
		set(Column{Type: ColumnSet, Nullable: c.nullable, Options: r.options(c.second)})
	case method == blueprintRenameColumn:
		to, ok := r.literal(c.second)
		if ok {
			r.emit(op{kind: opRenameColumn, table: table, name: name, to: to})
		}
		return ok
	default:
		return false
	}
	return true
}

func (r *migrationReader) options(x ast.Expr) []string {
	list, ok := ast.As[ast.Array](x)
	if !ok {
		return nil
	}
	out := make([]string, 0, list.Items().Len())
	for _, item := range list.Items().All() {
		s, ok := r.literal(item.Value())
		if !ok {
			return nil
		}
		out = append(out, s)
	}
	return out
}

// ForeignKey gives the column that Eloquent takes to refer to a model.
func ForeignKey(class, key string) (string, bool) {
	snaked, ok := snake([]consteval.Value{consteval.StringValue(classBasename(class))}).Text()
	return snaked + keySeparator + key, ok
}

func classBasename(class string) string {
	return class[strings.LastIndexByte(class, token.CharBackslash)+1:]
}
