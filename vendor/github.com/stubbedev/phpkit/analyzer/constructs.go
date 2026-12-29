package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const paramStatus = "status"

func (a *Analyzer) constructCalled(construct token.Kind, c ast.Call, s *scope) types.Type {
	if construct == token.Clone {
		return a.clonedCall(c.Args(), c.Span(), s)
	}
	target := a.exitCallee()
	if c.Args().RestPlaceholder() {
		return a.closureFrom(types.CallableOrigin{}, target.params, target.returns)
	}
	args := a.arguments(c.Args(), s, declared{construct: true})
	defer a.dropArguments(args)
	defer a.dropBinds(len(a.keptBinds))
	a.invoke(target, args, c.Span())
	return target.returns
}

func (a *Analyzer) exitCallee() callee {
	return callee{
		subject: subject{name: token.TextExit},
		params:  []parameter{{name: paramStatus, typ: a.arena.Union(a.arena.Int(), a.arena.String(0)), flags: symbols.Optional}},
		returns: a.arena.Never(),
	}
}
