package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgUnassignedSetHook = "the set hook of %s::$%s does not assign the property on every path"
	msgBackedGetByRef    = "the get hook of %s::$%s returns by reference, which a backed property with a set hook does not allow"
)

type hookedProperty struct {
	name  string
	owner ast.Span
	hooks ast.Nodes[ast.PropertyHook]
}

func (a *Analyzer) propertyHookBodies(k, trait codex.Class, members ast.Nodes[ast.Member]) {
	for _, m := range members.All() {
		switch m.Kind() {
		case ast.KindProperty:
			p := ast.Narrow[ast.Property](m)
			for _, item := range p.Items().All() {
				a.hookedProperty(k, trait, hookedProperty{name: ast.VariableName(a.src.Text, item.Var()), owner: p.Span(), hooks: p.Hooks()})
			}
		case ast.KindMethod:
			for _, p := range ast.Narrow[ast.Method](m).Params().All() {
				a.hookedProperty(k, trait, hookedProperty{name: ast.VariableName(a.src.Text, p.Var()), owner: p.Span(), hooks: p.Hooks()})
			}
		}
	}
}

func (a *Analyzer) hookedProperty(k, trait codex.Class, p hookedProperty) {
	if p.hooks.Len() == 0 {
		return
	}
	look, ok := k.Property(p.name)
	if !ok || look.Member().File() != a.file || look.Member().Span() != p.owner {
		return
	}
	if trait == (codex.Class{}) {
		a.getHookReads(k, p)
		a.referencedBacking(k, p)
	}
	typ := a.memberType(look)
	this := a.ownType(k, types.This)
	for _, h := range p.hooks.All() {
		body := h.Body()
		if body.IsNil() {
			continue
		}
		set := codex.IsHook(h, token.TextHookSet, a.src.Text)
		hook := getHook
		if set {
			hook = setHook
		}
		throws := hook.of(look.Member())
		f := function{subject: subject{class: k.Name(), name: p.name}, hooked: p.name, throws: throws, voidThrows: declaresVoidThrows(throws), class: k, trait: trait, inClass: true, returns: typ, pure: a.pureHook(h), head: bodyHead{params: h.Params(), returnsRef: h.ByRef()}}
		s := a.enterBody()
		s.set(token.TextThis, certain(this))
		if set {
			f.returns = a.arena.Void()
			s.set(a.hookValue(h), a.setHookValue(k, look, this, typ))
		}
		block, isBlock := ast.As[ast.Block](body)
		exit := (*scope)(nil)
		if set && isBlock && a.enabled.has(UnassignedSetHook) && a.backed(k, p) && !catches(block) {
			exit = a.fresh()
			exit.exited, f.exit, f.assigns = true, exit, true
		}
		e := ast.Narrow[ast.Expr](body)
		switch {
		case isBlock:
			assigned := len(a.assigned)
			a.body(f, block, s)
			a.assigned = a.assigned[:assigned]
			if exit != nil {
				a.absorb(exit, s)
				if !exit.exited && exit.find(referenceWrittenKey+p.name) < 0 {
					a.breach(UnassignedSetHook, h.Name().Span(), msgUnassignedSetHook, k.Name(), p.name)
				}
				a.release(exit)
			}
		case set:
			a.hookExpression(f, func() {
				a.assignable(k, a.propertyType(k, look, this), access{name: p.name, at: body.Span(), value: a.expr(e, s)})
			})
		default:
			a.hookExpression(f, func() { a.returnedValue(a.expr(e, s), body.Span()) })
		}
		a.leaveBody(s)
	}
}

func (a *Analyzer) pureHook(h ast.PropertyHook) bool {
	if h.Doc() == (ast.Span{}) {
		return false
	}
	a.doc.Parse(a.src.Text, h.Doc())
	for range a.doc.TagsOf(phpdoc.TagPure) {
		return true
	}
	return false
}

func (a *Analyzer) parentHookCall(c ast.StaticCall, s *scope) (types.Type, bool) {
	called, ok := a.calledParentHook(c)
	if !ok || a.fn.hooked == token.TextNone {
		return types.Type{}, false
	}
	a.argsOf(declared{construct: true}, c.Args(), s)
	if a.fn.assigns && called.property == a.fn.hooked && token.EqualFoldASCII(called.hook, token.TextHookSet) {
		s.put(variable{name: referenceWrittenKey + a.fn.hooked, path: true})
	}
	k, ok := a.classNamed(a.fn.class.Decl().Parent())
	if !ok {
		return types.Type{}, true
	}
	look, ok := k.Property(called.property)
	if !ok {
		return types.Type{}, true
	}
	return look.Type(a.arena), true
}

func (a *Analyzer) hookValue(h ast.PropertyHook) string {
	if h.Params().Len() == 0 {
		return token.TextHookValue
	}
	return ast.VariableName(a.src.Text, h.Params().At(0).Var())
}

func (a *Analyzer) hookAccepts(native, property types.Type) types.Type {
	return a.arena.Map(native, func(atom types.Type) (types.Type, bool) {
		held := a.filter(property, func(p types.Type) bool { return a.check.Contains(atom, p) })
		if held.Kind() == types.KindNever {
			return atom, true
		}
		return held, true
	})
}

func (a *Analyzer) hookExpression(f function, run func()) {
	a.inFunction(f, func() {
		base, thrown := a.flow.base, len(a.flow.thrown)
		a.flow.base = a.covering()
		run()
		a.undeclaredThrows(thrown)
		a.flow.thrown, a.flow.base = a.flow.thrown[:thrown], base
	})
}

func (a *Analyzer) inFunction(f function, run func()) {
	outer, statement, voided := a.fn, a.flow.statement, a.flow.voided
	a.fn = f
	defer func() { a.fn, a.flow.statement, a.flow.voided = outer, statement, voided }()
	defer a.uncovered()()
	throws := a.openThrows()
	defer a.closeThrows(throws)
	run()
	a.voidThrows(a.flow.points[throws.from:])
}

func (a *Analyzer) hookedAssigned(target ast.Expr, s *scope) {
	if !a.fn.assigns {
		return
	}
	for target.Kind() == ast.KindArrayDimFetch {
		target = ast.Narrow[ast.ArrayDimFetch](target).Array()
	}
	if _, ok := codex.BackingFetch(target.Node(), a.fn.hooked, a.src.Text); ok {
		s.put(variable{name: referenceWrittenKey + a.fn.hooked, path: true})
	}
}

func (a *Analyzer) overriddenBy(k codex.Class, name string) (codex.Lookup, bool) {
	parent, ok := a.classNamed(k.Decl().Parent())
	if !ok {
		return codex.Lookup{}, false
	}
	look, ok := parent.Property(name)
	return look, ok && look.Visibility() != symbols.Private
}

func (a *Analyzer) backed(k codex.Class, p hookedProperty) bool {
	if overridden, ok := a.overriddenBy(k, p.name); ok && overridden.Member().Stated()&codex.HookedProperty == 0 {
		return true
	}
	for _, h := range p.hooks.All() {
		body := h.Body()
		if body.IsNil() {
			continue
		}
		if body.Kind() != ast.KindBlock && codex.IsHook(h, token.TextHookSet, a.src.Text) || a.backingUses(body, p.name).fetches > 0 {
			return true
		}
	}
	return false
}

func (a *Analyzer) referencedBacking(k codex.Class, p hookedProperty) {
	get, set := a.hooksOf(p)
	if get.IsNil() || set.IsNil() || !get.ByRef() || !a.enabled.has(InvalidPropertyDeclaration) {
		return
	}
	if _, ok := a.overriddenBy(k, p.name); ok && a.backed(k, p) {
		a.breach(InvalidPropertyDeclaration, get.Name().Span(), msgBackedGetByRef, k.Name(), p.name)
	}
}

func (a *Analyzer) getHookReads(k codex.Class, p hookedProperty) {
	if !a.enabled.has(GetHookNoRead) {
		return
	}
	get, _ := a.hooksOf(p)
	if get.IsNil() || get.Body().IsNil() {
		return
	}
	if a.backingUses(get.Body(), p.name).reads > 0 || !a.backed(k, p) {
		return
	}
	a.report(member(GetHookNoRead, get.Span(), k.Name(), p.name))
}

func (a *Analyzer) hooksOf(p hookedProperty) (get, set ast.PropertyHook) {
	for _, h := range p.hooks.All() {
		switch {
		case codex.IsHook(h, token.TextHookGet, a.src.Text):
			get = h
		case codex.IsHook(h, token.TextHookSet, a.src.Text):
			set = h
		}
	}
	return get, set
}

func catches(body ast.Block) bool {
	found := false
	ast.Walk(body.Node(), func(n ast.Node) bool {
		if t, ok := ast.As[ast.Try](n); ok && t.Catches().Len() > 0 {
			found = true
		}
		return !found
	})
	return found
}

// parentHook names a hook called as parent::$property::hook().
type parentHook struct {
	property, hook string
}

func (a *Analyzer) calledParentHook(call ast.StaticCall) (parentHook, bool) {
	fetch, ok := ast.As[ast.StaticPropertyFetch](call.Class())
	if !ok || !token.EqualFoldASCII(fetch.Class().Span().Text(a.src.Text), token.TextParent) {
		return parentHook{}, false
	}
	property, ok := ast.As[ast.Variable](fetch.Name())
	hook, named := codex.MemberName(call.Name(), a.src.Text)
	if !ok || !named || !token.EqualFoldASCII(hook, token.TextHookGet) && !token.EqualFoldASCII(hook, token.TextHookSet) {
		return parentHook{}, false
	}
	return parentHook{property: ast.VariableName(a.src.Text, property), hook: hook}, true
}

type backingUses struct {
	fetches, reads int
}

func (a *Analyzer) backingUses(body ast.Node, name string) backingUses {
	var uses backingUses
	var written []ast.NodeID
	ast.Walk(body, func(n ast.Node) bool {
		if as, ok := ast.As[ast.Assign](n); ok && as.Op() == token.Equals {
			written = append(written, as.Target().ID())
		}
		if call, ok := ast.As[ast.StaticCall](n); ok {
			if called, ok := a.calledParentHook(call); ok && called.property == name && token.EqualFoldASCII(called.hook, token.TextHookGet) {
				uses.reads++
			}
		}
		f, ok := codex.BackingFetch(n, name, a.src.Text)
		if !ok {
			return true
		}
		uses.fetches++
		if !slices.Contains(written, f.ID()) {
			uses.reads++
		}
		return true
	})
	return uses
}
