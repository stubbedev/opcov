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

type mixedHolding struct{ assignment, next, size uint32 }

type typedLater struct {
	variable   string
	assignment uint32
}

type mixedAssignments struct {
	mixedBody
	made     []mixedAssignment
	holdings []mixedHolding
	added    int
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
	m.added++
	m.holdings = append(m.holdings, mixedHolding{assignment, next, m.size(next) + 1})
	return uint32(len(m.holdings))
}

// size gives how many assignments a holding is made of.
func (m *mixedAssignments) size(id uint32) uint32 {
	if id == 0 {
		return 0
	}
	return m.holdings[id-1].size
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
	if m.extends(x, y) {
		return x
	}
	if m.extends(y, x) {
		return y
	}
	if m.size(x) < m.size(y) {
		x, y = y, x
	}
	for assignment := range m.held(y) {
		if !m.holds(x, assignment) {
			x = m.hold(assignment, x)
		}
	}
	return x
}

// extends tells whether one holding is another with assignments added to it, which are held
// after those of what they are added to.
func (m *mixedAssignments) extends(id, base uint32) bool {
	for id > base {
		id = m.holdings[id-1].next
	}
	return id == base
}

func (m *mixedAssignments) shared(x, y uint32) bool {
	for assignment := range m.held(x) {
		if m.holds(y, assignment) {
			return true
		}
	}
	return false
}

func keepAssignmentsFromBefore(before, after *scope) {
	for i, v := range after.vars.apart(&before.vars) {
		if held, ok := before.get(v.name); ok && !held.maybe && v.mixed != 0 && v.mixed != held.mixed {
			after.vars.edit(i).mixed = held.mixed
		}
	}
}

type mixedBody struct {
	from                  int
	typed                 []typedLater
	blockStart, loopStart uint32
	lost                  bool
	summed                bool
}

func (m *mixedAssignments) nest() (outer mixedBody) {
	outer, m.mixedBody = m.mixedBody, mixedBody{from: len(m.made)}
	return outer
}

func (m *mixedAssignments) reset() {
	*m = mixedAssignments{made: m.made[:0], holdings: m.holdings[:0], added: m.added}
}

func (a *Analyzer) mixedAssigned(target ast.Expr, value types.Type, s *scope) {
	if !a.enabled.has(MixedAssignment) {
		return
	}
	m := &a.flow.mixed
	if m.lost {
		return
	}
	assignment, made := m.find(target)
	if !isUnknown(value) && (!m.summed || !destructures(target)) || !a.insideKnownClass() || !a.assignmentKeepsType(target, s) {
		if made && a.tells() {
			m.made[assignment].reported = false
		}
		return
	}
	if !made {
		assignment = uint32(len(m.made))
		m.made = append(m.made, mixedAssignment{target: target})
	}
	if a.tells() {
		m.made[assignment].reported = true
	}
	if v, ok := ast.As[ast.Variable](target); ok {
		if i := s.find(ast.VariableName(a.src.Text, v)); i >= 0 {
			s.vars.edit(i).mixed = m.hold(assignment, 0)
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

func (a *Analyzer) sumsUnknown(e ast.Expr, s *scope) bool {
	b, ok := ast.As[ast.Binary](e)
	return ok && b.Op() == token.Plus && (isUnknown(a.quietly(b.Left(), s).typ) || isUnknown(a.quietly(b.Right(), s).typ))
}

func (a *Analyzer) argumentsTyped(d declared, args []argument, s *scope) {
	if !d.ok || !a.enabled.has(MixedAssignment) || a.cb.Builtin(d.member.File()) {
		return
	}
	for i, arg := range args {
		if p, held := a.variablePassed(d, i, arg, s); held >= 0 && isUnknown(s.vars.at(held).typ) {
			s.vars.edit(held).taken = a.arena.Import(p.Native()).ID()
		}
	}
}

func (a *Analyzer) passedBefore(value ast.Expr, s *scope) bool {
	if b, ok := ast.As[ast.Binary](value); ok && b.Op() == token.Coalesce {
		return a.passedBefore(b.Right(), s) && !isUnknown(a.quietly(b.Left(), s).typ)
	}
	v, held := a.heldVariable(value, s)
	return held && v.passed()
}

func (a *Analyzer) heldVariable(e ast.Expr, s *scope) (variable, bool) {
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return variable{}, false
	}
	return s.get(ast.VariableName(a.src.Text, v))
}

func (a *Analyzer) untyped(v *variable) bool { return a.unknownOrFalsy(v.typ) && !v.passed() }

func (a *Analyzer) unknownOrFalsy(t types.Type) bool {
	return isUnknown(t) || a.isFalsyMixed(t, types.MixedAny) || a.isFalsyMixed(t, types.MixedNonNull)
}

func (a *Analyzer) isFalsyMixed(t types.Type, of types.MixedKind) bool {
	return types.Equal(t, a.refinedType(a.arena.Mixed(of), a.truthiness(false)))
}

func (a *Analyzer) takesUnknownClass(s *scope) bool {
	if !a.givesUp() || a.initializesProperties() || a.capturesReferences() {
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

func (a *Analyzer) capturesReferences() bool {
	for _, use := range a.fn.head.uses.All() {
		if use.ByRef() {
			return true
		}
	}
	return false
}

func (a *Analyzer) enterStatement(st ast.Stmt, s *scope) (lost bool) {
	m := &a.flow.mixed
	if m.lost || !a.givesUp() {
		return m.lost
	}
	switch st.Kind() {
	case ast.KindExprStmt:
		m.lost = a.losesStatement(ast.Narrow[ast.ExprStmt](st).Expr(), s)
	case ast.KindReturn:
		m.lost = a.losesStatement(ast.Narrow[ast.Return](st).Value(), s)
	case ast.KindIf:
		m.lost = a.losesStatement(ast.Narrow[ast.If](st).Cond(), s)
	case ast.KindForeach:
		m.lost = a.losesStatement(ast.Narrow[ast.Foreach](st).Subject(), s)
	case ast.KindSwitch:
		for _, c := range ast.Narrow[ast.Switch](st).Cases().All() {
			m.lost = m.lost || a.losesStatement(c.Cond(), s)
		}
		return false
	}
	return m.lost
}

func (a *Analyzer) leavesUnread(e ast.Expr, s *scope) bool {
	return a.givesUp() && a.losesStatement(e, s)
}

// givesUp tells whether mixed values go unreported after an unknown class, as they do
// in Psalm.
func (a *Analyzer) givesUp() bool { return a.hidesAsPsalm() && a.enabled.has(MixedAssignment) }

// hidesAsPsalm tells whether what Psalm does not look at goes unreported. The proof
// rules, which alone set StrictCallees, leave nothing out.
func (a *Analyzer) hidesAsPsalm() bool { return a.infersAsPsalm() && a.strict&StrictCallees == 0 }

func (a *Analyzer) losesStatement(e ast.Expr, s *scope) bool {
	switch e.Kind() {
	case ast.KindVariable:
		if !isThis(e, a.src.Text) {
			return false
		}
		_, bound := s.get(token.TextThis)
		return !bound || a.atFileLevel()
	case ast.KindAssign:
		return a.losesStatement(ast.Narrow[ast.Assign](e).Value(), s)
	case ast.KindUnary:
		return a.losesStatement(ast.Narrow[ast.Unary](e).Operand(), s)
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return a.losesStatement(b.Left(), s) || b.Op() != token.Coalesce && a.losesStatement(b.Right(), s)
	case ast.KindCast:
		return a.losesStatement(ast.Narrow[ast.Cast](e).Operand(), s)
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](e)
		return a.losesStatement(d.Array(), s) || a.losesStatement(d.Dim(), s)
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		return a.losesStatement(t.Cond(), s) || a.losesStatement(t.Then(), s) || a.losesStatement(t.Else(), s)
	case ast.KindMatch:
		return a.losesMatch(ast.Narrow[ast.Match](e), s)
	case ast.KindThrow:
		return a.losesStatement(ast.Narrow[ast.Throw](e).Operand(), s)
	case ast.KindMethodCall:
		return a.losesStatement(ast.Narrow[ast.MethodCall](e).Object(), s)
	case ast.KindPropertyFetch:
		return a.losesStatement(ast.Narrow[ast.PropertyFetch](e).Object(), s)
	case ast.KindStaticCall:
		return a.namesUnknownClass(ast.Narrow[ast.StaticCall](e).Class(), s)
	case ast.KindStaticPropertyFetch:
		return a.namesUnknownClass(ast.Narrow[ast.StaticPropertyFetch](e).Class(), s)
	case ast.KindInstanceOf:
		return a.namesUnknownClass(ast.Narrow[ast.InstanceOf](e).Class(), s)
	}
	return false
}

func (a *Analyzer) losesMatch(m ast.Match, s *scope) bool {
	if a.losesStatement(m.Subject(), s) {
		return true
	}
	for _, arm := range m.Arms().All() {
		for _, cond := range arm.Conds().All() {
			if a.losesStatement(cond, s) {
				return true
			}
		}
		if a.losesStatement(arm.Body(), s) {
			return true
		}
	}
	return false
}

// enterElseIf gives up from here on what follows, where the condition names an unknown class.
func (a *Analyzer) enterElseIf(cond ast.Expr, s *scope) {
	m := &a.flow.mixed
	m.lost = m.lost || a.givesUp() && a.losesStatement(cond, s)
}

func (a *Analyzer) namesUnknownClass(ref ast.Expr, s *scope) bool {
	r, ok := codex.ClassOf(ref, a.src)
	return ok && !guarded(s, names.Class, r.Name) && a.undeclaredClass(r.Name) && !a.inRepeatedLoop()
}

func (a *Analyzer) inRepeatedLoop() bool {
	return slices.ContainsFunc(a.exits[a.fn.exits:], func(e exit) bool { return e.loop && !endsInBreak(e.stmt) && repeatsWrites(e.stmt) })
}

func repeatsWrites(loop ast.Stmt) bool {
	repeats := false
	writes := func(ast.Expr) { repeats = true }
	passes := func(args ast.ArgList) {
		for _, arg := range args.Args().All() {
			_, held := root(arg.Value())
			repeats = repeats || held
		}
	}
	ast.Walk(loop.Node(), func(n ast.Node) bool {
		if n != loop.Node() {
			codex.WriteTargets(n, writes)
		}
		switch n.Kind() {
		case ast.KindCall:
			passes(ast.Narrow[ast.Call](n).Args())
		case ast.KindStaticCall:
			passes(ast.Narrow[ast.StaticCall](n).Args())
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			_, held := root(call.Object())
			repeats = repeats || held
			passes(call.Args())
		}
		return !repeats
	})
	return repeats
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
		return root == target && a.fetchesTyped(target, s)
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

func (a *Analyzer) typedByChecks(cond ast.Expr, before, after *scope) {
	if !a.enabled.has(MixedAssignment) || a.quiet > 0 {
		return
	}
	from, disjoined := lastAlternatives(cond)
	rederived := disjoined && assignsSince(cond, from)
	reached := after.vars.apart(&before.vars)
	if rederived {
		reached = after.vars.all()
	}
	for _, v := range reached {
		if v.mixed == 0 || v.by == narrowedByOther {
			continue
		}
		typed := !a.unknownOrFalsy(v.typ) || rederived && v.typ.Mixed() == types.MixedTruthy
		if typed && !a.typedAlready(before, v) {
			a.typedSince(v.name, v.mixed)
		}
	}
}

func assignsSince(cond ast.Expr, from uint32) (found bool) {
	ast.Walk(cond.Node(), func(n ast.Node) bool {
		found = found || n.Kind() == ast.KindAssign && n.Span().Start >= from
		return !found
	})
	return found
}

func (a *Analyzer) typedAlready(before *scope, v *variable) bool {
	held, ok := before.get(v.name)
	return ok && held.mixed == v.mixed && !a.untyped(&held)
}

func (a *Analyzer) typedByLastAlternatives(cond ast.Expr, otherwise *scope) {
	if !a.enabled.has(MixedAssignment) || a.quiet > 0 {
		return
	}
	from, ok := lastAlternatives(cond)
	if !ok {
		return
	}
	m := &a.flow.mixed
	for _, v := range otherwise.vars.all() {
		if v.mixed == 0 || isUnknown(v.typ) && !v.passed() && v.typ.Mixed() != types.MixedTruthy {
			continue
		}
		for assignment := range m.held(v.mixed) {
			if made := &m.made[assignment]; made.target.Span().Start >= from && made.target.Span().End <= cond.Span().End {
				made.reported = false
			}
		}
	}
}

func lastAlternatives(cond ast.Expr) (from uint32, ok bool) {
	for {
		b, disjoined := ast.As[ast.Binary](cond)
		if !disjoined || b.Op().Connective() != token.BooleanOr {
			return from, ok
		}
		from, ok, cond = b.Right().Span().Start, true, b.Left()
	}
}

func (a *Analyzer) typedByReplacing(i ast.If, before, then, otherwise *scope) {
	if !a.enabled.has(MixedAssignment) || a.quiet > 0 {
		return
	}
	for _, v := range otherwise.vars.apart(&before.vars) {
		if v.mixed == 0 || a.untyped(v) || v.by == narrowedByOther || a.typedAlready(before, v) || !a.assigns(i.Then().Node(), v.name) {
			continue
		}
		if tested, ok := a.assignmentTo(v.name, i.Cond().Node(), i.Cond().Span().End); ok && a.assignedBefore(v.name, tested) {
			continue
		}
		if left, ok := then.get(v.name); then.exited || !ok || !a.untyped(&left) || !a.flow.mixed.shared(left.mixed, v.mixed) {
			a.typedSince(v.name, v.mixed)
		}
	}
}

func (a *Analyzer) typedByCall(s *scope, assert func()) {
	if !a.enabled.has(MixedAssignment) || a.quiet > 0 || !s.vars.any(anyVariable, func(v *variable) bool { return v.mixed != 0 && isUnknown(v.typ) }) {
		assert()
		return
	}
	before := a.clone(s)
	defer a.release(before)
	assert()
	for _, v := range s.vars.apart(&before.vars) {
		if held, ok := before.get(v.name); ok && v.mixed != 0 && isUnknown(held.typ) && held.typ != v.typ {
			a.typedSince(v.name, v.mixed)
		}
	}
}

func (a *Analyzer) typedSince(name string, held uint32) {
	m := &a.flow.mixed
	for assignment := range m.held(held) {
		switch target := m.made[assignment].target; {
		case target.Span().Start >= m.blockStart:
			m.made[assignment].reported = false
		case !a.assignedBefore(name, target):
			m.typed = append(m.typed, typedLater{name, assignment})
		}
	}
}

func (a *Analyzer) assignedBefore(name string, target ast.Expr) bool {
	_, assigned := a.assignmentTo(name, a.fn.body.Node(), target.Span().Start)
	return assigned || takes(a.fn.head.params, name, a.src.Text)
}

func (a *Analyzer) assignmentTo(name string, in ast.Node, end uint32) (target ast.Expr, ok bool) {
	assigned := func(written ast.Expr) {
		if v, named := ast.As[ast.Variable](written); !ok && named && written.Span().Start < end && ast.VariableName(a.src.Text, v) == name {
			target, ok = written, true
		}
	}
	ast.Walk(in, func(n ast.Node) bool {
		if n.Span().Start < end {
			codex.WriteTargets(n, assigned)
		}
		return !ok && n.Span().Start < end
	})
	return target, ok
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

func (a *Analyzer) leaveStatement(st ast.Stmt, lost bool, s *scope) {
	m := &a.flow.mixed
	switch st.Kind() {
	case ast.KindWhile, ast.KindDoWhile, ast.KindFor, ast.KindForeach, ast.KindSwitch:
		m.lost = lost
	}
	m.typed = slices.DeleteFunc(m.typed, func(t typedLater) bool {
		made := &m.made[t.assignment]
		if made.target.Span().Start < m.blockStart {
			return false
		}
		if v, ok := s.get(t.variable); s.exited || !ok || !a.untyped(&v) || !m.holds(v.mixed, t.assignment) {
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

func endsInBreak(loop ast.Stmt) bool {
	var body ast.Stmt
	switch loop.Kind() {
	case ast.KindWhile:
		body = ast.Narrow[ast.While](loop).Body()
	case ast.KindDoWhile:
		body = ast.Narrow[ast.DoWhile](loop).Body()
	case ast.KindFor:
		body = ast.Narrow[ast.For](loop).Body()
	case ast.KindForeach:
		body = ast.Narrow[ast.Foreach](loop).Body()
	}
	block, ok := ast.As[ast.Block](body)
	if !ok {
		return body.Kind() == ast.KindBreak
	}
	stmts := block.Stmts()
	return stmts.Len() > 0 && stmts.At(stmts.Len()-1).Kind() == ast.KindBreak
}
