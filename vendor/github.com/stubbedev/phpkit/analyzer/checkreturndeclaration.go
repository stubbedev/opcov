package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const msgInvalidReturnDeclaration = "%s declares the return type %s but returns %s"

func (a *Analyzer) returnsUndeclared(value ast.Expr, t types.Type) {
	if a.quiet > 0 || !a.enabled.has(InvalidReturnDeclaration) || !a.flow.undeclared.IsNil() || !a.declaresReturn() || !a.statedElsewhere(value) {
		return
	}
	if declared := a.declaredReturn(); !boundLater(declared) && a.accepts(declared, t) != acceptsAll && !a.returnsAsBuiltin() {
		a.flow.undeclared = t
	}
}

func (a *Analyzer) returnsAsBuiltin() bool {
	if a.fn.class == (codex.Class{}) || !a.fn.member.DocType().IsNil() {
		return false
	}
	for ancestor := range a.fn.class.Ancestors() {
		if _, ok := ancestor.DeclaredMethod(a.fn.member.Name()); ok && a.cb.Builtin(ancestor.File()) {
			return true
		}
	}
	return false
}

func (a *Analyzer) returnsConverted(value ast.Expr, t types.Type) {
	if a.quiet > 0 || !a.enabled.has(ImplicitStringCast) || a.strictTypes || !a.declaresReturn() || !a.anyOf(a.declaredReturn(), isPlainString) {
		return
	}
	if object, ok := a.convertedObject(a.declaredReturn(), t); ok && a.accepts(a.declaredReturn(), a.filter(t, isPresent)) == acceptsAll && a.statedElsewhere(value) {
		a.flow.converted = object
	}
}

func (a *Analyzer) declaresReturn() bool {
	if a.fn.member == (codex.Member{}) || a.fn.returns.IsNil() || a.generator() || !a.checksReturns() {
		return false
	}
	kind := a.declaredReturn().Kind()
	return kind != types.KindVoid && kind != types.KindNever && kind != types.KindMixed
}

func (a *Analyzer) statedElsewhere(value ast.Expr) bool {
	switch value.Kind() {
	case ast.KindMethodCall:
		return a.statedElsewhere(ast.Narrow[ast.MethodCall](value).Object())
	case ast.KindPropertyFetch:
		return !a.flow.storesMixed
	case ast.KindStaticCall, ast.KindStaticPropertyFetch, ast.KindClassConstFetch, ast.KindConstFetch, ast.KindLiteral,
		ast.KindArrayDimFetch, ast.KindInclude, ast.KindUnary, ast.KindThrow, ast.KindCast:
		return true
	case ast.KindArray:
		return !a.anyOf(a.declaredReturn(), isCallable)
	case ast.KindNew:
		r, named := codex.ClassOf(ast.Narrow[ast.New](value).Class(), a.src)
		k, ok := a.classNamed(r.Name)
		return named && ok && k.Decl().NumTemplates() == 0
	case ast.KindVariable:
		return a.assignedOnce(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](value)))
	case ast.KindTernary:
		choice := ast.Narrow[ast.Ternary](value)
		return a.statedElsewhere(choice.Else()) && (choice.Then().IsNil() || a.statedElsewhere(choice.Then()))
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](value)
		return b.Op() == token.Dot || (b.Op() == token.Coalesce || arithmeticOperators[b.Op()]) && a.statedElsewhere(b.Left()) && a.statedElsewhere(b.Right())
	case ast.KindCall:
		fetch, ok := ast.As[ast.ConstFetch](ast.Narrow[ast.Call](value).Callee())
		if !ok {
			return false
		}
		fn, _, found := a.function(fetch.Name())
		return found && a.cb.Builtin(fn.File())
	}
	return false
}

func (a *Analyzer) assignedOnce(name string) bool {
	count := 0
	ast.Walk(a.declarationOf(a.fn.member), func(n ast.Node) bool {
		if assign, ok := ast.As[ast.Assign](n); ok {
			if v, ok := ast.As[ast.Variable](assign.Target()); ok && ast.VariableName(a.src.Text, v) == name {
				count++
			}
		}
		return count <= 1
	})
	return count <= 1
}

func (a *Analyzer) returnDeclaration(returned []types.Type) {
	if !a.flow.converted.IsNil() {
		a.breach(ImplicitStringCast, a.returnDeclarationSpan(a.fn.member), msgImplicitStringCast, a.flow.converted)
	}
	if a.declaresCoerced(returned) {
		a.breach(MixedReturnCoercion, a.returnDeclarationSpan(a.fn.member), msgMixedReturnCoercion, a.declaredSubject(), a.arena.Union(returned...), a.declaredReturn())
		return
	}
	if a.flow.undeclared.IsNil() || slices.ContainsFunc(returned, mayBeMixed) || slices.ContainsFunc(returned, boundLater) {
		return
	}
	a.breach(InvalidReturnDeclaration, a.returnDeclarationSpan(a.fn.member), msgInvalidReturnDeclaration, a.declaredSubject(), a.declaredReturn(), a.arena.Union(returned...))
}

func boundLater(t types.Type) bool { return types.HasTemplate(t) || mentionsStatic(t) }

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
	if a.fn.trait == (codex.Class{}) {
		return a.fn.subject
	}
	return subject{class: a.fn.trait.Name(), name: a.fn.subject.name}
}
