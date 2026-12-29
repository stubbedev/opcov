package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) readLambdaDoc(doc ast.Span) lambdaHead {
	head := lambdaHead{doc: doc, templates: a.fn.templates}
	if doc == (ast.Span{}) || !a.infersAsPsalm() {
		return head
	}
	head.read = true
	a.lambdaDoc.Parse(a.src.Text, doc)
	head.templates = slices.Clip(head.templates)
	for t := range a.lambdaDoc.TagsOf(phpdoc.TagTemplate) {
		bound, _ := a.lambdaDocType(t.Bound, head.templates)
		head.templates = append(head.templates, a.arena.Template(t.Ident.Text(a.src.Text), doc.Text(a.src.Text), bound))
	}
	return head
}

func (a *Analyzer) lambdaDocType(doc phpdoc.Type, templates []types.Type) (types.Type, bool) {
	if doc.IsNil() {
		return types.Type{}, false
	}
	scope := a.docScope()
	scope.templates = templates
	t, err := a.arena.FromDoc(doc, scope)
	return t, err == nil
}

func (a *Analyzer) lambdaTag(head lambdaHead, kind phpdoc.TagKind, name string) (types.Type, ast.Span) {
	if !head.read {
		return types.Type{}, ast.Span{}
	}
	tag, ok := codex.BestTag(&a.lambdaDoc, kind, a.src.Text, name)
	if !ok {
		return types.Type{}, ast.Span{}
	}
	t, ok := a.lambdaDocType(tag.Type, head.templates)
	if !ok {
		return types.Type{}, ast.Span{}
	}
	return t, tag.Span
}

func (a *Analyzer) lambdaDocChecked(ps ast.Nodes[ast.Param], returns ast.Type, head lambdaHead) {
	if !head.read || a.quiet > 0 {
		return
	}
	lambda := subject{name: token.TextFunction}
	for _, p := range ps.All() {
		name := ast.VariableName(a.src.Text, p.Var())
		doc, at := a.lambdaTag(head, phpdoc.TagParam, name)
		native := codex.ParamNative(a.arena, a.native(p.Type()), p.Default(), a.src.Text)
		a.lambdaTagChecked(Issue{Code: MismatchingDocblockParamType, Span: at, subject: lambda, name: name, types: [2]types.Type{doc, native}})
	}
	doc, at := a.lambdaTag(head, phpdoc.TagReturn, codex.AnyName)
	a.lambdaTagChecked(Issue{Code: MismatchingDocblockReturnType, Span: at, subject: lambda, types: [2]types.Type{doc, a.native(returns)}})
}

func (a *Analyzer) lambdaTagChecked(mismatch Issue) {
	doc, native := mismatch.types[0], mismatch.types[1]
	a.docClasses(mismatch.subject, doc, InvalidTraitUse, mismatch.Span)
	if !native.IsNil() && a.beyondNative(native, doc) {
		a.report(mismatch)
	}
}
