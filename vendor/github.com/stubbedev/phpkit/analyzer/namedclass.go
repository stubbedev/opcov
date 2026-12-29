package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

// returnsNamedClass tells whether each value that a body returns in place of a template T is an
// object of the class that a parameter of class-string<T> holds the name of there: T then has
// every object of that class.
func (a *Analyzer) returnsNamedClass(value ast.Expr, s *scope) bool {
	switch value.Kind() {
	case ast.KindMatch:
		return a.armsReturnNamedClass(ast.Narrow[ast.Match](value), s)
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](value)
		return !t.Then().IsNil() && a.returnsNamedClassWhere(t.Cond(), true, t.Then(), s) && a.returnsNamedClassWhere(t.Cond(), false, t.Else(), s)
	}
	t := a.expand(a.quietlyApart(value, s).typ)
	if a.accepts(a.declaredReturn(), t) == acceptsAll {
		return true
	}
	return slices.ContainsFunc(a.ownParams(), func(p parameter) bool { return a.namesClassOf(p, t, s) })
}

func (a *Analyzer) ownParams() []parameter {
	if !a.fn.inClass {
		return a.memberParams(a.fn.member)
	}
	look, ok := a.fn.class.Method(a.fn.member.Name())
	if !ok || look.Member() != a.fn.member {
		return nil
	}
	return a.lookupParams(a.fn.class, look)
}

func (a *Analyzer) armsReturnNamedClass(m ast.Match, s *scope) bool {
	subject, ok := ast.As[ast.Variable](m.Subject())
	if !ok {
		return false
	}
	held, ok := s.get(ast.VariableName(a.src.Text, subject))
	if !ok {
		return false
	}
	named, compared := true, a.arena.Never()
	for _, arm := range m.Arms().All() {
		if arm.Conds().Len() == 0 {
			continue
		}
		equal := a.comparedWith(arm, s)
		compared = a.arena.Union(compared, equal)
		named = named && a.returnsNamedClassFor(held.name, equal, arm.Body(), s)
	}
	for _, arm := range m.Arms().All() {
		if arm.Conds().Len() == 0 {
			named = named && a.returnsNamedClassFor(held.name, a.check.Subtract(a.arena, held.typ, compared, &a.cases), arm.Body(), s)
		}
	}
	return named
}

func (a *Analyzer) comparedWith(arm ast.MatchArm, s *scope) types.Type {
	compared := a.arena.Never()
	for _, cond := range arm.Conds().All() {
		compared = a.arena.Union(compared, a.quietlyApart(cond, s).typ)
	}
	return compared
}

func (a *Analyzer) returnsNamedClassFor(variable string, held types.Type, value ast.Expr, s *scope) bool {
	branch := a.clone(s)
	defer a.release(branch)
	branch.learn(branch.find(variable), documented(held))
	return a.returnsNamedClass(value, branch)
}

func (a *Analyzer) returnsNamedClassWhere(cond ast.Expr, truthy bool, value ast.Expr, s *scope) bool {
	branch := a.clone(s)
	defer a.release(branch)
	a.quiet++
	a.narrow(cond, branch, truthy)
	a.quiet--
	return a.returnsNamedClass(value, branch)
}

// namesClassOf tells whether a parameter that still holds what was passed names, whichever of its
// values it has, a class that t can be returned as.
func (a *Analyzer) namesClassOf(p parameter, t types.Type, s *scope) bool {
	if p.typ.Kind() != types.KindClassString || !isTemplate(p.typ.Of()) {
		return false
	}
	held, ok := s.get(p.name)
	if !ok || !held.bound.passed() && a.writesVariable(a.fn.body.Node(), p.name) {
		return false
	}
	return a.allOf(held.typ, func(atom types.Type) bool {
		return atom.Kind() == types.KindClassStringLit && a.accepts(a.templateHolding(a.declaredReturn(), p.typ.Of(), a.arena.Named(atom.Class(), types.Exact)), t) == acceptsAll
	})
}

func (a *Analyzer) templateHolding(t, template, by types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if !types.Equal(atom, template) {
			return types.Type{}, false
		}
		return a.arena.Union(atom, by), true
	})
}
