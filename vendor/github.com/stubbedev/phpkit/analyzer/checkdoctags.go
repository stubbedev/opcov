package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"
)

const (
	placeTraitOrInterface = "a trait or an interface"
	placeClassOrInterface = "a class or an interface"

	msgTagPlace          = "@phpstan-%s is only valid on %s, not on %s %s"
	msgTagRepeated       = "@phpstan-%s can only be used once"
	msgTagKind           = "@phpstan-%s cannot name the %s %s"
	msgTagAncestor       = "@phpstan-%s names %s, which %s %s does not directly extend or implement"
	msgStaticSelfOut     = "@phpstan-%s has no effect on the static method %s"
	msgForeignSelfOut    = "@phpstan-%s of %s is %s, which is not a %s"
	msgAssertReturn      = "@phpstan-%s needs %s to return bool, not %s"
	msgTagFinal          = "@phpstan-%s cannot name the final class %s"
	msgMixinType         = "@mixin needs an object type, not %s"
	msgShadowedTemplate  = "@template %s of %s shadows the one of class %s"
	msgAliasTemplate     = "@template %s of %s has the name of a type alias"
	msgInvokedParam      = "@%s is for a callable parameter, but $%s has the type %s"
	msgUndeterminedParam = "@template %s of %s is not used by any parameter"
)

var conditionalAssertTags = [...]phpdoc.TagKind{codex.Asserts: phpdoc.TagAssert, codex.AssertsIfTrue: phpdoc.TagAssertIfTrue, codex.AssertsIfFalse: phpdoc.TagAssertIfFalse}

func (a *Analyzer) classTags(decl codex.ClassLike) {
	if a.enabled.has(InvalidTemplateDeclaration) && decl.NumTemplates() > 0 {
		for t := range decl.Templates() {
			for alias := range decl.Aliases() {
				if alias.Name() == t.Name() {
					a.breach(InvalidTemplateDeclaration, headOf(decl), msgAliasTemplate, t.Name(), decl.Name())
				}
			}
		}
	}
	for m := range decl.Members(a) {
		if m.Kind() != symbols.Method {
			continue
		}
		at := memberHead(m)
		if m.Origin() != codex.Declared {
			at = headOf(decl)
		}
		a.memberTemplates(m, decl, at)
		a.memberTags(m, decl, at)
	}
	if !a.enabled.has(InvalidDocblockTag) {
		return
	}
	a.resolvableAncestors(decl)
	for m := range decl.Members(a) {
		at := memberHead(m)
		if m.Origin() != codex.Declared {
			at = headOf(decl)
		}
		a.resolvableMember(m, subject{class: decl.Name(), name: m.Name()}, at)
	}
	for t := range decl.Mixins() {
		a.resolvableTag(phpdoc.TagMixin, subject{name: decl.Name()}, t, headOf(decl))
		if a.allOf(a.expand(t), isScalar) {
			a.breach(InvalidDocblockTag, headOf(decl), msgMixinType, t.Describe())
		}
	}
	var seen [codex.InheritSealed + 1]int
	for h := range decl.Inherits() {
		seen[h.Kind()]++
		a.inheritTag(decl, h, seen[h.Kind()] == 1)
	}
	if seen[codex.InheritRequireExtends] > 1 && (decl.Kind() == symbols.Trait || decl.Kind() == symbols.Interface) {
		a.breach(InvalidDocblockTag, headOf(decl), msgTagRepeated, phpdoc.TagRequireExtends)
	}
}

func (a *Analyzer) ancestorTag(decl codex.ClassLike, h codex.Inherit) {
	kind := decl.Kind()
	if kind == symbols.Trait || h.NumArgs() == 0 {
		return
	}
	if _, _, anonymous := codex.ParseAnonymousClassName(decl.Name()); anonymous {
		return
	}
	extends := h.Kind() == codex.InheritExtends
	tag := phpdoc.TagImplements
	if extends {
		tag = phpdoc.TagExtends
	}
	if extends && kind == symbols.Enum || inherits(decl, h) || a.readsAsIterable(a.ancestor(h)) {
		return
	}
	a.breach(InvalidDocblockTag, headOf(decl), msgTagAncestor, tag, h.Name(), kind, decl.Name())
}

func (a *Analyzer) inheritTag(decl codex.ClassLike, h codex.Inherit, first bool) {
	kind := decl.Kind()
	tag, place, valid := phpdoc.TagSealed, placeClassOrInterface, kind == symbols.Class || kind == symbols.Interface
	switch h.Kind() {
	case codex.InheritExtends, codex.InheritImplements:
		a.ancestorTag(decl, h)
		return
	case codex.InheritSealed:
	case codex.InheritRequireExtends:
		tag, place, valid = phpdoc.TagRequireExtends, placeTraitOrInterface, kind == symbols.Trait || kind == symbols.Interface
	case codex.InheritRequireImplements:
		tag, place, valid = phpdoc.TagRequireImplements, placeTrait, kind == symbols.Trait
	default:
		return
	}
	if !valid {
		if first {
			a.breach(InvalidDocblockTag, headOf(decl), msgTagPlace, tag, place, kind, decl.Name())
		}
		return
	}
	if h.Kind() == codex.InheritSealed {
		return
	}
	known, ok := a.classNamed(h.Name())
	if !ok {
		a.report(named(NonExistentClass, headOf(decl), h.Name()))
		return
	}
	wanted := symbols.Class
	if h.Kind() == codex.InheritRequireImplements {
		wanted = symbols.Interface
	}
	switch {
	case known.Decl().Kind() != wanted:
		a.breach(InvalidDocblockTag, headOf(decl), msgTagKind, tag, known.Decl().Kind(), known.Name())
	case wanted == symbols.Class && final(known.Decl()):
		a.breach(InvalidDocblockTag, headOf(decl), msgTagFinal, tag, known.Name())
	default:
		a.classNameCase(known, h.Name(), headOf(decl))
	}
}

func (a *Analyzer) memberTags(m codex.Member, class codex.ClassLike, at ast.Span) {
	owner := subject{name: m.Name()}
	if class != (codex.ClassLike{}) {
		owner.class = class.Name()
	}
	a.selfOutTag(m, owner, at)
	a.conditionalTypes(m, owner, at)
	if !a.enabled.has(InvalidDocblockTag) {
		return
	}
	a.resolvableTag(phpdoc.TagSelfOut, owner, m.SelfOut(), at)
	a.invokedParams(m, at)
	if returns := m.Type(); a.features&FeatureCheckAssertTags == 0 || m.NumAssertions() == 0 || returns.IsNil() || a.allOf(a.expand(a.branches(returns)), isBoolean) {
		return
	}
	for i := range m.NumAssertions() {
		if tag := conditionalAssertTags[m.Assertion(i).Kind()]; tag != phpdoc.TagAssert {
			a.breach(InvalidDocblockTag, at, msgAssertReturn, tag, owner, m.Type().Describe())
			return
		}
	}
}

func (a *Analyzer) selfOutTag(m codex.Member, owner subject, at ast.Span) {
	out := m.SelfOut()
	if out.IsNil() {
		return
	}
	a.docClasses(owner, out, InvalidTraitUse, at)
	if !a.enabled.has(InvalidDocblockTag) {
		return
	}
	if m.Flags()&symbols.Static != 0 {
		a.breach(InvalidDocblockTag, at, msgStaticSelfOut, phpdoc.TagSelfOut, owner)
	}
	if t := a.expand(out); !a.check.Contains(a.arena.Class(owner.class), t) {
		a.breach(InvalidDocblockTag, at, msgForeignSelfOut, phpdoc.TagSelfOut, owner, out, owner.class)
	}
}

func (a *Analyzer) invokedParams(m codex.Member, at ast.Span) {
	for p := range m.Params() {
		native := a.expand(p.Native())
		if native.IsNil() || !a.allOf(native, isScalar) {
			continue
		}
		if !p.ClosureThis().IsNil() {
			a.breach(InvalidDocblockTag, at, msgInvokedParam, phpdoc.TagParamClosureThis, p.Name(), native.Describe())
		}
		if p.Doc()&codex.ImmediatelyInvoked != 0 && !a.anyOf(native, isString) {
			a.breach(InvalidDocblockTag, at, msgInvokedParam, phpdoc.TagParamImmediatelyInvokedCallable, p.Name(), native.Describe())
		}
		if p.Doc()&codex.LaterInvoked != 0 && !a.anyOf(native, isString) {
			a.breach(InvalidDocblockTag, at, msgInvokedParam, phpdoc.TagParamLaterInvokedCallable, p.Name(), native.Describe())
		}
	}
}

func (a *Analyzer) memberTemplates(m codex.Member, class codex.ClassLike, at ast.Span) {
	owner, inClass := subject{name: m.Name()}, class != (codex.ClassLike{})
	if inClass {
		owner.class = class.Name()
	}
	for i := range m.NumTemplates() {
		t := m.Template(i)
		if inClass && a.enabled.has(InvalidTemplateDeclaration) {
			for j := range class.NumTemplates() {
				if class.Template(j).Name() == t.Name() {
					a.breach(InvalidTemplateDeclaration, at, msgShadowedTemplate, t.Name(), owner, class.Name())
				}
			}
		}
		if m.Origin() == codex.Declared && a.enabled.has(UndeterminedTemplate) && !a.determined(m, t.Name()) && !a.determinedAbove(m, class, t.Name()) {
			a.breach(UndeterminedTemplate, at, msgUndeterminedParam, t.Name(), owner)
		}
	}
}

func (a *Analyzer) determinedAbove(m codex.Member, class codex.ClassLike, template string) bool {
	if class == (codex.ClassLike{}) {
		return false
	}
	k, known := a.classNamed(class.Name())
	if !known {
		return false
	}
	look, ok := k.Method(m.Name())
	if !ok || look.Member() != m {
		return false
	}
	for i := range m.NumParams() {
		if holdsTemplate(a.expand(a.memberParamType(look, i)), template) {
			return true
		}
	}
	return false
}

func holdsTemplate(t types.Type, template string) bool {
	found := false
	t.Walk(func(part types.Type) bool {
		found = found || part.Kind() == types.KindTemplate && part.Name() == template
		return !found
	})
	return found
}

func (a *Analyzer) determined(m codex.Member, template string) bool {
	for p := range m.Params() {
		if holdsTemplate(a.expand(p.Type()), template) {
			return true
		}
	}
	returns := m.Type()
	return a.anyOf(returns, isConditional) && holdsTemplate(returns, template)
}
