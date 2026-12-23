package views

import (
	"reflect"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/blade"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	viewFacade           = `Illuminate\Support\Facades\View`
	renderMethod         = "render"
	viewFunction         = "view"
	makeMethod           = "make"
	composeMethod        = "compose"
	createMethod         = "create"
	loadViewComponentsAs = "loadviewcomponentsas"
)

var layouts = []string{"layout", "extends"}

type bladeCall interface{ called() }

type componentCall struct {
	class  string
	alias  string
	prefix string
}

type componentNamespaceCall struct{ namespace, prefix string }

type anonymousNamespaceCall struct {
	directory string
	prefix    string
}

type directiveCall struct {
	name    string
	handler blade.Handler
}

type conditionCall struct{ name string }

type aliasComponentCall struct {
	path  string
	alias string
}

type aliasIncludeCall struct {
	path  string
	alias string
}

type stringableCall struct{}

type doubleEncodingCall struct{ encoded bool }

// Kinds has a value of every type a hook can hold, for what stores them.
func Kinds() []any {
	return append(blade.Kinds(),
		componentCall{}, componentNamespaceCall{}, anonymousNamespaceCall{}, directiveCall{}, conditionCall{},
		aliasComponentCall{}, aliasIncludeCall{}, stringableCall{}, doubleEncodingCall{},
		livewireComponent{}, livewireLocation{},
	)
}

func (componentCall) called()          {}
func (componentNamespaceCall) called() {}
func (anonymousNamespaceCall) called() {}
func (directiveCall) called()          {}
func (conditionCall) called()          {}
func (aliasComponentCall) called()     {}
func (aliasIncludeCall) called()       {}
func (stringableCall) called()         {}
func (doubleEncodingCall) called()     {}

type ViewEvent uint8

const (
	Composing ViewEvent = iota
	Creating
)

func (e ViewEvent) method() string {
	if e == Creating {
		return createMethod
	}
	return composeMethod
}

type CallbackKind uint8

const (
	ClassCallback CallbackKind = iota
	ClosureCallback
	UnknownCallback
)

type Callback struct {
	Kind   CallbackKind
	Class  string
	Method string
}

type Composer struct {
	Event    ViewEvent
	Views    []string
	Listed   bool
	Callback Callback
}

type livewireCall interface{ registered() }

type livewireComponent struct {
	name  string
	class string
}

type livewireLocation struct {
	namespace      string
	classNamespace string
}

func (livewireComponent) registered() {}
func (livewireLocation) registered()  {}

type Render struct {
	Class string
	Views []string
}

type Hooks struct {
	blade     []bladeCall
	composers []Composer
	livewire  []livewireCall
	renders   []Render
}

func (h *Hooks) Extend(other Hooks) {
	h.blade = append(h.blade, other.blade...)
	h.composers = append(h.composers, other.composers...)
	h.livewire = append(h.livewire, other.livewire...)
	h.renders = append(h.renders, other.renders...)
}

func (h Hooks) Same(other Hooks) bool { return reflect.DeepEqual(h, other) }

func (h Hooks) Composers() []Composer { return h.composers }

func (h Hooks) Renders() []Render { return h.renders }

func (h Hooks) directives() (blade.Directives, []error) {
	var directives blade.Directives
	var invalid []error
	for _, call := range h.blade {
		var err error
		switch c := call.(type) {
		case directiveCall:
			err = directives.Directive(c.name, c.handler)
		case conditionCall:
			err = directives.Condition(c.name)
		case aliasComponentCall:
			err = directives.AliasComponent(c.path, c.alias)
		case aliasIncludeCall:
			err = directives.AliasInclude(c.path, c.alias)
		}
		if err != nil {
			invalid = append(invalid, err)
		}
	}
	return directives, invalid
}

func (h Hooks) echo() blade.EchoFormat {
	for _, call := range slices.Backward(h.blade) {
		if c, ok := call.(doubleEncodingCall); ok {
			if c.encoded {
				return blade.EchoDoubleEncoded
			}
			return blade.EchoNotDoubleEncoded
		}
	}
	return blade.EchoEscaped
}

func (h Hooks) stringables() blade.Stringables {
	if slices.ContainsFunc(h.blade, func(call bladeCall) bool { _, ok := call.(stringableCall); return ok }) {
		return blade.StringablesRegistered
	}
	return blade.StringablesAbsent
}

type collector struct {
	scripts.Reader
	src       string
	hooks     Hooks
	classes   []string
	rendering []bool
	services  scripts.Services
}

func Collect(tree *ast.File, src string, resolved *names.Table) Hooks {
	c := &collector{Reader: scripts.NewReader(src, resolved), src: src}
	c.node(tree.Program().Node())
	return c.hooks
}

func (c *collector) node(n ast.Node) {
	switch n.Kind() {
	case ast.KindClassDecl:
		decl := ast.Narrow[ast.ClassDecl](n)
		class := token.TextNone
		if !decl.Name().IsNil() {
			class = names.NameOf(c.names(), decl.Name(), c.src)
		}
		c.nested(n, class)
		return
	case ast.KindTraitDecl, ast.KindEnumDecl:
		c.nested(n, token.TextNone)
		return
	case ast.KindMethod:
		m := ast.Narrow[ast.Method](n)
		c.function(n, strings.EqualFold(m.Name().Span().Text(c.src), renderMethod), m.Params())
		return
	case ast.KindClosure:
		c.function(n, false, ast.Narrow[ast.Closure](n).Params())
		return
	case ast.KindArrowFunction:
		c.function(n, false, ast.Narrow[ast.ArrowFunction](n).Params())
		return
	case ast.KindReturn:
		c.returned(ast.Narrow[ast.Return](n))
	case ast.KindMethodCall:
		c.methodCall(ast.Narrow[ast.MethodCall](n))
	case ast.KindStaticCall:
		c.staticCall(ast.Narrow[ast.StaticCall](n))
	}
	ast.Children(n, c.node)
}

func (c *collector) names() *names.Table { return c.Names() }

func (c *collector) nested(n ast.Node, class string) {
	c.classes = append(c.classes, class)
	ast.Children(n, c.node)
	c.classes = c.classes[:len(c.classes)-1]
}

func (c *collector) function(n ast.Node, rendering bool, params ast.Nodes[ast.Param]) {
	c.rendering = append(c.rendering, rendering)
	c.services.Enter(c.Reader, n.Span().Start, params)
	ast.Children(n, c.node)
	c.services.Leave()
	c.rendering = c.rendering[:len(c.rendering)-1]
}

func (c *collector) returned(r ast.Return) {
	if len(c.rendering) == 0 || !c.rendering[len(c.rendering)-1] || len(c.classes) == 0 || r.Value().IsNil() {
		return
	}
	class := c.classes[len(c.classes)-1]
	if class == token.TextNone {
		return
	}
	var views []string
	if c.renderedViews(r.Value(), &views) && len(views) > 0 {
		c.hooks.renders = append(c.hooks.renders, Render{Class: class, Views: views})
	}
}

func (c *collector) viewArgument(list ast.ArgList) (string, bool) {
	view, ok := c.Argument(list, 0, "view")
	if !ok {
		return token.TextNone, false
	}
	return c.StringLiteral(view)
}

func (c *collector) renderedViews(e ast.Expr, views *[]string) bool {
	switch e.Kind() {
	case ast.KindLiteral:
		view, ok := c.StringLiteral(e)
		if ok {
			*views = append(*views, view)
		}
		return ok
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		function, ok := c.FunctionName(call.Callee())
		if !ok || function != viewFunction {
			return false
		}
		view, ok := c.viewArgument(call.Args())
		if ok {
			*views = append(*views, view)
		}
		return ok
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		class, named := c.NamedClass(call.Class())
		method, ok := c.Identifier(call.Name())
		if !named || !ok || !strings.EqualFold(class, viewFacade) || !strings.EqualFold(method, makeMethod) {
			return false
		}
		view, ok := c.viewArgument(call.Args())
		if ok {
			*views = append(*views, view)
		}
		return ok
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		if !c.renderedViews(call.Object(), views) {
			return false
		}
		method, ok := c.Identifier(call.Name())
		if ok && slices.ContainsFunc(layouts, func(layout string) bool { return strings.EqualFold(layout, method) }) {
			if view, ok := c.viewArgument(call.Args()); ok {
				*views = append(*views, view)
			}
		}
		return true
	}
	return false
}

func (c *collector) methodCall(call ast.MethodCall) {
	method, ok := c.Identifier(call.Name())
	if !ok {
		return
	}
	list := call.Args()
	if service, ok := c.services.Service(c.Reader, call.Object()); ok {
		c.registered(service, strings.ToLower(method), list)
		return
	}
	c.services.Resolving(c.Reader, method, list)
	if !c.IsThis(call.Object()) || strings.ToLower(method) != loadViewComponentsAs {
		return
	}
	prefix, dynamic := c.optionalText(list, 0, "prefix")
	components, ok := c.Argument(list, 1, "components")
	if dynamic || prefix == token.TextNone || !ok {
		return
	}
	c.components(components, prefix)
}

func (c *collector) staticCall(call ast.StaticCall) {
	method, ok := c.Identifier(call.Name())
	if !ok {
		return
	}
	if service, ok := c.ViewService(call.Class()); ok {
		c.registered(service, strings.ToLower(method), call.Args())
	}
}

func (c *collector) registered(service scripts.ViewService, method string, list ast.ArgList) {
	switch service {
	case scripts.BladeCompiler:
		c.blade(method, list)
	case scripts.ViewFactory:
		switch method {
		case "composer":
			c.composer(list, Composing)
		case "creator":
			c.composer(list, Creating)
		case "composers":
			c.composersOf(list)
		}
	case scripts.LivewireManager:
		c.livewire(method, list)
	case scripts.ViewFinder:
	}
}

func isNull(e ast.Expr, src string) bool {
	fetch, ok := ast.As[ast.ConstFetch](e)
	return ok && strings.EqualFold(fetch.Name().Span().Text(src), token.TextNull)
}

func (c *collector) optionalText(list ast.ArgList, position int, name string) (string, bool) {
	return c.optional(list, position, name, c.StringLiteral)
}

func (c *collector) optionalName(list ast.ArgList, position int, name string) (string, bool) {
	return c.optional(list, position, name, c.ClassOrString)
}

func (c *collector) optional(list ast.ArgList, position int, name string, read func(ast.Expr) (string, bool)) (string, bool) {
	value, ok := c.Argument(list, position, name)
	if !ok || isNull(value, c.src) {
		return token.TextNone, false
	}
	text, ok := read(value)
	return text, !ok
}

func (c *collector) named(list ast.ArgList, position int, name string) (string, bool) {
	value, ok := c.Argument(list, position, name)
	if !ok {
		return token.TextNone, false
	}
	return c.ClassOrString(value)
}

func (c *collector) blade(method string, list ast.ArgList) {
	var call bladeCall
	switch method {
	case "component":
		class, ok := c.named(list, 0, "class")
		alias, aliasDynamic := c.optionalName(list, 1, "alias")
		prefix, prefixDynamic := c.optionalText(list, 2, "prefix")
		if !ok || aliasDynamic || prefixDynamic {
			return
		}
		call = componentCall{class: class, alias: alias, prefix: prefix}
	case "components":
		components, ok := c.Argument(list, 0, "components")
		prefix, dynamic := c.optionalText(list, 1, "prefix")
		if ok && !dynamic {
			c.components(components, prefix)
		}
		return
	case "componentnamespace":
		namespace, ok := c.named(list, 0, "namespace")
		prefix, prefixed := c.named(list, 1, "prefix")
		if !ok || !prefixed {
			return
		}
		call = componentNamespaceCall{namespace: namespace, prefix: prefix}
	case "anonymouscomponentnamespace":
		directory, ok := c.named(list, 0, "directory")
		prefix, dynamic := c.optionalText(list, 1, "prefix")
		if !ok || dynamic {
			return
		}
		call = anonymousNamespaceCall{directory: directory, prefix: prefix}
	case "directive":
		name, ok := c.named(list, 0, "name")
		if !ok {
			return
		}
		var handler blade.Handler = blade.OpaqueHandler{}
		if given, ok := c.Argument(list, 1, "handler"); ok {
			handler = c.handler(given)
		}
		call = directiveCall{name: name, handler: handler}
	case "if":
		name, ok := c.named(list, 0, "name")
		if !ok {
			return
		}
		call = conditionCall{name: name}
	case "aliascomponent":
		path, ok := c.named(list, 0, "path")
		alias, dynamic := c.optionalText(list, 1, "alias")
		if !ok || dynamic {
			return
		}
		call = aliasComponentCall{path: path, alias: alias}
	case "aliasinclude", "include":
		path, ok := c.named(list, 0, "path")
		alias, dynamic := c.optionalText(list, 1, "alias")
		if !ok || dynamic {
			return
		}
		call = aliasIncludeCall{path: path, alias: alias}
	case "stringable":
		call = stringableCall{}
	case "withdoubleencoding":
		call = doubleEncodingCall{encoded: true}
	case "withoutdoubleencoding":
		call = doubleEncodingCall{encoded: false}
	default:
		return
	}
	c.hooks.blade = append(c.hooks.blade, call)
}

func (c *collector) components(components ast.Expr, prefix string) {
	array, ok := ast.As[ast.Array](components)
	if !ok {
		return
	}
	for _, item := range array.Items().All() {
		if item.IsNil() || item.Unpack() {
			continue
		}
		alias := token.TextNone
		if !item.Key().IsNil() {
			alias, _ = c.ClassOrString(item.Key())
		}
		class, ok := c.ClassOrString(item.Value())
		if !ok {
			continue
		}
		if strings.Contains(alias, token.TextNamespaceSeparator) {
			class, alias = alias, class
		}
		c.hooks.blade = append(c.hooks.blade, componentCall{class: class, alias: alias, prefix: prefix})
	}
}

func (c *collector) handler(e ast.Expr) blade.Handler {
	switch e.Kind() {
	case ast.KindClosure:
		closure := ast.Narrow[ast.Closure](e)
		statements := closure.Body().Stmts()
		if statements.Len() != 1 {
			return blade.OpaqueHandler{}
		}
		returned, ok := ast.As[ast.Return](statements.At(0))
		if !ok || returned.Value().IsNil() {
			return blade.OpaqueHandler{}
		}
		return c.template(returned.Value(), c.firstParameter(closure.Params()))
	case ast.KindArrowFunction:
		arrow := ast.Narrow[ast.ArrowFunction](e)
		return c.template(arrow.Body(), c.firstParameter(arrow.Params()))
	}
	return blade.OpaqueHandler{}
}

func (c *collector) firstParameter(params ast.Nodes[ast.Param]) string {
	if params.Len() == 0 {
		return token.TextNone
	}
	return ast.VariableName(c.src, params.At(0).Var())
}

func (c *collector) template(e ast.Expr, parameter string) blade.Handler {
	var pieces []blade.Piece
	if !c.templateParts(e, parameter, &pieces) {
		return blade.OpaqueHandler{}
	}
	merged := make(blade.TemplateHandler, 0, len(pieces))
	for _, piece := range pieces {
		if last := len(merged) - 1; last >= 0 {
			previous, wasText := merged[last].(blade.TextPiece)
			text, isText := piece.(blade.TextPiece)
			if wasText && isText {
				merged[last] = previous + text
				continue
			}
		}
		merged = append(merged, piece)
	}
	return merged
}

func (c *collector) isParameter(e ast.Expr, parameter string) bool {
	name, ok := c.VariableName(e)
	return ok && parameter != token.TextNone && name == parameter
}

func (c *collector) templateParts(e ast.Expr, parameter string, pieces *[]blade.Piece) bool {
	switch e.Kind() {
	case ast.KindLiteral:
		text, ok := c.StringLiteral(e)
		if ok {
			*pieces = append(*pieces, blade.TextPiece(text))
		}
		return ok
	case ast.KindInterpolatedString:
		s := ast.Narrow[ast.InterpolatedString](e)
		if s.Token() != token.DoubleQuote {
			return false
		}
		for _, part := range s.Parts().All() {
			if part.Kind() != ast.KindStringPart {
				if !c.isParameter(part, parameter) {
					return false
				}
				*pieces = append(*pieces, blade.ExpressionPiece{})
				continue
			}
			text, ok := scripts.StringPart(part, c.src)
			if !ok {
				return false
			}
			*pieces = append(*pieces, blade.TextPiece(text))
		}
		return true
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return b.Op() == token.Dot && c.templateParts(b.Left(), parameter, pieces) && c.templateParts(b.Right(), parameter, pieces)
	}
	if !c.isParameter(e, parameter) {
		return false
	}
	*pieces = append(*pieces, blade.ExpressionPiece{})
	return true
}

func (c *collector) callback(e ast.Expr, event ViewEvent) Callback {
	if e.Kind() == ast.KindClosure || e.Kind() == ast.KindArrowFunction {
		return Callback{Kind: ClosureCallback}
	}
	written, ok := c.ClassOrString(e)
	if !ok {
		return Callback{Kind: UnknownCallback}
	}
	class, method, split := strings.Cut(written, routes.ActionSeparator)
	if !split {
		method = event.method()
	}
	return Callback{Kind: ClassCallback, Class: strings.TrimPrefix(class, token.TextNamespaceSeparator), Method: method}
}

func (c *collector) strings(e ast.Expr) ([]string, bool) {
	array, ok := ast.As[ast.Array](e)
	if !ok {
		single, ok := c.StringLiteral(e)
		return []string{single}, ok
	}
	views := make([]string, 0, array.Items().Len())
	for _, item := range array.Items().All() {
		if item.IsNil() || item.Unpack() || !item.Key().IsNil() {
			return nil, false
		}
		view, ok := c.StringLiteral(item.Value())
		if !ok {
			return nil, false
		}
		views = append(views, view)
	}
	return views, true
}

func (c *collector) composer(list ast.ArgList, event ViewEvent) {
	views, ok := c.Argument(list, 0, "views")
	if !ok {
		return
	}
	given, ok := c.Argument(list, 1, "callback")
	if !ok {
		return
	}
	listed, known := c.strings(views)
	c.hooks.composers = append(c.hooks.composers, Composer{Event: event, Views: listed, Listed: known, Callback: c.callback(given, event)})
}

func (c *collector) composersOf(list ast.ArgList) {
	registered, ok := c.Argument(list, 0, "composers")
	if !ok {
		return
	}
	array, ok := ast.As[ast.Array](registered)
	if !ok {
		return
	}
	for _, item := range array.Items().All() {
		if item.IsNil() || item.Unpack() || item.Key().IsNil() {
			continue
		}
		listed, known := c.strings(item.Value())
		c.hooks.composers = append(c.hooks.composers, Composer{Event: Composing, Views: listed, Listed: known, Callback: c.callback(item.Key(), Composing)})
	}
}

func (c *collector) livewire(method string, list ast.ArgList) {
	switch method {
	case "component", "addcomponent":
		classAt := 2
		if method == "component" {
			classAt = 1
		}
		name, named := c.named(list, 0, "name")
		class, classed := c.named(list, classAt, "class")
		switch {
		case named && classed:
			c.hooks.livewire = append(c.hooks.livewire, livewireComponent{name: name, class: class})
		case named && list.Args().Len() == 1:
			c.hooks.livewire = append(c.hooks.livewire, livewireComponent{class: name})
		}
	case "addlocation":
		if classNamespace, ok := c.named(list, 1, "classNamespace"); ok {
			c.hooks.livewire = append(c.hooks.livewire, livewireLocation{classNamespace: classNamespace})
		}
	case "addnamespace":
		namespace, ok := c.named(list, 0, "namespace")
		classNamespace, classed := c.named(list, 2, "classNamespace")
		if ok && classed {
			c.hooks.livewire = append(c.hooks.livewire, livewireLocation{namespace: namespace, classNamespace: classNamespace})
		}
	}
}
