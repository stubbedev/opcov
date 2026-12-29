package parser

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

func lexicalError(e lexer.Error) ast.Error {
	return ast.Error{Start: e.Start, End: e.End, Message: e.Kind.Message()}
}

func (p *parser) commentError(tokens []lexer.Token) {
	e, ok := lexer.CommentError(p.src, tokens)
	switch {
	case !ok:
	case e.Kind.OnlyWarns(p.version):
		p.warnings = append(p.warnings, lexicalError(e))
	default:
		p.errors = append(p.errors, lexicalError(e))
		p.truncated = true
	}
}

func (p *parser) lexical(e lexer.Error) {
	p.errorAt(ast.Span{Start: e.Start, End: e.End}, e.Kind.Message())
}

func (p *parser) escapes(t lexer.Token) {
	if e, ok := lexer.EscapeError(t.Text(p.src), t.Start); ok {
		p.lexical(e)
	}
}

func (p *parser) unterminatedAt(span ast.Span, message string) {
	p.errorAt(span, message)
	p.truncated = true
}

func kindName(k token.Kind) string {
	switch k {
	case token.Variable:
		return descVariable
	case token.Identifier:
		return descIdentifier
	case token.NumString:
		return descNumber
	case token.EndHeredoc:
		return descEndOfHeredoc
	}
	return quoted(k.Text())
}

func quoted(text string) string {
	return string(token.CharSingleQuote) + text + string(token.CharSingleQuote)
}

var (
	expectedKinds = func() (texts [token.NumKinds]string) {
		for k := range texts {
			texts[k] = msgExpected + kindName(token.Kind(k))
		}
		return texts
	}()
	expectedModifierOrFunction = msgExpected + fmt.Sprintf(descModifierOrFunction, kindName(token.Function), kindName(token.Const))
)

func expectedKind(k token.Kind) string { return expectedKinds[k] }

func (p *parser) unexpected(detail string) {
	t := p.tok()
	span := ast.Span{Start: t.Start, End: t.End}
	if !p.reports(span) {
		return
	}
	found, quote, separator := msgEndOfFile, token.TextNone, token.TextNone
	if t.Kind != eof {
		found, quote = t.Text(p.src), string(token.CharSingleQuote)
	}
	if detail != token.TextNone {
		separator = msgDetailSeparator
	}
	p.errors = append(p.errors, ast.Error{Span: span, Message: msgSyntaxError + quote + found + quote + separator + detail})
}

// BreaksSyntax tells whether PHP refuses to parse the file for the error, rather than to
// compile it.
func BreaksSyntax(e ast.Error) bool {
	return strings.HasPrefix(e.Message, msgSyntaxError) || strings.HasPrefix(e.Message, internalErrorPrefix) || lexer.IsErrorMessage(e.Message)
}

func (p *parser) errorAt(span ast.Span, message string) {
	if p.reports(span) {
		p.errors = append(p.errors, ast.Error{Span: span, Message: message})
	}
}

func (p *parser) reports(span ast.Span) bool {
	p.errorCalls++
	n := len(p.errors)
	return (n == 0 || p.errors[n-1].Start != span.Start) && (!p.truncated || span.Start != uint32(len(p.src)))
}

func (p *parser) requires(v token.Version, start uint32, feature string) {
	if p.version < v {
		p.requiresAt(v, p.span(start), feature)
	}
}

func (p *parser) requiresAt(v token.Version, span ast.Span, feature string) {
	if p.version < v {
		p.errorAt(span, fmt.Sprintf(msgRequiresVersion, feature, v))
	}
}

func (p *parser) trailingComma(feature string) bool {
	commaStart := p.start()
	if !p.accept(token.Comma) {
		return false
	}
	if p.peek() == token.RightParen {
		p.requires(token.PHP80, commaStart, feature)
	}
	return true
}
