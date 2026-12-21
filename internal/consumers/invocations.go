package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	laravelRouteRegistrar = `Illuminate\Routing\RouteRegistrar`
	laravelRouteFacade    = `Illuminate\Support\Facades\Route`
)

var laravelRouters = []string{laravelRouter, laravelRouteRegistrar, laravelRouteFacade}

type response struct {
	certainty target.Resolution
	routed    *routes.Action
}

func (r response) proven() bool { return r.routed == nil && r.certainty == target.Typed }

type recipient interface {
	closureResponse(h *index.Hierarchy) *response
	closureResolution(h *index.Hierarchy) *response
}

type invoking struct {
	responded *response
	resolved  *response
}

type functionRecipient struct{ declared bool }

type callRecipient struct {
	classes Classes
	member  string
	named   bool
}

func (r functionRecipient) closureResponse(*index.Hierarchy) *response {
	if r.declared {
		return nil
	}
	return &response{certainty: target.ByName}
}

func (r functionRecipient) closureResolution(h *index.Hierarchy) *response {
	return r.closureResponse(h)
}

func (r callRecipient) calls(h *index.Hierarchy, classes, members []string) bool {
	return slices.ContainsFunc(classes, func(class string) bool {
		return h.Exists(class) && slices.ContainsFunc(r.classes.Known, func(known string) bool {
			return h.Exists(known) && h.Is(known, class)
		})
	}) && (!r.named || listed(members, r.member))
}

func (r callRecipient) certainty(reached bool) *response {
	switch {
	case reached && r.named:
		return &response{certainty: target.Typed}
	case reached || r.classes.Open:
		return &response{certainty: target.ByName}
	}
	return nil
}

func (r callRecipient) closureResponse(h *index.Hierarchy) *response {
	return r.certainty(r.calls(h, laravelRouters, routeActions))
}

func (r callRecipient) closureResolution(h *index.Hierarchy) *response {
	return r.certainty(r.calls(h, laravelRouters, routeActions) || r.calls(h, []string{laravelContainer, laravelAppFacade}, []string{methodCall}))
}

func public(h *index.Hierarchy, class, method string) bool {
	lookup, ok := h.Lookup(target.Method, class, method)
	return ok && lookup.Visibility() == symbols.Public
}

func routedResponse(class, method string) *response {
	return &response{certainty: target.Typed, routed: &routes.Action{Class: class, Method: method}}
}

func handlesItself(h *index.Hierarchy, class, method string) bool {
	return listed([]string{methodHandle, token.TextInvoke}, method) &&
		(h.Is(class, classCommand) || h.UsesTrait(class, classBusDispatchable) || h.Exists(classShouldQueue) && h.Is(class, classShouldQueue))
}

func methodInvocation(h *index.Hierarchy, class, method string) invoking {
	if !public(h, class, method) {
		return invoking{}
	}
	resolved := routedResponse(class, method)
	if handlesItself(h, class, method) {
		resolved = &response{certainty: target.Typed}
	}
	if strings.EqualFold(method, token.TextConstructor) {
		return invoking{resolved: resolved}
	}
	return invoking{responded: routedResponse(class, method), resolved: resolved}
}

var functionInvocation = invoking{resolved: &response{certainty: target.ByName}}

func (c *collector) handTo(args ast.ArgList, to recipient) {
	for _, value := range scripts.ArgumentValues(args) {
		switch value.Kind() {
		case ast.KindClosure, ast.KindArrowFunction:
			c.recipients[value.Span().Start] = to
		}
	}
}

func (c *collector) closureInvocation(n ast.Node) invoking {
	to, handed := c.recipients[n.Span().Start]
	if !handed {
		return invoking{responded: &response{certainty: target.ByName}, resolved: &response{certainty: target.ByName}}
	}
	delete(c.recipients, n.Span().Start)
	return invoking{responded: to.closureResponse(c.h), resolved: to.closureResolution(c.h)}
}

func (c *collector) resolvedParameters(params ast.Nodes[ast.Param], r *response) {
	if r == nil {
		return
	}
	for _, param := range params.All() {
		classes := classesOf(c.nativeType(param.Type()), c.this(), readObjects)
		if len(classes.Known) == 0 {
			continue
		}
		c.found = append(c.found, c.locate(param.Node(), HandedUse{Moment: momentResolved, Classes: knownClasses(classes.Known...)}, r.certainty, r.routed))
	}
}

func (c *collector) respond(value ast.Expr, r *response) {
	if r == nil {
		return
	}
	if handed, ok := c.handed(momentResponded, value); ok && (r.certainty != target.ByName || len(handed.Classes.Known) > 0) {
		c.found = append(c.found, c.locate(value.Node(), handed, r.certainty, r.routed))
	}
	for _, reference := range c.encoded(value, encodingRoute) {
		if !r.proven() && receiversUnknown(reference) {
			continue
		}
		c.found = append(c.found, c.locate(value.Node(), reference, r.certainty, r.routed))
	}
}

func receiversUnknown(reference Reference) bool {
	switch r := reference.(type) {
	case MethodUse:
		return len(r.Receivers.Known) == 0
	case HandedUse:
		return len(r.Classes.Known) == 0
	case ServedUse:
		return len(r.Servers.Known) == 0
	case SerializedUse:
		return len(r.Models.Known) == 0
	}
	return false
}

func (m *matcher) entered(action routes.Action, using string) target.Resolution {
	actions := []routes.Action{action}
	if using != "" {
		actions = append(actions, routes.Action{Class: using, Method: action.Method})
	}
	for _, a := range actions {
		member := target.Target{Kind: target.Method, Class: a.Class, Member: a.Method}
		wanted := routes.RunsAction
		if strings.EqualFold(a.Method, token.TextConstructor) {
			wanted = routes.RunsController
		}
		if slices.ContainsFunc(m.f.routes.Entering(member), func(e routes.Entry) bool { return e.Runs.Kind == wanted }) {
			return target.Typed
		}
	}
	return target.ByName
}
