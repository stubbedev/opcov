package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgMixedArgumentCoercion = "argument %s of %s expects %s, and nothing shows that %s is one"
	msgMixedReturnCoercion   = "%s returns %s, and nothing shows that it is the declared %s"
	msgMixedPropertyCoercion = "property $%s expects %s, and nothing shows that %s is one"
)

var coercionCodes = codes(MixedArgumentCoercion, MixedReturnCoercion, MixedPropertyCoercion)

type coercion uint8

const (
	fitting coercion = iota
	coerced
	mismatched
)

func (a *Analyzer) coercedArgument(issue Issue, expected types.Type) {
	a.breach(MixedArgumentCoercion, issue.Span, msgMixedArgumentCoercion, issue.parameter(), issue.subject, expected, issue.types[1])
}

func (a *Analyzer) coercedTo(c callee, m pairing, declared types.Type, binds []bound) types.Type {
	switch {
	case a.quiet > 0 || a.flow.mixed.lost || !a.enabled.has(MixedArgumentCoercion):
	case isUnknown(declared):
		return a.coercedToCallback(c, m, binds)
	case !m.arg.passed && a.coercesUnknown(declared, m.arg.typ) && !a.leavesOpen(c, m.param.typ, m.arg.typ) && !a.takenFromList(m.arg.value):
		return declared
	}
	return types.Type{}
}

func (a *Analyzer) coercedToCallback(c callee, m pairing, binds []bound) types.Type {
	if !m.arg.typ.HasSignature() || !m.param.typ.IsUnion() || !a.anyOf(m.param.typ, types.Type.HasSignature) {
		return types.Type{}
	}
	callback := a.bindArgument(a.filter(m.param.typ, types.Type.HasSignature), binds, c)
	if !a.anyOf(callback, func(expected types.Type) bool { return a.refusesArgument(m.arg.typ, expected) }) {
		return types.Type{}
	}
	return callback
}

func (a *Analyzer) refusesArgument(given, expected types.Type) bool {
	for i := range min(given.Len(), expected.Len()) {
		if _, refused := a.argumentCode(given.At(i).ParamType(), expected.At(i).ParamType()); refused {
			return true
		}
	}
	return false
}

func (a *Analyzer) leavesOpen(c callee, param, given types.Type) bool {
	if a.unsigned(given) && a.anyOf(param, types.Type.HasSignature) {
		return false
	}
	open := c.class == (codex.Class{}) && isTemplate(given) && !isArrayKey(given.Bound()) || a.builtin(c) && a.anyOf(param, func(t types.Type) bool { return t.Kind() == types.KindArray && t.Key().Kind() == types.KindInt })
	param.Walk(func(atom types.Type) bool {
		open = open || isTemplate(atom) && !c.constructs(atom) && (c.class == (codex.Class{}) || !c.subject.declares(atom) && ownPart(c.receiver, c.class).Len() == 0)
		return !open
	})
	return open
}

func (a *Analyzer) unsigned(given types.Type) bool {
	return a.anyOf(given, func(t types.Type) bool { return opaqueCallable(t) || plainClosure(t) })
}

func (a *Analyzer) takenFromList(value ast.Expr) bool {
	v, ok := ast.As[ast.Variable](value)
	if !ok {
		return false
	}
	name, found := ast.VariableName(a.src.Text, v), false
	ast.Walk(a.fn.body, func(n ast.Node) bool {
		if as, ok := ast.As[ast.Assign](n); ok && destructures(as.Target()) && as.Value().Kind() == ast.KindArray {
			ast.Walk(as.Target(), func(part ast.Node) bool {
				w, ok := ast.As[ast.Variable](part)
				found = found || ok && ast.VariableName(a.src.Text, w) == name
				return !found
			})
		}
		return !found && n.Span().Start < value.Span().Start
	})
	return found
}

func (a *Analyzer) coercesUnknown(declared, given types.Type) bool {
	return a.quiet == 0 && !a.flow.mixed.lost && a.reports(coercionCodes) && !isUnknown(given) && a.coercionOf(a.expand(declared), a.expand(given)) == coerced
}

func (a *Analyzer) declaresCoerced(returned []types.Type) bool {
	if a.quiet > 0 || !a.enabled.has(MixedReturnCoercion) || !a.declaresReturn() || slices.ContainsFunc(returned, holdsUnknown) || a.dependsOnItself() {
		return false
	}
	return a.coercionOf(a.declaredReturn(), a.keyedAs(a.declaredReturn(), a.arena.Union(returned...))) == coerced
}

func (a *Analyzer) keyedAs(declared, returned types.Type) types.Type {
	return a.arena.Map(returned, func(made types.Type) (types.Type, bool) {
		if !made.Instance() {
			return made, made.Kind() == types.KindNamed
		}
		return a.keyedLike(declared, made), true
	})
}

func (a *Analyzer) keyedLike(declared, made types.Type) types.Type {
	for atom := range declared.Atoms() {
		if sameGeneric(atom, made) {
			return a.withKeysOf(atom, made)
		}
	}
	return made
}

func (a *Analyzer) withKeysOf(declared, made types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range made.Len() {
		arg := made.At(i)
		if isArrayKey(arg) {
			arg = declared.At(i)
		}
		a.typeBuf = append(a.typeBuf, arg)
	}
	return a.arena.Instance(made.Class(), a.typeBuf[mark:]...)
}

func sameGeneric(x, y types.Type) bool {
	return x.Kind() == types.KindNamed && y.Kind() == types.KindNamed && x.Len() == y.Len() && strings.EqualFold(x.Class(), y.Class())
}

func holdsUnknown(t types.Type) bool {
	for atom := range t.Atoms() {
		if atom.Kind() == types.KindMixed || atom.Kind() == types.KindIntersection && mentionsAtom(atom, isUnknown) {
			return true
		}
	}
	return false
}

func (a *Analyzer) dependsOnItself() bool {
	return !a.fn.closure && a.fn.member.Body(a).CallsItself()
}

func (a *Analyzer) coercionOf(declared, given types.Type) coercion {
	if isUnknown(declared) || declared.IsNil() || a.anyOf(declared, isTemplate) && !a.unsigned(given) {
		return fitting
	}
	if given.Benevolent() && a.allOf(given, isKeyPart) && a.intOrString(given) && !a.allOf(given, func(part types.Type) bool { return a.check.Contains(declared, part) }) {
		return coerced
	}
	worst := fitting
	for atom := range given.Atoms() {
		worst = max(worst, a.partCoercion(declared, atom))
	}
	return worst
}

func (a *Analyzer) partCoercion(declared, given types.Type) coercion {
	switch {
	case isUnknown(given):
		return coerced
	case isTemplate(given) && !given.Bound().IsNil():
		return a.partCoercion(declared, given.Bound())
	case isArrayKey(given) && a.coercesKey(declared):
		return coerced
	case (opaqueCallable(given) || plainClosure(given)) && a.anyOf(declared, types.Type.HasSignature) &&
		!a.anyOf(declared, func(d types.Type) bool { return !d.HasSignature() && a.check.Contains(d, given) }):
		return coerced
	case isArray(given):
		return a.arrayCoercion(declared, given)
	case given.HasSignature() && a.anyOf(declared, types.Type.HasSignature):
		return a.returnCoercion(declared, given)
	case given.Kind() == types.KindNamed && a.anyOf(declared, func(d types.Type) bool { return a.coercesArguments(d, given) }):
		return a.argumentCoercion(declared, given)
	case a.anyOf(declared, func(d types.Type) bool { return d.Kind() == types.KindIterable }) && a.iterable(given) && !a.untoldItems(given):
		return a.arrayCoercion(declared, given)
	case a.accepts(declared, given) == acceptsNone || a.check.Disjoint(declared, given):
		return mismatched
	}
	return fitting
}

func (a *Analyzer) coercesKey(declared types.Type) bool {
	return !a.check.Contains(declared, a.arena.Int()) || !a.check.Contains(declared, a.arena.String(0))
}

func (a *Analyzer) returnCoercion(declared, given types.Type) coercion {
	best := mismatched
	for atom := range declared.Atoms() {
		switch {
		case atom.HasSignature():
			best = min(best, a.coercionOf(atom.Return(), given.Return()))
		case a.accepts(atom, given) != acceptsNone:
			return fitting
		}
	}
	return best
}

func (a *Analyzer) argumentCoercion(declared, given types.Type) coercion {
	for atom := range declared.Atoms() {
		if a.accepts(atom, given) != acceptsNone && !a.coercesArguments(atom, given) {
			return fitting
		}
	}
	return coerced
}

func (a *Analyzer) untold(named types.Type) bool {
	if named.Len() > 0 {
		return false
	}
	k, ok := a.classNamed(named.Class())
	return ok && k.Decl().NumTemplates() > 0
}

func (a *Analyzer) untoldItems(given types.Type) bool {
	if given.Kind() != types.KindNamed || a.untold(given) {
		return false
	}
	for arg := range given.Elems() {
		if isUnknown(arg) {
			return false
		}
	}
	_, value := a.keyValue(given)
	return isUnknown(value)
}

func (a *Analyzer) untoldArguments(declared, given types.Type) bool {
	if declared.Kind() != types.KindNamed || declared.Len() == 0 || !a.untold(given) {
		return false
	}
	lifted, ok := a.cb.Lift(a.arena, a.withoutTold(given), declared.Class())
	if !ok || lifted.Len() != declared.Len() {
		return false
	}
	for i := range declared.Len() {
		if a.coercionOf(declared.At(i), lifted.At(i)) == coerced {
			return true
		}
	}
	return false
}

func (a *Analyzer) withoutTold(named types.Type) types.Type {
	k, _ := a.classNamed(named.Class())
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for template := range k.Decl().Templates() {
		a.typeBuf = append(a.typeBuf, a.unconstrained(template, a.arena.UnresolvedMixed(), nil))
	}
	return a.arena.Named(named.Class(), types.Exact, a.typeBuf[mark:]...)
}

func (a *Analyzer) coercesArguments(declared, given types.Type) bool {
	if a.untoldArguments(declared, given) {
		return true
	}
	if !sameGeneric(declared, given) {
		return false
	}
	worst := fitting
	for i := range declared.Len() {
		want, got := declared.At(i), given.At(i)
		if isTemplate(want) && isTemplate(got) && !sameTemplate(want, got) {
			return false
		}
		if isTemplate(want) && !isUnknown(want.Bound()) && got.Unresolved() {
			return true
		}
		if !a.anyOf(got, isUnknown) && a.anyOf(got, func(atom types.Type) bool { return a.check.Contains(want, atom) }) {
			continue
		}
		worst = max(worst, a.coercionOf(want, got))
	}
	return worst == coerced
}

func (a *Analyzer) arrayCoercion(declared, given types.Type) coercion {
	key, value := a.keyValue(given)
	best := mismatched
	for i := range declared.NumAtoms() {
		d := declared.Atom(i)
		if isArray(d) && (d.Kind() != types.KindList || given.Kind() != types.KindArray) || d.Kind() == types.KindIterable {
			wantKey, wantValue := a.keyValue(d)
			best = min(best, max(a.coercionOf(wantKey, key), a.coercionOf(wantValue, value)))
		}
	}
	return best
}

func (a *Analyzer) intOrString(t types.Type) bool { return a.anyOf(t, isInt) && a.anyOf(t, isString) }

func (a *Analyzer) openKey(t types.Type) bool {
	return a.anyOf(t, isArrayKey) || t.Benevolent() && a.intOrString(t)
}

func isKeyPart(t types.Type) bool { return isInt(t) || isString(t) }

func isArrayKey(t types.Type) bool { return t.Kind() == types.KindArrayKey }
