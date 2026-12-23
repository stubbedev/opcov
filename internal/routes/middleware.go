package routes

import (
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	HTTPKernel = `Illuminate\Foundation\Http\Kernel`

	withMiddleware      = "withmiddleware"
	arrayMerge          = "array_merge"
	kernelGroups        = "middlewareGroups"
	middlewareWeb       = "web"
	middlewareAPI       = "api"
	throttleAlias       = "throttle"
	throttle            = `Illuminate\Routing\Middleware\ThrottleRequests`
	throttleWithRedis   = `Illuminate\Routing\Middleware\ThrottleRequestsWithRedis`
	authSession         = "auth.session"
	stateful            = `Laravel\Sanctum\Http\Middleware\EnsureFrontendRequestsAreStateful`
	substituteBindings  = `Illuminate\Routing\Middleware\SubstituteBindings`
	sparkAlias          = "subscribed"
	sparkMiddleware     = `Spark\Http\Middleware\VerifyBillableIsSubscribed`
	prependToGroup      = "prependtogroup"
	appendToGroup       = "appendtogroup"
	removeFromGroup     = "removefromgroup"
	replaceInGroup      = "replaceingroup"
	insertBeforeInGroup = "insertbeforeingroup"
	insertAfterInGroup  = "insertafteringroup"
	kernelMiddleware    = "middleware"
	trustHosts          = `Illuminate\Http\Middleware\TrustHosts`
	defaultsBeforeHosts = 2
)

var (
	kernelAliases = []string{"routeMiddleware", "middlewareAliases"}
	defaultWeb    = []string{
		`Illuminate\Cookie\Middleware\EncryptCookies`,
		`Illuminate\Cookie\Middleware\AddQueuedCookiesToResponse`,
		`Illuminate\Session\Middleware\StartSession`,
		`Illuminate\View\Middleware\ShareErrorsFromSession`,
		`Illuminate\Foundation\Http\Middleware\PreventRequestForgery`,
		substituteBindings,
	}
	defaultGlobal = []string{
		`Illuminate\Http\Middleware\ValidatePathEncoding`,
		`Illuminate\Foundation\Http\Middleware\InvokeDeferredCallbacks`,
		`Illuminate\Http\Middleware\TrustProxies`,
		`Illuminate\Http\Middleware\HandleCors`,
		`Illuminate\Foundation\Http\Middleware\PreventRequestsDuringMaintenance`,
		`Illuminate\Http\Middleware\ValidatePostSize`,
		`Illuminate\Foundation\Http\Middleware\TrimStrings`,
		`Illuminate\Foundation\Http\Middleware\ConvertEmptyStringsToNull`,
	}
	defaultAliases = map[string]string{ //nolint:gosec
		"auth":             `Illuminate\Auth\Middleware\Authenticate`,
		"auth.basic":       `Illuminate\Auth\Middleware\AuthenticateWithBasicAuth`,
		authSession:        `Illuminate\Session\Middleware\AuthenticateSession`,
		"cache.headers":    `Illuminate\Http\Middleware\SetCacheHeaders`,
		"can":              authorize,
		"guest":            `Illuminate\Auth\Middleware\RedirectIfAuthenticated`,
		"password.confirm": `Illuminate\Auth\Middleware\RequirePassword`,
		"precognitive":     `Illuminate\Foundation\Http\Middleware\HandlePrecognitiveRequests`,
		"signed":           `Illuminate\Routing\Middleware\ValidateSignature`,
		"verified":         `Illuminate\Auth\Middleware\EnsureEmailIsVerified`,
	}
)

type MiddlewareNames struct {
	aliases map[string]string
	groups  map[string][]string
}

func (n MiddlewareNames) Resolve(name string) []string { return n.resolved(name, nil) }

func (n MiddlewareNames) resolved(name string, within []string) []string {
	if members, ok := n.groups[name]; ok {
		if slices.Contains(within, name) {
			return nil
		}
		var found []string
		for _, member := range members {
			found = append(found, n.resolved(member, append(within, name))...)
		}
		return found
	}
	alias, parameters, parameterised := strings.Cut(name, parameterSeparator)
	class, ok := n.aliases[alias]
	if !ok {
		class = alias
	}
	if parameterised {
		return []string{class + parameterSeparator + parameters}
	}
	return []string{class}
}

type Item struct {
	Class      string
	Resolution target.Resolution
}

func typedItem(class string) Item { return Item{Class: class, Resolution: target.Typed} }

func (i Item) is(class string) bool {
	return strings.EqualFold(strings.TrimLeft(i.Class, classSeparator), strings.TrimLeft(class, classSeparator))
}

func classesOf(items []Item) []string {
	classes := make([]string, len(items))
	for i, item := range items {
		classes[i] = item.Class
	}
	return classes
}

func weakest(items []Item, r target.Resolution) []Item {
	weakened := make([]Item, len(items))
	for i, item := range items {
		weakened[i] = Item{Class: item.Class, Resolution: item.Resolution.Max(r)}
	}
	return weakened
}

type replacement struct {
	search string
	items  []Item
}

type stack struct {
	prepends     []Item
	used         []Item
	replaced     bool
	appends      []Item
	removals     []string
	replacements []replacement
	trustHosts   bool
}

func (s *stack) replacement(class string) ([]Item, bool) {
	for _, r := range slices.Backward(s.replacements) {
		if typedItem(r.search).is(class) {
			return r.items, true
		}
	}
	return nil, false
}

func (s *stack) base() []Item {
	if s.replaced {
		return s.used
	}
	classes := slices.Clone(defaultGlobal[:defaultsBeforeHosts])
	if s.trustHosts {
		classes = append(classes, trustHosts)
	}
	classes = append(classes, defaultGlobal[defaultsBeforeHosts:]...)
	items := make([]Item, len(classes))
	for i, class := range classes {
		items[i] = typedItem(class)
	}
	return items
}

func (s *stack) global() []Item {
	global := slices.Clone(s.prepends)
	for _, item := range s.base() {
		if replaced, ok := s.replacement(item.Class); ok {
			global = append(global, replaced...)
			continue
		}
		global = append(global, item)
	}
	global = append(global, s.appends...)
	return slices.DeleteFunc(global, func(item Item) bool { return slices.ContainsFunc(s.removals, item.is) })
}

type Configuration struct {
	Global []Item
	Names  MiddlewareNames
}

type alias struct{ name, class string }

type groupDefinition struct {
	name    string
	members []string
}

type groupChanges struct {
	aliases               []alias
	defined               []groupDefinition
	prepends              map[string][]string
	appends               map[string][]string
	removals              map[string][]string
	replacements          map[string]map[string][]string
	statefulAPI           bool
	apiLimiter            string
	limited               bool
	throttleWithRedis     bool
	authenticatedSessions bool
}

func newGroupChanges() *groupChanges {
	return &groupChanges{prepends: map[string][]string{}, appends: map[string][]string{}, removals: map[string][]string{}, replacements: map[string]map[string][]string{}}
}

func unique(names []string) []string {
	var kept []string
	for _, name := range names {
		if name != token.TextNone && !slices.Contains(kept, name) {
			kept = append(kept, name)
		}
	}
	return kept
}

func (g *groupChanges) modify(change, name string, listed []string) {
	switch change {
	case prependToGroup:
		g.prepends[name] = slices.Concat(listed, g.prepends[name])
	case appendToGroup:
		g.appends[name] = append(g.appends[name], listed...)
	default:
		g.removals[name] = slices.Concat(listed, g.removals[name])
	}
}

func (g *groupChanges) replaced(name, search string) []string {
	if replacement, ok := g.replacements[name][search]; ok {
		return replacement
	}
	return []string{search}
}

func (g *groupChanges) replace(change, name, search string, added []string) {
	existing := g.replaced(name, search)
	replacement := added
	switch change {
	case insertBeforeInGroup:
		replacement = slices.Concat(added, existing)
	case insertAfterInGroup:
		replacement = slices.Concat(existing, added)
	}
	if g.replacements[name] == nil {
		g.replacements[name] = map[string][]string{}
	}
	g.replacements[name][search] = replacement
}

func (g *groupChanges) names(spark bool) MiddlewareNames {
	limiter := throttle
	if g.throttleWithRedis {
		limiter = throttleWithRedis
	}
	aliases := maps.Clone(defaultAliases)
	aliases[throttleAlias] = limiter
	if spark {
		aliases[sparkAlias] = sparkMiddleware
	}
	for _, a := range g.aliases {
		aliases[a.name] = a.class
	}
	web := slices.Clone(defaultWeb)
	if g.authenticatedSessions {
		web = append(web, authSession)
	}
	var api []string
	if g.statefulAPI {
		api = append(api, stateful)
	}
	if g.limited {
		api = append(api, throttleAlias+parameterSeparator+g.apiLimiter)
	}
	api = append(api, substituteBindings)
	groups := map[string][]string{middlewareWeb: web, middlewareAPI: api}
	for _, d := range g.defined {
		groups[d.name] = d.members
	}
	for name, listed := range groups {
		var replaced []string
		for _, member := range listed {
			replaced = append(replaced, g.replaced(name, member)...)
		}
		groups[name] = replaced
	}
	for name, removed := range g.removals {
		groups[name] = slices.DeleteFunc(slices.Clone(groups[name]), func(member string) bool { return slices.Contains(removed, member) })
	}
	for name, prepended := range g.prepends {
		groups[name] = unique(slices.Concat(prepended, groups[name]))
	}
	for name, appended := range g.appends {
		groups[name] = unique(slices.Concat(groups[name], appended))
	}
	return MiddlewareNames{aliases: aliases, groups: groups}
}

type configurer struct {
	src       codex.Source
	parameter string
	variables map[string][]Item
	changes   *groupChanges
	stack     *stack
}

func newConfigurer(src codex.Source) *configurer {
	return &configurer{src: src, variables: map[string][]Item{}, changes: newGroupChanges(), stack: &stack{}}
}

func (c *configurer) classOrString(e ast.Expr) (string, bool) {
	if literal, ok := ast.StringValue(e, c.src.Text); ok {
		return literal, true
	}
	fetch, ok := ast.As[ast.ClassConstFetch](e)
	if !ok || fetch.Name().Kind() != ast.KindIdentifierExpr || !strings.EqualFold(fetch.Name().Span().Text(c.src.Text), token.TextClass) ||
		codex.ClassKeyword(fetch.Class(), c.src.Text) {
		return token.TextNone, false
	}
	ref, ok := codex.ClassOf(fetch.Class(), c.src)
	return ref.Name, ok && ref.Name != token.TextNone
}

func (c *configurer) variable(e ast.Expr) (string, bool) {
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return token.TextNone, false
	}
	return ast.VariableName(c.src.Text, v), true
}

func (c *configurer) classConstants(e ast.Expr) []string {
	var found []string
	ast.Walk(e.Node(), func(n ast.Node) bool {
		if n.Kind() != ast.KindClassConstFetch {
			return true
		}
		fetch := ast.Narrow[ast.ClassConstFetch](n)
		if fetch.Name().Kind() == ast.KindIdentifierExpr && strings.EqualFold(fetch.Name().Span().Text(c.src.Text), token.TextClass) {
			if ref, ok := codex.ClassOf(fetch.Class(), c.src); ok && ref.Name != token.TextNone {
				found = append(found, ref.Name)
			}
		}
		return true
	})
	return found
}

func (c *configurer) items(e ast.Expr, r target.Resolution) []Item {
	if class, ok := c.classOrString(e); ok {
		class, _, _ = strings.Cut(class, parameterSeparator)
		return []Item{{Class: class, Resolution: r}}
	}
	if list, ok := ast.As[ast.Array](e); ok {
		var found []Item
		for _, item := range list.Items().All() {
			if !item.IsNil() {
				found = append(found, c.items(item.Value(), r)...)
			}
		}
		return found
	}
	if name, ok := c.variable(e); ok {
		if held, ok := c.variables[name]; ok {
			return weakest(held, r)
		}
	}
	if call, ok := ast.As[ast.Call](e); ok {
		if callee, named := ast.As[ast.ConstFetch](call.Callee()); named && strings.EqualFold(callee.Name().Span().Text(c.src.Text), arrayMerge) {
			var found []Item
			for _, arg := range call.Args().Args().All() {
				found = append(found, c.items(arg.Value(), r)...)
			}
			return found
		}
	}
	return c.namedItems(e)
}

func (c *configurer) namedItems(e ast.Expr) []Item {
	classes := c.classConstants(e)
	items := make([]Item, len(classes))
	for i, class := range classes {
		items[i] = Item{Class: class, Resolution: target.ByName}
	}
	return items
}

func (c *configurer) names(e ast.Expr) []string {
	if name, ok := c.classOrString(e); ok {
		return []string{name}
	}
	if name, ok := c.variable(e); ok {
		return classesOf(c.variables[name])
	}
	list, ok := ast.As[ast.Array](e)
	if !ok {
		return nil
	}
	var found []string
	for _, item := range list.Items().All() {
		if !item.IsNil() {
			found = append(found, c.names(item.Value())...)
		}
	}
	return found
}

type keyedNames struct {
	key   string
	names []string
}

func (c *configurer) keyed(e ast.Expr) []keyedNames {
	list, ok := ast.As[ast.Array](e)
	if !ok {
		return nil
	}
	var found []keyedNames
	for _, item := range list.Items().All() {
		if item.IsNil() || item.Key().IsNil() {
			continue
		}
		if key, ok := c.classOrString(item.Key()); ok {
			found = append(found, keyedNames{key: key, names: c.names(item.Value())})
		}
	}
	return found
}

func firstClasses(pairs []keyedNames) []alias {
	var found []alias
	for _, pair := range pairs {
		if len(pair.names) > 0 {
			found = append(found, alias{name: pair.key, class: pair.names[0]})
		}
	}
	return found
}

func (c *configurer) argument(args ast.ArgList, position int, name string) (ast.Expr, bool) {
	return scripts.Argument(args, c.src.Text, position, name)
}

func (c *configurer) text(args ast.ArgList, position int, name string) (string, bool) {
	value, ok := c.argument(args, position, name)
	if !ok {
		return token.TextNone, false
	}
	return c.classOrString(value)
}

func (c *configurer) listed(args ast.ArgList, position int, name string) []string {
	value, ok := c.argument(args, position, name)
	if !ok {
		return nil
	}
	return c.names(value)
}

func (c *configurer) stackCall(method string, args ast.ArgList, r target.Resolution) bool {
	items := func(position int, name string) []Item {
		value, ok := c.argument(args, position, name)
		if !ok {
			return nil
		}
		return c.items(value, r)
	}
	s := c.stack
	switch method {
	case "use":
		s.used, s.replaced = items(0, kernelMiddleware), true
	case "append":
		s.appends = append(s.appends, items(0, kernelMiddleware)...)
	case "prepend":
		s.prepends = slices.Concat(items(0, kernelMiddleware), s.prepends)
	case "remove":
		if r != target.Typed {
			return false
		}
		for _, item := range items(0, kernelMiddleware) {
			if item.Resolution == target.Typed {
				s.removals = append(s.removals, item.Class)
			}
		}
	case "replace":
		if search, ok := c.text(args, 0, "search"); ok {
			s.replacements = append(s.replacements, replacement{search: search, items: items(1, "replace")})
		}
	case "insertbefore", "insertafter":
		search, ok := c.text(args, 0, "search")
		if !ok {
			return true
		}
		existing, replaced := s.replacement(search)
		if !replaced {
			existing = []Item{typedItem(search)}
		}
		added := items(1, kernelMiddleware)
		if method == "insertbefore" {
			s.replacements = append(s.replacements, replacement{search: search, items: slices.Concat(added, existing)})
		} else {
			s.replacements = append(s.replacements, replacement{search: search, items: slices.Concat(existing, added)})
		}
	case "trusthosts":
		s.trustHosts = true
	default:
		return false
	}
	return true
}

func (c *configurer) call(method string, args ast.ArgList, r target.Resolution) {
	if c.stackCall(method, args, r) {
		return
	}
	g := c.changes
	switch method {
	case "alias":
		if value, ok := c.argument(args, 0, "aliases"); ok {
			g.aliases = firstClasses(c.keyed(value))
		} else {
			g.aliases = nil
		}
	case groupMethod:
		if name, ok := c.text(args, 0, "group"); ok {
			g.defined = append(g.defined, groupDefinition{name: name, members: c.listed(args, 1, "middleware")})
		}
	case prependToGroup, appendToGroup, removeFromGroup:
		if name, ok := c.text(args, 0, "group"); ok {
			g.modify(method, name, c.listed(args, 1, "middleware"))
		}
	case replaceInGroup, insertBeforeInGroup, insertAfterInGroup:
		name, named := c.text(args, 0, "group")
		search, searched := c.text(args, 1, "search")
		if !named || !searched {
			return
		}
		parameter := "middleware"
		if method == replaceInGroup {
			parameter = "replace"
		}
		g.replace(method, name, search, c.listed(args, 2, parameter))
	case middlewareWeb, middlewareAPI:
		for _, change := range []struct {
			change, name string
			position     int
		}{{appendToGroup, "append", 0}, {prependToGroup, "prepend", 1}, {removeFromGroup, "remove", 2}} {
			if listed := c.listed(args, change.position, change.name); len(listed) > 0 {
				g.modify(change.change, method, listed)
			}
		}
		if value, ok := c.argument(args, 3, "replace"); ok {
			for _, pair := range c.keyed(value) {
				g.replace(replaceInGroup, method, pair.key, pair.names)
			}
		}
	case "throttleapi":
		g.limited, g.apiLimiter = true, middlewareAPI
		if value, ok := c.argument(args, 0, "limiter"); ok {
			g.apiLimiter, g.limited = c.classOrString(value)
		}
		if value, ok := c.argument(args, 1, "redis"); ok {
			fetch, isConstant := ast.As[ast.ConstFetch](value)
			g.throttleWithRedis = g.throttleWithRedis || isConstant && strings.EqualFold(fetch.Name().Span().Text(c.src.Text), token.TextTrue)
		}
	case "statefulapi":
		g.statefulAPI = true
	case "throttlewithredis":
		g.throttleWithRedis = true
	case "authenticatesessions":
		g.authenticatedSessions = true
	}
}

func (c *configurer) chain(e ast.Expr) ([]ast.MethodCall, bool) {
	var calls []ast.MethodCall
	for {
		call, ok := ast.As[ast.MethodCall](e)
		if !ok {
			name, isVariable := c.variable(e)
			slices.Reverse(calls)
			return calls, isVariable && name == c.parameter
		}
		calls = append(calls, call)
		e = call.Object()
	}
}

func (c *configurer) expression(e ast.Expr, r target.Resolution) {
	if assign, ok := ast.As[ast.Assign](e); ok && assign.Op() == token.Equals {
		if name, ok := c.variable(assign.Target()); ok {
			c.variables[name] = c.items(assign.Value(), r)
			return
		}
	}
	calls, ok := c.chain(e)
	if !ok {
		return
	}
	for _, call := range calls {
		if method, ok := ast.As[ast.IdentifierExpr](call.Name()); ok {
			c.call(strings.ToLower(method.Span().Text(c.src.Text)), call.Args(), r)
		}
	}
}

func (c *configurer) statements(body ast.Block) {
	for _, statement := range body.Stmts().All() {
		switch statement.Kind() {
		case ast.KindExprStmt:
			c.expression(ast.Narrow[ast.ExprStmt](statement).Expr(), target.Typed)
		case ast.KindReturn:
			if value := ast.Narrow[ast.Return](statement).Value(); !value.IsNil() {
				c.expression(value, target.Typed)
			}
		default:
			ast.Walk(statement.Node(), func(n ast.Node) bool {
				if n.Kind() == ast.KindExprStmt {
					c.expression(ast.Narrow[ast.ExprStmt](n).Expr(), target.ByName)
				}
				return true
			})
		}
	}
}

func firstParameter(params ast.Nodes[ast.Param], src string) (string, bool) {
	if params.Len() == 0 {
		return token.TextNone, false
	}
	return ast.VariableName(src, params.At(0).Var()), true
}

func (c *configurer) configure(call ast.MethodCall) {
	callback, ok := c.argument(call.Args(), 0, "callback")
	if !ok {
		return
	}
	switch callback.Kind() {
	case ast.KindClosure:
		closure := ast.Narrow[ast.Closure](callback)
		if parameter, ok := firstParameter(closure.Params(), c.src.Text); ok {
			c.parameter = parameter
			c.statements(closure.Body())
		}
	case ast.KindArrowFunction:
		arrow := ast.Narrow[ast.ArrowFunction](callback)
		if parameter, ok := firstParameter(arrow.Params(), c.src.Text); ok {
			c.parameter = parameter
			c.expression(arrow.Body(), target.Typed)
		}
	default:
		c.stack.appends = append(c.stack.appends, c.namedItems(callback)...)
	}
}

func Configured(bootstrap scripts.Parsed, classes interface{ Exists(class string) bool }) (Configuration, bool) {
	var found *configurer
	src := codex.Source{Text: bootstrap.Src, Names: bootstrap.Names()}
	ast.Walk(bootstrap.Tree().Program().Node(), func(n ast.Node) bool {
		if n.Kind() != ast.KindMethodCall {
			return true
		}
		call := ast.Narrow[ast.MethodCall](n)
		if method, ok := ast.As[ast.IdentifierExpr](call.Name()); !ok || !strings.EqualFold(method.Span().Text(src.Text), withMiddleware) {
			return true
		}
		found = newConfigurer(src)
		found.configure(call)
		return true
	})
	if found == nil {
		return Configuration{}, false
	}
	return Configuration{Global: found.stack.global(), Names: found.changes.names(classes.Exists(sparkMiddleware))}, true
}

func Kernel(kernels []string, files []scripts.Parsed) Configuration {
	found := Configuration{Names: MiddlewareNames{aliases: map[string]string{}, groups: map[string][]string{}}}
	for _, file := range files {
		c := newConfigurer(codex.Source{Text: file.Src, Names: file.Names()})
		ast.Walk(file.Tree().Program().Node(), func(n ast.Node) bool {
			if n.Kind() != ast.KindClassDecl {
				return true
			}
			decl := ast.Narrow[ast.ClassDecl](n)
			if decl.Name().IsNil() || !slices.ContainsFunc(kernels, func(k string) bool { return strings.EqualFold(k, names.NameOf(c.src.Names, decl.Name(), c.src.Text)) }) {
				return true
			}
			for _, member := range decl.Members().All() {
				property, ok := ast.As[ast.Property](member)
				if !ok {
					continue
				}
				for _, item := range property.Items().All() {
					c.kernelProperty(&found, ast.VariableName(c.src.Text, item.Var()), item.Default())
				}
			}
			return false
		})
	}
	return found
}

func (c *configurer) kernelProperty(found *Configuration, property string, value ast.Expr) {
	if value.IsNil() {
		return
	}
	switch {
	case property == kernelMiddleware:
		found.Global = append(found.Global, c.items(value, target.Typed)...)
	case slices.Contains(kernelAliases, property):
		for _, a := range firstClasses(c.keyed(value)) {
			found.Names.aliases[a.name] = a.class
		}
	case property == kernelGroups:
		for _, pair := range c.keyed(value) {
			found.Names.groups[pair.key] = pair.names
		}
	}
}
