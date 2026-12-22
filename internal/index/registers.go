package index

import (
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"

	"github.com/stubbedev/opcov/internal/views"
)

const (
	MethodBind     = "bind"
	MethodInstance = "instance"
	MethodAlias    = "alias"
	MethodExtend   = "extend"
	MethodGive     = "give"
	MethodMacro    = "macro"
	MethodTag      = "tag"
	MethodHandles  = "whenhasattribute"
	MethodWhen     = "when"
	MethodNeeds    = "needs"
	MethodTagged   = "givetagged"
	MethodConfig   = "giveconfig"
	MethodRequest  = "viarequest"
	MethodUsers    = "provider"
)

var Binders = map[string]bool{
	MethodBind: false, "bindif": false, "singleton": true, "singletonif": true, "scoped": true, "scopedif": true, MethodInstance: true, MethodAlias: false,
}

var PairBinders = map[string]bool{"withbindings": false, "withsingletons": true, "withscopedsingletons": true}

var registering = slices.Concat(
	[]string{MethodExtend, MethodGive, MethodMacro, MethodTag, MethodHandles, MethodWhen, MethodNeeds, MethodTagged, MethodConfig, MethodRequest, MethodUsers},
	slices.Collect(maps.Keys(PairBinders)),
)

func registersInRuntime(member string) bool {
	member = strings.ToLower(member)
	_, binds := Binders[member]
	return binds || slices.Contains(registering, member)
}

func (s *Source) registrations() []string {
	var found []string
	ast.Walk(s.Tree.Program().Node(), func(n ast.Node) bool {
		var member ast.Expr
		switch n.Kind() {
		case ast.KindMethodCall:
			member = ast.Narrow[ast.MethodCall](n).Name()
		case ast.KindStaticCall:
			member = ast.Narrow[ast.StaticCall](n).Name()
		default:
			return true
		}
		if registersInRuntime(member.Span().Text(s.Src)) {
			found = append(found, n.Span().Text(s.Src))
		}
		return true
	})
	return found
}

func (r revisions) registrationsDiffer(changed []string) bool {
	return slices.ContainsFunc(changed, func(path string) bool {
		var found [2][]string
		var hooks [2]views.Hooks
		for i, x := range []*Index{r.base, r.head} {
			if source, ok := x.Source(path); ok {
				found[i], hooks[i] = source.registrations(), source.viewHooks()
			}
		}
		return !slices.Equal(found[0], found[1]) || !hooks[0].Same(hooks[1])
	})
}
