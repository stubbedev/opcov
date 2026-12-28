package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) stmt(st ast.Stmt, s *scope) {
	if st.IsNil() {
		return
	}
	constants := a.inheritConstants(s)
	declares := a.declaration(st.Node(), s)
	a.constants = a.constants[:constants]
	if declares {
		return
	}
	a.noteSkipped(st, s.exited)
	if s.exited {
		return
	}
	if a.rec != nil {
		a.rec.stmt(st, s)
	}
	mark, outer := len(a.declared), a.declaredFrom
	assigned := a.assignedVariable(st)
	a.inlineDoc(st, s)
	a.declaredFrom = mark
	for _, v := range a.declared[mark:] {
		if v.variable == token.TextNone || v.variable == assigned {
			continue
		}
		if v.path {
			a.annotatePath(v, a.pathBefore(v.variable, st, s), st, s)
			continue
		}
		held, exists := s.get(v.variable)
		if exists && !slices.Contains(a.givenByStatement(st), v.variable) {
			a.checkNamedTag(v, held.valued, st, s)
		}
		if exists || s.extracted() || a.fn.body.IsNil() {
			s.set(v.variable, a.annotationHeld(v, s))
		}
	}
	evaluated, replaced := len(a.flow.evaluated), len(a.flow.replaced)
	performed := a.perform(s)
	a.dispatch(st, s)
	a.followReferences(s)
	performed()
	if assigned != token.TextNone && !s.exited {
		for _, v := range a.declared[mark:] {
			if v.path && v.variable == assigned {
				held, _ := s.get(assigned)
				a.annotatePath(v, held.valued, st, s)
			}
		}
	}
	a.flow.evaluated, a.flow.replaced = a.flow.evaluated[:evaluated], a.flow.replaced[:replaced]
	a.declared, a.declaredFrom = a.declared[:mark], outer
}

func (a *Analyzer) assignedVariable(st ast.Stmt) string {
	e, ok := ast.As[ast.ExprStmt](st)
	if !ok {
		return token.TextNone
	}
	as, ok := ast.As[ast.Assign](e.Expr())
	if !ok {
		return token.TextNone
	}
	if as.Target().Kind() == ast.KindVariable {
		return ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](as.Target()))
	}
	path, _ := a.pathOf(as.Target())
	return path
}

// annotatePath gives a property or an offset of a variable the type of its tag.
func (a *Analyzer) annotatePath(tag written, held valued, st ast.Stmt, s *scope) {
	variable, _ := splitLabel(tag.variable)
	if _, exists := s.get(variable); !exists {
		return
	}
	a.checkNamedTag(tag, held, st, s)
	s.setPath(tag.variable, normalized(tag.typ, held.native).overflowing(held.overflows&overflowsNatively))
}

// pathBefore gives what a path holds before the statement that reads it.
func (a *Analyzer) pathBefore(path string, st ast.Stmt, s *scope) (held valued) {
	ast.Walk(st.Node(), func(n ast.Node) bool {
		e, ok := ast.As[ast.Expr](n)
		if !ok || !held.typ.IsNil() {
			return held.typ.IsNil()
		}
		if key, ok := a.pathOf(e); ok && key == path {
			held = a.quietly(e, s)
		}
		return held.typ.IsNil()
	})
	return held
}

func (a *Analyzer) checkNamedTag(tag written, held valued, st ast.Stmt, s *scope) {
	if !types.Equal(a.expand(held.typ), tag.typ) {
		a.checkVarTag(taggedValue{of: token.TextVariablePrefix + tag.variable, at: st.Span(), held: held}, tag.typ, s)
	}
}

func (a *Analyzer) annotation(name string) (types.Type, bool) {
	for _, v := range slices.Backward(a.declared[a.declaredFrom:]) {
		if v.variable == name {
			return v.typ, true
		}
	}
	return types.Type{}, false
}

func (a *Analyzer) annotated(name string, t types.Type) types.Type {
	if tag, ok := a.annotation(name); ok {
		return tag
	}
	return t
}

func (a *Analyzer) annotatedTarget(target ast.Expr, t valued) valued {
	if target.Kind() != ast.KindVariable {
		return t
	}
	return a.annotatedValue(token.TextNone, t)
}

func (a *Analyzer) annotationOfAssigned(as ast.Assign, value valued, s *scope) {
	if v, ok := ast.As[ast.Variable](as.Target()); ok && (a.observingTemplates() || a.observesClosures()) {
		a.sentTo(a.expand(a.annotated(ast.VariableName(a.src.Text, v), a.annotated(token.TextNone, types.Type{}))), value.typ)
	}
	if as.Expr().ID() != a.flow.statement || len(a.declared)-a.declaredFrom != 1 {
		return
	}
	v, ok := ast.As[ast.Variable](as.Target())
	if !ok {
		return
	}
	tag, name := a.declared[a.declaredFrom], ast.VariableName(a.src.Text, v)
	if tag.variable == token.TextNone || tag.variable == name {
		a.unnecessaryVarTag(tag.typ, name, value, as.Span())
		a.checkVarTag(taggedValue{expr: as.Value(), of: token.TextVariablePrefix + name, at: as.Span(), held: value}, tag.typ, s)
	}
}

func (a *Analyzer) unnecessaryVarTag(tag types.Type, name string, value valued, at ast.Span) {
	if !a.enabled.has(UnnecessaryVarAnnotation) {
		return
	}
	if annotated := a.expand(tag); !isUnknown(annotated) && types.Equal(annotated, value.typ) {
		a.breach(UnnecessaryVarAnnotation, at, msgUnnecessaryVarAnnotation, name, annotated)
	}
}

type taggedValue struct {
	expr ast.Expr
	of   string
	at   ast.Span
	held valued
}

func (a *Analyzer) checkVarTag(v taggedValue, tag types.Type, s *scope) {
	annotated := a.expand(tag)
	a.provenVarTag(v, annotated)
	if !a.allOf(annotated, concreteAnnotation) {
		return
	}
	native, constant := a.nativeOfConstant(v.expr, v.held.typ, s)
	if !constant {
		if fetchedOnVariable(v.expr) {
			return
		}
		native = v.held.native
	}
	if settled(native) && !a.varTagFits(v.expr, native, annotated) {
		a.report(Issue{Code: MismatchingDocblockVarType, Span: v.at, name: v.of, types: [2]types.Type{tag, native}})
		return
	}
	if held := a.expand(v.held.typ); !constant && a.enabled.has(MismatchedVarTag) && settledBesideTemplates(held) && !a.varTagFits(v.expr, held, annotated) {
		a.report(Issue{Code: MismatchedVarTag, Span: v.at, name: v.of, types: [2]types.Type{tag, held}})
	}
}

func settledBesideTemplates(t types.Type) bool {
	if t.IsNil() {
		return false
	}
	for atom := range t.Atoms() {
		if !isTemplate(atom) && !settled(atom) {
			return false
		}
	}
	return true
}

func (a *Analyzer) loneVarTag() (types.Type, bool) {
	if tags := a.declared[a.declaredFrom:]; len(tags) == 1 && tags[0].variable == token.TextNone {
		return tags[0].typ, true
	}
	return types.Type{}, false
}

func (a *Analyzer) iterationVarTags(f ast.Foreach, held iteration, s *scope) {
	if len(a.declared) == a.declaredFrom {
		return
	}
	bound, _ := a.boundByStatement(f.Stmt())
	for _, item := range [...]struct {
		target ast.Expr
		held   valued
	}{{f.Key(), held.key}, {f.Value(), held.value}} {
		v, ok := ast.As[ast.Variable](item.target)
		if !ok {
			continue
		}
		name := ast.VariableName(a.src.Text, v)
		tag, tagged := a.annotation(name)
		if !tagged && len(bound) == 1 {
			tag, tagged = a.annotation(token.TextNone)
		}
		if tagged {
			a.checkVarTag(taggedValue{of: token.TextVariablePrefix + name, at: ast.Span{Start: f.Span().Start, End: f.Value().Span().End}, held: item.held}, tag, s)
		}
	}
}

func (a *Analyzer) varTagFits(e ast.Expr, native, annotated types.Type) bool {
	switch {
	case native.Kind() == types.KindMixed:
		return true
	case a.anyOf(native, isObject) && a.allOf(native, a.iterable) && a.allOf(annotated, a.iterable):
		return a.varTagMaybeFits(a.classesOnly(native), annotated)
	case e.Kind() == ast.KindNew || native.Kind() == types.KindEnumCase:
		return a.check.Contains(native, annotated)
	case fetchedOnVariable(e):
		return a.allOf(annotated, mayNameClass)
	case overlapsAnnotation(e):
		return a.varTagMaybeFits(native, annotated)
	case a.allOf(native, a.iterable) && a.allOf(annotated, a.iterable):
		return a.varTagIterableFits(native, annotated)
	case a.allOf(native, constantValue):
		return a.varTagMaybeFits(native, annotated)
	}
	return a.check.ContainsCovariant(a.arena.WithoutInstances(native), annotated)
}

func (a *Analyzer) classesOnly(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() == types.KindNamed && (atom.Len() > 0 || atom.Instance()) {
			return a.arena.Named(atom.Class(), atom.Late()), true
		}
		return atom, true
	})
}

func overlapsAnnotation(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindArray, ast.KindConstFetch, ast.KindLiteral, ast.KindInterpolatedString, ast.KindMagicConst:
		return true
	}
	return false
}

func (a *Analyzer) varTagMaybeFits(native, annotated types.Type) bool {
	if types.IsEmptyShape(native) {
		native = a.explicitMixedArray()
	}
	return a.varTagOverlaps(native, a.callableNamed(annotated, native))
}

func (a *Analyzer) varTagOverlaps(native, annotated types.Type) bool {
	return a.anyOf(native, func(n types.Type) bool {
		return a.anyOf(annotated, func(t types.Type) bool {
			if !itemTyped(n) && (n.Kind() != types.KindShape || types.IsEmptyShape(n)) || !itemTyped(t) {
				return a.check.Intersect(a.arena, n, t).Kind() != types.KindNever
			}
			nk, nv := a.keyValue(n)
			tk, tv := a.keyValue(t)
			return tv.Kind() == types.KindNever || a.check.Intersect(a.arena, nk, tk).Kind() != types.KindNever && a.varTagOverlaps(nv, tv)
		})
	})
}

func itemTyped(t types.Type) bool {
	switch t.Kind() {
	case types.KindArray, types.KindList, types.KindIterable:
		return true
	}
	return false
}

func (a *Analyzer) varTagIterableFits(native, annotated types.Type) bool {
	if !a.varTagMaybeFits(native, annotated) {
		return false
	}
	if types.IsEmptyShape(native) {
		return true
	}
	_, value := a.keyValue(native)
	_, tagged := a.keyValue(annotated)
	if !types.Equal(native, value) && !types.Equal(annotated, tagged) && a.allOf(value, a.iterable) && a.allOf(tagged, a.iterable) {
		return a.varTagIterableFits(value, tagged)
	}
	return a.check.ContainsCovariant(value, tagged)
}

func (a *Analyzer) callableNamed(annotated, native types.Type) types.Type {
	if native.Kind() != types.KindStringLit || a.cb.NamesCallable(native.Literal()) == types.AlwaysFalsy {
		return annotated
	}
	return a.arena.Map(annotated, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindString {
			return atom, true
		}
		return a.arena.String(atom.StringFlags() &^ types.CallableString), true
	})
}

func concreteAnnotation(t types.Type) bool {
	switch t.Kind() {
	case types.KindString, types.KindNull, types.KindBool, types.KindTrue, types.KindFalse, types.KindInt, types.KindIntLit, types.KindFloat, types.KindFloatLit,
		types.KindStringLit, types.KindClassString, types.KindClassStringLit, types.KindArray, types.KindList, types.KindShape,
		types.KindNamed, types.KindObject, types.KindMixed, types.KindScalar, types.KindNumeric, types.KindArrayKey, types.KindIterable, types.KindCallable,
		types.KindTemplate:
		return true
	}
	return false
}

func (a *Analyzer) nativeOfConstant(e ast.Expr, value types.Type, s *scope) (types.Type, bool) {
	switch e.Kind() {
	case ast.KindLiteral:
		return value, true
	case ast.KindConstFetch:
		switch value.Kind() {
		case types.KindTrue, types.KindFalse, types.KindNull, types.KindShape:
			return value, true
		}
	case ast.KindClassConstFetch:
		c := ast.Narrow[ast.ClassConstFetch](e)
		if fetchedOnVariable(e) {
			return a.nativeOfObjectClass(c, ast.Narrow[ast.Variable](c.Class()), s)
		}
		return a.nativeOfClassConstant(c)
	case ast.KindArray:
		if ast.Narrow[ast.Array](e).Items().Len() == 0 {
			return a.explicitMixedArray(), true
		}
		if literalArray(e) && value.Kind() == types.KindShape {
			return value, true
		}
	case ast.KindNew:
		nw := ast.Narrow[ast.New](e)
		r, named := codex.ClassOf(nw.Class(), a.src)
		if !named || !nw.Anonymous().IsNil() || r.Late != types.Exact {
			return types.Type{}, false
		}
		if k, ok := a.classNamed(r.Name); ok {
			return a.arena.Named(k.Name(), types.Exact), true
		}
	}
	return types.Type{}, false
}

func fetchedOnVariable(e ast.Expr) bool {
	c, ok := ast.As[ast.ClassConstFetch](e)
	return ok && c.Class().Kind() == ast.KindVariable
}

func mayNameClass(t types.Type) bool {
	switch t.Kind() {
	case types.KindStringLit, types.KindClassStringLit, types.KindNull, types.KindIntersection:
		return true
	}
	return false
}

func (a *Analyzer) nativeOfObjectClass(c ast.ClassConstFetch, v ast.Variable, s *scope) (types.Type, bool) {
	name, identified := codex.MemberName(c.Name(), a.src.Text)
	if !identified || !strings.EqualFold(name, token.TextClass) || s.extracted() {
		return types.Type{}, false
	}
	held, ok := s.get(ast.VariableName(a.src.Text, v))
	if !ok || held.native.IsNil() || !a.allOf(held.native, nullOrObject) || !a.allOf(held.typ, a.extensibleObjectOrNull) {
		return types.Type{}, false
	}
	return a.arena.Map(held.native, func(atom types.Type) (types.Type, bool) {
		if isNull(atom) {
			return atom, true
		}
		var of types.Type
		switch atom.Kind() {
		case types.KindNamed:
			of = a.arena.Named(atom.Class(), types.Exact)
		case types.KindIntersection:
			of = atom
		}
		return a.arena.Intersection(a.arena.ClassString(types.AnyClass, of), a.arena.String(types.Literal)), true
	}), true
}

func nullOrObject(t types.Type) bool {
	switch t.Kind() {
	case types.KindNull, types.KindObject, types.KindNamed, types.KindIntersection:
		return true
	}
	return false
}

func (a *Analyzer) extensibleObjectOrNull(t types.Type) bool {
	switch t.Kind() {
	case types.KindNull, types.KindObject:
		return true
	case types.KindTemplate:
		return isUnknown(t.Bound()) || a.allOf(t.Bound(), a.extensibleObjectOrNull)
	case types.KindNamed:
		k, ok := a.classNamed(t.Class())
		return ok && !a.finalClass(k) && k.Decl().Kind() != symbols.Enum
	case types.KindIntersection:
		for part := range t.Elems() {
			if !a.extensibleObjectOrNull(part) {
				return false
			}
		}
		return true
	}
	return false
}

func (a *Analyzer) nativeOfClassConstant(c ast.ClassConstFetch) (types.Type, bool) {
	r, named := codex.ClassOf(c.Class(), a.src)
	name, identified := codex.MemberName(c.Name(), a.src.Text)
	if !named || !identified || r.Late != types.Exact {
		return types.Type{}, false
	}
	k, ok := a.classNamed(r.Name)
	if !ok {
		return types.Type{}, false
	}
	if strings.EqualFold(name, token.TextClass) {
		return a.arena.ClassStringLit(k.Name()), true
	}
	if _, isCase := k.Case(name); isCase {
		return a.arena.EnumCase(k.Name(), name), true
	}
	look, found := k.Constant(name)
	if !found {
		return types.Type{}, false
	}
	value := a.expand(look.Member().Value())
	return value, !value.IsNil()
}

func (a *Analyzer) dispatch(st ast.Stmt, s *scope) {
	a.flow.statement, a.flow.voided = 0, 0
	if a.fn.pure {
		a.impurePoints(st.Node())
	}
	switch st.Kind() {
	case ast.KindExprStmt:
		e := ast.Narrow[ast.ExprStmt](st).Expr()
		a.flow.statement = e.ID()
		if c, ok := ast.As[ast.Cast](e); ok && c.Token() == token.VoidCast {
			a.flow.voided = c.Operand().ID()
		}
		unused := a.discard(e)
		outer, explicit := a.impurity, a.explicitThrows
		a.impurity = effectless
		t := a.expr(e, s)
		a.unusedReference(e, t)
		if a.impurity&noticeable == 0 && a.explicitThrows == explicit {
			a.unusedExpression(e)
		}
		a.impurity |= outer
		a.endDiscard(unused)
		if t.Kind() == types.KindNever && ends(e) && !a.onNever(e, s) && (s.dead == 0 || !a.passesExcluded(e, s)) {
			a.exitPoint(st, outsideJumps, s)
			a.escapes(a.fn.exits, false)
			s.exited = true
		}
		a.typedByCall(s, func() {
			a.assertedBy(e, s)
			if test, ok := a.assertedTest(e); ok {
				a.narrow(test, s, true)
			}
		})
	case ast.KindEcho:
		for _, e := range ast.Narrow[ast.Echo](st).Exprs().All() {
			a.echoed(e, s)
		}
	case ast.KindBlock:
		a.repeatedInBlock(ast.Narrow[ast.Block](st).Stmts())
		a.block(ast.Narrow[ast.Block](st).Stmts(), s)
	case ast.KindNamespace:
		a.block(ast.Narrow[ast.Namespace](st).Stmts(), s)
	case ast.KindDeclare:
		d := ast.Narrow[ast.Declare](st)
		a.declareDirectives(d)
		a.stmt(d.Body(), s)
	case ast.KindLabel:
		a.jumpedTo(ast.Narrow[ast.Label](st))
	case ast.KindIf:
		a.ifStmt(ast.Narrow[ast.If](st), s)
	case ast.KindWhile, ast.KindDoWhile, ast.KindFor, ast.KindForeach:
		a.loop(st, s)
		a.foreachReferenceLeft(st, s)
	case ast.KindSwitch:
		a.switchStmt(ast.Narrow[ast.Switch](st), s)
	case ast.KindTry:
		a.try(ast.Narrow[ast.Try](st), s)
	case ast.KindReturn:
		a.returnStmt(ast.Narrow[ast.Return](st), s)
	case ast.KindGoto:
		g := ast.Narrow[ast.Goto](st)
		a.jumpTarget(g)
		a.goTo(g, s)
	case ast.KindBreak:
		a.jump(st, ast.Narrow[ast.Break](st).Levels(), s)
	case ast.KindContinue:
		a.jump(st, ast.Narrow[ast.Continue](st).Levels(), s)
	case ast.KindGlobal:
		a.globalPlace(st, s)
		for _, v := range ast.Narrow[ast.Global](st).Vars().All() {
			if variable, ok := ast.As[ast.Variable](v); ok {
				name := ast.VariableName(a.src.Text, variable)
				a.thisNamed(name, useGlobal, st.Span())
				a.fn.globals = append(a.fn.globals, name)
				s.set(name, documented(a.annotated(name, a.global(name, a.arena.Mixed(types.MixedAny)))))
			}
		}
	case ast.KindConst:
		constants := ast.Narrow[ast.Const](st)
		if a.cb.Version() >= token.PHP85 {
			a.attributesOn(constants.Attrs(), attributePlace{target: targetConstant, name: placeConstant})
		}
		for _, item := range constants.Items().All() {
			a.constantDefined(names.NameOf(a.src.Names, item.Name(), a.src.Text), a.expr(item.Value(), s), s)
		}
	case ast.KindStatic:
		vars := ast.Narrow[ast.Static](st).Vars()
		for _, v := range vars.All() {
			declared := a.arena.Null()
			if !v.Default().IsNil() {
				declared = a.expr(v.Default(), s)
			}
			name := ast.VariableName(a.src.Text, v.Var())
			a.thisNamed(name, useStatic, st.Span())
			held := a.annotatedValue(name, certain(a.staticType(name, declared)))
			if vars.Len() == 1 {
				held = a.annotatedValue(token.TextNone, held)
			}
			s.set(name, held)
		}
	case ast.KindUnset:
		vars := ast.Narrow[ast.Unset](st).Vars()
		a.checkUnsetOffsets(vars, s)
		for _, v := range vars.All() {
			a.unsetProperty(v, s)
			a.foreachReferenceUnset(v, s)
			if variable, ok := ast.As[ast.Variable](v); ok {
				a.unsetVariable(variable, s)
				name := ast.VariableName(a.src.Text, variable)
				held, _ := s.get(name)
				a.noteReleased(v, held.typ)
				s.unset(name)
				continue
			}
			a.aliasesWritten(v, s)
			a.unsetOffset(v, s)
			a.staticWritten(v, s)
		}
	}
}

func (a *Analyzer) ifStmt(i ast.If, s *scope) {
	last := a.flow.last
	rest := a.clone(s)
	then := a.branch(i.Cond(), rest)
	a.branchBody(i.Then(), s.dead, then)
	n := i.ElseIfs().Len()
	leaves := then.exited
	switch {
	case n > 0:
	case leaves:
		a.typedByChecks(s, then, rest)
	case i.Else().IsNil():
		a.typedByReplacing(i, s, then, rest)
	}
	elseLast := a.exemptsLast() && (i.Else().IsNil() || throwsOnly(i.Else()))
	for k, elseIf := range i.ElseIfs().All() {
		a.flow.last = last
		if k == n-1 && elseLast {
			a.flow.last = elseIf.Cond().ID()
		}
		branch := a.branch(elseIf.Cond(), rest)
		a.branchBody(elseIf.Body(), s.dead, branch)
		leaves = leaves && branch.exited
		a.absorb(then, branch)
		a.release(branch)
	}
	if n > 0 && leaves && i.Else().IsNil() {
		a.typedByChecks(s, then, rest)
	}
	a.branchBody(i.Else(), s.dead, rest)
	mark := len(a.learned)
	if subject, truthy, ok := a.subjectOf(i.Cond()); ok && n == 0 && !a.assigns(i.Then().Node(), subject) && !a.assigns(i.Else().Node(), subject) {
		a.learned = learn(a.learned, subject, truthy, then, rest)
		a.learned = learn(a.learned, subject, !truthy, rest, then)
	} else if call, truthy, ok := a.answered(i.Cond()); ok && n == 0 && then.find(call) >= 0 && rest.find(call) >= 0 {
		a.learned = learn(a.learned, call, truthy, then, rest)
		a.learned = learn(a.learned, call, !truthy, rest, then)
	}
	a.absorb(then, rest)
	a.release(rest)
	if then.dead > s.dead {
		natively := then.nativeDead > s.nativeDead
		then.dead, then.nativeDead = s.dead, s.nativeDead
		a.leaveDocumented(then, natively)
	}
	a.replace(s, then)
	a.addFacts(s, a.learned[mark:])
	a.learned = a.learned[:mark]
}

// leaveDocumented ends a scope that the doc types show nothing reaches. Where
// the native types let PHP go on, so does the scope, as a dead one.
func (a *Analyzer) leaveDocumented(s *scope, natively bool) {
	if natively || a.strict&StrictNativeBranches == 0 {
		s.exited = true
		return
	}
	a.nativeVariables(s)
	s.dead = max(s.dead, documentedDead)
}

func (a *Analyzer) answered(cond ast.Expr) (string, bool, bool) {
	cond, truthy := unnegated(cond, true)
	if !isCall(cond) {
		return token.TextNone, false, false
	}
	key, ok := a.pathOf(cond)
	return key, truthy, ok
}

func (a *Analyzer) subjectOf(cond ast.Expr) (string, bool, bool) {
	cond, truthy := unnegated(cond, true)
	if e, ok := ast.As[ast.Empty](cond); ok {
		cond, truthy = e.Operand(), !truthy
	}
	v, ok := ast.As[ast.Variable](cond)
	if !ok {
		return token.TextNone, false, false
	}
	name := ast.VariableName(a.src.Text, v)
	return name, truthy, name != token.TextThis
}

func (a *Analyzer) assigns(within ast.Node, name string) bool {
	if within.IsNil() {
		return false
	}
	found := false
	ast.Walk(within, func(n ast.Node) bool {
		if found {
			return false
		}
		switch n.Kind() {
		case ast.KindAssign:
			v, ok := ast.As[ast.Variable](ast.Narrow[ast.Assign](n).Target())
			found = ok && ast.VariableName(a.src.Text, v) == name
		case ast.KindUnset, ast.KindList:
			found = true
		}
		return !found
	})
	return found
}

func (a *Analyzer) branchBody(body ast.Stmt, live uint8, s *scope) {
	if s.dead == live {
		a.branchStmt(body, s)
		return
	}
	throws, liveExits := a.openThrows(), a.liveExits
	a.liveExits = len(a.exits)
	a.branchStmt(body, s)
	a.liveExits = liveExits
	a.closeThrows(throws)
}

func (a *Analyzer) branchStmt(body ast.Stmt, s *scope) {
	skipped := s.exited
	a.stmt(body, s)
	if body.IsNil() || skipped {
		return
	}
	if block, ok := ast.As[ast.Block](body); !ok || block.Stmts().Len() == 0 {
		a.stmtEnded(body, s)
	}
}

func (a *Analyzer) branch(cond ast.Expr, s *scope) *scope {
	if s.exited {
		return a.clone(s)
	}
	held := a.expr(cond, s)
	a.booleanOperand(held, token.If.Text(), cond.Span())
	a.riskyOperand(cond, held)
	truth := a.truthAfter(cond)
	if !a.checked(cond) {
		a.condition(cond, truth)
	}
	then := a.clone(s)
	a.narrow(cond, then, true)
	a.narrow(cond, s, false)
	a.typedByLastAlternatives(cond, s)
	excludeArm(truth, then, s)
	a.nativelyReached(truth, then, s)
	return then
}

// nativelyReached gives the variables of a branch that only doc types rule
// out their native types, so that what it does is checked against what PHP
// lets reach it.
func (a *Analyzer) nativelyReached(truth decision, then, otherwise *scope) {
	if a.strict&StrictNativeBranches == 0 {
		return
	}
	if truth.truth == types.AlwaysFalsy && truth.natively != types.AlwaysFalsy {
		a.nativeVariables(then)
	}
	if truth.truth == types.AlwaysTruthy && truth.natively != types.AlwaysTruthy {
		a.nativeVariables(otherwise)
	}
}

func (a *Analyzer) nativeVariables(s *scope) {
	for i := range s.vars {
		if v := &s.vars[i]; !v.path && v.typ.Kind() == types.KindNever && v.native.Kind() != types.KindNever {
			v.typ = a.orMixed(v.native)
		}
	}
}

func excludeArm(truth decision, then, otherwise *scope) {
	switch truth.truth {
	case types.AlwaysTruthy:
		otherwise.dead++
	case types.AlwaysFalsy:
		then.dead++
	}
	switch truth.natively {
	case types.AlwaysTruthy:
		otherwise.nativeDead++
	case types.AlwaysFalsy:
		then.nativeDead++
	}
}

func throwsOnly(st ast.Stmt) bool {
	b, ok := ast.As[ast.Block](st)
	if !ok {
		return throws(st)
	}
	return b.Stmts().Len() == 1 && throws(b.Stmts().At(0))
}

func (a *Analyzer) try(t ast.Try, s *scope) {
	a.flow.notes.tries++
	defer func() { a.flow.notes.tries-- }()
	finally := !t.Finally().IsNil()
	leaving := len(a.flow.leaving)
	if finally {
		a.flow.finallies++
		a.enterFinal()
	}
	catching := a.enterTry(t, s)
	body := a.clone(s)
	a.block(t.Body().Stmts(), body)
	states := body
	var dead unreachable
	if catching {
		states, dead = a.leaveTry(t)
	}
	after := a.clone(body)
	if finally {
		a.absorbLive(a.flow.finals[len(a.flow.finals)-1].scope, body)
	}
	for i, c := range t.Catches().All() {
		branch := a.thrownFrom(s, body, states)
		if !c.Var().IsNil() {
			branch.set(ast.VariableName(a.src.Text, c.Var()), certain(a.caught(c)))
			a.referenceAssigned(c.Var().Expr(), branch)
			a.thisNamed(ast.VariableName(a.src.Text, c.Var()), useCaught, c.Var().Span())
		}
		if dead.has(i) {
			throws, left := a.openThrows(), len(a.flow.leaving)
			a.block(c.Body().Stmts(), branch)
			a.flow.leaving = a.flow.leaving[:left]
			a.closeThrows(throws)
		} else {
			a.block(c.Body().Stmts(), branch)
		}
		a.absorb(after, branch)
		if finally {
			a.absorbLive(a.flow.finals[len(a.flow.finals)-1].scope, branch)
		}
		a.release(branch)
	}
	if catching {
		a.release(states)
	}
	a.release(body)
	if finally {
		left, final := len(a.flow.leaving), a.leaveFinal()
		returned := a.referencesReturned(a.flow.leaving[leaving:], final)
		a.block(t.Finally().Stmts(), final)
		exited := final.exited
		a.returnedReferencesChanged(returned, final)
		a.flow.finallies--
		a.overwrittenExits(leaving, left, exited)
		if a.flow.finallies == 0 {
			a.flow.leaving = a.flow.leaving[:leaving]
		}
		a.release(final)
		a.finallyReturns(t)
		if !after.exited {
			left := len(a.flow.leaving)
			a.quiet++
			a.block(t.Finally().Stmts(), after)
			a.quiet--
			a.flow.leaving = a.flow.leaving[:left]
			after.exited = after.exited || exited
		}
	}
	if catching {
		a.leaveCover()
	}
	a.replace(s, after)
}

func (a *Analyzer) referencesReturned(leaving []exitPoint, s *scope) []ast.Variable {
	if a.quiet > 0 || !a.fn.head.returnsRef || a.fn.returns.IsNil() || !a.enabled.has(ReturnChangedByFinally) || !a.checksReturns() {
		return nil
	}
	var returned []ast.Variable
	for _, p := range leaving {
		r, ok := ast.As[ast.Return](p.stmt)
		if !ok {
			continue
		}
		v, ok := ast.As[ast.Variable](r.Value())
		if !ok {
			continue
		}
		if held, ok := s.get(ast.VariableName(a.src.Text, v)); ok && a.accepts(a.declaredReturn(), held.typ) == acceptsAll {
			returned = append(returned, v)
		}
	}
	return returned
}

func (a *Analyzer) returnedReferencesChanged(returned []ast.Variable, s *scope) {
	if s.exited {
		return
	}
	for _, v := range returned {
		name := ast.VariableName(a.src.Text, v)
		if held, ok := s.get(name); ok && !held.maybe && a.accepts(a.declaredReturn(), held.typ) == acceptsNone {
			a.breach(ReturnChangedByFinally, v.Span(), msgReturnChanged, name, a.fn.subject, held.typ, a.declaredReturn())
		}
	}
}

func (a *Analyzer) thrownFrom(entry, body, states *scope) *scope {
	if states != body && !states.exited {
		return a.clone(states)
	}
	branch := a.clone(entry)
	branch.exited = false
	a.absorb(branch, body)
	branch.exited = false
	return branch
}

func (a *Analyzer) caught(c ast.Catch) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, name := range c.Types().All() {
		r, ok := codex.ClassNamed(name, a.src)
		if !ok {
			continue
		}
		caught := a.arena.Named(r.Name, types.Exact)
		if k, known := a.classNamed(r.Name); known {
			a.catchable(k, name.Span())
			a.classNameCase(k, r.Name, name.Span())
		} else {
			caught = a.arena.Intersection(caught, a.arena.Named(token.TextThrowable, types.Exact))
		}
		a.typeBuf = append(a.typeBuf, caught)
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) returnStmt(r ast.Return, s *scope) {
	a.escapes(a.fn.exits, false)
	if r.Value().IsNil() {
		a.exitPoint(r.Stmt(), outsideJumps, s)
		a.flow.returned = append(a.flow.returned, a.arena.Void())
		a.referencesLeft(s)
		a.exitThrough(s)
		s.exited = true
		a.emptyReturn(r)
		return
	}
	a.flow.returnedTest = returnedTest(r.Value())
	handed := a.handed
	a.handed, a.closurePlace, a.closureParams = handedBack, a.returnedPlace(r.Value()), a.returnedParams(r.Value())
	held := a.after(r.Value(), a.sendExpr(r.Value(), s, a.returnTarget))
	if tag, ok := a.loneVarTag(); ok && a.quiet == 0 {
		a.checkVarTag(taggedValue{expr: r.Value(), of: msgReturnedValue, at: r.Span(), held: held}, tag, s)
	}
	t := a.expand(a.annotated(token.TextNone, held.typ))
	a.handed, a.closurePlace, a.closureParams = handed, lambdaPlace{}, nil
	a.provenReturn(t, r.Span(), s)
	a.exitPoint(r.Stmt(), outsideJumps, s)
	a.flow.returned = append(a.flow.returned, t)
	a.flow.overflown |= held.overflows
	a.referencesLeft(s)
	a.exitThrough(s)
	s.exited = true
	a.returnedReference(r.Value())
	a.hiddenReturn(t, r.Value())
	a.returnsMixed(r.Value(), t, s)
	a.returnsUndeclared(r.Value(), t)
	a.returnsConverted(t)
	if isVoid(t) {
		t = a.arena.Null()
	}
	if entries := a.leastEntries(r.Value(), t, s); entries > 0 && a.accepts(a.declaredReturn(), t) != acceptsAll {
		if holding := a.holding(t, entries); a.accepts(a.declaredReturn(), holding) == acceptsAll {
			t = holding
		}
	}
	reported := len(a.issues)
	a.returnedValue(t, r.Span())
	if len(a.issues) > reported {
		a.misreturnsLater(t)
	}
}

func (a *Analyzer) returnedValue(t types.Type, at ast.Span) {
	if !a.fn.returns.IsNil() && a.observingTemplates() && a.checksReturns() {
		a.sentTo(a.declaredReturn(), t)
	}
	if a.fn.returns.IsNil() || !a.reports(returnCodes) || !a.checksReturns() || a.infersFromValidParts() && a.inTraitMethod() && isUnknown(t) {
		return
	}
	a.misreturned(a.fn.subject, a.declaredReturn(), t, at)
}

func (a *Analyzer) misreturned(by subject, declared, t types.Type, at ast.Span) {
	switch declared.Kind() {
	case types.KindVoid:
		a.report(Issue{Code: VoidReturnValue, Span: at, subject: by, types: [2]types.Type{t, declared}})
		return
	case types.KindNever:
		a.report(named(NeverReturnStatement, at, by.String()))
		return
	}
	issue := Issue{Span: at, subject: by, types: [2]types.Type{t, declared}}
	switch a.accepts(declared, t) {
	case acceptsNone:
		issue.Code = InvalidReturnStatement
	case acceptsSome:
		if a.infersFromValidParts() && isTemplate(declared) && isUnknown(declared.Bound()) && a.accepts(declared, a.without(t, types.KindNull)) == acceptsAll {
			return
		}
		issue.Code = PossiblyInvalidReturnStatement
	default:
		if !a.inTraitMethod() && a.coercesUnknown(declared, t) {
			a.breach(MixedReturnCoercion, at, msgMixedReturnCoercion, by, t, declared)
		}
		return
	}
	a.report(issue)
}

func (a *Analyzer) emptyReturn(r ast.Return) {
	if a.fn.returns.IsNil() || !a.checksReturns() {
		return
	}
	declared := a.declaredReturn()
	switch {
	case declared.Kind() == types.KindNever:
		a.report(named(NeverReturnStatement, r.Span(), a.fn.subject.String()))
	case !isUnknown(declared) && !a.anyOf(declared, mayBeVoid):
		a.report(typed(EmptyReturn, r.Span(), a.fn.subject.String(), declared))
	}
}

func mayBeVoid(t types.Type) bool {
	return t.Kind() == types.KindVoid || isTemplate(t) && isUnknown(t.Bound())
}

func (a *Analyzer) declaredReturn() types.Type {
	if a.fn.declared.IsNil() {
		a.fn.declared = a.expand(a.branches(a.fn.returns))
		if !a.fn.closure {
			a.fn.declared = a.ownStatics(a.fn.declared)
		}
	}
	return a.fn.declared
}

func (a *Analyzer) branches(t types.Type) types.Type {
	return a.arena.Map(t, a.conditionalBranches)
}

func (a *Analyzer) conditionalBranches(atom types.Type) (types.Type, bool) {
	if atom.Kind() != types.KindConditional {
		return types.Type{}, false
	}
	return a.arena.Union(a.branches(atom.Then()), a.branches(atom.Else())), true
}

func (a *Analyzer) discard(e ast.Expr) (outer int) {
	outer = a.flow.unusedAt
	a.flow.unusedAt = len(a.flow.unused)
	a.flow.unused = discarded(e, a.flow.unused)
	return outer
}

func (a *Analyzer) discards(e ast.Expr) bool {
	return a.flow.unusedAt < len(a.flow.unused) && a.flow.unused[a.flow.unusedAt] == e.ID()
}

func (a *Analyzer) endDiscard(outer int) {
	a.flow.unused, a.flow.unusedAt = a.flow.unused[:a.flow.unusedAt], outer
}

func discarded(e ast.Expr, out []ast.NodeID) []ast.NodeID {
	out = append(out, e.ID())
	switch e.Kind() {
	case ast.KindUnary:
		if u := ast.Narrow[ast.Unary](e); u.Op() == token.At {
			out = discarded(u.Operand(), out)
		}
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		if !t.Then().IsNil() {
			out = discarded(t.Then(), out)
		}
		out = discarded(t.Else(), out)
	case ast.KindBinary:
		if b := ast.Narrow[ast.Binary](e); logical(b.Op()) {
			out = discarded(b.Right(), out)
		}
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](e).Arms().All() {
			out = discarded(arm.Body(), out)
		}
	}
	return out
}

func logical(op token.Kind) bool {
	switch op {
	case token.BooleanAnd, token.BooleanOr, token.And, token.Or:
		return true
	}
	return false
}

func (a *Analyzer) onNever(call ast.Expr, s *scope) bool {
	m, ok := ast.As[ast.MethodCall](call)
	return ok && a.quietly(m.Object(), s).typ.Kind() == types.KindNever
}

func (a *Analyzer) passesExcluded(e ast.Expr, s *scope) bool {
	for _, arg := range callArgs(e).Args().All() {
		if v, ok := ast.As[ast.Variable](arg.Value()); ok {
			if held, _ := s.get(ast.VariableName(a.src.Text, v)); held.typ.Kind() == types.KindNever {
				return true
			}
		}
	}
	return false
}

func ends(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindThrow, ast.KindExit, ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return true
	}
	return false
}
