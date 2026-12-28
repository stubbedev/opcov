package analyzer

import (
	"strconv"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const paramWithProperties = "withProperties"

func (a *Analyzer) cloned(c ast.Clone, s *scope) types.Type {
	if c.Args().IsNil() {
		object := a.expr(c.Operand(), s)
		if !a.stopsAtUndeclared(object, c.Operand().Span(), s) {
			a.clonedObject(object, c)
		}
		a.cloneAccess(object, c.Span())
		return a.clonedAs(object)
	}
	return a.clonedCall(c.Args(), c.Span(), s)
}

func (a *Analyzer) clonedCall(passed ast.ArgList, at ast.Span, s *scope) types.Type {
	target := a.cloneCallee()
	if passed.RestPlaceholder() {
		return a.closureFrom(types.CallableOrigin{}, target.params, target.returns)
	}
	args := a.arguments(passed, s, declared{})
	defer a.dropArguments(args)
	defer a.dropBinds(len(a.keptBinds))
	a.invoke(target, args, at)
	var object types.Type
	for i, arg := range args {
		p, ok := target.paramFor(i, arg.name)
		switch {
		case !ok || arg.unpack:
			return target.returns
		case p.name == token.TextObject:
			object = arg.typ
		}
	}
	a.cloneAccess(object, at)
	for i, arg := range args {
		if p, _ := target.paramFor(i, arg.name); p.name == paramWithProperties {
			a.clonedWith(object, arg, s)
		}
	}
	return a.clonedAs(object)
}

func (a *Analyzer) cloneCallee() callee {
	object := a.arena.Object()
	return callee{
		subject: subject{name: token.TextClone},
		params: []parameter{
			{name: token.TextObject, typ: object},
			{name: paramWithProperties, typ: a.arena.Array(a.arena.ArrayKey(), a.arena.Mixed(types.MixedAny), types.MaybeEmpty), flags: symbols.Optional},
		},
		returns: object,
	}
}

func (a *Analyzer) clonedAs(object types.Type) types.Type {
	if object.IsNil() {
		return object
	}
	return a.arena.Map(a.check.Intersect(a.arena, object, a.arena.Object()), func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindNamed || atom.Late() != types.This || atom.Len() > 0 {
			return types.Type{}, false
		}
		return a.withElems(atom, func(args []types.Type) types.Type { return a.arena.Named(atom.Class(), types.Static, args...) }), true
	})
}

func (a *Analyzer) clonedObject(t types.Type, c ast.Clone) {
	if a.uncheckedMixed(t) || !a.enabled.has(InvalidClone) || !isUnknown(t) && !a.misfits(t, func(atom types.Type) bool { return a.check.Contains(a.arena.Object(), atom) }) {
		return
	}
	a.report(typed(InvalidClone, c.Span(), c.Operand().Span().Text(a.src.Text), t))
}

func (a *Analyzer) cloneAccess(object types.Type, at ast.Span) {
	if object.IsNil() || !a.reports(codes(InaccessibleMethod)) {
		return
	}
	for atom := range a.expand(object).Atoms() {
		if atom.Kind() != types.KindNamed {
			continue
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			continue
		}
		look, ok := k.Method(token.TextCloneMethod)
		if ok && !a.visible(visibilityQuery{receiver: k, owner: look.Declaring(), kind: symbols.Method, name: look.Name()}, look.Visibility()) {
			a.report(member(InaccessibleMethod, at, k.Name(), look.Name()))
		}
	}
}

func (a *Analyzer) clonedWith(object types.Type, properties argument, s *scope) {
	if properties.typ.Kind() != types.KindShape || isUnknown(object) || !a.allOf(object, isObject) {
		return
	}
	for item := range properties.typ.Elems() {
		name, ok := item.Key().StringValue()
		if !ok {
			name = strconv.FormatInt(item.Key().IntValue(), 10)
		}
		a.onObjects(object, false, properties.span, access{kind: propertyReplace, name: name, at: properties.span, value: item.Value()}, s)
	}
}

func (a *Analyzer) copiesProperty(object ast.Expr, name string, s *scope) bool {
	c, ok := ast.As[ast.Clone](object)
	if !ok || !c.Args().IsNil() {
		return false
	}
	base, ok := a.objectPath(c.Operand())
	if !ok {
		return false
	}
	held, ok := s.get(base + pathSeparator + name)
	return ok && !held.maybe
}
