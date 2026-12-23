package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/phpdoc"
)

const msgUnknownTag = "%s is not a tag PHPStan knows"

func (a *Analyzer) tagNames(program ast.Program) {
	if !a.enabled.has(InvalidDocblockTag) || !phpdoc.NamesUnknownPHPStanTag(a.src.Text) {
		return
	}
	ast.Walk(program, func(n ast.Node) bool {
		if trait, ok := ast.As[ast.TraitDecl](n); ok {
			a.unknownTags(n)
			k, declared := a.declaredClass(trait.Span())
			return declared && len(a.traitUsers(k)) > 0
		}
		if documentable(n) {
			a.unknownTags(n)
		}
		return true
	})
}

func documentable(n ast.Node) bool {
	if st, ok := ast.As[ast.ExprStmt](n); ok {
		return st.Expr().Kind() == ast.KindAssign
	}
	_, statement := ast.As[ast.Stmt](n)
	_, member := ast.As[ast.Member](n)
	return statement || member || n.Kind() == ast.KindPropertyHook
}

func (a *Analyzer) unknownTags(n ast.Node) {
	at, ok := a.tree.DocBefore(n.Span().Start)
	if !ok || !strings.Contains(at.Text(a.src.Text), phpdoc.TextPHPStanTag) {
		return
	}
	a.doc.Parse(a.src.Text, at)
	for _, tag := range a.doc.Tags {
		if name := tag.Name.Text(a.src.Text); phpdoc.UnknownPHPStanTag(name) {
			a.breach(InvalidDocblockTag, tag.Span, msgUnknownTag, name)
		}
	}
}
