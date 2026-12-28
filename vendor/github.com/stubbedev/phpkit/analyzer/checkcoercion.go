package analyzer

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgMixedArgumentCoercion = "argument $%s of %s expects %s, and nothing shows that %s is one"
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

func (a *Analyzer) coercedArgument(issue Issue, arg argument, declared types.Type) {
	given := arg.typ
	if !arg.passed && !a.takenFromList(arg.value) && a.coercesUnknown(declared, given) {
		a.breach(MixedArgumentCoercion, issue.Span, msgMixedArgumentCoercion, issue.name, issue.subject, declared, given)
	}
}

func (a *Analyzer) leavesOpen(c callee, param, given types.Type) bool {
	if a.unsigned(given) && a.anyOf(param, types.Type.HasSignature) {
		return false
	}
	open := c.class == (codex.Class{}) && isTemplate(given) || a.builtin(c) && a.anyOf(param, func(t types.Type) bool { return t.Kind() == types.KindArray && t.Key().Kind() == types.KindInt })
	param.Walk(func(atom types.Type) bool {
		open = open || isTemplate(atom) && (c.class == (codex.Class{}) || !c.subject.declares(atom) && ownPart(c.receiver, c.class).Len() == 0)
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
	return a.coercionOf(a.declaredReturn(), a.arena.Union(returned...)) == coerced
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
	if a.fn.closure {
		return false
	}
	for _, calls := range [...]iter.Seq[string]{a.fn.member.CallsAnywhere(), a.fn.member.ParentCalls()} {
		for name := range calls {
			if strings.EqualFold(name, a.fn.member.Name()) {
				return true
			}
		}
	}
	return false
}

func (a *Analyzer) coercionOf(declared, given types.Type) coercion {
	if isUnknown(declared) || declared.IsNil() || a.anyOf(declared, isTemplate) {
		return fitting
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
	case isArrayKey(given) && (!a.check.Contains(declared, a.arena.Int()) || !a.check.Contains(declared, a.arena.String(0))):
		return coerced
	case (opaqueCallable(given) || plainClosure(given)) && a.anyOf(declared, types.Type.HasSignature) &&
		!a.anyOf(declared, func(d types.Type) bool { return !d.HasSignature() && a.check.Contains(d, given) }):
		return coerced
	case isArray(given):
		return a.arrayCoercion(declared, given)
	case a.accepts(declared, given) == acceptsNone || a.check.Intersect(a.arena, declared, given).Kind() == types.KindNever:
		return mismatched
	case given.Kind() == types.KindNamed:
		return a.argumentCoercion(declared, given)
	}
	return fitting
}

func (a *Analyzer) argumentCoercion(declared, given types.Type) coercion {
	for atom := range declared.Atoms() {
		if a.accepts(atom, given) != acceptsNone && !a.coercesArguments(atom, given) {
			return fitting
		}
	}
	return coerced
}

func (a *Analyzer) coercesArguments(declared, given types.Type) bool {
	if declared.Kind() != types.KindNamed || declared.Len() != given.Len() || !strings.EqualFold(declared.Class(), given.Class()) {
		return false
	}
	worst := fitting
	for i := range declared.Len() {
		if part := given.At(i); !a.anyOf(part, isArrayKey) {
			worst = max(worst, a.coercionOf(declared.At(i), part))
		}
	}
	return worst == coerced
}

func (a *Analyzer) arrayCoercion(declared, given types.Type) coercion {
	key, value := a.keyValue(given)
	value = a.filter(value, func(t types.Type) bool { return !opaqueCallable(t) })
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

func isArrayKey(t types.Type) bool { return t.Kind() == types.KindArrayKey }
