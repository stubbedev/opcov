package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
)

const msgIfThisIsMismatch = "%s may only be called on %s, called on %s"

func (a *Analyzer) receiverRequired(c callee, look codex.Lookup, binds []bound, at ast.Span) {
	if !a.reports(codes(IfThisIsMismatch)) || c.receiver.IsNil() || mentionsAtom(c.receiver, literal) {
		return
	}
	required := look.IfThisIs(a.arena)
	if required.IsNil() {
		return
	}
	if required = a.expand(a.bind(required, binds, c)); a.accepts(required, c.receiver) != acceptsAll {
		a.breach(IfThisIsMismatch, at, msgIfThisIsMismatch, c.subject, required, c.receiver)
	}
}
