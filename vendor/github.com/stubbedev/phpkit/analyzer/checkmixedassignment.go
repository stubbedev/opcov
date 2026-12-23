package analyzer

import (
	"cmp"
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const msgMixedAssignment = "%s takes a value whose type is unknown"

type mixedAssignment struct {
	target   ast.Expr
	reported bool
}

type mixedHolding struct{ assignment, next uint32 }

type typedLater struct {
	variable   string
	assignment uint32
}

type mixedAssignments struct {
	mixedBody
	made     []mixedAssignment
	holdings []mixedHolding
}

func (m *mixedAssignments) find(target ast.Expr) (uint32, bool) {
	for i := len(m.made) - 1; i >= m.from; i-- {
		if m.made[i].target == target {
			return uint32(i), true
		}
	}
	return 0, false
}

func (m *mixedAssignments) hold(assignment, next uint32) uint32 {
	m.holdings = append(m.holdings, mixedHolding{assignment, next})
	return uint32(len(m.holdings))
}

func (m *mixedAssignments) held(id uint32) iter.Seq[uint32] {
	return func(yield func(uint32) bool) {
		for id != 0 {
			h := m.holdings[id-1]
			if !yield(h.assignment) {
				return
			}
			id = h.next
		}
	}
}

func (m *mixedAssignments) holds(id, assignment uint32) bool {
	for held := range m.held(id) {
		if held == assignment {
			return true
		}
	}
	return false
}

func (m *mixedAssignments) joined(x, y uint32) uint32 {
	if x == y {
		return x
	}
	for assignment := range m.held(y) {
		if !m.holds(x, assignment) {
			x = m.hold(assignment, x)
		}
	}
	return x
}

func (m *mixedAssignments) shared(x, y uint32) bool {
	for assignment := range m.held(x) {
		if m.holds(y, assignment) {
			return true
		}
	}
	return false
}

type mixedBody struct {
	from                  int
	typed                 []typedLater
	blockStart, loopStart uint32
	lost                  bool
	alternative           bool
	summed                bool
}

func (m *mixedAssignments) nest() (outer mixedBody) {
	outer, m.mixedBody = m.mixedBody, mixedBody{from: len(m.made)}
	return outer
}

func (m *mixedAssignments) reset() { *m = mixedAssignments{made: m.made[:0], holdings: m.holdings[:0]} }

func (a *Analyzer) mixedAssigned(target ast.Expr, value types.Type, s *scope) {
	if !a.enabled.has(MixedAssignment) {
		return
	}
	m := &a.flow.mixed
	if m.lost || m.alternative {
		return
	}
	assignment, made := m.find(target)
	if !isUnknown(value) && (!m.summed || !destructures(target)) || s.dead > 0 || !a.insideKnownClass() || !a.assignmentKeepsType(target, s) {
		if made && a.quiet == 0 {
			m.made[assignment].reported = false
		}
		return
	}
	if !made {
		assignment = uint32(len(m.made))
		m.made = append(m.made, mixedAssignment{target: target})
	}
	if a.quiet == 0 {
		m.made[assignment].reported = true
	}
	if v, ok := ast.As[ast.Variable](target); ok {
		if i := s.find(ast.VariableName(a.src.Text, v)); i >= 0 {
			s.vars[i].mixed = m.hold(assignment, 0)
		}
	}
}

func destructures(target ast.Expr) bool {
	return target.Kind() == ast.KindArray || target.Kind() == ast.KindList
}

func (a *Analyzer) mixedItem(target ast.Expr, array, item types.Type, s *scope) {
	if !isUnknown(array) && !a.flow.mixed.summed && !isPropertyFetch(target) {
		a.mixedAssigned(target, item, s)
	}
}

func (a *Analyzer) unlessUnknownClass(e ast.Expr, value types.Type, s *scope) types.Type {
	if n, ok := ast.As[ast.New](e); ok && a.enabled.has(MixedAssignment) && a.namesUnknownClass(n.Class(), s) {
		return a.arena.Mixed(types.MixedAny)
	}
	return value
}

func (a *Analyzer) fetchesOwnItem(e ast.Expr) bool {
	d, ok := ast.As[ast.ArrayDimFetch](e)
	if !ok {
		return false
	}
	p, ok := ast.As[ast.PropertyFetch](d.Array())
	return ok && isThis(p.Object(), a.src.Text)
}

func (a *Analyzer) initialized(target ast.Expr, held types.Type, s *scope) bool {
	switch target.Kind() {
	case ast.KindStaticPropertyFetch:
		return a.neverNull(held)
	case ast.KindArrayDimFetch:
		return a.anyOf(a.quietly(ast.Narrow[ast.ArrayDimFetch](target).Array(), s).typ, isObject)
	}
	return false
}

func (a *Analyzer) losesDocumentedItems(c callee) {
	if !a.enabled.has(MixedAssignment) || c.returns.Kind() != types.KindArray || !isUnknown(c.returns.Value()) || c.class == (codex.Class{}) {
		return
	}
	if look, ok := c.class.Method(c.subject.name); ok && look.MalformedDoc() {
		a.flow.mixed.lost = true
	}
}

func (a *Analyzer) sumsUnknown(e ast.Expr, s *scope) bool {
	b, ok := ast.As[ast.Binary](e)
	return ok && b.Op() == token.Plus && (isUnknown(a.quietly(b.Left(), s).typ) || isUnknown(a.quietly(b.Right(), s).typ))
}

func (a *Analyzer) argumentsTyped(d declared, args []argument, s *scope) {
	if !d.ok || !a.enabled.has(MixedAssignment) || a.cb.Builtin(d.member.File()) {
		return
	}
	for i, arg := range args {
		v, isVariable := ast.As[ast.Variable](arg.value)
		p, ok := memberParam(d.member, i, arg.name)
		if !isVariable || !ok || arg.unpack || isUnknown(p.Native()) {
			continue
		}
		if held := s.find(ast.VariableName(a.src.Text, v)); held >= 0 && (isUnknown(s.vars[held].typ) || isArrayKey(s.vars[held].typ)) {
			s.vars[held].passed = true
		}
	}
}

func (a *Analyzer) passedBefore(value ast.Expr, s *scope) bool {
	v, ok := ast.As[ast.Variable](value)
	if !ok {
		return false
	}
	held, ok := s.get(ast.VariableName(a.src.Text, v))
	return ok && held.passed
}

func (v *variable) untyped() bool { return isUnknown(v.typ) && !v.passed }

func (a *Analyzer) takesUnknownClass(s *scope) bool {
	if !a.enabled.has(MixedAssignment) {
		return false
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, p := range a.fn.head.params.All() {
		if v, ok := s.get(ast.VariableName(a.src.Text, p.Var())); ok && p.Modifiers().Len() == 0 && slices.ContainsFunc(a.unknownClasses(v.typ, types.Type{}), a.unknownClass) {
			return true
		}
	}
	return false
}

func (a *Analyzer) enterStatement(st ast.Stmt, s *scope) (lost bool) {
	m := &a.flow.mixed
	if m.lost || !a.enabled.has(MixedAssignment) {
		return m.lost
	}
	switch st.Kind() {
	case ast.KindExprStmt:
		m.lost = a.dependsOnUnknownClass(ast.Narrow[ast.ExprStmt](st).Expr(), s)
	case ast.KindReturn:
		m.lost = a.dependsOnUnknownClass(ast.Narrow[ast.Return](st).Value(), s)
	case ast.KindIf:
		m.lost = a.dependsOnUnknownClass(ast.Narrow[ast.If](st).Cond(), s)
	case ast.KindForeach:
		m.lost = a.dependsOnUnknownClass(ast.Narrow[ast.Foreach](st).Subject(), s)
	case ast.KindSwitch:
		for _, c := range ast.Narrow[ast.Switch](st).Cases().All() {
			m.lost = m.lost || a.dependsOnUnknownClass(c.Cond(), s)
		}
		return false
	}
	return m.lost
}

func (a *Analyzer) dependsOnUnknownClass(e ast.Expr, s *scope) bool {
	switch e.Kind() {
	case ast.KindAssign:
		return a.dependsOnUnknownClass(ast.Narrow[ast.Assign](e).Value(), s)
	case ast.KindUnary:
		return a.dependsOnUnknownClass(ast.Narrow[ast.Unary](e).Operand(), s)
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return a.dependsOnUnknownClass(b.Left(), s) || b.Op() != token.Coalesce && a.dependsOnUnknownClass(b.Right(), s)
	case ast.KindCast:
		return a.dependsOnUnknownClass(ast.Narrow[ast.Cast](e).Operand(), s)
	case ast.KindArrayDimFetch:
		return a.dependsOnUnknownClass(ast.Narrow[ast.ArrayDimFetch](e).Array(), s)
	case ast.KindTernary:
		return a.dependsOnUnknownClass(ast.Narrow[ast.Ternary](e).Cond(), s)
	case ast.KindMethodCall:
		return a.dependsOnUnknownClass(ast.Narrow[ast.MethodCall](e).Object(), s)
	case ast.KindPropertyFetch:
		return a.dependsOnUnknownClass(ast.Narrow[ast.PropertyFetch](e).Object(), s)
	case ast.KindStaticCall:
		return a.namesUnknownClass(ast.Narrow[ast.StaticCall](e).Class(), s)
	case ast.KindStaticPropertyFetch:
		return a.namesUnknownClass(ast.Narrow[ast.StaticPropertyFetch](e).Class(), s)
	case ast.KindInstanceOf:
		return a.namesUnknownClass(ast.Narrow[ast.InstanceOf](e).Class(), s)
	}
	return false
}

func (a *Analyzer) namesUnknownClass(ref ast.Expr, s *scope) bool {
	r, ok := codex.ClassOf(ref, a.src)
	return ok && !guarded(s, names.Class, r.Name) && a.undeclaredClass(r.Name)
}

func (a *Analyzer) assignmentKeepsType(target ast.Expr, s *scope) bool {
	root := target
	for root.Kind() == ast.KindArrayDimFetch {
		root = ast.Narrow[ast.ArrayDimFetch](root).Array()
	}
	switch root.Kind() {
	case ast.KindVariable:
		name := ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](root))
		_, tagged := a.annotation(name)
		_, alone := a.annotation(token.TextNone)
		return !tagged && !alone && (root != target || strings.IndexByte(name, token.CharUnderscore) != 0)
	case ast.KindPropertyFetch:
		return root == target && a.fetchesTyped(target, s) && !a.fetchedOnInferred(target)
	case ast.KindStaticPropertyFetch, ast.KindArray, ast.KindList:
		return true
	}
	return false
}

func (a *Analyzer) fetchesTyped(e ast.Expr, s *scope) bool {
	defer a.unrecorded()()
	p, ok := a.fetchedProperty(e, s)
	return ok && !isUnknown(p.look.Member().Type())
}

func (a *Analyzer) fetchedOnInferred(e ast.Expr) bool {
	for e.Kind() == ast.KindPropertyFetch {
		e = ast.Narrow[ast.PropertyFetch](e).Object()
	}
	v, ok := ast.As[ast.Variable](e)
	return ok && a.takesUntyped(ast.VariableName(a.src.Text, v))
}

func (a *Analyzer) takesUntyped(name string) bool {
	for _, p := range a.fn.head.params.All() {
		if ast.VariableName(a.src.Text, p.Var()) == name {
			return a.fn.closure && p.Type().IsNil()
		}
	}
	return false
}

func (a *Analyzer) typedByChecks(before, then, after *scope) {
	if !a.enabled.has(MixedAssignment) || a.quiet > 0 {
		return
	}
	for i := range after.vars {
		if v := &after.vars[i]; v.mixed != 0 && (!isUnknown(v.typ) || checkedAndPassed(then, v)) && !typedAlready(before, v) {
			a.typedSince(v.name, v.mixed)
		}
	}
}

func checkedAndPassed(then *scope, v *variable) bool {
	held, ok := then.get(v.name)
	return ok && held.passed && held.typ != v.typ
}

func typedAlready(before *scope, v *variable) bool {
	held, ok := before.get(v.name)
	return ok && held.mixed == v.mixed && !held.untyped()
}

func (a *Analyzer) typedByReplacing(i ast.If, before, then, otherwise *scope) {
	if !a.enabled.has(MixedAssignment) || a.quiet > 0 {
		return
	}
	for k := range otherwise.vars {
		v := &otherwise.vars[k]
		if v.mixed == 0 || v.untyped() || typedAlready(before, v) || !a.assigns(i.Then().Node(), v.name) {
			continue
		}
		if left, ok := then.get(v.name); then.exited || !ok || !left.untyped() || !a.flow.mixed.shared(left.mixed, v.mixed) {
			a.typedSince(v.name, v.mixed)
		}
	}
}

func (a *Analyzer) typedByCall(s *scope, assert func()) {
	if !a.enabled.has(MixedAssignment) || a.quiet > 0 || !slices.ContainsFunc(s.vars, func(v variable) bool { return v.mixed != 0 && isUnknown(v.typ) }) {
		assert()
		return
	}
	before := a.clone(s)
	defer a.release(before)
	assert()
	for i := range s.vars {
		v := &s.vars[i]
		if held, ok := before.get(v.name); ok && v.mixed != 0 && isUnknown(held.typ) && held.typ != v.typ {
			a.typedSince(v.name, v.mixed)
		}
	}
}

func (a *Analyzer) typedSince(name string, held uint32) {
	m := &a.flow.mixed
	for assignment := range m.held(held) {
		if m.made[assignment].target.Span().Start >= m.blockStart {
			m.made[assignment].reported = false
		} else {
			m.typed = append(m.typed, typedLater{name, assignment})
		}
	}
}

func repeatedFrom(loop ast.Stmt) uint32 {
	switch loop.Kind() {
	case ast.KindWhile:
		return ast.Narrow[ast.While](loop).Cond().Span().Start
	case ast.KindFor:
		if cond := ast.Narrow[ast.For](loop).Cond(); cond.Len() > 0 {
			return cond.At(0).Span().Start
		}
	case ast.KindForeach:
		f := ast.Narrow[ast.Foreach](loop)
		if !f.Key().IsNil() {
			return f.Key().Span().Start
		}
		return f.Value().Span().Start
	}
	return 0
}

func (m *mixedAssignments) enterBlock(start uint32) (outer uint32) {
	outer = m.blockStart
	m.blockStart, m.loopStart = cmp.Or(m.loopStart, start), 0
	return outer
}

func (m *mixedAssignments) leaveStatement(st ast.Stmt, lost bool, s *scope) {
	switch st.Kind() {
	case ast.KindWhile, ast.KindDoWhile, ast.KindFor, ast.KindForeach, ast.KindSwitch:
		m.lost = lost
	}
	m.typed = slices.DeleteFunc(m.typed, func(t typedLater) bool {
		made := &m.made[t.assignment]
		if made.target.Span().Start < m.blockStart {
			return false
		}
		if v, ok := s.get(t.variable); s.exited || !ok || !v.untyped() || !m.holds(v.mixed, t.assignment) {
			made.reported = false
		}
		return true
	})
}

func (a *Analyzer) reportMixedAssignments(outer mixedBody) {
	m := &a.flow.mixed
	for i := range m.made[m.from:] {
		if made := &m.made[m.from+i]; made.reported {
			made.reported = false
			a.breach(MixedAssignment, made.target.Span(), msgMixedAssignment, made.target.Span().Text(a.src.Text))
		}
	}
	m.mixedBody = outer
}

func (a *Analyzer) returnsMixed(value ast.Expr, t types.Type, s *scope) {
	if a.inClosure() && a.whollyMixed(value, t, s) {
		a.flow.mixedReturns++
	}
}

func (a *Analyzer) whollyMixed(e ast.Expr, t types.Type, s *scope) bool {
	return a.enabled.has(MissingClosureReturnType) && isUnknown(t) && !a.flow.mixed.lost && a.insideKnownClass() && a.everyBranchMixed(e, s)
}

func (a *Analyzer) documentsNoReturn(m ast.MethodCall, object types.Type) bool {
	if object.Kind() != types.KindNamed {
		return false
	}
	k, ok := a.classNamed(object.Class())
	name, named := codex.MemberName(m.Name(), a.src.Text)
	if !ok || !named {
		return false
	}
	look, ok := a.callableMethod(k, object, name)
	return ok && isUnknown(a.memberType(look))
}

func returnsAnything(t types.Type) bool {
	return isUnknown(t) || opaqueCallable(t) || plainClosure(t)
}

func (a *Analyzer) everyBranchMixed(e ast.Expr, s *scope) bool {
	mixed := func(branch ast.Expr) bool {
		return isUnknown(a.quietly(branch, s).typ) && a.everyBranchMixed(branch, s)
	}
	switch e.Kind() {
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		return (t.Then().IsNil() || mixed(t.Then())) && mixed(t.Else())
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](e).Arms().All() {
			if arm.Body().Kind() != ast.KindThrow && !mixed(arm.Body()) {
				return false
			}
		}
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return b.Op() == token.Coalesce && mixed(b.Right())
	case ast.KindVariable:
		return !a.provenOffset(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e)))
	case ast.KindCall:
		if name, _, ok := a.calledFunction(e); ok {
			fn, found := a.cb.Function(name)
			return found && !a.cb.Builtin(fn.File()) && isUnknown(fn.Type())
		}
		return a.allOf(a.quietly(ast.Narrow[ast.Call](e).Callee(), s).typ, returnsAnything)
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](e)
		return a.documentsNoReturn(m, a.quietly(m.Object(), s).typ) || mixed(m.Object())
	case ast.KindStaticCall:
		return false
	}
	return true
}
