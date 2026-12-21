package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	laravelJSONResponse = `Illuminate\Http\JsonResponse`
	laravelResponse     = `Illuminate\Http\Response`
	methodVia           = "via"
	methodCall          = "call"
	parameterMethod     = "method"
	actionUses          = "uses"
	pipeParameters      = ":"
	laravelRouter       = `Illuminate\Routing\Router`
	laravelSchedule     = `Illuminate\Console\Scheduling\Schedule`
	parameterCallback   = "callback"
	parameterPipes      = "pipes"
	parameterData       = "data"
	parameterContent    = "content"
)

var (
	laravelContainers          = []string{`Illuminate\Container\Container`, `Illuminate\Contracts\Container\Container`}
	laravelGates               = []string{`Illuminate\Auth\Access\Gate`, `Illuminate\Contracts\Auth\Access\Gate`}
	laravelValidationFactories = []string{`Illuminate\Validation\Factory`, `Illuminate\Contracts\Validation\Factory`}
	laravelViewFactories       = []string{`Illuminate\View\Factory`, `Illuminate\Contracts\View\Factory`}
	laravelPipelines           = []string{`Illuminate\Pipeline\Pipeline`, `Illuminate\Contracts\Pipeline\Pipeline`}
	laravelBusDispatchers      = []string{`Illuminate\Bus\Dispatcher`, `Illuminate\Contracts\Bus\Dispatcher`}
	laravelResponseFactories   = []string{`Illuminate\Routing\ResponseFactory`, `Illuminate\Contracts\Routing\ResponseFactory`}
	routeActions               = []string{"get", "post", "put", "patch", "delete", "options", "any", "match", "fallback", "addRoute"}
)

type invokableKind uint8

const (
	invokesCallback invokableKind = iota
	invokesAction
	invokesPipe
	invokesHandler
)

type invokable struct {
	kind            invokableKind
	defaultMethod   string
	methodParameter string
}

func callingBack(defaultMethod string) invokable {
	return invokable{kind: invokesCallback, defaultMethod: defaultMethod}
}

func (i invokable) fallsBack() bool { return i.kind == invokesPipe || i.kind == invokesHandler }

func (i invokable) reached() []string {
	switch i.kind {
	case invokesCallback:
		return []string{i.defaultMethod}
	case invokesAction:
		return []string{token.TextInvoke}
	}
	return []string{methodHandle, token.TextInvoke}
}

func (i invokable) handled(c *collector, call conventionCall, value ast.Expr) []Reference {
	members, named := c.invokedMembers(i, call)
	return c.invokables(i, value, members, named)
}

type handling interface {
	handled(c *collector, call conventionCall, value ast.Expr) []Reference
	reached() []string
}

type conventionOwner struct {
	function string
	classes  []string
	members  []string
}

type convention struct {
	owner     conventionOwner
	parameter string
	handling  handling
}

func onMethods(classes, members []string, parameter string, h handling) convention {
	return convention{owner: conventionOwner{classes: classes, members: members}, parameter: parameter, handling: h}
}

var conventions = []convention{
	onMethods([]string{laravelRouter}, routeActions, "action", invokable{kind: invokesAction}),
	onMethods([]string{laravelRouter}, []string{"bind"}, "binder", callingBack("bind")),
	onMethods(laravelContainers, []string{methodCall}, parameterCallback, invokable{kind: invokesCallback, defaultMethod: token.TextInvoke, methodParameter: "defaultMethod"}),
	onMethods([]string{laravelSchedule}, []string{methodCall}, parameterCallback, callingBack(token.TextInvoke)),
	onMethods(laravelGates, []string{"define"}, parameterCallback, callingBack(token.TextInvoke)),
	onMethods(laravelValidationFactories, []string{"extend", "extendImplicit", "extendDependent"}, "extension", callingBack("validate")),
	onMethods(laravelValidationFactories, []string{"replacer"}, "replacer", callingBack("replace")),
	onMethods(laravelViewFactories, []string{"composer"}, parameterCallback, callingBack("compose")),
	onMethods(laravelViewFactories, []string{"creator"}, parameterCallback, callingBack("create")),
	onMethods(laravelPipelines, []string{"through", "pipe"}, parameterPipes, invokable{kind: invokesPipe}),
	onMethods(laravelBusDispatchers, []string{"pipeThrough"}, parameterPipes, invokable{kind: invokesPipe}),
	onMethods(laravelBusDispatchers, []string{"map"}, "map", invokable{kind: invokesHandler}),
	onMethods(laravelResponseFactories, []string{"json", "jsonp"}, parameterData, encodingData),
	onMethods(laravelResponseFactories, []string{"make"}, parameterContent, encodingContent),
	onMethods([]string{laravelJSONResponse}, []string{token.TextConstructor, "setData"}, parameterData, encodingData),
	onMethods([]string{laravelResponse}, []string{token.TextConstructor, "setContent"}, parameterContent, encodingContent),
	{owner: conventionOwner{function: "response"}, parameter: parameterContent, handling: encodingContent},
}

func (o conventionOwner) words() []string {
	if o.function != "" {
		return []string{o.function}
	}
	words := make([]string, 0, len(o.members))
	for _, member := range o.members {
		if strings.EqualFold(member, token.TextConstructor) {
			member = newWord
		}
		words = append(words, member)
	}
	return words
}

func (o conventionOwner) names(member string) bool {
	return slices.ContainsFunc(o.members, func(listed string) bool { return strings.EqualFold(listed, member) })
}

func pipes(member string) bool {
	return slices.ContainsFunc(conventions, func(c convention) bool {
		i, invokes := c.handling.(invokable)
		return invokes && i.kind == invokesPipe && c.owner.names(member)
	})
}

type conventionCall struct {
	function  []string
	receivers Classes
	member    string
	args      ast.ArgList
	callees   func() ([]codex.Member, bool)
	via       pipeVia
}

type pipeVia struct {
	member string
	named  bool
	given  bool
}

func (c *collector) conventional(n ast.Node, call conventionCall) {
	for _, conv := range conventions {
		certainty, ok := c.conventionCertainty(conv.owner, call)
		if !ok {
			continue
		}
		value, bound := c.bound(call, conv.parameter)
		if !bound {
			continue
		}
		for _, reference := range conv.handling.handled(c, call, value) {
			c.pushFloored(n, reference, certainty)
		}
	}
}

func (c *collector) conventionCertainty(o conventionOwner, call conventionCall) (target.Resolution, bool) {
	if o.function != "" {
		for _, candidate := range call.function {
			if _, declared := c.h.Codebase().Function(candidate); declared {
				return target.Typed, strings.EqualFold(candidate, o.function)
			}
		}
		return 0, false
	}
	if len(call.function) > 0 || !o.names(call.member) {
		return 0, false
	}
	return call.receivers.matching(func(receiver string) bool {
		return c.h.Exists(receiver) && slices.ContainsFunc(o.classes, func(class string) bool {
			return c.h.Exists(class) && c.h.Is(receiver, class)
		})
	})
}

func (c *collector) bound(call conventionCall, parameter string) (ast.Expr, bool) {
	members, _ := call.callees()
	for _, member := range members {
		i := 0
		for param := range member.Params() {
			if bareName(param.Name()) == parameter {
				return scripts.Argument(call.args, c.source.Src, i, parameter)
			}
			i++
		}
	}
	return scripts.Argument(call.args, c.source.Src, -1, parameter)
}

func (c *collector) invokedMembers(i invokable, call conventionCall) ([]string, bool) {
	switch i.kind {
	case invokesCallback:
		if i.methodParameter == "" {
			return []string{i.defaultMethod}, true
		}
		method, given := c.bound(call, i.methodParameter)
		if !given {
			return []string{i.defaultMethod}, true
		}
		var names []string
		for atom := range c.typeOf(method.ID()).Atoms() {
			if text, ok := literalText(atom); ok {
				names = append(names, text)
			}
		}
		return names, len(names) > 0
	case invokesAction:
		return []string{token.TextInvoke}, true
	case invokesPipe:
		if call.via.given {
			return []string{call.via.member}, call.via.named
		}
	}
	return []string{methodHandle}, true
}

type handlers struct {
	named    []string
	objects  []string
	explicit [][2]string
	open     bool
}

func (c *collector) invokableClasses(i invokable, t types.Type, found *handlers) {
	if t.IsNil() {
		found.open = true
		return
	}
	for atom := range t.Atoms() {
		if text, ok := literalText(atom); ok {
			c.invokableText(i, text, found)
			continue
		}
		switch atom.Kind() {
		case types.KindClassString:
			classes := classesOf(atom, c.this(), readClassNames)
			found.open = found.open || classes.Open
			found.named = append(found.named, classes.Known...)
		case types.KindNamed, types.KindObject:
			if i.kind != invokesPipe {
				continue
			}
			classes := classesOf(atom, c.this(), readObjects)
			found.open = found.open || classes.Open
			found.objects = append(found.objects, classes.Known...)
		case types.KindShape, types.KindList, types.KindArray:
			c.invokableItems(i, atom, found)
		case types.KindString, types.KindScalar, types.KindArrayKey, types.KindMixed:
			found.open = true
		}
	}
}

func (c *collector) invokableItems(i invokable, array types.Type, found *handlers) {
	switch i.kind {
	case invokesPipe, invokesHandler:
		for _, item := range arrayValues(array) {
			c.invokableClasses(i, item, found)
		}
	case invokesAction:
		if uses, ok := shapeEntry(array, actionUses); ok {
			c.invokableClasses(i, uses, found)
		}
	}
}

func (c *collector) invokableText(i invokable, text string, found *handlers) {
	class, method, explicit := "", "", false
	switch i.kind {
	case invokesCallback, invokesAction:
		class, method, explicit = strings.Cut(text, routes.ActionSeparator)
	case invokesPipe:
		class, _, _ = strings.Cut(text, pipeParameters)
	case invokesHandler:
		class = text
	}
	class = strings.TrimPrefix(class, token.TextNamespaceSeparator)
	if explicit {
		found.explicit = append(found.explicit, [2]string{class, method})
		return
	}
	found.named = append(found.named, class)
}

func (c *collector) invokables(i invokable, value ast.Expr, members []string, named bool) []Reference {
	var invoked handlers
	c.invokableClasses(i, c.typeOf(value.ID()), &invoked)
	declares := func(class, member string) bool {
		_, ok := c.h.Lookup(target.Method, class, member)
		return ok
	}
	var found []Reference
	for _, explicit := range invoked.explicit {
		found = append(found, MethodUse{Member: explicit[1], Receivers: knownClasses(explicit[0]), Dispatch: Late})
	}
	calls := func(class, preferred string) {
		if !named {
			found = append(found, AnyUse{Kind: target.Method, Receivers: knownClasses(class), Dispatch: Late})
			return
		}
		for _, name := range members {
			member := name
			switch {
			case preferred != "":
				member = preferred
			case i.fallsBack() && !declares(class, name):
				member = token.TextInvoke
			}
			found = append(found, MethodUse{Member: member, Receivers: knownClasses(class), Dispatch: Late})
		}
	}
	for _, class := range invoked.named {
		calls(class, "")
	}
	for _, class := range invoked.objects {
		preferred := ""
		if declares(class, token.TextInvoke) {
			preferred = token.TextInvoke
		}
		calls(class, preferred)
	}
	if !invoked.open {
		return found
	}
	if !named {
		found = append(found, AnyUse{Kind: target.Method, Receivers: unknownClasses(), Dispatch: Late})
		members = nil
	}
	if i.fallsBack() {
		members = append(slices.Clone(members), token.TextInvoke)
	}
	for _, member := range members {
		found = append(found, MethodUse{Member: member, Receivers: unknownClasses(), Dispatch: Late})
	}
	return found
}

func viaOf(call ast.MethodCall, src string) (pipeVia, bool) {
	member, ok := memberName(call.Name(), src)
	if !ok || !strings.EqualFold(member, methodVia) {
		return pipeVia{}, false
	}
	method, given := scripts.Argument(call.Args(), src, 0, parameterMethod)
	if !given {
		return pipeVia{}, false
	}
	name, named := ast.StringValue(method, src)
	return pipeVia{member: name, named: named, given: true}, true
}

func chainCalls(object ast.Expr) func(yield func(ast.MethodCall) bool) {
	return func(yield func(ast.MethodCall) bool) {
		for call, ok := ast.As[ast.MethodCall](object); ok; call, ok = ast.As[ast.MethodCall](call.Object()) {
			if !yield(call) {
				return
			}
		}
	}
}

func (c *collector) markVia(call ast.MethodCall) {
	v, ok := viaOf(call, c.source.Src)
	if !ok {
		return
	}
	for inner := range chainCalls(call.Object()) {
		c.vias[inner.Span()] = v
	}
}

func (c *collector) pipedVia(call ast.MethodCall, member string) pipeVia {
	if !pipes(member) {
		return pipeVia{}
	}
	if v, ok := c.vias[call.Span()]; ok {
		return v
	}
	for inner := range chainCalls(call.Object()) {
		if v, ok := viaOf(inner, c.source.Src); ok {
			return v
		}
	}
	return pipeVia{}
}
