package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var propertyMutationCodes = codes(ReadonlyPropertyWrite, ReadonlyDocWrite, InaccessibleProperty, UnwritableProperty)

func (a *Analyzer) propertyOffsetModified(target ast.Expr, s *scope) {
	if !a.reports(propertyMutationCodes) {
		return
	}
	base := offsetBase(target)
	if !isPropertyFetch(base) {
		return
	}
	p, ok := a.accessedProperty(base, s)
	switch {
	case !ok:
		if a.holdsValue(base, s) {
			a.shapeModified(base, s)
		}
	case restrictsWrites(p.look) && a.holdsValue(base, s):
		a.modified(p, base.Span())
	}
}

func (a *Analyzer) shapeModified(e ast.Expr, s *scope) {
	fetch, ok := ast.As[ast.PropertyFetch](e)
	if !ok {
		return
	}
	name, ok := codex.MemberName(fetch.Name(), a.src.Text)
	if !ok {
		return
	}
	object := a.settledType(fetch.Object(), s)
	mark := len(a.typeBuf)
	a.typeBuf = a.receivers(object, a.typeBuf)
	a.shapeWritten(a.typeBuf[mark:], name, e.Span())
	a.typeBuf = a.typeBuf[:mark]
}

func (a *Analyzer) shapeWritten(objects []types.Type, name string, at ast.Span) {
	if slices.ContainsFunc(objects, isNull) {
		return
	}
	for _, object := range objects {
		if a.onlyShaped(object, name) {
			a.report(member(UnwritableProperty, at, object.String(), name))
			return
		}
	}
}

func (a *Analyzer) onlyShaped(object types.Type, name string) bool {
	switch object.Kind() {
	case types.KindObjectShape:
		item, ok := objectShapeItem(object, name)
		return ok && !item.Optional()
	case types.KindIntersection:
		shaped := false
		for part := range object.Elems() {
			if part.Kind() == types.KindNamed && a.mayDeclare(part, name) {
				return false
			}
			shaped = shaped || a.onlyShaped(part, name)
		}
		return shaped
	}
	return false
}

func (a *Analyzer) mayDeclare(named types.Type, name string) bool {
	k, ok := a.classNamed(named.Class())
	if !ok || k.Extends(token.TextStdClass) {
		return true
	}
	if _, magic := k.Method(token.TextSet); magic {
		return true
	}
	_, declared := k.Property(name)
	return declared
}

func restrictsWrites(look codex.Lookup) bool {
	m := look.Member()
	if m.Body()&codex.RefGetHook != 0 {
		return false
	}
	return m.Flags()&symbols.Readonly != 0 || documentedReadonly(look) || look.Restrictions()&symbols.Unwritable != 0 || m.SetVisibility() != m.Visibility()
}

func (a *Analyzer) propertyModified(e ast.Expr, s *scope) {
	if e.Kind() == ast.KindArrayDimFetch {
		a.propertyOffsetModified(e, s)
		return
	}
	if !isPropertyFetch(e) || !a.reports(propertyMutationCodes) {
		return
	}
	if p, ok := a.accessedProperty(e, s); ok {
		a.modified(p, e.Span())
		return
	}
	a.shapeModified(e, s)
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
	return propertyQuery(p.class, p.look)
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

func (a *Analyzer) holdsValue(e ast.Expr, s *scope) bool {
	t := a.settledType(e, s)
	return !t.IsNil() && a.allOf(t, func(atom types.Type) bool { return isArray(atom) || isNull(atom) || stringLike(atom) })
}
