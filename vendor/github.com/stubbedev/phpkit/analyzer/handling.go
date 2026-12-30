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
	givenKey = "\\given\\"

	msgSpentLeft    = "%s is left holding %s, and whatever reads it next cannot use that"
	msgSpentHanded  = "%s hands on %s"
	msgSpentAgain   = "%s holds %s when the closure runs again"
	msgSpentInstead = "%s leaves its parameter $%s holding %s, which %s does not do"

	usedGenerator = "a generator that may have been iterated"
	shutResource  = "a resource that may be closed"
)

type handling uint16

const (
	rewinds handling = 1 << iota
	delegates
	advances
	finishes
	operates
	closes
	unsure
	partial
	keeps
	keepsUntyped
)

const (
	traverses        = rewinds | advances | finishes
	handlesGenerator = traverses | delegates
	handlesResource  = operates | closes
	handlesAnyhow    = handlesGenerator | handlesResource
	spends           = advances | finishes | closes
)

func (h handling) of(can handling) handling {
	does := h & can
	if does != 0 {
		does |= can&unsure | h&partial
	}
	return does
}

func (h handling) spent() string {
	if h&closes != 0 {
		return shutResource
	}
	return usedGenerator
}

type givenValue struct {
	name string
	does handling
	part handling
}

type givenValues struct{ all []givenValue }

func (g *givenValues) note(name string, does handling) {
	i := slices.IndexFunc(g.all, func(v givenValue) bool { return v.name == name })
	if i < 0 {
		i = len(g.all)
		g.all = append(g.all, givenValue{name: name})
	}
	if does&partial != 0 {
		g.all[i].part |= does &^ partial
		return
	}
	g.all[i].does |= does
}

func (v givenValue) all() handling {
	if v.part&^v.does != 0 {
		return v.does | v.part | partial
	}
	return v.does
}

func (g *givenValues) handled(name string) handling {
	i := slices.IndexFunc(g.all, func(v givenValue) bool { return v.name == name })
	if i < 0 {
		return 0
	}
	return g.all[i].all()
}

func (s *scope) give(name string) { s.giveAs(name, name) }

func (s *scope) giveAs(key, name string) {
	s.put(variable{name: s.arena.Text(givenKey, token.TextVariablePrefix, key), valued: certain(s.arena.StringLit(name)), path: true})
}

func (s *scope) giveInPart(key, name string) {
	s.put(variable{name: s.arena.Text(givenKey, token.TextVariablePrefix, key), valued: certain(s.arena.StringLit(name)), path: true, partly: true})
}

func (s *scope) givenAs(key string) (name string, does handling, ok bool) {
	i := s.findLabelled(givenKey, rootOf(key))
	if i < 0 {
		return token.TextNone, 0, false
	}
	if _, item, ok := splitItem(key); s.vars.at(i).partly || ok && item != everyItem {
		does = partial
	}
	return s.vars.at(i).typ.Literal(), does, true
}

func (a *Analyzer) followsValues() bool { return a.enabled.has(SpentValue) }

func (a *Analyzer) handleValue(key string, does handling, s *scope) {
	if a.peeking() || does&handlesAnyhow == 0 {
		return
	}
	var sharingBuf [aliasBuffer]aliasedObject
	for _, alias := range s.appendShared(sharingBuf[:0], key) {
		handled := does &^ partial
		if holdsMany(alias.key) && (alias.partly || does&partial != 0) {
			handled |= partial
		}
		if name, inPart, given := s.givenAs(alias.key); given && a.fn.given != nil {
			a.fn.given.note(name, handled&^s.met(alias.key, handled)&^unsure|inPart)
		}
		if does&unsure != 0 {
			continue
		}
		for _, state := range valueStates {
			switch {
			case does&state.entered == 0:
			case handled&partial != 0:
				s.enterStateInPart(state.key, alias.key)
			default:
				s.enterState(state.key, alias.key)
			}
		}
	}
}

func (s *scope) met(key string, does handling) handling {
	met := handling(0)
	for _, state := range valueStates {
		if does&state.breaks != 0 && (s.reachedWhole(state.key, key) || does&partial == 0 && s.reached(state.key, key)) {
			met |= state.breaks
		}
	}
	return met & does
}

const innerIteratorArg = 2

func (a *Analyzer) handleable(t types.Type) (does handling, depth int) {
	if t.IsNil() {
		return handlesAnyhow | unsure, 0
	}
	guessed := handling(0)
	for atom := range t.Atoms() {
		switch {
		case isUnknown(atom), atom.Kind() == types.KindObject:
			guessed = handlesAnyhow | unsure
		case isTemplate(atom):
			bound, _ := a.handleable(atom.Bound())
			if bound&unsure != 0 {
				guessed = bound
			} else {
				does |= bound
			}
		case a.mayGenerate(atom):
			does |= handlesGenerator
		case isResource(atom):
			does |= handlesResource
		case isArray(atom):
			_, value := a.keyValue(atom)
			if held, nested := a.handleable(value); held != 0 && held&unsure == 0 {
				does, depth = does|held, max(depth, nested+1)
			}
		}
	}
	if does == 0 {
		return guessed, 0
	}
	return does, depth
}

func (a *Analyzer) mayGenerate(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindIterable:
		return true
	case types.KindNamed:
		return strings.EqualFold(atom.Class(), token.TextGenerator) || a.cb.Extends(token.TextGenerator, atom.Class()) || a.rewindsGenerator(atom)
	}
	return false
}

// rewindsGenerator tells whether an iterator is one of those that hand each call on to another,
// which may be a generator.
func (a *Analyzer) rewindsGenerator(atom types.Type) bool {
	if !a.cb.Extends(atom.Class(), token.TextIteratorIterator) || a.cb.Extends(atom.Class(), token.TextNoRewindIterator) {
		return false
	}
	lifted, ok := a.cb.Lift(a.arena, atom, token.TextIteratorIterator)
	return ok && lifted.Len() > innerIteratorArg && a.anyOf(a.templateBounds(lifted.At(innerIteratorArg)), a.mayGenerate)
}

func (a *Analyzer) valuesHanded(d declared, args []argument, s *scope) {
	if !a.followsValues() {
		return
	}
	for i, arg := range args {
		if arg.unpack {
			a.traversedWhole(arg.value, arg.typ, s)
			continue
		}
		can, depth := a.handleable(arg.typ)
		if can &^= a.refusedByBody(d, args, i, depth); can&handlesAnyhow == 0 {
			continue
		}
		var keyBuf [aliasBuffer]string
		for _, key := range a.appendHolders(keyBuf[:0], arg.value, depth, s) {
			does := a.handling(d, args, i, s).of(can)
			if a.handsOnPart(arg.value) {
				does |= partial
			}
			does &^= a.refusedHandling(d, args, i, depth)
			a.valueHanded(key, does, arg.span, d, s)
		}
	}
	a.itemsMoved(d, args, s)
}

// refusedByBody gives what no body does with an argument that a parameter with such a native type
// takes by value: the call throws for a generator, a resource and an array with one, unless the
// type has room for them.
func (a *Analyzer) refusedByBody(d declared, args []argument, i, depth int) handling {
	if !d.ok || depth > 0 || a.cb.Builtin(d.member.File()) || d.member.Flags()&symbols.Abstract != 0 || !a.readable(d.member.File()) {
		return 0
	}
	p, ok := memberParam(d.member, i, args[i].name)
	if !ok || p.Flags()&symbols.ByRef != 0 || p.Native().IsNil() {
		return 0
	}
	native := a.arena.Import(p.Native())
	if takes, _ := a.handleable(native); takes != 0 || a.anyOf(native, isArray) {
		return 0
	}
	return handlesAnyhow
}

func (a *Analyzer) valueHanded(key string, does handling, at ast.Span, d declared, s *scope) {
	met := s.met(key, does)
	if met&rewinds != 0 {
		a.noteThrow(a.arena.Named(token.TextException, types.Exact), thrownTagged, at)
	}
	if met&delegates != 0 && does&rewinds == 0 {
		a.provenCaught(a.arena.Named(token.TextError, types.Exact), at)
	}
	if met&operates != 0 {
		a.unprovenCall(subject{name: d.subject()}, d.at)
	}
	a.handleValue(key, does, s)
}

func (a *Analyzer) appendHolders(keys []string, value ast.Expr, depth int, s *scope) []string {
	switch value.Kind() {
	case ast.KindArray:
		if depth == 0 {
			return keys
		}
		for _, item := range ast.Narrow[ast.Array](value).Items().All() {
			switch {
			case item.IsNil():
			case item.Unpack():
				keys = a.appendHolders(keys, item.Value(), depth, s)
			default:
				keys = a.appendHolders(keys, item.Value(), a.depthOf(item.Value(), depth-1, s), s)
			}
		}
		return keys
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](value)
		then := t.Then()
		if then.IsNil() {
			then = t.Cond()
		}
		return a.appendHolders(a.appendHolders(keys, then, depth, s), t.Else(), depth, s)
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](value)
		if b.Op() == token.Coalesce || b.Op() == token.Plus && depth > 0 {
			return a.appendHolders(a.appendHolders(keys, b.Left(), depth, s), b.Right(), depth, s)
		}
	case ast.KindCall:
		return a.appendPassedOn(keys, ast.Narrow[ast.Call](value), depth, s)
	}
	if key, ok := a.valueHolder(value); ok {
		keys = append(keys, itemsAt(key, depth))
	}
	return keys
}

func (a *Analyzer) depthOf(item ast.Expr, depth int, s *scope) int {
	if v, ok := ast.As[ast.Variable](item); ok {
		if held, ok := s.get(ast.VariableName(a.src.Text, v)); ok {
			_, depth = a.handleable(held.typ)
		}
	}
	return depth
}

func itemsAt(key string, depth int) string { return key + strings.Repeat(itemSuffix, depth) }

func (d declared) subject() string {
	switch {
	case !d.ok:
		return d.name
	case d.kind == FunctionCall:
		return d.member.Name()
	}
	return subject{class: d.class.Name(), name: d.look.Name()}.String()
}

func (a *Analyzer) valueHolder(e ast.Expr) (string, bool) {
	key, ok := a.stateKey(e)
	if ok && !strings.Contains(key, token.TextLeftParen) {
		return key, true
	}
	if d, item := ast.As[ast.ArrayDimFetch](e); item {
		if array, ok := a.valueHolder(d.Array()); ok {
			if d.Dim().IsNil() {
				return array + itemSuffix, true
			}
			return a.arena.Text(array, dimOpen, someItemOf(d.Dim().Span().Text(a.src.Text)), dimClose), true
		}
	}
	return token.TextNone, false
}

func (a *Analyzer) handling(d declared, args []argument, i int, s *scope) handling {
	if !d.ok {
		callee, ok := a.knownCallee(d.callable)
		if !ok {
			return handlesAnyhow
		}
		d = callee.declared()
	}
	p, ok := memberParam(d.member, i, args[i].name)
	if !ok {
		return handlesAnyhow
	}
	if a.cb.Builtin(d.member.File()) {
		return a.builtinHandling(d, args, i, p, s)
	}
	given := a.givenHandling(d)
	if given == nil {
		return handlesAnyhow
	}
	return given.handled(p.Name())
}

func (a *Analyzer) builtinHandling(d declared, args []argument, i int, p codex.Param, s *scope) handling {
	typ := a.arena.Import(p.Type())
	switch {
	case d.kind == FunctionCall && i == firstArg && traversingFunctions[d.member.Name()]:
		return traverses
	case d.kind == FunctionCall && i == closedArg && closesResource[d.member.Name()]:
		return handlesResource
	case a.anyOf(typ, closedResource):
		return 0
	case a.anyOf(typ, isResource):
		return operates
	case d.kind != FunctionCall && a.anyOf(a.templateBounds(typ), a.mayGenerate):
		return handlesGenerator
	case !a.anyOf(typ, isCallable):
		return a.callbacksHandling(d, args, s)
	}
	return 0
}

func (a *Analyzer) givenHandling(d declared) *givenValues {
	key := a.bodyKeyOf(d)
	if given, ok := a.given[key]; ok {
		return given
	}
	if d.member.Flags()&symbols.Abstract != 0 || !a.readable(d.member.File()) {
		return nil
	}
	if a.sharesBodies() {
		if given, ok := a.followShared(key, d); ok {
			if a.following == nil {
				a.given[key] = given
			}
			return given
		}
	}
	a.given[key] = &givenValues{}
	given := a.followGiven(d)
	a.given[key] = given
	return given
}

// bodyKeyOf names a body that does the same in each class that inherits it.
func (a *Analyzer) bodyKeyOf(d declared) followedKey {
	key := followedKeyOf(d)
	if d.kind == FunctionCall {
		return key
	}
	if declaring, ok := a.cb.Class(d.look.Declaring().Name()); ok && declaring.Decl().Kind() != symbols.Trait {
		key.class = declaring.Name()
	}
	return key
}

func (a *Analyzer) followGiven(d declared) *givenValues {
	defer a.enterFile(d.member.File())()
	defer a.leaveFollowed(a.enterFollowed())
	f, body, s, ok := a.followedEntry(d)
	if !ok {
		return nil
	}
	defer a.leaveBody(s)
	defer a.performAgain()()
	a.searches(body.Node())
	f.given = &givenValues{}
	for p := range d.member.Params() {
		s.give(p.Name())
		if p.Flags()&symbols.ByRef != 0 {
			s.bindParameter(p.Name())
		}
		if f.inClass && p.Flags()&symbols.Promoted != 0 {
			f.given.note(p.Name(), a.propertyHandling(f.class, p.Name()))
		}
	}
	a.body(f, body, s)
	return f.given
}

func (a *Analyzer) overrideHandling(o *overriding) {
	if !a.followsValues() || a.quiet > 0 || constructor(o.look.Member()) || o.look.Declaring().Name() != o.k.Name() || o.prototype.look.Member().Flags()&symbols.Abstract != 0 || o.prototype.look.Visibility() == symbols.Private {
		return
	}
	m, inherited := o.look.Member(), o.prototype.look.Member()
	if a.cb.Builtin(inherited.File()) || !anyParam(m, func(p codex.Param) bool {
		does, _ := a.handleable(a.arena.Import(p.Type()))
		return does != 0
	}) {
		return
	}
	own := a.givenHandling(declared{member: m, look: o.look, class: o.k, kind: MethodCall, ok: true})
	theirs := a.givenHandling(declared{member: inherited, look: o.prototype.look, class: o.owner, kind: MethodCall, ok: true})
	if own == nil || theirs == nil {
		return
	}
	for i := range min(m.NumParams(), inherited.NumParams()) {
		p := m.Param(i)
		can, _ := a.handleable(a.arena.Import(p.Type()))
		if more := own.handled(p.Name()) & can &^ theirs.handled(inherited.Param(i).Name()); more&spends != 0 {
			a.breach(SpentValue, o.head, msgSpentInstead, subject{class: o.k.Name(), name: o.look.Name()}, p.Name(), more.spent(), subject{class: o.owner.Name(), name: o.prototype.look.Name()})
		}
	}
}

func (a *Analyzer) spentHanded(e ast.Expr, held types.Type, s *scope) {
	if !a.followsValues() {
		return
	}
	can, depth := a.handleable(held)
	if can == 0 {
		return
	}
	var keyBuf [aliasBuffer]string
	holders := a.appendHolders(keyBuf[:0], e, depth, s)
	for _, key := range holders {
		if spent := s.spent(key) & can; spent != 0 {
			a.breach(SpentValue, e.Span(), msgSpentHanded, a.fn.subject, spent.spent())
		}
	}
	for _, key := range holders {
		a.handleValue(key, can, s)
	}
}

func (s *scope) spent(key string) handling {
	spent := handling(0)
	for _, state := range valueStates {
		if s.reached(state.key, key) {
			spent |= state.entered
		}
	}
	return spent
}

func (a *Analyzer) spentLeft(at ast.Span, s *scope) {
	if !a.followsValues() || a.fn.closure || a.peeking() || strings.EqualFold(a.fn.subject.name, token.TextDestructor) {
		return
	}
	for _, v := range s.vars.of(markedVariable) {
		state, key, ok := valueState(v.name)
		if ok && a.outlives(key) && (state.key != advancedKey || !a.onlyStepped(key)) && !a.reportedWithin(at, codes(SpentValue), at) {
			a.breach(SpentValue, at, msgSpentLeft, token.TextVariablePrefix+rootOf(key), state.entered.spent())
		}
	}
}

func rootOf(key string) string {
	for {
		array, _, ok := splitItem(key)
		if !ok {
			return key
		}
		key = array
	}
}

func (a *Analyzer) outlives(key string) bool {
	if name, _ := splitLabel(key); readsMember(key[len(name):]) || strings.Contains(key, token.TextDoubleColon) {
		return true
	}
	name := rootOf(key)
	return slices.Contains(a.fn.globals, name) || slices.ContainsFunc(a.fn.statics, func(v staticVar) bool { return v.name == name }) ||
		a.fn.references != nil && slices.ContainsFunc(a.fn.references.params, func(r reference) bool { return r.name == name })
}

func (a *Analyzer) itemsHandled(f ast.Foreach, left exit, s *scope) {
	_, depth := a.handleable(left.iterated)
	if !a.followsValues() || a.peeking() || depth == 0 || left.replaced {
		return
	}
	array, _ := a.valueHolder(f.Subject())
	var heldBuf [aliasBuffer]string
	holders := heldBuf[:0]
	if left.item != token.TextNone {
		holders = append(holders, itemsAt(left.item, depth-1))
	} else {
		holders = a.appendHolders(holders, f.Subject(), depth, s)
	}
	if spent := a.itemSpent(f, array, depth-1, s); spent != 0 {
		if left.broken || spent&^left.whole != 0 || a.handsOnPart(f.Subject()) {
			spent |= partial
		}
		for _, held := range holders {
			a.handleValue(held, spent, s)
		}
	}
	names := a.itemNames(f, array)
	for i := range names {
		names[i] = itemsAt(names[i], depth-1)
	}
	s.itemsKept(names, holders, left.added)
}

func (a *Analyzer) bodyEnded(st ast.Stmt, back *scope) {
	f, ok := ast.As[ast.Foreach](st)
	if !ok || !a.followsValues() {
		return
	}
	e := &a.exits[len(a.exits)-1]
	e.added = nil
	whole := handling(0)
	if _, depth := a.handleable(e.iterated); depth > 0 && !back.exited {
		array, _ := a.valueHolder(f.Subject())
		_, value := a.keyValue(e.iterated)
		for _, name := range a.itemNames(f, array) {
			item := itemsAt(name, depth-1)
			whole |= a.spentThroughout(name, value, back)
			e.again |= e.bound & back.spentOf(name, depth-1)
			e.added = back.appendAdded(e.added, item)
		}
	}
	if e.unrolled && e.judged {
		whole &= e.whole
	}
	e.whole, e.judged = whole, true
}

func (a *Analyzer) itemsAgain(f ast.Foreach, body *scope) {
	key, ok := a.valueHolder(f.Value())
	if !ok || !a.followsValues() {
		return
	}
	e := &a.exits[len(a.exits)-1]
	_, depth := a.handleable(e.iterated)
	for _, state := range valueStates {
		if depth > 0 && (e.again|e.some&e.whole)&state.entered != 0 {
			body.enterState(state.key, itemsAt(key, depth-1))
		}
	}
}

func (a *Analyzer) spentThroughout(key string, held types.Type, s *scope) handling {
	_, depth := a.handleable(held)
	spent := s.spentSurely(itemsAt(key, depth))
	if depth == 0 || spent != 0 {
		return spent
	}
	spent = spends
	for atom := range held.Atoms() {
		if atom.Kind() != types.KindShape || atom.Unsealed() {
			return 0
		}
		for item := range atom.Elems() {
			spent &= a.spentThroughout(s.arena.Text(key, dimOpen, itemText(item.Key()), dimClose), item.Value(), s)
		}
	}
	return spent
}

func (s *scope) spentOf(name string, depth int) handling {
	spent := handling(0)
	for _, state := range valueStates {
		if key := itemsAt(name, depth); s.inState(state.key, key) || s.anyInState(state.key, key, func(held string) bool { return strings.HasPrefix(held, name) }) {
			spent |= state.entered
		}
	}
	return spent
}

func (s *scope) spentSurely(key string) handling {
	spent := handling(0)
	for _, state := range valueStates {
		if i := s.findLabelled(state.key, key); i >= 0 && !s.vars.at(i).maybe && !s.vars.at(i).partly {
			spent |= state.entered
		}
	}
	return spent
}

func (s *scope) appendAdded(added []aliasedObject, name string) []aliasedObject {
	edges := s.pushAliases()
	for _, e := range edges {
		if to, ok := e.across(name); ok && !e.apart && strings.HasSuffix(to, itemSuffix) {
			added = append(added, aliasedObject{key: to, aliasTrust: e.aliasTrust})
		}
	}
	s.popAliases(edges)
	return added
}

func (s *scope) itemsKept(items, holders []string, added []aliasedObject) {
	var sharingBuf, keptBuf [aliasBuffer]string
	kept := keptBuf[:0]
	keep := func(key string) {
		key = s.throughout(key, func(item string) (string, bool) { return everyItem, !literalItem(item) })
		holds := func(known string) bool { return mayHoldOne(key, known) }
		if !slices.Contains(kept, key) && !slices.ContainsFunc(items, holds) && !slices.ContainsFunc(holders, holds) {
			kept = append(kept, key)
		}
	}
	for _, to := range added {
		keep(to.key)
	}
	for _, item := range items {
		for _, key := range s.appendSharing(sharingBuf[:0], item) {
			keep(key)
		}
	}
	for _, key := range kept {
		surely := slices.ContainsFunc(added, func(to aliasedObject) bool { return to.key == key && !to.partly })
		for _, held := range holders {
			if surely {
				s.repeatHeld(held, key)
			}
			s.tie(held, key, false)
		}
	}
}

func (a *Analyzer) itemNames(f ast.Foreach, array string) []string {
	names := make([]string, 0, 2)
	if v, ok := ast.As[ast.Variable](f.Value()); ok {
		names = append(names, ast.VariableName(a.src.Text, v))
	}
	if key, ok := ast.As[ast.Variable](f.Key()); ok && array != token.TextNone {
		names = append(names, a.variableDim(array, key))
	}
	return names
}

func (a *Analyzer) itemSpent(f ast.Foreach, array string, depth int, s *scope) handling {
	var spent handling
	for _, name := range a.itemNames(f, array) {
		spent |= s.spentOf(name, depth)
	}
	return spent
}

func (a *Analyzer) itemsHeld(f ast.Foreach, held types.Type, s *scope) (all, some handling) {
	_, depth := a.handleable(held)
	if !a.followsValues() || depth == 0 {
		return 0, 0
	}
	var heldBuf [aliasBuffer]string
	keys := a.appendHolders(heldBuf[:0], f.Subject(), depth, s)
	for _, item := range keys {
		for _, state := range valueStates {
			switch {
			case s.reachedWhole(state.key, item):
				all |= state.entered
			case s.reached(state.key, item):
				some |= state.entered
			}
		}
		if s.reached(repeatedKey, item) {
			some |= spends
		}
	}
	if array, ok := a.valueHolder(f.Subject()); ok {
		keys = s.appendLinkedItems(keys[:0], array)
	}
	if s.heldTwice(keys) {
		some |= spends
	}
	if a.handsOnPart(f.Subject()) {
		some = 0
	}
	return all, some
}

func (a *Analyzer) itemTaken(f ast.Foreach, value types.Type, s *scope) {
	key, ok := a.valueHolder(f.Value())
	if !ok || !a.followsValues() {
		return
	}
	e := &a.exits[len(a.exits)-1]
	array, walksHeld := a.valueHolder(f.Subject())
	if walksHeld && a.fn.given != nil {
		var sharingBuf [aliasBuffer]string
		for _, holder := range s.appendSharing(sharingBuf[:0], itemsAt(array, 1)) {
			name, does, given := s.givenAs(holder)
			if !given {
				continue
			}
			if does&partial != 0 || e.whole == 0 {
				s.giveInPart(key, name)
			} else {
				s.giveAs(key, name)
			}
			break
		}
	}
	if e.unrolled && walksHeld {
		return
	}
	if held := e.held | e.some&e.whole; held != 0 {
		_, depth := a.handleable(value)
		for _, state := range valueStates {
			if held&state.entered != 0 {
				s.enterState(state.key, itemsAt(key, depth))
			}
		}
	}
}

func (a *Analyzer) itemBound(f ast.Foreach, value types.Type, s *scope) {
	e := &a.exits[len(a.exits)-1]
	key, ok := a.valueHolder(f.Value())
	if !ok || e.item == token.TextNone {
		return
	}
	e.bound = 0
	_, depth := a.handleable(value)
	for _, state := range valueStates {
		switch {
		case !s.reached(state.key, itemsAt(e.item, depth)):
		case state.entered&closes != 0:
			s.enterState(state.key, itemsAt(key, depth))
		default:
			e.bound |= state.entered
		}
	}
}

func (a *Analyzer) itemReplaced(target ast.Expr, s *scope) {
	if !a.followsValues() || target.Kind() != ast.KindArrayDimFetch || ast.Narrow[ast.ArrayDimFetch](target).Dim().IsNil() {
		return
	}
	if array, ok := a.valueHolder(ast.Narrow[ast.ArrayDimFetch](target).Array()); ok {
		a.itemsReplaced(array, s)
	}
}

func (a *Analyzer) itemsReplaced(array string, s *scope) {
	s.forgetParts(array)
	for i := a.fn.exits; i < len(a.exits); i++ {
		if f, ok := ast.As[ast.Foreach](a.exits[i].stmt); ok {
			walked, held := a.valueHolder(f.Subject())
			a.exits[i].replaced = a.exits[i].replaced || held && walked == array
		}
	}
}

func (a *Analyzer) valueStored(target, value ast.Expr, held types.Type, s *scope) {
	a.textStored(target, value, held, s)
	a.itemReplaced(target, s)
	if !a.followsValues() || !a.anyOf(held, a.followedValue) {
		return
	}
	switch target.Kind() {
	case ast.KindArray, ast.KindList:
		a.itemsTaken(target, value, s)
		return
	}
	to, ok := a.valueHolder(target)
	if !ok {
		return
	}
	_, depth := a.handleable(held)
	if from, ok := a.valueHolder(value); ok && depth > 0 {
		a.itemsShared(from, to, held, depth, s)
		return
	}
	if depth > 0 || target.Kind() != ast.KindVariable || value.Kind() != ast.KindVariable {
		a.valueKept(to, value, depth, s)
	}
}

func (a *Analyzer) valueKept(to string, value ast.Expr, depth int, s *scope) {
	if array, ok := ast.As[ast.Array](value); ok && depth > 0 {
		eachItem(array.Items(), func(item ast.ArrayItem, position int) {
			if item.Unpack() {
				a.holdersKept(itemsAt(to, depth), item.Value(), depth, s)
				return
			}
			a.valueKept(s.itemKey(to, item, position, a.src.Text), item.Value(), a.depthOf(item.Value(), depth-1, s), s)
		})
		return
	}
	a.holdersKept(itemsAt(to, depth), value, depth, s)
}

func (a *Analyzer) ownItems(array string, value ast.Expr, held types.Type, s *scope) (items string, spent handling) {
	if !a.followsValues() || value.Kind() != ast.KindArray && value.Kind() != ast.KindCall || a.selects(value, s) {
		return token.TextNone, 0
	}
	_, depth := a.handleable(held)
	if depth == 0 {
		return token.TextNone, 0
	}
	items = itemsAt(array, depth)
	var fromBuf [aliasBuffer]string
	if !slices.Contains(a.appendHolders(fromBuf[:0], value, depth, s), items) {
		return token.TextNone, 0
	}
	for _, state := range valueStates {
		if s.reachedWhole(state.key, items) {
			spent |= state.entered
		}
	}
	return items, spent
}

func (a *Analyzer) holdersKept(to string, value ast.Expr, depth int, s *scope) {
	var fromBuf [aliasBuffer]string
	holders := a.appendHolders(fromBuf[:0], value, depth, s)
	whole := len(holders) == 1 && !a.handsOnPart(value)
	for i, from := range holders {
		if from == to && !slices.Contains(holders[:i], from) {
			continue
		}
		if a.outlives(to) {
			a.givenAway(from, a.keptIn(to), s)
		}
		if a.selects(value, s) {
			s.repeatHeld(from, to)
			s.tie(from, to, whole)
		} else {
			s.share(from, to, whole)
		}
	}
	if depth > 0 && a.repeatsValue(value) {
		s.enterState(repeatedKey, to)
	}
}

func (a *Analyzer) followedValue(atom types.Type) bool {
	if isArray(atom) {
		_, value := a.keyValue(atom)
		return a.anyOf(value, a.followedValue)
	}
	return a.mayGenerate(atom) || isResource(atom)
}

func (a *Analyzer) givenAway(key string, does handling, s *scope) {
	if name, _, given := s.givenAs(key); given && a.fn.given != nil && !a.peeking() {
		a.fn.given.note(name, does)
	}
}

func (a *Analyzer) captured(c ast.Closure, inner *scope) *givenValues {
	if given := a.parametersGiven(c.Params(), inner); !given && (!a.followsValues() || c.Uses().Len() == 0) {
		return nil
	}
	for _, use := range c.Uses().All() {
		inner.give(ast.VariableName(a.src.Text, use.Var()))
	}
	return &givenValues{}
}

func (a *Analyzer) capturesHandled(c ast.Closure, given *givenValues, s *scope) {
	if given == nil || a.peeking() {
		return
	}
	for _, use := range c.Uses().All() {
		a.captureHandled(ast.VariableName(a.src.Text, use.Var()), c.Span(), given, s)
	}
}

func (a *Analyzer) captureHandled(name string, at ast.Span, given *givenValues, s *scope) {
	held, ok := s.get(name)
	if !ok {
		return
	}
	can, depth := a.handleable(held.typ)
	key := itemsAt(name, depth)
	does := given.handled(name).of(can)
	if spent := s.spent(key) & can; spent != 0 {
		a.breach(SpentValue, at, msgSpentHanded, a.fn.subject, spent.spent())
	} else if does&spends != 0 && does&unsure == 0 && at != a.calledNow {
		a.breach(SpentValue, at, msgSpentAgain, token.TextVariablePrefix+name, does.spent())
	}
	a.handleValue(key, does, s)
}

func (a *Analyzer) arrowHandled(f ast.ArrowFunction, inner, s *scope) {
	if !a.followsValues() || a.peeking() {
		return
	}
	for _, v := range inner.vars.of(markedVariable) {
		state, key, ok := valueState(v.name)
		if !ok || s.inState(state.key, key) {
			continue
		}
		root, _ := splitLabel(key)
		if takes(f.Params(), root, a.src.Text) || s.find(root) < 0 {
			continue
		}
		s.enterState(state.key, key)
		if f.Span() != a.calledNow && !a.reportedWithin(f.Span(), codes(SpentValue), f.Span()) {
			a.breach(SpentValue, f.Span(), msgSpentAgain, token.TextVariablePrefix+root, state.entered.spent())
		}
	}
}

func (c namedCallee) declared() declared {
	d := declared{member: c.member, look: c.look, class: c.class, name: c.member.Name(), kind: FunctionCall, ok: true}
	if c.class != (codex.Class{}) {
		d.kind = MethodCall
	}
	return d
}

func (s *scope) itemStates(array string) []variable {
	var held []variable
	for _, v := range s.vars.of(markedVariable) {
		if (isValueStateKey(v.name) || isObjectAliasKey(v.name)) && indexedWhere(v.name, array, func(rest string) bool { return strings.HasPrefix(rest, dimOpen) }) {
			held = append(held, *v)
		}
	}
	return held
}

func (f function) end() ast.Span {
	body := f.body.Span()
	return ast.Span{Start: body.End - 1, End: body.End}
}

func (a *Analyzer) onlyStepped(key string) bool {
	object, name, ok := splitPropertyPath(key)
	if !ok || object != token.TextThis || a.walking.trait != (codex.Class{}) || !a.fn.inClass || a.walking.class != a.fn.class {
		return false
	}
	look, ok := a.fn.class.Property(name)
	if !ok || look.Visibility() != symbols.Private {
		return false
	}
	reads, steps := 0, 0
	names := func(e ast.Expr) bool {
		fetch, ok := ast.As[ast.PropertyFetch](e)
		if !ok {
			return false
		}
		read, literal := codex.PropertyName(fetch, a.src.Text)
		return !literal || read == name
	}
	for _, m := range a.walking.members.All() {
		ast.Walk(m.Node(), func(n ast.Node) bool {
			switch n.Kind() {
			case ast.KindPropertyFetch:
				if names(ast.Narrow[ast.PropertyFetch](n).Expr()) {
					reads++
				}
			case ast.KindMethodCall:
				call := ast.Narrow[ast.MethodCall](n)
				method, literal := codex.MemberName(call.Name(), a.src.Text)
				if literal && !strings.EqualFold(method, methodRewind) && names(call.Object()) {
					steps++
				}
			case ast.KindAssign:
				if names(ast.Narrow[ast.Assign](n).Target()) {
					steps++
				}
			}
			return true
		})
	}
	return reads == steps
}
