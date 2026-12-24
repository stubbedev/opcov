package phpdoc

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

func (p *parser) noGrammar(*Tag) {}

func (p *parser) required() Type { return p.typeOf(p.typ()) }

func (p *parser) description() {
	if p.failed {
		return
	}
	switch c := p.cur(); {
	case c.kind == tokEnd:
	case c.kind == tokPipe, c.kind == tokAmp && !p.atReference(), !c.space:
		p.fail(descWhitespace)
	}
}

func (p *parser) describedType(t *Tag) {
	t.Type = p.required()
	p.description()
}

func (p *parser) requiredVariable(t *Tag) {
	if p.failed {
		return
	}
	if !p.atVariable() {
		p.fail(descVariable)
		return
	}
	t.Variable = p.advance().span
}

func (p *parser) variableTag(t *Tag) { p.requiredVariable(t) }

func (p *parser) typedVariableTag(t *Tag) {
	t.Type = p.required()
	p.requiredVariable(t)
}

func (p *parser) varTag(t *Tag) {
	if t.Type = p.required(); p.failed {
		return
	}
	if c := p.cur(); c.kind == tokVariable {
		t.Variable = p.advance().span
		p.path(t)
		return
	}
	p.description()
}

func (p *parser) path(t *Tag) {
	for {
		steps := p.pathStep()
		if steps == 0 {
			return
		}
		for range steps {
			t.Path = ast.Span{Start: t.Variable.Start, End: p.advance().span.End}
		}
	}
}

// pathStep gives how many tokens name the next property or offset of a path,
// all of them written without space between them.
func (p *parser) pathStep() int {
	next := p.peekAt(1)
	switch {
	case next.space:
		return 0
	case p.attached(tokArrow) && next.kind == tokIdent:
		return len([...]tokKind{tokArrow, tokIdent})
	case p.attached(tokLeftBracket) && (next.kind == tokString || next.kind == tokInt) && p.peekAt(2).kind == tokRightBracket && !p.peekAt(2).space:
		return len([...]tokKind{tokLeftBracket, tokString, tokRightBracket})
	}
	return 0
}

func (p *parser) paramTag(t *Tag) {
	if !p.atReference() && !p.at(tokEllipsis) && !p.atVariable() {
		if t.Type = p.required(); p.failed {
			return
		}
	}
	if p.atReference() {
		p.advance()
		t.Flags |= TagByRef
	}
	if p.accept(tokEllipsis) {
		t.Flags |= TagVariadic
	}
	p.requiredVariable(t)
}

func (p *parser) ident(t *Tag) bool {
	if !p.at(tokIdent) {
		p.fail(descName)
		return false
	}
	t.Ident = p.advance().span
	return true
}

func (p *parser) templateTag(t *Tag) {
	id := p.templateDecl()
	if p.failed {
		return
	}
	decl := p.typeOf(id)
	t.Ident, t.Bound, t.Lower, t.Default = decl.Span(), decl.Bound(), decl.Lower(), decl.Default()
	p.description()
}

func (p *parser) extendsTag(t *Tag) {
	if !p.at(tokIdent) {
		p.fail(descName)
		return
	}
	c := p.advance()
	base := p.leaf(p.nameKind(c), c)
	if !p.at(tokLess) {
		p.failWord(tokTexts[tokLess])
		return
	}
	t.Type = p.typeOf(p.generic(base))
	p.description()
}

func (p *parser) lineEnd() {
	if !p.failed && !p.at(tokEnd) {
		p.fail(descEndOfLine)
	}
}

func (p *parser) typeAliasTag(t *Tag) {
	if !p.ident(t) {
		return
	}
	if p.at(tokLess) {
		if t.Templates = p.typeOf(p.templates(0)); p.failed {
			return
		}
	}
	p.accept(tokEquals)
	t.Type = p.required()
	p.lineEnd()
}

func (p *parser) importTypeTag(t *Tag) {
	if !p.ident(t) {
		return
	}
	if !p.acceptWord(token.TextFrom) {
		p.fail(token.TextFrom)
		return
	}
	if !p.at(tokIdent) {
		p.fail(descName)
		return
	}
	from := p.advance()
	t.From = p.typeOf(p.leaf(p.nameKind(from), from))
	if p.acceptWord(token.TextAs) {
		if !p.at(tokIdent) {
			p.fail(descName)
			return
		}
		t.Alias = p.advance().span
	}
	p.lineEnd()
}

func (p *parser) assertTag(t *Tag) {
	if p.accept(tokBang) {
		t.Flags |= TagNegated
	}
	if p.accept(tokEquals) {
		t.Flags |= TagEquality
	}
	if t.Type = p.required(); p.failed {
		return
	}
	if !p.at(tokVariable) {
		p.fail(descVariable)
		return
	}
	t.Variable = p.advance().span
	if !p.accept(tokArrow) {
		return
	}
	if !p.at(tokIdent) {
		p.fail(descMember)
		return
	}
	t.Member = p.advance().span
	if p.accept(tokLeftParen) {
		if !p.expect(tokRightParen) {
			return
		}
		t.Flags |= TagMethodCall
	}
}

func (p *parser) plainName(id TypeID) bool {
	kind := p.d.nodes[id].kind
	return kind == KindName || kind == KindKeyword
}

func (p *parser) methodTag(t *Tag) {
	first := p.typ()
	if p.failed {
		return
	}
	named := first
	static := p.plainName(first) && p.d.nodes[first].span.Text(p.d.src) == token.TextStatic
	if static {
		if named = p.typ(); p.failed {
			return
		}
	}
	var ret TypeID
	switch {
	case p.at(tokIdent):
		ret, t.Ident = named, p.advance().span
		if static {
			t.Flags |= TagStatic
		}
	case p.plainName(named):
		t.Ident = p.d.nodes[named].span
		p.d.nodes[named].kind = KindNone
		if static {
			ret = first
		}
	default:
		p.fail(descMethodName)
		return
	}
	if p.at(tokLess) {
		mark, start := len(p.stack), p.advance().span.Start
		if !p.items(tokGreater, (*parser).templateDecl, 0) {
			return
		}
		t.Templates = p.typeOf(p.withList(node{kind: KindGeneric, span: p.spanFrom(start)}, mark))
	}
	if !p.expect(tokLeftParen) {
		return
	}
	mark := len(p.stack)
	if !p.items(tokRightParen, (*parser).methodParam, allowEmpty) {
		return
	}
	t.Type = p.typeOf(p.withList(node{kind: KindCallable, b: ret, span: p.spanFrom(t.Ident.Start)}, mark))
}

func (p *parser) methodParam() TypeID {
	start := p.cur().span.Start
	n := node{kind: KindParam}
	if p.at(tokIdent) || p.at(tokLeftParen) || p.at(tokQuestion) {
		if n.a = p.typ(); p.failed {
			return 0
		}
	}
	if p.atReference() {
		p.advance()
		n.flags |= flagByRef
	}
	if p.accept(tokEllipsis) {
		n.flags |= flagVariadic
	}
	if !p.atVariable() {
		p.fail(descVariable)
		return 0
	}
	n.b = p.leaf(KindVariable, p.advance())
	if p.accept(tokEquals) {
		n.flags |= flagOptional
		at := p.cur().span.Start
		if p.constExpr(); p.failed {
			return 0
		}
		if strings.EqualFold(p.spanFrom(at).Text(p.d.src), token.TextNull) {
			n.flags |= flagNullDefault
		}
	}
	n.span = p.spanFrom(start)
	return p.add(n)
}
