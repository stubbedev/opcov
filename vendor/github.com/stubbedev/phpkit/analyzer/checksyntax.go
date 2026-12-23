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

const (
	directiveStrictTypes = "strict_types"

	useParameter = "a parameter"
	useLexical   = "a closure's use"
	useGlobal    = "a global statement"
	useStatic    = "a static variable"
	useAssigned  = "the target of an assignment"

	msgVariableName      = "$%s cannot be %s"
	msgRepeatedParameter = "parameter $%s is declared twice"
	msgRepeatedUse       = "$%s is both a parameter and a use of the closure"
	msgUnassignable      = "%s cannot be assigned to"
	msgUndefinedLabel    = "label %s does not exist"
	msgContinueSwitch    = "%s targets a switch, which makes it a break"
	msgReferenceReturn   = "only a variable can be returned by reference"
	msgGlobalOutside     = "global does nothing outside of a function"
	msgJumpOutside       = "%s is used outside of a loop or a switch"
	msgUnusedLabel       = "label %s is never jumped to"
	msgOutsideClass      = "%s is used outside of a class"
	msgWithoutParent     = "parent is used in %s, which does not extend a class"
	msgAppendRead        = "%s reads from an offset that only a write can create"
	msgClassNameOfString = "::class is read from %s, which holds the string type %s and not an object"
	msgDuplicateFunction = "function %s is already declared in this file"
	msgNestedFunction    = "function %s is declared inside another function"
	msgStrictTypesValue  = "strict_types can be 0 or 1 only, not %s"
	msgStrictTypesFirst  = "strict_types must be declared by the first statement"
	msgUnsetReadonly     = "readonly property %s::$%s cannot be unset"
	msgUnsetHooked       = "property %s::$%s has hooks and cannot be unset"
	msgUnsetMayHook      = "property %s::$%s cannot be unset, because a child class may give it hooks"
	msgPrivateStatic     = "%s %s::%s is private, so static:: may not reach it"
	msgStaticAccess      = "property %s::$%s is not static, but is accessed statically"
	msgInstanceAccess    = "property %s::$%s is static, but is accessed on an object"
	msgTraitUse          = "%s is a trait, not a class"
	msgCatch             = "class %s is caught, but is not throwable"
	msgNameInUse         = "%s cannot be declared, because the name is already in use"
	msgImportInUse       = "%s cannot be imported, because the name is already in use"
	msgInstantiated      = "cannot create an object from a value of type %s"
)

func (a *Analyzer) paramName(params ast.Nodes[ast.Param], i int) {
	p := params.At(i)
	name := ast.VariableName(a.src.Text, p.Var())
	a.reservedVariable(name, useParameter, p.Span())
	if a.paramBefore(params, i, name) {
		a.breach(DuplicateDeclaration, p.Span(), msgRepeatedParameter, name)
	}
}

func (a *Analyzer) paramBefore(params ast.Nodes[ast.Param], i int, name string) bool {
	for j := range i {
		if ast.VariableName(a.src.Text, params.At(j).Var()) == name {
			return true
		}
	}
	return false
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

func (a *Analyzer) closureUses(c ast.Closure) {
	for _, use := range c.Uses().All() {
		name := ast.VariableName(a.src.Text, use.Var())
		if !a.reservedVariable(name, useLexical, use.Span()) && hasParam(c.Params(), name, a.src.Text) {
			a.breach(DuplicateDeclaration, use.Span(), msgRepeatedUse, name)
		}
	}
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
	for _, item := range destructured(e).All() {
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
		for _, item := range destructured(e).All() {
			if !item.Value().IsNil() && !assignable(item.Value()) {
				return false
			}
		}
		return true
	}
	return false
}

func destructured(e ast.Expr) ast.Nodes[ast.ArrayItem] {
	switch e.Kind() {
	case ast.KindList:
		return ast.Narrow[ast.List](e).Items()
	case ast.KindArray:
		return ast.Narrow[ast.Array](e).Items()
	}
	return ast.Nodes[ast.ArrayItem]{}
}

func (a *Analyzer) functionRoot() ast.Node {
	if a.fn.body.IsNil() {
		return a.tree.Program().Node()
	}
	return a.fn.body.Node()
}

func (a *Analyzer) inFunctionBody(visit func(ast.Node) bool) {
	root := a.functionRoot()
	found := false
	ast.Walk(root, func(n ast.Node) bool {
		if found {
			return false
		}
		switch n.Kind() {
		case ast.KindClosure, ast.KindFunctionDecl, ast.KindMethod, ast.KindArrowFunction:
			return n == root
		}
		found = visit(n)
		return !found
	})
}

func (a *Analyzer) jumpTarget(g ast.Goto) {
	if a.quiet > 0 || !a.enabled.has(InvalidJump) {
		return
	}
	name, found := g.Label().Span().Text(a.src.Text), false
	a.inFunctionBody(func(n ast.Node) bool {
		l, ok := ast.As[ast.Label](n)
		found = ok && l.Name().Span().Text(a.src.Text) == name
		return found
	})
	if !found {
		a.breach(InvalidJump, g.Span(), msgUndefinedLabel, name)
	}
}

func (a *Analyzer) jumpedTo(l ast.Label) {
	if a.quiet > 0 || !a.enabled.has(UnusedLabel) {
		return
	}
	name, found := l.Name().Span().Text(a.src.Text), false
	a.inFunctionBody(func(n ast.Node) bool {
		g, ok := ast.As[ast.Goto](n)
		found = ok && g.Label().Span().Text(a.src.Text) == name
		return found
	})
	if !found {
		a.breach(UnusedLabel, l.Span(), msgUnusedLabel, name)
	}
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
	case ast.KindNamedType:
		if a.src.In.Self != token.TextNone && a.src.In.Parent == token.TextNone && a.src.In.Kind != symbols.Trait && strings.EqualFold(t.Span().Text(a.src.Text), token.TextParent) {
			a.withoutParent(t.Span())
		}
	}
}

func (a *Analyzer) strictTypesDeclaration(d ast.Declare) {
	for _, directive := range d.Directives().All() {
		if directive.Name().Span().Text(a.src.Text) != directiveStrictTypes {
			continue
		}
		if value := a.constantOperand(directive.Value()); value.IsNil() || value.Kind() != types.KindIntLit || uint64(value.IntValue()) > 1 {
			a.breach(InvalidDeclare, d.Span(), msgStrictTypesValue, directive.Value().Span().Text(a.src.Text))
			return
		}
		if first := a.firstStatement(); first != d.Stmt().ID() {
			a.breach(InvalidDeclare, d.Span(), msgStrictTypesFirst)
		}
		return
	}
}

func (a *Analyzer) constantOperand(e ast.Expr) types.Type {
	if lit, ok := ast.As[ast.Literal](e); ok {
		return codex.LiteralType(a.arena, lit, a.src.Text)
	}
	return types.Type{}
}

func (a *Analyzer) firstStatement() ast.NodeID {
	for _, st := range a.tree.Program().Stmts().All() {
		return st.ID()
	}
	return 0
}

func (a *Analyzer) unsetProperty(e ast.Expr, s *scope) {
	p, ok := ast.As[ast.PropertyFetch](e)
	if !ok {
		return
	}
	if _, named := codex.MemberName(p.Name(), a.src.Text); !named {
		a.dynamicName(p.Name(), accessedProperty, s)
		return
	}
	if !a.enabled.has(InvalidUnset) {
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
	case m.Body()&codex.HookedProperty != 0:
		a.breach(InvalidUnset, p.Span(), msgUnsetHooked, owner.Name(), look.Name())
	case fetched.receiver.Instance() && strings.EqualFold(fetched.receiver.Class(), owner.Name()):
	case a.supports(token.PHP84, s) && look.Visibility() != symbols.Private && !implicitlyFinal(m) && owner.Flags()&symbols.Final == 0:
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
	if _, known := s.get(name); !known && !s.extracted() && !superglobals[name] && name != token.TextThis {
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

func (a *Analyzer) repeatedFunctions(stmts ast.Nodes[ast.Stmt]) {
	for i, st := range stmts.All() {
		switch st.Kind() {
		case ast.KindNamespace:
			a.repeatedFunctions(ast.Narrow[ast.Namespace](st).Stmts())
		case ast.KindFunctionDecl:
			if name := ast.Narrow[ast.FunctionDecl](st).Name(); !name.IsNil() && a.functionBefore(stmts, i, name.Span().Text(a.src.Text)) {
				a.breach(DuplicateFunction, name.Span(), msgDuplicateFunction, name.Span().Text(a.src.Text))
			}
		}
	}
}

func (a *Analyzer) functionBefore(stmts ast.Nodes[ast.Stmt], end int, name string) bool {
	for i := range end {
		if fd, ok := ast.As[ast.FunctionDecl](stmts.At(i)); ok && !fd.Name().IsNil() && strings.EqualFold(fd.Name().Span().Text(a.src.Text), name) {
			return true
		}
	}
	return false
}

func (a *Analyzer) namesInUse(stmts ast.Nodes[ast.Stmt]) {
	for i, st := range stmts.All() {
		switch st.Kind() {
		case ast.KindNamespace:
			a.namesInUse(ast.Narrow[ast.Namespace](st).Stmts())
		case ast.KindUse:
			use := ast.Narrow[ast.Use](st)
			for j, item := range use.Items().All() {
				a.prefixedImport(use, item)
				if name := a.importedClass(use, item); name != token.TextNone && (a.importedBefore(use, j, name) || a.nameTaken(stmts, i, name)) {
					a.breach(DuplicateDeclaration, item.Span(), msgImportInUse, name)
				}
			}
		case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
			decl, _ := symbols.ClassDeclOf(st.Node())
			if name := decl.Name.Span().Text(a.src.Text); name != token.TextNone && a.nameTaken(stmts, i, name) {
				a.breach(DuplicateDeclaration, st.Span(), msgNameInUse, name)
			}
		}
	}
}

func (a *Analyzer) prefixedImport(use ast.Use, item ast.UseItem) {
	if isNonClassImport(use.Token()) || isNonClassImport(item.Token()) {
		return
	}
	name := lexer.TrimLeadingSeparator(item.Name().Span().Text(a.src.Text))
	if !use.Prefix().IsNil() {
		name = lexer.TrimLeadingSeparator(use.Prefix().Span().Text(a.src.Text)) + token.TextNamespaceSeparator + name
	}
	a.prefixedClass(name, item.Span())
}

func (a *Analyzer) importedClass(use ast.Use, item ast.UseItem) string {
	switch {
	case isNonClassImport(use.Token()), isNonClassImport(item.Token()):
		return token.TextNone
	case !item.Alias().IsNil():
		return item.Alias().Span().Text(a.src.Text)
	}
	name := item.Name().Span().Text(a.src.Text)
	return name[strings.LastIndexByte(name, token.CharBackslash)+1:]
}

func isNonClassImport(k token.Kind) bool { return k == token.Function || k == token.Const }

func (a *Analyzer) importedBefore(use ast.Use, before int, name string) bool {
	for i, item := range use.Items().All() {
		if i == before {
			break
		}
		if strings.EqualFold(a.importedClass(use, item), name) {
			return true
		}
	}
	return false
}

func (a *Analyzer) nameTaken(stmts ast.Nodes[ast.Stmt], before int, name string) bool {
	taken := false
	for i, st := range stmts.All() {
		if i == before {
			break
		}
		if st.Kind() == ast.KindNamespace {
			taken = false
		} else if use, ok := ast.As[ast.Use](st); ok {
			taken = taken || a.importedBefore(use, use.Items().Len(), name)
		} else if decl, ok := symbols.ClassDeclOf(st.Node()); ok {
			taken = taken || strings.EqualFold(decl.Name.Span().Text(a.src.Text), name)
		}
	}
	return taken
}

func (a *Analyzer) instantiatedFrom(source types.Type, at ast.Span) {
	if a.features&FeatureCheckInstantiatedTypes == 0 || !a.enabled.has(InvalidInstantiation) || isUnknown(source) {
		return
	}
	fits, misses := tally(a.checkedPart(a.expand(source), namesOrHoldsClass), namesOrHoldsClass)
	if misses > 0 && (fits == 0 || a.strict&StrictMaybes != 0) {
		a.breach(InvalidInstantiation, at, msgInstantiated, source.Describe())
	}
}

func namesOrHoldsClass(atom types.Type) bool {
	return stringLike(atom) || isObject(atom) || isUnknown(atom) || isTemplate(atom) || atom.Kind() == types.KindIntersection || atom.Kind() == types.KindConditional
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

func refersToValue(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindVariable, ast.KindVariableVariable, ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return true
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch, ast.KindArrayDimFetch:
		return !usesNullsafe(e)
	}
	return false
}
