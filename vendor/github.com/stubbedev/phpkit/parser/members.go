package parser

import (
	"fmt"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

type owner struct {
	kind      ast.Kind
	modifiers modifierSet
	backed    bool
}

func (o owner) abstracts() bool {
	return o.kind != ast.KindClassDecl || o.modifiers.has(token.Abstract)
}

type modifierSet uint16

var modifierBits = [token.NumKinds]modifierSet{
	token.Public:       1 << 0,
	token.Protected:    1 << 1,
	token.Private:      1 << 2,
	token.PublicSet:    1 << 3,
	token.ProtectedSet: 1 << 4,
	token.PrivateSet:   1 << 5,
	token.Static:       1 << 6,
	token.Abstract:     1 << 7,
	token.Final:        1 << 8,
	token.Readonly:     1 << 9,
}

func modifiersOf(mods ast.Nodes[ast.Modifier]) modifierSet {
	var set modifierSet
	for _, m := range mods.All() {
		set |= modifierBits[m.Token()]
	}
	return set
}

func (s modifierSet) has(k token.Kind) bool { return s&modifierBits[k] != 0 }

func (s modifierSet) asymmetric() bool {
	return s.has(token.PublicSet) || s.has(token.ProtectedSet) || s.has(token.PrivateSet)
}

func (s modifierSet) widerSet() bool {
	return s.has(token.PublicSet) && (s.has(token.Protected) || s.has(token.Private)) || s.has(token.ProtectedSet) && s.has(token.Private)
}

func (p *parser) classMembers(members ast.Nodes[ast.Member], o owner) {
	for _, m := range members.All() {
		switch m.Kind() {
		case ast.KindEnumCase:
			p.enumCase(ast.Narrow[ast.EnumCase](m), o)
		case ast.KindProperty:
			p.declaredProperty(ast.Narrow[ast.Property](m), o)
		case ast.KindClassConst:
			p.declaredConst(ast.Narrow[ast.ClassConst](m), o)
		case ast.KindMethod:
			p.declaredMethod(ast.Narrow[ast.Method](m), o)
		}
	}
	p.contextRules(members, o)
}

func (p *parser) enumCase(c ast.EnumCase, o owner) {
	switch {
	case o.kind != ast.KindEnumDecl:
		p.errorAt(c.Span(), msgCaseOutsideEnum)
	case o.backed && c.Value().IsNil():
		p.errorAt(c.Name().Span(), msgCaseWithoutValue)
	case !o.backed && !c.Value().IsNil():
		p.errorAt(c.Value().Span(), msgCaseWithValue)
	}
	p.constName(c.Name())
}

func (p *parser) constName(name ast.Identifier) {
	if token.EqualFoldASCII(name.Span().Text(p.src), token.TextClass) {
		p.errorAt(name.Span(), msgConstNamedClass)
	}
}

func (p *parser) declaredConst(c ast.ClassConst, o owner) {
	mods := modifiersOf(c.Modifiers())
	for _, item := range c.Items().All() {
		p.constName(item.Name())
	}
	if o.kind == ast.KindTraitDecl {
		p.requiresAt(token.PHP82, c.Span(), featureTraitConstants)
	}
	switch {
	case o.kind == ast.KindInterfaceDecl && (mods.has(token.Private) || mods.has(token.Protected)):
		p.errorAt(c.Span(), msgInterfaceConstAccess)
	case mods.has(token.Private) && mods.has(token.Final):
		p.errorAt(c.Span(), fmt.Sprintf(msgFinalPrivate, targetClassConst))
	}
	p.valueType(c.Type(), targetClassConst)
}

func (p *parser) valueType(t ast.Type, target string) {
	for _, word := range storelessTypes {
		if p.hasType(t, word) {
			p.errorAt(t.Span(), fmt.Sprintf(msgInvalidValueType, target, word))
		}
	}
}

func (p *parser) declaredMethod(m ast.Method, o owner) {
	name, mods := m.Name().Span(), modifiersOf(m.Modifiers())
	hasBody := !m.Body().IsNil()
	switch {
	case o.kind == ast.KindInterfaceDecl:
		p.interfaceMethod(name, mods, hasBody)
	case !mods.has(token.Abstract):
		if !hasBody {
			p.errorAt(name, msgMethodWithoutBody)
		}
	case o.kind == ast.KindEnumDecl:
		p.errorAt(name, msgAbstractEnumMethod)
	case mods.has(token.Private) && (o.kind != ast.KindTraitDecl || p.version < token.PHP80):
		p.errorAt(name, fmt.Sprintf(msgAbstractPrivate, targetMethod))
	case hasBody:
		p.errorAt(name, msgAbstractMethodBody)
	case !o.abstracts():
		p.errorAt(name, fmt.Sprintf(msgAbstractInConcrete, targetMethod))
	}
	if !token.EqualFoldASCII(name.Text(p.src), token.TextConstructor) {
		p.noPromotion(m.Params())
		return
	}
	for _, param := range m.Params().All() {
		if !promoted(param) {
			continue
		}
		if !hasBody {
			p.errorAt(param.Span(), msgPromotionInAbstract)
			continue
		}
		p.promotedParam(param, o)
	}
}

func (p *parser) interfaceMethod(name ast.Span, mods modifierSet, hasBody bool) {
	switch {
	case mods.has(token.Private) || mods.has(token.Protected):
		p.errorAt(name, msgInterfaceMethodAccess)
	case mods.has(token.Final):
		p.errorAt(name, fmt.Sprintf(msgInterfaceMethodModifier, token.Final.Text()))
	case mods.has(token.Abstract):
		p.errorAt(name, fmt.Sprintf(msgInterfaceMethodModifier, token.Abstract.Text()))
	case hasBody:
		p.errorAt(name, msgInterfaceMethodBody)
	}
}

func promoted(param ast.Param) bool {
	return param.Modifiers().Len() > 0 || param.Hooks().Len() > 0
}

func (p *parser) noPromotion(params ast.Nodes[ast.Param]) {
	for _, param := range params.All() {
		if promoted(param) {
			p.errorAt(param.Span(), msgPromotionOutsideConstructor)
		}
	}
}

func (p *parser) promotedParam(param ast.Param, o owner) {
	if param.Variadic() {
		p.errorAt(param.Span(), msgVariadicPromotion)
	}
	prop := declaredVar{at: param.Var().Span(), typ: param.Type(), modifiers: modifiersOf(param.Modifiers())}
	p.propertyRules(prop, param.Hooks(), o)
}

type declaredVar struct {
	at        ast.Span
	typ       ast.Type
	modifiers modifierSet
}

func (p *parser) declaredProperty(prop ast.Property, o owner) {
	mods, first := modifiersOf(prop.Modifiers()), prop.Items().At(0)
	at := first.Var().Span()
	switch {
	case first.Var().IsNil():
		return
	case o.kind == ast.KindEnumDecl:
		p.errorAt(at, msgEnumProperty)
		return
	case o.kind == ast.KindInterfaceDecl && !p.interfaceProperty(at, mods, prop.Hooks()):
		return
	case mods.has(token.Static) && (mods | o.modifiers).has(token.Readonly):
		p.errorAt(at, fmt.Sprintf(msgStaticProperty, token.Readonly.Text()))
		return
	case mods.has(token.Final) && mods.has(token.Private):
		p.errorAt(at, fmt.Sprintf(msgFinalPrivate, targetProperty))
	case mods.has(token.Static) && prop.Hooks().Len() > 0:
		p.errorAt(at, msgStaticHooks)
	case mods.has(token.Abstract):
		p.abstractProperty(at, mods, prop.Hooks(), o)
	case mods.has(token.Static) && mods.asymmetric():
		p.requiresAt(token.PHP85, at, featureStaticAsymmetric)
	}
	if (mods | o.modifiers).has(token.Readonly) {
		for _, item := range prop.Items().All() {
			if !item.Default().IsNil() {
				p.requiresAt(token.PHP86, item.Default().Span(), featureReadonlyDefaults)
			}
		}
	}
	p.propertyRules(declaredVar{at: at, typ: prop.Type(), modifiers: mods}, prop.Hooks(), o)
}

func (p *parser) interfaceProperty(at ast.Span, mods modifierSet, hooks ast.Nodes[ast.PropertyHook]) bool {
	switch {
	case hooks.Len() == 0:
		p.errorAt(at, msgInterfaceProperty)
	case mods.has(token.Private) || mods.has(token.Protected):
		p.errorAt(at, msgInterfacePropertyAccess)
	case mods.has(token.Final):
		p.errorAt(at, msgInterfacePropertyFinal)
	default:
		for _, h := range hooks.All() {
			if !h.Body().IsNil() {
				p.errorAt(h.Name().Span(), msgInterfaceHookBody)
			}
		}
		return true
	}
	return false
}

func (p *parser) abstractProperty(at ast.Span, mods modifierSet, hooks ast.Nodes[ast.PropertyHook], o owner) {
	abstract := false
	for _, h := range hooks.All() {
		abstract = abstract || h.Body().IsNil()
	}
	switch {
	case hooks.Len() == 0:
		p.errorAt(at, msgAbstractWithoutHooks)
	case mods.has(token.Private):
		p.errorAt(at, fmt.Sprintf(msgAbstractPrivate, targetProperty))
	case !abstract:
		p.errorAt(at, msgNoAbstractHook)
	case !o.abstracts():
		p.errorAt(at, fmt.Sprintf(msgAbstractInConcrete, targetProperty))
	}
}

func (p *parser) propertyRules(prop declaredVar, hooks ast.Nodes[ast.PropertyHook], o owner) {
	readonly := (prop.modifiers | o.modifiers).has(token.Readonly)
	switch {
	case readonly && hooks.Len() > 0:
		p.errorAt(prop.at, msgReadonlyHooks)
	case readonly && prop.typ.IsNil():
		p.errorAt(prop.at, msgReadonlyWithoutType)
	case prop.modifiers.asymmetric() && prop.typ.IsNil():
		p.errorAt(prop.at, msgAsymmetricWithoutType)
	case prop.modifiers.widerSet():
		p.errorAt(prop.at, msgWiderSetAccess)
	}
	p.valueType(prop.typ, targetProperty)
	mayBeAbstract := o.kind == ast.KindInterfaceDecl || prop.modifiers.has(token.Abstract)
	for _, h := range hooks.All() {
		switch {
		case h.Name().IsNil():
		case h.Body().IsNil() && !mayBeAbstract:
			p.errorAt(h.Name().Span(), msgHookWithoutBody)
		case prop.modifiers.has(token.Private) && modifiersOf(h.Modifiers()).has(token.Final):
			p.errorAt(h.Name().Span(), fmt.Sprintf(msgFinalPrivate, targetHook))
		}
	}
}

func (p *parser) repeatedHooks(hooks ast.Nodes[ast.PropertyHook]) {
	for i, h := range hooks.All() {
		for j := range i {
			if name := h.Name().Span(); !h.Name().IsNil() && token.EqualFoldASCII(hooks.At(j).Name().Span().Text(p.src), name.Text(p.src)) {
				p.errorAt(name, msgRepeatedHook)
			}
		}
	}
}

func (p *parser) setHookParam(param ast.Param) {
	switch {
	case promoted(param):
		p.errorAt(param.Span(), msgPromotionOutsideConstructor)
	case param.ByRef():
		p.errorAt(param.Span(), fmt.Sprintf(msgSetHookParam, descByReference))
	case param.Variadic():
		p.errorAt(param.Span(), fmt.Sprintf(msgSetHookParam, descVariadic))
	case !param.Default().IsNil():
		p.errorAt(param.Default().Span(), fmt.Sprintf(msgSetHookParam, descOptional))
	}
}
