package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/token"
)

const (
	ownerMethod = "method"

	msgMisplacedVar = "the @var tag above a %s has no effect"
	msgUnnamedVar   = "the @var tag does not name the variable it describes"
	msgRepeatedVar  = "more than one @var tag describes the assigned variable"
)

func (a *Analyzer) misplacedVarTag(doc ast.Span, above string, at ast.Span) {
	if doc == (ast.Span{}) || !a.enabled.has(InvalidDocblockTag) || !strings.Contains(doc.Text(a.src.Text), token.TextVar) {
		return
	}
	a.doc.Parse(a.src.Text, doc)
	for range a.doc.TagsOf(phpdoc.TagVar) {
		a.breach(InvalidDocblockTag, at, msgMisplacedVar, above)
		return
	}
}

func (a *Analyzer) unnamedVarTags(st ast.Stmt) (unnamed int) {
	for t := range a.doc.TagsOf(phpdoc.TagVar) {
		if !t.Type.IsNil() && t.VariableName(a.src.Text) == token.TextNone {
			unnamed++
		}
	}
	if unnamed == 0 || !a.reports(codes(InvalidDocblockTag)) {
		return unnamed
	}
	switch bound, _ := a.boundByStatement(st); st.Kind() {
	case ast.KindConst, ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl, ast.KindFunctionDecl:
	case ast.KindExprStmt:
		e := ast.Narrow[ast.ExprStmt](st).Expr()
		switch {
		case e.Kind() == ast.KindAssign && unnamed > 1:
			a.breach(InvalidDocblockTag, st.Span(), msgRepeatedVar)
		case e.Kind() == ast.KindAssign && len(bound) != 1, e.Kind() != ast.KindAssign && (e.Kind() != ast.KindThrow || unnamed != 1):
			a.breach(InvalidDocblockTag, st.Span(), msgUnnamedVar)
		}
	case ast.KindReturn:
		if unnamed != 1 || ast.Narrow[ast.Return](st).Value().IsNil() {
			a.breach(InvalidDocblockTag, st.Span(), msgUnnamedVar)
		}
	default:
		if len(bound) != 1 {
			a.breach(InvalidDocblockTag, st.Span(), msgUnnamedVar)
		}
	}
	return unnamed
}

const msgUnnecessaryVarAnnotation = "the value of $%s already has the type %s of its @var"

func (a *Analyzer) varTagNames(st ast.Stmt, s *scope) {
	if a.unnamedVarTags(st) > 0 || !a.reports(codes(UnknownVarTagVariable)) || st.Kind() == ast.KindConst {
		return
	}
	bound, only := a.boundByStatement(st)
	for t := range a.doc.TagsOf(phpdoc.TagVar) {
		name := t.VariableName(a.src.Text)
		if t.Type.IsNil() || name == token.TextNone || slices.Contains(bound, name) || !only && a.presenceOf(name, s) != absent {
			continue
		}
		a.report(named(UnknownVarTagVariable, st.Span(), name))
	}
}

// givenByStatement names the variables whose value the statement gives them, so
// that a tag above it is not about what they held before.
func (a *Analyzer) givenByStatement(st ast.Stmt) []string {
	if loop, ok := ast.As[ast.Foreach](st); ok {
		return a.assignedNames(a.variableNames(nil, loop.Key()), loop.Value())
	}
	names, _ := a.boundByStatement(st)
	return names
}

func (a *Analyzer) boundByStatement(st ast.Stmt) (names []string, only bool) {
	switch st.Kind() {
	case ast.KindExprStmt:
		if as, ok := ast.As[ast.Assign](ast.Narrow[ast.ExprStmt](st).Expr()); ok {
			names = a.assignedNames(names, as.Target())
		}
		return names, false
	case ast.KindForeach:
		loop := ast.Narrow[ast.Foreach](st)
		names = a.variableNames(names, loop.Subject())
		names = a.variableNames(names, loop.Key())
		return a.assignedNames(names, loop.Value()), true
	case ast.KindStatic:
		for _, v := range ast.Narrow[ast.Static](st).Vars().All() {
			names = a.variableNames(names, v.Var().Expr())
		}
		return names, true
	case ast.KindGlobal:
		for _, v := range ast.Narrow[ast.Global](st).Vars().All() {
			names = a.variableNames(names, v)
		}
		return names, true
	}
	return nil, false
}

func (a *Analyzer) variableNames(names []string, e ast.Expr) []string {
	if v, ok := ast.As[ast.Variable](e); ok {
		return append(names, ast.VariableName(a.src.Text, v))
	}
	return names
}

func (a *Analyzer) assignedNames(names []string, target ast.Expr) []string {
	var items ast.Nodes[ast.ArrayItem]
	switch target.Kind() {
	case ast.KindArray:
		items = ast.Narrow[ast.Array](target).Items()
	case ast.KindList:
		items = ast.Narrow[ast.List](target).Items()
	default:
		return a.variableNames(names, target)
	}
	for _, item := range items.All() {
		names = a.assignedNames(names, item.Value())
	}
	return names
}
