package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const functionConstant = "constant"

func constantNamed(c Call) (types.Type, bool) {
	name, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	var buf [literalBuffer]string
	constants, ok := literalStrings(buf[:0], name)
	if !ok {
		return types.Type{}, false
	}
	values := make([]types.Type, len(constants))
	for i, constant := range constants {
		constant = strings.TrimPrefix(constant, token.TextNamespaceSeparator)
		if values[i], ok = c.from.constantValue(constant); !ok {
			later, exists := builtins.LaterConstant(c.from.cb.Version(), constant)
			if !exists {
				return c.Arena.UnresolvedMixed(), true
			}
			values[i], _ = c.Arena.ScalarLiteral(later)
		}
	}
	return c.Arena.Union(values...), true
}

func (a *Analyzer) constantValue(name string) (types.Type, bool) {
	class, constant, ok := strings.Cut(name, token.TextDoubleColon)
	if !ok {
		if t, ok := codex.KeywordConstant(a.arena, name); ok {
			return t, true
		}
		return a.globalConstant(name)
	}
	k, ok := a.classNamed(class)
	if !ok || strings.EqualFold(constant, token.TextClass) {
		return types.Type{}, false
	}
	a.quiet++
	defer func() { a.quiet-- }()
	return a.fetchedConstant(classTarget{class: k}, k, constant, k.Decl().Span())
}
