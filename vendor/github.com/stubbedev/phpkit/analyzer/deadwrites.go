package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type writeCodes struct{ unread, overwritten, unusedFlow Code }

var deadCodes = [...]writeCodes{
	writeAssigned:            {UnusedAssignment, OverwrittenAssignment, UnusedAssignmentFlow},
	writeStepped:             {UnusedStep, OverwrittenStep, UnusedStepFlow},
	writeForeachValue:        {UnusedForeachValue, OverwrittenForeachValue, UnusedForeachValueFlow},
	writeForeachValueWithKey: {UnusedForeachValue, OverwrittenForeachValue, UnusedForeachValueFlow},
	writeForeachKey:          {UnusedForeachKey, OverwrittenForeachKey, UnusedForeachKeyFlow},
	writeCaught:              {UnusedCaughtFlow, UnusedCaughtFlow, UnusedCaughtFlow},
	writeItem:                {UnusedArrayItem, OverwrittenArrayItem, UnusedArrayItemFlow},
}

var loopOverwriteCodes = codes(ForeachValueOverwrite, ForeachKeyOverwrite, ForOverwrite)

var deadWriteCodes = func() codeSet {
	all := codes(UnreadVariable, RedundantAssignment)
	for _, c := range deadCodes[writeAssigned:] {
		all = all.union(codes(c.unread, c.overwritten, c.unusedFlow))
	}
	return all
}()

var writeFlowCodes = deadWriteCodes.union(loopOverwriteCodes).union(unusedInputCodes)

type noteList[T comparable] struct {
	all  []T
	from int
}

func (l *noteList[T]) add(note T) { l.all = append(l.all, note) }

func (l *noteList[T]) current() []T { return l.all[l.from:] }

func (l *noteList[T]) remember(note T, holds bool) {
	i := slices.Index(l.current(), note)
	switch {
	case holds && i < 0:
		l.add(note)
	case !holds && i >= 0:
		l.all = slices.Delete(l.all, l.from+i, l.from+i+1)
	}
}

func (l *noteList[T]) nest() (outer int) {
	outer, l.from = l.from, len(l.all)
	return outer
}

func (l *noteList[T]) leave(outer int) { l.all, l.from = l.all[:l.from], outer }

type writeNotes struct {
	doubted noteList[string]
	escaped noteList[ast.NodeID]
	throws  noteList[ast.NodeID]
	ended   noteList[ast.NodeID]
	arrays  noteList[ast.NodeID]
	skipped noteList[ast.NodeID]
	same    noteList[ast.NodeID]
	guards  noteList[ast.NodeID]
	keys    noteList[knownKey]
	tries   int
}

func (n *writeNotes) enterBody() (outer int) {
	outer, n.tries = n.tries, 0
	return outer
}

type knownKey struct {
	dim ast.NodeID
	key types.Type
}

type noteMarks struct{ tries, doubted, throws, escaped, ended, arrays, skipped, same, guards, keys int }

func (n *writeNotes) nest() noteMarks {
	return noteMarks{
		doubted: n.doubted.nest(), tries: n.enterBody(), throws: n.throws.nest(), escaped: n.escaped.nest(), ended: n.ended.nest(),
		arrays: n.arrays.nest(), skipped: n.skipped.nest(), same: n.same.nest(), guards: n.guards.nest(), keys: n.keys.nest(),
	}
}

func (n *writeNotes) leave(outer noteMarks) {
	n.doubted.leave(outer.doubted)
	n.tries = outer.tries
	n.throws.leave(outer.throws)
	n.escaped.leave(outer.escaped)
	n.ended.leave(outer.ended)
	n.arrays.leave(outer.arrays)
	n.skipped.leave(outer.skipped)
	n.same.leave(outer.same)
	n.guards.leave(outer.guards)
	n.keys.leave(outer.keys)
}

type bodyHead struct {
	params ast.Nodes[ast.Param]
	uses   ast.Nodes[ast.ClosureUse]
	shared []string
	// captures hold what the variables captured by reference may hold whenever the closure
	// runs, where the function lists all that is written to them.
	captures   []written
	returnsRef bool
	constructs bool
	hinted     uint32
	closure    ast.Span
	returns    ast.Span
}

func (a *Analyzer) tracksWrites() bool {
	return a.reportsWrites(FeatureReportDeadWrites, deadWriteCodes) || a.reportsWrites(FeatureReportLoopOverwrites, loopOverwriteCodes) ||
		a.reportsWrites(FeatureReportUnusedParameters, unusedInputCodes) || a.fn.head.constructs && a.enabled.has(UnusedConstructorParameter) ||
		a.fn.head.uses.Len() > 0 && a.enabled.has(UnusedClosureUse)
}

func (a *Analyzer) reportsWrites(feature Feature, found codeSet) bool {
	return a.features&feature != 0 && a.enabled.intersects(found)
}

func (a *Analyzer) noteSame(target ast.Expr, value valued, written bool, s *scope) {
	if a.tracksWrites() && a.tells() {
		a.flow.notes.same.remember(target.ID(), !written && a.alreadyHeld(target, value, s))
	}
}

func (a *Analyzer) alreadyHeld(target ast.Expr, value valued, s *scope) bool {
	if value.typ.IsNil() || !literal(value.typ) {
		return false
	}
	held, ok := a.targetHolds(target, s)
	return ok && held == value
}

func (a *Analyzer) targetHolds(target ast.Expr, s *scope) (valued, bool) {
	switch target.Kind() {
	case ast.KindVariable:
		held, ok := s.get(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](target)))
		return held.valued, ok && !held.maybe
	case ast.KindArrayDimFetch:
		if held, ok := a.pathHeld(target, s); ok {
			return held, true
		}
		d := ast.Narrow[ast.ArrayDimFetch](target)
		if d.Dim().IsNil() {
			return valued{}, false
		}
		key := a.arena.CastKey(a.quietly(d.Dim(), s).typ)
		if !literalKey(key) {
			return valued{}, false
		}
		held, ok := a.targetHolds(d.Array(), s)
		if !ok || held.native.IsNil() || a.offsetPresence(held.typ, key) != present || a.offsetPresence(held.native, key) != present {
			return valued{}, false
		}
		return held.each(func(t types.Type) types.Type { return a.shapeValues(t, key) }), true
	}
	return valued{}, false
}

func (a *Analyzer) noteSkipped(st ast.Stmt, skipped bool) {
	if a.tracksWrites() {
		a.flow.notes.skipped.remember(st.ID(), skipped)
	}
}

func (a *Analyzer) noteEnd(st ast.Stmt, exited bool) {
	if a.tracksWrites() {
		a.flow.notes.ended.remember(st.ID(), exited)
	}
}

func (a *Analyzer) noteUncaught(c ast.Catch, dead bool) {
	if a.tracksWrites() {
		a.flow.notes.ended.remember(c.ID(), dead)
	}
}

func (a *Analyzer) noteArgument(d declared, i int, arg ast.Arg) {
	if !a.tracksWrites() {
		return
	}
	v, ok := dimRoot(arg.Value())
	if !ok {
		return
	}
	if !d.ok && !d.callable.HasSignature() {
		a.flow.notes.doubted.remember(ast.VariableName(a.src.Text, v), true)
		return
	}
	a.flow.notes.escaped.remember(arg.Value().ID(), d.byRef(i, argumentName(arg, a.src.Text)))
}

func argumentName(arg ast.Arg, src string) string {
	if arg.Name().IsNil() {
		return token.TextNone
	}
	return arg.Name().Span().Text(src)
}

func dimRoot(e ast.Expr) (ast.Variable, bool) {
	for e.Kind() == ast.KindArrayDimFetch {
		e = ast.Narrow[ast.ArrayDimFetch](e).Array()
	}
	return ast.As[ast.Variable](e)
}

func (a *Analyzer) assign(target ast.Expr, value valued, s *scope) {
	a.sweptWritten(target, s)
	outer := a.pursued
	a.pursued = target
	a.put(target, value, s)
	a.pursued = outer
}

// put is assign for what a target comes to hold through something that refers to it.
func (a *Analyzer) put(target ast.Expr, value valued, s *scope) {
	if v, ok := dimRoot(target); ok {
		if name := ast.VariableName(a.src.Text, v); superglobals[name] && s.find(name) < 0 {
			a.superglobalHeld(name, s)
		}
	}
	a.aliasesWritten(target, s)
	a.assignTracked(target, value, s)
	a.inferredAssigned(target, value, s)
	a.globalAssigned(target, value, s)
	a.referenceAssigned(target, s)
	a.foreachReferenceAssigned(target, s)
	a.hookedAssigned(target, s)
	a.staticWritten(target, s)
	a.crowdedWritten(target, s)
	a.handedWritten(target, value, s)
}

func (a *Analyzer) assignTracked(target ast.Expr, value valued, s *scope) {
	if !a.tracksWrites() {
		a.assignTarget(target, value, s)
		return
	}
	v, ok := dimRoot(target)
	if !ok {
		a.assignTarget(target, value, s)
		return
	}
	name := ast.VariableName(a.src.Text, v)
	if target.Kind() == ast.KindVariable {
		a.assignTarget(target, value, s)
		held, _ := s.get(name)
		a.flow.notes.escaped.remember(target.ID(), a.anyOf(held.typ, a.destructible))
		return
	}
	if a.writesReference(target, s) {
		a.flow.notes.escaped.remember(target.ID(), true)
	}
	before, found := s.get(name)
	replaced := !found || a.anyOf(before.typ, takesOffsets)
	a.assignTarget(target, value, s)
	after, _ := s.get(name)
	if d := ast.Narrow[ast.ArrayDimFetch](target); d.Array().Kind() == ast.KindVariable && !d.Dim().IsNil() && a.allOf(before.typ, isString) {
		key := a.quietly(d.Dim(), s).typ
		replaced = !a.writeFails(d, before.typ, key, value.typ)
	}
	a.flow.notes.arrays.remember(target.ID(), replaced && (a.allOf(after.typ, isArray) || a.allOf(after.typ, isString)))
}

func (a *Analyzer) writesReference(target ast.Expr, s *scope) bool {
	if s.references.live() == 0 {
		return false
	}
	at, ok := a.assignedSlot(target)
	return ok && len(s.beneath(at)) > 0
}

func takesOffsets(t types.Type) bool { return isArray(t) || isString(t) || isNull(t) }

func (a *Analyzer) literalOffset(dim ast.Expr) (types.Type, bool) {
	lit, ok := ast.As[ast.Literal](dim)
	if !ok {
		return a.notedKey(dim)
	}
	key := a.arena.CastKey(codex.LiteralType(a.arena, lit, a.src.Text))
	return key, literalKey(key)
}

func (a *Analyzer) notedKey(dim ast.Expr) (types.Type, bool) {
	for _, known := range a.flow.notes.keys.current() {
		if known.dim == dim.ID() {
			return known.key, true
		}
	}
	return types.Type{}, false
}

func (a *Analyzer) noteKey(dim ast.Expr, value types.Type) {
	if !a.tracksWrites() || dim.Kind() == ast.KindLiteral {
		return
	}
	keys := &a.flow.notes.keys
	if before, ok := a.notedKey(dim); ok {
		keys.remember(knownKey{dim: dim.ID(), key: before}, false)
	}
	if !literal(value) && value.Kind() != types.KindFloatLit {
		return
	}
	if key := a.arena.CastKey(value); literalKey(key) {
		keys.add(knownKey{dim: dim.ID(), key: key})
	}
}

func (a *Analyzer) noteThrown(at ast.NodeID, outer bool) {
	if a.flow.notes.tries > 0 && a.tracksWrites() {
		a.flow.notes.throws.remember(at, a.flow.threw)
	}
	a.flow.threw = outer
}

func (a *Analyzer) entersThrowing() (outer bool) {
	outer, a.flow.threw = a.flow.threw, false
	return outer
}

func (a *Analyzer) noteReleased(target ast.Expr, held types.Type) {
	if a.tracksWrites() {
		a.flow.notes.guards.remember(target.ID(), a.releases(held))
	}
}

func (a *Analyzer) releases(t types.Type) bool {
	return isUnknown(t) || a.anyOf(t, func(atom types.Type) bool {
		switch {
		case isArray(atom):
			_, value := a.keyValue(atom)
			return a.releases(value)
		case atom.Kind() == types.KindResource:
			return true
		}
		return !isScalar(atom) && !isNull(atom)
	})
}

func (a *Analyzer) destructible(t types.Type) bool {
	switch t.Kind() {
	case types.KindTemplate:
		return a.anyOf(t.Bound(), a.destructible)
	case types.KindNamed:
		k, ok := a.classNamed(t.Class())
		return ok && destructs(k)
	case types.KindIntersection:
		for part := range t.Elems() {
			if a.destructible(part) {
				return true
			}
		}
	}
	return false
}

func destructs(k codex.Class) bool {
	_, declared := k.Method(token.TextDestructor)
	return declared
}

func (a *Analyzer) deadWrites(body ast.Block) {
	if !a.reports(writeFlowCodes) || !a.tracksWrites() {
		return
	}
	for _, id := range a.flow.notes.skipped.current() {
		a.doubtWritten(a.tree.Node(id))
	}
	w := &a.writeFlow
	w.reset(a)
	w.head(a.fn.head)
	w.block(body)
	if w.opaque || len(w.names) == 0 {
		return
	}
	w.resolve()
	for _, name := range a.flow.notes.doubted.current() {
		if i, ok := w.index[name]; ok {
			w.names[i].escaped, w.names[i].doubted = true, true
		}
	}
	w.shareReferences()
	w.settleUses()
	a.unusedInputs(body, w)
	if a.reportsWrites(FeatureReportDeadWrites, deadWriteCodes) {
		a.reportDeadWrites(w)
	}
	if a.reportsWrites(FeatureReportLoopOverwrites, loopOverwriteCodes) {
		a.reportLoopOverwrites(w)
	}
}

func (a *Analyzer) doubtWritten(skipped ast.Node) {
	doubt := func(target ast.Expr) {
		ast.Walk(target, func(n ast.Node) bool {
			if v, ok := ast.As[ast.Variable](n); ok {
				a.flow.notes.doubted.remember(ast.VariableName(a.src.Text, v), true)
			}
			return true
		})
	}
	ast.Walk(skipped, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindAssign:
			doubt(ast.Narrow[ast.Assign](n).Target())
		case ast.KindForeach:
			loop := ast.Narrow[ast.Foreach](n)
			doubt(loop.Key())
			doubt(loop.Value())
		case ast.KindCatch:
			doubt(ast.Narrow[ast.Catch](n).Var().Expr())
		case ast.KindUnset:
			for _, target := range ast.Narrow[ast.Unset](n).Vars().All() {
				doubt(target)
			}
		case ast.KindArg:
			doubt(ast.Narrow[ast.Arg](n).Value())
		case ast.KindPostfix, ast.KindUnary:
			if operand, _, ok := stepped(ast.Narrow[ast.Expr](n)); ok {
				doubt(operand)
			}
		}
		return !isDeclaration(n)
	})
}

func (a *Analyzer) reportDeadWrites(w *writeFlow) {
	same := a.flow.notes.same.current()
	for i := range w.writes {
		write := &w.writes[i]
		name := &w.names[write.name]
		if write.kind == writeUntold || name.escaped || name.ignored() {
			continue
		}
		if write.kind == writeAssigned && (write.slot != slotWhole || write.used) && slices.Contains(same, write.target) {
			a.report(named(RedundantAssignment, write.at, write.at.Text(a.src.Text)))
			continue
		}
		if code, dead := w.deadCode(write, name); dead {
			a.report(named(code, write.at, a.writtenTo(write)))
		}
	}
}

func (a *Analyzer) writtenTo(write *variableWrite) string {
	if write.kind == writeItem {
		return write.key.String()
	}
	return write.at.Text(a.src.Text)
}

func (w *writeFlow) deadCode(write *variableWrite, name *writtenName) (Code, bool) {
	found := deadCodes[write.kind]
	switch {
	case write.used || write.covered || write.kind == writeItem && !w.writes[write.parent-1].used:
		return 0, false
	case write.observed:
		return found.unusedFlow, !write.doubtful
	case write.kind == writeCaught || write.kind == writeForeachValueWithKey:
		return 0, false
	case write.kind == writeAssigned && write.slot == slotWhole && !name.read && !w.everObserved(name):
		return UnreadVariable, true
	case write.overwritten:
		return found.overwritten, true
	}
	return found.unread, !write.doubtful
}

func (w *writeFlow) everObserved(name *writtenName) bool {
	for id := name.writes; id != 0; id = w.writes[id-1].next {
		if w.writes[id-1].observed {
			return true
		}
	}
	return false
}

func (a *Analyzer) reportLoopOverwrites(w *writeFlow) {
	for _, b := range w.bindings {
		write := &w.writes[b.write]
		if !b.overwrites || w.names[write.name].doubted {
			continue
		}
		code := ForOverwrite
		switch {
		case b.iterates && write.kind == writeForeachKey:
			code = ForeachKeyOverwrite
		case b.iterates:
			code = ForeachValueOverwrite
		}
		a.report(named(code, ast.Span{Start: b.start, End: write.at.End}, write.at.Text(a.src.Text)))
	}
}
