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
	methodSuspend  = "suspend"
	methodResume   = "resume"
)

// fiberSwitches are the methods, all of Fiber, in which other code runs until one is called there.
var fiberSwitches = [...]string{methodStart, methodResume, methodThrow, methodSuspend}

func (a *Analyzer) codeRan(d declared, args []argument, s *scope) {
	if a.asksForeign(s) && (a.fn.lentForGood && !a.keepsState(d, args) || a.runsForeign(d, args)) {
		a.foreignRan(s)
	}
	switch {
	case a.strict&StrictAliases == 0:
		if s.holdsKept() && !a.keepsState(d, args) {
			a.membersWritten(s)
		}
		if len(a.fn.globals) > 0 && a.followsResources() && !a.keepsState(d, args) {
			a.handlesReplaced(a.fn.globals, s)
		}
		if d.ok && s.holdsStatics() {
			a.staticsForgotten(a.staticsWritten(d), s)
		}
		a.heldTouched(d, args, s)
	case !a.keepsState(d, args) && !a.runsNothingElse(d, s):
		a.stateWrittenOutside(s)
	case s.holdsKept() && a.cb.Builtin(d.member.File()):
		if pure, _ := a.purityOf(d.member, d.class); !pure && !a.computesAlone(d.member, args) {
			a.keptWritten(s)
		}
	}
}

// fiberSwitched lets the code change what it can reach that runs before a fiber comes back.
func (a *Analyzer) fiberSwitched(d declared, s *scope) {
	if !d.ok || d.kind == FunctionCall || !strings.EqualFold(d.class.Name(), classFiber) ||
		!slices.ContainsFunc(fiberSwitches[:], func(method string) bool { return strings.EqualFold(d.member.Name(), method) }) {
		return
	}
	a.anyCodeReached(s)
	a.outsideCalled(a.arena.Mixed(types.MixedAny), s)
}

// anythingRan lets code outside of the function change what it can reach: the variables it
// may refer to and, with StrictAliases, the properties.
func (a *Analyzer) anythingRan(s *scope) {
	a.foreignRan(s)
	a.stateWrittenOutside(s)
}

// stateWrittenOutside forgets, with StrictAliases, the properties and the captured variables
// that code outside of the function can write.
func (a *Analyzer) stateWrittenOutside(s *scope) {
	if a.strict&StrictAliases == 0 {
		return
	}
	a.reachableWritten(s)
	a.keptWritten(s)
}

// reachableWritten forgets the properties that code outside of the function can
// write.
func (a *Analyzer) reachableWritten(s *scope) {
	if a.strict&StrictAliases == 0 {
		return
	}
	a.keepsLasting(s, func() { a.forgetMembers(s, []string{token.TextNone}, a.reachable(s)) })
}

// reachableWrittenBefore forgets the properties that code outside of a lambda can write before
// it runs, of those that the body can read.
func (a *Analyzer) reachableWrittenBefore(s *scope, b *bodyNames) {
	if a.strict&StrictAliases == 0 {
		return
	}
	castShape := func(name string) bool {
		at := s.find(name)
		return at >= 0 && holdsCastShape(s.vars.at(at).valued)
	}
	if !s.vars.manyPaths() || s.references.live() > 0 || b.anyMembers() || slices.ContainsFunc(b.whole, s.vars.anyReading) || slices.ContainsFunc(b.variables, castShape) {
		a.reachableWritten(s)
		return
	}
	reachable := a.reachable(s)
	forgotten := func(root, rest string) bool {
		property, _, named := nextProperty(rest)
		return (!named || among(b.properties, property)) && reachable(root, rest)
	}
	for _, property := range b.properties {
		s.dropAliasesOfMember(property, forgotten)
	}
	a.forgetMembers(s, b.properties, forgotten)
}

// dropAliasesOfMember drops the links to the members of a name that forgotten tells of, also
// where nothing else is known of the object that has it.
func (s *scope) dropAliasesOfMember(property string, forgotten func(root, rest string) bool) {
	for _, at := range s.vars.readingMember(property) {
		side, other, _ := aliasSides(s.vars.at(int(at)).name)
		for _, path := range [...]string{side, other} {
			if root, rest := splitLabel(path); readsMember(rest) && forgotten(root, rest) {
				s.vars.remove(int(at))
				break
			}
		}
	}
}

// reachable tells of the members of a scope whether code outside of the function can write them.
func (a *Analyzer) reachable(s *scope) func(root, rest string) bool {
	own := ownUse{unknown: true}
	if a.fn.inClass {
		own = a.outsideWrites()
	}
	return func(root, rest string) bool { return !a.staysPut(root, rest, own, s) }
}

// forgetMembers forgets the members that forgotten tells of. Those are among what reads the
// properties and what methods gave, or may be any for a property without a name.
func (a *Analyzer) forgetMembers(s *scope, properties []string, forgotten func(root, rest string) bool) {
	reached := slices.ContainsFunc(properties, func(property string) bool { return s.mayReach(property, forgotten) })
	member := func(path string) bool {
		if !readsMember(path) {
			return false
		}
		root, rest := splitLabel(path)
		return readsMember(rest) && !guardsMethodOf(rest) && forgotten(root, rest)
	}
	kept := s.valuesFollowed()
	if reached {
		for _, property := range properties {
			s.objectsWritten(property, forgotten)
			s.dropLinksReadingMember(property, member)
		}
		s.forgetRelated(member)
	}
	s.forgetStatics()
	if reached {
		s.propertiesWritten(func(path string) bool { return readsStatic(path) || member(path) })
	}
	s.followAgain(kept)
}

func (s *scope) objectsWritten(property string, forgotten func(root, rest string) bool) {
	var rootBuf [aliasBuffer]string
	roots := rootBuf[:0]
	for _, at := range s.vars.readingMember(property) {
		if root, rest := splitLabel(s.vars.at(int(at)).name); readsMember(rest) && !slices.Contains(roots, root) && forgotten(root, rest) {
			roots = append(roots, root)
		}
	}
	for _, root := range roots {
		s.writeObject(root, property, func(rest string) bool { return readsMember(rest) && forgotten(root, rest) }, valued{})
	}
}

// mayReach tells whether a path or a reference may read a member with this name, or any for
// no name, whose place reached tells of, or one that says nothing of its place.
func (s *scope) mayReach(member string, reached func(root, rest string) bool) bool {
	if !s.vars.manyPaths() && s.references.live() <= scannedPaths {
		return true
	}
	names := s.vars.names
	names.index()
	if len(names.untold) > 0 || len(names.statics) > 0 && s.references.live() > 0 {
		return true
	}
	if member == token.TextNone {
		return len(names.members.entries) > 0
	}
	places := names.members.of(names.properties.find(member))
	if int(places.size) > s.vars.count(pathVariable)+s.references.live() {
		return true
	}
	may := false
	names.members.each(places, func(place int) {
		s.vars.pool.visited++
		may = may || reached(splitLabel(names.places.names[place]))
	})
	return may
}

func readsMember(rest string) bool { return strings.Contains(rest, pathSeparator) }

// staysPut tells whether no code that runs elsewhere can change what the path
// holds: each property on it is readonly, or private and written by no method
// that can be reached.
func (a *Analyzer) staysPut(root, rest string, own ownUse, s *scope) bool {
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
		if !a.readonlyProperty(object, name) && (root != token.TextThis || own.unknown || own.writes(name) || !a.preservable(name, true)) {
			return false
		}
		if readsMember(tail) {
			object = a.propertyOfEach(object, name)
		}
		root, rest = token.TextNone, tail
	}
	return !readsMember(rest)
}

func (a *Analyzer) readonlyProperty(object types.Type, name string) bool {
	readonly := true
	return a.eachProperty(object, name, func(look codex.Lookup) { readonly = readonly && readonlyMember(look) }) && readonly
}

// propertyOfEach gives what the property may hold on any of the objects, or nothing where
// one of them has none that is known.
func (a *Analyzer) propertyOfEach(object types.Type, name string) (held types.Type) {
	if !a.eachProperty(object, name, func(look codex.Lookup) { held = a.unionOf(held, a.expand(a.memberType(look))) }) {
		return types.Type{}
	}
	return held
}

// eachProperty visits the property of each of the objects until one has none that is known.
func (a *Analyzer) eachProperty(object types.Type, name string, visit func(codex.Lookup)) (known bool) {
	object = a.without(object, types.KindNull)
	if object.IsNil() || object.Kind() == types.KindNever {
		return false
	}
	for atom := range object.Atoms() {
		if atom.Kind() != types.KindNamed {
			return false
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			return false
		}
		look, ok := a.reachedOn(k, name, codex.Class.Property).Property(name)
		if !ok {
			return false
		}
		visit(look)
	}
	return true
}

// aliasesWritten forgets the written property of every other object that may be
// the one it is written on, and what methods gave, which may have read it. Without
// StrictAliases it only doubts the property where not all names of an object are known.
func (a *Analyzer) aliasesWritten(target ast.Expr, s *scope) {
	if a.strict&StrictAliases == 0 {
		root := itemRoot(target)
		if root.Kind() == ast.KindStaticPropertyFetch || root.Kind() == ast.KindPropertyFetch {
			a.membersWritten(s)
		}
		if p, ok := ast.As[ast.PropertyFetch](root); ok {
			property, _ := codex.PropertyName(p, a.src.Text)
			a.untracedWritten(a.writtenOn(p, s), property, s)
		}
		return
	}
	if target.Kind() == ast.KindArrayDimFetch {
		a.keptWritten(s)
	}
	for target.Kind() == ast.KindArrayDimFetch {
		target = ast.Narrow[ast.ArrayDimFetch](target).Array()
	}
	p, ok := ast.As[ast.PropertyFetch](target)
	if ok || target.Kind() == ast.KindStaticPropertyFetch {
		a.keptWritten(s)
	}
	if !ok {
		return
	}
	written := a.reachedByWrite(a.writtenOn(p, s), s)
	written.anywhere = true
	property, _ := codex.MemberName(p.Name(), a.src.Text)
	a.forgetMembers(s, []string{property}, func(root, rest string) bool {
		return strings.Contains(rest, token.TextLeftParen) || a.readsWritten(&written, root+rest, len(root), s)
	})
	s.popAliasClass(written.known)
}

// untracedWritten doubts the written property of the objects that may be the one it is
// written on because not all names of one of the two are known. A property whose name is
// computed, for which property is none but not what is spelled, is doubted by its other names on the same object too.
func (a *Analyzer) untracedWritten(w aliasWrite, property string, s *scope) {
	fromUntraced := a.untraced(w.object, s)
	s.vars.names.untraced = s.vars.names.untraced || fromUntraced
	computed := property == token.TextNone && w.spelled != token.TextNone
	if !s.vars.names.untraced && !computed || !s.vars.undoubtedReader(property) {
		return
	}
	written := a.reachedByWrite(w, s)
	written.untraced, written.computed = fromUntraced, computed
	var referred []string
	s.vars.undoubtedReading(property, func(at int, v *variable) {
		if root, rest := splitLabel(v.name); !strings.Contains(rest, token.TextLeftParen) && a.readsWritten(&written, v.name, len(root), s) {
			s.vars.doubt(at)
			a.flow.doubts = true
			if s.references.live() > 0 {
				referred = append(referred, v.name)
			}
		}
	})
	s.popAliasClass(written.known)
	for _, path := range referred {
		s.doubt(path)
	}
}

// untracedReceiverWritten doubts what a method writes on its receiver on the other objects
// that may be the receiver.
func (a *Analyzer) untracedReceiverWritten(object ast.Expr, properties propertySet, s *scope) {
	if !a.tracesNot(object) {
		return
	}
	for property := range properties.all() {
		a.untracedWritten(aliasWrite{object: object, spelled: property, names: a.arena.StringLit(property)}, property, s)
	}
}

// tracesNot tells whether other names of an object are doubted that a method is called on.
func (a *Analyzer) tracesNot(object ast.Expr) bool {
	if a.strict&StrictAliases != 0 {
		return false
	}
	_, ok := a.stateKey(object)
	return ok || object.Kind() == ast.KindArrayDimFetch
}

func (a *Analyzer) untraced(object ast.Expr, s *scope) bool {
	key, ok := a.stateKey(object)
	return ok && s.untraced(key) || !ok && object.Kind() == ast.KindArrayDimFetch
}

// untraced tells whether a key names an object that may have other names than those known:
// it was read from an array or from beneath itself, or the key passes one object twice.
func (s *scope) untraced(key string) bool {
	if !s.readUntraced(key) {
		return s.passesTwice(key)
	}
	named := s.pushAliasesOf(key)
	defer s.popAliasClass(named)
	return !slices.ContainsFunc(named, func(o aliasedObject) bool { return o.certain && !s.readUntraced(o.key) })
}

func (s *scope) readUntraced(key string) bool {
	_, _, item := splitItem(key)
	return item || s.holdsBinding(key, boundByForeach) || s.holdsBinding(key, boundUntraced)
}

// passesTwice tells whether two objects on the way to what a key names are the same.
func (s *scope) passesTwice(key string) bool {
	if s.vars.count(markedVariable) == 0 || strings.Count(key, pathSeparator) < passingTwice {
		return false
	}
	for inner, _, ok := splitPropertyPath(key); ok; inner, _, ok = splitPropertyPath(inner) {
		named := s.pushAliasesOf(inner)
		twice := slices.ContainsFunc(named, func(o aliasedObject) bool { return o.key != inner && readsThrough(inner, o.key) })
		s.popAliasClass(named)
		if twice {
			return true
		}
	}
	return false
}

// noteUntraced notes that a path is held that reads an object with names not known.
func (s *scope) noteUntraced(path string) {
	if s.vars.names.untraced {
		return
	}
	object, _, ok := splitPropertyPath(path)
	s.vars.names.untraced = ok && s.untraced(object)
}

// aliasWrite is a write to a property that may have any of some names, or any name
// at all where none are known.
type aliasWrite struct {
	object  ast.Expr
	spelled string
	names   types.Type
}

func (a *Analyzer) writtenOn(p ast.PropertyFetch, s *scope) aliasWrite {
	w := aliasWrite{object: p.Object(), spelled: p.Name().Span().Text(a.src.Text)}
	if p.Name().Kind() == ast.KindLiteral {
		w.spelled = string(a.appendProperty(nil, p))
	}
	a.quiet++
	w.names = a.writtenNames(p.Name(), s)
	a.quiet--
	return w
}

// reachedWrite tells which paths read a property that is written, on an object that may be the
// written one.
type reachedWrite struct {
	aliasWrite
	on types.Type
	// known are the names of the object that is written on.
	known []aliasedObject
	// anywhere is where each object of the same class may be the one, untraced where not all names
	// of the written one are known, and computed where the property is any of the known object.
	anywhere, untraced, computed bool
}

func (a *Analyzer) reachedByWrite(w aliasWrite, s *scope) reachedWrite {
	r := reachedWrite{aliasWrite: w, on: a.quietlyApart(w.object, s).typ}
	if key, ok := a.stateKey(w.object); ok {
		r.known = s.pushAliasesOf(key)
	}
	return r
}

func (r *reachedWrite) mayBe(holder string, s *scope) bool {
	return r.anywhere || r.untraced || s.untraced(holder) ||
		r.computed && slices.ContainsFunc(r.known, func(o aliasedObject) bool { return o.key == holder })
}

// readsWritten is of a path whose root, the name that it starts with, ends at a place.
func (a *Analyzer) readsWritten(r *reachedWrite, path string, root int, s *scope) bool {
	for at := root; at < len(path); {
		i := strings.Index(path[at:], pathSeparator)
		if i < 0 {
			return false
		}
		holder := path[:at+i]
		at += i + len(pathSeparator)
		label := propertyLabel(path[at:])
		at += len(label)
		if !a.mayNameSame(label, r.names, s) ||
			label == r.spelled && slices.ContainsFunc(r.known, func(o aliasedObject) bool { return o.certain && o.key == holder }) {
			continue
		}
		if held, ok := s.get(holder); r.mayBe(holder, s) && (!ok || a.mayBeSame(held.typ, r.on)) {
			return true
		}
	}
	return false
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

func (a *Analyzer) mayNameSame(label string, names types.Type, s *scope) bool {
	if names.IsNil() {
		return true
	}
	variable, dynamic := strings.CutPrefix(label, token.TextVariablePrefix)
	if !dynamic {
		return a.anyOf(names, func(name types.Type) bool { return a.namesMember(label, name.Literal()) })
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
	return l.IsNil() || r.IsNil() || !a.check.Disjoint(l, r)
}

// computesAlone tells whether a builtin function runs nothing but lambdas that write nothing, call
// nothing and take no reference. A pure one may still write what an array it copied refers to, and
// whatever makes PHP call a method of an object may write anything.
func (a *Analyzer) computesAlone(m codex.Member, args []argument) bool {
	if !a.meetsConditions(m, args) {
		return false
	}
	for i, arg := range args {
		p, ok := memberParam(m, i, arg.name)
		if !ok || p.Doc()&codex.PureUnlessCallableIsImpure == 0 {
			continue
		}
		if a.anyOf(a.returnOfAny(a.arena.Import(p.Type())), stringLike) || !a.onlyComputes(arg.value) {
			return false
		}
	}
	return true
}

func (a *Analyzer) onlyComputes(lambda ast.Expr) bool {
	var (
		params  ast.Nodes[ast.Param]
		returns ast.Type
		body    ast.Node
	)
	switch lambda.Kind() {
	case ast.KindArrowFunction:
		arrow := ast.Narrow[ast.ArrowFunction](lambda)
		params, returns, body = arrow.Params(), arrow.ReturnType(), arrow.Body().Node()
	case ast.KindClosure:
		closure := ast.Narrow[ast.Closure](lambda)
		params, returns, body = closure.Params(), closure.ReturnType(), closure.Body().Node()
	default:
		return false
	}
	for _, p := range params.All() {
		if a.convertsTo(p.Type()) || !p.Default().IsNil() && !computes(p.Default().Node()) {
			return false
		}
	}
	return !a.convertsTo(returns) && computes(body)
}

// convertsTo tells whether PHP may call code to make a value fit a native type: __toString() for
// a string, and the autoloader to see whether a value is callable.
func (a *Analyzer) convertsTo(native ast.Type) bool {
	converts := false
	if !native.IsNil() {
		ast.Walk(native.Node(), func(n ast.Node) bool {
			if n.Kind() == ast.KindNamedType {
				name := n.Span().Text(a.src.Text)
				converts = converts || strings.EqualFold(name, token.TextString) || strings.EqualFold(name, token.TextCallable)
			}
			return !converts
		})
	}
	return converts
}

func computes(code ast.Node) bool {
	plain := true
	ast.Walk(code, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindBlock, ast.KindReturn, ast.KindVariable, ast.KindLiteral, ast.KindArray, ast.KindTernary:
		case ast.KindBinary:
			op := ast.Narrow[ast.Binary](n).Op()
			plain = plain && op != token.Pipe && !codex.AsksOperands(op)
		case ast.KindArrayItem:
			item := ast.Narrow[ast.ArrayItem](n)
			plain = plain && !item.ByRef() && !item.Unpack()
		default:
			plain = false
		}
		return plain
	})
	return plain
}

// runsNothingElse tells whether what is made runs no code of its class. It is only asked for
// where little is known, as all that is known stays known after it.
func (a *Analyzer) runsNothingElse(d declared, s *scope) bool {
	return s.references.live() == 0 && !s.vars.manyPaths() && !d.ok && a.makesPlainly(d)
}

// keepsState tells whether a call can change nothing but its arguments. What a body
// writes only to throw counts where the exception can be caught.
func (a *Analyzer) keepsState(d declared, args []argument) bool {
	if !d.ok || a.standsForOthers(d) {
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
		return m.Body(a).Flags()&codex.OnlyReads != 0 && a.keepsThrown(m.Body(a).Flags())
	}
	if a.plainlyReads(d) {
		return true
	}
	exact := d.receiver.Instance()
	if !exact && !runsExactly(declared{member: m, class: d.class}) {
		return false
	}
	use := a.methodUses.found[a.useOf(d.class, d.look, useAsk{kind: onlyReading})]
	return !use.unknown && (exact || !use.escapes) && a.keepsThrown(use.bodies)
}

func (a *Analyzer) keepsThrown(bodies codex.BodyFlags) bool {
	return bodies&codex.WritesToThrow == 0 || bodies&codex.Catches == 0 && !a.catching()
}

// namesPureCallback tells whether a string names a function that is pure whatever it is
// given, unlike call_user_func().
func (a *Analyzer) namesPureCallback(t types.Type) bool {
	if !a.namesPureFunction(t, nil) {
		return false
	}
	fn, _ := a.functionSeen(t.Literal())
	return !conditional(fn)
}

// namedRan lets the functions that a callable names, and what they convert, change what they
// can reach.
func (a *Analyzer) namedRan(callable types.Type, args []argument, at ast.Span, s *scope) {
	for atom := range callable.Atoms() {
		if fn, ok := a.functionBehind(atom); ok {
			d := declared{member: fn, name: fn.Name(), kind: FunctionCall, ok: true}
			a.convertedRuns(d, args, at)
			a.codeRan(d, args, s)
		}
	}
}

// functionBehind gives the function that a callable stands for, by its name or as strval(...).
func (a *Analyzer) functionBehind(callable types.Type) (codex.Member, bool) {
	if a.functionName(callable) {
		return a.functionSeen(callable.Literal())
	}
	return a.originFunction(callable)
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
				return isNull(atom) || pureCallable(atom) || a.namesPureCallback(atom)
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
	if left, known := c.from.leftBy(c.args[iterationCallArg], c.scope); known {
		written = left
	}
	if c.Callee.Name == functionArrayWalkRecursive {
		return c.from.withLeaves(c.Args[arg], written, 0), true
	}
	return c.from.eachArray(c.Args[arg], func(_ types.Type) types.Type { return written }), true
}

func (a *Analyzer) withLeaves(arrays, leaf types.Type, depth int) types.Type {
	return a.eachArray(arrays, func(value types.Type) types.Type {
		if depth == deepestLeaves || isUnknown(value) {
			return a.arena.Mixed(types.MixedAny)
		}
		written := a.arena.Never()
		for atom := range value.Atoms() {
			if isArray(atom) {
				written = a.arena.Union(written, a.withLeaves(atom, leaf, depth+1))
			} else {
				written = a.arena.Union(written, leaf)
			}
		}
		return written
	})
}

func (a *Analyzer) eachArray(t types.Type, revalue func(value types.Type) types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if !isArray(atom) {
			return atom, true
		}
		key, _ := a.keyValue(atom)
		return a.revalued(atom, key, revalue), true
	})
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

func (a *Analyzer) orNext(sent types.Type) types.Type {
	if a.strict&StrictBuiltins == 0 || isUnknown(sent) {
		return sent
	}
	return a.arena.Union(sent, a.arena.Null())
}
