package scripts

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/fold"
)

const (
	separator         = token.TextPathSeparator
	directorySepConst = "DIRECTORY_SEPARATOR"
	fileFacade        = `Illuminate\Support\Facades\File`
	appFacade         = `Illuminate\Support\Facades\App`
	finderClass       = `Symfony\Component\Finder\Finder`
	migratorBinding   = "migrator"
	migratorClass     = `Illuminate\Database\Migrations\Migrator`
)

var (
	environments = map[string]bool{"_ENV": true, "_SERVER": true}
	filesystems  = map[string]bool{"files": true, "filesystem": true}
	resolvers    = map[string]bool{"app": true, "resolve": true}
	shallowDepth = map[string]bool{"0": true, "== 0": true}
	passThrough  = map[string]bool{"realpath": true, "array_values": true, "array_unique": true, "iterator_to_array": true}
	pathGetters  = map[string]bool{"getpathname": true, "getrealpath": true, "__tostring": true}
)

type Root uint8

const (
	rootBase Root = iota
	rootApp
	rootConfig
	rootBootstrap
	rootDatabase
	rootResources
	rootPublic
	rootStorage
	rootLang
)

var rootDirectories = [...]string{
	rootBase:      "",
	rootApp:       "app",
	rootConfig:    "config",
	rootBootstrap: "bootstrap",
	rootDatabase:  "database",
	rootResources: "resources",
	rootPublic:    "public",
	rootStorage:   "storage",
	rootLang:      "lang",
}

var helperRoots = map[string]Root{
	"base_path":     rootBase,
	"app_path":      rootApp,
	"config_path":   rootConfig,
	"database_path": rootDatabase,
	"resource_path": rootResources,
	"public_path":   rootPublic,
	"storage_path":  rootStorage,
	"lang_path":     rootLang,
}

var methodRoots = map[string]Root{
	"basepath":      rootBase,
	"configpath":    rootConfig,
	"bootstrappath": rootBootstrap,
	"databasepath":  rootDatabase,
	"resourcepath":  rootResources,
	"publicpath":    rootPublic,
	"storagepath":   rootStorage,
	"langpath":      rootLang,
}

type relation uint8

const (
	named relation = iota
	own
	parent
	late
)

type Owner struct {
	relation relation
	class    string
}

type depth uint8

const (
	shallow depth = iota
	recursive
)

type entries uint8

const (
	entryNames entries = iota
	entryPaths
)

type Location interface{ parts() []Location }

// Locations has a value of every kind of location, for what stores them.
func Locations() []any {
	return []any{
		text(""),
		directory{},
		joined{},
		paths{},
		parentOf{},
		under(0),
		formatted{},
		glob{},
		listing{},
		migrations{},
		each{},
		constant{},
		called{},
		parameter{},
		property(""),
		classOf{},
		environment(""),
		coalesce{},
		unknown{},
	}
}

type (
	text      string
	directory struct{}
	joined    []Location
	paths     []Location
	parentOf  struct {
		of     Location
		levels int
	}
	under     Root
	formatted []Location
	glob      struct{ pattern Location }
	listing   struct {
		directory Location
		depth     depth
		entries   entries
		patterns  []string
	}
	migrations struct{ paths Location }
	each       []Location
	constant   struct {
		class Owner
		name  string
	}
	called struct {
		class  Owner
		method string
	}
	parameter struct {
		position int
		name     string
	}
	property    string
	classOf     struct{ class Owner }
	environment string
	coalesce    struct{ first, second Location }
	unknown     struct{}
)

func (text) parts() []Location        { return nil }
func (directory) parts() []Location   { return nil }
func (l joined) parts() []Location    { return l }
func (l paths) parts() []Location     { return l }
func (l parentOf) parts() []Location  { return []Location{l.of} }
func (under) parts() []Location       { return nil }
func (l formatted) parts() []Location { return l }
func (l glob) parts() []Location      { return []Location{l.pattern} }
func (l listing) parts() []Location   { return []Location{l.directory} }
func (l migrations) parts() []Location {
	return []Location{l.paths}
}
func (l each) parts() []Location      { return l }
func (constant) parts() []Location    { return nil }
func (called) parts() []Location      { return nil }
func (parameter) parts() []Location   { return nil }
func (property) parts() []Location    { return nil }
func (classOf) parts() []Location     { return nil }
func (environment) parts() []Location { return nil }
func (l coalesce) parts() []Location  { return []Location{l.first, l.second} }
func (unknown) parts() []Location     { return nil }

func takesArguments(l Location) bool {
	if _, ok := l.(parameter); ok {
		return true
	}
	return slices.ContainsFunc(l.parts(), takesArguments)
}

type binding struct {
	variable string
	location Location
}

type reader struct {
	src   string
	names *names.Table
	bound []binding
}

func (r reader) argument(list ast.ArgList, position int, name string) (ast.Expr, bool) {
	return Argument(list, r.src, position, name)
}

func Argument(list ast.ArgList, src string, position int, name string) (ast.Expr, bool) {
	for at, arg := range list.Args().All() {
		if !arg.Name().IsNil() {
			if arg.Name().Span().Text(src) == name {
				return arg.Value(), true
			}
			continue
		}
		if at == position && !arg.Unpack() && !arg.Placeholder() {
			return arg.Value(), true
		}
	}
	return ast.Expr{}, false
}

func ArgumentValues(list ast.ArgList) []ast.Expr {
	values := make([]ast.Expr, 0, list.Args().Len())
	for _, arg := range list.Args().All() {
		values = append(values, arg.Value())
	}
	return values
}

func classKey(class string) string {
	return lower(strings.TrimPrefix(class, token.TextNamespaceSeparator))
}

func lower(s string) string { return token.ToLowerASCII(s) }

const Extension = ".php"

func IsPHP(path string) bool {
	name := filepath.Base(path)
	return filepath.Ext(name) == Extension && len(name) > len(Extension)
}

func isCallable(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindClosure, ast.KindArrowFunction:
		return true
	}
	return false
}

func (r reader) text(n ast.Node) string { return n.Span().Text(r.src) }

func (r reader) stringLiteral(e ast.Expr) (string, bool) { return ast.StringValue(e, r.src) }

func (r reader) identifier(e ast.Expr) (string, bool) {
	if e.Kind() != ast.KindIdentifierExpr {
		return token.TextNone, false
	}
	return r.text(e.Node()), true
}

func classNameNode(e ast.Expr) (ast.Name, bool) {
	if fetch, ok := ast.As[ast.ConstFetch](e); ok {
		return fetch.Name(), true
	}
	return ast.As[ast.Name](e)
}

func (r reader) resolved(name ast.Name) string {
	if resolved, ok := r.names.Lookup(name.ID()); ok {
		return resolved.Name
	}
	return strings.TrimPrefix(r.text(name.Node()), token.TextNamespaceSeparator)
}

func (r reader) namedClass(e ast.Expr) (string, bool) {
	class, ok := r.owner(e)
	return class.class, ok && class.relation == named
}

func (r reader) isClass(e ast.Expr, class string) bool {
	name, ok := r.namedClass(e)
	return ok && strings.EqualFold(name, class)
}

func (r reader) owner(e ast.Expr) (Owner, bool) {
	name, ok := classNameNode(e)
	if !ok {
		return Owner{}, false
	}
	switch written := r.text(name.Node()); {
	case token.EqualFoldASCII(written, token.TextSelf):
		return Owner{relation: own}, true
	case token.EqualFoldASCII(written, token.TextStatic):
		return Owner{relation: late}, true
	case token.EqualFoldASCII(written, token.TextParent):
		return Owner{relation: parent}, true
	}
	return Owner{relation: named, class: r.resolved(name)}, true
}

func (r reader) functionName(e ast.Expr) (string, bool) {
	fetch, ok := ast.As[ast.ConstFetch](e)
	if !ok {
		return token.TextNone, false
	}
	name := r.text(fetch.Name().Node())
	if at := strings.LastIndex(name, token.TextNamespaceSeparator); at >= 0 {
		name = name[at+1:]
	}
	return lower(name), true
}

func (r reader) variableName(e ast.Expr) (string, bool) {
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return token.TextNone, false
	}
	return ast.VariableName(r.src, v), true
}

func (r reader) isFilesystem(object ast.Expr) bool {
	switch object.Kind() {
	case ast.KindVariable:
		name, _ := r.variableName(object)
		return fold.Get(filesystems, name)
	case ast.KindPropertyFetch:
		name, ok := r.identifier(ast.Narrow[ast.PropertyFetch](object).Name())
		return ok && fold.Get(filesystems, name)
	}
	return r.isClass(object, fileFacade)
}

func (r reader) isMigrator(object ast.Expr) bool {
	binds := func(name string) bool { return strings.EqualFold(name, migratorBinding) }
	switch object.Kind() {
	case ast.KindVariable:
		name, _ := r.variableName(object)
		return binds(name)
	case ast.KindPropertyFetch:
		name, ok := r.identifier(ast.Narrow[ast.PropertyFetch](object).Name())
		return ok && binds(name)
	case ast.KindArrayDimFetch:
		index, ok := r.stringLiteral(ast.Narrow[ast.ArrayDimFetch](object).Dim())
		return ok && binds(index)
	case ast.KindCall:
		call := ast.Narrow[ast.Call](object)
		function, ok := r.functionName(call.Callee())
		if !ok || !resolvers[function] {
			return false
		}
		abstract, ok := r.argument(call.Args(), 0, "abstract")
		if !ok {
			return false
		}
		if binding, ok := r.stringLiteral(abstract); ok {
			return binds(binding) || strings.EqualFold(strings.TrimPrefix(binding, token.TextNamespaceSeparator), migratorClass)
		}
		return r.classConstant(abstract, migratorClass)
	}
	return false
}

func (r reader) classConstant(e ast.Expr, class string) bool {
	fetch, ok := ast.As[ast.ClassConstFetch](e)
	if !ok {
		return false
	}
	name, ok := r.identifier(fetch.Name())
	return ok && strings.EqualFold(name, token.TextClass) && r.isClass(fetch.Class(), class)
}

func (r reader) location(e ast.Expr) Location {
	switch e.Kind() {
	case ast.KindLiteral:
		if value, ok := r.stringLiteral(e); ok {
			return text(value)
		}
	case ast.KindInterpolatedString:
		return r.interpolated(ast.Narrow[ast.InterpolatedString](e))
	case ast.KindMagicConst:
		if ast.Narrow[ast.MagicConst](e).Token() == token.DirConst {
			return directory{}
		}
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		switch b.Op() {
		case token.Dot:
			return joined{r.location(b.Left()), r.location(b.Right())}
		case token.Coalesce:
			return coalesce{r.location(b.Left()), r.location(b.Right())}
		}
	case ast.KindCast:
		if c := ast.Narrow[ast.Cast](e); c.Token() == token.StringCast {
			return r.location(c.Operand())
		}
	case ast.KindArray:
		return r.each(ast.Narrow[ast.Array](e))
	case ast.KindVariable:
		name, _ := r.variableName(e)
		return r.variable(name)
	case ast.KindArrayDimFetch:
		return r.environment(ast.Narrow[ast.ArrayDimFetch](e))
	case ast.KindConstFetch:
		if r.text(ast.Narrow[ast.ConstFetch](e).Name().Node()) == directorySepConst {
			return text(separator)
		}
	case ast.KindCall:
		return r.function(ast.Narrow[ast.Call](e))
	case ast.KindMethodCall:
		return r.method(ast.Narrow[ast.MethodCall](e))
	case ast.KindStaticCall:
		return r.staticCall(ast.Narrow[ast.StaticCall](e))
	case ast.KindClassConstFetch:
		return r.constant(ast.Narrow[ast.ClassConstFetch](e))
	}
	return unknown{}
}

func (r reader) interpolated(s ast.InterpolatedString) Location {
	if s.Token() != token.DoubleQuote {
		return unknown{}
	}
	var parts joined
	for _, part := range s.Parts().All() {
		if part.Kind() != ast.KindStringPart {
			parts = append(parts, r.location(part))
			continue
		}
		value, ok := StringPart(part, r.src)
		if !ok {
			return unknown{}
		}
		parts = append(parts, text(value))
	}
	return parts
}

func StringPart(part ast.Expr, src string) (string, bool) {
	return lexer.Unquote(string(token.CharDoubleQuote) + part.Span().Text(src) + string(token.CharDoubleQuote))
}

func (r reader) variable(name string) Location {
	for _, b := range slices.Backward(r.bound) {
		if b.variable == name {
			return b.location
		}
	}
	return unknown{}
}

func (r *reader) bindAssigned(a ast.Assign) {
	if a.Op() != token.Equals || a.ByRef() {
		return
	}
	if name, ok := r.variableName(a.Target()); ok {
		r.bound = append(r.bound, binding{variable: name, location: r.location(a.Value())})
	}
}

func (r *reader) bindParameters(params ast.Nodes[ast.Param]) {
	for position, param := range params.All() {
		name := ast.VariableName(r.src, param.Var())
		var bound Location = unknown{}
		if !param.Variadic() {
			bound = parameter{position: position, name: name}
		}
		r.bound = append(r.bound, binding{variable: name, location: bound})
	}
}

func (r reader) callArguments(list ast.ArgList) []callArgument {
	locations := r.arguments(list)
	arguments := make([]callArgument, len(locations))
	for i, arg := range list.Args().All() {
		arguments[i].location = locations[i]
		if !arg.Name().IsNil() {
			arguments[i].name = r.text(arg.Name().Node())
		}
	}
	return arguments
}

func (r reader) environment(fetch ast.ArrayDimFetch) Location {
	name, ok := r.variableName(fetch.Array())
	if !ok || !environments[name] {
		return unknown{}
	}
	if key, ok := r.stringLiteral(fetch.Dim()); ok {
		return environment(key)
	}
	return unknown{}
}

func (r reader) each(a ast.Array) Location {
	var items each
	for _, item := range a.Items().All() {
		if item.IsNil() {
			items = append(items, unknown{})
			continue
		}
		items = append(items, r.location(item.Value()))
	}
	return items
}

func (r reader) arguments(list ast.ArgList) []Location {
	var found []Location
	for _, arg := range list.Args().All() {
		if arg.Unpack() && arg.Name().IsNil() {
			found = append(found, unknown{})
			continue
		}
		found = append(found, r.location(arg.Value()))
	}
	return found
}

func (r reader) argumentLocation(list ast.ArgList, name string) Location {
	if value, ok := r.argument(list, 0, name); ok {
		return r.location(value)
	}
	return unknown{}
}

func (r reader) under(root Root, list ast.ArgList) Location {
	located := paths{under(root)}
	if relative, ok := r.argument(list, 0, "path"); ok {
		located = append(located, r.location(relative))
	}
	return located
}

func (r reader) listing(list ast.ArgList, d depth, e entries) Location {
	return listing{directory: r.argumentLocation(list, "directory"), depth: d, entries: e}
}

func (r reader) function(call ast.Call) Location {
	name, ok := r.functionName(call.Callee())
	if !ok {
		return unknown{}
	}
	list := call.Args()
	if root, ok := helperRoots[name]; ok {
		return r.under(root, list)
	}
	if passThrough[name] {
		return r.argumentLocation(list, "path")
	}
	switch name {
	case token.TextDirname:
		return r.dirname(list)
	case "array_merge":
		return each(r.arguments(list))
	case "join_paths":
		return paths(r.arguments(list))
	case "sprintf":
		return formatted(r.arguments(list))
	case "glob":
		if list.Args().Len() == 1 {
			return glob{r.argumentLocation(list, "pattern")}
		}
	case "scandir":
		if list.Args().Len() == 1 {
			return r.listing(list, shallow, entryNames)
		}
	case "getenv", "env":
		return r.env(list)
	}
	return unknown{}
}

func (r reader) dirname(list ast.ArgList) Location {
	path, ok := r.argument(list, 0, "path")
	if !ok {
		return unknown{}
	}
	levels := 1
	if given, ok := r.argument(list, 1, "levels"); ok {
		lit, isLiteral := ast.As[ast.Literal](given)
		if !isLiteral || lit.Token() != token.IntegerLiteral {
			return unknown{}
		}
		n, err := strconv.ParseUint(r.text(lit.Node()), 10, 31)
		if err != nil {
			return unknown{}
		}
		levels = int(n)
	}
	return parentOf{of: r.location(path), levels: levels}
}

func (r reader) env(list ast.ArgList) Location {
	key, ok := r.argument(list, 0, "key")
	if !ok {
		return unknown{}
	}
	variable, ok := r.stringLiteral(key)
	if !ok {
		return unknown{}
	}
	if fallback, ok := r.argument(list, 1, "default"); ok {
		return coalesce{environment(variable), r.location(fallback)}
	}
	return environment(variable)
}

func (r reader) method(call ast.MethodCall) Location {
	name, ok := r.identifier(call.Name())
	if !ok {
		return unknown{}
	}
	if found, located, ok := r.finderStep(call); ok && located {
		return found
	}
	list := call.Args()
	switch name = lower(name); {
	case pathGetters[name]:
		return r.location(call.Object())
	case name == "files" && r.isFilesystem(call.Object()):
		return r.listing(list, shallow, entryPaths)
	case name == "allfiles" && r.isFilesystem(call.Object()):
		return r.listing(list, recursive, entryPaths)
	case name == "glob" && r.isFilesystem(call.Object()):
		return glob{r.argumentLocation(list, "pattern")}
	}
	return r.rooted(name, list)
}

func (r reader) finderRoot(class ast.Expr) (listing, bool, bool) {
	if !r.isClass(class, finderClass) {
		return listing{}, false, false
	}
	return listing{directory: unknown{}, depth: recursive, entries: entryPaths}, false, true
}

func (r reader) finderChain(e ast.Expr) (listing, bool, bool) {
	switch e.Kind() {
	case ast.KindMethodCall:
		return r.finderStep(ast.Narrow[ast.MethodCall](e))
	case ast.KindStaticCall:
		return r.finderRoot(ast.Narrow[ast.StaticCall](e).Class())
	case ast.KindNew:
		return r.finderRoot(ast.Narrow[ast.New](e).Class())
	}
	return listing{}, false, false
}

func (r reader) finderStep(call ast.MethodCall) (listing, bool, bool) {
	name, ok := r.identifier(call.Name())
	if !ok {
		return listing{}, false, false
	}
	found, located, ok := r.finderChain(call.Object())
	if !ok {
		return listing{}, false, false
	}
	list := call.Args()
	switch lower(name) {
	case "in":
		found.directory = r.argumentLocation(list, "dirs")
		located = true
	case "name":
		found.patterns = nil
		if pattern, ok := r.argument(list, 0, "patterns"); ok {
			if value, ok := r.stringLiteral(pattern); ok {
				found.patterns = []string{value}
			}
		}
	case "depth":
		found.depth = recursive
		if levels, ok := r.argument(list, 0, "levels"); ok && r.shallow(levels) {
			found.depth = shallow
		}
	}
	return found, located, true
}

func (r reader) shallow(levels ast.Expr) bool {
	if lit, ok := ast.As[ast.Literal](levels); ok && lit.Token() == token.IntegerLiteral {
		n, err := strconv.ParseInt(r.text(lit.Node()), 0, 64)
		return err == nil && n == 0
	}
	value, ok := r.stringLiteral(levels)
	return ok && shallowDepth[value]
}

func (r reader) rooted(method string, list ast.ArgList) Location {
	if root, ok := fold.Lookup(methodRoots, method); ok {
		return r.under(root, list)
	}
	return unknown{}
}

func (r reader) staticCall(call ast.StaticCall) Location {
	name, ok := r.identifier(call.Name())
	if !ok {
		return unknown{}
	}
	list := call.Args()
	if r.isClass(call.Class(), appFacade) {
		return r.rooted(name, list)
	}
	if r.isClass(call.Class(), fileFacade) {
		switch lower(name) {
		case "files":
			return r.listing(list, shallow, entryPaths)
		case "allfiles":
			return r.listing(list, recursive, entryPaths)
		case "glob":
			return glob{r.argumentLocation(list, "pattern")}
		}
		return unknown{}
	}
	class, ok := r.owner(call.Class())
	if !ok || list.Args().Len() > 0 {
		return unknown{}
	}
	return called{class: class, method: name}
}

func (r reader) constant(fetch ast.ClassConstFetch) Location {
	name, ok := r.identifier(fetch.Name())
	if !ok {
		return unknown{}
	}
	class, ok := r.owner(fetch.Class())
	if !ok {
		return unknown{}
	}
	if strings.EqualFold(name, token.TextClass) {
		if class.relation == named {
			return text(class.class)
		}
		return unknown{}
	}
	return constant{class: class, name: name}
}
