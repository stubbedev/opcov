package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// unknown tells whether nothing is known of what is called, so that it may take each argument
// by reference and write it.
func (a *Analyzer) unknown(d declared) bool {
	if d.ok || d.construct || d.class != (codex.Class{}) {
		return false
	}
	if d.callable.IsNil() {
		return true
	}
	if _, known := a.knownCallee(d.callable); known {
		return false
	}
	return a.anyOf(d.callable, func(atom types.Type) bool {
		if atom.Kind() == types.KindCallable {
			return !atom.HasSignature()
		}
		return stringLike(atom) || !scalarOrNull(atom)
	})
}

// unknownWrites forgets what the arguments held that an unknown callee may have written.
// Without StrictCallees they are only doubted.
func (a *Analyzer) unknownWrites(d declared, args []argument, s *scope) {
	if len(args) == 0 || !a.unknown(d) {
		return
	}
	forgets := a.strict&StrictCallees != 0
	for _, arg := range args {
		v, isVariable := ast.As[ast.Variable](arg.value)
		switch {
		case !isVariable && (arg.unpack || !a.referable(arg.value, s)):
		case a.unwritten(arg.value, s):
			s.create()
		case !forgets:
			a.doubt(arg.value, s)
		case isVariable:
			a.unknownWrite(ast.VariableName(a.src.Text, v), arg.unpack, s)
		default:
			a.unknownWriteTo(arg.value, s)
		}
	}
}

func (a *Analyzer) unwritten(target ast.Expr, s *scope) bool {
	v, ok := ast.As[ast.Variable](itemRoot(target))
	if !ok {
		return false
	}
	name := ast.VariableName(a.src.Text, v)
	return name != token.TextThis && !superglobals[name] && s.find(name) < 0
}

func itemRoot(target ast.Expr) ast.Expr {
	for target.Kind() == ast.KindArrayDimFetch {
		target = ast.Narrow[ast.ArrayDimFetch](target).Array()
	}
	return target
}

// doubt doubts what a target holds, and with it the values that this is an item of.
func (a *Analyzer) doubt(target ast.Expr, s *scope) {
	found := false
	for {
		if key, ok := a.heldName(target); ok && key != token.TextThis {
			if found {
				s.doubtHeld(key)
			} else {
				s.doubt(key)
			}
			found, a.flow.doubts = true, true
		}
		d, within := ast.As[ast.ArrayDimFetch](target)
		if !within {
			return
		}
		target = d.Array()
	}
}

// doubtWrites doubts what is known beneath an object that was written.
func (a *Analyzer) doubtWrites(key string, written func(rest string) bool, s *scope) {
	named := s.pushAliasesOf(key)
	for i, v := range s.vars.of(pathVariable) {
		if v.path && slices.ContainsFunc(named, func(o aliasedObject) bool {
			rest, beneath := strings.CutPrefix(v.name, o.key)
			return beneath && written(rest)
		}) {
			s.vars.doubt(i)
			a.flow.doubts = true
		}
	}
	s.popAliasClass(named)
}

// undoubtedBeneath tells whether doubtWrites finds anything to doubt.
func (s *scope) undoubtedBeneath(key string) bool {
	named := s.pushAliasesOf(key)
	defer s.popAliasClass(named)
	found := false
	for _, o := range named {
		s.vars.undoubtedUnder(o.key, func(int) { found = true })
	}
	return found
}

// doubt doubts what a key holds, and with it what refers to its slots and the slots that it
// refers to.
func (s *scope) doubt(key string) {
	s.doubtHeld(key)
	if s.references.live() == 0 {
		return
	}
	number := s.vars.names.find(key)
	for _, r := range s.references.named(number) {
		s.doubtHeld(r.path)
		s.doubtHeld(r.base())
		if len(r.keys) == 0 {
			s.referred.found = s.whole(s.referred.found[:0], r.base())
			s.doubtReferring(s.referred.found)
		} else {
			s.doubtReferring(s.beneath(r.slot))
		}
	}
	s.referred.found = s.within(s.whole(s.referred.found[:0], key), number)
	s.doubtReferring(s.referred.found)
}

func (s *scope) doubtReferring(places []int32) {
	for _, i := range places {
		s.doubtHeld(s.references.at(int(i)).name)
	}
}

func (s *scope) doubtHeld(key string) {
	i := s.find(key)
	if i < 0 {
		return
	}
	s.vars.doubt(i)
	alias := s.vars.at(i).alias
	if alias == 0 {
		return
	}
	for j, v := range s.vars.all() {
		if v.alias == alias {
			s.vars.doubt(j)
		}
	}
}

func (a *Analyzer) doubtedSince(mark int) bool {
	return slices.ContainsFunc(a.flow.evaluated[mark:], func(ev evaluation) bool { return ev.doubted })
}

// isDoubted tells whether doubt about a part of an expression is doubt about what it gives. An
// array holds the same under each key, unless something is known of the item itself.
func (a *Analyzer) isDoubted(e ast.Expr, mark int, s *scope) bool {
	d, ok := ast.As[ast.ArrayDimFetch](e)
	if !ok {
		return true
	}
	container := a.evaluated(d.Array(), mark)
	return container.doubted || a.pathHeldIn(e, s) || a.anyOf(container.typ, func(atom types.Type) bool { return atom.Kind() == types.KindShape })
}

// isLogical tells whether each side of an operator is judged alone.
func isLogical(e ast.Expr) bool {
	b, ok := ast.As[ast.Binary](e)
	return ok && logical(b.Op())
}

func (a *Analyzer) unlessDecided(t types.Type) types.Type {
	if isBoolLit(t) {
		return a.arena.Bool()
	}
	return t
}

// givesOwn tells whether what an expression gives does not become doubtful by its operands.
func givesOwn(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindCall, ast.KindStaticCall, ast.KindNew, ast.KindClosure, ast.KindArrowFunction:
		return true
	}
	return false
}

// unknownWriteTo leaves a property what it is declared to hold, as PHP enforces that also for
// a write through a reference.
func (a *Analyzer) unknownWriteTo(target ast.Expr, s *scope) {
	root := itemRoot(target)
	switch root.Kind() {
	case ast.KindVariable:
		a.unknownItemWrite(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](root)), target, s)
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		a.quiet++
		p, ok := a.fetchedProperty(root, s)
		a.quiet--
		written := a.anyWritten()
		if ok {
			written = documented(a.orMixed(a.propertyType(p.class, p.look, p.receiver)))
		}
		a.overwrite(root, written, s)
	default:
		a.overwrite(target, a.anyWritten(), s)
	}
}

// unknownItemWrite joins what a variable holds with and without the item, which PHP adds only
// for a callee that takes it by reference.
func (a *Analyzer) unknownItemWrite(name string, item ast.Expr, s *scope) {
	if name == token.TextThis {
		return
	}
	held, _ := s.get(name)
	a.overwrite(item, a.anyWritten(), s)
	written, _ := s.get(name)
	s.set(name, held.with(written.valued, a.join))
	if held.maybe {
		s.possibly(name)
	}
}

func (a *Analyzer) unknownWrite(name string, unpacked bool, s *scope) {
	if name == token.TextThis {
		return
	}
	held, _ := s.get(name)
	written := a.anyWritten()
	if unpacked {
		written = documented(a.itemsJoined(held.typ, written.typ))
	}
	s.set(name, written)
	s.holderWritten(name)
	if held.maybe {
		s.possibly(name)
	}
}
