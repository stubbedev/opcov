package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const magicPrefix = string(rune(token.CharUnderscore)) + string(rune(token.CharUnderscore))

type ownCallSite struct {
	called string
	caller string
	lambda bool
}

type callerScan struct {
	src       codex.Source
	sole      bool
	methods   []string
	sites     []ownCallSite
	elsewhere []string
	open      bool
}

func (a *Analyzer) runsOnlyInConstructor() bool {
	w := &a.walking
	if w.trait != (codex.Class{}) {
		return false
	}
	if w.callers == nil {
		sole := (anonymousClass(w.class) || final(w.class.Decl())) && w.class.Decl().Parent() == token.TextNone
		w.callers = scanCallers(w.members, callerScan{src: a.src, sole: sole})
	}
	c := w.callers
	if c.open || !c.onlyCalled(w.current) {
		return false
	}
	pending, constructed := []string{w.current}, false
	for i := 0; i < len(pending); i++ {
		for _, site := range c.sites {
			switch {
			case !strings.EqualFold(site.called, pending[i]):
			case c.onlyCalled(site.caller):
				if !namedIn(pending, site.caller) {
					pending = append(pending, site.caller)
				}
			case strings.EqualFold(site.caller, token.TextConstructor):
				constructed = true
			default:
				return false
			}
		}
	}
	return constructed
}

func (c *callerScan) onlyCalled(method string) bool {
	if !namedIn(c.methods, method) || namedIn(c.elsewhere, method) {
		return false
	}
	called := false
	for _, site := range c.sites {
		if strings.EqualFold(site.called, method) {
			if site.lambda {
				return false
			}
			called = true
		}
	}
	return called
}

func scanCallers(members ast.Nodes[ast.Member], of callerScan) *callerScan {
	c := &of
	for _, m := range members.All() {
		switch m.Kind() {
		case ast.KindTraitUse:
			c.open = true
		case ast.KindProperty:
			p := ast.Narrow[ast.Property](m)
			_, _, flags := symbols.Modifiers(p.Modifiers())
			c.open = c.open || p.Hooks().Len() > 0 && flags&symbols.Static == 0
		case ast.KindMethod:
			c.declares(ast.Narrow[ast.Method](m))
		}
		if c.open {
			return c
		}
		c.member(m)
	}
	return c
}

func (c *callerScan) member(m ast.Member) {
	method, ok := ast.As[ast.Method](m)
	if !ok || method.Body().IsNil() {
		c.mentions(m.Node())
		return
	}
	c.walk(m.Node(), method.Name().Span().Text(c.src.Text), false)
}

func (c *callerScan) mentions(root ast.Node) {
	ast.WalkOwnCode(root, func(n ast.Node) bool {
		c.mentioned(n)
		return true
	})
}

func (c *callerScan) mentioned(n ast.Node) {
	if text, ok := ast.StringValue(ast.Narrow[ast.Expr](n), c.src.Text); ok {
		c.elsewhere = append(c.elsewhere, text)
	}
}

func (c *callerScan) walk(root ast.Node, caller string, lambda bool) {
	ast.WalkOwnCode(root, func(n ast.Node) bool {
		c.mentioned(n)
		switch n.Kind() {
		case ast.KindFunctionDecl:
			c.mentions(n)
			return false
		case ast.KindClosure, ast.KindArrowFunction:
			if n.ID() != root.ID() {
				c.walk(n, caller, true)
				return false
			}
		case ast.KindArray:
			c.open = c.open || c.unnamedCallable(ast.Narrow[ast.Array](n))
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			c.call(call.Name(), codex.IsThis(call.Object(), c.src.Text) && !call.Args().RestPlaceholder(), caller, lambda)
		case ast.KindStaticCall:
			call := ast.Narrow[ast.StaticCall](n)
			_, self := codex.SelfNamed(call.Class(), c.src)
			c.call(call.Name(), (self || codex.IsThis(call.Class(), c.src.Text)) && !call.Args().RestPlaceholder(), caller, lambda)
		}
		return true
	})
}

func (c *callerScan) call(method ast.Expr, own bool, caller string, lambda bool) {
	name, named := codex.MemberName(method, c.src.Text)
	switch {
	case !named:
		c.open = true
	case own:
		c.sites = append(c.sites, ownCallSite{called: name, caller: caller, lambda: lambda})
	default:
		c.elsewhere = append(c.elsewhere, name)
	}
}

func (c *callerScan) unnamedCallable(pair ast.Array) bool {
	items := pair.Items()
	if items.Len() != codex.CallablePairItems || items.At(0).IsNil() || items.At(1).IsNil() {
		return false
	}
	if _, named := ast.StringValue(items.At(1).Value(), c.src.Text); named {
		return false
	}
	owner := items.At(0).Value()
	if codex.IsThis(owner, c.src.Text) {
		return true
	}
	if magic, ok := ast.As[ast.MagicConst](owner); ok {
		return magic.Token() == token.ClassConst
	}
	fetch, ok := ast.As[ast.ClassConstFetch](owner)
	if !ok || !strings.EqualFold(fetch.Name().Span().Text(c.src.Text), token.TextClass) {
		return false
	}
	_, self := codex.SelfNamed(fetch.Class(), c.src)
	return self
}

func (c *callerScan) declares(m ast.Method) {
	name := m.Name().Span().Text(c.src.Text)
	switch {
	case strings.EqualFold(name, token.TextGet), strings.EqualFold(name, token.TextSet), strings.EqualFold(name, token.TextUnsetMethod):
		c.open = true
		return
	case strings.EqualFold(name, token.TextConstructor):
		for _, p := range m.Params().All() {
			c.open = c.open || p.Hooks().Len() > 0
		}
		return
	}
	visibility, _, flags := symbols.Modifiers(m.Modifiers())
	sealed := visibility == symbols.Private || visibility == symbols.Protected && c.sole
	if sealed && flags&symbols.Static == 0 && !m.Body().IsNil() && !strings.HasPrefix(name, magicPrefix) {
		c.methods = append(c.methods, name)
	}
}
