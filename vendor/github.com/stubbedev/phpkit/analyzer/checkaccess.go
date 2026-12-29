package analyzer

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type vantage uint8

const (
	vantageUnknown vantage = iota
	vantageOutside
	vantageClass
)

func (a *Analyzer) vantage() vantage {
	switch {
	case a.fn.inClass && a.fn.class.Decl().Kind() == symbols.Trait:
		return vantageUnknown
	case a.fn.inClass:
		return vantageClass
	}
	return vantageOutside
}

// findMember finds a member of a class by its name, which may be inherited.
type findMember func(k codex.Class, name string) (codex.Lookup, bool)

// ownPrivate finds a private member that the code of a class has in the class itself.
func ownPrivate(k codex.Class, name string, find findMember) (codex.Lookup, bool) {
	look, ok := find(k, name)
	return look, ok && look.Visibility() == symbols.Private && ownCode(k, look)
}

// reachedOn gives the class whose member the code around reaches on an object of a class.
func (a *Analyzer) reachedOn(k codex.Class, name string, find findMember) codex.Class {
	if a.vantage() != vantageClass {
		return k
	}
	return reachedFrom(a.fn.class, k, name, find)
}

// reachedFrom gives the class whose member code of the scope reaches on an object of a class.
// To an ancestor that is the ancestor itself, where it has a private one of the name: what the
// object has instead does not replace that. The private ones of a trait are those of the
// classes that use it.
func reachedFrom(scope, k codex.Class, name string, find findMember) codex.Class {
	if scope.Decl().Kind() == symbols.Trait || strings.EqualFold(scope.Name(), k.Name()) || !k.Extends(scope.Name()) {
		return k
	}
	own, private := ownPrivate(scope, name, find)
	if !private {
		return k
	}
	if look, ok := find(k, name); ok && look.Member() == own.Member() && look.Declaring().Kind() != symbols.Trait {
		return k
	}
	return scope
}

func (a *Analyzer) visible(k codex.Class, look codex.Lookup, v symbols.Visibility) bool {
	if v == symbols.Public {
		return true
	}
	switch a.vantage() {
	case vantageUnknown:
		return true
	case vantageOutside:
		return false
	}
	return k.Shows(look, v, a.fn.class) || a.fn.outer != (codex.Class{}) && k.Shows(look, v, a.fn.outer)
}

func (a *Analyzer) hidden(k codex.Class, look codex.Lookup, v symbols.Visibility, magic string) bool {
	if a.visible(k, look, v) {
		return false
	}
	_, ok := k.Method(magic)
	return !ok
}

func (a *Analyzer) reachedProperty(k codex.Class, name, magic string) (codex.Lookup, bool) {
	look, ok := a.ownedProperty(k, name)
	if !ok || look.Visibility() == symbols.Public || look.Member().Flags()&symbols.Static != 0 || a.visible(k, look, look.Visibility()) {
		return look, ok
	}
	if _, handled := k.Method(magic); handled {
		return look.Tagged()
	}
	return look, true
}

// answers reports whether something of a class answers for a member that it does not declare.
type answers func(a *Analyzer, k codex.Class) bool

// owned gives a member that a class can have. A tag names none where nothing answers
// for it, so what a parent declares is left.
func (a *Analyzer) owned(k codex.Class, name string, find findMember, answered answers) (codex.Lookup, bool) {
	look, ok := find(k, name)
	if !ok || look.Member().Origin() == codex.Declared || answered(a, k) {
		return look, ok
	}
	parent, ok := a.classNamed(k.Decl().Parent())
	if !ok {
		return codex.Lookup{}, false
	}
	return a.owned(parent, name, find, answered)
}

func (a *Analyzer) ownedProperty(k codex.Class, name string) (codex.Lookup, bool) {
	return a.owned(k, name, codex.Class.Property, (*Analyzer).holdsUndeclared)
}

// holdsUndeclared reports whether an object of the class can have a property that
// it does not declare.
func (a *Analyzer) holdsUndeclared(k codex.Class) bool {
	if k.Decl().Kind() == symbols.Enum {
		return false
	}
	if a.cb.Version() < token.PHP82 {
		return true
	}
	for _, magic := range [...]string{token.TextGet, token.TextSet, token.TextIssetMethod} {
		if _, ok := k.Method(magic); ok {
			return true
		}
	}
	return a.takesDynamicProperties(k) || a.requires(k, (*Analyzer).holdsUndeclared)
}

// takesDynamicProperties reports whether a property may be created on an object of the class, which
// is deprecated for others.
func (a *Analyzer) takesDynamicProperties(k codex.Class) bool {
	return k.Extends(token.TextStdClass) || k.Extends(token.TextSimpleXMLElement) || lineage(k, allowsDynamicProperties) ||
		a.requires(k, (*Analyzer).takesDynamicProperties)
}

// answersCalls reports whether __call() runs for a method that an object of the class lacks.
func (a *Analyzer) answersCalls(k codex.Class) bool {
	_, ok := declaredMethod(k, token.TextCall)
	return ok || a.requires(k, (*Analyzer).answersCalls)
}

// answersStaticCalls reports whether a static call from here of a method that the class
// lacks runs __callStatic(), or __call() on the object of the code around.
func (a *Analyzer) answersStaticCalls(k codex.Class) bool {
	if _, ok := declaredMethod(k, token.TextCallStatic); ok {
		return true
	}
	return a.fn.inClass && !a.fn.static && a.withinHierarchyOf(k) && a.answersCalls(k) || a.requires(k, (*Analyzer).answersStaticCalls)
}

// requires reports whether a class that every user of the class has to extend answers.
func (a *Analyzer) requires(k codex.Class, answered answers) bool {
	if a.requiresOne(k.Decl(), answered) {
		return true
	}
	for ancestor := range k.Ancestors() {
		if a.requiresOne(ancestor, answered) {
			return true
		}
	}
	return false
}

func (a *Analyzer) requiresOne(c codex.ClassLike, answered answers) bool {
	for h := range c.Inherits() {
		if h.Kind() != codex.InheritRequireExtends {
			continue
		}
		if required, ok := a.classNamed(h.Name()); !ok || answered(a, required) {
			return true
		}
	}
	return false
}

func (a *Analyzer) methodAccess(k codex.Class, look codex.Lookup, at ast.Span) {
	if a.enabled.has(InaccessibleMethod) && a.hidden(k, look, look.Visibility(), token.TextCall) {
		a.report(member(InaccessibleMethod, at, k.Name(), look.Name()))
	}
}

func (a *Analyzer) propertyRead(k codex.Class, look codex.Lookup, at ast.Span) {
	if a.enabled.has(InaccessibleProperty) && !a.mayBeAbsent(look.Declaring()) && a.hidden(k, look, look.Visibility(), token.TextGet) {
		a.report(member(InaccessibleProperty, at, a.accessedClass(k, look), look.Name()))
	} else if look.Restrictions()&symbols.Unreadable != 0 {
		a.report(member(UnreadableProperty, at, k.Name(), look.Name()))
	}
}

func (a *Analyzer) hiddenForWrites(k codex.Class, look codex.Lookup) bool {
	return a.visible(k, look, look.Visibility()) && !a.visible(k, look, look.Member().SetVisibility())
}

func (a *Analyzer) propertyWritable(k codex.Class, look codex.Lookup, at ast.Span) bool {
	v := look.Visibility()
	if a.cb.Version() >= token.PHP84 {
		v = look.Member().SetVisibility()
	}
	if a.visible(k, look, v) {
		if look.Restrictions()&symbols.Unwritable != 0 {
			a.report(member(UnwritableProperty, at, k.Name(), look.Name()))
		}
		return true
	}
	if _, magic := k.Method(token.TextSet); !magic && a.enabled.has(InaccessibleProperty) {
		a.report(member(InaccessibleProperty, at, a.accessedClass(k, look), look.Name()))
	}
	return false
}

func (a *Analyzer) accessedClass(k codex.Class, look codex.Lookup) string {
	if look.Member().Flags()&symbols.Static == 0 {
		return k.Name()
	}
	declaring := look.Declaring()
	if declaring.Kind() == symbols.Trait {
		if user, ok := traitUser(k, a.cb.TraitUsers(declaring.Name())); ok {
			return user.Name()
		}
	}
	return declaring.Name()
}

func (a *Analyzer) constantAccess(k codex.Class, look codex.Lookup, at ast.Span) {
	if a.enabled.has(InaccessibleClassConstant) && !a.visible(k, look, look.Visibility()) {
		a.report(member(InaccessibleClassConstant, at, k.Name(), look.Name()))
	}
}

func (a *Analyzer) staticAccess(k codex.Class, look codex.Lookup, at ast.Span, s *scope) {
	if look.Member().Flags()&symbols.Static != 0 || !a.enabled.has(StaticCallToInstanceMethod) {
		return
	}
	switch a.vantage() {
	case vantageUnknown:
		return
	case vantageClass:
		if _, this := s.get(token.TextThis); this && a.fn.class.Extends(k.Name()) {
			return
		}
	}
	a.report(member(StaticCallToInstanceMethod, at, k.Name(), look.Name()))
}

func instantiatedBySubclass(k codex.Class) bool {
	decl := k.Decl()
	return decl.Kind() == symbols.Interface || decl.Flags()&symbols.Abstract != 0
}

func (a *Analyzer) abstractCalled(ref ast.Expr, k codex.Class, look codex.Lookup, at ast.Span, s *scope) bool {
	if !a.enabled.has(AbstractMethodCall) || a.inTrait() {
		return false
	}
	if class, named := codex.ClassOf(ref, a.src); !named || class.Late == types.Static {
		return false
	}
	if declared, ok := k.Method(look.Name()); ok {
		look = declared
	}
	m := look.Member()
	if m.Origin() != codex.Declared || !instantiatedBySubclass(k) || m.Flags()&symbols.Abstract == 0 && look.Declaring().Kind() != symbols.Interface {
		return false
	}
	if _, this := s.get(token.TextThis); m.Flags()&symbols.Static == 0 && !this {
		return false
	}
	a.breach(AbstractMethodCall, at, msgAbstractCall, look.Declaring().Name(), look.Name())
	return true
}

func (a *Analyzer) readonlyWrite(k codex.Class, look codex.Lookup, receiver types.Type, at ast.Span) {
	m := look.Member()
	code := readonlyCode(look)
	native := code == ReadonlyPropertyWrite
	if !native && !documentedReadonly(look) || !a.reportable(Issue{Code: code, Span: at}) {
		return
	}
	switch a.vantage() {
	case vantageUnknown:
		return
	case vantageClass:
		if !a.readonlyInitializer(look, native) {
			break
		}
		switch a.initializing(receiver, native) {
		case initializesOwn:
			return
		case initializesNothing:
			if !native && m.Doc()&codex.AllowPrivateMutation != 0 || isThisType(receiver) && a.runsOnlyInConstructor() {
				return
			}
		}
	}
	a.report(member(code, at, k.Name(), look.Name()))
}

func readonlyCode(look codex.Lookup) Code {
	if look.Member().Flags()&symbols.Readonly != 0 {
		return ReadonlyPropertyWrite
	}
	return ReadonlyDocWrite
}

func documentedReadonly(look codex.Lookup) bool {
	m := look.Member()
	return m.Origin() == codex.Declared && m.Flags()&symbols.Static == 0 && (m.Doc()&codex.Readonly != 0 || look.Declaring().Doc()&codex.Immutable != 0)
}

func (a *Analyzer) readonlyInitializer(look codex.Lookup, native bool) bool {
	declaring, scope := look.Declaring(), a.fn.class
	if strings.EqualFold(scope.Name(), declaring.Name()) {
		return true
	}
	if declaring.Kind() == symbols.Trait || native && a.cb.Version() >= token.PHP84 && look.Member().SetVisibility() != symbols.Private {
		return scope.Extends(declaring.Name())
	}
	return false
}

type initialization uint8

const (
	initializesNothing initialization = iota
	initializesOther
	initializesOwn
)

func (a *Analyzer) initializing(receiver types.Type, native bool) initialization {
	name := a.fn.subject.name
	if name == token.TextFunction {
		name = a.walking.current
	}
	clones := native && a.cb.Version() >= token.PHP83 && strings.EqualFold(name, token.TextCloneMethod)
	switch {
	case !clones && !strings.EqualFold(name, token.TextConstructor) && !strings.EqualFold(name, token.TextUnserializeMethod):
		return initializesNothing
	case isThisType(receiver):
		return initializesOwn
	}
	return initializesOther
}

var namedArgumentCodes = codes(InvalidNamedArgument, MissingArgument, SkippedArgument, DuplicateArgument, DisallowedNamedArgument)

func callsByName(c callee, pairs []pairing, args []argument) bool {
	return !slices.ContainsFunc(c.params, func(p parameter) bool { return p.name == token.TextNone }) &&
		(slices.ContainsFunc(args, func(arg argument) bool { return arg.named() || unpacksNames(arg) }) ||
			slices.ContainsFunc(pairs, func(m pairing) bool { return m.arg.name != token.TextNone }))
}

func unpacksNames(arg argument) bool {
	for range unpackedNames(arg) {
		return true
	}
	return false
}

func unpackedNames(arg argument) iter.Seq[string] {
	return func(yield func(string) bool) {
		if !arg.unpack || arg.typ.IsNil() || arg.typ.IsUnion() || arg.typ.Kind() != types.KindShape {
			return
		}
		for i := range arg.typ.Len() {
			item := arg.typ.At(i)
			if name, named := item.Key().StringValue(); named && !item.Optional() && !yield(name) {
				return
			}
		}
	}
}

func (a *Analyzer) namedArguments(c callee, args []argument, pairs []pairing, at ast.Span) {
	if !a.reports(namedArgumentCodes) {
		return
	}
	complete := true
	for _, arg := range args {
		switch {
		case arg.unpack:
			complete = complete && a.allOf(arg.typ, types.IsSealedShape)
			for name := range unpackedNames(arg) {
				if !slices.ContainsFunc(pairs, func(m pairing) bool { return m.arg.span == arg.span && m.arg.name == name }) {
					a.report(member(InvalidNamedArgument, arg.span, c.subject.String(), name))
				}
			}
		case arg.name == token.TextNone:
		default:
			if !slices.ContainsFunc(pairs, func(m pairing) bool { return m.arg.span == arg.span }) {
				a.report(member(InvalidNamedArgument, arg.span, c.subject.String(), arg.name))
			}
			if takesPositions(c) {
				a.report(Issue{Code: DisallowedNamedArgument, Span: arg.span, subject: c.subject, name: token.TextVariablePrefix + arg.name})
			}
		}
	}
	for i, m := range pairs {
		if m.param.flags&symbols.Variadic == 0 && hasPair(pairs[:i], m.param.name) {
			a.report(Issue{Code: DuplicateArgument, Span: m.arg.span, subject: c.subject, name: m.param.name})
		}
	}
	a.namedMaybe(c, args, pairs, at)
	last := lastPassed(c.params, pairs)
	for i, p := range c.params {
		switch {
		case !complete || p.flags&symbols.Variadic != 0 || hasPair(pairs, p.name):
		case p.flags&symbols.Optional == 0:
			a.report(Issue{Code: MissingArgument, Span: at, subject: c.subject, name: p.name})
		case i < last && !p.def.IsNil() && isUnknown(p.def) && a.cb.Builtin(c.member.File()):
			a.report(Issue{Code: SkippedArgument, Span: at, subject: c.subject, name: p.name})
		}
	}
}

func (a *Analyzer) namedMaybe(c callee, args []argument, pairs []pairing, at ast.Span) {
	if !a.reports(codes(UnprovenCall)) {
		return
	}
	for _, p := range c.params {
		if p.flags&(symbols.Optional|symbols.Variadic) != 0 {
			continue
		}
		for _, arg := range args {
			if !arg.unpack {
				continue
			}
			item := itemOf(arg.typ, a.arena.StringLit(p.name))
			if !item.IsNil() && item.Optional() || !types.IsSealedShape(arg.typ) && !hasPair(pairs, p.name) {
				a.unprovenCall(c.subject, at)
				return
			}
		}
	}
}

func lastPassed(params []parameter, pairs []pairing) int {
	for i, p := range slices.Backward(params) {
		if p.flags&symbols.Variadic == 0 && hasPair(pairs, p.name) {
			return i
		}
	}
	return 0
}

func hasPair(pairs []pairing, name string) bool {
	return slices.ContainsFunc(pairs, func(m pairing) bool { return m.param.name == name })
}

func (a *Analyzer) instantiable(k codex.Class, late types.Late, at ast.Span) {
	if late == types.Static {
		return
	}
	decl := k.Decl()
	switch {
	case decl.Kind() == symbols.Interface:
		a.report(named(InterfaceInstantiation, at, k.Name()))
	case decl.Kind() == symbols.Enum:
		a.report(named(EnumInstantiation, at, k.Name()))
	case decl.Kind() == symbols.Class && decl.Flags()&symbols.Abstract != 0:
		a.report(named(AbstractInstantiation, at, k.Name()))
	}
}
