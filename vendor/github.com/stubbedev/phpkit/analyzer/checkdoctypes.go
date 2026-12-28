package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgUnresolvableConstant = "the type of %s names the constant %s::%s, which does not exist"
	msgUndefinedTypeAlias   = "%s declares no type alias %s to import"
)

func (a *Analyzer) importedAliases(decl codex.ClassLike, head ast.Span) {
	if !a.reports(codes(UndefinedTypeAlias, NonExistentClass)) {
		return
	}
	for alias := range decl.Aliases() {
		if !alias.Imported() || alias.Type().Kind() != types.KindAlias {
			continue
		}
		from, ok := a.classNamed(alias.Type().Class())
		if !ok {
			a.missingImport(alias.Type().Class(), head)
		} else if !a.declaredAlias(alias.Type()) {
			a.breach(UndefinedTypeAlias, head, msgUndefinedTypeAlias, from.Name(), alias.Type().Name())
		}
	}
}

func (a *Analyzer) missingImport(class string, at ast.Span) {
	if a.enabled.has(NonExistentClass) {
		a.report(named(NonExistentClass, at, class))
	}
}

func (a *Analyzer) resolvableConstants(m codex.Member, at ast.Span) {
	if !a.enabled.has(UnresolvableConstant) || m.Origin() != codex.Declared {
		return
	}
	for p := range m.Params() {
		a.resolvableConstant(p.DocType(), p.Name(), p.Span())
	}
	a.resolvableConstant(m.DocType(), m.Name(), at)
}

func (a *Analyzer) resolvableConstant(doc types.Type, of string, at ast.Span) {
	if constant, ok := a.missingConstant(doc); ok {
		a.breach(UnresolvableConstant, at, msgUnresolvableConstant, of, constant.Class(), constant.Name())
	}
}

func (a *Analyzer) missingConstant(doc types.Type) (constant types.Type, found bool) {
	doc.Walk(func(t types.Type) bool {
		if !found && a.namesMissingConstant(t) {
			constant, found = t, true
		}
		return !found
	})
	return constant, found
}

func (a *Analyzer) namesMissingConstant(t types.Type) bool {
	if t.Kind() != types.KindClassConst || t.Class() == token.TextNone || strings.IndexByte(t.Name(), token.CharAsterisk) >= 0 {
		return false
	}
	k, ok := a.classNamed(t.Class())
	if !ok {
		return true
	}
	if t.Late() != types.Exact && !a.finalClass(k) {
		return false
	}
	_, constant := k.Constant(t.Name())
	_, enumCase := k.Case(t.Name())
	return !constant && !enumCase
}
