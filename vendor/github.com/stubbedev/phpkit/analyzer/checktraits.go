package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	msgTraitNotUsed        = "%s does not use the trait %s"
	msgNoTraitMethod       = "%s has no method %s()"
	msgNoTraitsMethod      = "no trait of %s has a method %s()"
	msgAmbiguousTraitRule  = "%s and %s both have a method %s(), so the rule must name the trait"
	msgExcludedTwice       = "%s::%s() is excluded more than once"
	msgExcludesPreferred   = "%s::%s() is both preferred and excluded"
	msgTraitCollision      = "%s::%s() collides with %s::%s() in %s"
	msgTraitConstant       = "constant %s::%s differs from %s::%s, %s"
	msgTraitCase           = "constant %s::%s has the name of a case of %s"
	msgTraitReadonlyClass  = "readonly class %s cannot use %s, whose property $%s is not readonly"
	msgTraitEnumProperty   = "enum %s cannot use %s, which has the property $%s"
	msgTraitForbiddenMagic = "enum %s cannot use %s, which has the method %s()"
)

type usedTrait struct {
	codex.Class
	at ast.Span
}

type composition struct {
	a        *Analyzer
	k        codex.Class
	traits   []usedTrait
	excluded []excludedMethod
	unknown  bool
}

type excludedMethod struct {
	trait  codex.Class
	method string
}

// broughtMethod is a method a trait gives a class, under the name it gets there.
type broughtMethod struct {
	name       string
	look       codex.Lookup
	visibility symbols.Visibility
	from       usedTrait
}

func (a *Analyzer) composeTraits(k codex.Class, members ast.Nodes[ast.Member]) {
	if !a.enabled.has(InvalidTraitComposition) || k.Decl().NumTraits() == 0 {
		return
	}
	c := composition{a: a, k: k}
	for _, member := range members.All() {
		if use, ok := ast.As[ast.TraitUse](member); ok {
			c.uses(use)
		}
	}
	for _, member := range members.All() {
		if use, ok := ast.As[ast.TraitUse](member); ok {
			c.rules(use)
		}
	}
	c.methods()
	for i, trait := range c.traits {
		c.members(trait, c.traits[:i])
	}
}

func (c *composition) breach(at ast.Span, format string, values ...any) {
	c.a.breach(InvalidTraitComposition, at, format, values...)
}

func (c *composition) uses(use ast.TraitUse) {
	for _, name := range use.Traits().All() {
		if trait, ok := c.trait(name); ok && !slices.ContainsFunc(c.traits, func(t usedTrait) bool { return t.Class == trait }) {
			c.traits = append(c.traits, usedTrait{Class: trait, at: name.Span()})
		}
	}
}

func (c *composition) trait(name ast.Name) (codex.Class, bool) {
	r, ok := codex.ClassNamed(name, c.a.src)
	if !ok {
		c.unknown = true
		return codex.Class{}, false
	}
	k, ok := c.a.classNamed(r.Name)
	c.unknown = c.unknown || !ok
	return k, ok && k.Decl().Kind() == symbols.Trait
}

func (c *composition) rules(use ast.TraitUse) {
	for _, rule := range use.Adaptations().All() {
		method := rule.Method().Span().Text(c.a.src.Text)
		if rule.Trait().IsNil() {
			c.unnamed(rule, method)
			continue
		}
		trait, ok := c.named(rule.Trait())
		if !ok {
			continue
		}
		if !hasDeclaredMethod(trait, method) {
			c.breach(rule.Span(), msgNoTraitMethod, trait.Name(), method)
			continue
		}
		for _, name := range rule.InsteadOf().All() {
			switch other, ok := c.named(name); {
			case !ok:
			case other == trait:
				c.breach(name.Span(), msgExcludesPreferred, trait.Name(), method)
			case slices.ContainsFunc(c.excluded, func(e excludedMethod) bool {
				return e.trait == other && token.EqualFoldASCII(e.method, method)
			}):
				c.breach(name.Span(), msgExcludedTwice, other.Name(), method)
			default:
				c.excluded = append(c.excluded, excludedMethod{other, method})
			}
		}
	}
}

// named gives the trait a rule names, which the class must use.
func (c *composition) named(name ast.Name) (codex.Class, bool) {
	r, ok := codex.ClassNamed(name, c.a.src)
	if !ok {
		return codex.Class{}, false
	}
	k, ok := c.a.classNamed(r.Name)
	switch {
	case !ok:
		c.a.report(named(NonExistentClass, name.Span(), r.Name))
	case !slices.ContainsFunc(c.traits, func(t usedTrait) bool { return t.Class == k }):
		c.breach(name.Span(), msgTraitNotUsed, c.k.Name(), k.Name())
	default:
		return k, true
	}
	return codex.Class{}, false
}

func (c *composition) unnamed(rule ast.TraitAdaptation, method string) {
	var first codex.Class
	for _, trait := range c.traits {
		if !hasDeclaredMethod(trait.Class, method) {
			continue
		}
		if first != (codex.Class{}) {
			c.breach(rule.Span(), msgAmbiguousTraitRule, first.Name(), trait.Name(), method)
			return
		}
		first = trait.Class
	}
	if first == (codex.Class{}) && !c.unknown {
		c.breach(rule.Span(), msgNoTraitsMethod, c.k.Name(), method)
	}
}

func hasDeclaredMethod(k codex.Class, name string) bool {
	look, ok := k.Method(name)
	return ok && look.Member().Origin() == codex.Declared
}

func (c *composition) methods() {
	decl := c.k.Decl()
	if len(c.traits) < 2 && decl.NumAdaptations() == 0 {
		return
	}
	brought := c.a.brought[:0]
	for _, trait := range c.traits {
		for look := range trait.Members() {
			if look.Member().Kind() != symbols.Method || look.Member().Origin() != codex.Declared {
				continue
			}
			m := broughtMethod{name: look.Name(), look: look, visibility: look.Visibility(), from: trait}
			for rule := range decl.Adaptations() {
				if !rule.Applies(trait.Name(), look.Name()) {
					continue
				}
				visibility, changes := rule.Visibility()
				switch {
				case rule.Alias() == token.TextNone && changes:
					m.visibility = visibility
				case rule.Alias() != token.TextNone:
					alias := broughtMethod{name: rule.Alias(), look: look, visibility: look.Visibility(), from: trait}
					if changes {
						alias.visibility = visibility
					}
					brought = append(brought, alias)
				}
			}
			if !decl.Excluded(trait.Name(), look.Name()) {
				brought = append(brought, m)
			}
		}
	}
	slices.SortStableFunc(brought, func(x, y broughtMethod) int { return token.CompareFoldASCII(x.name, y.name) })
	for i := 0; i < len(brought); {
		end := i + 1
		for end < len(brought) && token.EqualFoldASCII(brought[end].name, brought[i].name) {
			end++
		}
		if end-i > 1 {
			c.collisions(brought[i:end])
		}
		i = end
	}
	c.a.brought = brought
}

func (c *composition) collisions(same []broughtMethod) {
	if own, ok := c.k.Method(same[0].name); ok && own.Declaring() == c.k.Decl() {
		return
	}
	held := same[0]
	for _, m := range same[1:] {
		switch {
		case m.look.Member() == held.look.Member() && m.visibility == held.visibility, m.look.Abstract():
		case held.look.Abstract():
			held = m
		default:
			c.breach(m.from.at, msgTraitCollision, m.from.Name(), m.look.Name(), held.from.Name(), held.look.Name(), c.k.Name())
			return
		}
	}
}

func (c *composition) members(trait usedTrait, earlier []usedTrait) {
	decl := c.k.Decl()
	for look := range trait.Members() {
		m := look.Member()
		if m.Origin() != codex.Declared {
			continue
		}
		switch kind := m.Kind(); {
		case kind == symbols.Constant:
			c.constant(trait, look, earlier)
		case decl.Kind() == symbols.Enum && kind == symbols.Property:
			c.breach(trait.at, msgTraitEnumProperty, c.k.Name(), trait.Name(), m.Name())
		case decl.Kind() == symbols.Enum && kind == symbols.Method && c.a.forbiddenMagicInEnum(m.Name()):
			c.breach(trait.at, msgTraitForbiddenMagic, c.k.Name(), trait.Name(), m.Name())
		case kind == symbols.Property && decl.Flags()&symbols.Readonly != 0 && m.Flags()&symbols.Readonly == 0:
			c.breach(trait.at, msgTraitReadonlyClass, c.k.Name(), trait.Name(), m.Name())
		}
	}
}

func (c *composition) constant(trait usedTrait, look codex.Lookup, earlier []usedTrait) {
	if own, ok := c.k.Case(look.Name()); ok && own.Declaring() == c.k.Decl() {
		c.breach(trait.at, msgTraitCase, trait.Name(), look.Name(), c.k.Name())
		return
	}
	if own, ok := c.k.Constant(look.Name()); ok && own.Declaring() == c.k.Decl() {
		if reason, differs := c.a.constantComposition(own.Member(), look.Member()); differs && c.k.Decl().Kind() == symbols.Trait {
			c.breach(trait.at, msgTraitConstant, c.k.Name(), look.Name(), trait.Name(), look.Name(), reason)
		}
		return
	}
	for _, other := range earlier {
		if held, ok := other.Constant(look.Name()); ok && held.Member() != look.Member() {
			if reason, differs := c.a.constantComposition(look.Member(), held.Member()); differs {
				c.breach(trait.at, msgTraitConstant, trait.Name(), look.Name(), other.Name(), look.Name(), reason)
			}
			return
		}
	}
}
