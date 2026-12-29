package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type attributeTarget uint8

const (
	targetClass attributeTarget = 1 << iota
	targetFunction
	targetMethod
	targetProperty
	targetClassConstant
	targetParameter
	targetConstant
	attributeRepeatable
	targetAll = attributeRepeatable - 1
)

const (
	placeClass                 = "a class"
	placeReadonlyClass         = "a readonly class"
	placeAbstractClass         = "an abstract class"
	placeAbstractReadonlyClass = "an abstract readonly class"
	placeTrait                 = "a trait"
	placeInterface             = "an interface"
	placeEnum                  = "an enum"
	placeFunction              = "a function"
	placeMethod                = "a method"
	placeConstructor           = "a constructor"
	placeClone                 = "a __clone method"
	placeHook                  = "a property hook"
	placeProperty              = "a property"
	placeClassConstant         = "a class constant"
	placeParameter             = "a parameter"
	placePromoted              = "a promoted property"
	placeConstant              = "a constant"
)

var laterAttributes = [...]struct {
	class string
	flags attributeTarget
}{
	{token.TextReturnTypeChange, targetMethod},
	{token.TextDynamicProperties, targetClass},
	{token.TextSensitiveParam, targetParameter},
	{token.TextOverride, targetMethod | targetProperty},
	{token.TextDeprecatedClass, targetClass | targetFunction | targetMethod | targetClassConstant | targetConstant},
	{token.TextNoDiscard, targetFunction | targetMethod},
	{token.TextDelayedTargets, targetAll},
}

func laterAttribute(class string) (attributeTarget, bool) {
	for _, later := range laterAttributes {
		if strings.EqualFold(later.class, class) {
			return later.flags, true
		}
	}
	return 0, false
}

type attributePlace struct {
	target      attributeTarget
	name        string
	bars        func(class string) bool
	overridable token.Version
}

func (a *Analyzer) attributesOn(groups ast.Nodes[ast.AttributeGroup], at attributePlace) {
	if groups.Len() == 0 {
		return
	}
	for g, group := range groups.All() {
		for i, attr := range group.Attrs().All() {
			ref, ok := codex.ClassNamed(attr.Name(), a.src)
			if !ok {
				continue
			}
			class := lexer.TrimLeadingSeparator(ref.Name)
			if a.barred(class, at) {
				a.reportFormatted(InvalidAttributeTarget, attr.Span(), []any{class, at.name})
				continue
			}
			k, ok := a.classNamed(class)
			if !ok {
				if flags, later := laterAttribute(class); later {
					a.attributeTargeted(attr, class, flags, at, a.attributeBefore(groups, g, i, class))
				} else {
					a.report(named(NonExistentClass, attr.Span(), class))
				}
				continue
			}
			flags, ok := a.attributeFlags(k)
			if !ok {
				a.report(named(NotAnAttribute, attr.Span(), k.Name()))
				continue
			}
			a.attributeTargeted(attr, k.Name(), flags, at, a.attributeBefore(groups, g, i, class))
			a.classNameCase(k, class, attr.Name().Span())
			a.instantiable(k, types.Exact, attr.Span())
			a.classUsed(k, attr.Span())
			a.attributeCall(attr, k)
		}
	}
}

func (a *Analyzer) attributeTargeted(attr ast.Attribute, class string, flags attributeTarget, at attributePlace, repeated bool) {
	if flags&at.target == 0 {
		a.reportFormatted(InvalidAttributeTarget, attr.Span(), []any{class, at.name})
	}
	if repeated && flags&attributeRepeatable == 0 {
		a.report(named(RepeatedAttribute, attr.Span(), class))
	}
}

func (a *Analyzer) attributeFlags(k codex.Class) (attributeTarget, bool) {
	if k.Decl().Kind() != symbols.Class {
		return 0, false
	}
	for attr := range k.Decl().Attributes() {
		if !strings.EqualFold(attr.Name(), token.TextAttributeClass) {
			continue
		}
		args := attr.Args()
		if args.Len() == 0 {
			return targetAll, true
		}
		if flags := a.expand(a.arena.Import(args.At(0).Value())); flags.Kind() == types.KindIntLit {
			return attributeTarget(flags.IntValue()), true
		}
		return targetAll | attributeRepeatable, true
	}
	return 0, false
}

func (a *Analyzer) attributeBefore(groups ast.Nodes[ast.AttributeGroup], g, i int, class string) bool {
	for h, group := range groups.All() {
		for j, attr := range group.Attrs().All() {
			if h == g && j == i {
				return false
			}
			if ref, ok := codex.ClassNamed(attr.Name(), a.src); ok && strings.EqualFold(lexer.TrimLeadingSeparator(ref.Name), class) {
				return true
			}
		}
	}
	return false
}

func (a *Analyzer) attributeCall(attr ast.Attribute, k codex.Class) {
	a.outsideBodies(token.TextNone, func(s *scope) {
		object := a.instanceOf(k, types.Exact)
		args := a.arguments(attr.Args(), s, a.declaredMethod(MethodCall, k, object, token.TextConstructor, attr.Span()))
		defer a.dropArguments(args)
		if ctor, ok := k.Method(token.TextConstructor); ok {
			defer a.dropBinds(len(a.keptBinds))
			a.constructorCalled(k, ctor, object, args, attr.Span())
			return
		}
		a.constructorless(k, types.Exact, args, attr.Span())
	})
}

func (a *Analyzer) outsideBodies(of string, run func(*scope)) {
	s := a.enterBody()
	defer a.leaveBody(s)
	f := function{subject: subject{name: of}}
	if k := a.declaring; k != (codex.Class{}) {
		f.subject.class, f.class, f.inClass = k.Name(), k, true
		if a.walking.class == k {
			f.trait = a.walking.trait
		}
	}
	a.inFunction(f, func() { run(s) })
}

func (a *Analyzer) barred(class string, at attributePlace) bool {
	return at.bars != nil && at.bars(class) || a.cb.Version() < at.overridable && strings.EqualFold(class, token.TextOverride)
}

func (a *Analyzer) classAttributes(k codex.Class, groups ast.Nodes[ast.AttributeGroup]) {
	if groups.Len() == 0 {
		return
	}
	at := attributePlace{target: targetClass, name: placeClass}
	fixed := true
	uninstantiable := k.Decl().Kind() != symbols.Class || k.Decl().Flags()&symbols.Abstract != 0
	switch decl := k.Decl(); {
	case decl.Kind() == symbols.Interface:
		at.name = placeInterface
	case decl.Kind() == symbols.Enum:
		at.name = placeEnum
	case decl.Kind() == symbols.Trait:
		at.name = placeTrait
	case decl.Flags()&symbols.Readonly != 0:
		at.name = placeReadonlyClass
		if uninstantiable {
			at.name = placeAbstractReadonlyClass
		}
	case uninstantiable:
		at.name, fixed = placeAbstractClass, false
	default:
		fixed = false
	}
	deprecable := k.Decl().Kind() == symbols.Trait && a.cb.Version() >= token.PHP85
	at.bars = func(class string) bool {
		return !deprecable && strings.EqualFold(class, token.TextDeprecatedClass) || fixed && strings.EqualFold(class, token.TextDynamicProperties) ||
			uninstantiable && strings.EqualFold(class, token.TextAttributeClass)
	}
	a.attributesOn(groups, at)
}

func (a *Analyzer) memberAttributes(m ast.Member) {
	switch m.Kind() {
	case ast.KindClassConst:
		a.attributesOn(ast.Narrow[ast.ClassConst](m).Attrs(), attributePlace{target: targetClassConstant, name: placeClassConstant, overridable: token.PHP86})
	case ast.KindEnumCase:
		a.attributesOn(ast.Narrow[ast.EnumCase](m).Attrs(), attributePlace{target: targetClassConstant, name: placeClassConstant, overridable: token.PHP86})
	case ast.KindProperty:
		p := ast.Narrow[ast.Property](m)
		a.attributesOn(p.Attrs(), attributePlace{target: targetProperty, name: placeProperty, overridable: token.PHP85})
		a.hookAttributes(p.Hooks())
	case ast.KindMethod:
		method := ast.Narrow[ast.Method](m)
		at := attributePlace{target: targetMethod, name: placeMethod}
		switch name := method.Name().Span().Text(a.src.Text); {
		case strings.EqualFold(name, token.TextConstructor):
			at.name, at.bars = placeConstructor, isNoDiscard
		case strings.EqualFold(name, token.TextCloneMethod):
			at.name, at.bars = placeClone, isNoDiscard
		}
		a.attributesOn(method.Attrs(), at)
	}
}

func isNoDiscard(class string) bool { return strings.EqualFold(class, token.TextNoDiscard) }

func (a *Analyzer) hookAttributes(hooks ast.Nodes[ast.PropertyHook]) {
	for _, h := range hooks.All() {
		a.attributesOn(h.Attrs(), attributePlace{target: targetMethod, name: placeHook, bars: isNoDiscard})
	}
}

func (a *Analyzer) paramAttributes(p ast.Param) {
	at := attributePlace{target: targetParameter, name: placeParameter}
	if p.Modifiers().Len() > 0 || p.Hooks().Len() > 0 {
		at = attributePlace{target: targetParameter | targetProperty, name: placePromoted, overridable: token.PHP85}
	}
	a.attributesOn(p.Attrs(), at)
	a.hookAttributes(p.Hooks())
}
