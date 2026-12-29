package analyzer

import (
	"iter"
	"maps"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// Origins gives the expressions and declarations that the value of an expression may have
// been made by, as far as the function goes that it is in, and whether these are all. It
// follows variables back to what they were assigned, through ??, ?:, match and what a closure
// captures, and stops at any other expression, which it gives: a literal, a call, a fetch. A
// variable that no expression was assigned to gives its ast.Param, the ast.Foreach or
// ast.Catch that sets it, the ast.ArrayItem of a destructuring, the ast.ArrayDimFetch of an
// item that was written, or the ast.Arg of a call that takes it by reference. They are not
// all where code may write the variable without naming it: by a reference, $$name, extract(),
// global, static or an included file that is not known. A known one gives its ast.Include for
// each variable that it names to write or to lend, of which it may keep a reference.
func (r Result) Origins(e ast.NodeID) (origins []ast.NodeID, all bool) {
	if r = r.traced(); r.inspection == nil {
		return nil, false
	}
	return newOriginSearch(r).origins(e)
}

type originSearch struct {
	r     Result
	flows map[ast.NodeID]*assignmentFlow
	seen  map[ast.NodeID]bool
	found []ast.NodeID
	open  bool
}

func newOriginSearch(r Result) *originSearch {
	return &originSearch{r: r, flows: map[ast.NodeID]*assignmentFlow{}, seen: map[ast.NodeID]bool{}}
}

// origins starts over for another expression, with the flows that are known.
func (o *originSearch) origins(e ast.NodeID) (origins []ast.NodeID, all bool) {
	clear(o.seen)
	o.found, o.open = nil, o.r.inspection.outdated
	if o.open {
		return nil, false
	}
	o.from(e)
	return o.found, !o.open
}

func (o *originSearch) from(id ast.NodeID) {
	if o.seen[id] {
		return
	}
	o.seen[id] = true
	switch n := o.r.inspection.tree.Node(id); n.Kind() {
	case ast.KindVariable:
		o.variable(ast.Narrow[ast.Variable](n))
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](n)
		if t.Then().IsNil() {
			o.from(t.Cond().ID())
		} else {
			o.from(t.Then().ID())
		}
		o.from(t.Else().ID())
	case ast.KindBinary:
		if b := ast.Narrow[ast.Binary](n); b.Op() == token.Coalesce {
			o.from(b.Left().ID())
			o.from(b.Right().ID())
			return
		}
		o.found = append(o.found, id)
	case ast.KindAssign:
		switch as := ast.Narrow[ast.Assign](n); as.Op() {
		case token.CoalesceEqual:
			o.from(as.Target().ID())
			o.from(as.Value().ID())
		case token.Equals:
			o.from(as.Value().ID())
		default:
			o.found = append(o.found, id)
		}
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](n).Arms().All() {
			if arm.Body().Kind() != ast.KindThrow {
				o.from(arm.Body().ID())
			}
		}
	case ast.KindUnary:
		if u := ast.Narrow[ast.Unary](n); u.Op() == token.At {
			o.from(u.Operand().ID())
			return
		}
		o.found = append(o.found, id)
	case ast.KindClosureUse:
		if use := ast.Narrow[ast.ClosureUse](n); use.ByRef() {
			o.open = true
		} else {
			o.from(use.Var().ID())
		}
	default:
		o.found = append(o.found, id)
	}
}

func (o *originSearch) variable(v ast.Variable) {
	name := ast.VariableName(o.r.inspection.src, v)
	if name == token.TextThis || superglobals[name] {
		o.found = append(o.found, v.ID())
		return
	}
	for owner, set := range o.setIn(v, name, o.owners(v.Node())) {
		o.open = o.open || o.flow(owner).open[name]
		for _, id := range set {
			if id == unnamedWrite {
				o.open = true
			} else {
				o.from(id)
			}
		}
	}
}

// setIn gives the nodes that may have set a variable in the code it is in, and as long as that
// is an arrow function which does not set it, in the code around it.
func (o *originSearch) setIn(v ast.Variable, name string, owners []ast.Node) iter.Seq2[ast.Node, []ast.NodeID] {
	return func(yield func(ast.Node, []ast.NodeID) bool) {
		for i, owner := range slices.Backward(owners) {
			f := o.flow(owner)
			set := f.reads[v.ID()]
			if i < len(owners)-1 {
				set = f.value(f.captured[owners[i+1].ID()], name)
			}
			if !yield(owner, set) || owner.Kind() != ast.KindArrowFunction || len(set) > 0 {
				return
			}
		}
	}
}

// owners gives the bodies of code around a node that have variables of their own, outermost
// first. What a closure captures belongs to the code around it.
func (o *originSearch) owners(of ast.Node) []ast.Node {
	at := of.Span()
	owners := []ast.Node{o.r.inspection.tree.Program().Node()}
	ast.Walk(owners[0], func(n ast.Node) bool {
		if span := n.Span(); n.ID() == of.ID() || at.Start < span.Start || at.End > span.End {
			return false
		}
		switch n.Kind() {
		case ast.KindFunctionDecl, ast.KindMethod, ast.KindPropertyHook, ast.KindArrowFunction:
			owners = append(owners, n)
		case ast.KindClosure:
			for _, use := range ast.Narrow[ast.Closure](n).Uses().All() {
				if use.Var().ID() == of.ID() {
					return false
				}
			}
			owners = append(owners, n)
		}
		return true
	})
	return owners
}

func (o *originSearch) flow(owner ast.Node) *assignmentFlow {
	if f, ok := o.flows[owner.ID()]; ok {
		return f
	}
	f := &assignmentFlow{r: o.r, src: o.r.inspection.src, owner: owner, reads: map[ast.NodeID][]ast.NodeID{}, captured: map[ast.NodeID]assignments{}, open: map[string]bool{}, writes: map[ast.NodeID][]storedBy{}}
	o.flows[owner.ID()] = f
	f.run()
	return f
}

const (
	// unnamedWrite stands for whatever other code wrote to a variable: before the file ran that
	// it is a variable of, or by code that is not known.
	unnamedWrite ast.NodeID = 0
	// unnamedVariables is held once code ran that may have written any variable, or may do so later.
	unnamedVariables = token.TextNone
)

// assignments are the nodes that may have set each variable. Code that is not reached has none.
type assignments map[string][]ast.NodeID

type storedBy struct {
	name string
	by   ast.NodeID
}

// assignmentFlow follows the variables of a body from the nodes that set them to those that
// read them.
type assignmentFlow struct {
	r        Result
	src      string
	owner    ast.Node
	reads    map[ast.NodeID][]ast.NodeID
	captured map[ast.NodeID]assignments
	open     map[string]bool
	jumps    bool
	log      []storedBy
	writes   map[ast.NodeID][]storedBy
}

func (f *assignmentFlow) run() {
	held := assignments{}
	ast.Walk(f.owner, func(n ast.Node) bool {
		f.jumps = f.jumps || n.Kind() == ast.KindGoto
		return !f.jumps
	})
	params := func(list ast.Nodes[ast.Param]) {
		for _, p := range list.All() {
			f.set(held, p.Var(), p.ID())
			if p.ByRef() {
				f.open[ast.VariableName(f.src, p.Var())] = true
			}
		}
	}
	body := f.owner
	switch f.owner.Kind() {
	case ast.KindFunctionDecl:
		fn := ast.Narrow[ast.FunctionDecl](f.owner)
		params(fn.Params())
		body = fn.Body().Node()
	case ast.KindMethod:
		fn := ast.Narrow[ast.Method](f.owner)
		params(fn.Params())
		body = fn.Body().Node()
	case ast.KindPropertyHook:
		hook := ast.Narrow[ast.PropertyHook](f.owner)
		params(hook.Params())
		body = hook.Body()
		if hook.Params().Len() == 0 {
			f.open[token.TextHookValue] = true
		}
	case ast.KindClosure:
		fn := ast.Narrow[ast.Closure](f.owner)
		params(fn.Params())
		for _, use := range fn.Uses().All() {
			f.set(held, use.Var(), use.ID())
		}
		body = fn.Body().Node()
	case ast.KindArrowFunction:
		fn := ast.Narrow[ast.ArrowFunction](f.owner)
		params(fn.Params())
		body = fn.Body().Node()
	}
	if body.IsNil() {
		return
	}
	if f.jumps {
		held = f.widened(body, held)
	}
	if _, expr := ast.As[ast.Expr](body); expr {
		f.node(body, held)
		return
	}
	f.parts(body, held, f.node)
}

func (f *assignmentFlow) value(held assignments, name string) []ast.NodeID {
	set, ok := held[name]
	if !ok && held != nil && f.owner.Kind() == ast.KindProgram {
		return []ast.NodeID{unnamedWrite}
	}
	if _, ran := held[unnamedVariables]; ran && !slices.Contains(set, unnamedWrite) {
		return append(slices.Clip(set), unnamedWrite)
	}
	return set
}

func (f *assignmentFlow) set(held assignments, v ast.Variable, by ast.NodeID) {
	name := ast.VariableName(f.src, v)
	f.log = append(f.log, storedBy{name: name, by: by})
	switch {
	case held == nil:
	case f.jumps:
		f.add(held, name, by)
	default:
		held[name] = []ast.NodeID{by}
	}
}

func (f *assignmentFlow) add(held assignments, name string, by ...ast.NodeID) {
	if held == nil {
		return
	}
	set := slices.Clone(f.value(held, name))
	for _, id := range by {
		if !slices.Contains(set, id) {
			set = append(set, id)
		}
	}
	held[name] = set
}

func (f *assignmentFlow) join(x, y assignments) assignments {
	if x == nil {
		return y
	}
	if y == nil {
		return x
	}
	joined := maps.Clone(x)
	for name := range x {
		f.add(joined, name, f.value(y, name)...)
	}
	for name, set := range y {
		f.add(joined, name, set...)
	}
	return joined
}

// widened adds to what is held all that is set somewhere within a node.
func (f *assignmentFlow) widened(n ast.Node, held assignments) assignments {
	if held == nil {
		return nil
	}
	set, known := f.writes[n.ID()]
	if !known {
		mark := len(f.log)
		f.parts(n, maps.Clone(held), f.node)
		set = slices.Clone(f.log[mark:])
		f.writes[n.ID()] = set
	}
	held = maps.Clone(held)
	for _, a := range set {
		f.add(held, a.name, a.by)
	}
	return held
}

func (f *assignmentFlow) parts(n ast.Node, held assignments, each func(ast.Node, assignments) assignments) assignments {
	ast.Children(n, func(c ast.Node) { held = each(c, held) })
	return held
}

func (f *assignmentFlow) nodes(held assignments, nodes ...ast.Node) assignments {
	for _, n := range nodes {
		if !n.IsNil() {
			held = f.node(n, held)
		}
	}
	return held
}

// operands follows both sides of an operator, of which PHP reads a plain variable on the left
// only when it comes to the operator.
func (f *assignmentFlow) operands(left, right ast.Expr, held assignments) assignments {
	if left.Kind() == ast.KindVariable {
		return f.nodes(held, right.Node(), left.Node())
	}
	return f.nodes(held, left.Node(), right.Node())
}

// branch follows nodes that may run or not.
func (f *assignmentFlow) branch(held assignments, nodes ...ast.Node) assignments {
	return f.nodes(maps.Clone(held), nodes...)
}

// anythingRan follows code that may write any variable.
func (f *assignmentFlow) anythingRan(held assignments) assignments {
	f.partly(held, unnamedVariables, unnamedWrite)
	return held
}

func (f *assignmentFlow) node(n ast.Node, held assignments) assignments {
	if onlyDeclares(n) {
		return held
	}
	if f.owner.Kind() != ast.KindProgram || !f.runsOthers(n) {
		return f.within(n, held)
	}
	if !takesArguments(n) {
		held = f.anythingRan(held)
	}
	return f.anythingRan(f.within(n, held))
}

// takesArguments tells whether what a node runs only runs after all that is in it.
func takesArguments(n ast.Node) bool {
	return n.Kind() == ast.KindInclude || !ast.ArgsOf(n).IsNil()
}

func (f *assignmentFlow) within(n ast.Node, held assignments) assignments {
	switch n.Kind() {
	case ast.KindVariable:
		v := ast.Narrow[ast.Variable](n)
		f.reads[n.ID()] = f.value(held, ast.VariableName(f.src, v))
	case ast.KindVariableVariable, ast.KindEval:
		return f.anythingRan(f.parts(n, held, f.node))
	case ast.KindInclude:
		return f.included(n, f.parts(n, held, f.node))
	case ast.KindAssign:
		return f.assign(ast.Narrow[ast.Assign](n), held)
	case ast.KindPostfix:
		return f.changes(ast.Narrow[ast.Postfix](n).Operand(), n, held)
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](n)
		if u.Op() == token.Increment || u.Op() == token.Decrement {
			return f.changes(u.Operand(), n, held)
		}
		return f.node(u.Operand().Node(), held)
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](n)
		if !shortCircuitOperator(b.Op()) {
			return f.operands(b.Left(), b.Right(), held)
		}
		held = f.node(b.Left().Node(), held)
		return f.join(held, f.branch(held, b.Right().Node()))
	case ast.KindInstanceOf:
		i := ast.Narrow[ast.InstanceOf](n)
		return f.operands(i.Operand(), i.Class(), held)
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](n)
		return f.operands(d.Array(), d.Dim(), held)
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](n)
		held = f.node(t.Cond().Node(), held)
		return f.join(f.branch(held, t.Then().Node()), f.branch(held, t.Else().Node()))
	case ast.KindMatch:
		return f.match(ast.Narrow[ast.Match](n), held)
	case ast.KindClosure:
		for _, use := range ast.Narrow[ast.Closure](n).Uses().All() {
			held = f.node(use.Var().Node(), held)
			if use.ByRef() {
				f.open[ast.VariableName(f.src, use.Var())] = true
			}
		}
	case ast.KindArrowFunction:
		f.captured[n.ID()] = maps.Clone(held)
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			f.refer(item.Value())
		}
		return f.parts(n, held, f.node)
	case ast.KindCall, ast.KindNew, ast.KindMethodCall, ast.KindStaticCall:
		return f.call(n, held)
	case ast.KindGlobal, ast.KindStatic:
		return f.shared(n, held)
	case ast.KindUnset:
		for _, v := range ast.Narrow[ast.Unset](n).Vars().All() {
			if v.Kind() == ast.KindVariable && held != nil && !f.jumps {
				held[ast.VariableName(f.src, ast.Narrow[ast.Variable](v))] = nil
			} else {
				held = f.node(v.Node(), held)
			}
		}
	case ast.KindReturn, ast.KindThrow, ast.KindBreak, ast.KindContinue, ast.KindGoto, ast.KindExit:
		held = f.parts(n, held, f.node)
		if !f.jumps {
			return nil
		}
	case ast.KindIf:
		return f.conditional(ast.Narrow[ast.If](n), held)
	case ast.KindWhile, ast.KindDoWhile, ast.KindFor, ast.KindSwitch:
		return f.repeated(n, held)
	case ast.KindForeach:
		return f.foreach(ast.Narrow[ast.Foreach](n), held)
	case ast.KindTry:
		return f.try(ast.Narrow[ast.Try](n), held)
	default:
		return f.parts(n, held, f.node)
	}
	return held
}

// runsOthers tells whether a node runs other code, which may write the variables of a file
// as they are global.
func (f *assignmentFlow) runsOthers(n ast.Node) bool {
	return slices.ContainsFunc(f.r.inspection.uses(n.ID()), func(u calleeRef) bool {
		return u.kind == UseCall || u.kind == UseImplicitCall || u.kind == includedRuns
	})
}

// included follows what the code of an included file writes.
func (f *assignmentFlow) included(n ast.Node, held assignments) assignments {
	noted := f.r.inspection.uses(n.ID())
	if len(noted) == 0 {
		return f.anythingRan(held)
	}
	for _, u := range noted {
		if u.kind != includedWrites {
			continue
		}
		name := f.r.inspection.callee(u).Name
		if name == token.TextNone {
			held = f.anythingRan(held)
			continue
		}
		f.open[name] = true
		f.partly(held, name, n.ID())
	}
	return held
}

// onlyDeclares tells whether a node declares code that has variables of its own.
func onlyDeclares(n ast.Node) bool {
	_, class := symbols.ClassDeclOf(n)
	return class || n.Kind() == ast.KindFunctionDecl
}

func shortCircuitOperator(op token.Kind) bool {
	switch op {
	case token.BooleanAnd, token.BooleanOr, token.And, token.Or, token.Coalesce:
		return true
	}
	return false
}

func (f *assignmentFlow) assign(as ast.Assign, held assignments) assignments {
	target := as.Target()
	if as.ByRef() {
		f.refer(target)
		f.refer(as.Value())
	}
	switch {
	case as.Op() == token.CoalesceEqual:
		held = f.node(target.Node(), held)
		return f.join(held, f.store(target, as.Value().ID(), f.branch(held, as.Value().Node())))
	case codex.Destructured(target).Len() > 0:
		return f.write(target, as.Value().ID(), f.node(as.Value().Node(), held))
	}
	held = f.node(as.Value().Node(), f.place(target, false, held))
	if as.Op() != token.Equals {
		return f.store(target, as.ID(), f.place(target, true, held))
	}
	if target.Kind() != ast.KindVariable {
		held = f.place(target, true, held)
	}
	return f.store(target, as.Value().ID(), held)
}

// place follows the parts of what is written to. PHP evaluates its keys and names before the
// value, but for those that it reads late, once it writes.
func (f *assignmentFlow) place(target ast.Expr, late bool, held assignments) assignments {
	part := func(e ast.Expr) {
		if !e.IsNil() && readLate(e) == late {
			held = f.node(e.Node(), held)
		}
	}
	within := func(e ast.Expr) {
		held = f.place(e, late, held)
		if late && (e.Kind() == ast.KindVariableVariable || f.owner.Kind() == ast.KindProgram && f.runsOthers(e.Node())) {
			held = f.anythingRan(held)
		}
	}
	switch target.Kind() {
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](target)
		within(d.Array())
		part(d.Dim())
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](target)
		within(p.Object())
		part(p.Name())
	case ast.KindStaticPropertyFetch:
		p := ast.Narrow[ast.StaticPropertyFetch](target)
		part(p.Class())
		part(p.Name())
	case ast.KindVariableVariable:
		part(ast.Narrow[ast.VariableVariable](target).Name())
	default:
		part(target)
	}
	return held
}

func (f *assignmentFlow) changes(target ast.Expr, by ast.Node, held assignments) assignments {
	return f.store(target, by.ID(), f.node(target.Node(), held))
}

// write follows a write to a variable, to an item of one or to each part of a list.
func (f *assignmentFlow) write(target ast.Expr, by ast.NodeID, held assignments) assignments {
	if items := codex.Destructured(target); items.Len() > 0 {
		for _, item := range items.All() {
			if item.IsNil() {
				continue
			}
			if !item.Key().IsNil() {
				held = f.node(item.Key().Node(), held)
			}
			if item.ByRef() {
				f.refer(item.Value())
			}
			held = f.write(item.Value(), item.ID(), held)
		}
		return held
	}
	if target.Kind() != ast.KindVariable {
		held = f.parts(target.Node(), held, f.node)
	}
	return f.store(target, by, held)
}

// store follows a write to a variable or to an item of one, whose parts were followed.
func (f *assignmentFlow) store(target ast.Expr, by ast.NodeID, held assignments) assignments {
	if v, ok := ast.As[ast.Variable](target); ok {
		f.set(held, v, by)
		return held
	}
	if target.Kind() == ast.KindVariableVariable {
		held = f.anythingRan(held)
	}
	if v, ok := ast.As[ast.Variable](codex.OffsetsRemoved(target)); ok {
		f.partly(held, ast.VariableName(f.src, v), target.ID())
	}
	return held
}

// partly notes that a node may have written a variable, or a part of it.
func (f *assignmentFlow) partly(held assignments, name string, by ast.NodeID) {
	f.log = append(f.log, storedBy{name: name, by: by})
	f.add(held, name, by)
}

// refer notes that a variable is written by another name from here on.
func (f *assignmentFlow) refer(e ast.Expr) {
	if v, ok := ast.As[ast.Variable](codex.OffsetsRemoved(e)); ok {
		f.open[ast.VariableName(f.src, v)] = true
	}
}

func (f *assignmentFlow) match(m ast.Match, held assignments) assignments {
	held = f.node(m.Subject().Node(), held)
	var after assignments
	for _, arm := range m.Arms().All() {
		for _, cond := range arm.Conds().All() {
			held = f.join(held, f.branch(held, cond.Node()))
		}
		after = f.join(after, f.branch(held, arm.Body().Node()))
	}
	return after
}

func (f *assignmentFlow) call(n ast.Node, held assignments) assignments {
	before := held
	held = f.parts(n, maps.Clone(held), f.node)
	for i, arg := range argsOf(n) {
		v, ok := ast.As[ast.Variable](codex.OffsetsRemoved(arg.Value()))
		if !ok {
			continue
		}
		written, kept := f.r.passed(n, i, arg)
		if written {
			f.partly(held, ast.VariableName(f.src, v), arg.ID())
		}
		if kept {
			f.open[ast.VariableName(f.src, v)] = true
		}
	}
	if slices.ContainsFunc(f.r.inspection.uses(n.ID()), func(u calleeRef) bool {
		return u.kind == UseCall && f.r.inspection.callee(u) == Callee{Name: token.TextExtract}
	}) {
		held = f.anythingRan(held)
	}
	if m, ok := ast.As[ast.MethodCall](n); ok && m.Nullsafe() {
		return f.join(before, held)
	}
	return held
}

func argsOf(call ast.Node) iter.Seq2[int, ast.Arg] {
	if args := ast.ArgsOf(call); !args.IsNil() {
		return args.Args().All()
	}
	return ast.Nodes[ast.Arg]{}.All()
}

// passed tells whether a call may write the variable of an argument, and whether it may
// keep a reference to it.
func (r Result) passed(call ast.Node, i int, arg ast.Arg) (written, kept bool) {
	if c, ok := ast.As[ast.Call](call); ok && c.Callee().Kind() != ast.KindConstFetch {
		refers := r.mayRefer(r.TypeOf(c.Callee().ID()), i)
		return refers, refers
	}
	resolved := false
	for _, u := range r.inspection.uses(call.ID()) {
		if u.kind == UseCall {
			if r.inspection.callee(u) == (Callee{}) {
				return true, true
			}
			resolved = true
		}
	}
	n := arg.Value().ID()
	return !resolved || r.holds(n, factReferred, 0), !resolved || r.holds(n, factReferenceKept, 0)
}

// mayRefer tells whether a value that is called may take an argument by reference.
func (r Result) mayRefer(callable types.Type, i int) bool {
	if callable.IsNil() {
		return true
	}
	for atom := range callable.Atoms() {
		if atom.Kind() != types.KindCallable || !atom.HasSignature() {
			return true
		}
		if n := atom.Len(); n > 0 {
			p := atom.At(min(i, n-1))
			if p.ByRef() {
				return true
			}
		}
	}
	return false
}

// shared follows global and static, whose variables other calls write too.
func (f *assignmentFlow) shared(n ast.Node, held assignments) assignments {
	ast.Walk(n, func(n ast.Node) bool {
		if v, ok := ast.As[ast.Variable](n); ok {
			f.open[ast.VariableName(f.src, v)] = true
			f.set(held, v, v.ID())
			f.reads[v.ID()] = nil
		}
		return true
	})
	return held
}

func (f *assignmentFlow) conditional(st ast.If, held assignments) assignments {
	held = f.node(st.Cond().Node(), held)
	after := f.branch(held, st.Then().Node())
	for _, other := range st.ElseIfs().All() {
		held = f.node(other.Cond().Node(), maps.Clone(held))
		after = f.join(after, f.branch(held, other.Body().Node()))
	}
	return f.join(after, f.branch(held, st.Else().Node()))
}

func (f *assignmentFlow) repeated(n ast.Node, held assignments) assignments {
	held = f.widened(n, held)
	f.parts(n, held, func(part ast.Node, held assignments) assignments {
		f.node(part, maps.Clone(held))
		return held
	})
	return held
}

func (f *assignmentFlow) foreach(loop ast.Foreach, held assignments) assignments {
	held = f.node(loop.Subject().Node(), held)
	if loop.ByRef() {
		f.refer(loop.Value())
		f.refer(loop.Subject())
	}
	set := func(held assignments) assignments {
		held = f.write(loop.Value(), loop.ID(), held)
		if loop.Key().IsNil() {
			return held
		}
		return f.write(loop.Key(), loop.ID(), held)
	}
	mark := len(f.log)
	set(maps.Clone(held))
	targets := slices.Clone(f.log[mark:])
	held = f.widened(loop.Body().Node(), held)
	for _, a := range targets {
		f.add(held, a.name, a.by)
	}
	f.node(loop.Body().Node(), set(maps.Clone(held)))
	return held
}

func (f *assignmentFlow) try(t ast.Try, held assignments) assignments {
	thrown := f.widened(t.Body().Node(), held)
	after := f.branch(held, t.Body().Node())
	left := thrown
	for _, c := range t.Catches().All() {
		caught := maps.Clone(thrown)
		if !c.Var().IsNil() {
			f.set(caught, c.Var(), c.ID())
		}
		left = f.join(left, f.widened(c.Body().Node(), caught))
		after = f.join(after, f.node(c.Body().Node(), caught))
	}
	if t.Finally().IsNil() {
		return after
	}
	ends := f.branch(after, t.Finally().Node())
	f.branch(f.join(left, after), t.Finally().Node())
	return ends
}

func (a *Analyzer) noteReferred(d declared, p codex.Param, given ast.Expr) {
	if !a.traces() || given.IsNil() {
		return
	}
	fact := &a.rec.nodes[given.ID()].fact
	*fact |= factReferred
	if a.keptBy(d, p) != 0 {
		*fact |= factReferenceKept
	}
}

// notesUnpacked notes that a callee takes some of what is unpacked for it by reference.
func (a *Analyzer) notesUnpacked(d declared, first int, given ast.Expr) {
	for i := first; i < d.member.NumParams(); i++ {
		if p := d.member.Param(i); p.Flags()&symbols.ByRef != 0 {
			a.noteReferred(d, p, given)
		}
	}
}
