package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const (
	msgLeadingMark        = "the file begins with a byte order mark, which is sent before the output"
	msgTrailingWhitespace = "the file ends with whitespace after ?>, which is sent after the output"
)

func (a *Analyzer) fileWhitespace(stmts ast.Nodes[ast.Stmt]) {
	if !a.enabled.has(FileWhitespace) || stmts.Len() == 0 {
		return
	}
	first := stmts.At(0)
	if first.Kind() == ast.KindInlineHTML && first.Span().Text(a.src.Text) == token.TextByteOrderMark {
		a.breach(FileWhitespace, first.Span(), msgLeadingMark)
	}
	a.trailingWhitespace(stmts)
}

func (a *Analyzer) trailingWhitespace(stmts ast.Nodes[ast.Stmt]) {
	for i, st := range stmts.All() {
		switch st.Kind() {
		case ast.KindNamespace:
			a.trailingWhitespace(ast.Narrow[ast.Namespace](st).Stmts())
		case ast.KindDeclare:
			if block, ok := ast.As[ast.Block](ast.Narrow[ast.Declare](st).Body()); ok {
				a.trailingWhitespace(block.Stmts())
			}
		case ast.KindInlineHTML:
			if i == stmts.Len()-1 && strings.Trim(st.Span().Text(a.src.Text), token.TextSpaces) == token.TextNone {
				a.breach(FileWhitespace, st.Span(), msgTrailingWhitespace)
			}
		}
	}
}
