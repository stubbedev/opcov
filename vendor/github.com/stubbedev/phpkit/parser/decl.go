package parser

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

func (p *parser) attributes() ast.Nodes[ast.AttributeGroup] {
	groups := ast.StartNodes[ast.AttributeGroup](p.b)
	for p.peek() == token.Attribute {
		groups.Add(p.attributeGroup())
	}
	return groups.Finish()
}

func (p *parser) attributeGroup() ast.AttributeGroup {
	start := p.start()
	p.next()
	attrs := ast.StartNodes[ast.Attribute](p.b)
	for {
		attrStart := p.start()
		d := ast.AttributeData{Name: p.attributeName()}
		if p.peek() == token.LeftParen {
			d.Args = p.args()
			p.attributeArgs(d.Args)
		}
		d.Span = p.span(attrStart)
		attrs.Add(p.b.AddAttribute(d))
		if !p.accept(token.Comma) || p.peek() == token.RightBracket {
			break
		}
	}
	list := attrs.Finish()
	p.expect(token.RightBracket)
	return p.b.AddAttributeGroup(ast.AttributeGroupData{Attrs: list, Span: p.span(start)})
}

func (p *parser) attributeName() ast.Name {
	if p.peek() == token.Static {
		return p.keywordName(token.Static)
	}
	n := p.name()
	p.classReferenceName(n)
	p.relativeClassName(n)
	return n
}

func isModifier(k token.Kind) bool {
	switch k {
	case token.Public, token.Protected, token.Private, token.Static, token.Abstract, token.Final, token.Readonly, token.Var,
		token.PublicSet, token.ProtectedSet, token.PrivateSet:
		return true
	}
	return false
}

func (p *parser) modifiers() ast.Nodes[ast.Modifier] {
	mods := ast.StartNodes[ast.Modifier](p.b)
	for isModifier(p.peek()) {
		mods.Add(p.modifier())
	}
	return mods.Finish()
}

func (p *parser) modifier() ast.Modifier {
	t := p.next()
	return p.b.AddModifier(ast.ModifierData{Span: ast.Span{Start: t.Start, End: t.End}, Token: t.Kind})
}

type modifierTarget uint8

const (
	onClass modifierTarget = iota
	onMethod
	onProperty
	onClassConst
	onParam
	onHook
	onTraitAlias
)

var modifierTargetNames = [...]string{
	onClass:      targetClass,
	onMethod:     targetMethod,
	onProperty:   targetProperty,
	onClassConst: targetClassConst,
	onParam:      targetParam,
	onHook:       targetHook,
	onTraitAlias: targetTraitAlias,
}

func isAccess(k token.Kind) bool {
	return k == token.Public || k == token.Protected || k == token.Private
}

func isSetAccess(k token.Kind) bool {
	return k == token.PublicSet || k == token.ProtectedSet || k == token.PrivateSet
}

func (p *parser) modifierAllowed(k token.Kind, target modifierTarget) bool {
	switch target {
	case onHook:
		return k == token.Final
	case onParam:
		return isAccess(k) || isSetAccess(k) || k == token.Readonly || k == token.Final && p.version >= token.PHP85
	case onTraitAlias:
		return isAccess(k) || k == token.Final && p.version >= token.PHP83
	case onClassConst:
		return isAccess(k) || k == token.Final && p.version >= token.PHP81
	case onMethod:
		return !isSetAccess(k) && k != token.Readonly
	case onProperty:
		return p.version >= token.PHP84 || k != token.Abstract && k != token.Final
	}
	return true
}

func (p *parser) checkModifiers(mods ast.Nodes[ast.Modifier], target modifierTarget) {
	var abstract, final ast.Modifier
	for i, m := range mods.All() {
		kind := m.Token()
		if kind == token.Var {
			if target != onProperty || mods.Len() > 1 {
				p.errorAt(m.Span(), msgVarAlone)
			}
			continue
		}
		if !p.allowModifier(m, target) {
			continue
		}
		for j := range i {
			earlier := mods.At(j).Token()
			switch {
			case isAccess(kind) && isAccess(earlier), isSetAccess(kind) && isSetAccess(earlier):
				p.errorAt(m.Span(), msgMultipleAccessModifiers)
			case kind == earlier:
				p.errorAt(m.Span(), fmt.Sprintf(msgRepeatedModifier, kind.Text()))
			default:
				continue
			}
			break
		}
		switch kind {
		case token.Abstract:
			abstract = m
		case token.Final:
			final = m
		}
	}
	if !abstract.IsNil() && !final.IsNil() {
		p.errorAt(final.Span(), fmt.Sprintf(msgModifierOnAbstract, token.Final.Text(), modifierTargetNames[target]))
	}
}

func (p *parser) allowModifier(m ast.Modifier, target modifierTarget) bool {
	kind := m.Token()
	if p.modifierAllowed(kind, target) {
		return true
	}
	p.errorAt(m.Span(), fmt.Sprintf(msgModifierNotAllowed, kind.Text(), modifierTargetNames[target]))
	return false
}

func (p *parser) params() ast.Nodes[ast.Param] {
	if !p.expect(token.LeftParen) {
		return ast.Nodes[ast.Param]{}
	}
	params := ast.StartNodes[ast.Param](p.b)
	for p.peek() != token.RightParen && p.peek() != eof {
		params.Add(p.param())
		if !p.trailingComma(featureTrailingCommaParams) {
			break
		}
	}
	list := params.Finish()
	p.expect(token.RightParen)
	for i, param := range list.All() {
		if param.Variadic() && i < list.Len()-1 {
			p.errorAt(param.Span(), msgVariadicNotLast)
		}
	}
	return list
}

func (p *parser) param() ast.Param {
	start, from := p.start(), p.pos
	d := ast.ParamData{Attrs: p.attributes(), Modifiers: p.modifiers()}
	p.checkModifiers(d.Modifiers, onParam)
	if d.Modifiers.Len() > 0 {
		p.requires(token.PHP80, start, featurePromotion)
	}
	if p.startsType() {
		d.Type = p.typeDecl()
	}
	if isAmpersand(p.peek()) {
		p.next()
		d.ByRef = true
	}
	p.staticType(d.Type)
	d.Variadic = p.accept(token.Ellipsis)
	varStart := p.start()
	d.Doc = p.docSince(from)
	if p.expect(token.Variable) {
		d.Var = p.b.AddVariable(ast.VariableData{Span: p.span(varStart)})
	}
	if p.accept(token.Equals) {
		d.Default = p.expr()
		if d.Variadic {
			p.errorAt(d.Default.Span(), msgVariadicDefault)
		}
		p.constExpr(d.Default, inInitializer)
	}
	if word, ok := p.isTypeOf(d.Type, valuelessTypes[:]); ok {
		p.errorAt(d.Type.Span(), fmt.Sprintf(msgInvalidParamType, word))
	}
	if p.peek() == token.LeftBrace {
		d.Hooks = p.hooks()
	}
	d.Span = p.span(start)
	if d.Doc == (ast.Span{}) {
		d.Doc = p.doc()
	}
	return p.b.AddParam(d)
}

func (p *parser) startsType() bool {
	switch p.peek() {
	case token.Question, token.LeftParen, token.Array, token.Callable, token.Static:
		return true
	}
	return p.nameTokens() > 0
}

func (p *parser) returnType() ast.Type {
	if !p.accept(token.Colon) {
		return ast.Type{}
	}
	return p.typeDecl()
}

func (p *parser) typeDecl() ast.Type {
	start := p.start()
	if p.accept(token.Question) {
		inner := p.namedType()
		p.nullableType(inner)
		return p.b.AddNullableType(ast.NullableTypeData{Inner: inner, Span: p.span(start)}).Type()
	}
	first := p.typeAtom()
	switch grouped := first.Kind() == ast.KindIntersectionType; {
	case p.peek() == token.BitwiseOr:
		types := ast.StartNodes[ast.Type](p.b)
		types.Add(first)
		for p.accept(token.BitwiseOr) {
			types.Add(p.typeAtom())
		}
		members := types.Finish()
		p.unionMembers(members)
		union := p.b.AddUnionType(ast.UnionTypeData{Types: members, Span: p.span(start)}).Type()
		p.requires(token.PHP80, start, featureUnionTypes)
		return union
	case grouped:
		p.unexpected(expectedKind(token.BitwiseOr))
	case p.peek() == token.AmpersandNotFollowedByVarOrVararg:
		return p.intersection(first, start)
	}
	p.singleType(first)
	return first
}

func (p *parser) typeAtom() ast.Type {
	start := p.start()
	if p.accept(token.LeftParen) {
		first := p.namedType()
		types := p.intersectionTypes(first)
		p.expect(token.RightParen)
		inner := p.b.AddIntersectionType(ast.IntersectionTypeData{Types: types, Span: p.span(start)}).Type()
		p.requires(token.PHP82, start, featureDNFTypes)
		return inner
	}
	return p.namedType()
}

func (p *parser) intersection(first ast.Type, start uint32) ast.Type {
	types := p.intersectionTypes(first)
	return p.b.AddIntersectionType(ast.IntersectionTypeData{Types: types, Span: p.span(start)}).Type()
}

func (p *parser) intersectionTypes(first ast.Type) ast.Nodes[ast.Type] {
	types := ast.StartNodes[ast.Type](p.b)
	types.Add(first)
	for p.accept(token.AmpersandNotFollowedByVarOrVararg) {
		types.Add(p.namedType())
	}
	members := types.Finish()
	p.intersectionMembers(members)
	return members
}

func (p *parser) namedType() ast.Type {
	start := p.start()
	var name ast.Name
	switch k := p.peek(); k {
	case token.Array, token.Callable, token.Static:
		name = p.keywordName(k)
		if k == token.Static {
			p.requires(token.PHP80, start, featureStaticReturnType)
		}
	default:
		name = p.name()
		p.qualifiedTypeName(name)
	}
	return p.b.AddNamedType(ast.NamedTypeData{Name: name, Span: p.span(start)}).Type()
}

func (p *parser) qualifiedTypeName(n ast.Name) {
	if text := n.Span().Text(p.src); n.Token() == token.Identifier {
		if token.IsReservedClassName(text, p.version) && !token.IsBuiltinType(text, p.version) && !token.IsClassFetchWord(text) {
			p.errorAt(n.Span(), fmt.Sprintf(msgReservedTypeName, quoted(text)))
		}
		return
	}
	word, single := p.qualifiedWord(n)
	_, keyword := token.Keyword(word)
	switch {
	case single && n.Token() == token.NameRelative && p.version >= token.PHP85 && token.EqualFoldASCII(word, token.TextStatic):
		p.unqualifiedType(n, word)
	case single && token.IsClassFetchWord(word):
		p.classReferenceName(n)
	case single && token.IsBuiltinType(word, p.version) && !keyword:
		p.unqualifiedType(n, word)
	case token.IsReservedClassName(word, p.version):
		p.errorAt(n.Span(), fmt.Sprintf(msgReservedTypeName, quoted(n.Span().Text(p.src))))
	}
}

func (p *parser) unqualifiedType(n ast.Name, word string) {
	p.errorAt(n.Span(), fmt.Sprintf(msgQualifiedType, quoted(token.ToLowerASCII(word))))
}

func (p *parser) qualifiedWord(n ast.Name) (string, bool) {
	text := n.Span().Text(p.src)
	prefixed := n.Token() == token.NameFullyQualified || n.Token() == token.NameRelative
	return lexer.LastSegment(text), prefixed && strings.Count(text, token.TextNamespaceSeparator) == 1
}

func (p *parser) classReferenceName(n ast.Name) {
	if word, single := p.qualifiedWord(n); single && n.Token() == token.NameFullyQualified && token.IsClassFetchWord(word) {
		p.invalidClassName(n)
	}
}

func (p *parser) relativeClassName(n ast.Name) {
	if word, single := p.qualifiedWord(n); single && n.Token() == token.NameRelative && p.version >= token.PHP81 && token.IsClassFetchWord(word) {
		p.invalidClassName(n)
	}
}

func (p *parser) invalidClassName(n ast.Name) {
	p.errorAt(n.Span(), fmt.Sprintf(msgInvalidClassName, quoted(n.Span().Text(p.src))))
}

func (p *parser) names() ast.Nodes[ast.Name] {
	names := ast.StartNodes[ast.Name](p.b)
	names.Add(p.name())
	for p.accept(token.Comma) {
		names.Add(p.name())
	}
	return names.Finish()
}

func (p *parser) functionDecl(start uint32, doc ast.Span, attrs ast.Nodes[ast.AttributeGroup]) ast.Stmt {
	p.next()
	d := ast.FunctionDeclData{Attrs: attrs, Doc: doc}
	if isAmpersand(p.peek()) {
		p.next()
		d.ByRef = true
	}
	if p.peek() == token.Readonly {
		d.Name = p.identifierToken()
	} else {
		d.Name = p.identifier()
	}
	d.Params = p.params()
	d.ReturnType = p.returnType()
	d.Body = p.functionBody(ast.Nodes[ast.ClosureUse]{})
	if d.ByRef {
		p.nullsafeResults(d.Body)
	}
	p.noPromotion(d.Params)
	p.unscopedType(d.ReturnType)
	for _, param := range d.Params.All() {
		p.unscopedType(param.Type())
	}
	d.Span = p.span(start)
	return p.b.AddFunctionDecl(d).Stmt()
}

func (p *parser) classDecl(start uint32, doc ast.Span, attrs ast.Nodes[ast.AttributeGroup]) ast.Stmt {
	d := ast.ClassDeclData{Attrs: attrs, Doc: doc}
	mods := ast.StartNodes[ast.Modifier](p.b)
	for k := p.peek(); k == token.Abstract || k == token.Final || k == token.Readonly; k = p.peek() {
		m := p.modifier()
		if k == token.Readonly {
			p.requires(token.PHP82, m.Span().Start, featureReadonlyClasses)
		}
		mods.Add(m)
	}
	d.Modifiers = mods.Finish()
	p.checkModifiers(d.Modifiers, onClass)
	p.expect(token.Class)
	d.Name = p.identifier()
	p.declaredClassName(d.Name, roleClass)
	p.classTail(&d)
	d.Span = p.span(start)
	return p.b.AddClassDecl(d).Stmt()
}

func (p *parser) classTail(d *ast.ClassDeclData) {
	if p.accept(token.Extends) {
		d.Extends = p.name()
		p.reservedName(d.Extends, roleClass)
	}
	if p.accept(token.Implements) {
		d.Implements = p.declaredNames(roleInterface)
	}
	d.Members = p.members()
	p.magicMethodsOf(d.Members, token.PHP74)
	p.classMembers(d.Members, owner{kind: ast.KindClassDecl, modifiers: modifiersOf(d.Modifiers)})
}

func (p *parser) declaredNames(role string) ast.Nodes[ast.Name] {
	names := p.names()
	for _, n := range names.All() {
		p.reservedName(n, role)
	}
	return names
}

func (p *parser) reservedName(n ast.Name, role string) {
	p.classReferenceName(n)
	word, single := p.qualifiedWord(n)
	if (n.Token() == token.Identifier || single && n.Token() == token.NameRelative) && token.IsClassFetchWord(word) {
		p.errorAt(n.Span(), fmt.Sprintf(msgReservedClassName, quoted(word), role))
	}
}

func (p *parser) adaptedName(n ast.Name) {
	if p.version >= token.PHP80 {
		p.reservedName(n, roleTrait)
	} else {
		p.classReferenceName(n)
	}
}

func (p *parser) declaredClassName(name ast.Identifier, role string) {
	p.classes++
	if text := name.Span().Text(p.src); token.IsReservedClassName(text, p.version) {
		p.errorAt(name.Span(), fmt.Sprintf(msgReservedClassName, quoted(text), role))
	}
}

func (p *parser) anonymousClass() ast.ClassDecl {
	start := p.start()
	d := ast.ClassDeclData{Doc: p.doc(), Attrs: p.attributes()}
	if p.peek() == token.Readonly {
		m := p.modifier()
		p.requires(token.PHP83, m.Span().Start, featureReadonlyAnonClasses)
		d.Modifiers = ast.NodesOf(p.b, []ast.Modifier{m})
	}
	p.expect(token.Class)
	if p.peek() == token.LeftParen {
		d.Args = p.args()
	}
	p.classTail(&d)
	d.Span = p.span(start)
	return p.b.AddClassDecl(d)
}

func (p *parser) interfaceDecl(start uint32, doc ast.Span, attrs ast.Nodes[ast.AttributeGroup]) ast.Stmt {
	p.next()
	d := ast.InterfaceDeclData{Attrs: attrs, Doc: doc, Name: p.identifier()}
	p.declaredClassName(d.Name, roleInterface)
	if p.accept(token.Extends) {
		d.Extends = p.declaredNames(roleInterface)
	}
	d.Members = p.members()
	p.magicMethodsOf(d.Members, token.PHP80)
	p.classMembers(d.Members, owner{kind: ast.KindInterfaceDecl})
	d.Span = p.span(start)
	return p.b.AddInterfaceDecl(d).Stmt()
}

func (p *parser) traitDecl(start uint32, doc ast.Span, attrs ast.Nodes[ast.AttributeGroup]) ast.Stmt {
	p.next()
	d := ast.TraitDeclData{Attrs: attrs, Doc: doc, Name: p.identifier()}
	p.declaredClassName(d.Name, roleTrait)
	d.Members = p.members()
	p.magicMethodsOf(d.Members, token.PHP74)
	p.classMembers(d.Members, owner{kind: ast.KindTraitDecl})
	d.Span = p.span(start)
	return p.b.AddTraitDecl(d).Stmt()
}

func (p *parser) enumDecl(start uint32, doc ast.Span, attrs ast.Nodes[ast.AttributeGroup]) ast.Stmt {
	p.next()
	d := ast.EnumDeclData{Attrs: attrs, Doc: doc, Name: p.identifier()}
	p.declaredClassName(d.Name, roleEnum)
	if p.accept(token.Colon) {
		d.BackingType = p.typeDecl()
		if !p.isType(d.BackingType, token.TextInt) && !p.isType(d.BackingType, token.TextString) {
			p.errorAt(d.BackingType.Span(), msgEnumBackingType)
		}
	}
	if p.accept(token.Implements) {
		d.Implements = p.declaredNames(roleInterface)
	}
	d.Members = p.members()
	p.magicMethodsOf(d.Members, token.PHP74)
	p.classMembers(d.Members, owner{kind: ast.KindEnumDecl, backed: !d.BackingType.IsNil()})
	d.Span = p.span(start)
	return p.b.AddEnumDecl(d).Stmt()
}

func (p *parser) members() ast.Nodes[ast.Member] {
	if !p.expect(token.LeftBrace) {
		return ast.Nodes[ast.Member]{}
	}
	members := ast.StartNodes[ast.Member](p.b)
	p.classBodies++
	for p.peek() != token.RightBrace && p.peek() != eof {
		before := p.pos
		members.Add(p.member())
		p.ensureProgress(before)
	}
	p.classBodies--
	list := members.Finish()
	p.expect(token.RightBrace)
	return list
}

func (p *parser) member() ast.Member {
	if !p.incremental() {
		return p.untracedMember()
	}
	return traced(p, callMember, (*parser).untracedMember)
}

func (p *parser) untracedMember() ast.Member {
	start, from := p.start(), p.pos
	attrs := p.attributes()
	doc := p.docSince(from)
	switch p.peek() {
	case token.Use:
		return p.traitUse(start, doc)
	case token.Case:
		p.requires(token.PHP81, p.start(), featureEnumCases)
		p.next()
		d := ast.EnumCaseData{Attrs: attrs, Doc: doc, Name: p.memberName()}
		if p.accept(token.Equals) {
			d.Value = p.expr()
			p.constExpr(d.Value, inMember)
		}
		p.expect(token.Semicolon)
		d.Span = p.span(start)
		return p.b.AddEnumCase(d).Member()
	}
	mods := p.modifiers()
	doc = p.docSince(from)
	switch p.peek() {
	case token.Const:
		return p.classConst(start, doc, attrs, mods)
	case token.Function:
		return p.method(start, doc, attrs, mods)
	}
	if p.startsType() || p.peek() == token.Variable {
		return p.property(start, doc, attrs, mods)
	}
	p.unexpected(msgExpected + descClassMember)
	p.skipTo(func(k token.Kind) bool { return k == token.Semicolon })
	p.accept(token.Semicolon)
	return p.b.AddBadMember(ast.BadMemberData{Span: p.span(start)}).Member()
}

func (p *parser) classConst(start uint32, doc ast.Span, attrs ast.Nodes[ast.AttributeGroup], mods ast.Nodes[ast.Modifier]) ast.Member {
	p.next()
	p.checkModifiers(mods, onClassConst)
	d := ast.ClassConstData{Attrs: attrs, Doc: doc, Modifiers: mods}
	if p.peekAt(1) != token.Equals {
		typeStart := p.start()
		d.Type = p.typeDecl()
		p.requires(token.PHP83, typeStart, featureTypedClassConstants)
	}
	d.Items = p.constItems(p.memberName, inMember)
	p.expect(token.Semicolon)
	d.Span = p.span(start)
	return p.b.AddClassConst(d).Member()
}

func (p *parser) constItems(name func() ast.Identifier, scope constScope) ast.Nodes[ast.ConstItem] {
	items := ast.StartNodes[ast.ConstItem](p.b)
	for {
		itemStart := p.start()
		d := ast.ConstItemData{Name: name()}
		p.expect(token.Equals)
		d.Value = p.expr()
		p.constExpr(d.Value, scope)
		d.Span = p.span(itemStart)
		items.Add(p.b.AddConstItem(d))
		if !p.accept(token.Comma) {
			return items.Finish()
		}
	}
}

func (p *parser) method(start uint32, doc ast.Span, attrs ast.Nodes[ast.AttributeGroup], mods ast.Nodes[ast.Modifier]) ast.Member {
	p.next()
	p.checkModifiers(mods, onMethod)
	d := ast.MethodData{Attrs: attrs, Doc: doc, Modifiers: mods}
	if isAmpersand(p.peek()) {
		p.next()
		d.ByRef = true
	}
	d.Name = p.memberName()
	d.Params = p.params()
	d.ReturnType = p.returnType()
	if !p.accept(token.Semicolon) {
		classes := p.classes
		d.Body = p.functionBody(ast.Nodes[ast.ClosureUse]{})
		if p.classes > classes || p.from != nil {
			p.nestedClasses(d.Body)
		}
		if d.ByRef {
			p.nullsafeResults(d.Body)
		}
	}
	d.Span = p.span(start)
	return p.b.AddMethod(d).Member()
}

func (p *parser) property(start uint32, doc ast.Span, attrs ast.Nodes[ast.AttributeGroup], mods ast.Nodes[ast.Modifier]) ast.Member {
	if mods.Len() == 0 {
		p.unexpected(expectedModifierOrFunction)
	}
	p.checkModifiers(mods, onProperty)
	d := ast.PropertyData{Attrs: attrs, Doc: doc, Modifiers: mods}
	if p.peek() != token.Variable {
		d.Type = p.typeDecl()
		p.staticType(d.Type)
	}
	items := ast.StartNodes[ast.PropertyItem](p.b)
	for {
		itemStart := p.start()
		var item ast.PropertyItemData
		if p.expect(token.Variable) {
			item.Var = p.b.AddVariable(ast.VariableData{Span: p.span(itemStart)})
		}
		if p.accept(token.Equals) {
			item.Default = p.expr()
			p.constExpr(item.Default, inMember)
		}
		item.Span = p.span(itemStart)
		items.Add(p.b.AddPropertyItem(item))
		if !p.accept(token.Comma) {
			break
		}
	}
	d.Items = items.Finish()
	if p.peek() == token.LeftBrace {
		if d.Items.Len() > 1 {
			p.unexpected(msgHooksOnPropertyList)
		}
		d.Hooks = p.hooks()
	} else {
		p.expect(token.Semicolon)
	}
	d.Span = p.span(start)
	return p.b.AddProperty(d).Member()
}

func (p *parser) hooks() ast.Nodes[ast.PropertyHook] {
	start := p.start()
	p.next()
	p.requires(token.PHP84, start, featurePropertyHooks)
	hooks := ast.StartNodes[ast.PropertyHook](p.b)
	for p.peek() != token.RightBrace && p.peek() != eof {
		hook := p.hook()
		hooks.Add(hook)
		if hook.Name().IsNil() {
			break
		}
	}
	list := hooks.Finish()
	p.repeatedHooks(list)
	p.expect(token.RightBrace)
	if list.Len() == 0 {
		p.errorAt(p.span(start), msgEmptyHookList)
	}
	return list
}

func (p *parser) hook() ast.PropertyHook {
	start, from := p.start(), p.pos
	d := ast.PropertyHookData{Attrs: p.attributes(), Modifiers: p.modifiers()}
	d.Doc = p.docSince(from)
	p.checkModifiers(d.Modifiers, onHook)
	if isAmpersand(p.peek()) {
		p.next()
		d.ByRef = true
	}
	d.Name = p.identifier()
	if p.peek() == token.LeftParen {
		paramsStart := p.start()
		d.Params = p.params()
		switch {
		case p.isHook(d.Name, token.TextHookGet):
			p.errorAt(p.span(paramsStart), msgGetHookParams)
		case p.isHook(d.Name, token.TextHookSet) && d.Params.Len() != 1:
			p.errorAt(p.span(paramsStart), msgSetHookParams)
		case p.isHook(d.Name, token.TextHookSet):
			p.setHookParam(d.Params.At(0))
		}
	}
	if !d.Name.IsNil() && !p.isHook(d.Name, token.TextHookGet) && !p.isHook(d.Name, token.TextHookSet) {
		p.errorAt(d.Name.Span(), fmt.Sprintf(msgUnknownHook, quoted(d.Name.Span().Text(p.src)), quoted(token.TextHookGet), quoted(token.TextHookSet)))
	}
	switch {
	case p.accept(token.DoubleArrow):
		value := p.expr()
		if d.ByRef {
			p.nullsafeResult(value)
		}
		d.Body = value.Node()
		p.expect(token.Semicolon)
	case p.peek() == token.LeftBrace:
		body := p.functionBody(ast.Nodes[ast.ClosureUse]{})
		if d.ByRef {
			p.nullsafeResults(body)
		}
		d.Body = body.Node()
	default:
		p.expect(token.Semicolon)
	}
	d.Span = p.span(start)
	return p.b.AddPropertyHook(d)
}

func (p *parser) isHook(name ast.Identifier, hook string) bool {
	return token.EqualFoldASCII(name.Span().Text(p.src), hook)
}

func (p *parser) traitUse(start uint32, doc ast.Span) ast.Member {
	p.next()
	d := ast.TraitUseData{Doc: doc, Traits: p.declaredNames(roleTrait)}
	if p.accept(token.LeftBrace) {
		adaptations := ast.StartNodes[ast.TraitAdaptation](p.b)
		for p.peek() != token.RightBrace && p.peek() != eof {
			before := p.pos
			adaptations.Add(p.adaptation())
			p.ensureProgress(before)
		}
		d.Adaptations = adaptations.Finish()
		p.expect(token.RightBrace)
	} else {
		p.expect(token.Semicolon)
	}
	d.Span = p.span(start)
	return p.b.AddTraitUse(d).Member()
}

func (p *parser) adaptation() ast.TraitAdaptation {
	start := p.start()
	var d ast.TraitAdaptationData
	if n := p.nameTokens(); n > 0 && p.peekAt(n) == token.DoubleColon {
		d.Trait = p.name()
		p.adaptedName(d.Trait)
		p.next()
	}
	d.Method = p.memberName()
	switch {
	case p.accept(token.InsteadOf):
		d.InsteadOf = p.names()
		for _, n := range d.InsteadOf.All() {
			p.adaptedName(n)
		}
	case p.expect(token.As):
		if k := p.peek(); isModifier(k) && k != token.Var {
			d.Modifier = p.modifier()
			p.allowModifier(d.Modifier, onTraitAlias)
		}
		if d.Modifier.IsNil() || p.peek().IsSemiReserved() {
			d.Alias = p.memberName()
		}
	}
	p.expect(token.Semicolon)
	d.Span = p.span(start)
	return p.b.AddTraitAdaptation(d)
}
