package analyzer

import (
	"iter"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// arrayFunctions is what the names of the builtins start with that only move items around:
// those that convert or compare them are known by name.
const arrayFunctions = "array_"

func everyVariable(string) bool { return true }

// notesReleased notes the destructors that may run when a body lets go of what it held: of
// its variables, and of what it made and was given by calls. It tells whether PHP's own types
// leave it open that others do.
// The scope at its end may hold more than its own variables.
func (a *Analyzer) notesReleased(body ast.Node, scopes int, s *scope, own func(name string) bool) (unproven bool) {
	if !a.traces() {
		return false
	}
	if a.destructed().none() {
		return false
	}
	defer a.leavesUse(a.entersUse(body.ID()))
	defer a.rec.leavesBody(scopes)
	released := releasedValues{a: a, body: body.ID(), kind: UseRelease, asked: releaseNoted, seen: a.rec.released[:0]}
	defer func() { a.rec.released = released.seen }()
	for _, v := range s.vars.all() {
		if !v.path && v.name != token.TextThis && own(v.name) {
			released.variable(v.name, v.typ)
		}
	}
	this := a.rec.name(token.TextThis)
	for own := range a.rec.ownScopes(scopes) {
		for _, scope := range own {
			for _, e := range a.rec.vars[scope.vars.first:scope.vars.last] {
				if e.name() != this {
					released.recordedVariable(e)
				}
			}
		}
	}
	given := body.ID()
	ast.WalkOwnCode(body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindThrow:
			given = ast.Narrow[ast.Throw](n).Operand().ID()
		case ast.KindReturn:
			given = ast.Narrow[ast.Return](n).Value().ID()
		}
		switch n.Kind() {
		case ast.KindAssign, ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
			if n.ID() != given {
				released.result(n)
			}
		case ast.KindInclude:
			if a.rec.noted(n.ID(), includedObjects) {
				released.add(types.Type{})
			}
		case ast.KindEval:
			released.add(types.Type{})
		}
		return n.Kind() != ast.KindClosure && n.Kind() != ast.KindArrowFunction && n.Kind() != ast.KindFunctionDecl
	})
	for _, why := range released.unknown {
		a.noteUnknown(UseRelease, why)
	}
	return released.unproven
}

// ownScopes gives the scopes that were recorded in a body, without those of the bodies in it,
// which are taken together with its own from then on.
func (in *recorder) ownScopes(from int) iter.Seq[[]statementScope] {
	within := in.bodies[in.bodiesBefore(from):]
	return func(yield func([]statementScope) bool) {
		at := from
		for _, body := range within {
			if !yield(in.scopes[at:body.first]) {
				return
			}
			at = body.last
		}
		yield(in.scopes[at:])
	}
}

// leavesBody notes that the scopes from one on belong to bodies that end here.
func (in *recorder) leavesBody(from int) {
	in.bodies = append(in.bodies[:in.bodiesBefore(from)], scopeRange{first: from, last: len(in.scopes)})
}

func (in *recorder) bodiesBefore(from int) int {
	before := len(in.bodies)
	for before > 0 && in.bodies[before-1].first >= from {
		before--
	}
	return before
}

type scopeRange struct{ first, last int }

func (in *recorder) noted(n ast.NodeID, kind UseKind) bool {
	return slices.ContainsFunc(in.sites, func(r resolution) bool { return r.site.node == n && r.kind == kind })
}

// destructedClasses are the classes of the project that have a destructor, by the name of
// each class that an object of them is of too. Releases holds what letsGo found, by the
// releasedObject. An analyzer that notes what it asks the codebase for has its own for each
// file, as what it finds rests on that.
type destructedClasses struct {
	of         map[string][]string
	all, known bool
	releases   *sync.Map
}

func (d destructedClasses) none() bool { return len(d.of) == 0 && d.all }

// destructedKey is what of a configuration tells the types of properties.
type destructedKey struct {
	strict   Strictness
	features Feature
}

// destructed gives what lasts until a declaration changes.
func (a *Analyzer) destructed() destructedClasses {
	if !a.rec.destructed.known {
		a.rec.destructed = a.cb.Derived(destructedKey{a.strict, a.features}, func(cb *codex.Codebase) any {
			classes, all := cb.Having(token.TextDestructor)
			return destructedClasses{of: byAncestor(classes), all: all, known: true, releases: &sync.Map{}}
		}).(destructedClasses)
		if a.cb.Kept() != nil {
			a.rec.destructed.releases = &sync.Map{}
		}
	}
	return a.rec.destructed
}

func byAncestor(classes []codex.Class) map[string][]string {
	of := map[string][]string{}
	for _, k := range classes {
		of[k.Name()] = append(of[k.Name()], k.Name())
		for ancestor := range k.Ancestors() {
			of[ancestor.Name()] = append(of[ancestor.Name()], k.Name())
		}
	}
	return of
}

func (a *Analyzer) recordedScopes() int {
	if !a.traces() {
		return 0
	}
	return len(a.rec.scopes)
}

// releaseAsked is what is asked of the destructors that run when values are let go.
type releaseAsked uint8

const (
	// releaseNoted notes which they are.
	releaseNoted releaseAsked = 1 << iota
	// releaseWrites follows what those of the values themselves write.
	releaseWrites
	// releaseWritesWithin follows what those of the objects write that the values hold.
	releaseWritesWithin
)

// releasedValues follows the destructors that run when values are let go. Unknown tells that
// there may be others than those noted, and unproven that PHP's own types do not show that
// there are none.
type releasedValues struct {
	a        *Analyzer
	body     ast.NodeID
	kind     UseKind
	asked    releaseAsked
	seen     []types.ID
	unknown  []doubt
	unproven bool
}

// doubts takes why there may be destructors that are not noted.
func (r *releasedValues) doubts(why doubt) {
	r.unproven = true
	if !slices.Contains(r.unknown, why) {
		r.unknown = append(r.unknown, why)
	}
}

// heldDestroyed follows what the destructors write of the objects that one of the class may hold.
func (a *Analyzer) heldDestroyed(k codex.Class) {
	within := a.destructibleWithin(k)
	for _, held := range a.foreign.destructors[within.from:within.to] {
		look, _ := held.Method(token.TextDestructor)
		a.writesOnObject(declaredOn(a.arena.Named(held.Name(), types.Exact), held, look))
	}
}

func (r *releasedValues) addRecorded(id types.ID) {
	if id != 0 && !slices.Contains(r.seen, id) {
		r.seen = append(r.seen, id)
		r.add(r.a.arena.Import(r.a.rec.arena.Type(id)))
	}
}

// variable leaves it to closuresHeld what the closures hold that a variable of the body is.
func (r *releasedValues) variable(name string, held types.Type) {
	if !held.IsNil() && r.a.anyOf(held, isClosure) {
		r.closuresIn(name)
		if held = r.a.filter(held, isNoClosure); held.Kind() == types.KindNever {
			return
		}
	}
	r.add(held)
}

func (r *releasedValues) recordedVariable(e scopeEntry) {
	if e.typ == 0 || slices.Contains(r.seen, e.typ) {
		return
	}
	if held := r.a.rec.arena.Type(e.typ); r.a.anyOf(held, isClosure) {
		r.variable(r.a.rec.nameAt(e.name()), r.a.arena.Import(held))
		return
	}
	r.addRecorded(e.typ)
}

func (r *releasedValues) closuresIn(variable string) {
	r.unproven = true
	r.a.rec.sites = append(r.a.rec.sites, resolution{site: r.a.useSite, callee: Callee{Name: variable}, kind: releasedClosures, from: r.body})
}

// result takes what a node gives. A closure that it assigns is made by another node.
func (r *releasedValues) result(n ast.Node) {
	id := r.a.rec.nodes[n.ID()].typ
	if id == 0 {
		return
	}
	held := r.a.rec.arena.Type(id)
	if (n.Kind() == ast.KindAssign || ast.ArgsOf(n).CreatesClosure()) && r.a.anyOf(held, isClosure) {
		if others := r.a.filter(r.a.arena.Import(held), isNoClosure); others.Kind() != types.KindNever {
			r.add(others)
		}
		return
	}
	r.addRecorded(id)
}

func (r *releasedValues) add(held types.Type) {
	if !held.IsNil() && r.a.holdsNoObject(held) {
		return
	}
	for depth := 0; depth <= deepestLeaves; depth++ {
		r.a.eachObject(held, r.object)
		if held.IsNil() {
			break
		}
		for atom := range held.Atoms() {
			if r.a.unnamedObject(atom) {
				r.doubts(r.a.doubtOf(atom, token.TextDestructor))
			}
		}
		if !r.a.anyOf(held, isArray) {
			return
		}
		held = r.a.itemTypes(held)
	}
	r.doubts(doubt{why: UnknownValue, method: token.TextDestructor})
}

// closuresHeld tells whether all closures that a variable of a body is given are made in the
// code of its file, and hold nothing but what the variables around them do.
func (r Result) closuresHeld(body ast.NodeID, variable string) bool {
	o := newOriginSearch(r)
	owners := o.owners(r.inspection.tree.Node(body))
	owner := owners[len(owners)-1]
	f := o.flow(owner)
	given := owner.Kind() == ast.KindArrowFunction
	for _, set := range f.log {
		if set.by == unnamedWrite {
			return false
		}
		if set.name != variable {
			continue
		}
		given = true
		origins, all := o.origins(set.by)
		if !all || f.open[variable] || slices.ContainsFunc(origins, r.mayHold) {
			return false
		}
	}
	return given
}

// mayHold tells whether a node may give a closure that holds what no variable around it does.
func (r Result) mayHold(n ast.NodeID) bool {
	switch node := r.inspection.tree.Node(n); {
	case node.Kind() == ast.KindClosure:
		closure := ast.Narrow[ast.Closure](node)
		for _, use := range closure.Uses().All() {
			if use.ByRef() {
				return true
			}
		}
		return keepsStatics(closure.Body().Node())
	case node.Kind() == ast.KindArrowFunction, r.inspection.makesCallable(n):
		return false
	}
	t := r.TypeOf(n)
	return t.IsNil() || slices.ContainsFunc(slices.Collect(t.Atoms()), func(atom types.Type) bool { return !cannotHoldObject(atom) })
}

func keepsStatics(body ast.Node) (keeps bool) {
	ast.WalkOwnCode(body, func(n ast.Node) bool {
		keeps = keeps || n.Kind() == ast.KindStatic
		return !keeps
	})
	return keeps
}

func (r *releasedValues) object(receiver types.Type, k codex.Class) {
	if r.asked&releaseWrites != 0 {
		written := r.a.reachedOn(k, token.TextDestructor, codex.Class.Method)
		if look, ok := written.Method(token.TextDestructor); ok {
			r.a.writesOnObject(declaredOn(receiver, written, look))
		}
	}
	if r.asked&releaseWritesWithin != 0 {
		r.a.heldDestroyed(k)
	}
	if r.asked&releaseNoted == 0 {
		return
	}
	let := r.a.letsGo(receiver, k)
	for _, class := range let.classes {
		if look, ok := class.Method(token.TextDestructor); ok {
			r.a.noteUse(r.kind, class.Name(), look.Name())
			r.a.noteLeavingFrom(r.a.inheritedThrows(look), calleeOn(class, look))
		}
	}
	r.unproven = r.unproven || let.unproven
	if let.unknown != token.TextNone {
		r.doubts(doubt{why: UnknownHeld, class: let.unknown, method: token.TextDestructor})
	}
}

// mayHoldObjects tells whether PHP's own types let an object of a class hold others.
func (a *Analyzer) mayHoldObjects(k codex.Class) bool {
	if a.inheritsUnknown(k) || a.cb.Builtin(k.Decl().File()) {
		return true
	}
	for look := range k.Members() {
		if m := look.Member(); m.Kind() == symbols.Property && m.Flags()&symbols.Static == 0 && !a.holdsNoObject(look.Native(a.arena)) {
			return true
		}
	}
	return false
}

// releasedObject is an object of a class, or of that or any subclass.
type releasedObject struct {
	class   string
	exactly bool
}

// releasedClasses are the classes of the project with a destructor of which an object may be
// let go together with another one. Unknown is the first that may hold any other.
type releasedClasses struct {
	classes  []codex.Class
	unknown  string
	unproven bool
}

// isProjectInterface tells whether an object of an interface is one of the subclasses that
// the codebase lists, as far as it knows them all, and has nothing else of its own.
func (a *Analyzer) isProjectInterface(k codex.Class) bool {
	return k.Decl().Kind() == symbols.Interface && !a.cb.Builtin(k.Decl().File()) && !a.inheritsUnknown(k)
}

func (a *Analyzer) letsGo(receiver types.Type, k codex.Class) releasedClasses {
	of := releasedObject{class: k.Name(), exactly: receiver.Instance()}
	destructed := a.destructed()
	if let, known := destructed.releases.Load(of); known {
		return let.(releasedClasses)
	}
	var let releasedClasses
	walk := heldClasses{a: a, seen: []codex.Class{k}}
	for at := 0; at < len(walk.seen) && let.unknown == token.TextNone; at++ {
		held := walk.seen[at]
		exactly := at == 0 && of.exactly
		for _, name := range destructed.of[held.Name()] {
			class, ok := a.cb.Class(name)
			if ok && (!exactly || name == held.Name()) && !slices.Contains(let.classes, class) {
				let.classes = append(let.classes, class)
			}
		}
		if !a.isProjectInterface(held) && walk.holdsUnnamed(held) || !exactly && walk.addsSubclasses(held) {
			let.unknown = held.Name()
		}
	}
	let.unproven = let.unknown != token.TextNone || !of.exactly && !a.cb.Final(k.Name()) || a.mayHoldObjects(k)
	destructed.releases.Store(of, let)
	return let
}

// notesAsked notes that a builtin may ask an object it is given for more than what the
// known conversions call.
func (a *Analyzer) notesAsked(d declared, args []argument) {
	if !a.traces() || !d.ok || !a.cb.Builtin(d.member.File()) {
		return
	}
	name := d.member.Name()
	if d.kind == FunctionCall {
		if name == functionUnserialize {
			a.noteUnknown(UseImplicitCall, doubt{why: UnknownName, method: token.TextUnserializeMethod})
			return
		}
		if thrown, ok := builtins.ThrownBy(name); ok && thrown.RunsNone {
			return
		}
		if _, converts := convertingFunctions[name]; converts || convertsItems(name) || strings.HasPrefix(name, arrayFunctions) || a.testsType(d.member) {
			return
		}
	}
	if pure, _ := a.purityOf(d.member, d.class); pure {
		return
	}
	for i, arg := range args {
		if p, ok := memberParam(d.member, i, arg.name); ok && a.takesCallable(p) {
			continue
		}
		if a.runsUnasked(arg.typ) {
			if !a.noteUnnamed(UseImplicitCall, arg.typ, token.TextNone) {
				a.noteUnknown(UseImplicitCall, doubt{why: UnknownHeld})
			}
			return
		}
	}
}
