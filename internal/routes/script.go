package routes

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	routeAlias    = "Route"
	fallbackURI   = "{fallbackPlaceholder}"
	apiPrefix     = "api"
	groupMethod   = "group"
	fallback      = "fallback"
	pathSeparator = "/"
)

var (
	allVerbs            = []string{verbGet, verbHead, verbPost, verbPut, verbPatch, verbDelete, verbOptions}
	apiResourceActions  = []string{actionIndex, actionShow, actionStore, actionUpdate, actionDestroy}
	apiSingletonActions = []string{actionStore, actionShow, actionUpdate, actionDestroy}
	groupAttributes     = []string{"where", "can", "scopebindings", "withoutscopedbindings", "missing", "metadata", "wherenumber", "wherealpha", "wherealphanumeric", "whereuuid", "whereulid", "wherein"}
	resourceModifiers   = []string{"parameters", "parameter", "scoped", "withtrashed", "missing", "where", "metadata", "middlewarefor", "withoutmiddlewarefor", "register"}
	routeModifiers      = []string{"where", "wherenumber", "wherealpha", "wherealphanumeric", "whereuuid", "whereulid", "wherein", "can", "withtrashed", "scopebindings", "withoutscopedbindings", "missing", "defaults", "block", "withoutblocking", "lazy", "setaction", "fallback", "metadata", "middlewarefor"}
)

type text struct {
	value   string
	unknown bool
}

func known(value string) text { return text{value: value} }

var unknownText = text{unknown: true}

type setting struct {
	text
	set bool
}

func setTo(t text) setting { return setting{text: t, set: true} }

type group struct {
	prefix     setting
	name       setting
	namespace  setting
	controller setting
	domain     setting
	middleware []text
	excluded   []text
}

func unknownGroup() group {
	u := setTo(unknownText)
	return group{prefix: u, name: u, namespace: u, controller: u, domain: u}
}

func (g group) equal(other group) bool {
	return g.prefix == other.prefix && g.name == other.name && g.namespace == other.namespace && g.controller == other.controller &&
		g.domain == other.domain && slices.Equal(g.middleware, other.middleware) && slices.Equal(g.excluded, other.excluded)
}

func sameGroups(a, b []group) bool { return slices.EqualFunc(a, b, group.equal) }

type handlerKind uint8

const (
	handlerPair handlerKind = iota
	handlerText
	handlerClosure
	handlerUnknown
)

type handler struct {
	kind  handlerKind
	class string
	named text
}

type defined struct {
	methods    []string
	uri        text
	handler    handler
	attributes group
	names      []text
	prefixes   []text
}

type registration interface {
	expanded() ([]group, []defined, bool)
}

func (d defined) expanded() ([]group, []defined, bool) { return nil, []defined{d}, true }

type registered struct {
	class        string
	groups       []group
	registration registration
}

type context struct {
	line   int
	groups []group
	file   string
}

type Script struct {
	registered []registered
	contexts   []context
}

func (s Script) Empty() bool { return len(s.registered) == 0 && len(s.contexts) == 0 }

type pendingGroup struct {
	offset uint32
	group  group
}

type link struct {
	method string
	args   ast.ArgList
}

type collector struct {
	src     codex.Source
	lines   ast.Lines
	classes []string
	groups  []group
	pending []pendingGroup
	entered []bool
	script  Script
}

func Collect(p scripts.Parsed) Script {
	c := &collector{src: codex.Source{Text: p.Src, Names: p.Names}, lines: ast.NewLines(p.Src), classes: []string{token.TextNone}}
	ast.Children(p.Tree.Program().Node(), c.walk)
	return c.script
}

func (c *collector) class() string { return c.classes[len(c.classes)-1] }

func (c *collector) line(offset uint32) int {
	line, _ := c.lines.Position(offset)
	return line + 1
}

func (c *collector) hinted(offset uint32, extra *group, file string) {
	groups := slices.Clone(c.groups)
	if extra != nil {
		groups = append(groups, *extra)
	}
	c.script.contexts = append(c.script.contexts, context{line: c.line(offset), groups: groups, file: file})
}

func (c *collector) enterCallback(offset uint32) {
	at := slices.IndexFunc(c.pending, func(p pendingGroup) bool { return p.offset == offset })
	if at < 0 {
		c.entered = append(c.entered, false)
		return
	}
	c.groups = append(c.groups, c.pending[at].group)
	c.pending = slices.Delete(c.pending, at, at+1)
	c.entered = append(c.entered, true)
}

func (c *collector) leaveCallback() {
	last := c.entered[len(c.entered)-1]
	c.entered = c.entered[:len(c.entered)-1]
	if last {
		c.groups = c.groups[:len(c.groups)-1]
	}
}

func (c *collector) nested(n ast.Node, class string) {
	c.classes = append(c.classes, class)
	ast.Children(n, c.walk)
	c.classes = c.classes[:len(c.classes)-1]
}

func (c *collector) walk(n ast.Node) {
	switch n.Kind() {
	case ast.KindClassDecl:
		if name := ast.Narrow[ast.ClassDecl](n).Name(); !name.IsNil() {
			c.nested(n, names.NameOf(c.src.Names, name, c.src.Text))
			return
		}
	case ast.KindTraitDecl, ast.KindEnumDecl:
		c.nested(n, token.TextNone)
		return
	case ast.KindExprStmt:
		c.statement(ast.Narrow[ast.ExprStmt](n).Expr())
	case ast.KindClosure:
		c.enterCallback(n.Span().Start)
		ast.Children(n, c.walk)
		c.leaveCallback()
		return
	case ast.KindArrowFunction:
		c.enterCallback(n.Span().Start)
		c.statement(ast.Narrow[ast.ArrowFunction](n).Body())
		ast.Children(n, c.walk)
		c.leaveCallback()
		return
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		switch method, _ := c.identifier(call.Name()); method {
		case scripts.WithRouting:
			c.withRouting(call)
		case scripts.LoadRoutesFrom:
			c.hinted(n.Span().Start, nil, token.TextNone)
		}
	case ast.KindInclude:
		c.hinted(n.Span().Start, nil, token.TextNone)
	}
	ast.Children(n, c.walk)
}

func (c *collector) identifier(e ast.Expr) (string, bool) {
	if e.Kind() != ast.KindIdentifierExpr {
		return token.TextNone, false
	}
	return strings.ToLower(e.Span().Text(c.src.Text)), true
}

func argumentValues(args ast.ArgList) []ast.Expr {
	values := make([]ast.Expr, 0, args.Args().Len())
	for _, arg := range args.Args().All() {
		values = append(values, arg.Value())
	}
	return values
}

func (c *collector) argument(args ast.ArgList, position int, name string) (ast.Expr, bool) {
	for _, arg := range args.Args().All() {
		if !arg.Name().IsNil() && strings.EqualFold(arg.Name().Span().Text(c.src.Text), name) {
			return arg.Value(), true
		}
	}
	if position >= args.Args().Len() {
		return ast.Expr{}, false
	}
	if arg := args.Args().At(position); arg.Name().IsNil() {
		return arg.Value(), true
	}
	return ast.Expr{}, false
}

func isCallback(e ast.Expr) bool {
	return e.Kind() == ast.KindClosure || e.Kind() == ast.KindArrowFunction
}

func (c *collector) classConstant(e ast.Expr) (string, bool) {
	fetch, ok := ast.As[ast.ClassConstFetch](e)
	if !ok || fetch.Name().Kind() != ast.KindIdentifierExpr || !strings.EqualFold(fetch.Name().Span().Text(c.src.Text), token.TextClass) {
		return token.TextNone, false
	}
	if codex.ClassKeyword(fetch.Class(), c.src.Text) {
		return token.TextNone, false
	}
	ref, ok := codex.ClassOf(fetch.Class(), c.src)
	return ref.Name, ok && ref.Name != token.TextNone
}

func (c *collector) text(e ast.Expr) text {
	if literal, ok := ast.StringValue(e, c.src.Text); ok {
		return known(literal)
	}
	if class, ok := c.classConstant(e); ok {
		return known(class)
	}
	switch e.Kind() {
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		if b.Op() != token.Dot {
			return unknownText
		}
		left, right := c.text(b.Left()), c.text(b.Right())
		if left.unknown || right.unknown {
			return unknownText
		}
		return known(left.value + right.value)
	case ast.KindInterpolatedString:
		return c.interpolated(ast.Narrow[ast.InterpolatedString](e))
	}
	return unknownText
}

func (c *collector) interpolated(s ast.InterpolatedString) text {
	if s.Token() != token.DoubleQuote {
		return unknownText
	}
	var joined strings.Builder
	for _, part := range s.Parts().All() {
		if part.Kind() != ast.KindStringPart {
			return unknownText
		}
		value, ok := lexer.Unquote(string(token.CharDoubleQuote) + part.Span().Text(c.src.Text) + string(token.CharDoubleQuote))
		if !ok {
			return unknownText
		}
		joined.WriteString(value)
	}
	return known(joined.String())
}

func (c *collector) texts(e ast.Expr) []text {
	list, ok := ast.As[ast.Array](e)
	if !ok {
		return []text{c.text(e)}
	}
	found := make([]text, 0, list.Items().Len())
	for _, item := range list.Items().All() {
		if item.IsNil() || item.Unpack() {
			found = append(found, unknownText)
			continue
		}
		found = append(found, c.text(item.Value()))
	}
	return found
}

func (c *collector) spreadTexts(args ast.ArgList) []text {
	values := argumentValues(args)
	if len(values) == 1 {
		return c.texts(values[0])
	}
	found := make([]text, len(values))
	for i, value := range values {
		found[i] = c.text(value)
	}
	return found
}

type keyedValue struct {
	key   text
	value ast.Expr
}

func (c *collector) keyed(e ast.Expr) ([]keyedValue, bool) {
	list, ok := ast.As[ast.Array](e)
	if !ok {
		return nil, false
	}
	var found []keyedValue
	for _, item := range list.Items().All() {
		if item.IsNil() || item.Unpack() || item.Key().IsNil() {
			continue
		}
		found = append(found, keyedValue{key: c.text(item.Key()), value: item.Value()})
	}
	return found, true
}

func (c *collector) isRouter(class ast.Expr) bool {
	if codex.ClassKeyword(class, c.src.Text) {
		return false
	}
	ref, ok := codex.ClassOf(class, c.src)
	return ok && (strings.EqualFold(ref.Name, scripts.RouteFacade) || strings.EqualFold(ref.Name, routeAlias))
}

func (c *collector) chain(e ast.Expr, links *[]link) bool {
	switch e.Kind() {
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		method, ok := c.identifier(call.Name())
		if !ok {
			return false
		}
		if v, isVariable := ast.As[ast.Variable](call.Object()); isVariable && ast.VariableName(c.src.Text, v) == scripts.RouterVariable {
			*links = append(*links, link{method: method, args: call.Args()})
			return true
		}
		if !c.chain(call.Object(), links) {
			return false
		}
		*links = append(*links, link{method: method, args: call.Args()})
		return true
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		method, ok := c.identifier(call.Name())
		if !ok || !c.isRouter(call.Class()) {
			return false
		}
		*links = append(*links, link{method: method, args: call.Args()})
		return true
	}
	return false
}

func (c *collector) first(args ast.ArgList) text {
	if args.Args().Len() == 0 {
		return unknownText
	}
	return c.text(args.Args().At(0).Value())
}

func (c *collector) attribute(g *group, method string, args ast.ArgList) bool {
	switch method {
	case "prefix":
		g.prefix = setTo(c.first(args))
	case "name", "as":
		g.name = setTo(c.first(args))
	case "namespace":
		g.namespace = setTo(c.first(args))
	case "controller":
		g.controller = setTo(c.first(args))
	case "domain":
		g.domain = setTo(c.first(args))
	case "middleware":
		g.middleware = append(g.middleware, c.spreadTexts(args)...)
	case "withoutmiddleware":
		g.excluded = append(g.excluded, c.spreadTexts(args)...)
	default:
		return slices.Contains(groupAttributes, method)
	}
	return true
}

func (c *collector) groupArray(e ast.Expr) group {
	pairs, ok := c.keyed(e)
	if !ok {
		return unknownGroup()
	}
	var g group
	for _, pair := range pairs {
		if pair.key.unknown {
			return unknownGroup()
		}
		switch pair.key.value {
		case "prefix":
			g.prefix = setTo(c.text(pair.value))
		case "as":
			g.name = setTo(c.text(pair.value))
		case "namespace":
			g.namespace = setTo(c.text(pair.value))
		case "controller":
			g.controller = setTo(c.text(pair.value))
		case "domain":
			g.domain = setTo(c.text(pair.value))
		case "middleware":
			g.middleware = append(g.middleware, c.texts(pair.value)...)
		case "excluded_middleware":
			g.excluded = append(g.excluded, c.texts(pair.value)...)
		}
	}
	return g
}

func (c *collector) handler(e ast.Expr, ok bool, attributes *group) handler {
	if !ok || isCallback(e) {
		return handler{kind: handlerClosure}
	}
	list, isArray := ast.As[ast.Array](e)
	if !isArray {
		return handler{kind: handlerText, named: c.text(e)}
	}
	items := list.Items()
	if items.Len() == 2 && !items.At(0).IsNil() && !items.At(1).IsNil() && items.At(0).Key().IsNil() && items.At(1).Key().IsNil() &&
		!items.At(0).Unpack() && !items.At(1).Unpack() {
		if class := c.text(items.At(0).Value()); !class.unknown {
			return handler{kind: handlerPair, class: class.value, named: c.text(items.At(1).Value())}
		}
	}
	found := handler{kind: handlerUnknown}
	for _, item := range items.All() {
		if item.IsNil() || item.Unpack() {
			continue
		}
		if item.Key().IsNil() {
			if isCallback(item.Value()) {
				found = handler{kind: handlerClosure}
			}
			continue
		}
		key := c.text(item.Key())
		if key.unknown {
			return handler{kind: handlerUnknown}
		}
		value := item.Value()
		switch key.value {
		case "uses":
			if isCallback(value) {
				found = handler{kind: handlerClosure}
			} else {
				found = handler{kind: handlerText, named: c.text(value)}
			}
		case "as":
			attributes.name = setTo(c.text(value))
		case "prefix":
			attributes.prefix = setTo(c.text(value))
		case "domain":
			attributes.domain = setTo(c.text(value))
		case "middleware":
			attributes.middleware = c.texts(value)
		case "excluded_middleware":
			attributes.excluded = c.texts(value)
		}
	}
	return found
}

func (c *collector) verbs(method string, args ast.ArgList) ([]string, int, bool) {
	switch method {
	case "get", "view":
		return []string{verbGet}, 0, true
	case "post":
		return []string{verbPost}, 0, true
	case "put":
		return []string{verbPut}, 0, true
	case "patch":
		return []string{verbPatch}, 0, true
	case "delete":
		return []string{verbDelete}, 0, true
	case "options":
		return []string{verbOptions}, 0, true
	case "query":
		return []string{verbQuery}, 0, true
	case "any", "redirect", "permanentredirect":
		return slices.Clone(allVerbs), 0, true
	case "match":
		methods, ok := c.argument(args, 0, "methods")
		if !ok {
			return nil, 0, false
		}
		listed := c.texts(methods)
		verbs := make([]string, len(listed))
		for i, verb := range listed {
			if verb.unknown {
				return nil, 0, false
			}
			verbs[i] = strings.ToUpper(verb.value)
		}
		return verbs, 1, true
	}
	return nil, 0, false
}

func (c *collector) defined(method string, args ast.ArgList, registrar group) (defined, bool) {
	attributes := registrar
	attributes.middleware = slices.Clone(registrar.middleware)
	attributes.excluded = slices.Clone(registrar.excluded)
	if method == fallback {
		action, ok := c.argument(args, 0, "action")
		h := c.handler(action, ok, &attributes)
		return defined{methods: []string{verbGet}, uri: known(fallbackURI), handler: h, attributes: attributes}, true
	}
	methods, shift, ok := c.verbs(method, args)
	if !ok {
		return defined{}, false
	}
	uri := unknownText
	if written, ok := c.argument(args, shift, "uri"); ok {
		uri = c.text(written)
	}
	var h handler
	switch method {
	case "view", "redirect", "permanentredirect":
		h = handler{kind: handlerClosure}
	default:
		action, ok := c.argument(args, shift+1, "action")
		h = c.handler(action, ok, &attributes)
	}
	return defined{methods: methods, uri: uri, handler: h, attributes: attributes}, true
}

func (c *collector) optionalText(args ast.ArgList, position int, name string) text {
	if value, ok := c.argument(args, position, name); ok {
		return c.text(value)
	}
	return unknownText
}

func (c *collector) resources(method string, args ast.ArgList, registrar group) ([]*resource, bool) {
	form, ok := resourceForms[method]
	if !ok {
		return nil, false
	}
	type declaredResource struct{ name, controller text }
	var declared []declaredResource
	optionsAt := 2
	if form.many {
		optionsAt = 1
		listed, ok := c.argument(args, 0, "resources")
		if !ok {
			return nil, false
		}
		pairs, ok := c.keyed(listed)
		if !ok {
			return nil, false
		}
		for _, pair := range pairs {
			declared = append(declared, declaredResource{name: pair.key, controller: c.text(pair.value)})
		}
	} else {
		declared = []declaredResource{{name: c.optionalText(args, 0, "name"), controller: c.optionalText(args, 1, "controller")}}
	}
	options, hasOptions := c.argument(args, optionsAt, "options")
	found := make([]*resource, 0, len(declared))
	for _, d := range declared {
		r := &resource{
			kind: form.kind, name: d.name, controller: d.controller, prefix: registrar.name,
			middleware: slices.Clone(registrar.middleware), excluded: slices.Clone(registrar.excluded),
		}
		if form.api {
			r.only = listing{texts: knownTexts(form.kind.apiActions()), set: true}
		}
		if hasOptions {
			c.resourceOptions(r, options)
		}
		found = append(found, r)
	}
	return found, true
}

func knownTexts(values []string) []text {
	found := make([]text, len(values))
	for i, value := range values {
		found[i] = known(value)
	}
	return found
}

func (c *collector) resourceOptions(r *resource, options ast.Expr) {
	pairs, ok := c.keyed(options)
	if !ok {
		r.names = resourceNames{kind: namesUnknown}
		return
	}
	for _, pair := range pairs {
		if pair.key.unknown {
			r.names = resourceNames{kind: namesUnknown}
			continue
		}
		switch pair.key.value {
		case "only":
			r.only = listing{texts: c.texts(pair.value), set: true}
		case "except":
			r.except = listing{texts: c.texts(pair.value), set: true}
		case "names":
			r.names = c.namesOption(pair.value)
		case "as":
			r.prefix = setTo(c.text(pair.value))
		case "middleware":
			r.middleware = c.texts(pair.value)
		case "excluded_middleware":
			r.excluded = c.texts(pair.value)
		case "shallow":
			r.shallow = true
		case "creatable":
			r.creatable = true
		case "destroyable":
			r.destroyable = true
		}
	}
}

func (c *collector) namesOption(value ast.Expr) resourceNames {
	pairs, ok := c.keyed(value)
	if !ok || len(pairs) == 0 {
		return resourceNames{kind: namesAll, all: c.text(value)}
	}
	each := make([]namedAction, len(pairs))
	for i, pair := range pairs {
		each[i] = namedAction{action: pair.key, name: c.text(pair.value)}
	}
	return resourceNames{kind: namesEach, each: each}
}

func (c *collector) modifyResource(r *resource, l link) bool {
	switch l.method {
	case "only":
		r.only = listing{texts: c.spreadTexts(l.args), set: true}
	case "except":
		r.except = listing{texts: c.spreadTexts(l.args), set: true}
	case "names":
		if l.args.Args().Len() == 0 {
			r.names = resourceNames{kind: namesUnknown}
		} else {
			r.names = c.namesOption(l.args.Args().At(0).Value())
		}
	case "name":
		named := namedAction{action: c.first(l.args), name: unknownText}
		if l.args.Args().Len() > 1 {
			named.name = c.text(l.args.Args().At(1).Value())
		}
		switch r.names.kind {
		case namesEach:
			r.names.each = append(r.names.each, named)
		case namesDefault:
			r.names = resourceNames{kind: namesEach, each: []namedAction{named}}
		default:
			r.names = resourceNames{kind: namesUnknown}
		}
	case "middleware":
		r.middleware = c.spreadTexts(l.args)
	case "withoutmiddleware":
		r.excluded = append(r.excluded, c.spreadTexts(l.args)...)
	case "shallow":
		r.shallow = true
	case "creatable":
		r.creatable = true
	case "destroyable":
		r.destroyable = true
	default:
		return slices.Contains(resourceModifiers, l.method)
	}
	return true
}

func (c *collector) modifyRoute(d *defined, l link) bool {
	switch l.method {
	case "name":
		d.names = append(d.names, c.first(l.args))
	case "prefix":
		d.prefixes = append(d.prefixes, c.first(l.args))
	case "domain":
		d.attributes.domain = setTo(c.first(l.args))
	case "middleware":
		d.attributes.middleware = append(d.attributes.middleware, c.spreadTexts(l.args)...)
	case "withoutmiddleware":
		d.attributes.excluded = append(d.attributes.excluded, c.spreadTexts(l.args)...)
	default:
		return slices.Contains(routeModifiers, l.method)
	}
	return true
}

func (c *collector) register(r registration) {
	c.script.registered = append(c.script.registered, registered{class: c.class(), groups: slices.Clone(c.groups), registration: r})
}

func (c *collector) statement(e ast.Expr) {
	var links []link
	if !c.chain(e, &links) {
		return
	}
	offset := e.Span().Start
	var registrar group
	for i, l := range links {
		if l.method == groupMethod {
			values := argumentValues(l.args)
			switch {
			case len(values) == 1:
				c.grouped(registrar, values[0], offset)
			case len(values) > 1:
				c.grouped(c.groupArray(values[0]), values[1], offset)
			}
			return
		}
		if c.attribute(&registrar, l.method, l.args) {
			continue
		}
		if d, ok := c.defined(l.method, l.args, registrar); ok {
			for _, next := range links[i+1:] {
				if !c.modifyRoute(&d, next) {
					break
				}
			}
			c.register(d)
			return
		}
		if resources, ok := c.resources(l.method, l.args, registrar); ok {
			for _, next := range links[i+1:] {
				modified := true
				for _, r := range resources {
					modified = c.modifyResource(r, next) && modified
				}
				if !modified {
					break
				}
			}
			for _, r := range resources {
				c.register(*r)
			}
		}
		return
	}
}

func (c *collector) grouped(attributes group, routes ast.Expr, offset uint32) {
	callbacks := []ast.Expr{routes}
	if list, ok := ast.As[ast.Array](routes); ok {
		callbacks = nil
		for _, item := range list.Items().All() {
			if !item.IsNil() && item.Key().IsNil() && !item.Unpack() {
				callbacks = append(callbacks, item.Value())
			}
		}
	}
	loadsFile := false
	for _, callback := range callbacks {
		if isCallback(callback) {
			c.pending = append(c.pending, pendingGroup{offset: callback.Span().Start, group: attributes})
			continue
		}
		loadsFile = true
	}
	if loadsFile {
		c.hinted(offset, &attributes, token.TextNone)
	}
}

func (c *collector) fileName(e ast.Expr) (string, bool) {
	if literal, ok := ast.StringValue(e, c.src.Text); ok {
		name := literal[strings.LastIndex(literal, pathSeparator)+1:]
		return name, name != token.TextNone
	}
	switch e.Kind() {
	case ast.KindBinary:
		if b := ast.Narrow[ast.Binary](e); b.Op() == token.Dot {
			return c.fileName(b.Right())
		}
	case ast.KindCall:
		if args := ast.Narrow[ast.Call](e).Args().Args(); args.Len() > 0 {
			return c.fileName(args.At(0).Value())
		}
	}
	return token.TextNone, false
}

func (c *collector) fileNames(loaded ast.Expr) []string {
	list, ok := ast.As[ast.Array](loaded)
	if !ok {
		name, _ := c.fileName(loaded)
		return []string{name}
	}
	var found []string
	for _, item := range list.Items().All() {
		if item.IsNil() || item.Unpack() {
			continue
		}
		name, _ := c.fileName(item.Value())
		found = append(found, name)
	}
	return found
}

func (c *collector) withRouting(call ast.MethodCall) {
	offset := call.Span().Start
	prefix := known(apiPrefix)
	if written, ok := c.argument(call.Args(), 7, "apiPrefix"); ok {
		prefix = c.text(written)
	}
	for _, files := range scripts.RoutingFiles {
		loaded, ok := c.argument(call.Args(), files.Position, files.Name)
		if !ok {
			continue
		}
		var extra *group
		switch files.Name {
		case scripts.WebRoutes:
			extra = &group{middleware: []text{known(middlewareWeb)}}
		case scripts.APIRoutes:
			extra = &group{prefix: setTo(prefix), middleware: []text{known(middlewareAPI)}}
		}
		for _, file := range c.fileNames(loaded) {
			c.hinted(offset, extra, file)
		}
	}
}
