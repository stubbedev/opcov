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
	methodOffsetExists      = "offsetExists"
	methodOffsetUnset       = "offsetUnset"
	methodGetIterator       = "getIterator"
	methodJSONSerialize     = "jsonSerialize"
	methodRewind            = "rewind"
	methodValid             = "valid"
	methodNext              = "next"
	functionSerialize       = "serialize"
	functionFilePutContents = "file_put_contents"
)

var writtenFrom = map[string]int{
	functionVsprintf: secondArg, functionVprintf: secondArg, functionVfprintf: thirdArg, functionStrval: firstArg, functionFputcsv: secondArg, functionFilePutContents: secondArg,
}

type accessed uint8

const (
	accessRead accessed = iota
	accessWrite
	accessTest
	accessUnset
	accesses
)

var (
	propertyMethods = [accesses]string{accessRead: token.TextGet, accessWrite: token.TextSet, accessTest: token.TextIssetMethod, accessUnset: token.TextUnsetMethod}
	offsetMethods   = [accesses]string{accessRead: methodOffsetGet, accessWrite: methodOffsetSet, accessTest: methodOffsetExists, accessUnset: methodOffsetUnset}
)

var accessHooks = [accesses]hookKind{accessRead: getHook, accessWrite: setHook, accessTest: getHook}

var iteratorMethods = [...]string{methodRewind, methodValid, methodCurrent, methodNext}

// implicitWrite is what a method or a hook that PHP called writes on its object.
type implicitWrite struct {
	on    types.Type
	class codex.Class
	by    string
	own   ownUse
	// statics are the static properties that it is found to write.
	statics staticReach
}

type conversion struct {
	method string
	within bool
}

var convertingFunctions = map[string]conversion{
	functionCount: {method: functionCount}, functionSizeof: {method: functionCount},
	functionJSONEncode: {method: methodJSONSerialize, within: true}, functionSerialize: {method: token.TextSerializeMethod, within: true},
	functionPrintR: {method: token.TextDebugInfo, within: true}, functionVarDump: {method: token.TextDebugInfo, within: true},
}

func (a *Analyzer) implicitCalls(e ast.Expr, mark int, s *scope) {
	a.notesModified(e.Node())
	a.createsFetched(e.Node())
	if array, ok := ast.As[ast.Array](e); ok {
		a.spreadRuns(array, mark, s)
	}
	switch e.Kind() {
	case ast.KindPropertyFetch, ast.KindArrayDimFetch:
		a.readRuns(e, mark, s)
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](e)
		if codex.Destructured(as.Target()).Len() > 0 {
			a.methodRuns(a.heldOperand(as.Value(), mark, s), methodOffsetGet, as.Value().Span())
		}
		a.accessRuns(as.Target(), accessWrite, mark, s)
	case ast.KindPostfix, ast.KindUnary:
		if operand, _, steps := stepped(e); steps {
			a.accessRuns(operand, accessWrite, mark, s)
		}
	case ast.KindClone:
		if operand := ast.Narrow[ast.Clone](e).Operand(); !operand.IsNil() {
			a.methodRuns(a.heldOperand(operand, mark, s), token.TextCloneMethod, e.Span())
		}
	case ast.KindBinary:
		a.comparisonRuns(ast.Narrow[ast.Binary](e), mark, s)
	case ast.KindYieldFrom:
		operand := ast.Narrow[ast.YieldFrom](e).Operand()
		a.traversalRuns(a.heldOperand(operand, mark, s), readsKeys, operand.Span())
	}
}

// followsImplicitCalls tells whether to look for what PHP calls unasked.
func (a *Analyzer) followsImplicitCalls() bool { return a.traces() || a.mattersImplicitly() }

// mattersImplicitly tells whether what PHP calls unasked changes anything: by what it
// throws, or for what is known here of a property or of a variable that other code may write.
func (a *Analyzer) mattersImplicitly() bool {
	return a.within != nil && a.within.vars.count(pathVariable) > 0 || len(a.fn.staticObjects) > 0 || a.forgetsRan() || a.reports(codes(UncaughtError))
}

func (a *Analyzer) entersWithin(s *scope) (outer *scope) {
	outer, a.within = a.within, s
	return outer
}

func (a *Analyzer) forgetsAliases() bool { return a.strict&StrictAliases != 0 }

// forgetsRan tells whether anything is forgotten or doubted once any other code ran.
func (a *Analyzer) forgetsRan() bool {
	return a.forgetsAliases() || a.asksForeign(a.within)
}

// implicitlyRun notes what a method that PHP calls without being told may do:
// throw, and change what is known of properties.
func (a *Analyzer) implicitlyRun(d declared, at ast.Span) {
	if a.reports(codes(UncaughtError)) && !a.cb.Builtin(d.member.File()) {
		a.declaredThrows(a.inheritedThrows(d.look), d.callee(), at)
	}
	a.implicitlyWrites(d)
}

func (a *Analyzer) implicitlyWrites(d declared) {
	a.noteCalled(d)
	a.writesOnObject(d)
}

// noteCalled notes the use of a method that PHP calls unasked.
func (a *Analyzer) noteCalled(d declared) {
	a.noteUse(UseImplicitCall, d.class.Name(), d.look.Name())
	a.noteLeavingFrom(a.inheritedThrows(d.look), d.callee())
}

// writesOnObject notes what a method writes that is called on the object without its name.
func (a *Analyzer) writesOnObject(d declared) {
	if !a.mattersImplicitly() {
		return
	}
	if a.forgetsRan() {
		a.ranImplicitly = a.ranImplicitly || !a.keepsState(d, nil)
		a.foreign.implicitly = a.foreign.implicitly || a.asksForeign(a.within) && a.runsForeign(d, nil)
	}
	if a.forgetsAliases() {
		return
	}
	if a.cb.Builtin(d.member.File()) {
		return
	}
	var own ownUse
	a.callsWrite(d.class, []ownCall{{look: d.look, exact: true}}, a.file, &own)
	written := implicitWrite{on: d.receiver, class: d.class, by: d.look.Name(), own: own}
	if len(a.fn.staticObjects) > 0 || a.within != nil && a.within.holdsStatics() {
		written.statics = a.staticsWritten(d)
	}
	a.implicitlyWritten(written)
}

// anyImplicitly notes whether PHP called code of which nothing is known.
func (a *Analyzer) anyImplicitly(ran bool) {
	a.ranImplicitly, a.foreign.implicitly = a.ranImplicitly || ran, a.foreign.implicitly || ran
}

func (a *Analyzer) implicitlyWritten(w implicitWrite) {
	if !w.own.unknown && !w.own.properties.empty() || !w.statics.none() {
		a.implicitWrites = append(a.implicitWrites, w)
	}
}

// implicitlyRan forgets what the methods that PHP called may have changed. Without
// StrictAliases it only doubts what they are known to write on the objects named in
// the code that made PHP call them. What was written through a reference is there before.
func (a *Analyzer) implicitlyRan(s *scope, within ast.Node) {
	if !a.foreign.implicitly && !a.ranImplicitly && len(a.implicitWrites) == 0 {
		return
	}
	if a.followsFirst(s) {
		a.followReferences(s)
	}
	if a.foreign.implicitly {
		a.foreign.implicitly = false
		a.foreignRan(s)
	}
	if a.ranImplicitly {
		a.ranImplicitly = false
		a.stateWrittenOutside(s)
	}
	if len(a.implicitWrites) == 0 {
		return
	}
	for _, w := range a.implicitWrites {
		a.staticsForgotten(w.statics, s)
	}
	ast.Walk(within, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindClassDecl:
			return false
		}
		if e, ok := ast.As[ast.Expr](n); ok {
			a.implicitWritesOn(e, s)
		}
		return true
	})
	clear(a.implicitWrites)
	a.implicitWrites = a.implicitWrites[:0]
}

func (a *Analyzer) implicitWritesOn(object ast.Expr, s *scope) {
	key, ok := a.stateKey(object)
	if !ok {
		return
	}
	held, ok := s.get(key)
	if !ok {
		return
	}
	for _, w := range a.implicitWrites {
		if !w.own.unknown && !a.check.Disjoint(held.typ, w.on) {
			a.doubtWrites(key, a.touchedBy(w.class, w.by, w.own), s)
		}
	}
}

func destructor(m codex.Member) bool {
	return m.Kind() == symbols.Method && token.EqualFoldASCII(m.Name(), token.TextDestructor)
}

func (a *Analyzer) destructorThrows(k codex.Class, at ast.Span) {
	if look, ok := k.Method(token.TextDestructor); ok && a.reports(codes(UncaughtError)) {
		a.knownThrows(a.inheritedThrows(look), at)
	}
}

// releasedRuns follows the destructors of what a variable, a property or an item held
// before it is written or unset, and of what that holds. Where nothing at all is known of that
// it takes what the target is given now for what stays there, but in a loop, whose states would
// go back and forth between both.
func (a *Analyzer) releasedRuns(target ast.Expr, s *scope) {
	a.followedRelease(target, s)
	if a.flow.computed == target.ID() || a.flow.fresh == target.ID() {
		return
	}
	doubts := !a.forgetsAliases() && (s.holdsStatics() || len(a.fn.staticObjects) > 0 && itemRoot(target).Kind() == ast.KindStaticPropertyFetch)
	matters := doubts || a.forgetsRan()
	if !a.traces() && !matters {
		return
	}
	held := a.releasedValue(target, s)
	if held.IsNil() && a.recordsRelease() != 0 {
		if key, ok := a.stateKey(target); ok && s.find(key) >= 0 {
			a.unknownNoted(doubt{why: UnknownValue, method: token.TextDestructor})
		}
	}
	untold := held.IsNil() && a.forgetsAliases() && holdsUntold(target)
	if untold {
		held = a.arena.Mixed(types.MixedAny)
	}
	if held.IsNil() || a.allOf(held, isScalar) || a.heldElsewhere(target, held, s) || a.heldByForeach(target, s) || a.holdsNoObjects(target) {
		return
	}
	if doubts && a.anyOf(held, isCallable) {
		a.lambdasDestroyed()
	}
	asked := a.recordsRelease()
	if !matters {
		a.letGo(held, asked)
		return
	}
	asked |= releaseWrites
	untouched := a.untouched(target, held)
	if doubts && !untouched {
		asked |= releaseWritesWithin
	}
	a.letGo(held, asked)
	if !untouched {
		a.unknownDestroyed(held)
	}
	if untold && len(a.exits) == 0 {
		a.implicitlyRan(s, target.Node())
	}
}

// laterRuns is what the destructors of a value may do that is written over: PHP runs them
// once the new value is stored. Writes counts those kept in laterWrites.
type laterRuns struct {
	anything, foreign bool
	writes            int
}

// releasedLater is releasedRuns for a target that is about to be written. It keeps what the
// destructors may do from the code of the target itself, which runs before them.
func (a *Analyzer) releasedLater(target ast.Expr, s *scope) laterRuns {
	anything, foreign, from := a.ranImplicitly, a.foreign.implicitly, len(a.implicitWrites)
	a.ranImplicitly, a.foreign.implicitly = false, false
	a.releasedRuns(target, s)
	later := a.runsHeldBack(from)
	a.ranImplicitly, a.foreign.implicitly = anything, foreign
	return later
}

// runsHeldBack takes from implicitlyRan what is noted for it, of the writes those from a
// place on, until runsLater gives it back.
func (a *Analyzer) runsHeldBack(from int) laterRuns {
	writes := a.implicitWrites[from:]
	later := laterRuns{anything: a.ranImplicitly, foreign: a.foreign.implicitly, writes: len(writes)}
	a.laterWrites = append(a.laterWrites, writes...)
	clear(writes)
	a.implicitWrites, a.ranImplicitly, a.foreign.implicitly = a.implicitWrites[:from], false, false
	return later
}

// runsLater leaves it to implicitlyRan what the destructors do, now that the value is stored.
func (a *Analyzer) runsLater(later laterRuns) {
	a.ranImplicitly, a.foreign.implicitly = a.ranImplicitly || later.anything, a.foreign.implicitly || later.foreign
	writes := a.laterWrites[len(a.laterWrites)-later.writes:]
	a.implicitWrites = append(a.implicitWrites, writes...)
	clear(writes)
	a.laterWrites = a.laterWrites[:len(a.laterWrites)-later.writes]
}

// noteOutwritten notes that code which ran once a value was assigned may have written its
// target, so that a test of the assignment tells nothing of what the target holds.
func (a *Analyzer) noteOutwritten(target ast.Expr, s *scope) {
	if key, ok := a.pathOf(target); ok {
		if s.find(key) >= 0 {
			return
		}
	} else if v, ok := ast.As[ast.Variable](target); !ok || !s.reachedElsewhere(ast.VariableName(a.src.Text, v)) {
		return
	}
	if a.outwritten == nil {
		a.outwritten = map[ast.NodeID]bool{}
	}
	a.outwritten[target.ID()] = true
}

// letGo follows the destructors that run as a value is written over or unset.
func (a *Analyzer) letGo(held types.Type, asked releaseAsked) {
	released := releasedValues{a: a, kind: UseImplicitCall, asked: asked}
	if released.add(held); asked&releaseNoted != 0 {
		a.unknownNoted(released.unknown...)
	}
}

// unknownNoted notes that a value which is let go may have a destructor that is not known.
func (a *Analyzer) unknownNoted(why ...doubt) {
	for _, w := range why {
		a.noteUnknown(UseImplicitCall, w)
	}
	if len(why) > 0 {
		a.noteAnythingLeaving()
	}
}

// recordsRelease asks for the destructors by name where they are recorded.
func (a *Analyzer) recordsRelease() releaseAsked {
	if !a.traces() || a.destructed().none() {
		return 0
	}
	return releaseNoted
}

// closureKeeps notes what a closure keeps of the variables that it captures by value.
func (a *Analyzer) closureKeeps(c ast.Closure, s *scope) {
	if a.forgetsAliases() {
		return
	}
	for _, use := range c.Uses().All() {
		if !use.ByRef() {
			a.lambdaKeeps(use.Var(), s)
		}
	}
}

// arrowKeeps notes what an arrow function keeps of the variables that its body names.
func (a *Analyzer) arrowKeeps(f ast.ArrowFunction, s *scope) {
	if a.forgetsAliases() {
		return
	}
	ast.Walk(f.Body().Node(), func(n ast.Node) bool {
		if v, ok := ast.As[ast.Variable](n); ok {
			a.lambdaKeeps(v, s)
		}
		return true
	})
}

func (a *Analyzer) lambdaKeeps(v ast.Variable, s *scope) {
	held, ok := s.get(ast.VariableName(a.src.Text, v))
	if ok && a.carriesObject(held.typ, 0) && !slices.Contains(a.lambdaHeld[a.fn.lambdaHeld:], held.typ) {
		a.lambdaHeld = append(a.lambdaHeld, held.typ)
	}
}

// lambdasDestroyed follows the destructors of what the lambdas of the body hold, as one of
// them is let go.
func (a *Analyzer) lambdasDestroyed() {
	for _, held := range a.lambdaHeld[a.fn.lambdaHeld:] {
		a.letGo(held, releaseWrites|releaseWritesWithin)
	}
}

// enterComputed notes that a target is written what an operator makes of its value: what `??=`
// replaces is null, and all but `.=` take no object that has a destructor. So is a target that
// holds what was written, or that a reference leads to, of which the write itself tells.
func (a *Analyzer) enterComputed(target ast.Expr) (outer ast.NodeID) {
	outer, a.flow.computed = a.flow.computed, target.ID()
	return outer
}

// givenReleased follows the destructors of what a function takes out of the variables that it
// is given by reference. What codeRan tells of a function that is not builtin leaves those out
// that it writes nothing else than its parameters for.
func (a *Analyzer) givenReleased(d declared, args []argument, s *scope) {
	if !d.ok || !takesReference(d.member) {
		return
	}
	doubts := !a.forgetsAliases() && s.holdsStatics()
	if !doubts && !a.forgetsRan() {
		return
	}
	builtin := a.cb.Builtin(d.member.File())
	if builtin && d.kind == FunctionCall && (keepsItems[d.member.Name()] || onlyReads[d.member.Name()]) {
		return
	}
	asked := releaseWrites
	if doubts {
		asked |= releaseWritesWithin
	}
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if !ok || p.Flags()&symbols.ByRef == 0 || arg.typ.IsNil() || a.allOf(arg.typ, isScalar) {
			continue
		}
		if !builtin && !a.forgetsAliases() {
			if doubts && a.carriesObject(arg.typ, 0) && a.replacesGiven(d, p) {
				a.letGo(arg.typ, asked)
			}
			continue
		}
		if !builtin {
			a.ranImplicitly = a.ranImplicitly || a.holdsUnnamed(arg.typ, 0) || a.anyOf(arg.typ, a.destructible)
			continue
		}
		a.letGo(arg.typ, asked)
		a.unknownDestroyed(arg.typ)
	}
}

// replacesGiven tells whether a body is seen to write a parameter, or to hand it on.
func (a *Analyzer) replacesGiven(d declared, p codex.Param) bool {
	site, ok := a.siteOf(d)
	if !ok {
		return false
	}
	replaces := false
	names := func(e ast.Expr) {
		v, ok := ast.As[ast.Variable](offsetBase(e))
		replaces = replaces || ok && ast.VariableName(site.src.Text, v) == p.Name()
	}
	ast.WalkOwnCode(site.body, func(n ast.Node) bool {
		codex.WriteTargets(n, names)
		if arg, ok := ast.As[ast.Arg](n); ok {
			names(arg.Value())
		}
		return !replaces
	})
	return replaces
}

// keepsItems are the functions that leave in an array what it holds.
var keepsItems = map[string]bool{
	functionSort: true, functionRsort: true, functionAsort: true, functionArsort: true, functionKsort: true, functionKrsort: true,
	functionUsort: true, functionUasort: true, functionUksort: true, functionNatsort: true, functionNatcasesort: true,
	functionShuffle: true, functionArrayMultisort: true, functionArrayPush: true, functionArrayUnshift: true,
}

// holdsUntold tells whether a target may hold something where nothing is known of it: no
// variable, and no item that is only added.
func holdsUntold(target ast.Expr) bool {
	switch target.Kind() {
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch, ast.KindVariableVariable:
		return true
	case ast.KindArrayDimFetch:
		return !ast.Narrow[ast.ArrayDimFetch](target).Dim().IsNil()
	}
	return false
}

// heldElsewhere tells whether what a target holds is certainly also held by another name, so
// that letting it go here destroys nothing. It looks no further than among a few names.
func (a *Analyzer) heldElsewhere(target ast.Expr, held types.Type, s *scope) bool {
	key, ok := a.stateKey(target)
	if !ok || s.references.live() > 0 || s.reachedElsewhere(key) {
		return false
	}
	if s.heldInCopy(key) {
		return true
	}
	if s.vars.count(markedVariable) > scannedPaths || !a.allOf(held, isNoArray) {
		return false
	}
	holds := func(o aliasedObject) bool {
		at := s.find(o.key)
		return o.certain && o.key != key && !readsMember(o.key) && at >= 0 && !s.vars.at(at).maybe && !s.reachedElsewhere(o.key)
	}
	edges := s.pushAliasesJoined(key)
	named, _ := s.pushSomeNames(key, edges, func(string) bool { return false })
	defer s.popAliases(edges)
	defer s.popAliasClass(named)
	return slices.ContainsFunc(named, holds)
}

// isNoArray tells whether a value is surely no array, of which a copy may have lost items.
func isNoArray(atom types.Type) bool {
	return isObject(atom) || isScalar(atom) || atom.Kind() == types.KindNull
}

// heldInCopy tells whether another variable is surely left with the value of one: it was given
// it, or gave it, and neither was written since.
func (s *scope) heldInCopy(name string) bool {
	if linked := s.vars.count(linkedVariable); linked == 0 || linked > scannedPaths || s.reachedElsewhere(name) {
		return false
	}
	for _, v := range s.vars.of(linkedVariable) {
		for at := v.links; at != noLinks; at = s.links.at(at).next {
			l := s.links.at(at)
			if !l.copies || v.name != name && l.variable != name {
				continue
			}
			other := v.name
			if other == name {
				other = l.variable
			}
			if held, ok := s.get(other); ok && !held.maybe && !s.reachedElsewhere(other) {
				return true
			}
		}
	}
	return false
}

// heldByForeach tells whether a foreach replaces what it took out of an array itself, which it
// holds until it ends. References may have emptied the item since.
func (a *Analyzer) heldByForeach(target ast.Expr, s *scope) bool {
	v, ok := ast.As[ast.Variable](target)
	if !ok || a.flow.iterating != target.ID() || s.references.live() > 0 {
		return false
	}
	f, ok := ast.As[ast.Foreach](a.exits[len(a.exits)-1].stmt)
	name := ast.VariableName(a.src.Text, v)
	if !ok || s.reachedElsewhere(name) || a.fn.body.IsNil() && !s.holdsBinding(name, boundByForeach) {
		return false
	}
	return !a.writesVariable(f.Body().Node(), name)
}

// sparedBySet gives the path of what a condition shows to be unset where it is as asked: the
// next statement may fill it.
func (a *Analyzer) sparedBySet(cond ast.Expr, set bool) string {
	cond, truthy := unnegated(cond, set)
	tested, ok := ast.As[ast.Isset](cond)
	if !ok || truthy || tested.Vars().Len() != 1 || !steady(tested.Vars().At(0)) {
		return token.TextNone
	}
	return a.pathKey(tested.Vars().At(0))
}

// sparedBySaving gives the path of what a statement copies to a variable, which still holds
// it when the next statement writes it over.
func (a *Analyzer) sparedBySaving(st ast.Stmt, s *scope) string {
	as, ok := assignedAlone(st)
	if !ok || !steady(as.Value()) || !isProperty(itemRoot(as.Value())) {
		return token.TextNone
	}
	v, ok := ast.As[ast.Variable](as.Target())
	if !ok || s.reachedElsewhere(ast.VariableName(a.src.Text, v)) || a.mentions(as.Value().Node(), []string{ast.VariableName(a.src.Text, v)}) {
		return token.TextNone
	}
	return a.pathKey(as.Value())
}

func assignedAlone(st ast.Stmt) (ast.Assign, bool) {
	e, ok := ast.As[ast.ExprStmt](st)
	if !ok {
		return ast.Assign{}, false
	}
	as, ok := ast.As[ast.Assign](e.Expr())
	return as, ok && as.Op() == token.Equals && !as.ByRef()
}

// takesSpared notes the target of a statement that writes what the one before it spared.
func (a *Analyzer) takesSpared(st ast.Stmt, spared string, s *scope) {
	if spared == token.TextNone {
		return
	}
	if as, ok := assignedAlone(st); ok && steady(as.Target()) && a.pathKey(as.Target()) == spared && (writtenOut(as.Value()) || a.leavesAlone(as, s)) {
		a.flow.fresh = as.Target().ID()
	}
}

// leavesAlone tells whether the value of an assignment cannot write its target, an item of a
// variable that no other code reaches.
func (a *Analyzer) leavesAlone(as ast.Assign, s *scope) bool {
	alone := itemRoot(as.Target()).Kind() == ast.KindVariable
	ast.Walk(as.Target().Node(), func(n ast.Node) bool {
		if v, ok := ast.As[ast.Variable](n); ok {
			name := ast.VariableName(a.src.Text, v)
			alone = alone && !s.reachedElsewhere(name) && !a.writesVariable(as.Value().Node(), name)
		}
		return alone
	})
	return alone
}

// keepsHeld tells whether a value is made of the variable that it is assigned to, so that the
// variable goes on holding all it held.
func (a *Analyzer) keepsHeld(target, value ast.Expr, s *scope) bool {
	v, ok := ast.As[ast.Variable](target)
	if !ok {
		return false
	}
	name := ast.VariableName(a.src.Text, v)
	itself := func(e ast.Expr) bool {
		v, ok := ast.As[ast.Variable](e)
		return ok && ast.VariableName(a.src.Text, v) == name
	}
	switch value.Kind() {
	case ast.KindCast:
		held, ok := s.get(name)
		c := ast.Narrow[ast.Cast](value)
		return ok && c.Token() == token.ArrayCast && itself(c.Operand()) && a.allOf(held.typ, func(atom types.Type) bool {
			return isArray(atom) || isScalar(atom) || isNull(atom)
		})
	case ast.KindArray:
		if items := ast.Narrow[ast.Array](value).Items(); items.Len() == 1 {
			item := items.At(0)
			return !item.IsNil() && !item.Unpack() && !item.ByRef() && itself(item.Value())
		}
	}
	return false
}

// writtenOut tells whether a value is made of nothing but variables and literals, for which no
// other code runs.
func writtenOut(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindVariable, ast.KindLiteral, ast.KindConstFetch:
		return true
	case ast.KindArray:
		for _, item := range ast.Narrow[ast.Array](e).Items().All() {
			if item.IsNil() || item.Unpack() || item.ByRef() || !item.Key().IsNil() && !writtenOut(item.Key()) || !writtenOut(item.Value()) {
				return false
			}
		}
		return true
	}
	return false
}

// introduces tells whether a target is a variable that nothing has written yet.
func (a *Analyzer) introduces(target ast.Expr, s *scope) bool {
	v, ok := ast.As[ast.Variable](target)
	if !ok || a.fn.body.IsNil() {
		return false
	}
	name := ast.VariableName(a.src.Text, v)
	return s.find(name) < 0 && !s.mayHold(name)
}

// initializes tells whether a constructor gives a typed property its first value: it holds
// nothing before, as the constructor did no more with its object yet than to use other
// properties.
func (a *Analyzer) initializes(as ast.Assign) bool {
	if !a.fn.head.constructs || a.inClosure() || len(a.exits) > 0 || as.ByRef() || a.rec == nil && !a.forgetsRan() {
		return false
	}
	name, ok := a.ownFetched(as.Target())
	if !ok {
		return false
	}
	look, ok := a.fn.class.Property(name)
	if !ok || !ownCode(a.fn.class, look) || !startsUnset(look.Member()) || look.Member().Native().IsNil() {
		return false
	}
	first := true
	fetched := a.receiversHeld[:0]
	ast.Walk(a.fn.body.Node(), func(n ast.Node) bool {
		if !first || n.Span().Start >= as.Span().End {
			return false
		}
		switch n.Kind() {
		case ast.KindPropertyFetch:
			p := ast.Narrow[ast.PropertyFetch](n)
			if codex.IsThis(p.Object(), a.src.Text) {
				other, named := codex.PropertyName(p, a.src.Text)
				first = named && (other != name || n.ID() == as.Target().ID())
				fetched = append(fetched, p.Object().ID())
			}
		case ast.KindVariable:
			first = !codex.IsThis(ast.Narrow[ast.Expr](n), a.src.Text) || slices.Contains(fetched, n.ID())
		case ast.KindStaticCall, ast.KindInclude, ast.KindEval, ast.KindGoto:
			first = false
		}
		return first
	})
	a.receiversHeld = fetched
	return first
}

// ownFetched gives the name of the property of $this that an expression fetches.
func (a *Analyzer) ownFetched(e ast.Expr) (string, bool) {
	p, ok := ast.As[ast.PropertyFetch](e)
	if !ok || !codex.IsThis(p.Object(), a.src.Text) {
		return token.TextNone, false
	}
	return codex.PropertyName(p, a.src.Text)
}

// holdsDefaults notes the default values that the properties of a new object hold which no
// constructor wrote, where their types leave open what a write to them destroys.
func (a *Analyzer) holdsDefaults(as ast.Assign, made types.Type, s *scope) {
	v, ok := ast.As[ast.Variable](as.Target())
	if !ok || !a.forgetsAliases() || as.Value().Kind() != ast.KindNew || made.IsNil() || !a.madePlainly(made) {
		return
	}
	k, _ := a.classNamed(made.Class())
	object := ast.VariableName(a.src.Text, v)
	for look := range k.Members() {
		m := look.Member()
		if m.Kind() != symbols.Property || m.Origin() != codex.Declared || m.Flags()&symbols.Static != 0 || m.Stated()&codex.HookedProperty != 0 || !a.holdsUnnamed(a.orMixed(a.expand(a.memberType(look))), 0) {
			continue
		}
		if held := a.expand(a.arena.Import(a.defaultOf(m))); !held.IsNil() && !unresolved(held) {
			s.setPath(a.arena.Text(object, pathSeparator, look.Name()), certain(held))
		}
	}
}

// onlyCaptures tells whether a value names the variable that it is assigned to only to capture
// it in closures that do not write it: the variable holds nothing yet when it is assigned.
func (a *Analyzer) onlyCaptures(as ast.Assign) bool {
	name := ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](as.Target()))
	only := true
	ast.Walk(as.Value().Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure:
			only = only && !a.writesVariable(ast.Narrow[ast.Closure](n).Body().Node(), name)
			return false
		case ast.KindVariable:
			only = only && ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](n)) != name
		}
		return only
	})
	return only
}

// writesVariable tells whether code may write a variable or an item in it, or lets other code
// do so.
func (a *Analyzer) writesVariable(code ast.Node, name string) bool {
	writes := false
	written := func(target ast.Expr) {
		v, ok := ast.As[ast.Variable](offsetBase(target))
		writes = writes || ok && ast.VariableName(a.src.Text, v) == name
	}
	ast.Walk(code, func(n ast.Node) bool {
		writes = writes || a.opensScope(n)
		codex.WriteTargets(n, written)
		a.argumentsLent(n, written, written)
		switch n.Kind() {
		case ast.KindClosureUse:
			if use := ast.Narrow[ast.ClosureUse](n); use.ByRef() {
				written(use.Var().Expr())
			}
		case ast.KindStaticVar:
			written(ast.Narrow[ast.StaticVar](n).Var().Expr())
		case ast.KindCatch:
			written(ast.Narrow[ast.Catch](n).Var().Expr())
		}
		return !writes && !isDeclaration(n)
	})
	return writes
}

// untouched tells whether a variable holds an object as `new` made it of a class without a
// constructor: no property of it can hold an object, as the variable is only assigned such
// objects and unset.
func (a *Analyzer) untouched(target ast.Expr, held types.Type) bool {
	v, ok := ast.As[ast.Variable](target)
	if !ok || !a.allOf(held, a.madePlainly) || a.fn.lambda != noLambda || a.fn.body.IsNil() || a.bodyReachesOutside() {
		return false
	}
	if a.fn.found.touched == nil {
		a.fn.found.touched = a.variablesTouched(a.fn.body)
	}
	return !a.fn.found.touched[ast.VariableName(a.src.Text, v)]
}

// variablesTouched names the variables with which a body does more than to assign them new
// objects and to unset them.
func (a *Analyzer) variablesTouched(body ast.Block) map[string]bool {
	a.searches(body.Node())
	touched, bare := map[string]bool{}, map[ast.NodeID]bool{}
	ast.Walk(body.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindAssign:
			if as := ast.Narrow[ast.Assign](n); as.Value().Kind() == ast.KindNew && as.Op() == token.Equals {
				bare[as.Target().ID()] = true
			}
		case ast.KindUnset:
			for _, v := range ast.Narrow[ast.Unset](n).Vars().All() {
				bare[v.ID()] = true
			}
		case ast.KindVariable:
			if !bare[n.ID()] {
				touched[ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](n))] = true
			}
		}
		return true
	})
	return touched
}

// madePlainly tells whether an object is of exactly one class, which has neither a
// constructor nor a destructor and is not builtin.
func (a *Analyzer) madePlainly(atom types.Type) bool {
	if atom.Kind() != types.KindNamed || !atom.Instance() {
		return false
	}
	k, ok := a.classNamed(atom.Class())
	if !ok || a.inheritsUnknown(k) || a.cb.Builtin(k.Decl().File()) || destructs(k) {
		return false
	}
	_, constructs := k.Method(token.TextConstructor)
	return !constructs
}

// releasedValue is what is known of a value without evaluating the code that names it.
func (a *Analyzer) releasedValue(target ast.Expr, s *scope) types.Type {
	if p, ok := ast.As[ast.StaticPropertyFetch](target); ok {
		return a.staticReleased(p, s)
	}
	if key, ok := a.stateKey(target); ok {
		if held, ok := s.get(key); ok {
			return held.typ
		}
	}
	switch target.Kind() {
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](target)
		if d.Dim().IsNil() {
			return types.Type{}
		}
		if held, ok := a.globalHeld(d, s); ok {
			return held.typ
		}
		if array := a.releasedValue(d.Array(), s); !array.IsNil() {
			return a.releasedItem(array, d.Dim())
		}
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](target)
		if name, named := codex.PropertyName(p, a.src.Text); named {
			return a.propertyOfEach(a.releasedValue(p.Object(), s), name)
		}
	}
	return types.Type{}
}

// staticReleased gives what a static property is known to hold, or what its declared type lets
// it hold.
func (a *Analyzer) staticReleased(p ast.StaticPropertyFetch, s *scope) types.Type {
	name, named := ast.As[ast.Variable](p.Name())
	if !named {
		return types.Type{}
	}
	a.quiet++
	class, known := a.class(p.Class(), s)
	a.quiet--
	property := ast.VariableName(a.src.Text, name)
	var declaring codex.Class
	declared := false
	if known {
		declaring, declared = a.staticDeclaring(class.class, property)
	}
	of := staticWrite{declaring: declaring, property: property}
	if key, ok := a.pathOf(p.Expr()); ok {
		if held, ok := s.get(key); ok {
			if declared {
				a.objectKept(of, held.typ)
			}
			return held.typ
		}
	}
	if !declared {
		return types.Type{}
	}
	if objects := a.objectsForgotten(of); !objects.IsNil() {
		return objects
	}
	look, _ := class.class.Property(property)
	if look.Member().Type().IsNil() {
		return types.Type{}
	}
	return a.expand(a.memberType(look))
}

// releasedItem gives what an array holds under an offset: null where nothing is there.
func (a *Analyzer) releasedItem(array types.Type, dim ast.Expr) types.Type {
	key, literal := a.literalOffset(dim)
	if !literal {
		return a.itemTypes(array)
	}
	arrays := a.filter(array, isArray)
	if arrays.Kind() == types.KindNever {
		return types.Type{}
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range arrays.Atoms() {
		item, ok := a.arrayElement(atom, key)
		if !ok {
			item = a.arena.Null()
		}
		a.typeBuf = append(a.typeBuf, item)
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

// unknownDestroyed notes that a value which is let go may be or hold an object of a class that
// is not known, whose destructor may do anything. Of code that is followed followedRelease
// tells this.
func (a *Analyzer) unknownDestroyed(held types.Type) {
	foreign := !a.fn.foreign && a.asksForeign(a.within)
	if !foreign && !a.forgetsAliases() || !a.holdsUnnamed(held, 0) {
		return
	}
	a.foreign.implicitly = a.foreign.implicitly || foreign
	a.ranImplicitly = a.ranImplicitly || a.forgetsAliases()
}

// holdsUnnamed tells whether a value may be an object of a class that is not known, or an array
// or an object that holds one.
func (a *Analyzer) holdsUnnamed(t types.Type, depth int) bool {
	if a.anyUnnamedObject(t) || a.anyOf(t, a.reachesUnnamed) {
		return true
	}
	if depth == deepestLeaves {
		return false
	}
	for atom := range t.Atoms() {
		if !isArray(atom) {
			continue
		}
		if atom.Kind() != types.KindShape || atom.Unsealed() {
			if a.holdsUnnamed(a.orMixed(atom.Value()), depth+1) {
				return true
			}
		}
		if atom.Kind() != types.KindShape {
			continue
		}
		for item := range atom.Elems() {
			if a.holdsUnnamed(item.Value(), depth+1) {
				return true
			}
		}
	}
	return false
}

func isTraversable(atom types.Type) bool {
	return atom.Kind() == types.KindIterable || atom.Kind() == types.KindNamed && strings.EqualFold(atom.Class(), token.TextTraversable)
}

func (a *Analyzer) spreadRuns(array ast.Array, mark int, s *scope) {
	evaluated := a.evaluationsInTurn(mark)
	for _, item := range array.Items().All() {
		if !item.IsNil() && item.Unpack() {
			spread := a.heldAmong(item.Value(), evaluated, s)
			a.traversalRuns(spread, readsKeys, item.Span())
			a.traversedWhole(item.Value(), spread, s)
			a.generatorRan(item.Value(), spread, s)
		}
	}
}

func (a *Analyzer) heldOperand(e ast.Expr, mark int, s *scope) types.Type {
	return a.heldAmong(e, func(e ast.Expr) (evaluation, bool) { return a.evaluation(e, mark) }, s)
}

func (a *Analyzer) heldAmong(e ast.Expr, evaluated func(ast.Expr) (evaluation, bool), s *scope) types.Type {
	if ev, ok := evaluated(e); ok {
		return a.followedType(ev)
	}
	if v, ok := ast.As[ast.Variable](e); ok {
		held, _ := s.get(ast.VariableName(a.src.Text, v))
		return held.typ
	}
	return types.Type{}
}

func (a *Analyzer) readRuns(e ast.Expr, mark int, s *scope) {
	switch whole := e.ID() == a.testedWhole; {
	case a.undefinedRead == issetRead && whole:
		a.accessRuns(e, accessTest, mark, s)
	case a.undefinedRead == issetRead:
		a.accessRuns(e, accessTest, mark, s)
		a.accessRuns(e, accessRead, mark, s)
	case a.undefinedRead.unsets() && whole:
		a.accessRuns(e, accessUnset, mark, s)
	default:
		a.accessRuns(e, accessRead, mark, s)
	}
}

func (a *Analyzer) accessRuns(e ast.Expr, by accessed, mark int, s *scope) {
	if !a.followsImplicitCalls() {
		return
	}
	defer a.leavesUse(a.entersUse(e.ID()))
	switch e.Kind() {
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](e)
		object := a.heldOperand(p.Object(), mark, s)
		if name, ok := codex.PropertyName(p, a.src.Text); ok {
			a.propertyRuns(p, object, name, by)
			return
		}
		names := constantNames(a.heldOperand(p.Name(), mark, s))
		if names.IsNil() {
			a.propertyRuns(p, object, token.TextNone, by)
			return
		}
		for name := range names.Atoms() {
			a.propertyRuns(p, object, name.Literal(), by)
		}
	case ast.KindArrayDimFetch:
		a.methodRuns(a.heldOperand(ast.Narrow[ast.ArrayDimFetch](e).Array(), mark, s), offsetMethods[by], e.Span())
	}
}

// propertyRuns is for a property whose name is none where it is computed.
func (a *Analyzer) propertyRuns(p ast.PropertyFetch, object types.Type, name string, by accessed) {
	method := propertyMethods[by]
	if codex.IsThis(p.Object(), a.src.Text) && a.fn.inClass && strings.EqualFold(a.fn.subject.name, method) {
		return
	}
	named := name != token.TextNone
	if !named {
		a.noteComputed(accessUses[by], object)
	} else {
		a.noteUnnamed(accessUses[by], object, name)
	}
	a.unknownRuns(object, method)
	a.eachObject(object, func(receiver types.Type, k codex.Class) {
		k = a.reachedOn(k, name, codex.Class.Property)
		held, ok := k.Property(name)
		if named && ok && a.visible(k, held, held.Visibility()) {
			a.noteUse(accessUses[by], k.Name(), held.Name())
			a.hookWrites(declaredOn(receiver, k, held), accessHooks[by])
			a.unsetRuns(receiver, k, name, method)
		} else if look, ok := k.Method(method); ok {
			a.implicitlyRun(declaredOn(receiver, k, look), p.Span())
		}
	})
}

// unsetRuns notes the method that PHP calls for a declared property once it is unset.
func (a *Analyzer) unsetRuns(receiver types.Type, k codex.Class, name, method string) {
	if !a.asksForeign(a.within) || !a.cb.MayBeUnset(k.Name(), name) {
		return
	}
	if look, ok := k.Method(method); ok {
		a.implicitlyWrites(declaredOn(receiver, k, look))
	}
	a.foreign.implicitly = a.foreign.implicitly || a.accessedBeneath(receiver, k)
}

// accessedBeneath tells whether an object may be of a subclass which has a method that PHP
// calls for a property that is unset.
func (a *Analyzer) accessedBeneath(receiver types.Type, k codex.Class) bool {
	return !receiver.Instance() && !a.cb.Final(k.Name()) && a.cb.SubclassAccesses(k.Name())
}

func (a *Analyzer) unnamedRuns(object types.Type, name, method string, at ast.Span) {
	if !a.reports(codes(UncaughtError)) {
		return
	}
	a.eachMethod(object, method, func(k codex.Class, look codex.Lookup) {
		if _, ok := k.Method(name); !ok {
			a.declaredThrows(a.inheritedThrows(look), calleeOn(k, look), at)
		}
	})
}

func (a *Analyzer) unnamedStaticRuns(k codex.Class, onThis bool, name string, at ast.Span) {
	a.unnamedRuns(a.arena.Named(k.Name(), types.Exact), name, magicCalls[unnamedStaticKind(k, onThis)], at)
}

func unnamedStaticKind(k codex.Class, onThis bool) CallKind {
	if _, ok := k.Method(magicCalls[MethodCall]); ok && onThis {
		return MethodCall
	}
	return StaticCall
}

// unnamedStaticWrites forgets what the handler of a static call of no method may write.
func (a *Analyzer) unnamedStaticWrites(k codex.Class, onThis bool, s *scope) {
	kind := unnamedStaticKind(k, onThis)
	switch look, ok := k.Method(magicCalls[kind]); {
	case !ok:
	case kind == MethodCall:
		a.unknownMethodCalled(s)
	default:
		a.staticStateWritten(k, look, s)
	}
}

func (a *Analyzer) methodRuns(object types.Type, method string, at ast.Span) {
	if a.followsImplicitCalls() {
		a.unknownRuns(object, method)
		a.eachDeclared(object, method, func(d declared) { a.implicitlyRun(d, at) })
	}
}

func (a *Analyzer) eachMethod(object types.Type, method string, visit func(k codex.Class, look codex.Lookup)) {
	a.eachReceived(object, method, func(k codex.Class, look codex.Lookup) {
		if !a.cb.Builtin(look.Member().File()) {
			visit(k, look)
		}
	})
}

func (a *Analyzer) eachReceived(object types.Type, method string, visit func(k codex.Class, look codex.Lookup)) {
	a.eachDeclared(object, method, func(d declared) { visit(d.class, d.look) })
}

func (a *Analyzer) eachDeclared(object types.Type, method string, visit func(d declared)) {
	a.eachObject(object, func(receiver types.Type, k codex.Class) {
		k = a.reachedOn(k, method, codex.Class.Method)
		if look, ok := k.Method(method); ok {
			visit(declaredOn(receiver, k, look))
		}
	})
}

func declaredOn(receiver types.Type, k codex.Class, look codex.Lookup) declared {
	return declared{member: look.Member(), look: look, class: k, receiver: receiver, kind: MethodCall, ok: true}
}

func (a *Analyzer) eachObject(object types.Type, visit func(receiver types.Type, k codex.Class)) {
	if object.IsNil() {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(object, a.typeBuf)
	for _, atom := range a.typeBuf[mark:] {
		if isIntersection(atom) {
			for part := range atom.Elems() {
				a.eachObject(part, visit)
			}
			continue
		}
		if atom.Kind() != types.KindNamed {
			continue
		}
		if k, ok := a.classNamed(atom.Class()); ok {
			visit(atom, k)
		}
	}
}

// traversal tells which methods of an iterator PHP calls besides those that move it.
type traversal uint8

const (
	countsItems traversal = iota
	readsItems
	readsKeys
)

func (a *Analyzer) traversalRuns(iterated types.Type, reads traversal, at ast.Span) {
	if iterated.IsNil() || !a.followsImplicitCalls() {
		return
	}
	iterator := iterated
	a.eachDeclared(iterated, methodGetIterator, func(d declared) {
		a.implicitlyRun(d, at)
		if !a.cb.Builtin(d.member.File()) {
			iterator = a.expand(a.arena.Import(d.member.Type()))
		}
	})
	for _, method := range iteratorMethods {
		if method != methodCurrent || reads != countsItems {
			a.methodRuns(iterator, method, at)
		}
	}
	if reads == readsKeys {
		a.methodRuns(iterator, methodKey, at)
	}
}

// builtinTraversal runs what a builtin function calls on what it iterates.
func (a *Analyzer) builtinTraversal(name string, args []argument) {
	if !traversingFunctions[name] || len(args) <= firstArg {
		return
	}
	reads := countsItems
	if name == functionIteratorToArray {
		reads = readsKeys
		if len(args) > secondArg && isFalse(args[secondArg].typ) == trinaryYes {
			reads = readsItems
		}
	}
	a.traversalRuns(args[firstArg].typ, reads, args[firstArg].span)
}

func (a *Analyzer) comparisonRuns(b ast.Binary, mark int, s *scope) {
	if op := b.Op(); !comparisonOperators[op] && op != token.IsEqual && op != token.IsNotEqual {
		return
	}
	a.comparedRuns(a.heldOperand(b.Left(), mark, s), a.heldOperand(b.Right(), mark, s), b.Span())
}

func (a *Analyzer) comparedRuns(l, r types.Type, at ast.Span) {
	if !a.followsImplicitCalls() || !a.mayHoldObject(l) && !a.mayHoldObject(r) {
		return
	}
	for depth := 0; depth <= deepestLeaves && !l.IsNil() && !r.IsNil(); depth++ {
		for _, pair := range [...][2]types.Type{{l, r}, {r, l}} {
			if a.anyOf(pair[0], stringLike) || a.anyUnnamedObject(pair[0]) {
				a.methodRuns(pair[1], token.TextToString, at)
			}
		}
		l, r = a.itemTypes(l), a.itemTypes(r)
	}
}

func (a *Analyzer) textRuns(accepted, given types.Type, at ast.Span) {
	if given.IsNil() || accepted.IsNil() || !a.followsImplicitCalls() {
		return
	}
	for atom := range given.Atoms() {
		if (atom.Kind() == types.KindNamed || a.unnamedObject(atom)) && a.anyOf(accepted, isPlainString) && !a.check.Contains(accepted, atom) {
			a.conversionRuns(atom, at)
		}
	}
}

// itemsFound is what itemTypes found last.
type itemsFound struct{ of, items types.Type }

func (a *Analyzer) itemTypes(t types.Type) types.Type {
	if a.lastItems.of == t {
		return a.lastItems.items
	}
	var items types.Type
	if arrays := a.filter(t, isArray); arrays.Kind() != types.KindNever {
		items = a.iteratedValue(arrays)
	}
	a.lastItems = itemsFound{of: t, items: items}
	return items
}

// convertsItems tells whether a function compares or casts the items it is given,
// which calls __toString().
func convertsItems(function string) bool {
	_, compares := comparedValuesOf[function]
	_, casts := castedArgumentsOf[function]
	_, mayCast := moreCastedArgumentsOf[function]
	return compares || casts || mayCast
}

// reachesObject tells whether a value may be an object or hold one in an array.
func (a *Analyzer) reachesObject(t types.Type) bool {
	for depth := 0; depth <= deepestLeaves && !t.IsNil(); depth++ {
		if !a.allOf(t, cannotHoldObject) {
			return true
		}
		t = a.itemTypes(t)
	}
	return !t.IsNil()
}

// hookWrites notes that a hook of a property runs that may change what is known of
// others. The hook runs for nothing but the property it belongs to.
func (a *Analyzer) hookWrites(d declared, hook hookKind) {
	if d.member.Stated()&hook.declared == 0 || a.fn.hooked == d.member.Name() {
		return
	}
	callee := Callee{Class: d.class.Name(), Name: a.hookName(hook, d.look.Name())}
	a.noteUse(UseImplicitCall, callee.Class, callee.Name)
	a.noteLeavingFrom(hook.of(d.member), callee)
	if !a.mattersImplicitly() {
		return
	}
	ran := a.hookRan(hook.of(d.member))
	if a.forgetsRan() {
		a.anyImplicitly(!d.receiver.Instance() && overridable(d.look) || !ran.plainly)
	}
	if a.forgetsAliases() {
		return
	}
	a.implicitlyWritten(implicitWrite{on: d.receiver, class: d.class, by: d.look.Name(), own: ownUse{properties: a.withProperties(propertySet{}, slices.Values(ran.writes))}})
}

// ranHook is what running the body of a hook does.
type ranHook struct {
	// plainly tells that it only reads, and asks no value for more than what it is.
	plainly bool
	writes  []string
}

func (a *Analyzer) hookRan(hook codex.Code) ranHook {
	if ran, known := a.ranHooks[hook]; known {
		return ran
	}
	var ran ranHook
	if a.readable(hook.File()) {
		in := a.fileInput(hook.File())
		body := bodyOf(in, hook)
		ran.plainly = codex.OnlyReadsIn(body, in.Src) && !codex.AsksValuesIn(body, in.Src) && !a.hookConverts(hook)
		ast.WalkOwnCode(body, func(n ast.Node) bool {
			codex.WriteTargets(n, func(target ast.Expr) {
				if state := codex.StateOf(target, token.TextThis, in.Src); state.Written == codex.WritesThis && state.Property != hook.Name() {
					ran.writes = addName(ran.writes, state.Property)
				}
			})
			return n.Kind() != ast.KindClosure && n.Kind() != ast.KindArrowFunction
		})
	}
	a.ranHooks[hook] = ran
	return ran
}

// hookConverts tells whether PHP makes a string of an object that a hook gives, as it does
// where the file does not declare strict types.
func (a *Analyzer) hookConverts(hook codex.Code) bool {
	return !hook.File().StrictTypes() && a.anyOf(a.arena.Import(hook.Type()), isString)
}

// convertedWhole follows what a function calls that converts a value and, if it goes
// within, all the value holds.
func (a *Analyzer) convertedWhole(t types.Type, by conversion, at ast.Span) {
	a.anyImplicitly(by.within && a.forgetsRan() && a.reachesObject(t))
	a.unknownRuns(t, by.method)
	for depth := 0; depth <= deepestLeaves && a.carriesObject(t, depth); depth++ {
		a.methodRuns(t, by.method, at)
		if !by.within {
			return
		}
		t = a.itemTypes(t)
	}
}

// mayHoldObject tells whether a type names an object, may be one, or is an array that may
// hold one.
func (a *Analyzer) mayHoldObject(t types.Type) bool {
	return a.carriesObject(t, 0) || a.asksForeign(a.within) && a.reachesObject(t)
}

// carriesObject tells whether a type names an object or an array that holds one.
func (a *Analyzer) carriesObject(t types.Type, depth int) bool {
	return !t.IsNil() && a.anyOf(t, func(atom types.Type) bool {
		switch atom.Kind() {
		case types.KindNamed, types.KindTemplate, types.KindConditional, types.KindRecursive, types.KindIntersection:
			return true
		case types.KindArray, types.KindList:
			return depth < deepestLeaves && a.carriesObject(atom.Value(), depth+1)
		case types.KindShape:
			for item := range atom.Elems() {
				if depth < deepestLeaves && a.carriesObject(item.Value(), depth+1) {
					return true
				}
			}
			return atom.Unsealed()
		}
		return false
	})
}

func (a *Analyzer) convertedRuns(d declared, args []argument, at ast.Span) {
	if !a.followsImplicitCalls() {
		return
	}
	for _, arg := range args {
		if arg.unpack {
			a.traversalRuns(arg.typ, readsKeys, arg.span)
		}
	}
	if d.kind != FunctionCall || !a.cb.Builtin(d.member.File()) {
		return
	}
	if converted, converts := convertingFunctions[d.member.Name()]; converts && len(args) > 0 {
		a.convertedWhole(args[firstArg].typ, converted, at)
	}
	a.builtinTraversal(d.member.Name(), args)
	compares := convertsItems(d.member.Name())
	from, written := formattedFrom[d.member.Name()]
	if !written {
		from, written = writtenFrom[d.member.Name()]
	}
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if !ok || !a.mayHoldObject(arg.typ) {
			continue
		}
		items := a.itemTypes(arg.typ)
		if compares {
			a.eachDeclared(arg.typ, token.TextToString, a.implicitlyWrites)
			a.eachDeclared(items, token.TextToString, a.implicitlyWrites)
			a.unknownRuns(arg.typ, token.TextToString)
			a.unknownRuns(items, token.TextToString)
		}
		if written && i >= from {
			a.conversionRuns(arg.typ, arg.span)
			a.conversionRuns(items, arg.span)
			continue
		}
		accepted := a.arena.Import(p.Type())
		if a.anyOf(accepted, isTraversable) {
			a.unknownRuns(arg.typ, token.TextNone)
			a.eachDeclared(arg.typ, methodGetIterator, a.implicitlyWrites)
			for _, method := range iteratorMethods {
				a.eachDeclared(arg.typ, method, a.implicitlyWrites)
			}
		}
		a.textRuns(accepted, arg.typ, arg.span)
		a.textRuns(a.itemTypes(accepted), items, arg.span)
	}
}
