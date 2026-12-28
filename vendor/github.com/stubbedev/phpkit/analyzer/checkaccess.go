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

type visibilityQuery struct {
	receiver codex.Class
	owner    codex.ClassLike
	kind     symbols.MemberKind
	name     string
}

func (a *Analyzer) visible(q visibilityQuery, v symbols.Visibility) bool {
	if v == symbols.Public {
		return true
	}
	switch a.vantage() {
	case vantageUnknown:
		return true
	case vantageOutside:
		return false
	}
	return a.visibleFrom(a.fn.class, q, v) || a.fn.outer != (codex.Class{}) && a.visibleFrom(a.fn.outer, q, v)
}

func (a *Analyzer) visibleFrom(scope codex.Class, q visibilityQuery, v symbols.Visibility) bool {
	if q.owner.Kind() == symbols.Trait {
		return scope.Extends(q.owner.Name()) || q.receiver.Extends(scope.Name())
	}
	if v == symbols.Private {
		return strings.EqualFold(scope.Name(), q.owner.Name())
	}
	if scope.Extends(q.owner.Name()) || a.cb.Extends(q.owner.Name(), scope.Name()) {
		return true
	}
	for anc := range q.receiver.Ancestors() {
		if scope.Extends(anc.Name()) && declaresMember(anc, q.kind, q.name) {
			return true
		}
	}
	return false
}

func declaresMember(c codex.ClassLike, kind symbols.MemberKind, name string) bool {
	for m := range c.Members() {
		if m.Kind() == kind && kind.CompareName(m.Name(), name) == 0 {
			return true
		}
	}
	return false
}

func (a *Analyzer) hidden(q visibilityQuery, v symbols.Visibility, magic string) bool {
	if a.visible(q, v) {
		return false
	}
	_, ok := q.receiver.Method(magic)
	return !ok
}

func (a *Analyzer) reachedProperty(k codex.Class, name, magic string) (codex.Lookup, bool) {
	look, ok := k.Property(name)
	if !ok || look.Visibility() == symbols.Public || look.Member().Flags()&symbols.Static != 0 || a.visible(propertyQuery(k, look), look.Visibility()) {
		return look, ok
	}
	if _, handled := k.Method(magic); handled {
		look, _ = look.Tagged()
	}
	return look, true
}

func propertyQuery(k codex.Class, look codex.Lookup) visibilityQuery {
	return visibilityQuery{receiver: k, owner: look.Declaring(), kind: symbols.Property, name: look.Name()}
}

func (a *Analyzer) methodAccess(k codex.Class, look codex.Lookup, at ast.Span) {
	q := visibilityQuery{receiver: k, owner: look.Declaring(), kind: symbols.Method, name: look.Name()}
	if a.enabled.has(InaccessibleMethod) && a.hidden(q, look.Visibility(), token.TextCall) {
		a.report(member(InaccessibleMethod, at, k.Name(), look.Name()))
	}
}

func (a *Analyzer) propertyRead(k codex.Class, look codex.Lookup, at ast.Span) {
	q := propertyQuery(k, look)
	if a.enabled.has(InaccessibleProperty) && !a.mayBeAbsent(look.Declaring()) && a.hidden(q, look.Visibility(), token.TextGet) {
		a.report(member(InaccessibleProperty, at, a.accessedClass(k, look), look.Name()))
	} else if look.Restrictions()&symbols.Unreadable != 0 {
		a.report(member(UnreadableProperty, at, k.Name(), look.Name()))
	}
}

func (a *Analyzer) propertyWritable(k codex.Class, look codex.Lookup, at ast.Span) bool {
	v := look.Visibility()
	if a.cb.Version() >= token.PHP84 {
		v = look.Member().SetVisibility()
	}
	q := propertyQuery(k, look)
	if a.visible(q, v) {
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
	q := visibilityQuery{receiver: k, owner: look.Declaring(), kind: symbols.Constant, name: look.Name()}
	if a.enabled.has(InaccessibleClassConstant) && !a.visible(q, look.Visibility()) {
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
		(slices.ContainsFunc(args, func(arg argument) bool { return arg.name != token.TextNone || unpacksNames(arg) }) ||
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
