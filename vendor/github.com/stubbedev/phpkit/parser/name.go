package parser

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

func (p *parser) identifier() ast.Identifier {
	if !isIdentifier(p.peek()) {
		p.unexpected(expectedKind(token.Identifier))
		return ast.Identifier{}
	}
	return p.identifierToken()
}

func (p *parser) identifierToken() ast.Identifier {
	t := p.next()
	return p.b.AddIdentifier(ast.IdentifierData{Span: ast.Span{Start: t.Start, End: t.End}})
}

func (p *parser) memberName() ast.Identifier {
	if !p.peek().IsSemiReserved() {
		p.unexpected(msgExpected + descName)
		return ast.Identifier{}
	}
	return p.identifierToken()
}

func (p *parser) name() ast.Name {
	n := p.nameTokens()
	if n == 0 {
		p.unexpected(msgExpected + descName)
		return ast.Name{}
	}
	return p.takeName(n)
}

func (p *parser) takeName(n int) ast.Name {
	start, kind := p.start(), p.nameKind(n)
	for range n {
		p.next()
	}
	return p.b.AddName(ast.NameData{Span: p.span(start), Token: kind})
}

func (p *parser) constFetch(start uint32) ast.Expr {
	name := p.takeName(p.nameTokens())
	return p.b.AddConstFetch(ast.ConstFetchData{Name: name, Span: p.span(start)}).Expr()
}

func (p *parser) keywordName(kind token.Kind) ast.Name {
	t := p.next()
	return p.b.AddName(ast.NameData{Span: ast.Span{Start: t.Start, End: t.End}, Token: kind})
}

func (p *parser) namespaceName() ast.Name {
	if k := p.peek(); p.version >= token.PHP80 && k != token.Identifier && k.IsSemiReserved() {
		return p.keywordName(token.Identifier)
	}
	return p.nameOf(isDeclarableName)
}

func (p *parser) keywordFetch(start uint32, kind token.Kind) ast.Expr {
	name := p.b.AddName(ast.NameData{Span: p.span(start), Token: kind})
	return p.b.AddConstFetch(ast.ConstFetchData{Name: name, Span: p.span(start)}).Expr()
}

func (p *parser) nameOf(allowed func(token.Kind) bool) ast.Name {
	if n := p.nameTokens(); n > 0 && !allowed(p.nameKind(n)) {
		p.unexpected(msgExpected + descName)
	}
	return p.name()
}

func isDeclarableName(k token.Kind) bool {
	return k == token.Identifier || k == token.NameQualified
}

func isImportableName(k token.Kind) bool {
	return k != token.NameRelative
}

func (p *parser) nameKind(n int) token.Kind {
	if p.version < token.PHP80 {
		return separateNameKind(p.peek(), n)
	}
	return p.peek()
}

func (p *parser) nameTokens() int {
	k := p.peek()
	if p.version >= token.PHP80 {
		if isName(k) {
			return 1
		}
		return 0
	}
	n := 0
	switch {
	case k == token.Identifier:
		n = 1
	case k == token.NamespaceSeparator && p.peekAt(1) == token.Identifier:
		n = 2
	case k == token.Namespace && p.peekAt(1) == token.NamespaceSeparator && p.peekAt(2) == token.Identifier:
		n = 3
	default:
		return 0
	}
	for p.peekAt(n) == token.NamespaceSeparator && p.peekAt(n+1) == token.Identifier {
		n += 2
	}
	return n
}

func separateNameKind(first token.Kind, n int) token.Kind {
	switch {
	case first == token.NamespaceSeparator:
		return token.NameFullyQualified
	case first == token.Namespace:
		return token.NameRelative
	case n > 1:
		return token.NameQualified
	}
	return token.Identifier
}

func isIdentifier(k token.Kind) bool {
	return k == token.Identifier
}

func isName(k token.Kind) bool {
	switch k {
	case token.Identifier, token.NameQualified, token.NameFullyQualified, token.NameRelative:
		return true
	}
	return false
}
