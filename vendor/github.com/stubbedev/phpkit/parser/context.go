package parser

import (
	"fmt"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

// hookScope is the hook a piece of code belongs to; both are empty elsewhere.
type hookScope struct {
	property, hook string
}

// contextRules checks what depends on where in a class it stands: calls of the
// parent's hooks, and self and parent in the intersections of a trait. The parser
// counts what may break them, so that most classes need no walk.
func (p *parser) contextRules(members ast.Nodes[ast.Member], o owner) {
	if p.contextual == 0 && p.from == nil {
		return
	}
	for _, m := range members.All() {
		p.contextWalk(m.Node(), hookScope{}, o)
	}
}

func (p *parser) contextWalk(root ast.Node, in hookScope, o owner) {
	if root.IsNil() {
		return
	}
	ast.Walk(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
			return false
		case ast.KindProperty:
			property := ast.Narrow[ast.Property](n)
			if property.Hooks().Len() == 0 {
				return o.kind == ast.KindTraitDecl
			}
			p.contextWalk(property.Type().Node(), in, o)
			p.contextHooks(property.Hooks(), property.Items().At(0).Var(), o)
			return false
		case ast.KindParam:
			param := ast.Narrow[ast.Param](n)
			p.contextHooks(param.Hooks(), param.Var(), o)
			p.contextWalk(param.Type().Node(), in, o)
			return false
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
			if in != (hookScope{}) && n != root {
				p.contextWalk(n, hookScope{}, o)
				return false
			}
		case ast.KindStaticCall:
			p.parentHookCall(ast.Narrow[ast.StaticCall](n), in)
		case ast.KindIntersectionType:
			if o.kind == ast.KindTraitDecl {
				p.traitIntersection(ast.Narrow[ast.IntersectionType](n))
			}
		}
		return true
	})
}

func (p *parser) contextHooks(hooks ast.Nodes[ast.PropertyHook], variable ast.Variable, o owner) {
	for _, h := range hooks.All() {
		p.contextWalk(h.Node(), hookScope{property: ast.VariableName(p.src, variable), hook: token.ToLowerASCII(h.Name().Span().Text(p.src))}, o)
	}
}

func (p *parser) parentHookCall(call ast.StaticCall, in hookScope) {
	fetch, ok := ast.As[ast.StaticPropertyFetch](call.Class())
	if !ok || !token.EqualFoldASCII(fetch.Class().Span().Text(p.src), token.TextParent) || p.version < token.PHP84 {
		return
	}
	name, ok := p.fixedVariable(fetch.Name())
	hook := call.Name().Span().Text(p.src)
	if !ok || !token.EqualFoldASCII(hook, token.TextHookGet) && !token.EqualFoldASCII(hook, token.TextHookSet) {
		return
	}
	switch {
	case call.Args().CreatesClosure():
		p.errorAt(call.Span(), msgParentHookClosure)
	case in == (hookScope{}):
		p.errorAt(call.Span(), msgParentHookOutside)
	case name != in.property:
		p.errorAt(call.Span(), fmt.Sprintf(msgParentHookProperty, in.property))
	case !token.EqualFoldASCII(hook, in.hook):
		p.errorAt(call.Span(), fmt.Sprintf(msgParentHookOther, in.hook))
	}
}

// fixedVariable gives the name of $a and of ${0}, which PHP makes a plain one.
func (p *parser) fixedVariable(e ast.Expr) (string, bool) {
	if v, ok := ast.As[ast.Variable](e); ok {
		return ast.VariableName(p.src, v), true
	}
	v, ok := ast.As[ast.VariableVariable](e)
	if !ok {
		return token.TextNone, false
	}
	number, ok := ast.As[ast.Literal](v.Name())
	if !ok || number.Token() != token.IntegerLiteral {
		return token.TextNone, false
	}
	return number.Span().Text(p.src), true
}

func (p *parser) traitIntersection(t ast.IntersectionType) {
	for _, member := range t.Types().All() {
		if text := member.Span().Text(p.src); p.version >= token.PHP85 && !token.EqualFoldASCII(text, token.TextStatic) && token.IsClassFetchWord(text) {
			p.errorAt(member.Span(), fmt.Sprintf(msgIntersectedType, quoted(text)))
		}
	}
}
