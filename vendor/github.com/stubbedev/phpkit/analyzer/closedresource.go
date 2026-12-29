package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionFclose    = "fclose"
	functionPclose    = "pclose"
	functionClosedir  = "closedir"
	functionProcClose = "proc_close"
	functionGzclose   = "gzclose"
	functionBzclose   = "bzclose"
)

const closedArg = 0

var closesResource = map[string]bool{
	functionFclose: true, functionPclose: true, functionClosedir: true, functionProcClose: true, functionGzclose: true, functionBzclose: true,
}

func (a *Analyzer) followsResources() bool {
	return a.strict&StrictBuiltins != 0 || a.features&FeatureFollowResources != 0
}

func (a *Analyzer) resourcesClosed(d declared, args []argument, s *scope) {
	if !a.followsResources() || d.kind != FunctionCall || !d.ok || !a.cb.Builtin(d.member.File()) {
		return
	}
	name := d.member.Name()
	if !closesResource[name] || len(args) <= closedArg || !a.anyOf(args[closedArg].typ, isResource) {
		return
	}
	if name == functionFclose {
		a.propertyClosed(args[closedArg], s)
	}
	a.closeResource(args[closedArg], s)
}

// refusedHandling gives what a callee cannot do with an argument, because its parameter takes no
// value it could do that with. Depth is how deep in arrays the value is.
func (a *Analyzer) refusedHandling(d declared, args []argument, i, depth int) handling {
	if !d.ok {
		return 0
	}
	p, ok := memberParam(d.member, i, args[i].name)
	if !ok {
		return 0
	}
	refused := handling(0)
	if a.anyOf(args[i].typ, closedResource) && !a.check.Accepts(a.arena.Import(p.Type()), a.arena.Resource(types.ClosedResource)) {
		refused |= operates
	}
	if native := a.arena.Import(p.Native()); depth == 0 && !native.IsNil() && !a.check.Accepts(native, a.arena.Named(token.TextGenerator, types.Exact)) {
		refused |= handlesGenerator
	}
	return refused
}

func (a *Analyzer) closeResource(handle argument, s *scope) {
	key, ok := a.stateKey(handle.value)
	if !ok || !a.heldInArrays(handle.value, s) {
		return
	}
	shared := s.pushAliasesOf(key)
	left := a.closed(handle.typ)
	a.reassign(handle.value, documented(left), s)
	s.enterState(closedKey, key)
	for _, alias := range shared[1:] {
		i := s.find(alias.key)
		switch {
		case !alias.certain:
		case i < 0:
			s.narrowPath(alias.key, documented(left))
		default:
			s.vars.edit(i).valued = s.vars.at(i).each(a.closed)
		}
	}
	s.popAliasClass(shared)
}

func (a *Analyzer) heldInArrays(handle ast.Expr, s *scope) bool {
	for ; !handle.IsNil(); handle = inner(handle) {
		if d, ok := ast.As[ast.ArrayDimFetch](handle); ok && !a.allOf(a.quietly(d.Array(), s).typ, isArray) {
			return false
		}
	}
	return true
}

// handlesReplaced lets code that ran have opened again what the variables with some names hold.
func (a *Analyzer) handlesReplaced(names []string, s *scope) {
	if len(names) == 0 {
		return
	}
	var closedBuf [aliasBuffer]int
	closed := closedBuf[:0]
	holds := func(v *variable) bool { return a.anyOf(v.typ, closedResource) || a.anyOf(v.native, closedResource) }
	s.vars.eachMeeting(anyVariable, func(c *variableChunk) *bool { return &c.unclosed }, holds, func(at int, _ *variable) { closed = append(closed, at) })
	for _, at := range closed {
		if !s.vars.holds(at) {
			continue
		}
		v := s.vars.at(at)
		switch key := v.name; {
		case !v.path && slices.Contains(names, key):
			s.vars.edit(at).valued = v.each(a.reopened)
		case v.path && a.anyOf(v.typ, closedResource) && slices.ContainsFunc(names, func(name string) bool { return pathUnder(key, name) || indexedBy(key, name) }):
			s.forgetPath(key)
			s.leaveStates(key)
		}
	}
}

func (a *Analyzer) reopened(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		return a.arena.Resource(types.AnyResource), closedResource(atom)
	})
}

func (a *Analyzer) closed(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		return a.arena.Resource(types.ClosedResource), isResource(atom)
	})
}

// perhapsClosed lets an item or a property hold a closed handle where only some of the ways to
// it closed the handle, which leaves no more known of it than that.
func (a *Analyzer) perhapsClosed(e ast.Expr, t types.Type, s *scope) types.Type {
	if !fetchesPath(e.Kind()) || !a.anyOf(t, isResource) || a.anyOf(t, closedResource) {
		return t
	}
	key, ok := a.stateKey(e)
	if !ok || s.find(key) >= 0 || !s.inState(closedKey, key) {
		return t
	}
	return a.arena.Union(t, a.arena.Resource(types.ClosedResource))
}

func fetchesPath(kind ast.Kind) bool {
	return kind == ast.KindArrayDimFetch || kind == ast.KindPropertyFetch || kind == ast.KindStaticPropertyFetch
}

func (a *Analyzer) propertyClosed(handle argument, s *scope) {
	if a.features&FeatureFollowResources == 0 {
		return
	}
	a.quiet++
	property, left := a.arrayLeft(handle.value, a.closed(handle.typ), s)
	var p fetchedProperty
	ok := property.Kind() == ast.KindPropertyFetch || property.Kind() == ast.KindStaticPropertyFetch
	if ok {
		p, ok = a.fetchedProperty(property, s)
	}
	a.quiet--
	if ok {
		a.assignable(p.class, a.propertyType(p.class, p.look, p.receiver), access{name: p.look.Name(), at: handle.span, value: left})
	}
}

// arrayLeft gives what an item is read from, and its value once the item holds another one.
func (a *Analyzer) arrayLeft(item ast.Expr, value types.Type, s *scope) (ast.Expr, types.Type) {
	for d, ok := ast.As[ast.ArrayDimFetch](item); ok; d, ok = ast.As[ast.ArrayDimFetch](item) {
		value = a.storedAt(d, a.expr(d.Array(), s), a.arena.CastKey(a.expr(d.Dim(), s)), value)
		item = d.Array()
	}
	return item, value
}

func (a *Analyzer) narrowOpen(c ast.Expr, s *scope) {
	if !a.followsResources() {
		return
	}
	name, args, ok := a.calledFunction(c)
	if !ok || name != functionIsResource || args.Args().Len() != 1 {
		return
	}
	if key, ok := a.stateKey(args.Args().At(0).Value()); ok {
		s.leaveState(closedKey, key)
		s.leaveState(repeatedKey, key)
	}
}

func isResource(t types.Type) bool { return t.Kind() == types.KindResource }

func closedResource(t types.Type) bool { return isResource(t) && t.Resource() == types.ClosedResource }
