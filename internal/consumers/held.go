package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

type propertySlot struct{ class, property string }

func slotOf(h *index.Hierarchy, class, property string) (propertySlot, bool) {
	declaring, ok := h.Declaring(target.Property, class, property)
	return propertySlot{class: strings.ToLower(declaring), property: property}, ok
}

type heldUse struct {
	slot      propertySlot
	reference MethodUse
	scope     index.Scope
	floor     target.Resolution
}

type heldState map[propertySlot][]string

type receiverState struct {
	class  string
	called []string
	held   heldState
}

func (r receiverState) kept(h *index.Hierarchy) heldState {
	kept := heldState{}
	for slot, classes := range r.held {
		if !slices.ContainsFunc(r.called, func(member string) bool { return !keepsProperty(h, r.class, member, slot.property) }) {
			kept[slot] = classes
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

type heldRead struct {
	slot   propertySlot
	class  string
	method string
}

func (r heldRead) kept(h *index.Hierarchy) bool {
	return r != heldRead{} && keepsProperty(h, r.class, r.method, r.slot.property)
}

func keepsProperty(h *index.Hierarchy, class, method, property string) bool {
	for _, runtime := range append(h.Descendants(class), class) {
		if h.Instantiable(runtime) && !keptRunning(h, runtime, method, property) {
			return false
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
		for written := range m.Writes() {
			if written == property {
				return false
			}
		}
		for written := range m.LambdaWrites() {
			if written == property {
				return false
			}
		}
		pending = slices.AppendSeq(pending, m.Calls())
	}
	return true
}

type bodyFlow struct {
	statements []ast.Node
	writes     map[string][]ast.Span
	calls      map[string][]string
	escaped    map[string]bool
}

func (c *collector) flowOf(e *enclosing) *bodyFlow {
	if e.flow != nil {
		return e.flow
	}
	f := &bodyFlow{writes: map[string][]ast.Span{}, calls: map[string][]string{}, escaped: map[string]bool{}}
	objects := map[ast.NodeID]bool{}
	ast.Walk(e.body, func(n ast.Node) bool {
		if _, ok := ast.As[ast.Stmt](n); ok {
			f.statements = append(f.statements, n)
		}
		switch n.Kind() {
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
				f.calls[token.TextThis] = append(f.calls[token.TextThis], member)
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

func (f *bodyFlow) called(c *collector, call ast.MethodCall, objects map[ast.NodeID]bool) {
	object, ok := ast.As[ast.Variable](call.Object())
	if !ok {
		return
	}
	name := ast.VariableName(c.source.Src, object)
	member, named := c.memberName(call.Name())
	if !named {
		f.escaped[name] = true
		return
	}
	objects[object.ID()] = true
	f.calls[name] = append(f.calls[name], member)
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
	return receiverState{class: class, called: f.calls[name], held: state}
}

func (c *collector) heldRead(call ast.MethodCall, receivers Classes) heldRead {
	fetch, ok := ast.As[ast.PropertyFetch](call.Object())
	e := c.enclosing()
	if !ok || e.body.IsNil() || e.method == "" || c.frame().inTrait || !codex.IsThis(fetch.Object(), c.source.Src) {
		return heldRead{}
	}
	property, named := c.memberName(fetch.Name())
	if !named {
		return heldRead{}
	}
	class := c.frame().class
	found, ok := c.h.Lookup(target.Property, class, property)
	if !ok || !slices.Equal(classesOf(found.Type(c.dst), class, readObjects).Known, receivers.Known) {
		return heldRead{}
	}
	slot, _ := slotOf(c.h, class, property)
	return heldRead{slot: slot, class: class, method: e.method}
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
