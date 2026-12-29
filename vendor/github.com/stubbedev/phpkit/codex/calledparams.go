package codex

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// calledParams marks the callable parameters that the body does nothing with but call, so
// that they are not kept.
func (s *scanner) calledParams(params ast.Nodes[ast.Param], records []paramRecord, body ast.Block, stated StatedFlags) {
	if body.IsNil() || stated&ReadsArguments != 0 {
		return
	}
	for i, p := range params.All() {
		if p.ByRef() || p.Modifiers().Len() > 0 || !s.takesCallable(records[i]) {
			continue
		}
		uses := paramUses{src: s.src, name: ast.VariableName(s.src, p.Var())}
		if ast.Walk(body.Node(), uses.visit); uses.called > 0 && !uses.kept {
			records[i].docFlags |= OnlyCalled
		}
	}
}

func (s *scanner) takesCallable(r paramRecord) bool {
	for _, id := range [...]types.ID{r.native, r.docType} {
		for atom := range s.arena.Type(id).Atoms() {
			if atom.Kind() == types.KindCallable {
				return true
			}
		}
	}
	return false
}

type paramUses struct {
	src    string
	name   string
	called int
	kept   bool
}

func (u *paramUses) visit(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindCall:
		call := ast.Narrow[ast.Call](n)
		if fetch, ok := ast.As[ast.ConstFetch](call.Callee()); ok && listsVariables(fetch.Name().Span().Text(u.src)) {
			u.kept = true
		}
		if v, ok := ast.As[ast.Variable](call.Callee()); ok && u.names(v) && !call.Args().RestPlaceholder() {
			u.called++
			ast.Walk(call.Args().Node(), u.visit)
			return false
		}
	case ast.KindVariable:
		u.kept = u.kept || u.names(ast.Narrow[ast.Variable](n))
	case ast.KindArrowFunction, ast.KindClosure:
		ast.Walk(n, func(within ast.Node) bool {
			v, ok := ast.As[ast.Variable](within)
			u.kept = u.kept || ok && u.names(v)
			return !u.kept
		})
		return false
	case ast.KindYield, ast.KindYieldFrom, ast.KindVariableVariable, ast.KindInclude, ast.KindEval:
		u.kept = true
	}
	return !u.kept
}

func (u *paramUses) names(v ast.Variable) bool { return ast.VariableName(u.src, v) == u.name }

func listsVariables(name string) bool {
	name = strings.TrimPrefix(name, token.TextNamespaceSeparator)
	return strings.EqualFold(name, token.TextCompact) || strings.EqualFold(name, token.TextGetDefinedVars)
}
