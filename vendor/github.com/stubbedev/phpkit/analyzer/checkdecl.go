package analyzer

import (
	"fmt"
	"iter"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var (
	declarationCodes = codes(ExtendFinalClass, OverrideFinalMethod, UnimplementedAbstractMethod, IncompatibleParameterType,
		IncompatibleReturnType, InvalidOverrideAttribute, InvalidEnumCaseValue, MismatchingDocblockParamType, MismatchingDocblockReturnType,
		MissingTemplateParameter, MissingTypeArguments, NonExistentClass, InvalidThrowsTag, MismatchingDocblockPropertyType, IncompatiblePropertyType,
		InvalidEnumMember, DuplicateEnumValue, InvalidAncestorKind, ReadonlyMismatch, DuplicateMember, IncompatiblePropertyOverride, IncompatibleConstantOverride,
		InvalidConstantValue, InvalidSetHookParameter, MissingMagicSerialization, IncompatibleTentativeReturn, FinalPrivateMethod, IncompatibleOverride, LessVisibleOverride,
		GenericEnum, InvalidPropertyDeclaration, InvalidConstructorDeclaration, IncompatibleConstantType, MismatchingDocblockConstantType,
		InvalidTraversableImplementation, AmbiguousConstantInheritance, NoEnumProperties, ImmutableDependency, MutableDependency, MissingInterfaceContract, MissingMethodContract, CircularInheritance, UninitializedProperty, UnsetProperty, UninitializedRead,
		UnresolvableConstant, UndefinedTypeAlias, MissingOverrideAttribute, UntypedClassConstant, UnimplementedProperty, InvalidNativeType, InvalidTraitComposition, InvalidImplementation)
	unimplementedCodes     = codes(UnimplementedAbstractMethod, UnimplementedProperty)
	overrideAttributeCodes = codes(InvalidOverrideAttribute, MissingOverrideAttribute)
	signatureCodes         = codes(MismatchingDocblockParamType, MismatchingDocblockReturnType)
)

const (
	abstractHooks = codex.AbstractGetHook | codex.AbstractSetHook

	msgUnknownParamTag       = "@%s references $%s, which is not a parameter"
	msgUnimplementedProperty = "class %s does not implement the %s hook of property %s::$%s"
)

func headOf(decl codex.ClassLike) ast.Span {
	return ast.Span{Start: decl.Span().Start, End: decl.NameSpan().End}
}

func memberHead(m codex.Member) ast.Span {
	if m.Kind() == symbols.Property && m.Flags()&symbols.Promoted == 0 {
		return m.NameSpan()
	}
	return ast.Span{Start: m.Span().Start, End: max(m.Span().Start, m.NameSpan().End)}
}

func (a *Analyzer) declarations(k codex.Class, decl symbols.ClassDecl, contexts []codex.Class) {
	if !a.reports(declarationCodes) {
		return
	}
	for _, in := range contexts {
		a.memberDeclarations(k.Decl(), in)
		a.overrideAttributes(k, in, decl)
		a.memberRules(in, decl)
	}
	a.composeTraits(k, decl.Members)
	if k.Decl().Kind() == symbols.Trait {
		return
	}
	a.readBeforeSet(k, decl.Members)
	head := headOf(k.Decl())
	a.aliasClasses(k.Decl(), head)
	a.importedAliases(k.Decl(), head)
	a.finalParent(k, head)
	a.classShape(k, head)
	a.inheritedGenerics(k, head)
	a.unimplemented(k, head)
	a.inheritedSignatures(k, head)
	a.provenTags(k, head)
	a.overrideHookThrows(k, head)
	a.enumCases(k)
	for m := range k.Decl().Members(a) {
		if m.Origin() != codex.Declared {
			a.memberGenerics(k, m, head)
			a.knownClasses(m, head)
		}
	}
	for _, member := range decl.Members.All() {
		switch member.Kind() {
		case ast.KindProperty:
			property := ast.Narrow[ast.Property](member)
			a.resolvable(property.Type(), property.Items().At(0).Var().Span().Text(a.src.Text))
		case ast.KindClassConst:
			constant := ast.Narrow[ast.ClassConst](member)
			a.resolvable(constant.Type(), constant.Items().At(0).Name().Span().Text(a.src.Text))
		}
	}
}

func (a *Analyzer) overrideAttributes(k, in codex.Class, decl symbols.ClassDecl) {
	if !a.reports(overrideAttributeCodes) {
		return
	}
	for _, member := range decl.Members.All() {
		switch member.Kind() {
		case ast.KindMethod:
			method := ast.Narrow[ast.Method](member)
			at := ast.Span{Start: method.Span().Start, End: method.Name().Span().End}
			a.overrideAttribute(k, in, symbols.Method, method.Name().Span().Text(a.src.Text), a.markedOverride(method.Attrs()), at)
			for _, p := range method.Params().All() {
				if p.Modifiers().Len() > 0 || p.Hooks().Len() > 0 {
					a.overrideHooks(k, in, p.Hooks(), p.Var())
					a.overrideAttribute(k, in, symbols.Property, ast.VariableName(a.src.Text, p.Var()), a.markedOverride(p.Attrs()), p.Var().Span())
				}
			}
		case ast.KindProperty:
			property := ast.Narrow[ast.Property](member)
			a.overrideHooks(k, in, property.Hooks(), property.Items().At(0).Var())
			marked := a.markedOverride(property.Attrs())
			for _, item := range property.Items().All() {
				a.overrideAttribute(k, in, symbols.Property, ast.VariableName(a.src.Text, item.Var()), marked, item.Var().Span())
			}
		case ast.KindClassConst:
			constant := ast.Narrow[ast.ClassConst](member)
			marked := a.markedOverride(constant.Attrs())
			for _, item := range constant.Items().All() {
				at := ast.Span{Start: constant.Span().Start, End: item.Name().Span().End}
				a.overrideAttribute(k, in, symbols.Constant, item.Name().Span().Text(a.src.Text), marked, at)
			}
		case ast.KindEnumCase:
			c := ast.Narrow[ast.EnumCase](member)
			at := ast.Span{Start: c.Span().Start, End: c.Name().Span().End}
			a.overrideAttribute(k, in, symbols.Case, c.Name().Span().Text(a.src.Text), a.markedOverride(c.Attrs()), at)
		}
	}
}

func (a *Analyzer) overrideHooks(k, in codex.Class, hooks ast.Nodes[ast.PropertyHook], v ast.Variable) {
	name := ast.VariableName(a.src.Text, v)
	look, ok := in.Property(name)
	if own, declared := k.Property(name); !ok || !declared || own.Member() != look.Member() || !a.enabled.has(InvalidOverrideAttribute) {
		return
	}
	for _, h := range hooks.All() {
		if a.markedOverride(h.Attrs()) && !a.overridesHook(in, look, h) && !a.inheritsUnknown(in) && !a.implementsUnknown(in) {
			a.reportFormatted(InvalidOverrideAttribute, h.Name().Span(), []any{fmt.Sprintf(subjectHook, h.Name().Span().Text(a.src.Text), memberSubject(in.Name(), look.Member()))})
		}
	}
}

func (a *Analyzer) overridesHook(in codex.Class, look codex.Lookup, h ast.PropertyHook) bool {
	hook, lacking := codex.GetHook, symbols.Unreadable
	if codex.IsHook(h, token.TextHookSet, a.src.Text) {
		hook, lacking = codex.SetHook, symbols.Unwritable
	}
	for inherited := range a.prototypes(in, look.Member()) {
		if body := inherited.Member().Stated(); body&hook != 0 || body&codex.HookedProperty == 0 && inherited.Restrictions()&lacking == 0 {
			return true
		}
	}
	return false
}

func (a *Analyzer) memberDeclarations(decl codex.ClassLike, in codex.Class) {
	if in.Decl() == decl {
		a.promotedAgain(in)
	}
	for m := range decl.Members(a) {
		if in.Decl() == decl && m.Origin() == codex.Declared {
			a.duplicateMember(in, m)
			if m.Kind() == symbols.Property {
				a.traitProperties(in, m)
			}
		}
		switch {
		case m.Origin() != codex.Declared:
		case m.Kind() == symbols.Method:
			look, ok := in.Method(m.Name())
			if !ok || look.Member() != m {
				continue
			}
			a.finalPrivate(in, m)
			a.publicMagic(in, m)
			a.overrides(in, look, memberHead(m), a.overrideSignature(in, look, memberHead(m)))
			if !constructor(m) {
				a.provenReplacement(in, look, token.TextCall, memberHead(m))
			}
			if m.Flags()&symbols.Static != 0 {
				a.provenReplacement(in, look, token.TextCallStatic, memberHead(m))
			}
			a.docblockSignature(m, func(t types.Type) types.Type { return look.InClass(a.arena, t) }, memberHead(m))
			a.assertTags(m, a.lookupParams(in, look), a.assertedThis(in, m), memberHead(m))
			a.memberGenerics(in, m, memberHead(m))
			a.knownInheritedClasses(look, memberHead(m))
		case m.Kind() == symbols.Property:
			look, ok := in.Property(m.Name())
			if !ok || look.Member() != m {
				continue
			}
			a.docblockProperty(in, m)
			if m.Flags()&symbols.Static == 0 {
				a.provenReplacement(in, look, token.TextGet, memberHead(m))
			}
			if decl.Kind() != symbols.Trait {
				a.overriddenProperty(in, look)
				a.propertyOverrides(in, m)
			}
			a.setHookParam(in, look)
			if m.Flags()&symbols.Promoted == 0 {
				a.memberGenerics(in, m, memberHead(m))
			}
			a.knownClasses(m, memberHead(m))
		case m.Kind() == symbols.Constant:
			a.knownClasses(m, memberHead(m))
			a.untypedConstant(in, m)
			a.memberGenerics(in, m, memberHead(m))
			if decl.Kind() != symbols.Trait {
				a.constantOverrides(in, m)
				a.classConstantValue(in, m)
				a.constantDocType(in, m)
			}
		case m.Kind() == symbols.Case:
			a.constantOverrides(in, m)
		}
	}
}

func (a *Analyzer) docblockProperty(k codex.Class, m codex.Member) {
	native, doc := m.Native(), m.DocType()
	if a.enabled.has(MismatchingDocblockPropertyType) && a.beyondNative(native, a.arena.Import(doc)) {
		where := subject{class: k.Name(), name: token.TextVariablePrefix + m.Name()}
		a.report(Issue{Code: MismatchingDocblockPropertyType, Span: memberHead(m), subject: where, types: [2]types.Type{doc, native}})
	}
}

func (a *Analyzer) overriddenProperty(k codex.Class, look codex.Lookup) {
	parent, ok := a.classNamed(k.Decl().Parent())
	if !ok || !a.enabled.has(IncompatiblePropertyType) || look.Member().DocType().IsNil() {
		return
	}
	overridden, ok := parent.Property(look.Name())
	if !ok || overridden.Visibility() == symbols.Private || !types.Equal(look.Member().Native(), overridden.Member().Native()) {
		return
	}
	owner, ok := a.classNamed(overridden.Declaring().Name())
	if !ok {
		return
	}
	own, inherited := a.memberType(look), a.inContext(k, owner, a.memberType(overridden))
	if a.anyOf(own, a.unknownClass) || a.anyOf(inherited, a.unknownClass) {
		return
	}
	fits := a.narrows
	if a.infersAsPsalm() || a.features&FeatureReportMaybesInSignatures != 0 {
		fits = a.keeps
	}
	if fits(a.expand(inherited), a.expand(own)) {
		return
	}
	where := subject{class: k.Name(), name: token.TextVariablePrefix + look.Name()}
	a.report(Issue{Code: IncompatiblePropertyType, Span: memberHead(look.Member()), subject: where, types: [2]types.Type{own, inherited}})
}

func (a *Analyzer) unknownAncestors(at ast.Span, s *scope) {
	if !a.reports(classCodes) {
		return
	}
	k, ok := a.declaredClass(at)
	if !ok {
		return
	}
	decl := k.Decl()
	head := headOf(decl)
	if parent := decl.Parent(); parent != token.TextNone {
		a.knownAncestor(parent, head, s)
	}
	for name := range decl.Interfaces() {
		a.knownAncestor(name, head, s)
		// PHPStan's ExistingClassesInInterfaceExtendsRule returns after the first extended interface.
		if decl.Kind() == symbols.Interface {
			return
		}
	}
}

// inheritsUnknown reports whether a class has a parent or a trait that is not
// known, and so may have any member.
func (a *Analyzer) inheritsUnknown(k codex.Class) bool {
	return lineage(k, func(decl codex.ClassLike) bool {
		return decl.Parent() != token.TextNone && !a.isKnown(decl.Parent()) || a.anyUnknown(decl.Traits())
	})
}

func (a *Analyzer) implementsUnknown(k codex.Class) bool {
	return lineage(k, func(decl codex.ClassLike) bool { return a.anyUnknown(decl.Interfaces()) })
}

// lineage reports whether something holds for a class or one of its ancestors.
func lineage(k codex.Class, holds func(codex.ClassLike) bool) bool {
	if holds(k.Decl()) {
		return true
	}
	for anc := range k.Ancestors() {
		if holds(anc) {
			return true
		}
	}
	return false
}

func (a *Analyzer) isKnown(name string) bool {
	_, ok := a.classNamed(name)
	return ok
}

func (a *Analyzer) anyUnknown(names iter.Seq[string]) bool {
	for name := range names {
		if !a.isKnown(name) {
			return true
		}
	}
	return false
}

func (a *Analyzer) knownAncestor(name string, head ast.Span, s *scope) {
	k, ok := a.classNamed(name)
	if !ok {
		a.prefixedClass(name, head)
		if !guarded(s, names.Class, name) {
			a.report(named(NonExistentClass, head, name))
		}
		return
	}
	a.classNameCase(k, name, head)
}

func (a *Analyzer) knownClasses(m codex.Member, at ast.Span) {
	a.signatureClasses(m, at, func(i int) types.Type { return m.Param(i).DocType() }, m.DocType())
}

// knownInheritedClasses also looks at the types a method takes from the one it overrides. Psalm
// reports those where they are written only.
func (a *Analyzer) knownInheritedClasses(look codex.Lookup, at ast.Span) {
	m := look.Member()
	if a.infersAsPsalm() || !a.enabled.has(NonExistentClass) {
		a.knownClasses(m, at)
		return
	}
	returned := m.DocType()
	if returned.IsNil() {
		returned = look.Type(a.arena)
	}
	a.signatureClasses(m, at, func(i int) types.Type {
		if doc := m.Param(i).DocType(); !doc.IsNil() {
			return doc
		}
		return a.memberParamType(look, i)
	}, returned)
}

func (a *Analyzer) signatureClasses(m codex.Member, at ast.Span, paramDoc func(i int) types.Type, returned types.Type) {
	a.resolvableConstants(m, at)
	for i := range m.NumParams() {
		a.deprecatedInTypes(m.Param(i).Native(), paramDoc(i), m.Param(i).Span())
	}
	a.deprecatedInTypes(m.Native(), returned, at)
	if !a.enabled.has(NonExistentClass) {
		return
	}
	traitUse := InvalidTraitUse
	if m.Origin() != codex.Declared {
		traitUse = InvalidDocblockTag
	}
	for i := range m.NumParams() {
		p := m.Param(i)
		where := at
		if m.Origin() == codex.Declared || p.Flags()&symbols.Promoted != 0 {
			where = p.Span()
		}
		here := subject{class: m.Name(), name: p.Name()}
		a.typeClasses(here, where, p.Native(), paramDoc(i), traitUse)
		a.docClasses(here, p.Out(), traitUse, where)
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	if unknown := a.unknownClasses(m.Native(), returned); len(unknown) > 0 {
		a.reportUnknownClasses(subject{class: m.Name()}, a.returnTypeSpan(m, at), unknown, traitUse)
	}
}

func (a *Analyzer) returnTypeSpan(m codex.Member, head ast.Span) ast.Span {
	if returns := declaredReturn(a.declarationOf(m)); !returns.IsNil() {
		return returns.Span()
	}
	return head
}

func (a *Analyzer) declarationOf(m codex.Member) ast.Node {
	var declaration ast.Node
	ast.Walk(a.tree.Program(), func(n ast.Node) bool {
		span := n.Span()
		if span == m.Span() && (n.Kind() == ast.KindMethod || n.Kind() == ast.KindFunctionDecl) {
			declaration = n
			return false
		}
		return declaration.IsNil() && span.Start <= m.Span().Start && m.Span().End <= span.End
	})
	return declaration
}

func declaredFinal(k codex.ClassLike) bool {
	return k.Flags()&symbols.Final != 0 || k.Doc()&codex.Final != 0
}

func declaredReturn(n ast.Node) ast.Type {
	switch n.Kind() {
	case ast.KindMethod:
		return ast.Narrow[ast.Method](n).ReturnType()
	case ast.KindFunctionDecl:
		return ast.Narrow[ast.FunctionDecl](n).ReturnType()
	}
	return ast.Type{}
}

func (a *Analyzer) lambdaClasses(ps ast.Nodes[ast.Param], returns ast.Type) {
	if a.quiet > 0 || !a.enabled.has(NonExistentClass) {
		return
	}
	for _, p := range ps.All() {
		if !p.Type().IsNil() {
			a.typeClasses(subject{name: ast.VariableName(a.src.Text, p.Var())}, p.Type().Span(), a.native(p.Type()), types.Type{}, InvalidTraitUse)
		}
	}
	if !returns.IsNil() {
		a.typeClasses(subject{name: token.TextFunction}, returns.Span(), a.native(returns), types.Type{}, InvalidTraitUse)
	}
}

func (a *Analyzer) typeClasses(where subject, at ast.Span, native, doc types.Type, traitUse Code) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.reportUnknownClasses(where, at, a.unknownClasses(native, doc), traitUse)
}

func (a *Analyzer) docClasses(where subject, doc types.Type, traitUse Code, at ast.Span) {
	if !doc.IsNil() && a.reports(codes(NonExistentClass)) && a.enabled.has(traitUse) {
		a.typeClasses(where, at, types.Type{}, doc, traitUse)
	}
}

func (a *Analyzer) unknownClasses(native, doc types.Type) []types.Type {
	a.unknownFrom = len(a.typeBuf)
	native.Walk(a.visitUnknown)
	doc.Walk(a.visitUnknown)
	return a.typeBuf[a.unknownFrom:]
}

func (a *Analyzer) reportUnknownClasses(where subject, at ast.Span, unknown []types.Type, traitUse Code) {
	for _, t := range unknown {
		if k, ok := a.classNamed(t.Class()); ok {
			a.classNameCase(k, t.Class(), at)
			a.traitAsClass(k, at, traitUse)
			continue
		}
		if traitUse != InvalidDocblockTag {
			a.prefixedClass(t.Class(), at)
		}
		a.report(Issue{Code: NonExistentClass, Span: at, subject: where, name: t.Class()})
	}
}

func (a *Analyzer) aliasClasses(decl codex.ClassLike, head ast.Span) {
	if !a.enabled.has(NonExistentClass) {
		return
	}
	for alias := range decl.Aliases() {
		if !alias.Imported() {
			a.typeClasses(subject{class: decl.Name(), name: alias.Name()}, head, types.Type{}, alias.Type(), InvalidDocblockTag)
		}
	}
}

func (a *Analyzer) collectUnknown(t types.Type) bool {
	if t.Kind() == types.KindOperator && t.Operator() == types.ClassOr {
		return false
	}
	if t.Kind() == types.KindAlias || t.Kind() == types.KindAppliedAlias {
		if body := a.expand(t); !types.Equal(body, t) {
			body.Walk(a.visitUnknown)
		}
		return true
	}
	if t.Kind() == types.KindTemplate && !a.infersAsPsalm() {
		t.Bound().Walk(a.visitUnknown)
		return true
	}
	if t.Kind() != types.KindNamed || seenClass(a.typeBuf[a.unknownFrom:], t.Class()) {
		return true
	}
	if k, ok := a.classNamed(t.Class()); ok && (miscased(k.Name(), t.Class()) || scoped(t.Class()) || k.Decl().Kind() == symbols.Trait) || !ok && a.expand(t).Kind() == types.KindNamed {
		a.typeBuf = append(a.typeBuf, t)
	}
	return true
}

func (a *Analyzer) finalParent(k codex.Class, head ast.Span) {
	parent := k.Decl().Parent()
	if parent == token.TextNone {
		return
	}
	if p, ok := a.classNamed(parent); ok && p.Decl().Kind() == symbols.Class && declaredFinal(p.Decl()) {
		a.report(named(ExtendFinalClass, head, p.Name()))
	}
}

func (a *Analyzer) ancestorMethod(anc codex.ClassLike, name string) (codex.Class, codex.Lookup, bool) {
	if anc.Kind() == symbols.Trait {
		return codex.Class{}, codex.Lookup{}, false
	}
	ak, ok := a.classNamed(anc.Name())
	if !ok {
		return codex.Class{}, codex.Lookup{}, false
	}
	look, ok := ak.Method(name)
	if !ok || look.Visibility() == symbols.Private || look.Member().Origin() != codex.Declared && !a.forwardsDocumented(ak, look.Member()) || !strings.EqualFold(look.Declaring().Name(), anc.Name()) {
		return codex.Class{}, codex.Lookup{}, false
	}
	return ak, look, true
}

func (a *Analyzer) forwardsDocumented(k codex.Class, m codex.Member) bool {
	if m.Origin() != codex.PseudoMethod || !a.infersAsPsalm() || k.Decl().Kind() != symbols.Class {
		return false
	}
	kind := MethodCall
	if m.Flags()&symbols.Static != 0 {
		kind = StaticCall
	}
	forward, ok := k.Method(magicCalls[kind])
	return ok && !a.cb.Builtin(forward.Member().File())
}

func (a *Analyzer) overrides(k codex.Class, look codex.Lookup, head ast.Span, broken bool) {
	ctor := strings.EqualFold(look.Name(), token.TextConstructor)
	nearest := a.inheritedFrom(k, look.Name())
	a.finalOverride(k, look, head)
	for anc := range k.Ancestors() {
		ak, parent, ok := a.ancestorMethod(anc, look.Name())
		if !ok {
			continue
		}
		if broken || anc.Kind() == symbols.Class && (!strings.EqualFold(anc.Name(), nearest) || ctor && parent.Member().Flags()&symbols.Abstract == 0) {
			continue
		}
		a.compatible(k, look, ak, parent, head)
	}
}

func (a *Analyzer) finalOverride(k codex.Class, look codex.Lookup, head ast.Span) {
	parent, ok := a.classNamed(k.Decl().Parent())
	if !ok {
		return
	}
	inherited, ok := parent.Method(look.Name())
	if !ok || !inherited.Final() && inherited.Member().Doc()&codex.Final == 0 || inherited.Visibility() == symbols.Private && !strings.EqualFold(look.Name(), token.TextConstructor) {
		return
	}
	owner := inherited.Declaring()
	if owner.Kind() == symbols.Trait {
		owner = parent.Decl()
	}
	a.report(member(OverrideFinalMethod, head, owner.Name(), look.Name()))
}

func (a *Analyzer) inheritedFrom(k codex.Class, method string) string {
	parent, ok := a.classNamed(k.Decl().Parent())
	if !ok {
		return token.TextNone
	}
	look, ok := parent.Method(method)
	if !ok {
		return token.TextNone
	}
	return look.Declaring().Name()
}

func (a *Analyzer) inContext(k, ak codex.Class, t types.Type) types.Type {
	if t.IsNil() {
		return t
	}
	var bind types.Mapping
	if types.HasTemplate(t) {
		args, _ := k.ArgsOf(ak.Name())
		bind = ak.Binding(a.arena, a.arena.Named(ak.Name(), types.Exact, args...))
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch {
		case atom.Kind() == types.KindNamed && atom.Late() != types.Exact && strings.EqualFold(atom.Class(), ak.Name()):
			args := make([]types.Type, atom.Len())
			for i := range args {
				args[i] = a.inContext(k, ak, atom.At(i))
			}
			return a.arena.Named(k.Name(), atom.Late(), args...), true
		case bind != nil:
			return bind(atom)
		}
		return types.Type{}, false
	})
}

func (a *Analyzer) checkable(t types.Type) bool {
	return !isUnknown(t) && !types.HasTemplate(t) && !a.anyOf(t, a.unknownClass)
}

func (a *Analyzer) unknownClass(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindNamed:
		return a.undeclaredClass(atom.Class())
	case types.KindIntersection:
		for part := range atom.Elems() {
			if a.unknownClass(part) {
				return true
			}
		}
		return false
	}
	return unresolved(atom)
}

func (a *Analyzer) unrelated(x, y types.Type) bool {
	if !a.checkable(x) || !a.checkable(y) || x.Kind() == types.KindNever || y.Kind() == types.KindNever {
		return false
	}
	return a.check.Disjoint(a.expand(x), a.expand(y))
}

func (a *Analyzer) disjointSignatures(x, y types.Type) bool {
	if a.unrelated(x, y) || inSomeBranch(x, y, a.disjointSignatures) || a.disjointItems(x, y) {
		return true
	}
	if x.Kind() != types.KindCallable || y.Kind() != types.KindCallable || !x.HasSignature() || !y.HasSignature() {
		return false
	}
	for i := range min(x.Len(), y.Len()) {
		if a.disjointSignatures(a.boundsOnly(x.At(i).ParamType()), a.boundsOnly(y.At(i).ParamType())) {
			return true
		}
	}
	return !x.Return().IsNil() && !y.Return().IsNil() && a.disjointSignatures(a.boundsOnly(x.Return()), a.boundsOnly(y.Return()))
}

// disjointItems tells whether only the empty array is of both types, which no signature means.
func (a *Analyzer) disjointItems(x, y types.Type) bool {
	return generalArray(x) && generalArray(y) &&
		(a.disjointSignatures(x.Key(), y.Key()) || a.disjointSignatures(x.Value(), y.Value()))
}

func (a *Analyzer) exceedsSignature(wide, narrow types.Type) bool {
	if a.features&FeatureReportMaybesInSignatures == 0 {
		return false
	}
	if a.missesConditional(wide, narrow) || !a.infersAsPsalm() && (a.missesBranch(wide, narrow) || inSomeBranch(wide, narrow, a.exceedsSignature)) {
		return true
	}
	replaced := isTemplate
	if a.infersAsPsalm() {
		replaced = declaredByMember
	}
	wide, narrow = a.expand(a.withBounds(wide, replaced)), a.expand(a.withBounds(narrow, replaced))
	if a.anyOf(wide, isConditional) || a.anyOf(narrow, isConditional) {
		return false
	}
	if a.anyOf(wide, a.unknownClass) || a.anyOf(narrow, a.unknownClass) || a.check.Contains(wide, narrow) {
		return false
	}
	return !a.infersAsPsalm() || !a.check.Contains(a.withBounds(wide, func(atom types.Type) bool { return isTemplate(atom) && unboundTemplate(atom) }), narrow)
}

// inSomeBranch tells whether two types that depend on the same question about an argument
// relate so for one of its answers.
func inSomeBranch(x, y types.Type, relate func(x, y types.Type) bool) bool {
	if !isConditional(x) || !isConditional(y) || !types.Equal(x.Subject(), y.Subject()) || !types.Equal(x.Target(), y.Target()) {
		return false
	}
	met, unmet := whereHeld(y)
	if x.Negated() {
		met, unmet = unmet, met
	}
	return relate(x.Then(), met) || relate(x.Else(), unmet)
}

// whereHeld gives what a conditional type is where its condition holds, and where it does not.
func whereHeld(t types.Type) (met, unmet types.Type) {
	if t.Negated() {
		return t.Else(), t.Then()
	}
	return t.Then(), t.Else()
}

func declaredByMember(atom types.Type) bool {
	return isTemplate(atom) && strings.Contains(atom.Owner(), token.TextDoubleColon)
}

// missesBranch tells whether a type that depends on an argument may come out as one that does
// not hold what an override gives whatever the argument is.
func (a *Analyzer) missesBranch(wide, narrow types.Type) bool {
	return a.anyOf(wide, isConditional) && a.anyOf(narrow, func(atom types.Type) bool {
		return !isConditional(atom) && !a.unknownClass(atom) && !a.holdsInEachBranch(wide, atom)
	})
}

func (a *Analyzer) holdsInEachBranch(wide, atom types.Type) bool {
	return a.anyOf(wide, func(part types.Type) bool {
		if isConditional(part) {
			return a.holdsInEachBranch(part.Then(), atom) && a.holdsInEachBranch(part.Else(), atom)
		}
		return a.unknownClass(part) || a.check.Contains(a.expand(part), a.expand(atom))
	})
}

func (a *Analyzer) missesConditional(wide, narrow types.Type) bool {
	return wide.Kind() == types.KindNamed && a.anyOf(narrow, func(atom types.Type) bool {
		switch atom.Kind() {
		case types.KindConditional:
			return a.missesConditional(wide, atom.Then()) || a.missesConditional(wide, atom.Else())
		case types.KindNamed:
		default:
			return false
		}
		lifted, ok := a.cb.Lift(a.arena, atom, wide.Class())
		if !ok {
			return false
		}
		for i := range min(wide.Len(), lifted.Len()) {
			if a.cb.Variance(wide.Class(), i) == types.Invariant && a.anyOf(wide.At(i), isConditional) && !a.anyOf(lifted.At(i), isConditional) {
				return true
			}
		}
		return false
	})
}

func (a *Analyzer) breaksInvariance(wide, narrow types.Type) bool {
	if wide.Kind() != types.KindNamed || narrow.Kind() != types.KindNamed || wide.Len() == 0 {
		return false
	}
	lifted, ok := a.cb.Lift(a.arena, narrow, wide.Class())
	if !ok {
		return false
	}
	for i := range min(wide.Len(), lifted.Len()) {
		if a.cb.Variance(wide.Class(), i) == types.Invariant && a.differ(wide.At(i), lifted.At(i)) {
			return true
		}
	}
	return false
}

func (a *Analyzer) differ(x, y types.Type) bool {
	if !a.checkable(x) || !a.checkable(y) || a.anyOf(x, undecidedArgument) || a.anyOf(y, undecidedArgument) {
		return false
	}
	x, y = a.expand(x), a.expand(y)
	return !a.check.Contains(x, y) || !a.check.Contains(y, x)
}

func undecidedArgument(atom types.Type) bool {
	_, _, projected := atom.Projection()
	return projected || isConditional(atom)
}

func (a *Analyzer) boundsOnly(t types.Type) types.Type { return a.withBounds(t, isTemplate) }

func (a *Analyzer) withBounds(t types.Type, replaced func(types.Type) bool) types.Type {
	return a.arena.Map(a.orMixed(t), func(atom types.Type) (types.Type, bool) {
		if !replaced(atom) {
			return atom, isTemplate(atom)
		}
		return a.withBounds(atom.Bound(), replaced), true
	})
}

func (a *Analyzer) compatible(k codex.Class, look codex.Lookup, ak codex.Class, parent codex.Lookup, head ast.Span) {
	subject := subject{class: k.Name(), name: look.Name()}
	m, p := look.Member(), parent.Member()
	nativeOnly := m.Flags()&symbols.Static != 0 && a.features&FeatureReportMaybesInSignatures == 0
	constructs := strings.EqualFold(look.Name(), token.TextConstructor)
	if a.enabled.has(IncompatibleReturnType) {
		child, inherited := a.memberType(look), a.inContext(k, ak, a.memberType(parent))
		if nativeOnly {
			child, inherited = look.Native(a.arena), a.inContext(k, ak, parent.Native(a.arena))
		}
		if inherited.Kind() != types.KindVoid && a.disjointSignatures(child, inherited) || a.breaksInvariance(inherited, child) || inherited.Kind() == types.KindNever && !isUnknown(child) && child.Kind() != types.KindNever ||
			!returnsNothing(inherited) && a.exceedsSignature(inherited, child) {
			a.report(Issue{Code: IncompatibleReturnType, Span: head, subject: subject, types: [2]types.Type{child, inherited}})
		}
	}
	if !a.enabled.has(IncompatibleParameterType) {
		return
	}
	for i := range min(m.NumParams(), p.NumParams()) {
		child, inherited := a.acceptedParamType(look, i), a.inContext(k, ak, a.acceptedParamType(parent, i))
		if m.Param(i).DocType().IsNil() && p.Origin() == codex.PseudoMethod && !m.Param(i).Native().IsNil() {
			child = look.InClass(a.arena, m.Param(i).Native())
		}
		if nativeOnly {
			child, inherited = look.InClass(a.arena, m.Param(i).Native()), a.inContext(k, ak, parent.InClass(a.arena, p.Param(i).Native()))
		}
		if a.disjointSignatures(child, inherited) || !constructs && (a.breaksInvariance(child, inherited) || a.exceedsSignature(child, inherited)) {
			a.report(Issue{Code: IncompatibleParameterType, Span: a.parameterSpan(m, i, head), subject: subject, name: m.Param(i).Name(), types: [2]types.Type{child, inherited}})
		}
	}
}

// acceptedParamType is what a parameter takes where it widens the native type and leaves the
// doc type to the method it overrides.
func (a *Analyzer) acceptedParamType(look codex.Lookup, i int) types.Type {
	return a.describedParam(look.InClass(a.arena, look.Member().Param(i).Native()), a.memberParamType(look, i))
}

func (a *Analyzer) parameterSpan(m codex.Member, i int, head ast.Span) ast.Span {
	if a.infersAsPsalm() && head == memberHead(m) {
		return m.Param(i).Span()
	}
	return head
}

func (a *Analyzer) markedOverride(groups ast.Nodes[ast.AttributeGroup]) bool {
	for _, g := range groups.All() {
		for _, attr := range g.Attrs().All() {
			if r, ok := codex.ClassNamed(attr.Name(), a.src); ok && strings.EqualFold(lexer.TrimLeadingSeparator(r.Name), token.TextOverride) {
				return true
			}
		}
	}
	return false
}

var overrideAttributeSince = [...]token.Version{symbols.Method: token.PHP83, symbols.Property: token.PHP85, symbols.Constant: token.PHP86, symbols.Case: token.PHP86}

func (a *Analyzer) overrideAttribute(k, in codex.Class, kind symbols.MemberKind, name string, marked bool, at ast.Span) {
	code := MissingOverrideAttribute
	if marked {
		code = InvalidOverrideAttribute
	}
	if !a.enabled.has(code) || !marked && (a.cb.Version() < overrideAttributeSince[kind] || k.Decl().Kind() == symbols.Trait || a.overridesImplicitly(k, kind, name)) {
		return
	}
	find := memberLookups[kind]
	own, declared := find(k, name)
	look, ok := find(in, name)
	if !ok || !declared || look.Member() != own.Member() || a.overridesInherited(in, look, find) == marked {
		return
	}
	if !marked || !a.inheritsUnknown(in) && !a.implementsUnknown(in) {
		a.reportFormatted(code, at, []any{memberSubject(in.Name(), look.Member())})
	}
}

func (a *Analyzer) overridesImplicitly(k codex.Class, kind symbols.MemberKind, name string) bool {
	if kind != symbols.Method {
		return false
	}
	if strings.EqualFold(name, token.TextToString) {
		return !implementsDirectly(k.Decl(), token.TextStringable)
	}
	return strings.EqualFold(name, token.TextConstructor)
}

func implementsDirectly(decl codex.ClassLike, name string) bool {
	for implemented := range decl.Interfaces() {
		if strings.EqualFold(implemented, name) {
			return true
		}
	}
	return false
}

func (a *Analyzer) overridesInherited(in codex.Class, look codex.Lookup, find func(codex.Class, string) (codex.Lookup, bool)) bool {
	if look.Member().Kind() == symbols.Method && strings.EqualFold(look.Name(), token.TextConstructor) {
		for range a.methodPrototypes(in, look) {
			return true
		}
		return false
	}
	for range a.prototypes(in, look.Member()) {
		return true
	}
	for name := range in.Decl().Traits() {
		if trait, ok := a.classNamed(name); ok {
			if required, ok := find(trait, look.Name()); ok && required.Member().Flags()&symbols.Abstract != 0 {
				return true
			}
		}
	}
	return false
}

func (a *Analyzer) unimplemented(k codex.Class, head ast.Span) {
	decl := k.Decl()
	if !a.reports(unimplementedCodes) || decl.Kind() == symbols.Interface {
		return
	}
	postpones := decl.Kind() == symbols.Class && decl.Flags()&symbols.Abstract != 0
	for look := range a.unchecked(k, unfinishedInheritance) {
		m := look.Member()
		private := look.Visibility() == symbols.Private && look.Declaring().Kind() == symbols.Trait
		if postpones && !private || private && a.inherits(k, look) {
			continue
		}
		if m.Origin() != codex.Declared {
			continue
		}
		if m.Kind() == symbols.Property {
			a.unimplementedHooks(k, look, head)
			continue
		}
		if m.Kind() != symbols.Method || !look.Abstract() {
			continue
		}
		owner := look.Declaring().Name()
		if (strings.EqualFold(owner, token.TextUnitEnum) || strings.EqualFold(owner, token.TextBackedEnum)) && descendsFromEnum(k) {
			continue
		}
		if a.enabled.has(UnimplementedAbstractMethod) && !a.inheritsUnknown(k) {
			a.report(member(UnimplementedAbstractMethod, head, k.Name(), look.Name()))
		}
	}
}

func (a *Analyzer) inherits(k codex.Class, look codex.Lookup) bool {
	parent, ok := a.classNamed(k.Decl().Parent())
	if !ok {
		return false
	}
	inherited, ok := parent.Method(look.Name())
	return ok && inherited.Member() == look.Member()
}

// hookNeeds collects, from the class outwards, the hooks its property still lacks.
type hookNeeds struct {
	provided, missing codex.StatedFlags
	getter, setter    string
}

func (n *hookNeeds) declaration(look codex.Lookup) {
	m, owner := look.Member(), look.Declaring()
	abstracts := m.Stated() & abstractHooks
	missing := abstracts &^ (n.provided | n.missing)
	n.missing |= missing
	if missing&codex.AbstractGetHook != 0 {
		n.getter = owner.Name()
	}
	if missing&codex.AbstractSetHook != 0 {
		n.setter = owner.Name()
	}
	if owner.Kind() == symbols.Interface {
		return
	}
	if m.Flags()&symbols.Unreadable == 0 {
		n.provided |= codex.AbstractGetHook &^ abstracts
	}
	if m.Flags()&symbols.Unwritable == 0 {
		n.provided |= codex.AbstractSetHook &^ abstracts
	}
}

// settled tells whether no declaration further out can add to what is known.
func (n *hookNeeds) settled() bool { return n.provided|n.missing == abstractHooks }

func (a *Analyzer) unimplementedHooks(k codex.Class, look codex.Lookup, head ast.Span) {
	if a.cb.Version() < token.PHP84 || !a.enabled.has(UnimplementedProperty) {
		return
	}
	needs := a.hooksLacked(k, look)
	if needs.getter != token.TextNone {
		a.breach(UnimplementedProperty, head, msgUnimplementedProperty, k.Name(), token.TextHookGet, needs.getter, look.Name())
	}
	if needs.setter != token.TextNone {
		a.breach(UnimplementedProperty, head, msgUnimplementedProperty, k.Name(), token.TextHookSet, needs.setter, look.Name())
	}
}

// hooksLacked tells which hooks of a property no declaration of it gives.
func (a *Analyzer) hooksLacked(k codex.Class, look codex.Lookup) hookNeeds {
	var needs hookNeeds
	needs.declaration(look)
	for _, interfaces := range [...]bool{false, true} {
		for anc := range k.Ancestors() {
			if needs.settled() {
				return needs
			}
			a.hooksSought++
			if (anc.Kind() == symbols.Interface) != interfaces {
				continue
			}
			ak, ok := a.classNamed(anc.Name())
			if !ok {
				continue
			}
			if inherited, ok := ak.Property(look.Name()); ok && inherited.Visibility() != symbols.Private && inherited.Member().Origin() == codex.Declared {
				needs.declaration(inherited)
			}
		}
	}
	return needs
}

func descendsFromEnum(k codex.Class) bool {
	if k.Decl().Kind() == symbols.Enum {
		return true
	}
	for anc := range k.Ancestors() {
		if anc.Kind() == symbols.Enum {
			return true
		}
	}
	return false
}

func (a *Analyzer) enumCases(k codex.Class) {
	backing := k.Decl().Backing()
	if k.Decl().Kind() != symbols.Enum || backing.IsNil() || !a.enabled.has(InvalidEnumCaseValue) {
		return
	}
	for m := range k.Decl().Members(a) {
		if m.Kind() != symbols.Case {
			continue
		}
		if value := a.expand(a.arena.Import(m.Value())); !isUnknown(value) && !a.check.Contains(backing, value) {
			a.report(typed(InvalidEnumCaseValue, m.NameSpan(), m.Name(), value))
		}
	}
}

func (a *Analyzer) docblockSignature(m codex.Member, inClass func(types.Type) types.Type, head ast.Span) {
	a.throwsTag(m, head)
	if !a.reports(signatureCodes) {
		return
	}
	subject := subject{name: m.Name()}
	for i := range m.NumParams() {
		p := m.Param(i)
		if doc := inClass(p.Documented()); p.Doc()&codex.TypedByProperty == 0 && a.beyondNative(p.Native(), doc) {
			a.report(Issue{Code: MismatchingDocblockParamType, Span: head, subject: subject, name: p.Name(), types: [2]types.Type{doc, p.Native()}})
		}
	}
	if doc := inClass(m.DocType()); (m.Kind() != symbols.Method || !codex.ImpliesReturn(m.Name())) && a.beyondNative(m.Native(), doc) {
		a.report(Issue{Code: MismatchingDocblockReturnType, Span: head, subject: subject, types: [2]types.Type{doc, m.Native()}})
	}
}

func unresolvedDoc(t types.Type) bool { return unresolved(t) || t.Kind() == types.KindOperator }

// beyondNative tells whether a docblock promises values that the native type of
// the same declaration refuses.
func (a *Analyzer) beyondNative(native, doc types.Type) bool {
	if isUnknown(native) || doc.IsNil() || isUnknown(doc) && !doc.Explicit() {
		return false
	}
	doc, native = a.expand(a.templateBounds(doc)), a.expand(a.arena.Import(native))
	if a.anyOf(doc, a.unknownClass) && !a.allOf(native, func(atom types.Type) bool { return isNull(atom) || notObject(atom.Kind()) }) {
		return false
	}
	return !a.anyOf(doc, unresolvedDoc) && !a.check.Contains(native, doc)
}

func (a *Analyzer) mismatched(native, doc types.Type) bool {
	if isUnknown(native) || isUnknown(doc) || a.anyOf(doc, a.unknownClass) {
		return false
	}
	doc = a.arena.Map(doc, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindTemplate {
			return types.Type{}, false
		}
		return a.orMixed(atom.Bound()), true
	})
	return a.accepts(a.arena.Import(native), doc) == acceptsNone
}

var parameterTags = [...]phpdoc.TagKind{phpdoc.TagParam, phpdoc.TagParamOut}

func (a *Analyzer) unknownParamTags(doc ast.Span, params ast.Nodes[ast.Param], at ast.Span) {
	if doc.End == doc.Start || !a.enabled.has(UnknownParamTag) {
		return
	}
	a.doc.Parse(a.src.Text, doc)
	for _, kind := range parameterTags {
		for t := range a.doc.TagsOf(kind) {
			if t.Variable.End == t.Variable.Start || t.Type.IsNil() {
				continue
			}
			if name := t.VariableName(a.src.Text); !hasParam(params, name, a.src.Text) {
				a.breach(UnknownParamTag, at, msgUnknownParamTag, kind, name)
			}
		}
	}
}

func (a *Analyzer) implicitlyNullableParams(params ast.Nodes[ast.Param]) {
	if a.cb.Version() < token.PHP84 {
		return
	}
	for _, p := range params.All() {
		if strings.EqualFold(ast.ClassName(a.src.Text, p.Default()), token.TextNull) && implicitlyNullable(p.Type(), a.src.Text) {
			a.report(named(ImplicitlyNullableParameter, p.Span(), ast.VariableName(a.src.Text, p.Var())))
		}
	}
}

func implicitlyNullable(t ast.Type, src string) bool {
	switch t.Kind() {
	case ast.KindNamedType:
		name := namedTypeText(t, src)
		return !strings.EqualFold(name, token.TextMixed) && !strings.EqualFold(name, token.TextNull)
	case ast.KindUnionType:
		for _, member := range ast.Narrow[ast.UnionType](t).Types().All() {
			if member.Kind() == ast.KindNamedType && strings.EqualFold(namedTypeText(member, src), token.TextNull) {
				return false
			}
		}
		return true
	}
	return false
}

func namedTypeText(t ast.Type, src string) string {
	return ast.Narrow[ast.NamedType](t).Name().Span().Text(src)
}

func hasParam(params ast.Nodes[ast.Param], name, src string) bool {
	for _, p := range params.All() {
		if ast.VariableName(src, p.Var()) == name {
			return true
		}
	}
	return false
}

func (a *Analyzer) defaults(where subject, declared types.Type, p codex.Param) {
	def := a.expand(a.arena.Import(p.Default()))
	if def.IsNil() || def.Kind() == types.KindNull || !a.enabled.has(InvalidParamDefault) || isUnknown(declared) || unresolved(def) {
		return
	}
	if a.accepts(a.boundsOnly(declared), def) != acceptsAll && !a.mismatched(p.Native(), declared) {
		a.report(Issue{Code: InvalidParamDefault, Span: p.Span(), subject: where, name: p.Name(), types: [2]types.Type{def, declared}})
	}
}

func (a *Analyzer) holdsDefault(property, def types.Type) bool {
	if a.infersAsPsalm() && !unresolved(property) {
		return a.accepts(property, def) == acceptsAll
	}
	return a.accepts(a.boundsOnly(property), def) != acceptsNone
}

// startsNull tells whether the null of a property that only a docblock types passes for the
// mark of a value that comes later, as PHPStan takes it.
func (a *Analyzer) startsNull(m codex.Member, def types.Type) bool {
	return m.Native().IsNil() && def.Kind() == types.KindNull && !a.infersAsPsalm() && !a.enabled.has(UnprovenWrite)
}

func (a *Analyzer) propertyDefault(k codex.Class, m codex.Member) {
	def := a.expand(a.arena.Import(m.Value()))
	if def.IsNil() || !a.enabled.has(InvalidPropertyDefault) || a.startsNull(m, def) || unresolved(def) {
		return
	}
	declared := m.Type()
	if look, ok := k.Property(m.Name()); ok && look.Member() == m {
		declared = a.memberType(look)
	}
	if isUnknown(declared) || a.holdsDefault(declared, def) {
		return
	}
	a.report(Issue{Code: InvalidPropertyDefault, Span: memberHead(m), subject: subject{name: k.Name()}, name: m.Name(), types: [2]types.Type{def, declared}})
}

const (
	requiresExtend    = "extend"
	requiresImplement = "implement"
	requirerTrait     = "trait"
	requirerInterface = "interface"
	requiredByUsing   = "the using class"
	requiredByImpl    = "the implementing class"
)

func (a *Analyzer) circularAliases(decl codex.ClassLike) {
	if !a.reports(codes(CircularTypeAlias)) {
		return
	}
	for alias := range decl.Aliases() {
		if !alias.Imported() && !alias.Type().IsNil() && a.unexpandedAlias(a.expand(a.arena.Alias(decl.Name(), alias.Name()))) {
			a.report(named(CircularTypeAlias, headOf(decl), alias.Name()))
		}
	}
}

func (a *Analyzer) unexpandedAlias(t types.Type) bool {
	found := false
	t.Walk(func(atom types.Type) bool {
		switch atom.Kind() {
		case types.KindAppliedAlias:
			found = a.declaredAlias(atom.Alias())
		case types.KindAlias:
			found = a.declaredAlias(atom)
		}
		return !found
	})
	return found
}

func (a *Analyzer) declaredAlias(ref types.Type) bool {
	k, ok := a.classNamed(ref.Class())
	if !ok {
		return false
	}
	_, declared := k.Decl().Alias(ref.Name())
	return declared
}

func (a *Analyzer) requirements(k codex.Class) {
	decl := k.Decl()
	if decl.Kind() == symbols.Trait || decl.Kind() == symbols.Interface || !a.reports(codes(MissingRequiredAncestor, DisallowedSubtype)) {
		return
	}
	head := headOf(decl)
	for anc := range k.Ancestors() {
		for h := range anc.Inherits() {
			switch {
			case h.Kind() == codex.InheritSealed:
				continue
			case anc.Kind() == symbols.Trait && h.Kind() == codex.InheritRequireExtends && !k.Extends(h.Name()):
				a.reportFormatted(MissingRequiredAncestor, head, []any{requirerTrait, anc.Name(), requiredByUsing, requiresExtend, h.Name()})
			case anc.Kind() == symbols.Trait && h.Kind() == codex.InheritRequireImplements && !k.Extends(h.Name()):
				a.reportFormatted(MissingRequiredAncestor, head, []any{requirerTrait, anc.Name(), requiredByUsing, requiresImplement, h.Name()})
			case anc.Kind() == symbols.Interface && h.Kind() == codex.InheritRequireExtends && !k.Extends(h.Name()):
				a.reportFormatted(MissingRequiredAncestor, head, []any{requirerInterface, anc.Name(), requiredByImpl, requiresExtend, h.Name()})
			}
		}
		if !a.allowedSubtype(k, anc) {
			a.reportFormatted(DisallowedSubtype, head, []any{k.Name(), anc.Name()})
		}
	}
}

func (a *Analyzer) allowedSubtype(k codex.Class, anc codex.ClassLike) bool {
	sealed := false
	for h := range anc.Inherits() {
		if h.Kind() != codex.InheritSealed {
			continue
		}
		sealed = true
		if k.Extends(h.Name()) {
			return true
		}
	}
	return !sealed
}
