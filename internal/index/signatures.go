package index

import (
	"maps"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/target"
)

const (
	normalSeparator = '\x00'
	wordSeparator   = ' '
)

type MemberChange uint8

const (
	SignatureChange MemberChange = iota
	BodyChange
	FormattingChange
)

type signatureKey struct {
	kind          target.Kind
	class, member string
}

func keyOf(t target.Target) signatureKey {
	member := t.Member
	switch t.Kind {
	case target.Function, target.GlobalConstant:
		member = strings.ToLower(ShortName(member))
	case target.Method, target.Property, target.Constant:
		member = strings.ToLower(member)
	}
	return signatureKey{kind: t.Kind, class: strings.ToLower(t.Class), member: member}
}

type texts map[signatureKey]map[string]bool

func (t texts) add(key signatureKey, text string) {
	if t[key] == nil {
		t[key] = map[string]bool{}
	}
	t[key][text] = true
}

type Signatures struct {
	headers      map[string]map[string]bool
	declarations texts
	bodies       texts
}

func (s Signatures) Change(other Signatures, t target.Target) MemberChange {
	key := keyOf(t)
	mine, inMine := s.declarations[key]
	theirs, inTheirs := other.declarations[key]
	if !inMine || !inTheirs || !maps.Equal(mine, theirs) {
		return SignatureChange
	}
	if !maps.Equal(s.bodies[key], other.bodies[key]) {
		return BodyChange
	}
	return FormattingChange
}

func (x *Index) Signatures(paths []string) Signatures {
	s := Signatures{headers: map[string]map[string]bool{}, declarations: texts{}, bodies: texts{}}
	for _, path := range paths {
		if source, ok := x.Source(path); ok {
			signatureReader{source: source, signatures: s}.read()
		}
	}
	return s
}

type signatureReader struct {
	source     *Source
	signatures Signatures
}

func ShortName(name string) string {
	if _, short, ok := strings.CutLast(name, token.TextNamespaceSeparator); ok {
		return short
	}
	return name
}

func documented(doc, span ast.Span) uint32 {
	if doc.End > doc.Start && doc.Start < span.Start {
		return doc.Start
	}
	return span.Start
}

func collapsed(text string, into []byte) []byte {
	for word := range strings.FieldsSeq(text) {
		into = append(into, word...)
		into = append(into, wordSeparator)
	}
	return append(into, normalSeparator)
}

func normalized(code string) string {
	text := make([]byte, 0, len(code))
	comma := []byte{token.CharComma, normalSeparator}
	for _, tok := range lexer.LexCode(code, Version) {
		switch tok.Kind {
		case token.Whitespace, token.Comment:
		case token.DocComment:
			text = collapsed(tok.Text(code), text)
		case token.RightParen, token.RightBracket:
			if before := len(text) - len(comma); before >= 0 && string(text[before:]) == string(comma) && (before == 0 || text[before-1] == normalSeparator) {
				text = text[:before]
			}
			fallthrough
		default:
			text = append(text, tok.Text(code)...)
			text = append(text, normalSeparator)
		}
	}
	return string(text)
}

func (r signatureReader) between(start, end uint32) string { return r.source.Src[start:end] }

func (r signatureReader) declare(kind target.Kind, class string, names []string, start, end uint32) {
	text := normalized(r.between(start, end))
	for _, name := range names {
		r.signatures.declarations.add(keyOf(target.Target{Kind: kind, Class: class, Member: name}), text)
	}
}

func (r signatureReader) body(kind target.Kind, class, name string, span ast.Span) {
	r.signatures.bodies.add(keyOf(target.Target{Kind: kind, Class: class, Member: name}), normalized(span.Text(r.source.Src)))
}

func (r signatureReader) resolved(name ast.Identifier) string {
	if found, ok := r.source.Names().Lookup(name.ID()); ok {
		return found.Name
	}
	return name.Span().Text(r.source.Src)
}

func (r signatureReader) variable(v ast.Variable) string {
	return strings.TrimPrefix(v.Span().Text(r.source.Src), variableSigil)
}

func (r signatureReader) read() {
	ast.Walk(r.source.Tree().Program().Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClassDecl:
			if decl := ast.Narrow[ast.ClassDecl](n); !decl.Name().IsNil() {
				r.classLike(decl.Name(), decl.Doc(), n.Span(), decl.Members())
			}
		case ast.KindInterfaceDecl:
			decl := ast.Narrow[ast.InterfaceDecl](n)
			r.classLike(decl.Name(), decl.Doc(), n.Span(), decl.Members())
		case ast.KindTraitDecl:
			decl := ast.Narrow[ast.TraitDecl](n)
			r.classLike(decl.Name(), decl.Doc(), n.Span(), decl.Members())
		case ast.KindEnumDecl:
			decl := ast.Narrow[ast.EnumDecl](n)
			r.classLike(decl.Name(), decl.Doc(), n.Span(), decl.Members())
		case ast.KindFunctionDecl:
			function := ast.Narrow[ast.FunctionDecl](n)
			name := r.resolved(function.Name())
			r.body(target.Function, "", name, function.Body().Span())
			r.declare(target.Function, "", []string{name}, documented(function.Doc(), function.Span()), function.Body().Span().Start)
		}
		return true
	})
}

func (r signatureReader) classLike(name ast.Identifier, doc, span ast.Span, members ast.Nodes[ast.Member]) {
	class := r.resolved(name)
	named := name.Span().End
	open := named + uint32(strings.IndexByte(r.between(named, span.End), token.CharLeftBrace))
	header := map[string]bool{normalized(r.between(documented(doc, span), open)): true}
	r.signatures.headers[strings.ToLower(class)] = header
	for _, member := range members.All() {
		switch member.Kind() {
		case ast.KindTraitUse:
			header[normalized(member.Span().Text(r.source.Src))] = true
		case ast.KindMethod:
			r.method(class, ast.Narrow[ast.Method](member))
		case ast.KindProperty:
			r.property(class, ast.Narrow[ast.Property](member))
		case ast.KindClassConst:
			constant := ast.Narrow[ast.ClassConst](member)
			var names []string
			for _, item := range constant.Items().All() {
				names = append(names, item.Name().Span().Text(r.source.Src))
			}
			r.declare(target.Constant, class, names, documented(constant.Doc(), constant.Span()), constant.Span().End)
		case ast.KindEnumCase:
			enumCase := ast.Narrow[ast.EnumCase](member)
			r.declare(target.Constant, class, []string{enumCase.Name().Span().Text(r.source.Src)}, documented(enumCase.Doc(), enumCase.Span()), enumCase.Span().End)
		}
	}
}

func (r signatureReader) method(class string, method ast.Method) {
	name := method.Name().Span().Text(r.source.Src)
	end := method.Span().End
	if body := method.Body(); !body.IsNil() {
		r.body(target.Method, class, name, body.Span())
		end = body.Span().Start
	}
	if strings.EqualFold(name, token.TextConstructor) {
		for _, param := range method.Params().All() {
			if param.Modifiers().Len() > 0 {
				r.declare(target.Property, class, []string{r.variable(param.Var())}, documented(param.Doc(), param.Span()), param.Span().End)
			}
		}
	}
	r.declare(target.Method, class, []string{name}, documented(method.Doc(), method.Span()), end)
}

func (r signatureReader) property(class string, property ast.Property) {
	start, end := documented(property.Doc(), property.Span()), property.Span().End
	items := property.Items()
	if property.Hooks().Len() == 0 {
		var names []string
		for _, item := range items.All() {
			names = append(names, r.variable(item.Var()))
		}
		r.declare(target.Property, class, names, start, end)
		return
	}
	itemEnd := items.At(items.Len() - 1).Span().End
	open := itemEnd + uint32(strings.IndexByte(r.between(itemEnd, end), token.CharLeftBrace))
	name := r.variable(items.At(0).Var())
	r.body(target.Property, class, name, ast.Span{Start: open, End: end})
	r.declare(target.Property, class, []string{name}, start, open)
}
