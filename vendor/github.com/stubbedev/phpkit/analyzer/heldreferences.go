package analyzer

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	keptKey    = "\\kept\\"
	reboundKey = "\\rebound\\"
)

const parameterKey = "\\parameter\\"

const (
	msgPropertyKept   = "%s keeps a reference to %s, which is %s, and may write %s to it"
	msgKeptInstead    = "%s keeps a reference to its parameter $%s, which %s does not do"
	msgKeptByClosure  = "the closure keeps a reference to its parameter $%s, which the code that calls it cannot know"
	msgKeptByCallable = "%s keeps a reference to its parameter $%s, which the code that calls it as a callable cannot know"
)

const (
	functionMysqliBindResult = "mysqli_stmt_bind_result"
	functionOciBindByName    = "oci_bind_by_name"
	functionOciBindArray     = "oci_bind_array_by_name"
	functionOciDefineByName  = "oci_define_by_name"
	functionOldOciBind       = "ocibindbyname"
	functionOldOciDefine     = "ocidefinebyname"
	methodMysqliBindResult   = "mysqli_stmt::bind_result"
	methodPDOBindColumn      = "pdostatement::bindcolumn"
	methodPDOBindParam       = "pdostatement::bindparam"
)

var bindsVariables = map[string]bool{
	functionMysqliBindResult: true, functionOciBindByName: true, functionOciBindArray: true, functionOciDefineByName: true,
	functionOldOciBind: true, functionOldOciDefine: true, methodMysqliBindResult: true, methodPDOBindColumn: true, methodPDOBindParam: true,
}

func isKeptKey(name string) bool { return strings.HasPrefix(name, keptKey) }

func (s *scope) holdsKept() bool {
	for range s.kepts() {
		return true
	}
	return false
}

// kepts gives what references that code outside keeps were written.
func (s *scope) kepts() iter.Seq2[int, *variable] {
	return s.vars.markedAs(func(t *nameTable) []int { return t.kept }, isKeptKey)
}

func (s *scope) dropKept() {
	if s.holdsKept() {
		s.vars.dropAs(keptByReference, isKeptKey)
	}
}

func (a *Analyzer) referencesKept(d declared, args []argument, s *scope) {
	if !d.ok {
		named, known := a.knownCallee(d.callable)
		if !known {
			return
		}
		d = named.declared()
	}
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if !ok {
			continue
		}
		if a.strict&StrictAliases == 0 {
			if p.Flags()&symbols.ByRef != 0 && a.keptBy(d, p) != 0 {
				a.exposeKept(arg.value, s)
			}
			continue
		}
		if p.Flags()&symbols.ByRef == 0 {
			a.capturesKept(d, p, arg.value, s)
			if callee, named := a.namedCallee(arg.typ); named && a.anyOf(a.arena.Import(p.Type()), isCallable) {
				a.callableKeeping(callee.declared(), arg.span)
			}
			continue
		}
		kept := a.keptBy(d, p)
		if kept == 0 {
			continue
		}
		written := a.anyWritten()
		if native := p.Native(); kept&keepsUntyped == 0 && !native.IsNil() {
			written = certain(a.boundNative(native, nil, callee{receiver: d.receiver, class: d.class}))
		}
		a.keep(arg.value, written, d, s)
	}
}

// exposeKept notes that a callee keeps a reference to a variable, or to an item in it.
func (a *Analyzer) exposeKept(lent ast.Expr, s *scope) {
	if v, ok := dimRoot(lent); ok && !codex.IsThis(v.Expr(), a.src.Text) && !a.peeking() {
		if name := ast.VariableName(a.src.Text, v); s.find(name) >= 0 {
			s.expose(name)
			a.fn.lentForGood = true
		}
	}
}

func (a *Analyzer) capturesKept(d declared, p codex.Param, given ast.Expr, s *scope) {
	closure, ok := ast.As[ast.Closure](given)
	if !ok || a.cb.Builtin(d.member.File()) && p.Doc()&codex.LaterInvoked == 0 || a.callsAtOnce(d, p) {
		return
	}
	for _, use := range closure.Uses().All() {
		if use.ByRef() {
			a.givenKept(ast.VariableName(a.src.Text, use.Var()), keeps|keepsUntyped, s)
		}
	}
}

func (a *Analyzer) keptBy(d declared, p codex.Param) handling {
	doc := p.Doc()
	switch {
	case a.cb.Builtin(d.member.File()):
		if bindsVariables[d.builtinName()] {
			return keeps | keepsUntyped
		}
		return 0
	case doc&codex.KeptUntyped != 0:
		return keeps | keepsUntyped
	case doc&codex.HandedOn != 0 && a.followsValues():
		if given := a.givenHandling(d); given != nil {
			if kept := given.handled(p.Name()) & (keeps | keepsUntyped); kept != 0 {
				return kept
			}
		}
	}
	if doc&codex.KeptByReference != 0 {
		return keeps
	}
	return 0
}

func (d declared) builtinName() string {
	if d.kind == FunctionCall {
		return strings.ToLower(d.member.Name())
	}
	return strings.ToLower(subject{class: d.look.Declaring().Name(), name: d.look.Name()}.String())
}

func (a *Analyzer) keep(lent ast.Expr, written valued, d declared, s *scope) {
	root, within := lent, false
	for root.Kind() == ast.KindArrayDimFetch {
		root, within = ast.Narrow[ast.ArrayDimFetch](root).Array(), true
	}
	v, ok := ast.As[ast.Variable](root)
	switch {
	case !ok:
		a.keptProperty(lent, root, written, d, s)
	case within:
		s.keepReference(s.arena.Text(ast.VariableName(a.src.Text, v), itemSuffix), written)
	default:
		name := ast.VariableName(a.src.Text, v)
		does := keeps
		if !written.certain() {
			does |= keepsUntyped
		}
		a.givenKept(name, does, s)
		s.keepReference(name, written)
	}
	if ok {
		a.slotsKept(lent, a.referredSlots(ast.VariableName(a.src.Text, v), s), written, d)
	}
}

func (a *Analyzer) anyWritten() valued { return documented(a.arena.Mixed(types.MixedAny)) }

// nothingKnown is what a variable holds that other code may have written, as opposed to one
// that is not there.
func nothingKnown() valued { return valued{doubted: true} }

func (v valued) nothingKnown() bool { return v.typ.IsNil() && v.doubted }

func (s *scope) keepReference(name string, written valued) {
	s.put(variable{name: s.arena.Text(keptKey, name), valued: written, path: true})
}

func (a *Analyzer) givenKept(name string, does handling, s *scope) {
	if a.fn.given == nil || a.peeking() {
		return
	}
	if s.bindsParameter(name) {
		a.fn.given.note(name, does)
	}
	if i := s.find(name); i >= 0 && s.vars.at(i).alias != 0 {
		for _, v := range s.vars.all() {
			if v.alias == s.vars.at(i).alias && v.name != name && s.bindsParameter(v.name) {
				a.fn.given.note(v.name, does)
			}
		}
	}
}

func (s *scope) bindParameter(name string) {
	s.put(variable{name: s.arena.Text(parameterKey, name), path: true})
}

func (s *scope) bindsParameter(name string) bool { return s.find(parameterKey+name) >= 0 }

func (a *Analyzer) keptProperty(lent, root ast.Expr, written valued, d declared, s *scope) {
	if a.peeking() {
		return
	}
	slots := a.handedSlots(root, s)
	if slot, ok := a.lentSlotOf(root, s); ok {
		slots = append(slots, slot)
	}
	a.slotsKept(lent, slots, written, d)
}

// slotsKept reports a callee that keeps a reference to what the offsets of an expression
// lead to in one of the slots that its root refers to.
func (a *Analyzer) slotsKept(lent ast.Expr, slots []lentSlot, written valued, d declared) {
	other := false
	for _, slot := range slots {
		slot, other = slot.item(lent, a), other || slot.other
		if _, refused := slot.refused(written.typ, a); refused {
			a.breach(KeptReference, lent.Span(), msgPropertyKept, d.subject(), lent.Span().Text(a.src.Text), slot.declared.Describe(), written.typ.Describe())
			return
		}
	}
	if other {
		a.breach(KeptReference, lent.Span(), msgOtherKept, d.subject(), lent.Span().Text(a.src.Text))
	}
}

func (a *Analyzer) keptWritten(s *scope) {
	a.keptWrittenBut(s, func(string) bool { return false })
}

// membersWritten lets only those of them be written that refer to a property.
func (a *Analyzer) membersWritten(s *scope) {
	a.keptWrittenBut(s, func(name string) bool {
		_, member := s.get(memberKey + name)
		return !member
	})
}

// keptWrittenBut lets the references that code outside keeps be written, but for those of
// variables of which it is known what they hold.
// Only StrictAliases tells of what may be anything then as mixed, the other rules know nothing.
func (a *Analyzer) keptWrittenBut(s *scope, known func(name string) bool) {
	var keptBuf [aliasBuffer]variable
	kept := keptBuf[:0]
	for _, v := range s.kepts() {
		kept = append(kept, *v)
	}
	for _, v := range kept {
		name, within := strings.CutSuffix(v.name[len(keptKey):], itemSuffix)
		held, ok := s.get(name)
		if !ok || known(name) {
			continue
		}
		join := a.unionOf
		if within {
			join = a.itemsJoined
		}
		written := held.with(v.valued, join)
		if isUnknown(v.typ) && !isUnknown(held.typ) && !a.forgetsAliases() {
			written = nothingKnown()
		}
		s.renew(name, written)
		a.keepFromVariables(name, held.valued, s)
		if held.maybe {
			s.possibly(name)
		}
	}
}

func (a *Analyzer) itemsJoined(array, written types.Type) types.Type {
	if array.IsNil() {
		return array
	}
	return a.arena.Map(array, func(atom types.Type) (types.Type, bool) {
		if !isArray(atom) {
			return atom, true
		}
		key, _ := a.keyValue(atom)
		return a.revalued(atom, key, func(value types.Type) types.Type { return a.unionOf(value, written) }), true
	})
}

// expose notes that code outside of the body may hold a reference to a variable as well.
func (s *scope) expose(name string) {
	s.vars.names.exposed = true
	s.vars.edit(s.find(name)).exposed = true
}

// conceal notes that no code outside of the body holds a reference to a variable.
func (s *scope) conceal(name string) {
	at := s.find(name)
	s.vars.edit(at).exposed = false
	s.vars.disarm(at)
}

// escape notes that a closure which may outlive its call refers to a variable.
func (s *scope) escape(name string) {
	if i := s.find(name); i >= 0 {
		s.vars.edit(i).escaped = true
	}
}

// reachedElsewhere tells whether other code than this body and a closure that runs at once
// may refer to a variable.
func (s *scope) reachedElsewhere(name string) bool {
	held, ok := s.get(name)
	return ok && (held.exposed || held.escaped || held.alias != 0)
}

// exposedWritten lets a call write to what code outside of the body may refer to: what is
// known of it is doubted, and forgotten with StrictAliases.
func (a *Analyzer) exposedWritten(s *scope) {
	if s.vars.count(exposedVariable) == 0 {
		return
	}
	var atBuf [aliasBuffer]int
	exposed := atBuf[:0]
	for at := range s.vars.of(exposedVariable) {
		exposed = append(exposed, at)
	}
	for _, at := range exposed {
		name := s.vars.at(at).name
		if a.lentAlone(name) {
			continue
		}
		if a.strict&StrictAliases != 0 {
			s.set(name, s.vars.at(at).with(a.exposedType(name), a.unionOf))
			continue
		}
		a.doubtThroughout(name, s)
	}
	for _, at := range exposed {
		s.vars.disarm(at)
	}
}

// doubtThroughout doubts what a key holds and all that is known beneath it.
func (a *Analyzer) doubtThroughout(name string, s *scope) {
	s.doubt(name)
	s.vars.undoubtedUnder(name, func(at int) { s.vars.doubt(at) })
	a.flow.doubts = true
}

// exposedType gives what code outside of the body may write to a variable. That of a static
// one is known, as nothing but its function names it, and that of a captured one where the
// function that has it lists what is written to it.
func (a *Analyzer) exposedType(name string) valued {
	for i := range a.fn.head.captures {
		if a.fn.head.captures[i].variable == name {
			return a.fn.head.captures[i].valued
		}
	}
	for i := range a.fn.statics {
		if v := &a.fn.statics[i]; v.name == name && !v.declared.IsNil() {
			return documented(a.staticHeld(name, v.declared).typ)
		}
	}
	switch {
	case slices.Contains(a.fn.globals, name):
		return a.globalType(name)
	case superglobals[name]:
		return a.superglobalType(name)
	}
	return a.anyWritten()
}

func (a *Analyzer) superglobalType(name string) valued {
	return certain(a.global(name, a.explicitMixedArray()))
}

// superglobalHeld gives what a superglobal holds where nothing is known of it yet. From then on
// other code may write to it.
func (a *Analyzer) superglobalHeld(name string, s *scope) valued {
	held := a.superglobalType(name)
	s.set(name, held)
	s.expose(name)
	return held
}

// globalType gives what a global variable holds where nothing more is known of it.
func (a *Analyzer) globalType(name string) valued {
	return documented(a.annotated(name, a.global(name, a.arena.Mixed(types.MixedAny))))
}

// leavesLiteral tells whether a call of a closure is certain to write a literal to what it
// captured by reference.
func (a *Analyzer) leavesLiteral(lambda ast.Expr) bool {
	c, ok := ast.As[ast.Closure](lambda)
	if !ok {
		return false
	}
	for _, use := range c.Uses().All() {
		if _, left := a.literalLeft(c, use); left {
			return true
		}
	}
	return false
}

func (a *Analyzer) literalLeft(c ast.Closure, use ast.ClosureUse) (ast.Expr, bool) {
	if !use.ByRef() {
		return ast.Expr{}, false
	}
	return codex.LeavesInReference(c, ast.VariableName(a.src.Text, use.Var()), a.src.Text)
}

// lambdaCalled gives the lambda that a callee is certain to hold.
func (a *Analyzer) lambdaCalled(callee ast.Expr, s *scope) ast.Expr {
	if v, ok := ast.As[ast.Variable](callee); ok {
		if held, known := s.get(ast.VariableName(a.src.Text, v)); known && held.alias != 0 {
			return ast.Expr{}
		}
	}
	return a.held(callee, s)
}

// literalsLeft gives what a closure captured the literals that it leaves there, after a call.
func (a *Analyzer) literalsLeft(lambda ast.Expr, s *scope) {
	c, ok := ast.As[ast.Closure](lambda)
	if !ok || s.references.live() > 0 {
		return
	}
	for _, use := range c.Uses().All() {
		left, ok := a.literalLeft(c, use)
		if !ok {
			continue
		}
		name := ast.VariableName(a.src.Text, use.Var())
		held, known := s.get(name)
		kept, captured := s.get(s.arena.Text(keptKey, name))
		if !known || held.alias != 0 || !captured || kept.maybe || s.find(reboundKey+name) >= 0 {
			continue
		}
		a.mayThrow(s)
		a.quiet++
		s.renew(name, certain(a.expr(left, s)))
		a.quiet--
	}
}

func (s *scope) letGo(name string) {
	if i := s.find(name); i >= 0 && (s.vars.at(i).exposed || s.vars.at(i).escaped) {
		v := s.vars.edit(i)
		v.exposed, v.escaped = false, false
		s.vars.disarm(i)
	}
	if s.vars.count(markedVariable) == 0 {
		return
	}
	if s.find(keptKey+name) >= 0 {
		s.put(variable{name: s.arena.Text(reboundKey, name), path: true})
	}
	for _, key := range [...]string{parameterKey + name, handedKey + name, handedNativeKey + name, handedOtherKey + name, memberKey + name, keptKey + name, keptKey + name + itemSuffix} {
		if i := s.find(key); i >= 0 {
			s.vars.remove(i)
		}
	}
}

func (a *Analyzer) arrayKept(value ast.Expr, s *scope) {
	if s.references.live() == 0 || a.strict&StrictAliases == 0 || a.peeking() {
		return
	}
	var nameBuf [aliasBuffer]string
	for _, name := range a.appendLent(nameBuf[:0], value, s) {
		a.keepMixed(name, s)
	}
}

func (a *Analyzer) keepMixed(name string, s *scope) {
	if isSharedCellKey(name) {
		return
	}
	a.givenKept(name, keeps|keepsUntyped, s)
	s.keepReference(name, a.anyWritten())
}

func (a *Analyzer) overrideKeeping(o *overriding) {
	if a.strict&StrictAliases == 0 || a.quiet > 0 || constructor(o.look.Member()) || o.look.Declaring().Name() != o.k.Name() {
		return
	}
	m, inherited := o.look.Member(), o.prototype.look.Member()
	for i := range min(m.NumParams(), inherited.NumParams()) {
		p := m.Param(i)
		if p.Flags()&symbols.ByRef == 0 || a.keptBy(declared{member: m, look: o.look, class: o.k, kind: MethodCall, ok: true}, p) == 0 ||
			a.keptBy(declared{member: inherited, look: o.prototype.look, class: o.owner, kind: MethodCall, ok: true}, inherited.Param(i)) != 0 {
			continue
		}
		a.breach(KeptReference, o.head, msgKeptInstead, subject{class: o.k.Name(), name: o.look.Name()}, p.Name(), subject{class: o.owner.Name(), name: o.prototype.look.Name()})
	}
}

func (a *Analyzer) closureKeeping(c ast.Closure) {
	if a.strict&StrictAliases == 0 || a.peeking() {
		return
	}
	for _, p := range c.Params().All() {
		if p.ByRef() && codex.KeepsReference(c, p, a.src.Text) {
			a.breach(KeptReference, p.Span(), msgKeptByClosure, ast.VariableName(a.src.Text, p.Var()))
		}
	}
}

func (a *Analyzer) callableKeeping(d declared, at ast.Span) {
	if a.strict&StrictAliases == 0 || !d.ok || a.peeking() {
		return
	}
	for p := range d.member.Params() {
		if p.Flags()&symbols.ByRef != 0 && a.keptBy(d, p) != 0 {
			a.breach(KeptReference, at, msgKeptByCallable, d.subject(), p.Name())
		}
	}
}

// referencesLent lets a call write what the arrays that it is given hold references to.
func (a *Analyzer) referencesLent(d declared, args []argument, s *scope) {
	var lent []string
	for _, arg := range args {
		if arg.value.IsNil() {
			continue
		}
		lent = a.appendReferring(lent, arg.value)
		if s.references.live() > 0 && (arg.typ.IsNil() || a.anyOf(arg.typ, mayHoldItems)) {
			from := len(lent)
			if lent = a.appendLent(lent, arg.value, s); len(lent) > from && a.takesItemValues(d, args) {
				lent = append(lent[:from], a.withinItems(lent[from:], arg.value, s)...)
			}
		}
	}
	if len(lent) == 0 || a.leavesItems(d, args) {
		return
	}
	for _, name := range lent {
		if a.strict&StrictAliases == 0 {
			a.doubtThroughout(name, s)
			continue
		}
		s.assignCell(name, a.anyWritten())
		if !d.ok || !a.cb.Builtin(d.member.File()) {
			a.keepMixed(name, s)
		}
	}
}

// leavesItems tells whether a call writes no item of the arrays that it is given. Code that
// is not builtin may, also where it changes only its own copy: PHP keeps the references in it.
func (a *Analyzer) leavesItems(d declared, args []argument) bool {
	if !d.ok || !a.cb.Builtin(d.member.File()) || !a.keepsState(d, args) {
		return false
	}
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		switch {
		case !ok || !a.anyOf(a.arena.Import(p.Type()), isCallable), a.allOf(arg.typ, isNull), a.allOf(arg.typ, a.namesPureCallback):
		case arg.value.IsNil() || !isWrittenLambda(arg.value) || a.mayWriteItems(arg.value.Node()):
			return false
		}
	}
	return true
}

func (a *Analyzer) appendReferring(names []string, given ast.Expr) []string {
	array, ok := ast.As[ast.Array](given)
	if !ok {
		return names
	}
	for _, item := range array.Items().All() {
		if item.IsNil() {
			continue
		}
		if !item.ByRef() {
			names = a.appendReferring(names, item.Value())
			continue
		}
		root := item.Value()
		for root.Kind() == ast.KindArrayDimFetch {
			root = ast.Narrow[ast.ArrayDimFetch](root).Array()
		}
		if v, ok := ast.As[ast.Variable](root); ok && !codex.IsThis(root, a.src.Text) {
			names = append(names, ast.VariableName(a.src.Text, v))
		}
	}
	return names
}

func (a *Analyzer) capturesHeld(c ast.Closure, refs []written, s *scope) {
	for _, ref := range refs {
		if whole, items := codex.WritesReference(c, ref.variable, a.src.Text); whole || items {
			s.keepReference(ref.variable, ref.valued)
			s.watched.log.noteCaptured(ref, a.arena)
		}
	}
	if a.strict&StrictAliases == 0 {
		return
	}
	for _, use := range c.Uses().All() {
		if !use.ByRef() {
			a.arrayKept(use.Var().Expr(), s)
		}
	}
}

// capturesExposed notes what a closure writes that other code may run later: one that is
// handed on, or one that yields and writes while what it gave is iterated. A variable that
// refers to an item is not among them, as the array that has it would be doubted with it.
func (a *Analyzer) capturesExposed(c ast.Closure, refs []written, s *scope) {
	for _, ref := range refs {
		if len(s.slotsOf(ref.variable)) > 0 {
			continue
		}
		if whole, items := codex.WritesReference(c, ref.variable, a.src.Text); (whole || items) && s.find(ref.variable) >= 0 {
			s.expose(ref.variable)
		}
	}
}

func (a *Analyzer) arrowHolds(f ast.ArrowFunction, s *scope) {
	if s.references.live() == 0 || a.strict&StrictAliases == 0 {
		return
	}
	ast.Walk(f.Body().Node(), func(n ast.Node) bool {
		if v, ok := ast.As[ast.Variable](n); ok {
			a.arrayKept(v.Expr(), s)
		}
		return true
	})
}

func (a *Analyzer) appendLent(names []string, given ast.Expr, s *scope) []string {
	for _, r := range a.referencesGiven(given, s) {
		names = append(names, r.name)
	}
	return names
}

// withinItems leaves out the variables that the items of an array are references to and
// that hold no items themselves, which a callback that gets the value of an item leaves.
func (a *Analyzer) withinItems(lent []string, array ast.Expr, s *scope) []string {
	from := a.placesOf(array, s)
	return slices.DeleteFunc(lent, func(name string) bool {
		held, ok := s.get(name)
		if !ok || len(from) != 1 || a.anyOf(held.typ, mayHoldItems) {
			return false
		}
		return !slices.ContainsFunc(a.referencesInside(from[0].slot, s), func(r slotReference) bool {
			return r.name == name && (r.loose || r.deep || len(r.keys) > len(from[0].keys)+1)
		})
	})
}

// takesItemValues tells whether a builtin function gives the items of an array to a callback
// that is known to take none of them by reference, so that it writes no more than what is in
// those that hold items. PHP lets a callback of array_map() write what it takes by reference.
func (a *Analyzer) takesItemValues(d declared, args []argument) bool {
	if !d.ok || d.kind != FunctionCall || !a.cb.Builtin(d.member.File()) {
		return false
	}
	typing, gives := builtinClosureParams[d.builtinName()]
	return gives && len(args) > typing.arg && a.allOf(args[typing.arg].typ, func(callback types.Type) bool {
		if callback.Kind() != types.KindCallable || !callback.HasSignature() {
			return false
		}
		for i := range callback.Len() {
			if callback.At(i).ByRef() {
				return false
			}
		}
		return true
	})
}

func (a *Analyzer) lendsReferences(args ast.ArgList, s *scope) bool {
	if s.references.live() == 0 {
		return false
	}
	var nameBuf [aliasBuffer]string
	for _, arg := range args.Args().All() {
		if len(a.appendLent(nameBuf[:0], arg.Value(), s)) > 0 {
			return true
		}
	}
	return false
}

// globalHeld gives what an item of $GLOBALS holds that the body knows as a variable of its own.
func (a *Analyzer) globalHeld(d ast.ArrayDimFetch, s *scope) (variable, bool) {
	if v, ok := ast.As[ast.Variable](d.Array()); !ok || ast.VariableName(a.src.Text, v) != token.TextGlobals {
		return variable{}, false
	}
	name, literal := ast.StringValue(d.Dim(), a.src.Text)
	if !literal || !slices.Contains(a.fn.globals, name) {
		return variable{}, false
	}
	return s.get(name)
}

func (a *Analyzer) globalAssigned(target ast.Expr, value valued, s *scope) {
	if len(a.fn.globals) == 0 || a.strict&StrictAliases == 0 {
		return
	}
	d, ok := ast.As[ast.ArrayDimFetch](target)
	if !ok {
		return
	}
	for inner, nested := ast.As[ast.ArrayDimFetch](d.Array()); nested; inner, nested = ast.As[ast.ArrayDimFetch](d.Array()) {
		d, value = inner, documented(a.arena.Mixed(types.MixedAny))
	}
	if v, ok := ast.As[ast.Variable](d.Array()); !ok || ast.VariableName(a.src.Text, v) != token.TextGlobals {
		return
	}
	written, literal := ast.StringValue(d.Dim(), a.src.Text)
	for _, name := range a.fn.globals {
		switch {
		case !literal:
			s.set(name, documented(a.arena.Mixed(types.MixedAny)))
		case name == written:
			s.set(name, value)
		}
	}
}
