package consumers

import (
	"math"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

var exposingFunctions = []string{"get_defined_vars", "compact", "extract", "func_get_args"}

type variableBinding struct {
	closure   *ast.Span
	at        uint32
	reads     int
	contained int
	unsetAt   *uint32
}

type variableBindings struct {
	closed  []variableBinding
	current variableBinding
}

type variableScope struct {
	variables map[string]*variableBindings
	exposed   []uint32
}

func (s *variableScope) current(name string) *variableBinding {
	b, ok := s.variables[name]
	if !ok {
		b = &variableBindings{}
		s.variables[name] = b
	}
	return &b.current
}

func (s *variableScope) assign(name string, at uint32, closure *ast.Span) {
	s.current(name)
	b := s.variables[name]
	b.closed = append(b.closed, b.current)
	b.current = variableBinding{at: at, closure: closure}
}

func (s *variableScope) contained(found map[uint32]bool) {
	for _, b := range s.variables {
		all := append(slices.Clone(b.closed), b.current)
		for i, held := range all {
			if held.closure == nil {
				continue
			}
			end := uint32(math.MaxUint32)
			if i+1 < len(all) {
				end = all[i+1].at
			}
			unset := 0
			if held.unsetAt != nil {
				end, unset = *held.unsetAt, 1
			}
			escapes := false
			for _, at := range s.exposed {
				escapes = escapes || held.at < at && at < end
			}
			if held.reads == held.contained+unset+1 && !escapes {
				found[held.closure.Start] = true
			}
		}
	}
}

type containment struct {
	src    string
	scopes []*variableScope
	found  map[uint32]bool
}

func containedClosures(root ast.Node, src string) map[uint32]bool {
	c := &containment{src: src, found: map[uint32]bool{}}
	c.scoped(root)
	return c.found
}

func (c *containment) scope() *variableScope { return c.scopes[len(c.scopes)-1] }

func (c *containment) scoped(n ast.Node) {
	c.scopes = append(c.scopes, &variableScope{variables: map[string]*variableBindings{}})
	c.children(n)
	c.scope().contained(c.found)
	c.scopes = c.scopes[:len(c.scopes)-1]
}

func (c *containment) children(n ast.Node) { ast.Children(n, c.visit) }

func (c *containment) invokedVariable(e ast.Expr) (string, bool) {
	call, ok := ast.As[ast.Call](e)
	if !ok {
		return "", false
	}
	variable, ok := ast.As[ast.Variable](call.Callee())
	if !ok {
		return "", false
	}
	return ast.VariableName(c.src, variable), true
}

func (c *containment) invoked(e ast.Expr) {
	if name, ok := c.invokedVariable(e); ok {
		c.scope().current(name).contained++
	}
}

func (c *containment) visit(n ast.Node) {
	switch n.Kind() {
	case ast.KindFunctionDecl, ast.KindMethod:
		c.scoped(n)
		return
	case ast.KindClosure:
		for _, used := range ast.Narrow[ast.Closure](n).Uses().All() {
			c.scope().current(ast.VariableName(c.src, used.Var())).reads++
		}
		c.scoped(n)
		return
	case ast.KindAssign:
		c.assigned(ast.Narrow[ast.Assign](n))
	case ast.KindExprStmt:
		c.invoked(ast.Narrow[ast.ExprStmt](n).Expr())
	case ast.KindUnset:
		at := n.Span().Start
		for _, value := range ast.Narrow[ast.Unset](n).Vars().All() {
			if variable, ok := ast.As[ast.Variable](value); ok {
				c.scope().current(ast.VariableName(c.src, variable)).unsetAt = &at
			}
		}
	case ast.KindCall:
		c.exposing(ast.Narrow[ast.Call](n))
	case ast.KindVariable:
		c.scope().current(ast.VariableName(c.src, ast.Narrow[ast.Variable](n))).reads++
	}
	c.children(n)
}

func (c *containment) assigned(assign ast.Assign) {
	if variable, ok := ast.As[ast.Variable](assign.Target()); ok {
		var closure *ast.Span
		switch assign.Value().Kind() {
		case ast.KindClosure, ast.KindArrowFunction:
			if assign.Op() == token.Equals {
				span := assign.Value().Span()
				closure = &span
			}
		}
		c.scope().assign(ast.VariableName(c.src, variable), assign.Span().Start, closure)
	}
	switch assign.Target().Kind() {
	case ast.KindArray, ast.KindList:
		c.invoked(assign.Value())
	}
}

func (c *containment) exposing(call ast.Call) {
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		return
	}
	name := lexer.TrimLeadingSeparator(fetch.Span().Text(c.src))
	if listed(exposingFunctions, name) {
		c.scope().exposed = append(c.scope().exposed, call.Span().Start)
	}
}
