package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"
)

var propertyMutationCodes = codes(ReadonlyPropertyWrite, ReadonlyDocWrite, InaccessibleProperty, UnwritableProperty)

func (a *Analyzer) propertyOffsetModified(target ast.Expr, s *scope) {
	if !a.reports(propertyMutationCodes) {
		return
	}
	base := target
	for d, ok := ast.As[ast.ArrayDimFetch](base); ok; d, ok = ast.As[ast.ArrayDimFetch](base) {
		base = d.Array()
	}
	if !isPropertyFetch(base) {
		return
	}
	if p, ok := a.accessedProperty(base, s); ok && restrictsWrites(p.look) && a.holdsArray(base, s) {
		a.modified(p, base.Span())
	}
}

func restrictsWrites(look codex.Lookup) bool {
	m := look.Member()
	if m.Body()&codex.RefGetHook != 0 {
		return false
	}
	return m.Flags()&symbols.Readonly != 0 || documentedReadonly(look) || look.Restrictions()&symbols.Unwritable != 0 || m.SetVisibility() != m.Visibility()
}

func (a *Analyzer) propertyModified(e ast.Expr, s *scope) {
	if !isPropertyFetch(e) || !a.reports(propertyMutationCodes) {
		return
	}
	if p, ok := a.accessedProperty(e, s); ok {
		a.modified(p, e.Span())
	}
}

func (a *Analyzer) propertyReferenced(e ast.Expr, s *scope) {
	if !isPropertyFetch(e) || !a.reports(propertyMutationCodes) {
		return
	}
	p, ok := a.accessedProperty(e, s)
	switch {
	case !ok:
	case e.Kind() != ast.KindPropertyFetch || !readonlyMember(p.look):
		a.referenceModifies(p, e.Span())
	case !a.visible(p.query(), p.look.Visibility()) || a.propertyWritable(p.class, p.look, e.Span()):
		a.report(member(readonlyCode(p.look), e.Span(), p.look.Declaring().Name(), p.look.Name()))
	}
}

func (a *Analyzer) referenceModifies(p fetchedProperty, at ast.Span) {
	if p.look.Member().Body()&codex.HookedProperty == 0 && !a.anyOf(a.expand(a.propertyType(p.class, p.look, p.receiver)), isObject) {
		a.modified(p, at)
	}
}

func (a *Analyzer) modified(p fetchedProperty, at ast.Span) {
	if !a.visible(p.query(), p.look.Visibility()) {
		return
	}
	if a.propertyWritable(p.class, p.look, at) {
		a.readonlyWrite(p.class, p.look, p.receiver, at)
	}
}

func (p fetchedProperty) query() visibilityQuery {
	return visibilityQuery{receiver: p.class, owner: p.look.Declaring(), kind: symbols.Property, name: p.look.Name()}
}

func (a *Analyzer) accessedProperty(e ast.Expr, s *scope) (fetchedProperty, bool) {
	defer a.unrecorded()()
	p, ok := a.fetchedProperty(e, s)
	return p, ok && p.look.Member().Origin() == codex.Declared
}

func (a *Analyzer) settledType(e ast.Expr, s *scope) types.Type {
	defer a.unrecorded()()
	return a.expr(e, s)
}

func (a *Analyzer) holdsArray(e ast.Expr, s *scope) bool {
	t := a.settledType(e, s)
	return !t.IsNil() && a.allOf(t, func(atom types.Type) bool { return isArray(atom) || isNull(atom) })
}
