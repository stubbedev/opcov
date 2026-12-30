package outcomes

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	pluckMethod     = "pluck"
	queryMethod     = "query"
	selectMethod    = "select"
	addSelectMethod = "addselect"

	framework          = `Illuminate\`
	eloquentAttributes = `Illuminate\Database\Eloquent\Attributes\`
	tableProperty      = "table"
	connectionProperty = "connection"
	bootPrefix         = "boot"
	initializePrefix   = "initialize"

	columnParameter = "column"
	tableSeparator  = "."
	selectAlias     = " as "
	everyColumn     = "*"
)

var (
	queryBuilding = []string{
		"__construct", "query", "newQuery", "newModelQuery", "newQueryWithoutScopes", "newQueryWithoutRelationships",
		"newEloquentBuilder", "newBaseQueryBuilder", "registerGlobalScopes", "getTable", "getConnectionName", "getConnection", "resolveConnection",
	}
	globalScoping = []string{"addglobalscope", "addglobalscopes"}
	rowFilters    = map[string]bool{
		"where": true, "orwhere": true, "wherenot": true, "wherein": true, "orwherein": true, "wherenotin": true, "whereintegerinraw": true,
		"whereintegernotinraw": true, "wherenull": true, "orwherenull": true, "wherenotnull": true, "orwherenotnull": true, "wherebetween": true,
		"wherenotbetween": true, "wheredate": true, "wherecolumn": true, "whereraw": true, "whereexists": true, "wherenotexists": true,
		"wherekey": true, "wherekeynot": true, "wherelike": true, "wherehas": true, "orwherehas": true, "wheredoesnthave": true, "has": true,
		"doesnthave": true, "whererelation": true, "wherebelongsto": true, "orderby": true, "orderbydesc": true, "orderbyraw": true, "latest": true,
		"oldest": true, "reorder": true, "inrandomorder": true, "limit": true, "take": true, "skip": true, "offset": true, "forpage": true,
		"distinct": true, "withtrashed": true, "onlytrashed": true, "withouttrashed": true, "withoutglobalscope": true, "withoutglobalscopes": true,
		"with": true, "without": true, "lockforupdate": true,
	}
)

type query struct {
	model   string
	columns []string
}

func (f *file) pluckedCollection(call ast.MethodCall) (types.Type, bool) {
	if f.methodName(call) != pluckMethod {
		return types.Type{}, false
	}
	argument, given := call.Args().Find(0, columnParameter, f.source.Src)
	if !given {
		return types.Type{}, false
	}
	plucked, isLiteral := f.literalText(argument)
	from, isQuery := f.queried(call.Object())
	if !isLiteral || !isQuery {
		return types.Type{}, false
	}
	nullable := false
	for _, model := range f.x.Hierarchy().Runtimes(from.model) {
		table, plain := f.plainTable(model)
		column := strings.TrimPrefix(plucked, table+tableSeparator)
		if !plain || strings.Contains(column, tableSeparator) || !selects(from.columns, table, column) || !consumers.ReadsRaw(f.x.Hierarchy(), model, column) {
			return types.Type{}, false
		}
		mayBeNull, isInteger := f.facts().migrated.integer(table, column)
		if !isInteger {
			return types.Type{}, false
		}
		nullable = nullable || mayBeNull
	}
	values := []types.Type{f.arena.Int(), f.arena.String(types.Numeric)}
	if nullable {
		values = append(values, f.arena.Null())
	}
	return f.holding(f.result.TypeOf(call.ID()), f.arena.Union(values...))
}

func (f *file) queried(e ast.Expr) (query, bool) {
	if started, isStatic := ast.As[ast.StaticCall](e); isStatic {
		model, named := f.className(started.Class())
		starts := named && strings.EqualFold(started.Name().Span().Text(f.source.Src), queryMethod) && f.x.Hierarchy().Is(model, index.EloquentModel)
		return query{model: model, columns: []string{everyColumn}}, starts
	}
	call, isCall := ast.As[ast.MethodCall](e)
	if !isCall || call.Name().Kind() != ast.KindIdentifierExpr || call.Nullsafe() {
		return query{}, false
	}
	from, isQuery := f.queried(call.Object())
	name := f.methodName(call)
	if !isQuery || f.holdsMacro(name) || f.scopedCall(from.model, name) {
		return query{}, false
	}
	switch name {
	case selectMethod, addSelectMethod:
		columns, literal := f.selected(call.Args().Args())
		if name == addSelectMethod {
			columns = slices.Concat(from.columns, columns)
		}
		return query{model: from.model, columns: columns}, literal
	}
	return from, rowFilters[name]
}

func (f *file) scopedCall(model, name string) bool {
	hierarchy := f.x.Hierarchy()
	return slices.ContainsFunc(hierarchy.Runtimes(model), func(runtime string) bool {
		_, scoped := hierarchy.Declaring(target.Method, runtime, index.PrefixScope+name)
		return scoped || !f.frameworkOwns(target.Method, runtime, name)
	})
}

func (f *file) frameworkOwns(kind target.Kind, class, member string) bool {
	declaring, declared := f.x.Hierarchy().Declaring(kind, class, member)
	return !declared || isFramework(declaring)
}

func isFramework(class string) bool {
	return len(class) > len(framework) && strings.EqualFold(class[:len(framework)], framework)
}

func (f *file) literalText(e ast.Expr) (string, bool) {
	typed := f.result.TypeOf(e.ID())
	if typed.IsNil() || typed.Kind() != types.KindStringLit || !f.trusted(e, everyDoubt) {
		return "", false
	}
	return typed.Literal(), true
}

func (f *file) selected(args ast.Nodes[ast.Arg]) ([]string, bool) {
	var columns []string
	literal := func(e ast.Expr) bool {
		column, isLiteral := f.literalText(e)
		columns = append(columns, column)
		return isLiteral
	}
	for _, arg := range args.All() {
		if arg.Unpack() || !arg.Name().IsNil() {
			return nil, false
		}
		list, isList := ast.As[ast.Array](arg.Value())
		if !isList {
			if !literal(arg.Value()) {
				return nil, false
			}
			continue
		}
		if anyOf(list.Items(), func(item ast.ArrayItem) bool { return item.Unpack() || !item.Key().IsNil() || !literal(item.Value()) }) {
			return nil, false
		}
	}
	return columns, len(columns) > 0
}

func selects(columns []string, table, column string) bool {
	found := false
	for _, selected := range columns {
		source, name, renamed := strings.Cut(strings.ToLower(selected), selectAlias)
		source = strings.TrimSpace(source)
		if !renamed {
			name = source[strings.LastIndex(source, tableSeparator)+1:]
		}
		if name = strings.TrimSpace(name); name != column && name != everyColumn {
			continue
		}
		if own := strings.TrimPrefix(source, table+tableSeparator); own != name {
			return false
		}
		found = true
	}
	return found
}

func (f *file) plainTable(model string) (string, bool) {
	hierarchy := f.x.Hierarchy()
	class, exists := hierarchy.Class(model)
	builder, built := hierarchy.Builder(model)
	if !exists || !built || !strings.EqualFold(builder, index.EloquentBuilder) || f.facts().scoped(hierarchy, model) || configuredByAttribute(hierarchy, model) {
		return "", false
	}
	if slices.ContainsFunc(queryBuilding, func(method string) bool { return !f.frameworkOwns(target.Method, model, method) }) {
		return "", false
	}
	for member := range class.Members() {
		name, declaring := strings.ToLower(member.Name()), member.Declaring().Name()
		if isFramework(declaring) {
			continue
		}
		if strings.HasPrefix(name, initializePrefix) || strings.HasPrefix(name, bootPrefix) && !f.project(member.Member()) {
			return "", false
		}
	}
	if !f.frameworkOwns(target.Property, model, connectionProperty) {
		return "", false
	}
	if f.frameworkOwns(target.Property, model, tableProperty) {
		return discovery.DefaultTable(class.Name())
	}
	declared, _ := class.Property(tableProperty)
	value := declared.Member().Value()
	if value.IsNil() || value.Kind() != types.KindStringLit {
		return "", false
	}
	return value.Literal(), true
}

func configuredByAttribute(hierarchy *index.Hierarchy, name string) bool {
	class, exists := hierarchy.Class(name)
	if !exists {
		return true
	}
	for attribute := range class.Decl().Attributes() {
		if strings.HasPrefix(strings.ToLower(attribute.Name()), strings.ToLower(eloquentAttributes)) {
			return true
		}
	}
	for trait := range class.Decl().Traits() {
		if !isFramework(trait) && configuredByAttribute(hierarchy, trait) {
			return true
		}
	}
	parent := class.Decl().Parent()
	return parent != "" && !isFramework(parent) && configuredByAttribute(hierarchy, parent)
}

type facts struct {
	migrated     migrated
	scopeHolders []string
	unheldScopes bool
}

func readFacts(x *index.Index) *facts {
	found := &facts{migrated: readMigrated(x)}
	for _, source := range slices.Concat(x.Sources(), x.ProviderSources()) {
		if strings.Contains(source.Lowered(), globalScoping[0]) {
			found.readScopes(&file{x: x, source: source})
		}
	}
	return found
}

func (known *facts) readScopes(f *file) {
	ast.Walk(f.source.Tree().Program().Node(), func(n ast.Node) bool {
		receiver, method, static := ast.MemberAccess(n)
		if receiver.IsNil() || !slices.Contains(globalScoping, strings.ToLower(method.Span().Text(f.source.Src))) {
			return true
		}
		holder, named := f.className(receiver)
		if !static || !named {
			known.unheldScopes = true
			return true
		}
		known.scopeHolders = append(known.scopeHolders, holder)
		return true
	})
}

func (known *facts) scoped(hierarchy *index.Hierarchy, model string) bool {
	return known.unheldScopes || slices.ContainsFunc(known.scopeHolders, func(holder string) bool {
		return hierarchy.Is(model, holder) || hierarchy.UsesTrait(model, holder)
	})
}
