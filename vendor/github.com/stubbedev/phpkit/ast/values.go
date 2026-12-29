package ast

import (
	"iter"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

// ReturnedArray gives the array that the first return outside of any block gives, as in a
// configuration file.
func (f *File) ReturnedArray() (Array, bool) {
	for _, stmt := range f.Program().Stmts().All() {
		if ret, ok := As[Return](stmt); ok {
			return As[Array](ret.Value())
		}
	}
	return Array{}, false
}

// TopLevel gives the statements of the file and those in its namespace blocks.
func (p Program) TopLevel() iter.Seq[Stmt] {
	return func(yield func(Stmt) bool) {
		for _, s := range p.Stmts().All() {
			ns, ok := As[Namespace](s)
			if !ok || !ns.Braced() {
				if !yield(s) {
					return
				}
				continue
			}
			for _, inner := range ns.Stmts().All() {
				if !yield(inner) {
					return
				}
			}
		}
	}
}

// StringValue gives what a quoted string without variables stands for.
func StringValue(e Expr, src string) (string, bool) {
	lit, ok := As[Literal](e)
	if !ok || lit.Token() != token.ConstantString {
		return token.TextNone, false
	}
	return lexer.Unquote(lit.Span().Text(src))
}
