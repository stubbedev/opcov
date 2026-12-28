package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) mirrorSource(source ast.Expr, name string, held types.Type, s *scope) {
	if held.IsNil() || held.Kind() == types.KindNever || types.Truthiness(held) == types.AlwaysTruthy {
		return
	}
	for source.Kind() == ast.KindAssign {
		source = ast.Narrow[ast.Assign](source).Value()
	}
	if indexedBy(source.Span().Text(a.src.Text), name) {
		return
	}
	switch b, ok := ast.As[ast.Binary](source); {
	case ok && b.Op() == token.Coalesce:
		a.mirrorCoalesced(b, name, held, s)
	case shortCircuits(source):
		a.mirrorReached(source, name, held, s)
	case types.Truthiness(held) == types.MaybeTruthy:
		if f, ok := a.factAbout(source); ok {
			f.subject, f.typ, f.guard = name, held, held
			s.link(name, link{fact: f, mirrors: true, copies: s.holdsAs(f.variable, held) && s.holdsAs(name, held)})
		}
	}
}

func (s *scope) holdsAs(name string, held types.Type) bool {
	v, ok := s.get(name)
	return ok && !v.path && !v.maybe && !v.typ.IsNil() && types.Equal(v.typ, held)
}

func (a *Analyzer) factAbout(e ast.Expr) (fact, bool) {
	switch e.Kind() {
	case ast.KindVariable:
		return fact{variable: ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e)), narrows: true}, true
	case ast.KindPropertyFetch, ast.KindArrayDimFetch:
		if steady(e) {
			return fact{variable: a.pathKey(e), narrows: true, path: true}, true
		}
	}
	return fact{}, false
}

func (a *Analyzer) mirrorCoalesced(c ast.Binary, name string, held types.Type, s *scope) {
	left := c.Left()
	f, ok := a.factAbout(left)
	if !ok || !repeatable(c.Right()) {
		return
	}
	fallback, present := a.fallbackType(c, s), a.presentType(left, s)
	if fallback.IsNil() || present.IsNil() {
		return
	}
	f.subject = name
	if types.Truthiness(fallback) == types.AlwaysFalsy {
		f.typ, f.guard = present, a.check.Subtract(a.arena, held, fallback, &a.cases)
		a.learnLink(link{fact: f}, s)
		a.mirrorObjects(left, name, f.guard, s)
	}
	absent := a.check.Subtract(a.arena, held, present, &a.cases)
	if left.Kind() != ast.KindArrayDimFetch && types.Truthiness(absent) == types.AlwaysFalsy &&
		(absent.Kind() == types.KindFalse || types.Truthiness(present) == types.AlwaysTruthy) {
		f.typ, f.guard = a.arena.Null(), absent
		a.learnLink(link{fact: f}, s)
	}
}

func (a *Analyzer) mirrorReached(source ast.Expr, name string, held types.Type, s *scope) {
	reached := a.without(held, types.KindNull)
	if f, ok := a.factAbout(source); ok {
		f.subject, f.typ, f.guard = name, reached, reached
		a.learnLink(link{fact: f, mirrors: true}, s)
	}
	a.mirrorObjects(source, name, reached, s)
}

func (a *Analyzer) mirrorObjects(reached ast.Expr, name string, guard types.Type, s *scope) {
	for e := reached; shortCircuits(e); {
		object := inner(e)
		if f, ok := a.factAbout(object); ok && nullsafe(e) {
			f.subject, f.typ, f.guard = name, a.presentType(object, s), guard
			a.learnLink(link{fact: f}, s)
		}
		e = object
	}
}

func (a *Analyzer) presentType(e ast.Expr, s *scope) types.Type {
	t := a.quietly(e, s).typ
	if t.IsNil() {
		return t
	}
	return a.without(t, types.KindNull)
}

func (a *Analyzer) learnLink(l link, s *scope) {
	if !l.typ.IsNil() && l.typ.Kind() != types.KindNever && l.guard.Kind() != types.KindNever {
		s.link(l.subject, l)
	}
}

type mirroring struct {
	source, held types.Type
	tracked      bool
}

func (a *Analyzer) reflected(m mirroring) types.Type {
	narrowed, ok := a.mirroredTypes[m]
	if !ok {
		narrowed = a.mirrored(m.source, m.held)
		for before := m.source; m.tracked && !types.Equal(narrowed, before); {
			before, narrowed = narrowed, a.mirrored(narrowed, m.held)
		}
		a.mirroredTypes[m] = narrowed
	}
	return narrowed
}

func (a *Analyzer) mirrored(source, held types.Type) types.Type {
	truth := types.Truthiness(held)
	if truth == types.AlwaysTruthy {
		return a.refinedType(source, a.truthiness(true))
	}
	for _, falsy := range [...]types.Type{
		a.arena.Null(), a.arena.False(), a.arena.IntLit(0), a.arena.FloatLit(0), a.arena.StringLit(token.TextNone), a.arena.Shape(types.ShapeSpec{List: true}),
	} {
		without := a.check.Subtract(a.arena, source, falsy, &a.cases)
		switch {
		case types.Equal(without, source):
		case types.Equal(held, falsy):
			return falsy
		case truth == types.MaybeTruthy && !a.check.Contains(held, falsy):
			return without
		}
	}
	if truth == types.AlwaysFalsy {
		return a.refinedType(source, a.truthiness(false))
	}
	return source
}
