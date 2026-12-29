package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const msgInvalidReturnDeclaration = "%s declares the return type %s but returns %s"

func (a *Analyzer) returnsUndeclared(value ast.Expr, t types.Type) {
	if a.quiet > 0 || !a.enabled.has(InvalidReturnDeclaration) || !a.flow.undeclared.IsNil() || !a.declaresReturn() || !a.statesReturned(value) {
		return
	}
	declared := a.declaredReturn()
	if !a.fn.closure && strings.EqualFold(a.fn.member.Name(), token.TextToString) {
		declared = a.arena.String(0)
	}
	if a.argumentsLeftOpen(value, t) {
		return
	}
	if !boundLater(declared) && a.accepts(declared, t) != acceptsAll && (!a.returnsAsBuiltin() || a.absentOnly(declared, t)) {
		a.flow.undeclared = t
	}
}

func (a *Analyzer) argumentsLeftOpen(value ast.Expr, made types.Type) bool {
	if !a.infersAsPsalm() || value.Kind() != ast.KindNew || made.Kind() != types.KindNamed || made.Len() == 0 {
		return false
	}
	k, ok := a.classNamed(made.Class())
	return ok && a.takesOwnTemplate(k)
}

func (a *Analyzer) takesOwnTemplate(k codex.Class) bool {
	own := func(atom types.Type) bool { return isTemplate(atom) && strings.EqualFold(atom.Owner(), k.Name()) }
	for look := range k.Members() {
		m := look.Member()
		if m.Kind() != symbols.Method || look.Visibility() != symbols.Public || strings.EqualFold(look.Name(), token.TextConstructor) {
			continue
		}
		for i := range m.NumParams() {
			if mentionsAtom(look.ParamType(a.arena, i), own) {
				return true
			}
		}
	}
	return false
}

func (a *Analyzer) absentOnly(declared, t types.Type) bool {
	return a.accepts(declared, a.filter(t, isPresent)) == acceptsAll
}

func (a *Analyzer) misreturnsLater(value ast.Expr, t types.Type) {
	declared := a.declaredReturn()
	if a.quiet > 0 || !a.enabled.has(InvalidReturnDeclaration) || !a.flow.undeclared.IsNil() || !a.declaresReturn() || !boundLater(declared) || a.argumentsLeftOpen(value, t) ||
		a.fn.returns.Kind() == types.KindConditional && a.check.ContainsCovariant(declared, t) || declared.Kind() == types.KindShape || a.keepsStatic(declared, t) || a.absentOfUnbound(declared, t) {
		return
	}
	a.flow.undeclared = t
}

func (a *Analyzer) keepsStatic(declared, t types.Type) bool {
	if declared.IsUnion() {
		return a.anyOf(declared, func(atom types.Type) bool { return a.keepsStatic(atom, t) })
	}
	if declared.Kind() != types.KindNamed || t.Kind() != types.KindNamed || declared.Late() == types.Exact || t.Late() == types.Exact {
		return false
	}
	wanted, held := slices.Collect(declared.Elems()), slices.Collect(t.Elems())
	if len(wanted) != len(held) {
		return false
	}
	for i, want := range wanted {
		got := held[i]
		if a.accepts(want, got) != acceptsAll || a.cb.Variance(declared.Class(), i) == types.Invariant && !types.Equal(want, got) && !a.anyOf(want, func(atom types.Type) bool { return isUnknown(atom) || isArrayKey(atom) }) {
			return false
		}
	}
	return true
}

func (a *Analyzer) absentOfUnbound(declared, t types.Type) bool {
	return a.anyOf(declared, func(atom types.Type) bool { return isTemplate(atom) && isUnknown(atom.Bound()) }) && a.accepts(declared, a.without(t, types.KindNull)) == acceptsAll
}

func (a *Analyzer) togetherDeclared(returned []types.Type) bool {
	declared := a.declaredReturn()
	if !boundLater(declared) {
		return false
	}
	joined := a.arena.Union(returned...)
	return mentionsAtom(joined, refinesTemplate) || a.keepsStatic(declared, joined) || a.accepts(declared, joined) == acceptsAll
}

func refinesTemplate(atom types.Type) bool {
	return atom.Narrowed() || atom.Kind() == types.KindIntersection && types.HasTemplate(atom)
}

func (a *Analyzer) statesReturned(value ast.Expr) bool {
	switch value.Kind() {
	case ast.KindArray:
		return !a.anyOf(a.declaredReturn(), isCallable)
	case ast.KindTernary:
		choice := ast.Narrow[ast.Ternary](value)
		return a.statesReturned(choice.Else()) && (choice.Then().IsNil() || a.statesReturned(choice.Then()))
	}
	return true
}

func (a *Analyzer) returnsAsBuiltin() bool {
	if a.fn.closure || a.fn.class == (codex.Class{}) || !a.fn.member.DocType().IsNil() {
		return false
	}
	for ancestor := range a.fn.class.DeclaredAbove(a.fn.member.Name()) {
		if a.cb.Builtin(ancestor.File()) {
			return true
		}
	}
	return false
}

func (a *Analyzer) returnsConverted(t types.Type, at ast.Span) {
	if a.followsImplicitCalls() && !a.strictTypes && !a.fn.returns.IsNil() && !a.generator() {
		a.textRuns(a.declaredReturn(), t, at)
	}
	if a.quiet > 0 || !a.enabled.has(ImplicitStringCast) || a.strictTypes || !a.declaresReturn() || !a.anyOf(a.declaredReturn(), isPlainString) {
		return
	}
	if object, ok := a.convertedObject(a.declaredReturn(), t); ok && a.absentOnly(a.declaredReturn(), t) {
		a.flow.converted = object
	}
}

func (a *Analyzer) declaresReturn() bool {
	if a.fn.member == (codex.Member{}) && !a.fn.closure || a.fn.returns.IsNil() || a.generator() || !a.checksReturns() {
		return false
	}
	kind := a.declaredReturn().Kind()
	return kind != types.KindVoid && kind != types.KindNever && kind != types.KindMixed
}

func (a *Analyzer) returnDeclaration(returned []types.Type) {
	if !a.flow.converted.IsNil() {
		a.breach(ImplicitStringCast, a.ownReturnDeclaration(), msgImplicitStringCast, a.flow.converted)
	}
	if a.declaresCoerced(returned) {
		a.breach(MixedReturnCoercion, a.ownReturnDeclaration(), msgMixedReturnCoercion, a.declaredSubject(), a.arena.Union(returned...), a.declaredReturn())
		return
	}
	if a.flow.undeclared.IsNil() || slices.ContainsFunc(returned, holdsUnknown) || a.mayMissMixed(a.flow.undeclared) || a.togetherDeclared(returned) {
		return
	}
	a.breach(InvalidReturnDeclaration, a.ownReturnDeclaration(), msgInvalidReturnDeclaration, a.declaredSubject(), a.declaredReturn(), a.arena.Union(returned...))
}

func (a *Analyzer) arrowDeclaration(value ast.Expr, t types.Type) {
	undeclared, converted := a.flow.undeclared, a.flow.converted
	a.flow.undeclared, a.flow.converted = types.Type{}, types.Type{}
	a.returnsUndeclared(value, t)
	a.returnsConverted(t, value.Span())
	a.returnDeclaration([]types.Type{t})
	a.flow.undeclared, a.flow.converted = undeclared, converted
}

func (a *Analyzer) ownReturnDeclaration() ast.Span {
	if a.fn.closure {
		return a.fn.head.returns
	}
	return a.returnDeclarationSpan(a.fn.member)
}

func boundLater(t types.Type) bool { return types.HasTemplate(t) || mentionsStatic(t) }

func (a *Analyzer) mayMissMixed(returned types.Type) bool {
	return mayBeMixed(returned) && (a.inTraitMethod() || a.coercionOf(a.declaredReturn(), returned) != fitting)
}

func mayBeMixed(t types.Type) bool { return mentionsAtom(t, isUnknown) }

func (a *Analyzer) returnDeclarationSpan(m codex.Member) ast.Span {
	n := a.declarationOf(m)
	if doc := docOf(n); !m.DocType().IsNil() && doc != (ast.Span{}) {
		a.doc.Parse(a.src.Text, doc)
		if t, ok := codex.BestTag(&a.doc, phpdoc.TagReturn, a.src.Text, codex.AnyName); ok {
			return t.Span
		}
	}
	if returns := declaredReturn(n); !returns.IsNil() {
		return returns.Span()
	}
	return memberHead(m)
}

func docOf(n ast.Node) ast.Span {
	switch n.Kind() {
	case ast.KindMethod:
		return ast.Narrow[ast.Method](n).Doc()
	case ast.KindFunctionDecl:
		return ast.Narrow[ast.FunctionDecl](n).Doc()
	}
	return ast.Span{}
}

func (a *Analyzer) declaredSubject() subject {
	if a.fn.closure || a.fn.trait == (codex.Class{}) {
		return a.fn.subject
	}
	return subject{class: a.fn.trait.Name(), name: a.fn.subject.name}
}
