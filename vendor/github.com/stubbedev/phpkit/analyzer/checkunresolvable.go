package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgUnresolvableTag    = "@%s of %s has the type %s, which no value can have"
	msgStaticClosure      = "a static closure passed for $%s of %s cannot be bound to an object"
	msgUnresolvableReturn = "the return type of %s cannot be resolved for these arguments: %s has no values"
)

func (a *Analyzer) unresolvableType(t types.Type) bool {
	return !t.IsNil() && (a.contradicts(t) || a.misappliedOperator(t))
}

func (a *Analyzer) resolvableTag(tag phpdoc.TagKind, of subject, t types.Type, at ast.Span) {
	if a.unresolvableType(t) {
		a.unresolvableTag(tag, of, t, at)
	}
}

func (a *Analyzer) resolvableDeclared(tag phpdoc.TagKind, of subject, t types.Type, at ast.Span) {
	if a.unresolvableDeclared(t) {
		a.unresolvableTag(tag, of, t, at)
	}
}

func (a *Analyzer) unresolvableDeclared(t types.Type) bool {
	if !a.unresolvableType(t) {
		return false
	}
	_, missing := a.missingConstant(t)
	return !missing || !a.enabled.has(UnresolvableConstant)
}

func (a *Analyzer) unresolvableTag(tag phpdoc.TagKind, of subject, t types.Type, at ast.Span) {
	a.breach(InvalidDocblockTag, at, msgUnresolvableTag, tag, of, t.Describe())
}

func (a *Analyzer) resolvableAncestors(decl codex.ClassLike) {
	for h := range decl.Inherits() {
		for arg := range h.Args() {
			if a.unresolvableType(arg) {
				a.unresolvableTag(h.Kind().Tag(), subject{name: decl.Name()}, arg, headOf(decl))
				break
			}
		}
	}
}

func (a *Analyzer) resolvableMember(m codex.Member, of subject, at ast.Span) {
	switch {
	case m.Origin() == codex.Declared && (m.Kind() == symbols.Constant || m.Kind() == symbols.Property):
		a.resolvableDeclared(phpdoc.TagVar, of, m.DocType(), at)
	case m.Origin() == codex.Declared:
		a.resolvableDeclared(phpdoc.TagReturn, of, m.DocType(), at)
		for p := range m.Params() {
			if t := p.DocType(); a.unresolvableDeclared(t) {
				a.unresolvableTag(phpdoc.TagParam, subject{class: of.class, name: token.TextVariablePrefix + p.Name()}, t, at)
			}
		}
	case m.Kind() == symbols.Property:
		a.resolvableTag(phpdoc.TagProperty, of, m.DocType(), at)
	case m.Kind() == symbols.Method:
		a.resolvableTag(phpdoc.TagMethod, of, m.DocType(), at)
		for p := range m.Params() {
			a.resolvableTag(phpdoc.TagMethod, of, p.DocType(), at)
		}
	}
}

func (a *Analyzer) resolvableReturn(c callee, returns types.Type, binds []bound, at ast.Span) {
	if !a.enabled.has(UnresolvableReturn) || !types.HasTemplate(returns) || a.unresolvableType(c.returns) {
		return
	}
	found := false
	returns.Walk(func(t types.Type) bool {
		if !found && t.Kind() == types.KindIntersection && types.HasTemplate(t) && !holdsStandIn(t) {
			if bound := a.expand(a.bind(t, binds, c)); bound.Kind() == types.KindNever || !types.HasTemplate(bound) && a.contradicts(bound) {
				found = true
				a.breach(UnresolvableReturn, at, msgUnresolvableReturn, c.subject, t.Describe())
			}
		}
		return !found
	})
}
