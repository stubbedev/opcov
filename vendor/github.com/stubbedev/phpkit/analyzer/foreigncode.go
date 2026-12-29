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

// foreignCode tells which bodies may run code that is not known, or reach a variable of the
// code that calls them other than by an argument.
type foreignCode struct {
	known map[followedKey]foreignRun
	foreignRun
	// implicitly tells that PHP itself called such code.
	implicitly bool
	// reaches tells of classes whether their objects may hold one of which nothing is known.
	reaches map[string]bool
	// destructible gives, of classes that have been asked about, those with a destructor of
	// which an object may be reached from one of theirs, as a part of destructors.
	destructible map[string]spread
	destructors  []codex.Class
	held         []codex.Class
}

func (f *foreignCode) resetDestructible() {
	clear(f.destructible)
	clear(f.destructors)
	clear(f.held)
	f.destructors, f.held = f.destructors[:0], f.held[:0]
}

// foreignRun is what running a body may do to the variables of others.
type foreignRun struct {
	ran bool
	// drops tells that it writes to what it is given by reference, which destroys the
	// objects that were in there.
	drops bool
}

// foreignRan notes that code ran that is not known, and lets it write what other code may
// refer to.
func (a *Analyzer) foreignRan(s *scope) {
	a.runForeign()
	a.exposedWritten(s)
}

func (a *Analyzer) runForeign() { a.foreign.ran = a.foreign.ran || a.fn.foreign }

// knownForeign tells whether nothing more is to be learned from a body that is followed.
func (a *Analyzer) knownForeign() bool { return a.fn.foreign && !a.fn.closure && a.foreign.ran }

// asksForeign tells whether it matters here that code runs that is not known.
func (a *Analyzer) asksForeign(s *scope) bool {
	return a.fn.foreign || s != nil && s.vars.count(exposedVariable) > 0
}

func (a *Analyzer) runsForeign(d declared, args []argument) bool {
	if a.fn.foreign && a.foreign.ran {
		return true
	}
	if !d.ok {
		return !a.makesPlainly(d)
	}
	switch file := d.member.File(); {
	case a.standsForOthers(d):
		return true
	case a.cb.Builtin(file):
		return a.fn.foreign && !a.testsType(d.member) && !a.holdNoObjects(d, args, false) || !a.keepsState(d, args) || a.callbackConverts(d, args)
	case d.member.Flags()&symbols.Abstract != 0, d.kind != FunctionCall && !d.receiver.Instance() && !runsExactly(d):
		pure, _ := a.purityOf(d.member, d.class)
		return !pure
	case !a.followable(file):
		return !a.readsPlainly(d, args)
	}
	key := followedKeyOf(d)
	run, known := a.foreign.known[key]
	if !known {
		a.foreign.known[key] = foreignRun{ran: true}
		run = a.followForeign(d)
		a.foreign.known[key] = run
	}
	return run.ran || run.drops && !a.holdNoObjects(d, args, true)
}

// readsPlainly tells whether codex shows that a body which is not at hand only reads, and
// asks no value for more than what it is.
func (a *Analyzer) readsPlainly(d declared, args []argument) bool {
	if pure, _ := a.purityOf(d.member, d.class); pure || a.meetsConditions(d.member, args) {
		return true
	}
	bodies := d.member.Body(a).Flags()
	if d.kind != FunctionCall {
		if a.runsForProperties(d.receiver, d.class) {
			return false
		}
		bodies = a.methodUses.found[a.useOf(d.class, d.look, useAsk{kind: onlyReading})].bodies
	}
	return bodies&codex.AsksValues == 0 && a.keepsState(d, args)
}

// runsForProperties tells whether reading a property may run a method or a hook of the class.
func (a *Analyzer) runsForProperties(receiver types.Type, k codex.Class) bool {
	if a.accessesProperties(receiver, k) {
		return true
	}
	for look := range a.unchecked(k, hookedInheritance) {
		if look.Member().Stated()&codex.HookedProperty != 0 {
			return true
		}
	}
	return false
}

// makesPlainly tells whether a class is instantiated that has no constructor.
func (a *Analyzer) makesPlainly(d declared) bool {
	return d.name == token.TextConstructor && d.class != (codex.Class{}) && !a.inheritsUnknown(d.class)
}

// standsForOthers tells whether a builtin method is called of which any other class may have
// its own, so that nothing said of the builtin one holds for what runs.
func (a *Analyzer) standsForOthers(d declared) bool {
	if d.kind == FunctionCall || !a.cb.Builtin(d.member.File()) || d.exact || d.receiver.Instance() {
		return false
	}
	if permitted, sealed := nativelySealed[d.look.Declaring().Name()]; sealed {
		return slices.ContainsFunc(permitted, func(class string) bool { return a.mayBeReplaced(class, d.member.Name()) })
	}
	return d.look.Declaring().Kind() == symbols.Interface || d.member.Flags()&symbols.Abstract != 0 || !runsExactly(d) && a.cb.Extended(d.class.Name())
}

// mayBeReplaced tells whether a class may have a method of its own in place of a builtin one.
func (a *Analyzer) mayBeReplaced(class, method string) bool {
	k, ok := a.classNamed(class)
	if !ok {
		return true
	}
	look, ok := k.Method(method)
	return !ok || !runsExactly(declared{member: look.Member(), class: k}) && a.cb.Extended(class)
}

func (a *Analyzer) followForeign(d declared) foreignRun {
	defer a.enterFile(d.member.File())()
	defer a.leaveFollowed(a.enterFollowed())
	f, body, s, ok := a.followedEntry(d)
	if !ok {
		return foreignRun{ran: true}
	}
	defer a.leaveBody(s)
	if a.reachesOutside(body.Node()) {
		return foreignRun{ran: true}
	}
	defer a.performAgain()()
	outer, implicitly, writes, within := a.foreign, a.ranImplicitly, a.implicitWrites, a.within
	a.foreign.foreignRun, a.foreign.implicitly = foreignRun{}, false
	f.foreign = true
	a.ranImplicitly, a.implicitWrites, a.within = false, nil, nil
	a.body(f, body, s)
	run := a.foreign.foreignRun
	a.foreign, a.ranImplicitly, a.implicitWrites, a.within = outer, implicitly, writes, within
	return run
}

// reachesOutside tells whether code names variables that are not its own, or is not all there.
func (a *Analyzer) reachesOutside(body ast.Node) bool {
	a.searches(body)
	reaches := false
	write := func(target ast.Expr) {
		v, ok := dimRoot(target)
		reaches = reaches || ok && superglobals[ast.VariableName(a.src.Text, v)]
	}
	ast.Walk(body, func(n ast.Node) bool {
		codex.WriteTargets(n, write)
		switch n.Kind() {
		case ast.KindGlobal, ast.KindStatic, ast.KindInclude, ast.KindEval, ast.KindYield, ast.KindYieldFrom, ast.KindVariableVariable:
			reaches = true
		case ast.KindVariable:
			reaches = reaches || ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](n)) == token.TextGlobals
		}
		return !reaches
	})
	return reaches
}

// outward tells what is found of whether a body reaches outside.
type outward uint8

const (
	outwardUnsought outward = iota
	reachesInside
	reachesOut
)

func (a *Analyzer) bodyReachesOutside() bool {
	if a.fn.found.outward == outwardUnsought {
		a.fn.found.outward = reachesInside
		if a.reachesOutside(a.fn.body.Node()) {
			a.fn.found.outward = reachesOut
		}
	}
	return a.fn.found.outward == reachesOut
}

// holdsNoObject tells whether a value certainly is no object and holds none, so that nothing done to
// it runs a method.
func (a *Analyzer) holdsNoObject(t types.Type) bool {
	for depth := 0; depth <= deepestLeaves; depth++ {
		if t.IsNil() || !a.allOf(t, cannotHoldObject) {
			return false
		}
		if !a.anyOf(t, isArray) {
			return true
		}
		t = a.itemTypes(t)
	}
	return false
}

// holdNoObjects tells whether the arguments, or only those given by reference, hold no object.
func (a *Analyzer) holdNoObjects(d declared, args []argument, onlyReferences bool) bool {
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if (!onlyReferences || !ok || p.Flags()&symbols.ByRef != 0) && !a.holdsNoObject(arg.typ) {
			return false
		}
	}
	return true
}

// testsType tells whether a builtin function does nothing but test the type of a value, which
// it takes as it is.
func (a *Analyzer) testsType(m codex.Member) bool {
	p, ok := memberParam(m, firstArg, token.TextNone)
	if !ok || a.arena.Import(p.Type()).Kind() != types.KindMixed {
		return false
	}
	for range m.Assertions() {
		return true
	}
	return false
}

// needsPlain notes that code which is followed does something to a value that runs a method
// if the value is an object.
func (a *Analyzer) needsPlain(t types.Type) {
	a.foreign.ran = a.foreign.ran || a.fn.foreign && !a.holdsNoObject(t)
}

// needsArray notes that code which is followed looks for items in a value, which runs a
// method if the value is an object.
func (a *Analyzer) needsArray(t types.Type) {
	a.foreign.ran = a.foreign.ran || a.fn.foreign && (t.IsNil() || !a.allOf(t, cannotHoldObject))
}

// unaskedMethods are those that PHP may call itself where a function does something to a value.
var unaskedMethods = [...]string{
	token.TextToString, functionCount, methodGetIterator, methodCurrent, methodOffsetExists, methodOffsetGet,
	methodJSONSerialize, token.TextSerializeMethod, token.TextDebugInfo, token.TextGet, token.TextIssetMethod, token.TextCloneMethod,
}

// callbackConverts tells whether a builtin function is given the name of a function together
// with objects of which that function may make PHP call a method.
func (a *Analyzer) callbackConverts(d declared, args []argument) bool {
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if !ok || !a.anyOf(a.arena.Import(p.Type()), isCallable) || !a.anyOf(arg.typ, a.mayConvert) {
			continue
		}
		for j, given := range args {
			if j != i && a.runsUnasked(given.typ) {
				return true
			}
		}
	}
	return false
}

func (a *Analyzer) mayConvert(callback types.Type) bool {
	fn, ok := a.functionBehind(callback)
	return ok && (!a.cb.Builtin(fn.File()) || !a.testsType(fn))
}

// runsUnasked tells whether a value may be or hold an object with a method that PHP calls
// itself.
func (a *Analyzer) runsUnasked(t types.Type) bool {
	runs := false
	for depth := 0; depth <= deepestLeaves && !t.IsNil() && !runs; depth++ {
		runs = a.anyUnnamedObject(t)
		for _, method := range unaskedMethods {
			a.eachDeclared(t, method, func(d declared) {
				runs = runs || !a.cb.Builtin(d.member.File()) || a.standsForOthers(d)
			})
		}
		t = a.itemTypes(t)
	}
	return runs
}

// unnamedObject tells whether a value may be an object of a class that is not known.
func (a *Analyzer) unnamedObject(atom types.Type) bool {
	if cannotHoldObject(atom) || a.check.Disjoint(atom, a.arena.Object()) {
		return false
	}
	if atom.Kind() == types.KindIntersection {
		return !anyPart(atom, func(part types.Type) bool { return !a.unnamedObject(part) })
	}
	if atom.Kind() != types.KindNamed {
		return true
	}
	_, known := a.classNamed(atom.Class())
	return !known
}

func (a *Analyzer) anyUnnamedObject(t types.Type) bool {
	return !t.IsNil() && a.anyOf(t, a.unnamedObject)
}

// unknownRuns notes that PHP may call a method of a value of which it is not known what it is.
func (a *Analyzer) unknownRuns(t types.Type, method string) {
	if a.noteUnnamed(UseImplicitCall, t, method) {
		a.noteAnythingLeaving()
	}
	a.foreign.implicitly = a.foreign.implicitly || a.asksForeign(a.within) && a.anyUnnamedObject(t)
}

// followedOperation notes whether an operation of code that is followed may run a method.
func (a *Analyzer) followedOperation(e ast.Expr, mark int, s *scope) {
	if !a.fn.foreign || a.foreign.ran {
		return
	}
	held := func(part ast.Expr) types.Type { return a.heldOperand(part, mark, s) }
	switch e.Kind() {
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		if codex.AsksOperands(b.Op()) {
			a.needsPlain(held(b.Left()))
			a.needsPlain(held(b.Right()))
		}
	case ast.KindCast:
		if c := ast.Narrow[ast.Cast](e); c.Token() == token.StringCast {
			a.needsPlain(held(c.Operand()))
		}
	case ast.KindInterpolatedString:
		for _, part := range ast.Narrow[ast.InterpolatedString](e).Parts().All() {
			if part.Kind() != ast.KindStringPart {
				a.needsPlain(held(part))
			}
		}
	case ast.KindArrayDimFetch:
		a.needsArray(held(ast.Narrow[ast.ArrayDimFetch](e).Array()))
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](e)
		a.foreign.ran = !a.declaresProperty(held(p.Object()), p)
	case ast.KindClone:
		a.foreign.ran = true
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](e)
		if as.Op() == token.ConcatEqual {
			a.needsPlain(held(as.Value()))
		}
		if codex.Destructured(as.Target()).Len() > 0 {
			a.needsArray(held(as.Value()))
		}
	}
}

// declaresProperty tells whether a property is one that every class the object may have
// declares and none lacks because it was unset, so that no __get() is called for it.
func (a *Analyzer) declaresProperty(object types.Type, p ast.PropertyFetch) bool {
	name, _ := codex.PropertyName(p, a.src.Text)
	return a.seesProperty(object, p) && !a.accessedOnceUnset(object, name)
}

// seesProperty tells whether a property is declared, and visible here, on all that an
// object may be.
func (a *Analyzer) seesProperty(object types.Type, p ast.PropertyFetch) bool {
	name, named := codex.PropertyName(p, a.src.Text)
	visible := true
	return named && a.eachProperty(object, name, func(look codex.Lookup) {
		k, ok := a.classNamed(look.Declaring().Name())
		visible = visible && ok && a.visible(k, look, look.Visibility())
	}) && visible
}

func (a *Analyzer) accessedOnceUnset(object types.Type, property string) bool {
	accessed := false
	a.eachObject(object, func(receiver types.Type, k codex.Class) {
		accessed = accessed || a.cb.MayBeUnset(k.Name(), property) && a.accessesProperties(receiver, k)
	})
	return accessed
}

// accessesProperties tells whether an object of the class may have a method that PHP calls
// for a property that is not there.
func (a *Analyzer) accessesProperties(receiver types.Type, k codex.Class) bool {
	return slices.ContainsFunc(codex.PropertyMethods[:], func(method string) bool {
		_, has := k.Method(method)
		return has
	}) || a.accessedBeneath(receiver, k)
}

// followedRelease notes whether code that is followed may destroy an object by writing or
// unsetting a target. What only its own variables hold was made by it, and destroyed tells
// of that, or is held by its caller.
func (a *Analyzer) followedRelease(target ast.Expr, s *scope) {
	if !a.fn.foreign || a.foreign.ran {
		return
	}
	switch target.Kind() {
	case ast.KindVariable:
		if name := ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](target)); s.reachedElsewhere(name) {
			held, _ := s.get(name)
			switch {
			case a.holdsNoObject(held.typ):
			case held.exposed && !held.escaped && held.alias == 0:
				a.foreign.drops = true
			default:
				a.foreign.ran = true
			}
		}
	case ast.KindArrayDimFetch:
		array := ast.Narrow[ast.ArrayDimFetch](target).Array()
		a.needsArray(a.releasedValue(array, s))
		a.followedRelease(array, s)
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](target)
		if codex.IsThis(p.Object(), a.src.Text) && strings.EqualFold(a.fn.subject.name, token.TextConstructor) {
			this, _ := s.get(token.TextThis)
			a.foreign.ran = !a.declaresProperty(this.typ, p)
			return
		}
		a.needsPlain(a.releasedValue(target, s))
	case ast.KindList, ast.KindArray:
		for _, item := range codex.Destructured(target).All() {
			if !item.IsNil() {
				a.followedRelease(item.Value(), s)
			}
		}
	default:
		a.foreign.ran = true
	}
}

// destroyed notes that an object is made whose destructor runs once nothing holds it. A
// variable that is given it holds it until that is written over, or until the body ends.
func (a *Analyzer) destroyed(n ast.New, made types.Type, k codex.Class) {
	look, ok := k.Method(token.TextDestructor)
	switch {
	case !ok:
	case a.flow.kept == n.ID() && !a.fn.foreign:
		a.noteCalled(declaredOn(made, k, look))
	default:
		a.implicitlyWrites(declaredOn(made, k, look))
	}
}
