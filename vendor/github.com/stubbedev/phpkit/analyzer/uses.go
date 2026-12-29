package analyzer

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// UseKind tells what code does with the member or function that a Use names.
type UseKind uint8

const (
	// UseCall is a call that the code writes, by name or through a callable value.
	UseCall UseKind = iota
	// UseImplicitCall is a call that PHP makes without the code writing it: of a
	// method such as __toString(), __get(), offsetGet() or getIterator(), of a
	// property hook, of a callable that a builtin function is given to call, or of the
	// destructor of what is overwritten or unset.
	UseImplicitCall
	// UseCallable makes or hands on a callable, which may be called later.
	UseCallable
	// UseRead, UseWrite, UseTest and UseUnset are of a property: its value is read,
	// it is assigned, it is tested by isset(), empty() or ??, or it is unset.
	UseRead
	UseWrite
	UseTest
	UseUnset
	// UseConstant is of a class constant or an enum case.
	UseConstant
	// UseRelease is of the destructor of an object that a body lets go of when it ends or
	// drops the result of a call. The body itself has it, or the program for a file.
	UseRelease
	// UseInclude runs the code of a file, whose path is the Name: what that does is told by
	// the uses of the nodes of that file, and Result.Uses of its program.
	UseInclude
	useKinds

	// offsetCall is what an offset of an object was typed by, includedWrites a variable that
	// included code may write, or any without a name, includedRuns tells that it may run other
	// code and includedObjects that it may leave an object in a variable. releasedClosures is
	// a variable of the body it is from that is a closure when it is let go. bodyThrows is
	// what leaves a body, bodyThrowsFrom what it runs without a tag, bodyThrowsHanded a call that
	// gives closures to a builtin which runs them, and the others how much
	// of that is known.
	// Uses gives none of them.
	offsetCall
	includedWrites
	includedRuns
	includedObjects
	releasedClosures
	bodyThrows
	bodyThrowsFrom
	bodyThrowsHanded
	bodyThrowsOpen
	bodyThrowsStated
	bodyThrowsAll
)

const (
	textUseCall         = "calls"
	textUseImplicitCall = "implicitly calls"
	textUseCallable     = "makes callable"
	textUseRead         = "reads"
	textUseWrite        = "writes"
	textUseTest         = "tests"
	textUseUnset        = "unsets"
	textUseConstant     = "fetches"
	textUseRelease      = "releases"
	textUseInclude      = "includes"
)

var useKindTexts = [useKinds]string{
	UseCall: textUseCall, UseImplicitCall: textUseImplicitCall, UseCallable: textUseCallable, UseRead: textUseRead,
	UseWrite: textUseWrite, UseTest: textUseTest, UseUnset: textUseUnset, UseConstant: textUseConstant,
	UseRelease: textUseRelease, UseInclude: textUseInclude,
}

func (k UseKind) String() string { return useKindTexts[k] }

// Use is one thing that a node of the code may do with a function, a method, a
// property or a constant. Class is the class it is found on, which may inherit it,
// and empty for a function. A property hook is named as PHP does, $name::get.
//
// Closure is the ast.Closure or ast.ArrowFunction of the same file that is called or made
// callable, which has no name.
//
// Why tells of a use that is not Known what is missing, and Class and Method which class and which
// method, property or constant that is about, as far as that is known.
type Use struct {
	Kind        UseKind
	Class, Name string
	Closure     ast.NodeID
	Why         Unknown
	Method      string
}

// Unknown is why it is not known what is used.
type Unknown uint8

const (
	// UnknownValue is of a value of which nothing tells the class: it is mixed or an object.
	UnknownValue Unknown = iota + 1
	// UnknownClass is of the Class that the project does not declare.
	UnknownClass
	// UnknownSubclass is of a Class that code outside the project may extend. Session.Graph
	// gives it for a use whose Name is known.
	UnknownSubclass
	// UnknownHeld is of an object of the Class, which may hold any other.
	UnknownHeld
	// UnknownCallable is of a callable that comes from elsewhere.
	UnknownCallable
	// UnknownName is of a member or a class whose name is computed.
	UnknownName
	// UnknownFile is of a file whose path is computed, or that the project does not have.
	UnknownFile
	// UnknownFunction is of the function Method that the project does not declare.
	UnknownFunction
	// UnknownCode is of code that is made at run time, as by eval().
	UnknownCode
	// UnknownChange is of a file that changed since it was inspected.
	UnknownChange
	// UnknownCaller is of a function or method that code outside the project may call, or
	// that nothing in it does. Session.Flow gives this one and the two after it.
	UnknownCaller
	// UnknownBody is of a function or method whose code is not analysed.
	UnknownBody
	// UnknownReference is of a variable that an array holds a reference to.
	UnknownReference
	unknowns
)

const (
	textUnknownValue    = "any value"
	textUnknownClass    = "undeclared class"
	textUnknownSubclass = "subclass from elsewhere"
	textUnknownHeld     = "object held by"
	textUnknownCallable = "callable from elsewhere"
	textUnknownName     = "computed name"
	textUnknownFile     = "unknown file"
	textUnknownFunction = "undeclared function"
	textUnknownCode     = "code made at run time"
	textUnknownChange   = "changed file"
	textUnknownCaller   = "caller from elsewhere"
	textUnknownBody     = "code not analysed"
	textUnknownRefer    = "reference in an array"
)

var unknownTexts = [unknowns]string{
	UnknownValue: textUnknownValue, UnknownClass: textUnknownClass, UnknownSubclass: textUnknownSubclass, UnknownHeld: textUnknownHeld, UnknownCallable: textUnknownCallable,
	UnknownName: textUnknownName, UnknownFile: textUnknownFile, UnknownFunction: textUnknownFunction, UnknownCode: textUnknownCode, UnknownChange: textUnknownChange,
	UnknownCaller: textUnknownCaller, UnknownBody: textUnknownBody, UnknownReference: textUnknownRefer,
}

func (u Unknown) String() string { return unknownTexts[u] }

// doubt is what a use that is not known is recorded with.
type doubt struct {
	why           Unknown
	class, method string
}

// Known tells whether it is known what is used. A call or an access that is not
// known may run any code.
func (u Use) Known() bool { return u.Name != token.TextNone || u.Closure != 0 }

// Declarations is where a Use finds what it names. A codex.Codebase is one, and what
// session.Session.Read lends.
type Declarations interface {
	Class(name string) (codex.Class, bool)
	Function(name string) (codex.Member, bool)
}

// Declared is the declaration of a function or member, with the class or trait that
// declares it, which is none for a function.
type Declared struct {
	Class  codex.ClassLike
	Member codex.Member
}

// Declared gives the declaration of what is used: of a property for one of its hooks. A file
// has none.
func (u Use) Declared(in Declarations) (Declared, bool) {
	if u.Kind == UseInclude {
		return Declared{}, false
	}
	if u.Class == token.TextNone {
		fn, ok := in.Function(u.Name)
		return Declared{Member: fn}, ok
	}
	k, ok := in.Class(u.Class)
	if !ok {
		return Declared{}, false
	}
	look, ok := u.member(k)
	if !ok {
		return Declared{}, false
	}
	return Declared{Class: look.Declaring(), Member: look.Member()}, true
}

// Hook gives the accessor, get or set, where what is called is a property hook.
func (u Use) Hook() (accessor string, ok bool) {
	hook, ok := strings.CutPrefix(u.Name, token.TextVariablePrefix)
	if !ok {
		return token.TextNone, false
	}
	_, accessor, ok = strings.Cut(hook, token.TextDoubleColon)
	return accessor, ok
}

func (u Use) member(k codex.Class) (codex.Lookup, bool) {
	switch u.Kind {
	case UseRead, UseWrite, UseTest, UseUnset:
		return k.Property(u.Name)
	case UseConstant:
		if look, ok := k.Case(u.Name); ok {
			return look, true
		}
		return k.Constant(u.Name)
	}
	if hook, ok := strings.CutPrefix(u.Name, token.TextVariablePrefix); ok {
		property, _, _ := strings.Cut(hook, token.TextDoubleColon)
		return k.Property(property)
	}
	return k.Method(u.Name)
}

var accessUses = [accesses]UseKind{accessRead: UseRead, accessWrite: UseWrite, accessTest: UseTest, accessUnset: UseUnset}

// Uses gives what running a node may call, access and fetch by itself, not what the
// nodes in it do: one Use for each class its object may have, and one that is not
// Known when there may be others. Of a method, a subclass may have its own, which
// codex.Codebase.Overrides lists. Code that never runs has none, nor does a trait that
// no analysed class uses. Class loaders and error handlers are left out: they may run
// anywhere.
func (r Result) Uses(n ast.NodeID) []Use {
	if r = r.traced(); r.inspection == nil {
		return nil
	}
	if r.inspection.outdated {
		if _, may := ast.As[ast.Expr](r.inspection.tree.Node(n)); may {
			return []Use{{Kind: UseImplicitCall, Why: UnknownChange}}
		}
		return nil
	}
	found := r.inspection.uses(n)
	if len(found) == 0 {
		return nil
	}
	uses := make([]Use, 0, len(found))
	add := func(u Use) {
		if !slices.Contains(uses, u) {
			uses = append(uses, u)
		}
	}
	for _, c := range found {
		switch {
		case c.kind == releasedClosures:
			if !r.closuresHeld(c.from, r.inspection.nameAt(c.name)) {
				add(Use{Kind: UseRelease, Why: UnknownHeld, Class: token.TextClosure, Method: token.TextDestructor})
			}
		case c.kind >= useKinds:
		case c.why != 0:
			add(Use{Kind: c.kind, Why: c.why, Class: r.inspection.nameAt(c.class), Method: r.inspection.nameAt(c.name)})
		case c.from == 0:
			add(Use{Kind: c.kind, Class: r.inspection.nameAt(c.class), Name: r.inspection.nameAt(c.name)})
		default:
			made, all := r.made(c.from)
			for _, u := range made {
				u.Kind = c.kind
				add(u)
			}
			if !all {
				add(Use{Kind: c.kind, Why: UnknownCallable})
			}
		}
	}
	return uses
}

// made gives the closures of the file that an expression may be, and what it may have made
// callable as strlen(...) does, and whether it can be nothing else.
func (r Result) made(e ast.NodeID) (made []Use, all bool) {
	origins, all := r.Origins(e)
	for _, n := range origins {
		switch kind := r.inspection.tree.Node(n).Kind(); {
		case kind == ast.KindClosure || kind == ast.KindArrowFunction:
			made = append(made, Use{Closure: n})
		case r.inspection.makesCallable(n):
			for _, c := range r.inspection.uses(n) {
				callee := r.inspection.callee(c)
				made = append(made, Use{Class: callee.Class, Name: callee.Name})
			}
		default:
			all = false
		}
	}
	return made, all && len(made) > 0
}

// makesCallable tells whether a node only makes something callable that has a name.
func (in *inspection) makesCallable(n ast.NodeID) bool {
	uses := in.uses(n)
	return len(uses) > 0 && !slices.ContainsFunc(uses, func(c calleeRef) bool {
		return c.kind != UseCallable || c.from != 0 || in.callee(c) == Callee{}
	})
}

func (in *inspection) uses(n ast.NodeID) []calleeRef {
	found, ok := in.called(n)
	if !ok {
		return nil
	}
	return in.callees[found.first:found.last]
}

func (in *inspection) called(n ast.NodeID) (callRange, bool) {
	i, ok := slices.BinarySearchFunc(in.calls, n, func(c callRange, id ast.NodeID) int { return cmp.Compare(c.node, id) })
	if !ok {
		return callRange{}, false
	}
	return in.calls[i], true
}

// entersUse makes a node the one whose uses are noted.
func (a *Analyzer) entersUse(n ast.NodeID) (outer calleeSite) {
	outer = a.useSite
	if a.traces() {
		a.useSite = calleeSite{node: n, pass: a.rec.passes, user: a.rec.user}
	}
	return outer
}

func (a *Analyzer) leavesUse(outer calleeSite) { a.useSite = outer }

// noteComputed notes that a member is used whose name is computed: of each class that the object
// may have.
func (a *Analyzer) noteComputed(kind UseKind, object types.Type) {
	if !a.traces() {
		return
	}
	if object.IsNil() {
		a.noteUnknown(kind, doubt{why: UnknownName})
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(object, a.typeBuf)
	for _, atom := range a.typeBuf[mark:] {
		if k, ok := a.classHeld(atom); ok {
			a.noteUnknown(kind, doubt{why: UnknownName, class: k.Name()})
		} else if a.unnamedObject(atom) {
			a.noteUnknown(kind, doubt{why: UnknownName})
		}
	}
}

// classHeld gives a known class that an object is of, or that one extends.
func (a *Analyzer) classHeld(object types.Type) (codex.Class, bool) {
	switch object.Kind() {
	case types.KindNamed, types.KindEnumCase:
		return a.classNamed(object.Class())
	case types.KindIntersection:
		for i := range object.Len() {
			if k, ok := a.classHeld(object.At(i)); ok {
				return k, true
			}
		}
	}
	return codex.Class{}, false
}

// noteComputedOn notes that a static member or a constant is used whose name is computed.
func (a *Analyzer) noteComputedOn(kind UseKind, target classTarget, known bool) {
	why := doubt{why: UnknownName}
	if known && !target.several() {
		why.class = target.class.Name()
	}
	a.noteUnknown(kind, why)
}

// noteClassOpen notes that a static member is used of a class that is not known, or not in every
// case.
func (a *Analyzer) noteClassOpen(kind UseKind, access ast.Node, target classTarget) {
	if !a.traces() {
		return
	}
	if !target.dynamic && target.class != (codex.Class{}) {
		return
	}
	if target.source.IsNil() || !a.allOf(target.source, a.tellsKnownClass) {
		class, member, _ := ast.MemberAccess(access)
		name, _ := codex.MemberName(member, a.src.Text)
		a.noteUnknown(kind, a.doubtOfClass(class, name))
	}
}

// noteStaticWritten notes the static property of each of several classes that code may write.
func (a *Analyzer) noteStaticWritten(classes types.Type, name string) {
	if !a.traces() || classes.IsNil() {
		return
	}
	for class := range classes.Atoms() {
		if class.Kind() != types.KindNamed {
			continue
		}
		if k, known := a.classNamed(class.Class()); known {
			if look, ok := k.Property(name); ok && look.Member().Flags()&symbols.Static != 0 {
				a.noteUse(UseWrite, k.Name(), look.Name())
			}
		}
	}
}

// tellsKnownClass tells whether a value is an object or the name of a class that is known, or null,
// which is none.
func (a *Analyzer) tellsKnownClass(atom types.Type) bool {
	if isNull(atom) {
		return true
	}
	object, _ := a.classObject(atom)
	if object.IsNil() {
		return false
	}
	return a.allOf(object, func(part types.Type) bool {
		if part.Kind() != types.KindNamed {
			return false
		}
		_, known := a.classNamed(part.Class())
		return known
	})
}

// readsStatic gives the use that reading a static property is.
func (a *Analyzer) readsStatic() UseKind {
	if a.undefinedRead == issetRead {
		return UseTest
	}
	return UseRead
}

func (a *Analyzer) staticPropertyRead(k codex.Class, look codex.Lookup) {
	if look.Member().Flags()&symbols.Static != 0 {
		a.noteUse(a.readsStatic(), k.Name(), look.Name())
	}
}

func (a *Analyzer) noteUse(kind UseKind, class, name string) {
	if a.traces() {
		a.rec.sites = append(a.rec.sites, resolution{site: a.useSite, callee: Callee{Class: class, Name: name}, kind: kind})
	}
}

// noteUnnamed notes that an object is used of which it is not known what its class is.
// Member is what is used of it.
func (a *Analyzer) noteUnnamed(kind UseKind, object types.Type, member string) (noted bool) {
	if !a.traces() || object.IsNil() {
		return false
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(object, a.typeBuf)
	for _, atom := range a.typeBuf[mark:] {
		if a.unnamedObject(atom) {
			a.noteUnknown(kind, a.doubtOf(atom, member))
			noted = true
		}
	}
	return noted
}

// doubtOf tells why it is not known of which class an object is.
func (a *Analyzer) doubtOf(object types.Type, method string) doubt {
	if object.Kind() == types.KindNamed {
		return doubt{why: UnknownClass, class: object.Class(), method: method}
	}
	return doubt{why: UnknownValue, method: method}
}

// doubtOfClass tells why it is not known which class code refers to: it names one that is not
// declared, or computes the name.
func (a *Analyzer) doubtOfClass(class ast.Expr, method string) doubt {
	if named, written := codex.ClassOf(class, a.src); written {
		return doubt{why: UnknownClass, class: named.Name, method: method}
	}
	return doubt{why: UnknownName, method: method}
}

func (a *Analyzer) noteUnknown(kind UseKind, why doubt) {
	if a.traces() {
		a.rec.sites = append(a.rec.sites, resolution{site: a.useSite, kind: kind, doubt: why})
	}
}

// noteMark notes what tells something of a body or an included file besides its uses.
func (a *Analyzer) noteMark(kind UseKind) { a.noteUse(kind, token.TextNone, token.TextNone) }

// noteValueCalled notes what a value that is called may be.
func (a *Analyzer) noteValueCalled(kind UseKind, callable types.Type, from ast.Expr) {
	if !a.traces() || callable.IsNil() {
		return
	}
	for atom := range callable.Atoms() {
		if d, ok := a.calleeOf(atom); ok {
			a.noteUse(kind, className(d.class), d.member.Name())
		} else if !isNull(atom) {
			site := resolution{site: a.useSite, kind: kind}
			if from.IsNil() {
				site.doubt.why = UnknownCallable
			} else {
				site.from = from.ID()
			}
			a.rec.sites = append(a.rec.sites, site)
		}
	}
}

func (a *Analyzer) hookName(hook hookKind, property string) string {
	name := token.TextHookGet
	if hook.accessor == codex.Setter {
		name = token.TextHookSet
	}
	return a.arena.Text(token.TextVariablePrefix, property, token.TextDoubleColon, name)
}

// notesModified notes the properties that a node writes to, or to an item of which.
func (a *Analyzer) notesModified(n ast.Node) {
	if !a.traces() {
		return
	}
	codex.WriteTargets(n, a.noteModified)
}

func (a *Analyzer) noteModified(target ast.Expr) {
	if !a.traces() || target.IsNil() {
		return
	}
	if written := codex.OffsetsRemoved(target); isProperty(written) {
		a.rec.nodes[written.ID()].fact |= factModified
	}
}

// addModified adds that what the node reads is written too, as by $x->list[] = 1 and $x->n++.
func (in *recorder) addModified(first uint32) {
	for _, c := range in.callees[first:] {
		if c.kind == UseRead {
			c.kind, c.direct = UseWrite, false
			in.addRef(c, first)
		}
	}
}

// tellsClass tells whether a value that new is given names a class, or one and its subclasses.
func (a *Analyzer) tellsClass(source types.Type) bool {
	_, literal := a.classObject(source)
	return literal || source.Kind() == types.KindNamed || source.Kind() == types.KindClassString && !source.Of().IsNil()
}

// writesCall tells whether a node is a call that something has to be found for.
// A class without a constructor needs none.
func (in *recorder) writesCall(n ast.NodeID) bool {
	switch in.tree.Node(n).Kind() {
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return true
	}
	return false
}

// directUse tells how a node uses what resolving its call found. Which of the methods of
// ArrayAccess an offset runs is noted where PHP calls them.
func (in *recorder) directUse(n ast.NodeID) UseKind {
	node := in.tree.Node(n)
	switch {
	case node.Kind() == ast.KindArrayDimFetch:
		return offsetCall
	case ast.ArgsOf(node).CreatesClosure():
		return UseCallable
	}
	return UseCall
}
