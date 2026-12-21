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

func (r callRecipient) closureResponse(h *index.Hierarchy) *response {
	routed := slices.ContainsFunc(laravelRouters, func(router string) bool {
		return h.Exists(router) && slices.ContainsFunc(r.classes.Known, func(known string) bool {
			return h.Exists(known) && h.Is(known, router)
		})
	}) && (!r.named || listed(routeActions, r.member))
	switch {
	case routed && r.named:
		return &response{certainty: target.Typed}
	case routed || r.classes.Open:
		return &response{certainty: target.ByName}
	}
	return nil
}

func methodResponse(h *index.Hierarchy, class, method string) *response {
	lookup, ok := h.Lookup(target.Method, class, method)
	if !ok || lookup.Visibility() != symbols.Public || strings.EqualFold(method, token.TextConstructor) {
		return nil
	}
	return &response{certainty: target.Typed, routed: &routes.Action{Class: class, Method: method}}
}

func (c *collector) handTo(args ast.ArgList, to recipient) {
	for _, value := range scripts.ArgumentValues(args) {
		switch value.Kind() {
		case ast.KindClosure, ast.KindArrowFunction:
			c.recipients[value.Span().Start] = to
		}
	}
}

func (c *collector) closureResponse(n ast.Node) *response {
	to, handed := c.recipients[n.Span().Start]
	if !handed {
		return &response{certainty: target.ByName}
	}
	delete(c.recipients, n.Span().Start)
	return to.closureResponse(c.h)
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
		if slices.ContainsFunc(m.f.routes.Entering(member), func(e routes.Entry) bool { return e.Runs.Kind == routes.RunsAction }) {
			return target.Typed
		}
	}
	return target.ByName
}
