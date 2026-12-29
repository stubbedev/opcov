package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgAssertUnknown      = "@phpstan-%s names %s, which does not exist"
	msgAssertUnresolvable = "@phpstan-%s for %s has a type no value can have"
	msgAssertRedundant    = "@phpstan-%s for %s tells nothing new: the type is already %s"
	msgAssertImpossible   = "@phpstan-%s for %s can never hold: the type is %s"
	msgAssertProperty     = "@phpstan-assert has no effect on property %s"
	msgAssertSetHook      = "@phpstan-assert has no effect on the set hook of %s"
	msgWeakerAssert       = "%s does not narrow %s as %s, which it overrides, does"
)

var assertTagCodes = codes(InvalidDocblockTag, RedundantAssertTag, ImpossibleAssertTag)

type relation uint8

const (
	overlaps relation = iota
	includes
	excludes
)

func (a *Analyzer) relate(super, sub types.Type) relation {
	switch {
	case a.check.Contains(super, sub):
		return includes
	case a.excludes(super, a.expand(a.templateBounds(sub))):
		return excludes
	}
	return overlaps
}

func (a *Analyzer) excludes(super, sub types.Type) bool {
	return !isUnknown(sub) && !a.maybeSupertype(super, sub)
}

func (a *Analyzer) assertTags(m codex.Member, params []parameter, this types.Type, at ast.Span) {
	if m.NumAssertions() == 0 || !a.reports(assertTagCodes) {
		return
	}
	for assertion := range m.Assertions() {
		if subject, ok := assertSubject(assertion, params, this); ok {
			a.assertTag(assertion, subject, at)
		}
	}
}

func (a *Analyzer) assertedThis(k codex.Class, m codex.Member) types.Type {
	if m.NumAssertions() == 0 || m.Flags()&symbols.Static != 0 {
		return types.Type{}
	}
	return a.ownType(k, types.This)
}

func assertSubject(assertion codex.Assertion, params []parameter, this types.Type) (types.Type, bool) {
	if assertion.Target() == token.TextThis {
		return this, !this.IsNil()
	}
	for _, p := range params {
		if p.name == assertion.Target() {
			return p.typ, true
		}
	}
	return types.Type{}, false
}

func (p assertedPath) String() string {
	name := token.TextVariablePrefix + p.target
	if p.member != token.TextNone {
		name += token.TextObjectOperator + p.member
	}
	if p.call {
		name += calledSuffix
	}
	return name
}

func (a *Analyzer) assertTag(assertion codex.Assertion, held types.Type, at ast.Span) {
	tag, path := conditionalAssertTags[assertion.Kind()], pathAsserted(assertion)
	if path.member != token.TextNone {
		x := access{kind: propertyAccess, name: path.member, at: at}
		if path.call {
			x.kind = methodAccess
		}
		member, declared := a.assertedMember(held, x)
		if !declared {
			a.breach(InvalidDocblockTag, at, msgAssertUnknown, tag, path)
			return
		}
		held = a.templateBounds(member)
	}
	asserted := a.arena.Import(assertion.Type())
	if a.unresolvableType(asserted) {
		a.breach(InvalidDocblockTag, at, msgAssertUnresolvable, tag, path)
		return
	}
	if held.IsNil() {
		return
	}
	asserted, held = a.expand(asserted), a.expand(held)
	switch found := a.relate(asserted, held); {
	case found == overlaps:
	case (found == includes) == assertion.Negated():
		a.breach(ImpossibleAssertTag, at, msgAssertImpossible, tag, path, held)
	default:
		a.breach(RedundantAssertTag, at, msgAssertRedundant, tag, path, held)
	}
	if a.enabled.has(NonExistentClass) {
		a.typeClasses(subject{name: path.String()}, at, types.Type{}, asserted, InvalidDocblockTag)
	}
}

func (a *Analyzer) assertedMember(on types.Type, x access) (held types.Type, declared bool) {
	if on.Kind() != types.KindNamed {
		return types.Type{}, true
	}
	k, ok := a.classNamed(on.Class())
	if !ok {
		return types.Type{}, true
	}
	if x.kind == methodAccess {
		look, ok := k.Method(x.name)
		if !ok {
			_, magic := k.Method(token.TextCall)
			return types.Type{}, magic
		}
		return look.Type(a.arena), true
	}
	look, ok := k.Property(x.name)
	if !ok {
		_, magic := k.Method(token.TextGet)
		return types.Type{}, magic
	}
	return a.propertyType(k, look, on), true
}

func (a *Analyzer) assertsOutsideFunctions(k codex.Class, decl symbols.ClassDecl) {
	if !a.enabled.has(InvalidDocblockTag) || !a.assertsIn(decl.Span) {
		return
	}
	for _, m := range decl.Members.All() {
		property, ok := ast.As[ast.Property](m)
		if !ok || !a.assertsIn(property.Doc()) && property.Hooks().Len() == 0 {
			continue
		}
		for _, item := range property.Items().All() {
			name := subject{class: k.Name(), name: item.Var().Span().Text(a.src.Text)}
			if a.assertsIn(property.Doc()) {
				a.breach(InvalidDocblockTag, item.Var().Span(), msgAssertProperty, name)
			}
			for _, h := range property.Hooks().All() {
				if codex.IsHook(h, token.TextHookSet, a.src.Text) && a.assertsIn(h.Doc()) {
					a.breach(InvalidDocblockTag, h.Span(), msgAssertSetHook, name)
				}
			}
		}
	}
}

func (a *Analyzer) assertsIn(doc ast.Span) bool {
	return strings.Contains(doc.Text(a.src.Text), phpdoc.TextAssertTag)
}

func (a *Analyzer) overrideAsserts(o *overriding) {
	child := o.look.Member()
	if !a.enabled.has(WeakerAssertTag) || child.NumAssertions() == 0 || constructor(child) || child.Visibility() == symbols.Private {
		return
	}
	returns := a.orMixed(a.expand(o.look.Type(a.arena)))
	for _, parent := range a.overridden(o.k, o.look.Name()) {
		a.weakerAsserts(o, parent, codex.Asserts)
		if returns.Kind() != types.KindFalse {
			a.weakerAsserts(o, parent, codex.AssertsIfTrue)
		}
		if returns.Kind() != types.KindTrue {
			a.weakerAsserts(o, parent, codex.AssertsIfFalse)
		}
	}
}

type assertedPath struct {
	target, member string
	call           bool
}

func pathAsserted(assertion codex.Assertion) assertedPath {
	return assertedPath{assertion.Target(), assertion.Member(), assertion.Call()}
}

func (p assertedPath) access() access {
	x := access{kind: propertyAccess, name: p.member}
	if p.call {
		x.kind = methodAccess
	}
	return x
}

func (a *Analyzer) weakerAsserts(o *overriding, parent codex.Lookup, want codex.AssertKind) {
	for i := range parent.Member().NumAssertions() {
		assertion := parent.Member().Assertion(i)
		if _, applies := a.applying(parent.Member(), assertion, want); !applies {
			continue
		}
		path, start := pathAsserted(assertion), a.arena.Mixed(types.MixedAny)
		overriding := path
		if at, ok := paramPosition(parent.Member(), path.target); ok {
			if at >= o.look.Member().NumParams() {
				continue
			}
			overriding.target = o.look.Member().Param(at).Name()
			if path.member == token.TextNone {
				start = a.expand(a.templateBounds(a.memberParamType(parent, at)))
			}
		} else if path.target != token.TextThis {
			continue
		}
		required, _ := a.narrowedBy(parent, path, start, want)
		held, narrowed := a.narrowedBy(o.look, overriding, start, codex.Asserts)
		if want != codex.Asserts {
			branch, also := a.narrowedBy(o.look, overriding, held, want)
			held, narrowed = branch, narrowed || also
		}
		if !narrowed || !a.check.Contains(required, held) {
			a.breach(WeakerAssertTag, o.head, msgWeakerAssert, subject{class: o.k.Name(), name: o.look.Name()}, overriding, subject{class: parent.Declaring().Name(), name: parent.Name()})
			return
		}
	}
}

func (a *Analyzer) narrowedBy(look codex.Lookup, path assertedPath, from types.Type, want codex.AssertKind) (held types.Type, narrowed bool) {
	for i := range look.Member().NumAssertions() {
		assertion := look.Member().Assertion(i)
		negated, applies := a.applying(look.Member(), assertion, want)
		if !applies || pathAsserted(assertion) != path {
			continue
		}
		asserted := a.expand(a.templateBounds(look.InClass(a.arena, assertion.Type())))
		from, narrowed = a.refinedType(from, assertedRefinement(asserted, negated)), true
	}
	return from, narrowed
}
