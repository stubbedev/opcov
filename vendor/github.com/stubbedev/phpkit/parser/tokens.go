package parser

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

func (p *parser) attachDocs(pending int, next uint32) int {
	docs := p.b.Docs()
	for ; pending < len(docs); pending++ {
		docs[pending].Next = next
	}
	return pending
}

type reader struct {
	p       *parser
	pending int
	shebang uint32
}

func (r *reader) read(toks []lexer.Token) {
	p := r.p
	for _, tok := range toks {
		tok, ok := afterShebang(tok, r.shebang)
		if !ok {
			continue
		}
		switch tok.Kind {
		case token.OpenTag, token.Whitespace, token.Comment:
		case token.DocComment:
			p.b.AddDoc(ast.DocComment{Doc: ast.Span{Start: tok.Start, End: tok.End}})
		case token.BadCharacter:
			if lexer.InvalidCharacter.OnlyWarns(p.version) && tok.End-tok.Start == 1 {
				p.warnings = append(p.warnings, lexicalError(lexer.Error{Start: tok.Start, End: tok.End, Kind: lexer.InvalidCharacter}))
				continue
			}
			r.keep(tok)
		default:
			r.keep(tok)
		}
	}
}

func (r *reader) keep(tok lexer.Token) {
	r.pending = r.p.attachDocs(r.pending, tok.Start)
	r.p.toks = append(r.p.toks, tok)
}

func afterShebang(tok lexer.Token, shebangEnd uint32) (lexer.Token, bool) {
	if tok.Start >= shebangEnd {
		return tok, true
	}
	tok.Start = shebangEnd
	return tok, tok.End > shebangEnd
}

func shebangOf(src string, toks []lexer.Token) ast.Span {
	if len(toks) == 0 || toks[0].Kind != token.InlineHTML || !strings.HasPrefix(src, token.TextShebang) {
		return ast.Span{}
	}
	end := toks[0].End
	if _, next := token.LineBreak(src[:end]); next >= 0 {
		end = uint32(next)
	}
	return ast.Span{End: end}
}

func (p *parser) peek() token.Kind {
	return p.peekAt(0)
}

func (p *parser) see(i int) {
	if i > p.horizon {
		p.horizon = i
	}
}

func (p *parser) peekAt(n int) token.Kind {
	p.see(p.pos + n)
	if p.pos+n >= len(p.toks) {
		return eof
	}
	return p.toks[p.pos+n].Kind
}

func (p *parser) tok() lexer.Token {
	if p.pos >= len(p.toks) {
		end := uint32(len(p.src))
		return lexer.Token{Kind: eof, Start: end, End: end}
	}
	return p.toks[p.pos]
}

func (p *parser) start() uint32 {
	return p.tok().Start
}

func (p *parser) doc() ast.Span {
	return p.docSince(p.pos)
}

func (p *parser) docSince(from int) ast.Span {
	if from >= len(p.toks) {
		return ast.Span{}
	}
	docs, at := p.b.Docs(), p.tok().Start
	i := p.docAt
	for i < len(docs) && docs[i].Next <= at {
		i++
	}
	for i > 0 && docs[i-1].Next > at {
		i--
	}
	p.docAt = i
	if i == 0 || docs[i-1].Next < p.toks[from].Start {
		return ast.Span{}
	}
	return docs[i-1].Doc
}

func (p *parser) next() lexer.Token {
	t := p.tok()
	if p.pos < len(p.toks) {
		p.pos++
		p.prevEnd = t.End
	}
	return t
}

func (p *parser) span(start uint32) ast.Span {
	if start > p.prevEnd {
		p.emptyAt = max(p.emptyAt, start)
		return ast.Span{Start: start, End: start}
	}
	end := max(p.emptyAt, p.prevEnd)
	return ast.Span{Start: start, End: end}
}

func (p *parser) accept(k token.Kind) bool {
	if next := p.peek(); next != k && (k != token.Semicolon || next != token.CloseTag) {
		return false
	}
	p.next()
	return true
}

func (p *parser) expect(k token.Kind) bool {
	if p.accept(k) {
		return true
	}
	p.unexpected(expectedKind(k))
	return false
}

func (p *parser) close(k token.Kind) bool {
	if p.expect(k) {
		return true
	}
	p.emptyAt = max(p.emptyAt, p.start())
	return false
}

func (p *parser) ensureProgress(before int) {
	if p.pos == before {
		p.unexpected(token.TextNone)
		p.next()
	}
}

func (p *parser) skipTo(stop func(token.Kind) bool) {
	depth := 0
	for k := p.peek(); k != eof; k = p.peek() {
		if depth == 0 && (stop(k) || p.atStatementStart()) {
			return
		}
		switch k {
		case token.LeftBrace, token.CurlyOpen, token.DollarOpenCurlyBraces:
			depth++
		case token.RightBrace:
			if depth == 0 {
				return
			}
			depth--
		}
		p.next()
	}
}

func (p *parser) atStatementStart() bool {
	if p.pos > 0 {
		switch p.toks[p.pos-1].Kind {
		case token.New:
			return false
		case token.DoubleColon:
			if !p.onLaterLine() {
				return false
			}
		}
	}
	return p.startsStatement(p.peek())
}

func (p *parser) onLaterLine() bool {
	return p.pos > 0 && p.pos < len(p.toks) && token.HasLineBreak(p.src[p.toks[p.pos-1].End:p.toks[p.pos].Start])
}

func (p *parser) closingParen(open int) int {
	if p.closers == nil {
		p.closers = matchingParens(p.toks)
	}
	closer := int(p.closers[open])
	if closer < 0 {
		p.see(len(p.toks))
	} else {
		p.see(closer)
	}
	return closer
}

func matchingParens(toks []lexer.Token) []int32 {
	closers := make([]int32, len(toks))
	var open []int32
	for i, t := range toks {
		closers[i] = -1
		switch t.Kind {
		case token.LeftParen:
			open = append(open, int32(i))
		case token.RightParen:
			if n := len(open); n > 0 {
				closers[open[n-1]] = int32(i)
				open = open[:n-1]
			}
		}
	}
	return closers
}

func (p *parser) startsStatement(k token.Kind) bool {
	switch k {
	case token.If, token.ElseIf, token.Else, token.EndIf, token.While, token.EndWhile, token.Do, token.For, token.EndFor,
		token.Foreach, token.EndForeach, token.Switch, token.Case, token.Default, token.EndSwitch, token.Break, token.Continue,
		token.Return, token.Global, token.Echo, token.Unset, token.Try, token.Catch, token.Finally, token.Goto,
		token.Declare, token.EndDeclare, token.HaltCompiler, token.Use, token.Const, token.Class,
		token.Interface, token.Trait, token.Enum, token.Abstract, token.Final, token.Public, token.Protected, token.Private,
		token.Var, token.InlineHTML, token.OpenTagWithEcho:
		return true
	case token.Function:
		return p.isFunctionDecl()
	case token.Namespace:
		return p.nameTokens() == 0
	case token.Readonly:
		return p.peekAt(1) != token.LeftParen
	}
	return false
}
