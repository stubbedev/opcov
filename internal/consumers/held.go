package consumers

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

type propertySlot struct{ class, property string }

func slotOf(h *index.Hierarchy, class, property string) (propertySlot, bool) {
	found, ok := h.Lookup(target.Property, class, property)
	if !ok || found.Member().Body()&codex.HookedProperty != 0 {
		return propertySlot{}, false
	}
	return propertySlot{class: strings.ToLower(found.Declaring().Name()), property: property}, true
}

type heldUse struct {
	slot      propertySlot
	reference MethodUse
	scope     index.Scope
	floor     target.Resolution
}

type heldState map[propertySlot][]string

type receiverState struct {
	class     string
	elsewhere []memberCall
	alongside []memberCall
	held      heldState
	property  propertyRead
}

func (r receiverState) kept(f *framework) heldState {
	if r.property != (propertyRead{}) {
		return f.supply().state(r.property)
	}
	h := f.h
	kept := heldState{}
	for slot, classes := range r.held {
		spoils := func(called memberCall) bool { return !keepsProperty(h, r.class, called.member, slot.property) }
		if slices.ContainsFunc(r.alongside, spoils) {
			continue
		}
		if !slices.ContainsFunc(r.elsewhere, func(called memberCall) bool { return spoils(called) && !storesProperty(h, r.class, called, slot) }) {
			kept[slot] = classes
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

type tracked struct {
	held  heldRead
	state receiverState
	got   gotten
}

func (c *collector) tracked(call ast.MethodCall, receivers Classes) *tracked {
	found := tracked{held: c.heldRead(call, receivers), state: c.receiverState(call, receivers), got: c.gotten(call)}
	if found.held == (heldRead{}) && found.state.class == "" && found.got.method == "" {
		return nil
	}
	return &found
}

func (r MethodUse) track() tracked {
	if r.tracked == nil {
		return tracked{}
	}
	return *r.tracked
}

type heldRead struct {
	read   propertyRead
	method string
}

func (r heldRead) kept(h *index.Hierarchy) bool {
	return r.method != "" && keepsProperty(h, r.read.class, r.method, r.read.slot.property)
}

func keepsProperty(h *index.Hierarchy, class, method, property string) bool {
	for _, runtime := range h.Runtimes(class) {
		if h.Instantiable(runtime) && !keptRunning(h, runtime, method, property) {
			return false
		}
	}
	return true
}

func storesProperty(h *index.Hierarchy, class string, call memberCall, slot propertySlot) bool {
	found, ok := h.Lookup(target.Method, class, call.member)
	if !ok || call.used && found.Member().Body()&codex.LetsThisOut != 0 || !stores(h, class, found, slot, nil) {
		return false
	}
	return !slices.ContainsFunc(h.Descendants(class), func(runtime string) bool {
		own, ok := h.Lookup(target.Method, runtime, call.member)
		return h.Instantiable(runtime) && (!ok || own.Member() != found.Member() || !stores(h, runtime, own, slot, nil))
	})
}

func stores(h *index.Hierarchy, runtime string, method codex.Lookup, slot propertySlot, through []codex.Member) bool {
	m := method.Member()
	if slices.Contains(through, m) || m.Body()&codex.WritesUnnamed != 0 || lends(m, slot.property) {
		return false
	}
	if declared, ok := slotOf(h, method.Declaring().Name(), slot.property); !ok || declared != slot {
		return false
	}
	setter := ""
	for stored := range m.Stores() {
		if stored.Property == slot.property {
			setter = m.Name()
		}
	}
	for passed := range m.Passes() {
		if setter != "" {
			break
		}
		called, ok := h.Lookup(target.Method, runtime, passed.Method)
		if !ok || passed.Arg >= called.Member().NumParams() || called.Member().Param(passed.Arg).Flags()&symbols.ByRef != 0 {
			return false
		}
		if stores(h, runtime, called, slot, append(through, m)) && !slices.Contains(slices.Collect(m.Writes()), slot.property) {
			setter = passed.Method
		}
	}
	if setter == "" {
		return false
	}
	for _, calls := range []iter.Seq[string]{m.Calls(), m.LambdaCalls()} {
		for name := range calls {
			if !strings.EqualFold(name, setter) && !keptRunning(h, runtime, name, slot.property) {
				return false
			}
		}
	}
	return true
}

func keptRunning(h *index.Hierarchy, runtime, method, property string) bool {
	pending := []string{method}
	visited := map[string]bool{}
	for len(pending) > 0 {
		name := strings.ToLower(pending[len(pending)-1])
		pending = pending[:len(pending)-1]
		if visited[name] {
			continue
		}
		visited[name] = true
		found, ok := h.Lookup(target.Method, runtime, name)
		if !ok {
			return false
		}
		m := found.Member()
		if m.Body()&(codex.WritesAnyProperty|codex.LetsThisOut) != 0 {
			return false
		}
		for _, writes := range []iter.Seq[string]{m.Writes(), m.LambdaWrites(), m.Lends()} {
			for written := range writes {
				if written == property {
					return false
				}
			}
		}
		pending = slices.AppendSeq(slices.AppendSeq(pending, m.Calls()), m.LambdaCalls())
	}
	return true
}

func lends(m codex.Member, property string) bool {
	return slices.Contains(slices.Collect(m.Lends()), property)
}

type memberCall struct {
	member string
	at     ast.Span
	used   bool
}

type bodyFlow struct {
	statements []ast.Node
	unused     map[ast.NodeID]bool
	writes     map[string][]ast.Span
	calls      map[string][]memberCall
	escaped    map[string]bool
}

func (c *collector) flowOf(e *enclosing) *bodyFlow {
	if e.flow != nil {
		return e.flow
	}
	f := &bodyFlow{unused: map[ast.NodeID]bool{}, writes: map[string][]ast.Span{}, calls: map[string][]memberCall{}, escaped: map[string]bool{}}
	objects := map[ast.NodeID]bool{}
	ast.Walk(e.body, func(n ast.Node) bool {
		if _, ok := ast.As[ast.Stmt](n); ok {
			f.statements = append(f.statements, n)
		}
		switch n.Kind() {
		case ast.KindExprStmt:
			f.unused[ast.Narrow[ast.ExprStmt](n).Expr().ID()] = true
		case ast.KindParam:
			if param := ast.Narrow[ast.Param](n); !param.ByRef() {
				objects[param.Var().ID()] = true
			}
		case ast.KindPropertyFetch:
			objects[ast.Narrow[ast.PropertyFetch](n).Object().ID()] = true
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			f.called(c, call, objects)
		case ast.KindStaticCall:
			call := ast.Narrow[ast.StaticCall](n)
			if member, ok := c.memberName(call.Name()); ok && c.relative(call.Class()) {
				f.calls[token.TextThis] = append(f.calls[token.TextThis], memberCall{member: member, at: call.Span(), used: !f.unused[call.ID()]})
			}
		case ast.KindAssign:
			f.assigned(c, ast.Narrow[ast.Assign](n).Target(), objects)
		case ast.KindVariable:
			if !objects[n.ID()] {
				f.escaped[ast.VariableName(c.source.Src, ast.Narrow[ast.Variable](n))] = true
			}
		}
		return true
	})
	e.flow = f
	return f
}

func unpacks(args ast.ArgList) bool {
	for _, arg := range args.Args().All() {
		if arg.Unpack() {
			return true
		}
	}
	return false
}

func (f *bodyFlow) called(c *collector, call ast.MethodCall, objects map[ast.NodeID]bool) {
	object, ok := ast.As[ast.Variable](call.Object())
	if !ok {
		return
	}
	name := ast.VariableName(c.source.Src, object)
	member, named := c.memberName(call.Name())
	if !named || unpacks(call.Args()) {
		f.escaped[name] = true
		return
	}
	objects[object.ID()] = true
	f.calls[name] = append(f.calls[name], memberCall{member: member, at: call.Span(), used: !f.unused[call.ID()]})
}

func (f *bodyFlow) assigned(c *collector, to ast.Expr, objects map[ast.NodeID]bool) {
	if variable, ok := ast.As[ast.Variable](to); ok {
		objects[variable.ID()] = true
		return
	}
	fetch, ok := ast.As[ast.PropertyFetch](to)
	if !ok {
		return
	}
	object, isVariable := ast.As[ast.Variable](fetch.Object())
	property, named := c.memberName(fetch.Name())
	if isVariable && named {
		key := pathKey(ast.VariableName(c.source.Src, object), property)
		f.writes[key] = append(f.writes[key], fetch.Span())
	}
}

func (f *bodyFlow) innermost(at ast.Span) (ast.Node, bool) {
	for _, statement := range slices.Backward(f.statements) {
		if spanned(statement.Span(), at) {
			return statement, true
		}
	}
	return ast.Node{}, false
}

func spanned(outer, inner ast.Span) bool { return outer.Start <= inner.Start && inner.End <= outer.End }

func loops(statement ast.Node) bool {
	switch statement.Kind() {
	case ast.KindWhile, ast.KindDoWhile, ast.KindFor, ast.KindForeach:
		return true
	}
	return false
}

func pathKey(variable, property string) string {
	return variable + token.TextObjectOperator + property
}

func (c *collector) receiverState(call ast.MethodCall, receivers Classes) receiverState {
	if class, ok := receivers.one(); ok {
		if read, ok := c.ownRead(call.Object()); ok {
			return receiverState{class: class, property: read}
		}
	}
	e := c.enclosing()
	object, ok := ast.As[ast.Variable](call.Object())
	if !ok || e.body.IsNil() || c.frame().inTrait || receivers.Open || len(receivers.Known) != 1 {
		return receiverState{}
	}
	f := c.flowOf(e)
	name := ast.VariableName(c.source.Src, object)
	statement, ok := f.innermost(call.Span())
	if !ok || f.escaped[name] || loops(statement) {
		return receiverState{}
	}
	class := receivers.Known[0]
	state := heldState{}
	for _, path := range c.paths(statement.ID()) {
		property, ok := strings.CutPrefix(path.Name, pathKey(name, ""))
		if !ok || path.Possibly {
			continue
		}
		slot, declared := slotOf(c.h, class, property)
		narrowed := classesOf(path.Type, c.this(), readObjects)
		if !declared || narrowed.Open || len(narrowed.Known) == 0 {
			continue
		}
		writtenHere := slices.ContainsFunc(f.writes[path.Name], func(write ast.Span) bool { return spanned(statement.Span(), write) })
		if !writtenHere {
			state[slot] = narrowed.Known
		}
	}
	if len(state) == 0 {
		return receiverState{}
	}
	found := receiverState{class: class, held: state}
	for _, called := range f.calls[name] {
		if spanned(statement.Span(), called.at) {
			found.alongside = append(found.alongside, called)
		} else {
			found.elsewhere = append(found.elsewhere, called)
		}
	}
	return found
}

func (c *collector) ownRead(e ast.Expr) (propertyRead, bool) {
	property, ok := ownProperty(e, c.source.Src)
	class := c.frame().class
	if !ok || class == "" || c.frame().inTrait {
		return propertyRead{}, false
	}
	slot, ok := slotOf(c.h, class, property)
	return propertyRead{slot: slot, class: class}, ok
}

func (c *collector) heldRead(call ast.MethodCall, receivers Classes) heldRead {
	read, ok := c.ownRead(call.Object())
	if !ok {
		return heldRead{}
	}
	found, _ := c.h.Lookup(target.Property, read.class, read.slot.property)
	if !slices.Equal(classesOf(found.Type(c.dst), read.class, readObjects).Known, receivers.Known) {
		return heldRead{}
	}
	return heldRead{read: read, method: c.enclosing().method}
}

func (c *collector) gotten(call ast.MethodCall) gotten {
	inner, ok := ast.As[ast.MethodCall](call.Object())
	if !ok {
		return gotten{}
	}
	method, named := c.memberName(inner.Name())
	receivers, _ := c.receiver(inner.Object())
	if state := c.receiverState(inner, receivers); named && state.class != "" {
		return gotten{state: state, method: method}
	}
	return gotten{}
}

func (s *settling) admits(l chainLink) bool {
	guard, ok := s.guards[l.used]
	return !ok || !l.entered(guard, s.c.h).empty()
}

func (s *settling) known(used string) (target.Resolution, bool) {
	if s.c.roots[used] {
		return target.Typed, true
	}
	reached, ok := s.reached[used]
	return reached, ok
}

func (s *settling) through(used string, state heldState) (target.Resolution, bool) {
	if state == nil || s.c.roots[used] {
		return s.known(used)
	}
	best, found := target.Resolution(0), false
	for _, inner := range s.c.links[used] {
		beyond, ok := s.known(inner.used)
		if !ok || !s.admits(inner) {
			continue
		}
		resolution := inner.resolution
		if inner.held != nil {
			if classes, narrowed := state[inner.held.slot]; narrowed {
				if resolution, ok = s.rematched(inner.held, classes, inner.used); !ok {
					continue
				}
				if len(classes) > 1 {
					resolution = resolution.Max(target.Dispatched)
				}
			}
		}
		if resolution = resolution.Max(beyond); !found || resolution < best {
			best, found = resolution, true
		}
	}
	return best, found
}

type rematch struct {
	held    *heldUse
	classes string
	used    string
}

type rematched struct {
	resolution target.Resolution
	ok         bool
}

func (s *settling) rematched(held *heldUse, classes []string, used string) (target.Resolution, bool) {
	key := rematch{held: held, classes: strings.Join(classes, nsSeparator+nsSeparator), used: used}
	if known, ok := s.rematches[key]; ok {
		return known.resolution, known.ok
	}
	found := s.c.rematch(held, classes, used)
	s.rematches[key] = found
	return found.resolution, found.ok
}

func (c *Chains) rematch(held *heldUse, classes []string, used string) rematched {
	t, err := target.Parse(used)
	if err != nil {
		return rematched{}
	}
	reference := held.reference
	reference.Receivers = knownClasses(classes...)
	var best rematched
	for _, hit := range newMatcher(c.framework(), []target.Target{t}, nil).matches(reference, held.scope) {
		if _, unknown := hit.resolution.Unknown(); unknown {
			continue
		}
		if resolution := hit.resolution.Max(held.floor); !best.ok || resolution < best.resolution {
			best = rematched{resolution: resolution, ok: true}
		}
	}
	return best
}
