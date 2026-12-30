package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	directiveStrictTypes = "strict_types"
	directiveEncoding    = "encoding"

	useParameter = "a parameter"
	useLexical   = "a closure's use"
	useGlobal    = "a global statement"
	useStatic    = "a static variable"
	useAssigned  = "the target of an assignment"
	useCaught    = "a caught exception"

	msgVariableName      = "$%s cannot be %s"
	msgRepeatedParameter = "parameter $%s is declared twice"
	msgRepeatedUse       = "$%s is both a parameter and a use of the closure"
	msgUsedTwice         = "the closure uses $%s twice"
	msgUnassignable      = "%s cannot be assigned to"
	msgUndefinedLabel    = "label %s does not exist"
	msgContinueSwitch    = "%s targets a switch, which makes it a break"
	msgNoReference       = "%s returns by reference, and PHP warns here because no variable is returned"
	msgReferenceReturn   = "only a variable can be returned by reference"
	msgGlobalOutside     = "global does nothing outside of a function"
	msgJumpOutside       = "%s is used outside of a loop or a switch"
	msgUnusedLabel       = "label %s is never jumped to"
	msgOutsideClass      = "%s is used outside of a class"
	msgWithoutParent     = "parent is used in %s, which does not extend a class"
	msgAppendRead        = "%s reads from an offset that only a write can create"
	msgClassNameOfString = "::class is read from %s, which holds the string type %s and not an object"
	msgNestedFunction    = "function %s is declared inside another function"
	msgStrictTypesValue  = "strict_types can be 0 or 1 only, not %s"
	msgStrictTypesBlock  = "strict_types cannot be declared for a block"
	msgDeclareFirst      = "%s must be declared by the first statement"
	msgDeclareValue      = "%s must be declared with a literal, not %s"
	msgUnsetReadonly     = "readonly property %s::$%s cannot be unset"
	msgUnsetHooked       = "property %s::$%s has hooks and cannot be unset"
	msgUnsetHidden       = "property %s::$%s is %s for writes, so it cannot be unset here"
	msgUnsetMayHook      = "property %s::$%s cannot be unset, because a child class may give it hooks"
	msgPrivateStatic     = "%s %s::%s is private, so static:: may not reach it"
	msgStaticAccess      = "property %s::$%s is not static, but is accessed statically"
	msgInstanceAccess    = "property %s::$%s is static, but is accessed on an object"
	msgTraitUse          = "%s is a trait, not a class"
	msgCatch             = "class %s is caught, but is not throwable"
	msgInstantiated      = "cannot create an object from a value of type %s"
)

func (a *Analyzer) paramNames(params ast.Nodes[ast.Param]) {
	a.declaredNames.reset()
	for _, p := range params.All() {
		name := ast.VariableName(a.src.Text, p.Var())
		a.reservedVariable(name, useParameter, p.Span())
		if !a.declaredNames.add(name) {
			a.breach(DuplicateDeclaration, p.Span(), msgRepeatedParameter, name)
		}
	}
}

func (a *Analyzer) reservedVariable(name, use string, at ast.Span) bool {
	if name != token.TextThis && !superglobals[name] {
		return false
	}
	a.breach(InvalidVariableName, at, msgVariableName, name, use)
	return true
}

func (a *Analyzer) thisNamed(name, use string, at ast.Span) {
	if name == token.TextThis {
		a.breach(InvalidVariableName, at, msgVariableName, name, use)
	}
}

func (a *Analyzer) closureUses(c ast.Closure, s *scope) {
	for i, use := range c.Uses().All() {
		name := ast.VariableName(a.src.Text, use.Var())
		switch {
		case a.reservedVariable(name, useLexical, use.Span()):
		case hasParam(c.Params(), name, a.src.Text):
			a.breach(DuplicateDeclaration, use.Span(), msgRepeatedUse, name)
		case a.usedBefore(c.Uses(), i, name):
			a.breach(DuplicateDeclaration, use.Span(), msgUsedTwice, name)
		case !c.Static() && a.closureThis.IsNil() && a.holdsThis(name, s):
			a.breach(ClosureUsesThis, use.Span(), msgClosureUsesThis, name)
		}
	}
}

// holdsThis tells whether a variable is another name for $this. One that was captured by a
// closure which is bound to another object is not.
func (a *Analyzer) holdsThis(name string, s *scope) bool {
	this, inObject := s.get(token.TextThis)
	held, ok := s.get(name)
	return ok && inObject && isThisType(held.typ) && a.check.Contains(held.typ, this.typ)
}

func (a *Analyzer) usedBefore(uses ast.Nodes[ast.ClosureUse], end int, name string) bool {
	for i := range end {
		if ast.VariableName(a.src.Text, uses.At(i).Var()) == name {
			return true
		}
	}
	return false
}

func (a *Analyzer) assignmentTarget(as ast.Assign) {
	target := as.Target()
	switch {
	case !a.enabled.has(InvalidAssignmentTarget):
	case !assignable(target):
		a.breach(InvalidAssignmentTarget, as.Span(), msgUnassignable, target.Span().Text(a.src.Text))
	}
}

func usesNullsafe(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](e)
		return p.Nullsafe() || usesNullsafe(p.Object())
	case ast.KindMethodCall:
		c := ast.Narrow[ast.MethodCall](e)
		return c.Nullsafe() || usesNullsafe(c.Object())
	case ast.KindArrayDimFetch:
		return usesNullsafe(ast.Narrow[ast.ArrayDimFetch](e).Array())
	case ast.KindStaticPropertyFetch:
		return usesNullsafe(ast.Narrow[ast.StaticPropertyFetch](e).Class())
	case ast.KindStaticCall:
		return usesNullsafe(ast.Narrow[ast.StaticCall](e).Class())
	}
	for _, item := range codex.Destructured(e).All() {
		if usesNullsafe(item.Key()) || usesNullsafe(item.Value()) {
			return true
		}
	}
	return false
}

func assignable(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindVariable, ast.KindVariableVariable, ast.KindPropertyFetch, ast.KindStaticPropertyFetch, ast.KindArrayDimFetch:
		return true
	case ast.KindList, ast.KindArray:
		for _, item := range codex.Destructured(e).All() {
			if !item.Value().IsNil() && !assignable(item.Value()) {
				return false
			}
		}
		return true
	}
	return false
}

func (a *Analyzer) functionRoot() ast.Node {
	if a.fn.body.IsNil() {
		return a.tree.Program().Node()
	}
	return a.fn.body.Node()
}

func (a *Analyzer) jumpTarget(g ast.Goto) {
	if a.quiet > 0 || !a.enabled.has(InvalidJump) {
		return
	}
	if name := g.Label().Span().Text(a.src.Text); !a.labelNames().placed[name] {
		a.breach(InvalidJump, g.Span(), msgUndefinedLabel, name)
	}
}

func (a *Analyzer) jumpedTo(l ast.Label) {
	if a.quiet > 0 || !a.enabled.has(UnusedLabel) {
		return
	}
	if name := l.Name().Span().Text(a.src.Text); !a.labelNames().targeted[name] {
		a.breach(UnusedLabel, l.Span(), msgUnusedLabel, name)
	}
}

func (a *Analyzer) labelNames() *labelNames {
	if a.fn.labels != nil {
		return a.fn.labels
	}
	names := &labelNames{placed: map[string]bool{}, targeted: map[string]bool{}}
	ast.Walk(a.functionRoot(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindFunctionDecl, ast.KindMethod, ast.KindArrowFunction:
			return false
		case ast.KindLabel:
			names.placed[ast.Narrow[ast.Label](n).Name().Span().Text(a.src.Text)] = true
		case ast.KindGoto:
			names.targeted[ast.Narrow[ast.Goto](n).Label().Span().Text(a.src.Text)] = true
		}
		return true
	})
	a.fn.labels = names
	return names
}

func (a *Analyzer) classScope(ref ast.Expr) {
	text := ref.Span().Text(a.src.Text)
	if a.src.In.Self != token.TextNone {
		if strings.EqualFold(text, token.TextParent) && a.src.In.Parent == token.TextNone {
			a.withoutParent(ref.Span())
		}
		return
	}
	a.breach(OutsideClassScope, ref.Span(), msgOutsideClass, strings.ToLower(text))
}

func (a *Analyzer) withoutParent(at ast.Span) {
	a.breach(OutsideClassScope, at, msgWithoutParent, a.src.In.Self)
}

func (a *Analyzer) missingClass(at ast.Span, name string) {
	if strings.EqualFold(at.Text(a.src.Text), token.TextParent) {
		a.withoutParent(at)
		return
	}
	a.report(named(NonExistentClass, at, name))
}

func (a *Analyzer) parentType(t ast.Type) {
	switch t.Kind() {
	case ast.KindNullableType:
		a.parentType(ast.Narrow[ast.NullableType](t).Inner())
	case ast.KindUnionType:
		for _, member := range ast.Narrow[ast.UnionType](t).Types().All() {
			a.parentType(member)
		}
	case ast.KindIntersectionType:
		for _, member := range ast.Narrow[ast.IntersectionType](t).Types().All() {
			a.parentType(member)
		}
	case ast.KindNamedType:
		if a.src.In.Self != token.TextNone && a.src.In.Parent == token.TextNone && a.src.In.Kind != symbols.Trait && strings.EqualFold(t.Span().Text(a.src.Text), token.TextParent) {
			a.withoutParent(t.Span())
		}
	}
}

func (a *Analyzer) declareDirectives(d ast.Declare) {
	for _, directive := range d.Directives().All() {
		name, value := directive.Name().Span().Text(a.src.Text), a.constantOperand(directive.Value())
		switch {
		case strings.EqualFold(name, directiveStrictTypes):
			a.strictTypesDeclaration(d, directive.Value(), value)
		case value.IsNil():
			a.breach(InvalidDeclare, d.Span(), msgDeclareValue, name, directive.Value().Span().Text(a.src.Text))
		case strings.EqualFold(name, directiveEncoding) && !a.follows(d, directiveEncoding):
			a.breach(InvalidDeclare, d.Span(), msgDeclareFirst, name)
		}
	}
}

func (a *Analyzer) strictTypesDeclaration(d ast.Declare, written ast.Expr, value types.Type) {
	switch {
	case value.IsNil() || value.Kind() != types.KindIntLit || uint64(value.IntValue()) > 1:
		a.breach(InvalidDeclare, d.Span(), msgStrictTypesValue, written.Span().Text(a.src.Text))
	case !d.Body().IsNil() && d.Body().Kind() != ast.KindNop:
		a.breach(InvalidDeclare, d.Span(), msgStrictTypesBlock)
	case !a.follows(d, directiveEncoding):
		a.breach(InvalidDeclare, d.Span(), msgDeclareFirst, directiveStrictTypes)
	}
}

// follows reports whether only declarations of the directive stand before one.
func (a *Analyzer) follows(d ast.Declare, name string) bool {
	for _, st := range a.tree.Program().Stmts().All() {
		if st.ID() == d.Stmt().ID() {
			return true
		}
		earlier, ok := ast.As[ast.Declare](st)
		if !ok {
			return false
		}
		for _, directive := range earlier.Directives().All() {
			if !strings.EqualFold(directive.Name().Span().Text(a.src.Text), name) {
				return false
			}
		}
	}
	return false
}

func (a *Analyzer) constantOperand(e ast.Expr) types.Type {
	if lit, ok := ast.As[ast.Literal](e); ok {
		return codex.LiteralType(a.arena, lit, a.src.Text)
	}
	return types.Type{}
}

var unsetCodes = codes(InvalidUnset, RefusedByPHP)

func (a *Analyzer) unsetProperty(e ast.Expr, s *scope) {
	p, ok := ast.As[ast.PropertyFetch](e)
	if !ok {
		return
	}
	if _, named := codex.PropertyName(p, a.src.Text); !named {
		a.dynamicName(p.Name(), accessedProperty, s)
		return
	}
	if !a.reports(unsetCodes) {
		return
	}
	fetched, ok := a.fetchedInstanceProperty(e, s)
	if !ok {
		return
	}
	look := fetched.look
	m, owner := look.Member(), look.Declaring()
	switch {
	case readonlyMember(look):
		a.breach(InvalidUnset, p.Span(), msgUnsetReadonly, owner.Name(), look.Name())
	case m.Stated()&codex.HookedProperty != 0:
		a.breach(InvalidUnset, p.Span(), msgUnsetHooked, owner.Name(), look.Name())
	case a.enabled.has(RefusedByPHP) && a.cb.Version() >= token.PHP84 && a.hiddenForWrites(fetched.class, look):
		a.breach(RefusedByPHP, p.Span(), msgUnsetHidden, owner.Name(), look.Name(), m.SetVisibility())
	case (!fetched.receiver.Instance() || !strings.EqualFold(fetched.receiver.Class(), owner.Name())) && a.supports(token.PHP84, s) && look.Visibility() != symbols.Private && !implicitlyFinal(m) && !declaredFinal(owner):
		a.breach(InvalidUnset, p.Span(), msgUnsetMayHook, owner.Name(), look.Name())
	}
}

func (a *Analyzer) unsetWithin(e ast.Expr, s *scope) {
	for d, ok := ast.As[ast.ArrayDimFetch](e); ok; d, ok = ast.As[ast.ArrayDimFetch](e) {
		e = d.Array()
	}
	if v, ok := ast.As[ast.Variable](e); ok {
		a.unsetVariable(v, s)
	}
}

func (a *Analyzer) unsetVariable(v ast.Variable, s *scope) {
	name := ast.VariableName(a.src.Text, v)
	if _, known := s.get(name); !known && !s.mayHold(name) && !superglobals[name] && name != token.TextThis {
		a.report(named(UndefinedVariable, v.Span(), name))
	}
}

func (a *Analyzer) privateThroughStatic(ref ast.Expr, k codex.Class, look codex.Lookup, at ast.Span) {
	if look.Visibility() != symbols.Private || a.finalClass(k) || !strings.EqualFold(ref.Span().Text(a.src.Text), token.TextStatic) {
		return
	}
	a.breach(UnsafeStaticAccess, at, msgPrivateStatic, look.Member().Kind(), look.Declaring().Name(), look.Name())
}

func (a *Analyzer) staticness(k codex.Class, name string, static bool, at ast.Span) {
	look, ok := k.Property(name)
	if !ok || look.Member().Origin() != codex.Declared || (look.Member().Flags()&symbols.Static != 0) == static {
		return
	}
	format := msgInstanceAccess
	if static {
		format = msgStaticAccess
	}
	a.breach(StaticAccessMismatch, at, format, look.Declaring().Name(), name)
}

func (a *Analyzer) traitAsClass(k codex.Class, at ast.Span, code Code) {
	if k.Decl().Kind() == symbols.Trait && !strings.EqualFold(k.Name(), a.src.In.Self) {
		a.breach(code, at, msgTraitUse, k.Name())
	}
}

func (a *Analyzer) catchable(k codex.Class, at ast.Span) {
	if k.Decl().Kind() != symbols.Interface && !k.Extends(token.TextThrowable) {
		a.breach(InvalidCatch, at, msgCatch, k.Name())
	}
}

func (a *Analyzer) instantiatedFrom(source types.Type, at ast.Span) {
	if a.features&FeatureCheckInstantiatedTypes == 0 || source.IsNil() {
		return
	}
	if isUnknown(source) {
		if !a.uncheckedMixed(source) {
			a.report(typed(MixedMethodCall, at, token.TextConstructor, source))
		}
		return
	}
	if !a.enabled.has(InvalidInstantiation) {
		return
	}
	fits, misses := tally(a.checkedPart(a.expand(source), namesOrHoldsClass), namesOrHoldsClass)
	if misses > 0 && (fits == 0 || a.strict&StrictMaybes != 0) {
		a.breach(InvalidInstantiation, at, msgInstantiated, source.Describe())
	}
}

func namesOrHoldsClass(atom types.Type) bool {
	return stringLike(atom) || isObject(atom) || atom.Kind() == types.KindObjectShape || isUnknown(atom) || isTemplate(atom) || atom.Kind() == types.KindIntersection || atom.Kind() == types.KindConditional
}

func (a *Analyzer) globalPlace(st ast.Stmt, s *scope) {
	if !a.fn.body.IsNil() {
		return
	}
	if _, inMethod := s.get(token.TextThis); !inMethod {
		a.breach(InvalidGlobal, st.Span(), msgGlobalOutside)
	}
}

func (a *Analyzer) returnedReference(value ast.Expr) {
	if a.fn.head.returnsRef && !refersToValue(value) {
		a.breach(NonVariableReferenceReturn, value.Span(), msgReferenceReturn)
	}
}

func (a *Analyzer) returnedNoReference(at ast.Span) {
	if a.fn.head.returnsRef && (a.fn.returns.IsNil() || a.fn.returns.Kind() == types.KindVoid) && !a.generator() {
		a.breach(RefusedByPHP, at, msgNoReference, a.fn.subject)
	}
}

func refersToValue(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindVariable, ast.KindVariableVariable, ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return true
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch, ast.KindArrayDimFetch:
		return !usesNullsafe(e)
	}
	return false
}
