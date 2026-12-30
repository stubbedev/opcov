package analyzer

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type flowKind uint8

const (
	flowSequence flowKind = iota
	flowChoice
	flowLoop
	flowRepeat
	flowSwitch
	flowDefault
	flowTry
	flowArrow
	flowRead
	flowReadAll
	flowWrite
	flowDiscard
	flowReturn
	flowBreak
	flowContinue
	flowThrow
	flowStop
	flowDoubt
	flowDoubtName
	flowBindings
	flowEscape
	flowMayThrow
)

const rootFlow = 0

type flowNode struct {
	kind flowKind
	name uint32
	slot uint32
	last uint32
	prev uint32
}

func (n flowNode) reading() uint32 { return n.last }

const (
	slotDoubt uint32 = iota
	slotContainer
	slotUnknown
	firstOffsetSlot
)

const (
	slotWhole = slotDoubt
	noDoubt   = ^uint32(0)
)

type writtenName struct {
	name    string
	slots   uint32
	base    uint32
	writes  uint32
	targets uint32
	order   uint32
	into    uint32
	named   uint32
	read    bool
	escaped bool
	doubted bool
	refers  bool
}

func (n writtenName) bit(slot, target uint32) uint32 { return n.base + slot*(n.targets+1) + target }

func (n writtenName) bits() uint32 { return n.slots * (n.targets + 1) }

func (n writtenName) ignored() bool { return strings.HasPrefix(n.name, ignoredPrefix) }

type nameOffset struct {
	name uint32
	key  types.Type
}

type writeKind uint8

const (
	writeUntold writeKind = iota
	writeAssigned
	writeStepped
	writeForeachValue
	writeForeachValueWithKey
	writeForeachKey
	writeCaught
	writeItem
)

type variableWrite struct {
	name        uint32
	slot        uint32
	next        uint32
	loop        uint32
	parent      uint32
	items       uint32
	key         types.Type
	at          ast.Span
	target      ast.NodeID
	kind        writeKind
	replaces    bool
	observed    bool
	used        bool
	covered     bool
	overwritten bool
	doubtful    bool
	spread      bool
	fed         bool
}

type valueFlow struct{ source, target uint32 }

type loopBinding struct {
	write      uint32
	loop       uint32
	start      uint32
	iterates   bool
	overwrites bool
}

const (
	bindingLive uint32 = iota
	bindingArmed
	bindingStates
)

type valueContext struct {
	into     uint32
	direct   bool
	consumed bool
}

var consumedValue = valueContext{consumed: true}

type writeFlow struct {
	a        *Analyzer
	nodes    []flowNode
	names    []writtenName
	writes   []variableWrite
	index    map[string]uint32
	offsets  map[nameOffset]uint32
	at       uint32
	opaque   bool
	skipping bool

	argumentsRead bool

	sets    []uint64
	width   int
	markers uint32
	targets []loopTarget

	value    valueContext
	loops    uint32
	own      uint32
	bindings []loopBinding
	probes   uint32
	reads    []valueFlow
	taken    []valueFlow
	taker    uint32
	sharing  []uint32
	passed   int
	inputs   []valueFlow
	sources  []uint64
	pending  []flowVisit
}

func (w *writeFlow) reset(a *Analyzer) {
	if w.index == nil {
		w.index, w.offsets = map[string]uint32{}, map[nameOffset]uint32{}
	}
	clear(w.index)
	clear(w.offsets)
	w.a, w.at, w.opaque, w.skipping, w.argumentsRead = a, rootFlow, false, false, false
	w.nodes, w.names, w.writes = append(w.nodes[:0], flowNode{kind: flowSequence}), w.names[:0], w.writes[:0]
	w.sets, w.targets = w.sets[:0], w.targets[:0]
	w.value, w.loops, w.own, w.bindings = consumedValue, 0, 0, w.bindings[:0]
	w.reads, w.taken, w.inputs = w.reads[:0], w.taken[:0], w.inputs[:0]
	w.taker = 0
}

func (w *writeFlow) src() string { return w.a.src.Text }

func (w *writeFlow) add(n flowNode) uint32 {
	id := uint32(len(w.nodes))
	n.prev = w.nodes[w.at].last
	w.nodes[w.at].last = id
	w.nodes = append(w.nodes, n)
	return id
}

func (w *writeFlow) in(kind flowKind, build func()) {
	outer := w.at
	w.at = w.add(flowNode{kind: kind})
	build()
	w.at = outer
}

func (w *writeFlow) optional(build func()) {
	w.in(flowChoice, func() {
		w.in(flowSequence, build)
		w.add(flowNode{kind: flowSequence})
	})
}

func (w *writeFlow) named(name string) (uint32, bool) {
	if name == token.TextThis || superglobals[name] {
		return 0, false
	}
	i, ok := w.index[name]
	if !ok {
		i = uint32(len(w.names))
		w.index[name] = i
		w.names = append(w.names, writtenName{name: name, slots: firstOffsetSlot})
	}
	w.names[i].named++
	return i, true
}

func (w *writeFlow) offset(name uint32, dim ast.Expr) uint32 {
	key, ok := w.a.literalOffset(dim)
	if !ok {
		return slotUnknown
	}
	at := nameOffset{name: name, key: key}
	slot, ok := w.offsets[at]
	if !ok {
		slot = w.names[name].slots
		w.names[name].slots++
		w.offsets[at] = slot
	}
	return slot
}

func (w *writeFlow) read(v ast.Variable, slot func(name uint32) uint32) {
	name, ok := w.named(ast.VariableName(w.src(), v))
	if !ok {
		return
	}
	w.names[name].read = true
	if w.taker != 0 {
		w.taken = append(w.taken, valueFlow{source: name, target: w.taker - 1})
	}
	w.add(flowNode{kind: flowRead, name: name, slot: slot(name), last: w.targetOf(name)})
}

func (w *writeFlow) targetOf(name uint32) uint32 {
	into := w.value.into
	if into == 0 {
		return 0
	}
	n := &w.names[name]
	if n.into != into {
		n.into = into
		n.targets++
		w.reads = append(w.reads, valueFlow{source: name, target: into - 1})
	}
	return n.targets
}

func (w *writeFlow) within(v valueContext, build func()) {
	outer := w.value
	w.value = v
	build()
	w.value = outer
}

func wholeSlot(uint32) uint32 { return slotWhole }

func containerSlot(uint32) uint32 { return slotContainer }

func (w *writeFlow) escape(e ast.Expr) {
	if v, ok := dimRoot(e); ok {
		if name, ok := w.named(ast.VariableName(w.src(), v)); ok {
			w.names[name].escaped = true
			w.names[name].refers = w.names[name].refers || e.Kind() == ast.KindArrayDimFetch
			w.add(flowNode{kind: flowEscape, name: name})
		}
	}
}

// refer notes that an item of an array is a reference.
func (w *writeFlow) refer(array ast.Expr) {
	w.escape(array)
	if name, ok := w.rootOf(array); ok {
		w.names[name].refers = true
	}
}

func (w *writeFlow) rootOf(e ast.Expr) (uint32, bool) {
	v, ok := dimRoot(e)
	if !ok {
		return 0, false
	}
	name, ok := w.index[ast.VariableName(w.src(), v)]
	return name, ok
}

// take notes that a target takes an item of an array, or each of the targets in a list.
func (w *writeFlow) take(target, array ast.Expr) {
	if target.IsNil() {
		return
	}
	if list(target) {
		for _, item := range listed(target).All() {
			if !item.IsNil() {
				w.take(item.Value(), array)
			}
		}
		return
	}
	source, given := w.rootOf(array)
	taker, known := w.rootOf(target)
	if given && known {
		w.taken = append(w.taken, valueFlow{source: source, target: taker})
	}
}

// shareReferences lets the writes to the items of a copy escape where the array it
// was copied from has a reference in it: PHP keeps the reference in both.
func (w *writeFlow) shareReferences() {
	w.sharing = w.sharing[:0]
	for i, name := range w.names {
		if name.refers {
			w.sharing = append(w.sharing, uint32(i))
		}
	}
	if len(w.sharing) == 0 {
		return
	}
	bySource := func(x, y valueFlow) int { return cmp.Compare(x.source, y.source) }
	slices.SortFunc(w.taken, bySource)
	for len(w.sharing) > 0 {
		source := w.sharing[len(w.sharing)-1]
		w.sharing = w.sharing[:len(w.sharing)-1]
		at, _ := slices.BinarySearchFunc(w.taken, valueFlow{source: source}, bySource)
		for ; at < len(w.taken) && w.taken[at].source == source; at++ {
			w.passed++
			if target := w.taken[at].target; !w.names[target].refers {
				w.names[target].refers = true
				w.sharing = append(w.sharing, target)
			}
		}
	}
	for _, write := range w.writes {
		if write.kind != writeItem && write.slot != slotWhole && w.names[write.name].refers {
			w.names[write.name].escaped = true
		}
	}
}

func (w *writeFlow) untrack(v ast.Variable) {
	if name, ok := w.named(ast.VariableName(w.src(), v)); ok {
		w.names[name].escaped = true
	}
}

func (w *writeFlow) escapes(n ast.Expr) bool {
	return slices.Contains(w.a.flow.notes.escaped.current(), n.ID())
}

func (w *writeFlow) head(h bodyHead) {
	for _, p := range h.params.All() {
		if p.ByRef() || p.Modifiers().Len() > 0 {
			w.untrack(p.Var())
		} else {
			w.write(p.Var().Expr(), writeUntold)
		}
	}
	for _, use := range h.uses.All() {
		if use.ByRef() {
			w.untrack(use.Var())
		} else {
			w.write(use.Var().Expr(), writeUntold)
		}
	}
	for _, array := range h.shared {
		if name, ok := w.index[array]; ok {
			w.names[name].refers = true
		}
	}
}

func (w *writeFlow) block(b ast.Block) {
	if !b.IsNil() {
		w.stmts(b.Stmts())
	}
}

func (w *writeFlow) stmts(list ast.Nodes[ast.Stmt]) {
	for _, st := range list.All() {
		w.visit(st)
		if !slices.Contains(w.a.flow.notes.ended.current(), st.ID()) {
			continue
		}
		if e, ok := ast.As[ast.ExprStmt](st); ok {
			if ends(e.Expr()) || e.Expr().Kind() == ast.KindNew {
				w.add(flowNode{kind: flowStop})
			} else {
				w.add(flowNode{kind: flowDoubt})
			}
		}
		return
	}
}

func (w *writeFlow) body(st ast.Stmt) {
	if b, ok := ast.As[ast.Block](st); ok {
		w.block(b)
		return
	}
	if !st.IsNil() {
		w.visit(st)
	}
}

func (w *writeFlow) visit(st ast.Stmt) {
	outer := w.skipping
	w.skipping = outer || slices.Contains(w.a.flow.notes.skipped.current(), st.ID())
	w.stmt(st)
	if e, ok := ast.As[ast.ExprStmt](st); ok && w.skipping && ends(e.Expr()) {
		w.add(flowNode{kind: flowDoubt})
	}
	w.skipping = outer
}

func (w *writeFlow) stmt(st ast.Stmt) {
	switch st.Kind() {
	case ast.KindGoto, ast.KindLabel, ast.KindBadStmt:
		w.opaque = true
	case ast.KindFunctionDecl:
	case ast.KindBlock:
		w.optional(func() { w.block(ast.Narrow[ast.Block](st)) })
	case ast.KindExprStmt:
		w.within(valueContext{}, func() { w.expr(ast.Narrow[ast.ExprStmt](st).Expr()) })
	case ast.KindIf:
		w.ifStmt(ast.Narrow[ast.If](st))
	case ast.KindWhile:
		loop := ast.Narrow[ast.While](st)
		w.loop(flowLoop, func() { w.expr(loop.Cond()) }, func() { w.body(loop.Body()) }, func() {})
	case ast.KindDoWhile:
		loop := ast.Narrow[ast.DoWhile](st)
		w.loop(flowRepeat, func() {}, func() { w.body(loop.Body()) }, func() { w.expr(loop.Cond()) })
	case ast.KindFor:
		loop := ast.Narrow[ast.For](st)
		w.binding(st, func(own loopHead) {
			w.owned(own, func() { w.exprs(loop.Init()) })
			for _, e := range loop.Init().All() {
				if as, ok := ast.As[ast.Assign](e); ok && as.Op() == token.Equals {
					w.bind(as.Target(), own)
				}
			}
			w.loop(flowLoop, func() { w.exprs(loop.Cond()) }, func() { w.body(loop.Body()) }, func() {
				w.owned(own, func() { w.exprs(loop.Loop()) })
			})
		})
	case ast.KindForeach:
		w.foreach(ast.Narrow[ast.Foreach](st))
	case ast.KindSwitch:
		w.switchStmt(ast.Narrow[ast.Switch](st))
	case ast.KindTry:
		w.try(ast.Narrow[ast.Try](st))
	case ast.KindReturn:
		w.returnStmt(ast.Narrow[ast.Return](st).Value())
	case ast.KindBreak:
		w.jump(flowBreak, ast.Narrow[ast.Break](st).Levels())
	case ast.KindContinue:
		w.jump(flowContinue, ast.Narrow[ast.Continue](st).Levels())
	case ast.KindGlobal:
		for _, v := range ast.Narrow[ast.Global](st).Vars().All() {
			w.escape(v)
			w.target(v, false)
		}
	case ast.KindStatic:
		for _, v := range ast.Narrow[ast.Static](st).Vars().All() {
			w.expr(v.Default())
			w.escape(v.Var().Expr())
		}
	case ast.KindUnset:
		for _, v := range ast.Narrow[ast.Unset](st).Vars().All() {
			w.unset(v)
		}
	default:
		w.node(st.Node())
	}
}

func (w *writeFlow) ifStmt(i ast.If) {
	w.expr(i.Cond())
	w.in(flowChoice, func() {
		w.in(flowSequence, func() { w.body(i.Then()) })
		w.in(flowSequence, func() { w.elseIf(i, 0) })
	})
}

func (w *writeFlow) elseIf(i ast.If, at int) {
	if at == i.ElseIfs().Len() {
		w.body(i.Else())
		return
	}
	branch := i.ElseIfs().At(at)
	w.expr(branch.Cond())
	w.in(flowChoice, func() {
		w.in(flowSequence, func() { w.body(branch.Body()) })
		w.in(flowSequence, func() { w.elseIf(i, at+1) })
	})
}

func (w *writeFlow) loop(kind flowKind, cond, body, update func()) {
	w.in(kind, func() {
		w.in(flowSequence, cond)
		w.in(flowSequence, body)
		w.in(flowSequence, update)
	})
}

type loopHead struct {
	id       uint32
	start    uint32
	iterates bool
}

func (w *writeFlow) binding(loop ast.Stmt, build func(own loopHead)) {
	w.loops++
	own, outer := loopHead{id: w.loops, start: loop.Span().Start, iterates: loop.Kind() == ast.KindForeach}, w.at
	w.at = w.add(flowNode{kind: flowBindings, slot: own.id})
	build(own)
	w.at = outer
}

func (w *writeFlow) owned(loop loopHead, build func()) {
	outer := w.own
	w.own = loop.id
	w.within(valueContext{}, build)
	w.own = outer
}

func (w *writeFlow) bind(target ast.Expr, loop loopHead) {
	switch target.Kind() {
	case ast.KindArray:
		w.bindItems(ast.Narrow[ast.Array](target).Items(), loop)
	case ast.KindList:
		w.bindItems(ast.Narrow[ast.List](target).Items(), loop)
	case ast.KindVariable:
		for i := range w.writes {
			if write := &w.writes[i]; write.loop == loop.id && write.target == target.ID() {
				w.bindings = append(w.bindings, loopBinding{write: uint32(i), loop: loop.id, start: loop.start, iterates: loop.iterates})
			}
		}
	}
}

func (w *writeFlow) bindItems(items ast.Nodes[ast.ArrayItem], loop loopHead) {
	for _, item := range items.All() {
		if !item.IsNil() && !item.Value().IsNil() {
			w.bind(item.Value(), loop)
		}
	}
}

func (w *writeFlow) foreach(f ast.Foreach) {
	w.expr(f.Subject())
	if f.ByRef() {
		w.refer(f.Subject())
	}
	value := writeForeachValue
	if !f.Key().IsNil() {
		value = writeForeachValueWithKey
	}
	w.binding(f.Stmt(), func(own loopHead) {
		w.loop(flowLoop, func() { w.iterated(f) }, func() {
			w.owned(own, func() {
				if !f.Key().IsNil() {
					w.target(f.Key(), false)
					w.write(f.Key(), writeForeachKey)
				}
				w.target(f.Value(), false)
				w.write(f.Value(), value)
			})
			w.bind(f.Key(), own)
			w.bind(f.Value(), own)
			w.take(f.Value(), f.Subject())
			if f.ByRef() {
				w.escape(f.Value())
			}
			w.body(f.Body())
		}, func() {})
	})
}

func (w *writeFlow) iterated(f ast.Foreach) {
	w.mayThrow(f.Stmt().ID())
}

func (w *writeFlow) switchStmt(sw ast.Switch) {
	w.in(flowSwitch, func() {
		w.in(flowSequence, func() { w.expr(sw.Subject()) })
		for _, c := range sw.Cases().All() {
			kind := flowSequence
			if c.Cond().IsNil() {
				kind = flowDefault
			}
			w.in(kind, func() { w.expr(c.Cond()) })
			w.in(flowSequence, func() { w.stmts(c.Stmts()) })
		}
	})
}

func (w *writeFlow) try(t ast.Try) {
	outer := w.at
	w.at = w.add(flowNode{kind: flowTry, slot: w.caughtBy(t)})
	w.in(flowSequence, func() { w.block(t.Body()) })
	for _, c := range t.Catches().All() {
		if slices.Contains(w.a.flow.notes.ended.current(), c.ID()) {
			continue
		}
		w.in(flowSequence, func() {
			if !c.Var().IsNil() {
				w.write(c.Var().Expr(), writeCaught)
			}
			w.block(c.Body())
		})
	}
	w.in(flowSequence, func() { w.block(t.Finally()) })
	w.at = outer
}

const (
	catchesSome uint32 = iota
	catchesEverything
	catchesThrowable
)

func (w *writeFlow) caughtBy(t ast.Try) uint32 {
	for i, c := range t.Catches().All() {
		for _, name := range c.Types().All() {
			if class, ok := codex.ClassNamed(name, w.a.src); !ok || !strings.EqualFold(class.Name, token.TextThrowable) {
				continue
			}
			if i == 0 {
				return catchesEverything
			}
			return catchesThrowable
		}
	}
	return catchesSome
}

func (w *writeFlow) returnStmt(value ast.Expr) {
	w.expr(value)
	if v, ok := dimRoot(value); ok && w.a.fn.head.returnsRef {
		w.untrack(v)
	}
	w.add(flowNode{kind: flowReturn})
}

func (w *writeFlow) jump(kind flowKind, levels ast.Expr) {
	w.add(flowNode{kind: kind, slot: w.a.jumpDepth(levels, w.src())})
}

// jumpDepth tells how many loops and switches a break or continue goes through.
func (a *Analyzer) jumpDepth(levels ast.Expr, src string) uint32 {
	if lit, ok := ast.As[ast.Literal](levels); ok {
		if t := codex.LiteralType(a.arena, lit, src); isIntLit(t) && t.IntValue() > 0 {
			return uint32(t.IntValue())
		}
	}
	return 1
}

func (w *writeFlow) unset(target ast.Expr) {
	v, ok := dimRoot(target)
	if !ok {
		w.target(target, false)
		return
	}
	w.target(target, slices.Contains(w.a.flow.notes.guards.current(), target.ID()))
	name, tracked := w.named(ast.VariableName(w.src(), v))
	if !tracked {
		return
	}
	slot := slotWhole
	if d, ok := ast.As[ast.ArrayDimFetch](target); ok {
		if slot = w.offset(name, d.Dim()); d.Array().Kind() != ast.KindVariable || slot == slotUnknown {
			return
		}
	}
	w.add(flowNode{kind: flowDiscard, name: name, slot: slot})
}

func (w *writeFlow) exprs(list ast.Nodes[ast.Expr]) {
	for _, e := range list.All() {
		w.expr(e)
	}
}

func (w *writeFlow) node(n ast.Node) {
	switch n.Kind() {
	case ast.KindClassDecl, ast.KindFunctionDecl:
		return
	case ast.KindArg:
		ast.Children(n, w.node)
		if value := ast.Narrow[ast.Arg](n).Value(); w.escapes(value) {
			w.escape(value)
		}
		return
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			w.escape(item.Value())
		}
	}
	if e, ok := ast.As[ast.Expr](n); ok {
		w.expr(e)
		return
	}
	if !isDeclaration(n) {
		ast.Children(n, w.node)
	}
}

func (w *writeFlow) expr(e ast.Expr) {
	if e.IsNil() {
		return
	}
	at := w.value
	if operand, _, ok := stepped(e); ok {
		w.step(e, operand)
	} else {
		w.operation(e, at)
	}
	w.value = at
	if e.Kind() != ast.KindArrayDimFetch && e.Kind() != ast.KindAssign {
		w.mayThrow(e.ID())
	}
}

func (w *writeFlow) operation(e ast.Expr, at valueContext) {
	if e.Kind() != ast.KindTernary {
		w.value.direct, w.value.consumed = false, at.consumed && e.Kind() == ast.KindMatch || e.Kind() != ast.KindMatch
	}
	if !feeds(e) {
		w.value.into = 0
	}
	switch e.Kind() {
	case ast.KindAssign:
		w.value = at
		w.assign(ast.Narrow[ast.Assign](e))
	case ast.KindArray:
		w.array(ast.Narrow[ast.Array](e), at)
	case ast.KindVariable:
		w.read(ast.Narrow[ast.Variable](e), wholeSlot)
	case ast.KindBadExpr:
		w.opaque = true
	case ast.KindVariableVariable:
		w.expr(ast.Narrow[ast.VariableVariable](e).Name())
		w.add(flowNode{kind: flowReadAll})
	case ast.KindArrayDimFetch:
		w.dim(ast.Narrow[ast.ArrayDimFetch](e))
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		if b.Op() == token.Coalesce {
			w.within(consumedValue, func() { w.expr(b.Left()) })
		} else {
			w.expr(b.Left())
		}
		if b.Op() == token.Coalesce || logical(b.Op()) {
			w.optional(func() { w.expr(b.Right()) })
		} else {
			w.expr(b.Right())
		}
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		w.within(consumedValue, func() { w.expr(t.Cond()) })
		w.in(flowChoice, func() {
			w.in(flowSequence, func() { w.expr(t.Then()) })
			w.in(flowSequence, func() { w.expr(t.Else()) })
		})
	case ast.KindMatch:
		m := ast.Narrow[ast.Match](e)
		w.within(consumedValue, func() { w.expr(m.Subject()) })
		w.match(m, 0, 0)
	case ast.KindCall:
		w.call(ast.Narrow[ast.Call](e))
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](e)
		w.expr(m.Object())
		w.chained(e, func() {
			w.expr(m.Name())
			w.node(m.Args().Node())
		})
	case ast.KindStaticPropertyFetch:
		f := ast.Narrow[ast.StaticPropertyFetch](e)
		w.expr(f.Class())
		if v, ok := ast.As[ast.VariableVariable](f.Name()); ok {
			w.expr(v.Name())
		}
	case ast.KindNew:
		n := ast.Narrow[ast.New](e)
		w.expr(n.Class())
		w.node(codex.ConstructorArgs(n).Node())
	case ast.KindClosure:
		for _, use := range ast.Narrow[ast.Closure](e).Uses().All() {
			if use.ByRef() {
				w.escape(use.Var().Expr())
			} else {
				w.read(use.Var(), wholeSlot)
			}
		}
	case ast.KindArrowFunction:
		w.arrow(ast.Narrow[ast.ArrowFunction](e))
	case ast.KindInclude, ast.KindEval:
		ast.Children(e.Node(), w.node)
		w.add(flowNode{kind: flowReadAll})
	case ast.KindExit:
		ast.Children(e.Node(), w.node)
		w.add(flowNode{kind: flowStop})
	case ast.KindThrow:
		ast.Children(e.Node(), w.node)
		w.add(flowNode{kind: flowThrow})
	default:
		ast.Children(e.Node(), w.node)
	}
}

func (w *writeFlow) dim(d ast.ArrayDimFetch) {
	v, ok := ast.As[ast.Variable](d.Array())
	if !ok {
		w.expr(d.Array())
		w.chained(d.Array(), func() { w.expr(d.Dim()) })
		return
	}
	w.read(v, containerSlot)
	w.expr(d.Dim())
	w.read(v, func(name uint32) uint32 { return w.readOffset(name, d.Dim()) })
}

func (w *writeFlow) readOffset(name uint32, dim ast.Expr) uint32 {
	if slot := w.offset(name, dim); slot != slotUnknown {
		return slot
	}
	return slotWhole
}

func (w *writeFlow) call(c ast.Call) {
	w.expr(c.Callee())
	w.node(c.Args().Node())
	switch {
	case w.a.writesByName(c), w.a.callsNamed(c, token.TextGetDefinedVars):
		w.add(flowNode{kind: flowReadAll})
	case w.a.callsNamed(c, token.TextFuncGetArgs), w.a.callsNamed(c, token.TextFuncGetArg):
		w.argumentsRead = true
	case w.a.callsNamed(c, token.TextCompact):
		names, all := w.a.compactedNames(c.Args())
		for _, named := range names {
			if name, ok := w.named(named); ok {
				w.names[name].read = true
				w.add(flowNode{kind: flowRead, name: name, slot: slotWhole})
			}
		}
		w.opaque = w.opaque || !all
	}
}

// compactedNames gives the variables that a call of compact() names, and tells whether it
// names no others.
func (a *Analyzer) compactedNames(args ast.ArgList) (names []string, all bool) {
	all = true
	var read func(e ast.Expr)
	read = func(e ast.Expr) {
		switch e.Kind() {
		case ast.KindLiteral:
			if t := codex.LiteralType(a.arena, ast.Narrow[ast.Literal](e), a.src.Text); t.Kind() == types.KindStringLit {
				names = append(names, t.Literal())
				return
			}
		case ast.KindArray:
			for _, item := range ast.Narrow[ast.Array](e).Items().All() {
				if item.IsNil() || item.Unpack() {
					all = false
					continue
				}
				read(item.Value())
			}
			return
		}
		all = false
	}
	for _, arg := range args.Args().All() {
		read(arg.Value())
	}
	return names, all
}

func (w *writeFlow) match(m ast.Match, arm, cond int) {
	for arm < m.Arms().Len() && cond == m.Arms().At(arm).Conds().Len() {
		arm, cond = arm+1, 0
	}
	if arm == m.Arms().Len() {
		for _, fallback := range m.Arms().All() {
			if fallback.Conds().Len() == 0 {
				w.expr(fallback.Body())
				return
			}
		}
		w.add(flowNode{kind: flowThrow})
		return
	}
	current := m.Arms().At(arm)
	w.within(consumedValue, func() { w.expr(current.Conds().At(cond)) })
	w.in(flowChoice, func() {
		w.in(flowSequence, func() { w.expr(current.Body()) })
		w.in(flowSequence, func() { w.match(m, arm, cond+1) })
	})
}

func (w *writeFlow) arrow(f ast.ArrowFunction) {
	w.in(flowArrow, func() {
		w.in(flowSequence, func() { w.expr(f.Body()) })
		for _, p := range f.Params().All() {
			if p.ByRef() {
				w.read(p.Var(), wholeSlot)
			} else if name, ok := w.named(ast.VariableName(w.src(), p.Var())); ok {
				w.add(flowNode{kind: flowDiscard, name: name})
			}
		}
	})
}

func feeds(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindVariable, ast.KindArrayDimFetch, ast.KindArray, ast.KindCast, ast.KindUnary, ast.KindTernary, ast.KindMatch,
		ast.KindInterpolatedString, ast.KindStringPart:
		return true
	case ast.KindBinary:
		op := ast.Narrow[ast.Binary](e).Op()
		return !logical(op) && op != token.Pipe
	}
	return false
}

func (w *writeFlow) step(e, operand ast.Expr) {
	at := w.value
	site, written := w.site(operand, writeStepped)
	w.within(w.feeding(site, written, false), func() { w.expr(operand) })
	prefix := e.Kind() == ast.KindUnary
	if !prefix {
		w.consumeInputs(site, written, at)
	}
	w.commit(site, written)
	if prefix && written && at.consumed {
		w.within(valueContext{into: at.into, consumed: true}, func() { w.target(operand, true) })
	}
}

func (w *writeFlow) feeding(site uint32, written, direct bool) valueContext {
	if !written {
		return consumedValue
	}
	return valueContext{into: site + 1, direct: direct, consumed: true}
}

func (w *writeFlow) consumeInputs(site uint32, written bool, by valueContext) {
	if written && by.consumed {
		w.inputs = append(w.inputs, valueFlow{source: site, target: by.into})
	}
}

func (w *writeFlow) assign(as ast.Assign) {
	target, at := as.Target(), w.value
	compound := as.Op() != token.Equals
	site, written := w.site(target, writeAssigned)
	fed := written && !as.ByRef()
	feeding := w.feeding(site, fed, !compound)
	read := feeding
	if !compound || as.Op() == token.CoalesceEqual {
		read = consumedValue
	}
	w.within(read, func() { w.target(target, compound) })
	value := func() {
		outer := w.taker
		if fed {
			w.taker = w.writes[site].name + 1
		}
		w.within(feeding, func() { w.expr(as.Value()) })
		if fed && outer != 0 {
			w.taken = append(w.taken, valueFlow{source: w.taker - 1, target: outer - 1})
		}
		w.taker = outer
		w.consumeInputs(site, fed, at)
		if list(target) {
			w.write(target, writeAssigned)
		} else {
			w.commit(site, written)
		}
	}
	if as.Op() == token.CoalesceEqual {
		w.optional(value)
	} else {
		value()
	}
	if as.ByRef() {
		w.escape(target)
		w.escape(as.Value())
	}
	if list(target) {
		w.take(target, as.Value())
		if holdsReference(listed(target)) {
			w.refer(as.Value())
		}
	}
	if array, ok := ast.As[ast.Array](as.Value()); ok && holdsReference(array.Items()) {
		w.refer(target)
	}
}

func holdsReference(items ast.Nodes[ast.ArrayItem]) bool {
	for _, item := range items.All() {
		if item.IsNil() {
			continue
		}
		if item.ByRef() || !item.Value().IsNil() && list(item.Value()) && holdsReference(listed(item.Value())) {
			return true
		}
	}
	return false
}

func (w *writeFlow) array(array ast.Array, at valueContext) {
	parent := at.into
	itemised := at.direct && parent != 0 && w.writes[parent-1].slot == slotWhole
	next := int64(0)
	for _, item := range array.Items().All() {
		if item.IsNil() {
			continue
		}
		key := types.Type{}
		if itemised {
			key, next, itemised = w.itemKey(item, next)
		}
		w.expr(item.Key())
		if item.ByRef() {
			w.escape(item.Value())
		}
		if key.IsNil() {
			w.expr(item.Value())
			continue
		}
		id := uint32(len(w.writes))
		w.writes = append(w.writes, variableWrite{
			name: w.writes[parent-1].name, key: key, parent: parent, next: w.writes[parent-1].items, at: item.Span(), kind: writeItem, replaces: true,
		})
		w.writes[parent-1].items = id + 1
		w.within(valueContext{into: id + 1, consumed: true}, func() { w.expr(item.Value()) })
	}
}

func (w *writeFlow) itemKey(item ast.ArrayItem, next int64) (types.Type, int64, bool) {
	if item.Unpack() {
		return types.Type{}, next, false
	}
	if item.Key().IsNil() {
		return w.a.arena.IntLit(next), next + 1, true
	}
	key, ok := w.a.literalOffset(item.Key())
	if !ok {
		return types.Type{}, next, false
	}
	if isIntLit(key) && key.IntValue() >= next {
		next = key.IntValue() + 1
	}
	return key, next, true
}

func list(target ast.Expr) bool {
	return target.Kind() == ast.KindArray || target.Kind() == ast.KindList
}

func listed(target ast.Expr) ast.Nodes[ast.ArrayItem] {
	if array, ok := ast.As[ast.Array](target); ok {
		return array.Items()
	}
	return ast.Narrow[ast.List](target).Items()
}

func (w *writeFlow) target(e ast.Expr, read bool) {
	switch e.Kind() {
	case ast.KindVariable:
		if read {
			w.read(ast.Narrow[ast.Variable](e), wholeSlot)
		}
	case ast.KindArray, ast.KindList:
	case ast.KindVariableVariable:
		w.opaque = true
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](e)
		v, ok := ast.As[ast.Variable](d.Array())
		switch {
		case !ok:
			w.target(d.Array(), true)
		case read:
			w.read(v, func(name uint32) uint32 { return w.readOffset(name, d.Dim()) })
		default:
			w.read(v, containerSlot)
		}
		w.expr(d.Dim())
	default:
		w.expr(e)
	}
}

func (w *writeFlow) write(target ast.Expr, kind writeKind) {
	switch target.Kind() {
	case ast.KindArray, ast.KindList:
		w.items(listed(target))
	default:
		w.commit(w.site(target, kind))
	}
}

func (w *writeFlow) site(target ast.Expr, kind writeKind) (uint32, bool) {
	if target.Kind() != ast.KindVariable && target.Kind() != ast.KindArrayDimFetch {
		return noDoubt, false
	}
	v, ok := dimRoot(target)
	if !ok {
		return noDoubt, false
	}
	name, ok := w.named(ast.VariableName(w.src(), v))
	if !ok {
		return noDoubt, false
	}
	slot, replaces := slotWhole, true
	if target.Kind() == ast.KindArrayDimFetch {
		if !slices.Contains(w.a.flow.notes.arrays.current(), target.ID()) {
			return name, false
		}
		first := ast.Narrow[ast.ArrayDimFetch](target)
		for first.Array().Kind() == ast.KindArrayDimFetch {
			first, replaces = ast.Narrow[ast.ArrayDimFetch](first.Array()), false
		}
		slot = w.offset(name, first.Dim())
		replaces = replaces && slot != slotUnknown
	}
	id := uint32(len(w.writes))
	w.writes = append(w.writes, variableWrite{
		name: name, slot: slot, next: w.names[name].writes, loop: w.own, at: target.Span(), target: target.ID(), kind: kind, replaces: replaces,
	})
	w.names[name].writes = id + 1
	return id, true
}

func (w *writeFlow) commit(site uint32, written bool) {
	if !written {
		if site != noDoubt {
			w.add(flowNode{kind: flowDoubtName, name: site})
		}
		return
	}
	write := w.writes[site]
	w.add(flowNode{kind: flowWrite, name: write.name, slot: site})
	if slices.Contains(w.a.flow.notes.escaped.current(), write.target) {
		w.names[write.name].escaped = true
		w.add(flowNode{kind: flowEscape, name: write.name})
	}
}

func (w *writeFlow) mayThrow(at ast.NodeID) {
	if w.skipping || slices.Contains(w.a.flow.notes.throws.current(), at) {
		w.add(flowNode{kind: flowMayThrow})
	}
}

func (w *writeFlow) chained(chain ast.Expr, build func()) {
	if shortCircuits(chain) {
		w.optional(build)
	} else {
		build()
	}
}

func (w *writeFlow) items(items ast.Nodes[ast.ArrayItem]) {
	for _, item := range items.All() {
		if item.IsNil() || item.Value().IsNil() {
			continue
		}
		w.expr(item.Key())
		w.target(item.Value(), false)
		w.write(item.Value(), writeAssigned)
		if item.ByRef() {
			w.escape(item.Value())
		}
	}
}
