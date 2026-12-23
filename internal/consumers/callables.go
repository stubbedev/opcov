package consumers

import (
	"iter"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	closureClass = `Closure`
	pairElements = 2
	pairHolder   = 0
	pairMethod   = 1
)

type acceptance uint8

const (
	acceptsOther acceptance = iota
	acceptsCallable
	acceptsUnknown
)

func certainty(acceptances []acceptance, open bool) (target.Resolution, bool) {
	unknown := open
	for _, a := range acceptances {
		switch a {
		case acceptsCallable:
			return target.Typed, true
		case acceptsUnknown:
			unknown = true
		}
	}
	return target.ByName, unknown
}

func declaredAcceptance(cb *codex.Codebase, dst *types.Arena, declared types.Type) acceptance {
	if declared.IsNil() {
		return acceptsUnknown
	}
	if takesCallable(cb.Expand(dst, declared)) {
		return acceptsCallable
	}
	return acceptsOther
}

func takesCallable(t types.Type) bool {
	for atom := range t.Atoms() {
		if callableAtom(atom) {
			return true
		}
	}
	return false
}

func callableAtom(t types.Type) bool {
	switch t.Kind() {
	case types.KindCallable:
		return true
	case types.KindNamed:
		return strings.EqualFold(t.Class(), closureClass)
	case types.KindString:
		return t.StringFlags()&types.CallableString != 0
	case types.KindShape:
		return callableShape(t)
	case types.KindTemplate:
		return takesCallable(t.Bound())
	}
	return false
}

func shapePair(t types.Type) (types.Type, types.Type, bool) {
	if t.Kind() != types.KindShape {
		return types.Type{}, types.Type{}, false
	}
	var holder, method types.Type
	for item := range t.Elems() {
		if key := item.Key(); key.Kind() == types.KindIntLit {
			switch key.IntValue() {
			case pairHolder:
				holder = item.Value()
			case pairMethod:
				method = item.Value()
			}
		}
	}
	return holder, method, !holder.IsNil() && !method.IsNil()
}

func callableShape(t types.Type) bool {
	holder, method, ok := shapePair(t)
	return ok && anyAtom(holder, func(atom types.Type) bool {
		switch atom.Kind() {
		case types.KindNamed, types.KindObject, types.KindClassString, types.KindClassStringLit:
			return true
		}
		return false
	}) && anyAtom(method, func(atom types.Type) bool {
		return atom.Kind() == types.KindString || atom.Kind() == types.KindStringLit
	})
}

func anyAtom(t types.Type, matches func(types.Type) bool) bool {
	for atom := range t.Atoms() {
		if matches(atom) {
			return true
		}
	}
	return false
}

func bareName(name string) string { return strings.TrimPrefix(name, token.TextVariablePrefix) }

type slot struct {
	position int
	name     string
}

func (s slot) param(member codex.Member) (codex.Param, bool) {
	var last codex.Param
	i := 0
	for param := range member.Params() {
		if s.name == "" && i == s.position || s.name != "" && strings.EqualFold(bareName(param.Name()), s.name) {
			return param, true
		}
		last = param
		i++
	}
	if s.name == "" && i > 0 && last.Flags()&symbols.Variadic != 0 {
		return last, true
	}
	return codex.Param{}, false
}

func assertsCallable(member codex.Member, param codex.Param) bool {
	for assertion := range member.Assertions() {
		if assertion.Kind() == codex.AssertsIfTrue && !assertion.Negated() &&
			bareName(assertion.Target()) == bareName(param.Name()) && takesCallable(assertion.Type()) {
			return true
		}
	}
	return false
}

func argumentAcceptance(cb *codex.Codebase, dst *types.Arena, member codex.Member, s slot) (acceptance, bool) {
	param, ok := s.param(member)
	if !ok {
		return 0, false
	}
	if assertsCallable(member, param) {
		return acceptsCallable, true
	}
	return declaredAcceptance(cb, dst, param.Type()), true
}

type body interface {
	returns() acceptance
	nativeReturn() ([]types.Type, bool)
	parameter(name string) acceptance
}

type unknownBody struct{}

func (unknownBody) returns() acceptance                { return acceptsUnknown }
func (unknownBody) nativeReturn() ([]types.Type, bool) { return nil, true }
func (unknownBody) parameter(string) acceptance        { return acceptsUnknown }

type declaredBody struct {
	cb     *codex.Codebase
	dst    *types.Arena
	member codex.Member
}

func (b declaredBody) returns() acceptance {
	return declaredAcceptance(b.cb, b.dst, b.member.Type())
}

func (b declaredBody) nativeReturn() ([]types.Type, bool) { return present(b.member.Native()), false }

func (b declaredBody) parameter(name string) acceptance {
	param, ok := slot{name: name}.param(b.member)
	if !ok {
		return acceptsUnknown
	}
	return declaredAcceptance(b.cb, b.dst, param.Type())
}

type closureBody struct {
	cb       *codex.Codebase
	dst      *types.Arena
	callable types.Type
	native   types.Type
	params   ast.Nodes[ast.Param]
	src      string
}

func (b closureBody) returns() acceptance {
	return declaredAcceptance(b.cb, b.dst, b.native)
}

func (b closureBody) nativeReturn() ([]types.Type, bool) { return present(b.native), false }

func present(t types.Type) []types.Type {
	if t.IsNil() {
		return nil
	}
	return []types.Type{t}
}

func (b closureBody) parameter(name string) acceptance {
	if b.callable.Kind() != types.KindCallable {
		return acceptsUnknown
	}
	for i, param := range b.params.All() {
		if ast.VariableName(b.src, param.Var()) != name {
			continue
		}
		if param.Type().IsNil() || i >= b.callable.Len() {
			return acceptsUnknown
		}
		return declaredAcceptance(b.cb, b.dst, b.callable.At(i).ParamType())
	}
	return acceptsUnknown
}

func mayBeText(e ast.Expr, src string) bool {
	switch e.Kind() {
	case ast.KindClosure, ast.KindArrowFunction, ast.KindArray, ast.KindList:
		return false
	case ast.KindLiteral:
		kind := ast.Narrow[ast.Literal](e).Token()
		return kind != token.IntegerLiteral && kind != token.FloatLiteral
	}
	return !valueKeyword(e, src)
}

func valueKeyword(e ast.Expr, src string) bool {
	if e.Kind() != ast.KindConstFetch {
		return false
	}
	switch strings.ToLower(lexer.TrimLeadingSeparator(e.Span().Text(src))) {
	case token.TextTrue, token.TextFalse, token.TextNull:
		return true
	}
	return false
}

func callablePair(e ast.Expr, src string) (ast.Expr, ast.Expr, bool) {
	array, ok := ast.As[ast.Array](e)
	if !ok || array.Items().Len() != pairElements {
		return ast.Expr{}, ast.Expr{}, false
	}
	holder, method := array.Items().At(pairHolder), array.Items().At(pairMethod)
	for _, item := range []ast.ArrayItem{holder, method} {
		if !item.Key().IsNil() || item.Unpack() || !mayBeText(item.Value(), src) {
			return ast.Expr{}, ast.Expr{}, false
		}
	}
	return holder.Value(), method.Value(), true
}

func (c *collector) place(value ast.Expr, p position) {
	references := c.callable(value)
	if len(references) == 0 {
		return
	}
	floor, placed := p.accepts()
	if !placed {
		return
	}
	for _, reference := range references {
		c.pushFloored(value.Node(), reference, floor)
	}
}

func (c *collector) callable(value ast.Expr) []Reference {
	if holder, method, ok := callablePair(value, c.source.Src); ok {
		return c.pairUse(holder, method)
	}
	if value.Kind() == ast.KindLiteral {
		if text, ok := ast.StringValue(value, c.source.Src); ok {
			return c.textCallable(text)
		}
	}
	if !holdsValue(value) || valueKeyword(value, c.source.Src) {
		return nil
	}
	return c.valueCallable(c.typeOf(value.ID()))
}

type callbackForm uint8

const (
	namesFunction callbackForm = iota
	namesStatic
	namesInstance
)

type textCallback struct {
	form  callbackForm
	class string
	name  string
}

func parseCallback(text string) textCallback {
	text = lexer.TrimLeadingSeparator(text)
	if class, method, ok := strings.Cut(text, routes.ActionSeparator); ok {
		return textCallback{form: namesInstance, class: class, name: method}
	}
	if class, method, ok := strings.Cut(text, token.TextDoubleColon); ok {
		return textCallback{form: namesStatic, class: class, name: method}
	}
	return textCallback{form: namesFunction, name: text}
}

func (c *collector) textCallable(text string) []Reference {
	parsed := parseCallback(text)
	switch parsed.form {
	case namesInstance:
		return []Reference{MethodUse{Member: parsed.name, Receivers: knownClasses(parsed.class), Dispatch: Late}}
	case namesStatic:
		class := c.textClass(parsed.class)
		return []Reference{StaticUse{Member: parsed.name, Receivers: class.classes, Dispatch: class.dispatch}}
	}
	return []Reference{FunctionUse{Candidates: []string{parsed.name}}}
}

func (c *collector) valueCallable(t types.Type) []Reference {
	var found []Reference
	if receivers := invokedClasses(t, c.this()); len(receivers.Known) > 0 || receivers.Open {
		found = append(found, MethodUse{Member: token.TextInvoke, Receivers: receivers, Dispatch: Late})
	}
	for atom := range t.Atoms() {
		if origin, ok := atom.Origin(); ok {
			found = append(found, originUse(origin))
			continue
		}
		if text, ok := literalText(atom); ok {
			found = append(found, c.textCallable(text)...)
			continue
		}
		if holder, method, ok := shapePair(atom); ok {
			found = append(found, c.typedPair(holder, method)...)
		}
	}
	return found
}

func originUse(origin types.CallableOrigin) Reference {
	if origin.Class == "" {
		return FunctionUse{Candidates: []string{origin.Function}}
	}
	return MethodUse{Member: origin.Function, Receivers: knownClasses(origin.Class), Dispatch: Late}
}

func (c *collector) typedPair(holder, method types.Type) []Reference {
	receivers := classesOf(holder, c.this(), readClassNames)
	var found []Reference
	for atom := range method.Atoms() {
		member, ok := literalText(atom)
		if !ok {
			return []Reference{AnyUse{Kind: target.Method, Receivers: receivers, Dispatch: Late}}
		}
		found = append(found, MethodUse{Member: member, Receivers: receivers, Dispatch: Late})
	}
	return found
}

func holdsValue(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindLiteral, ast.KindArray, ast.KindList, ast.KindClosure, ast.KindArrowFunction:
		return false
	}
	return !partiallyApplied(e)
}

func partiallyApplied(e ast.Expr) bool {
	var args ast.ArgList
	switch e.Kind() {
	case ast.KindCall:
		args = ast.Narrow[ast.Call](e).Args()
	case ast.KindMethodCall:
		args = ast.Narrow[ast.MethodCall](e).Args()
	case ast.KindStaticCall:
		args = ast.Narrow[ast.StaticCall](e).Args()
	default:
		return false
	}
	if args.RestPlaceholder() {
		return true
	}
	for _, arg := range args.Args().All() {
		if arg.Placeholder() {
			return true
		}
	}
	return false
}

func invokedClasses(t types.Type, this string) Classes {
	if t.IsNil() {
		return unknownClasses()
	}
	var found collected
	for atom := range t.Atoms() {
		if atom.Kind() == types.KindCallable && atom.Form() == types.Closure {
			continue
		}
		found.atom(atom, this, readObjects)
	}
	return Classes{Known: sortedSet(found.classes), Open: found.unknown}
}

func (c *collector) pairUse(holder, method ast.Expr) []Reference {
	if class, ok := c.heldClass(holder); ok {
		return c.computed(method, computedMember{kind: target.Method, receivers: class.classes, dispatch: class.dispatch, magics: []magic{magicCallStatic}}, func(member string) Reference {
			return StaticUse{Member: member, Receivers: class.classes, Dispatch: class.dispatch}
		})
	}
	receivers, throughThis := c.holders(holder)
	return c.computed(method, computedMember{kind: target.Method, receivers: receivers, dispatch: Late, magics: []magic{magicCall}}, func(member string) Reference {
		return MethodUse{Member: member, Receivers: receivers, Query: c.query(holder), Dispatch: Late, ThroughThis: throughThis}
	})
}

type computedMember struct {
	kind      target.Kind
	receivers Classes
	dispatch  Dispatch
	magics    []magic
}

func (c *collector) computed(name ast.Expr, m computedMember, use func(member string) Reference) []Reference {
	members, named := c.members(name)
	if !named {
		found := []Reference{AnyUse{Kind: m.kind, Receivers: m.receivers, Dispatch: m.dispatch}}
		for _, magic := range m.magics {
			found = append(found, MagicUse{Magic: magic, Receivers: m.receivers, Dispatch: m.dispatch})
		}
		return found
	}
	var found []Reference
	for _, member := range members {
		for _, magic := range m.magics {
			found = append(found, MagicUse{Magic: magic, Member: member, Named: true, Receivers: m.receivers, Dispatch: m.dispatch})
		}
		found = append(found, use(member))
	}
	return found
}

func (c *collector) members(name ast.Expr) ([]string, bool) {
	if member, ok := c.memberName(name); ok {
		return []string{member}, true
	}
	t := c.typeOf(name.ID())
	if t.IsNil() {
		return nil, false
	}
	var members []string
	for atom := range t.Atoms() {
		if text, ok := literalText(atom); ok {
			members = append(members, text)
			continue
		}
		if atom.Kind() == types.KindNever || mayBeTextAtom(atom) {
			return nil, false
		}
	}
	return sortedSet(members), true
}

func mayBeTextAtom(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindString, types.KindClassString, types.KindScalar, types.KindArrayKey, types.KindMixed:
		return true
	case types.KindTemplate:
		return anyAtom(atom.Bound(), mayBeTextAtom)
	}
	return false
}

func (c *collector) heldClass(holder ast.Expr) (classReference, bool) {
	if fetch, ok := ast.As[ast.ClassConstFetch](holder); ok {
		if member, named := c.memberName(fetch.Name()); named && strings.EqualFold(member, token.TextClass) {
			return c.classReference(fetch.Class()), true
		}
	}
	if class, ok := ast.StringValue(holder, c.source.Src); ok {
		return c.textClass(class), true
	}
	return classReference{}, false
}

func (c *collector) holders(holder ast.Expr) (Classes, bool) {
	if codex.IsThis(holder, c.source.Src) {
		return c.own(c.frame()), true
	}
	return c.classes(holder.ID()), false
}

func (c *collector) arguments(args ast.ArgList, callees func() ([]codex.Member, bool)) {
	for i, arg := range args.Args().All() {
		if arg.Placeholder() {
			continue
		}
		s := slot{position: i}
		if name := arg.Name(); !name.IsNil() {
			s.name = c.text(name.Node())
		}
		p := argumentPosition{cb: c.h.Codebase(), dst: c.dst, callees: callees, slot: s}
		if !arg.Unpack() {
			c.coerce(arg.Value(), p)
		}
		c.place(arg.Value(), p)
	}
}

func (c *collector) concrete(classes Classes) Classes {
	if !classes.hasPlaceholder() {
		return classes.with(classes.Known)
	}
	trait := c.frame().class
	found := make([]string, 0, len(classes.Known))
	for _, class := range classes.Known {
		switch class {
		case usingClass:
			found = append(found, c.h.TraitUsers(trait)...)
		case usingParent:
			for _, user := range c.h.TraitUsers(trait) {
				if k, ok := c.h.Class(user); ok && k.Decl().Parent() != "" {
					found = append(found, k.Decl().Parent())
				}
			}
		default:
			found = append(found, class)
		}
	}
	return classes.with(found)
}

func (c *collector) methods(receivers Classes, member string, named bool) func() ([]codex.Member, bool) {
	return func() ([]codex.Member, bool) {
		if !named {
			return nil, true
		}
		classes := c.concrete(receivers).withFacadeRoots(c.h)
		open := classes.Open
		var found []codex.Member
		for _, class := range classes.Known {
			lookup, ok := c.method(class, member)
			if builder, forwards := c.h.Builder(class); !ok && forwards {
				lookup, ok = c.method(builder, member)
			}
			if !ok {
				open = true
				continue
			}
			found = append(found, lookup.Member())
		}
		return found, open
	}
}

func (c *collector) method(class, member string) (codex.Lookup, bool) {
	if lookup, ok := c.h.Lookup(target.Method, class, member); ok {
		return lookup, true
	}
	k, ok := c.h.Class(class)
	if !ok {
		return codex.Lookup{}, false
	}
	for declared := range chain(k.Decl(), k.Ancestors()) {
		for mixin := range declared.Mixins() {
			if mixin.Kind() != types.KindNamed {
				continue
			}
			if lookup, ok := c.h.Lookup(target.Method, mixin.Class(), member); ok {
				return lookup, true
			}
		}
	}
	return codex.Lookup{}, false
}

func chain(first codex.ClassLike, rest iter.Seq[codex.ClassLike]) iter.Seq[codex.ClassLike] {
	return func(yield func(codex.ClassLike) bool) {
		if !yield(first) {
			return
		}
		for ancestor := range rest {
			if !yield(ancestor) {
				return
			}
		}
	}
}

func (c *collector) constructors(classes Classes) func() ([]codex.Member, bool) {
	return func() ([]codex.Member, bool) {
		concrete := c.concrete(classes)
		var found []codex.Member
		for _, class := range concrete.Known {
			if lookup, ok := c.h.Lookup(target.Method, class, token.TextConstructor); ok {
				found = append(found, lookup.Member())
			}
		}
		return found, concrete.Open
	}
}

func (c *collector) declaredFunction(candidates []string) (string, codex.Member, bool) {
	return functionAmong(c.h, candidates)
}

func functionAmong(h *index.Hierarchy, candidates []string) (string, codex.Member, bool) {
	for _, candidate := range candidates {
		if function, ok := h.Codebase().Function(candidate); ok {
			return candidate, function, true
		}
	}
	return "", codex.Member{}, false
}

func (c *collector) functions(candidates []string) func() ([]codex.Member, bool) {
	return func() ([]codex.Member, bool) {
		if _, function, ok := c.declaredFunction(candidates); ok {
			return []codex.Member{function}, false
		}
		return nil, true
	}
}

func (c *collector) declared(owners Classes, property string) propertyPosition {
	return propertyPosition{h: c.h, dst: c.dst, owners: owners, property: property}
}

func (c *collector) assigned(assign ast.Assign) {
	if assign.Op() != token.Equals || assign.ByRef() {
		return
	}
	switch assign.Target().Kind() {
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](assign.Target())
		member, ok := c.memberName(fetch.Name())
		if !ok {
			return
		}
		c.storesInConstructor(assign)
		owners, _ := c.receiver(fetch.Object())
		p := c.declared(owners, member)
		c.coerce(assign.Value(), p)
		c.place(assign.Value(), p)
	case ast.KindStaticPropertyFetch:
		fetch := ast.Narrow[ast.StaticPropertyFetch](assign.Target())
		variable, ok := ast.As[ast.Variable](fetch.Name())
		if !ok {
			return
		}
		p := c.declared(c.classReference(fetch.Class()).classes, ast.VariableName(c.source.Src, variable))
		c.coerce(assign.Value(), p)
		c.place(assign.Value(), p)
	}
}

func (c *collector) body() (body, bool) {
	if len(c.bodies) == 0 {
		return nil, false
	}
	return c.bodies[len(c.bodies)-1], true
}

func (a acceptance) certain() (target.Resolution, bool) { return certainty([]acceptance{a}, false) }

func (c *collector) returned(value ast.Expr) {
	if b, ok := c.body(); ok && !value.IsNil() {
		c.coerce(value, returnPosition{b})
		if !c.enclosing().contained {
			c.place(value, returnPosition{b})
		}
		c.returnedPassing(value)
	}
}

func (c *collector) defaulted(param ast.Param) {
	if b, ok := c.body(); ok && !param.Default().IsNil() {
		name := ast.VariableName(c.source.Src, param.Var())
		c.place(param.Default(), defaultPosition{body: b, name: name})
	}
}

func (c *collector) enter(n ast.Node, b body, e enclosing) {
	c.bodies = append(c.bodies, b)
	c.within = append(c.within, &e)
	ast.Children(n, c.walk)
	c.bodies = c.bodies[:len(c.bodies)-1]
	c.within = c.within[:len(c.within)-1]
}

func (c *collector) methodBody(method ast.Method) body {
	lookup, ok := c.h.Lookup(target.Method, c.frame().class, c.text(method.Name().Node()))
	if !ok {
		return unknownBody{}
	}
	return declaredBody{cb: c.h.Codebase(), dst: c.dst, member: lookup.Member()}
}

func (c *collector) functionBody(function ast.FunctionDecl) body {
	member, ok := c.declaredFunctions[function.Span().Start]
	if !ok {
		return unknownBody{}
	}
	return declaredBody{cb: c.h.Codebase(), dst: c.dst, member: member}
}

func (c *collector) closureBody(n ast.Node, params ast.Nodes[ast.Param], returnType ast.Type) body {
	return closureBody{cb: c.h.Codebase(), dst: c.dst, callable: c.typeOf(n.ID()), native: c.nativeType(returnType), params: params, src: c.source.Src}
}

func (c *collector) nativeType(hint ast.Type) types.Type {
	if hint.IsNil() {
		return types.Type{}
	}
	native, _ := codex.NativeType(c.dst, hint, codex.Source{Text: c.source.Src, Names: c.source.Names()})
	return native
}
