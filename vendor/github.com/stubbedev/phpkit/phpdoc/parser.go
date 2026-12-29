package phpdoc

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

type parser struct {
	d       *Doc
	toks    []tok
	pos     int
	depth   int
	failed  bool
	lenient bool
	stack   []TypeID
	lower   []byte
	heading ast.Span
	globals ast.Span
}

type state struct {
	pos, depth, nodes, lists, errs, stack int
	lenient                               bool
	globals                               ast.Span
}

type sequence uint8

const (
	allowEmpty sequence = 1 << iota
	allowTrailingComma
)

func (s sequence) has(f sequence) bool { return s&f != 0 }

func lookupTag(name string) (tagName, Prefix) {
	for prefix := Psalm; prefix < numPrefixes; prefix++ {
		if rest, ok := strings.CutPrefix(name, prefixTexts[prefix]); ok {
			if tn, ok := tagNames[rest]; ok {
				return tn, prefix
			}
		}
	}
	return tagNames[name], NoPrefix
}

func (p *parser) tag(t *Tag) {
	s := scanner{src: p.d.src, at: int(t.Span.Start) + 1, end: int(t.Span.End)}
	s.ident()
	t.Name = ast.Span{Start: t.Span.Start + 1, End: uint32(s.at)}
	p.heading = t.Name
	var name tagName
	name, t.Prefix = lookupTag(t.Name.Text(p.d.src))
	t.Kind, t.Variance = name.kind, name.variance
	spec := &tagSpecs[t.Kind]
	p.toks, p.pos, p.depth, p.failed, p.stack, p.globals = p.toks[:0], 0, 0, false, p.stack[:0], ast.Span{}
	reported := spec.reported.has(t.Prefix)
	p.lenient = !reported
	for {
		next := s.next()
		p.toks = append(p.toks, next)
		if next.kind == tokEnd {
			break
		}
	}
	spec.grammar(p, t)
	switch {
	case p.failed:
		t.Flags |= TagInvalid
	case p.globals != ast.Span{}:
		t.Flags |= TagInvalid | TagMatchesGlobals
		if reported {
			p.d.Errors = append(p.d.Errors, ast.Error{Span: p.globals, Message: msgGlobalWildcard})
		}
	}
	if rest := p.toks[p.pos]; rest.kind != tokEnd {
		t.Description = ast.Span{Start: rest.span.Start, End: t.Span.End}
	}
}

func (p *parser) visible(t tok) tok {
	if t.line && p.depth == 0 {
		return tok{kind: tokEnd, span: ast.Span{Start: t.span.Start, End: t.span.Start}, space: true, line: true}
	}
	return t
}

func (p *parser) cur() tok { return p.visible(p.toks[p.pos]) }

func (p *parser) peekAt(n int) tok { return p.visible(p.toks[min(p.pos+n, len(p.toks)-1)]) }

func (p *parser) at(k tokKind) bool { return p.cur().kind == k }

func (p *parser) attached(k tokKind) bool {
	c := p.cur()
	return c.kind == k && !c.space
}

func (p *parser) advance() tok {
	t := p.cur()
	if t.kind != tokEnd {
		p.pos++
	}
	return t
}

func (p *parser) accept(k tokKind) bool {
	if !p.at(k) {
		return false
	}
	p.advance()
	return true
}

func (p *parser) exactly(w string) bool {
	c := p.cur()
	return c.kind == tokIdent && c.span.Text(p.d.src) == w
}

func (p *parser) acceptWord(w string) bool {
	if !p.exactly(w) {
		return false
	}
	p.advance()
	return true
}

func (p *parser) isThis(t tok) bool {
	return t.kind == tokVariable && strings.EqualFold(t.span.Text(p.d.src), TextThis)
}

func (p *parser) atVariable() bool {
	c := p.cur()
	return c.kind == tokVariable && !p.isThis(c)
}

func (p *parser) atReference() bool {
	if !p.at(tokAmp) {
		return false
	}
	switch next := p.peekAt(1); next.kind {
	case tokComma, tokEquals, tokRightParen, tokEllipsis:
		return true
	case tokVariable:
		return !p.isThis(next)
	}
	return false
}

func (p *parser) expect(k tokKind) bool {
	if p.accept(k) {
		return true
	}
	p.failWord(tokTexts[k])
	return false
}

func (p *parser) failWord(expected string) {
	if p.failsQuietly() {
		return
	}
	p.fail(strconv.Quote(expected))
}

func (p *parser) fail(expected string) {
	if p.failsQuietly() {
		return
	}
	found := msgEndOfTag
	if c := p.cur(); c.kind != tokEnd {
		found = strconv.Quote(c.span.Text(p.d.src))
	}
	p.report(fmt.Sprintf(msgExpected, expected, found))
}

func (p *parser) report(message string) {
	if p.failsQuietly() {
		return
	}
	p.failed = true
	p.d.Errors = append(p.d.Errors, ast.Error{Span: p.errorSpan(), Message: message})
}

func (p *parser) errorSpan() ast.Span {
	if slices.ContainsFunc(p.toks[:p.pos+1], func(t tok) bool { return t.line }) {
		return p.heading
	}
	return p.cur().span
}

func (p *parser) failsQuietly() bool {
	p.failed = p.failed || p.lenient
	return p.failed
}

func (p *parser) try() state {
	s := state{p.pos, p.depth, len(p.d.nodes), len(p.d.lists), len(p.d.Errors), len(p.stack), p.lenient, p.globals}
	p.lenient = true
	return s
}

func (p *parser) keep(s state) { p.lenient = s.lenient }

func (p *parser) restore(s state) {
	p.pos, p.depth, p.failed, p.lenient, p.globals = s.pos, s.depth, false, s.lenient, s.globals
	p.d.nodes, p.d.lists, p.d.Errors, p.stack = p.d.nodes[:s.nodes], p.d.lists[:s.lists], p.d.Errors[:s.errs], p.stack[:s.stack]
}

func (p *parser) end() uint32 { return p.toks[max(p.pos-1, 0)].span.End }

func (p *parser) spanFrom(start uint32) ast.Span { return ast.Span{Start: start, End: p.end()} }

func (p *parser) add(n node) TypeID {
	p.d.nodes = append(p.d.nodes, n)
	return TypeID(len(p.d.nodes) - 1)
}

func (p *parser) leaf(kind TypeKind, t tok) TypeID { return p.add(node{kind: kind, span: t.span}) }

func (p *parser) withList(n node, mark int) TypeID {
	items := p.stack[mark:]
	n.list, n.count = uint32(len(p.d.lists)), uint32(len(items))
	p.d.lists = append(p.d.lists, items...)
	p.stack = p.stack[:mark]
	return p.add(n)
}

func (p *parser) start(id TypeID) uint32 { return p.d.nodes[id].span.Start }

func (p *parser) typeOf(id TypeID) Type { return Type{p.d, id} }

func (p *parser) typ() TypeID {
	if p.at(tokQuestion) {
		return p.nullable()
	}
	first := p.atomic()
	if p.failed {
		return 0
	}
	return p.joined(first)
}

func (p *parser) inner() TypeID {
	switch {
	case p.at(tokQuestion):
		return p.nullable()
	case p.atVariable():
		subject := p.leaf(KindVariable, p.advance())
		if !p.exactly(wordIs) {
			p.failWord(wordIs)
			return 0
		}
		return p.conditional(subject)
	}
	t := p.atomic()
	switch {
	case p.failed:
		return 0
	case p.exactly(wordIs):
		return p.conditional(t)
	}
	return p.joined(t)
}

func (p *parser) conditional(subject TypeID) TypeID {
	p.advance()
	var flags flag
	if p.acceptWord(wordNot) {
		flags = flagNegated
	}
	target := p.typ()
	if p.failed || !p.expect(tokQuestion) {
		return 0
	}
	then := p.typ()
	if p.failed || !p.expect(tokColon) {
		return 0
	}
	els := p.inner()
	if p.failed {
		return 0
	}
	mark := len(p.stack)
	p.stack = append(p.stack, subject, target, then, els)
	return p.withList(node{kind: KindConditional, flags: flags, span: p.spanFrom(p.start(subject))}, mark)
}

func (p *parser) nullable() TypeID {
	start := p.advance().span.Start
	inner := p.atomic()
	if p.failed {
		return 0
	}
	return p.add(node{kind: KindNullable, a: inner, span: p.spanFrom(start)})
}

func (p *parser) operator() tokKind {
	switch k := p.toks[p.pos].kind; {
	case k == tokPipe:
		return k
	case k == tokAmp && !p.atReference():
		return k
	}
	return tokEnd
}

func (p *parser) joined(first TypeID) TypeID {
	op := p.operator()
	if op == tokEnd {
		return first
	}
	kind := KindUnion
	if op == tokAmp {
		kind = KindIntersection
	}
	mark := len(p.stack)
	p.stack = append(p.stack, first)
	for p.operator() == op {
		p.pos++
		next := p.atomic()
		if p.failed {
			p.stack = p.stack[:mark]
			return 0
		}
		p.stack = append(p.stack, next)
	}
	if p.operator() != tokEnd {
		p.stack = p.stack[:mark]
		p.report(msgMixedOperators)
		return 0
	}
	return p.withList(node{kind: kind, span: p.spanFrom(p.start(first))}, mark)
}

func (p *parser) atomic() TypeID {
	c := p.cur()
	switch {
	case c.kind == tokLeftParen:
		return p.parenthesized()
	case c.kind == tokIdent:
		return p.named()
	case p.isThis(c):
		p.advance()
		return p.postfix(p.leaf(KindThis, c))
	case c.kind == tokInt, c.kind == tokFloat, c.kind == tokString:
		p.advance()
		return p.postfix(p.leaf(literalKinds[c.kind], c))
	}
	p.fail(descType)
	return 0
}

var literalKinds = [...]TypeKind{tokInt: KindInt, tokFloat: KindFloat, tokString: KindString}

func (p *parser) parenthesized() TypeID {
	p.advance()
	p.depth++
	t := p.inner()
	if p.failed || !p.expect(tokRightParen) {
		return 0
	}
	p.depth--
	return p.postfix(t)
}

func (p *parser) postfix(t TypeID) TypeID {
	for !p.failed && p.at(tokLeftBracket) {
		if p.peekAt(1).kind == tokRightBracket {
			p.advance()
			p.advance()
			t = p.add(node{kind: KindArray, a: t, span: p.spanFrom(p.start(t))})
			continue
		}
		if !p.attached(tokLeftBracket) {
			return t
		}
		saved := p.try()
		p.advance()
		key := p.typ()
		if p.failed || !p.expect(tokRightBracket) {
			p.restore(saved)
			return t
		}
		p.keep(saved)
		t = p.add(node{kind: KindOffset, a: t, b: key, span: p.spanFrom(p.start(t))})
	}
	return t
}

func (p *parser) isKeyword(words map[string]struct{}, t tok) bool {
	return isWordIn(words, t.span.Text(p.d.src), &p.lower)
}

func (p *parser) nameKind(t tok) TypeKind {
	if p.isKeyword(keywords, t) {
		return KindKeyword
	}
	return KindName
}

func (p *parser) named() TypeID {
	c := p.advance()
	if p.at(tokDoubleColon) {
		return p.postfix(p.constFetch(c))
	}
	if p.attached(tokStar) && p.nameKind(c) == KindName {
		return p.postfix(p.globalConstants())
	}
	base := p.leaf(p.nameKind(c), c)
	switch {
	case p.at(tokLess):
		if p.isHTML() {
			return base
		}
		saved := p.try()
		if head := p.templates(base); !p.failed {
			if t := p.signature(head); !p.failed {
				p.keep(saved)
				return t
			}
		}
		p.restore(saved)
	case p.at(tokLeftParen):
		saved := p.try()
		if t := p.signature(base); !p.failed {
			p.keep(saved)
			return t
		}
		p.restore(saved)
		return base
	}
	return p.suffixed(base)
}

func (p *parser) suffixed(base TypeID) TypeID {
	text := p.d.nodes[base].span.Text(p.d.src)
	_, shaped := shapeKeywords[text]
	switch {
	case p.at(tokLess):
		base = p.generic(base)
	case p.attached(tokLeftBrace) && shaped:
		base = p.shape(base)
	case p.attached(tokLeftBrace) && text == token.TextObject:
		base = p.objectShape(base)
	}
	if p.failed {
		return 0
	}
	return p.postfix(base)
}

func (p *parser) isHTML() bool {
	name, closing := p.peekAt(1), p.peekAt(2)
	if name.kind != tokIdent || closing.kind != tokGreater {
		return false
	}
	rest := p.d.src[closing.span.End:p.d.Span.End]
	tag := name.span.Text(p.d.src)
	for i := strings.Index(rest, textEndTagStart); i >= 0; i = strings.Index(rest, textEndTagStart) {
		rest = rest[i+len(textEndTagStart):]
		if strings.HasPrefix(rest, tag) && strings.HasPrefix(rest[len(tag):], textEndTagEnd) {
			return true
		}
	}
	return false
}

func (p *parser) items(end tokKind, item func(*parser) TypeID, rules sequence) bool {
	mark := len(p.stack)
	if !rules.has(allowEmpty) || !p.at(end) {
		for {
			id := item(p)
			if p.failed {
				p.stack = p.stack[:mark]
				return false
			}
			p.stack = append(p.stack, id)
			if !p.accept(tokComma) || rules.has(allowTrailingComma) && p.at(end) {
				break
			}
		}
	}
	if !p.expect(end) {
		p.stack = p.stack[:mark]
		return false
	}
	return true
}

func (p *parser) bracketed(n node, end tokKind, item func(*parser) TypeID, rules sequence) TypeID {
	p.advance()
	p.depth++
	mark := len(p.stack)
	if !p.items(end, item, rules) {
		return 0
	}
	p.depth--
	n.span.End = p.end()
	return p.withList(n, mark)
}

func (p *parser) generic(base TypeID) TypeID {
	return p.bracketed(node{kind: KindGeneric, a: base, span: ast.Span{Start: p.start(base)}}, tokGreater, (*parser).genericArg, allowTrailingComma)
}

func (p *parser) templates(base TypeID) TypeID {
	start := p.cur().span.Start
	if base != 0 {
		start = p.start(base)
	}
	return p.bracketed(node{kind: KindGeneric, a: base, span: ast.Span{Start: start}}, tokGreater, (*parser).templateDecl, allowTrailingComma)
}

func (p *parser) genericArg() TypeID {
	c := p.cur()
	var variance Variance
	switch {
	case c.kind == tokStar:
		p.advance()
		return p.leaf(KindWildcard, c)
	case p.exactly(wordContravariant):
		variance = Contravariant
	case p.exactly(wordCovariant):
		variance = Covariant
	case p.declarationFollows():
		return p.boundDecl()
	default:
		return p.typ()
	}
	p.advance()
	inner := p.typ()
	if p.failed {
		return 0
	}
	return p.add(node{kind: KindVariance, variance: variance, a: inner, span: p.spanFrom(c.span.Start)})
}

func (p *parser) declarationFollows() bool {
	if !p.at(tokIdent) {
		return false
	}
	next := p.peekAt(1)
	if next.kind != tokIdent {
		return false
	}
	word := next.span.Text(p.d.src)
	return word == wordOf || word == token.TextAs
}

func (p *parser) declaration() (tok, TypeID) {
	if !p.at(tokIdent) {
		p.fail(descName)
		return tok{}, 0
	}
	name := p.advance()
	if p.acceptWord(wordOf) || p.acceptWord(token.TextAs) {
		return name, p.typ()
	}
	return name, 0
}

func (p *parser) boundDecl() TypeID {
	name, bound := p.declaration()
	if p.failed {
		return 0
	}
	return p.template(name, [templateParts]TypeID{templateBound: bound})
}

func (p *parser) templateDecl() TypeID {
	name, bound := p.declaration()
	parts := [templateParts]TypeID{templateBound: bound}
	if !p.failed && p.acceptWord(wordSuper) {
		parts[templateLower] = p.typ()
	}
	if !p.failed && p.accept(tokEquals) {
		parts[templateDefault] = p.typ()
	}
	if p.failed {
		return 0
	}
	return p.template(name, parts)
}

func (p *parser) template(name tok, parts [templateParts]TypeID) TypeID {
	mark := len(p.stack)
	p.stack = append(p.stack, parts[:]...)
	return p.withList(node{kind: KindTemplate, span: name.span}, mark)
}

func (p *parser) shape(base TypeID) TypeID {
	restArgs := (*parser).listRestArgs
	if p.d.nodes[base].span.Text(p.d.src) == token.TextArray {
		restArgs = (*parser).arrayRestArgs
	}
	p.advance()
	p.depth++
	mark := len(p.stack)
	var flags flag
	for !p.at(tokRightBrace) {
		if p.at(tokEllipsis) {
			rest := p.shapeRest(restArgs)
			if p.failed {
				p.stack = p.stack[:mark]
				return 0
			}
			p.stack = append(p.stack, rest)
			flags = flagUnsealed
			p.accept(tokComma)
			break
		}
		item := p.shapeItem()
		if p.failed {
			p.stack = p.stack[:mark]
			return 0
		}
		p.stack = append(p.stack, item)
		if !p.accept(tokComma) {
			break
		}
	}
	if !p.expect(tokRightBrace) {
		p.stack = p.stack[:mark]
		return 0
	}
	p.depth--
	return p.withList(node{kind: KindShape, flags: flags, a: base, span: p.spanFrom(p.start(base))}, mark)
}

func (p *parser) objectShape(base TypeID) TypeID {
	return p.bracketed(node{kind: KindShape, a: base, span: ast.Span{Start: p.start(base)}}, tokRightBrace, (*parser).objectShapeItem, allowEmpty|allowTrailingComma)
}

var keyKindsByTok = [...]TypeKind{tokIdent: KindKey, tokInt: KindInt, tokString: KindString}

func (p *parser) keyFollows(at int) bool {
	switch p.peekAt(at).kind {
	case tokColon:
		return true
	case tokQuestion:
		return p.peekAt(at+1).kind == tokColon
	}
	return false
}

func (p *parser) shapeItem() TypeID {
	c := p.cur()
	var n node
	switch {
	case c.kind == tokIdent && p.peekAt(1).kind == tokDoubleColon && p.peekAt(2).kind == tokIdent && p.keyFollows(3):
		n.a = p.constFetch(p.advance())
	case (c.kind == tokIdent || c.kind == tokInt || c.kind == tokString) && p.keyFollows(1):
		n.a = p.leaf(keyKindsByTok[c.kind], p.advance())
	}
	return p.shapeValue(c, n)
}

func (p *parser) objectShapeItem() TypeID {
	c := p.cur()
	if c.kind != tokIdent && c.kind != tokString {
		p.fail(descName)
		return 0
	}
	return p.shapeValue(c, node{a: p.leaf(keyKindsByTok[c.kind], p.advance())})
}

func (p *parser) shapeValue(start tok, n node) TypeID {
	if n.a != 0 {
		if p.accept(tokQuestion) {
			n.flags = flagOptional
		}
		if !p.expect(tokColon) {
			return 0
		}
	}
	n.b = p.typ()
	if p.failed {
		return 0
	}
	n.kind, n.span = KindShapeItem, p.spanFrom(start.span.Start)
	return p.add(n)
}

func (p *parser) shapeRest(args func(*parser)) TypeID {
	start := p.advance().span.Start
	mark := len(p.stack)
	if p.accept(tokLess) {
		if args(p); p.failed || !p.expect(tokGreater) {
			return 0
		}
	}
	return p.withList(node{kind: KindShapeRest, span: p.spanFrom(start)}, mark)
}

func (p *parser) listRestArgs() {
	if value := p.typ(); !p.failed {
		p.stack = append(p.stack, value)
	}
}

func (p *parser) arrayRestArgs() {
	declared := p.declarationFollows()
	var key TypeID
	if declared {
		key = p.boundDecl()
	} else {
		key = p.typ()
	}
	switch {
	case p.failed:
	case !declared && !p.at(tokComma):
		p.stack = append(p.stack, key)
	case p.expect(tokComma):
		if value := p.typ(); !p.failed {
			p.stack = append(p.stack, key, value)
		}
	}
}

func (p *parser) signature(head TypeID) TypeID {
	if !p.at(tokLeftParen) {
		p.failWord(tokTexts[tokLeftParen])
		return 0
	}
	p.advance()
	p.depth++
	mark := len(p.stack)
	if !p.items(tokRightParen, (*parser).param, allowEmpty|allowTrailingComma) {
		return 0
	}
	p.depth--
	if !p.expect(tokColon) {
		p.stack = p.stack[:mark]
		return 0
	}
	ret := p.returnType()
	if p.failed {
		p.stack = p.stack[:mark]
		return 0
	}
	return p.withList(node{kind: KindCallable, a: head, b: ret, span: p.spanFrom(p.start(head))}, mark)
}

func (p *parser) returnType() TypeID {
	c := p.cur()
	switch c.kind {
	case tokQuestion:
		return p.nullable()
	case tokIdent:
		p.advance()
		if p.at(tokDoubleColon) {
			return p.postfix(p.constFetch(c))
		}
		return p.suffixed(p.leaf(p.nameKind(c), c))
	}
	return p.atomic()
}

func (p *parser) param() TypeID {
	start := p.cur().span.Start
	n := node{kind: KindParam}
	if n.a = p.typ(); p.failed {
		return 0
	}
	if p.atReference() {
		p.advance()
		n.flags |= flagByRef
	}
	if p.accept(tokEllipsis) {
		n.flags |= flagVariadic
	}
	if p.atVariable() {
		n.b = p.leaf(KindVariable, p.advance())
	}
	if p.accept(tokEquals) {
		n.flags |= flagOptional
	}
	n.span = p.spanFrom(start)
	return p.add(n)
}

func (p *parser) constFetch(class tok) TypeID {
	classID := p.leaf(p.nameKind(class), class)
	p.advance()
	start := p.cur().span.Start
	if !p.constName() {
		return 0
	}
	name := p.add(node{kind: KindConstName, span: p.spanFrom(start)})
	return p.add(node{kind: KindConstFetch, a: classID, b: name, span: p.spanFrom(class.span.Start)})
}

func (p *parser) globalConstants() TypeID {
	p.globals = p.errorSpan()
	p.pos--
	start := p.cur().span.Start
	p.constName()
	name := p.add(node{kind: KindConstName, span: p.spanFrom(start)})
	return p.add(node{kind: KindConstFetch, b: name, span: p.spanFrom(start)})
}

func (p *parser) constName() bool {
	last := tokEnd
	for {
		c := p.cur()
		if last != tokIdent && c.kind == tokIdent {
			p.advance()
			last = tokIdent
			continue
		}
		if last != tokStar && c.kind == tokStar {
			p.advance()
			last = tokStar
			if p.cur().space {
				break
			}
			continue
		}
		break
	}
	if last == tokEnd {
		p.fail(descConstant)
		return false
	}
	return true
}

func (p *parser) constExpr() {
	c := p.cur()
	switch c.kind {
	case tokInt, tokFloat, tokString:
		p.advance()
		return
	case tokLeftBracket:
		p.advance()
		p.constArray(tokRightBracket)
		return
	case tokIdent:
		p.advance()
		switch {
		case strings.EqualFold(c.span.Text(p.d.src), token.TextArray):
			if p.expect(tokLeftParen) {
				p.constArray(tokRightParen)
			}
		case p.accept(tokDoubleColon):
			p.constName()
		}
		return
	}
	p.fail(descConstExpr)
}

func (p *parser) constArray(end tokKind) {
	if p.accept(end) {
		return
	}
	for {
		p.constExpr()
		if !p.failed && p.accept(tokDoubleArrow) {
			p.constExpr()
		}
		if p.failed || !p.accept(tokComma) || p.at(end) {
			break
		}
	}
	if !p.failed {
		p.expect(end)
	}
}
