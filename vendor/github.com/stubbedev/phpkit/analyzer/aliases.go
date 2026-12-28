package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	classReflector = "Reflector"
	classFiber     = "Fiber"
)

func (a *Analyzer) codeRan(d declared, args []argument, s *scope) {
	if a.strict&StrictAliases != 0 && !a.keepsState(d, args) {
		a.anythingRan(s)
	}
}

// anythingRan forgets what code outside of the function may have changed: the
// properties it can reach and the global variables.
func (a *Analyzer) anythingRan(s *scope) {
	if a.strict&StrictAliases == 0 {
		return
	}
	a.reachableWritten(s)
	for _, name := range a.fn.globals {
		s.set(name, documented(a.annotated(name, a.global(name, a.arena.Mixed(types.MixedAny)))))
	}
	a.keptWritten(s)
}

// reachableWritten forgets the properties that code outside of the function can
// write.
func (a *Analyzer) reachableWritten(s *scope) {
	if a.strict&StrictAliases == 0 {
		return
	}
	own := ownWrites{unknown: true}
	if a.fn.inClass {
		own = a.outsideWrites()
	}
	a.forgetMembers(s, func(root, rest string) bool { return !a.staysPut(root, rest, own, s) })
}

func (a *Analyzer) forgetMembers(s *scope, forgotten func(root, rest string) bool) {
	var rootBuf [aliasBuffer]string
	roots := rootBuf[:0]
	for i := range s.vars {
		if v := &s.vars[i]; v.path {
			if root, rest := splitLabel(v.name); readsMember(rest) && !slices.Contains(roots, root) && forgotten(root, rest) {
				roots = append(roots, root)
			}
		}
	}
	for _, root := range roots {
		s.mutateObject(root, func(rest string) bool { return readsMember(rest) && forgotten(root, rest) })
	}
	s.forgetWhere(readsStatic)
}

func readsMember(rest string) bool { return strings.Contains(rest, pathSeparator) }

// staysPut tells whether no code that runs elsewhere can change what the path
// holds: each property on it is readonly, or private and written by no method
// that can be reached.
func (a *Analyzer) staysPut(root, rest string, own ownWrites, s *scope) bool {
	held, ok := s.get(root)
	if !ok {
		return false
	}
	object := held.typ
	for strings.HasPrefix(rest, pathSeparator) {
		name, tail, _ := splitMember(rest)
		if strings.HasPrefix(tail, token.TextLeftParen) {
			return false
		}
		next, readonly := a.readonlyProperty(object, name)
		if !readonly && (root != token.TextThis || own.unknown || own.writes(name) || !a.preservable(name, true)) {
			return false
		}
		root, object, rest = token.TextNone, next, tail
	}
	return !readsMember(rest)
}

func (a *Analyzer) readonlyProperty(object types.Type, name string) (held types.Type, readonly bool) {
	object = a.without(object, types.KindNull)
	if object.IsNil() || object.Kind() == types.KindNever {
		return types.Type{}, false
	}
	readonly = true
	for atom := range object.Atoms() {
		if atom.Kind() != types.KindNamed {
			return types.Type{}, false
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			return types.Type{}, false
		}
		look, ok := k.Property(name)
		if !ok {
			return types.Type{}, false
		}
		readonly = readonly && readonlyMember(look)
		held = a.unionOf(held, a.expand(a.memberType(look)))
	}
	return held, readonly
}

// aliasesWritten forgets the written property of every other object that may be
// the one it is written on, and what methods gave, which may have read it.
func (a *Analyzer) aliasesWritten(target ast.Expr, s *scope) {
	if a.strict&StrictAliases == 0 {
		return
	}
	for target.Kind() == ast.KindArrayDimFetch {
		target = ast.Narrow[ast.ArrayDimFetch](target).Array()
	}
	p, ok := ast.As[ast.PropertyFetch](target)
	if !ok {
		return
	}
	spelled := p.Name().Span().Text(a.src.Text)
	a.quiet++
	object := a.expr(p.Object(), s)
	names := a.writtenNames(p.Name(), s)
	a.quiet--
	var written []aliasedObject
	if key, ok := a.stateKey(p.Object()); ok {
		written = s.pushAliasesOf(key)
	}
	a.forgetMembers(s, func(root, rest string) bool {
		key := root + rest
		if strings.Contains(rest, token.TextLeftParen) {
			return true
		}
		for at := len(root); at < len(key); {
			i := strings.Index(key[at:], pathSeparator)
			if i < 0 {
				return false
			}
			holder := key[:at+i]
			at += i + len(pathSeparator)
			label := propertyLabel(key[at:])
			at += len(label)
			if !a.mayNameSame(label, names, s) ||
				label == spelled && slices.ContainsFunc(written, func(w aliasedObject) bool { return w.certain && w.key == holder }) {
				continue
			}
			if held, ok := s.get(holder); !ok || a.mayBeSame(held.typ, object) {
				return true
			}
		}
		return false
	})
	s.popAliasClass(written)
}

func (a *Analyzer) writtenNames(name ast.Expr, s *scope) types.Type {
	if text, ok := codex.MemberName(name, a.src.Text); ok {
		return a.arena.StringLit(text)
	}
	return constantNames(a.expr(name, s))
}

func propertyLabel(text string) string {
	member, _ := strings.CutPrefix(text, token.TextVariablePrefix)
	label, _ := splitLabel(member)
	return text[:len(text)-len(member)+len(label)]
}

// mayNameSame tells whether the property a path spells as label may be one of
// names, which is nil for a name known only at run time.
func (a *Analyzer) mayNameSame(label string, names types.Type, s *scope) bool {
	if names.IsNil() {
		return true
	}
	variable, dynamic := strings.CutPrefix(label, token.TextVariablePrefix)
	if !dynamic {
		return a.anyOf(names, func(name types.Type) bool { return name.Literal() == label })
	}
	held, ok := s.get(variable)
	if !ok {
		return true
	}
	read := constantNames(held.typ)
	return read.IsNil() || a.anyOf(names, func(name types.Type) bool {
		return a.anyOf(read, func(other types.Type) bool { return other.Literal() == name.Literal() })
	})
}

func (a *Analyzer) mayBeSame(l, r types.Type) bool {
	return l.IsNil() || r.IsNil() || a.check.Intersect(a.arena, l, r).Kind() != types.KindNever
}

// keepsState tells whether a call can change nothing but its arguments.
func (a *Analyzer) keepsState(d declared, args []argument) bool {
	if !d.ok {
		return false
	}
	m := d.member
	if pure, _ := a.purityOf(m, d.class); pure || a.meetsConditions(m, args) {
		return true
	}
	if a.cb.Builtin(m.File()) {
		return m.Flags()&symbols.Abstract == 0 && !a.runsGiven(d) && !a.givenCode(d, args)
	}
	if d.kind == FunctionCall {
		return m.Body()&codex.OnlyReads != 0
	}
	walk := &a.ownWalk
	walk.begin()
	walk.pending = append(walk.pending, ownCall{look: d.look, exact: d.receiver.Instance()})
	return walk.onlyReads(d.class)
}

func (a *Analyzer) runsGiven(d declared) bool {
	if d.kind == FunctionCall {
		return false
	}
	for _, name := range [...]string{token.TextTraversable, token.TextClosure, classReflector, classFiber} {
		if d.class.Extends(name) || strings.EqualFold(d.class.Name(), name) {
			return true
		}
	}
	return false
}

func (a *Analyzer) givenCode(d declared, args []argument) bool {
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if ok && a.anyOf(a.arena.Import(p.Type()), isCallable) &&
			!a.allOf(arg.typ, func(atom types.Type) bool {
				return isNull(atom) || pureCallable(atom) || a.namesPureFunction(atom, nil)
			}) {
			return true
		}
	}
	return false
}

// walkedByReference types an array whose values a callback took by reference,
// through which it can write any value.
func walkedByReference(c Call, arg int) (types.Type, bool) {
	if arg != iteratedArg || len(c.Args) <= iterationCallArg {
		return types.Type{}, false
	}
	callback, written := c.Args[iterationCallArg], c.Arena.Mixed(types.MixedAny)
	switch {
	case c.from.strict&StrictAliases != 0:
		if c.from.allOf(callback, c.from.takesValue) {
			return types.Type{}, false
		}
	case !c.from.anyOf(callback, c.from.takesReference):
		return types.Type{}, false
	default:
		written = c.Arena.UnresolvedMixed()
	}
	if left, known := c.from.leftBy(c.args[iterationCallArg].value); known && c.Callee.Name == functionArrayWalk {
		written = left.typ
	}
	return c.Arena.Map(c.Args[arg], func(atom types.Type) (types.Type, bool) {
		if !isArray(atom) {
			return types.Type{}, false
		}
		key, _ := c.from.keyValue(atom)
		return c.from.revalued(atom, key, written), true
	}), true
}

func (a *Analyzer) takesValue(callable types.Type) bool {
	callable, known := a.knownSignature(callable)
	return known && (callable.Len() == 0 || !callable.At(0).ByRef())
}

func (a *Analyzer) takesReference(callable types.Type) bool {
	callable, known := a.knownSignature(callable)
	return known && callable.Len() > 0 && callable.At(0).ByRef()
}

func (a *Analyzer) knownSignature(callable types.Type) (types.Type, bool) {
	if callable.Kind() != types.KindCallable {
		callable, _ = a.namedCallable(callable)
	}
	return callable, !callable.IsNil() && callable.HasSignature()
}

func (w *ownWalk) onlyReads(class codex.Class) bool {
	for len(w.pending) > 0 {
		call := w.pending[len(w.pending)-1]
		w.pending = w.pending[:len(w.pending)-1]
		m := call.look.Member()
		if m.Body()&codex.OnlyReads == 0 || !call.exact && !runsExactly(declared{member: m, class: class}) {
			return false
		}
		if w.visited[m] == w.walk {
			continue
		}
		w.visited[m] = w.walk
		for name := range m.Calls() {
			called, ok := class.Method(name)
			if !ok {
				return false
			}
			w.pending = append(w.pending, ownCall{look: called, exact: call.exact})
		}
	}
	return true
}

func (a *Analyzer) orNext(sent types.Type) types.Type {
	if a.strict&StrictBuiltins == 0 || isUnknown(sent) {
		return sent
	}
	return a.arena.Union(sent, a.arena.Null())
}
