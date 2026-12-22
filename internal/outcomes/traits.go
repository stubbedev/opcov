package outcomes

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/target"
)

func (f *file) accessed(n ast.Node) (receiver, name ast.Expr) {
	switch n.Kind() {
	case ast.KindMethodCall, ast.KindStaticCall:
		receiver, name, _ = ast.MemberAccess(n)
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](n)
		receiver, name = fetch.Object(), fetch.Name()
	case ast.KindClassConstFetch:
		fetch := ast.Narrow[ast.ClassConstFetch](n)
		receiver, name = fetch.Class(), fetch.Name()
	}
	return receiver, name
}

func (f *file) scopeWord(class ast.Expr) bool {
	fetch, isName := ast.As[ast.ConstFetch](class)
	if !isName {
		return false
	}
	word := strings.ToLower(fetch.Name().Span().Text(f.source.Src))
	return word == token.TextSelf || word == token.TextStatic
}

func (f *file) traitUsers(e ast.Expr) []string {
	receiver, _ := f.accessed(e.Node())
	if receiver.IsNil() {
		return nil
	}
	class, inside := f.enclosingClass(e.Span().Start)
	if !inside || class.Kind() != symbols.Trait {
		return nil
	}
	users := f.x.Hierarchy().TraitUsers(class.Name())
	classes, _ := f.objectClasses(receiver)
	if !f.scopeWord(receiver) && !slices.ContainsFunc(classes, func(class string) bool { return slices.Contains(users, class) }) {
		return nil
	}
	return users
}

func (f *file) differsByUser(e ast.Expr, kind target.Kind) bool {
	users := f.traitUsers(e)
	if len(users) == 0 {
		return false
	}
	_, name := f.accessed(e.Node())
	hierarchy := f.x.Hierarchy()
	seen := map[string]bool{}
	for _, user := range users {
		for _, runtime := range hierarchy.Runtimes(user) {
			found, declared := hierarchy.Lookup(kind, runtime, name.Span().Text(f.source.Src))
			if !declared {
				return true
			}
			member := found.Member()
			seen[strings.Join([]string{spelled(member.Native()), spelled(member.Type()), spelled(constantValue(kind, member.Value()))}, typeUnion)] = true
		}
	}
	return len(seen) > 1
}

func constantValue(kind target.Kind, value types.Type) types.Type {
	if kind == target.Constant {
		return value
	}
	return types.Type{}
}

func spelled(t types.Type) string {
	if t.IsNil() {
		return ""
	}
	return t.String()
}
