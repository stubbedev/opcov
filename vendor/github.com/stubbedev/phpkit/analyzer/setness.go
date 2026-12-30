package analyzer

import (
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type setness uint8

const (
	maybeSet setness = iota
	alwaysSet
	neverSet
)

type setCheck struct {
	always Code
	never  Code
	place  string
	holds  func(a *Analyzer, value types.Type) setness
}

const (
	placeIsset    = " in isset()"
	placeEmpty    = " in empty()"
	placeCoalesce = " on the left side of ??"

	msgUnnecessaryCoalesce = "%s null is unnecessary: %s is always set"
)

var (
	issetCheck    = setCheck{always: RedundantIsset, never: ImpossibleIsset, place: placeIsset, holds: (*Analyzer).nullness}
	emptyCheck    = setCheck{always: ImpossibleEmpty, never: RedundantEmpty, place: placeEmpty, holds: (*Analyzer).falsiness}
	presenceCheck = setCheck{holds: (*Analyzer).presence}
	coalesceCheck = setCheck{always: NonNullableCoalesce, never: ImpossibleCoalesce, place: placeCoalesce, holds: (*Analyzer).nullness}
)

var existence = setCheck{holds: func(*Analyzer, types.Type) setness { return alwaysSet }}

func (a *Analyzer) checkSet(e ast.Expr, check setCheck, s *scope) setness {
	a.quiet++
	found := a.setness(e, check, maybeSet, s)
	a.quiet--
	if found != maybeSet && a.doubtful(e, s) || found == alwaysSet && a.quietly(e, s).missable {
		found = maybeSet
	}
	text := func() string { return e.Span().Text(a.src.Text) }
	switch {
	case found == alwaysSet:
		a.report(named(check.always, e.Span(), text()))
	case found == neverSet && check.never == ImpossibleCoalesce && e.Kind() == ast.KindArrayDimFetch:
		a.report(named(AbsentCoalescedOffset, e.Span(), text()))
	case found == neverSet:
		a.report(named(check.never, e.Span(), text()))
	case nullsafeFetch(e):
		a.report(named(UnnecessaryNullsafe, e.Span(), text()+check.place))
	case check.never != RedundantEmpty && a.enabled.has(InitializationCheck):
		a.initializationCheck(e, s)
	}
	return found
}

type coalescing struct {
	op          token.Kind
	left, right ast.Expr
	held        setness
	reached     bool
	fallback    types.Type
}

func (a *Analyzer) checkCoalesceNeeded(c coalescing, s *scope) {
	if !a.reports(codes(UnnecessaryCoalesce)) || c.held != maybeSet || c.fallback.Kind() != types.KindNull ||
		nullsafeFetch(c.left) || !a.sideEffectFree(c.right.Node(), nil) {
		return
	}
	a.quiet++
	found := a.setness(c.left, presenceCheck, maybeSet, s)
	a.quiet--
	if found == alwaysSet {
		a.breach(UnnecessaryCoalesce, ast.Span{Start: c.left.Span().Start, End: c.right.Span().End}, msgUnnecessaryCoalesce, c.op.Text(), c.left.Span().Text(a.src.Text))
	}
}

func (a *Analyzer) setTruth(found setness, set, unset types.Type) types.Type {
	switch found {
	case alwaysSet:
		return set
	case neverSet:
		return unset
	}
	return a.arena.Bool()
}

func (a *Analyzer) unrecorded() func() {
	rec := a.rec
	a.rec = nil
	a.quiet++
	return func() { a.quiet--; a.rec = rec }
}

func (a *Analyzer) allSet(vars ast.Nodes[ast.Expr], s *scope) bool {
	defer a.unrecorded()()
	for _, v := range vars.All() {
		if !a.issetGives(alwaysSet, v, s) {
			return false
		}
		if held := a.quietly(v, s); held.missable || a.doubtsTags() && a.onlyDocumentedSet(v, held, alwaysSet, s) {
			return false
		}
	}
	return true
}

// oneUnset tells whether one of the expressions is surely not set.
func (a *Analyzer) oneUnset(vars ast.Nodes[ast.Expr], s *scope) bool {
	defer a.unrecorded()()
	for _, v := range vars.All() {
		if a.issetGives(neverSet, v, s) {
			return true
		}
	}
	return false
}

func (a *Analyzer) issetGives(found setness, e ast.Expr, s *scope) bool {
	return a.setness(e, issetCheck, maybeSet, s) == found && !a.doubtful(e, s)
}

func (a *Analyzer) doubtful(e ast.Expr, s *scope) bool {
	return a.flow.doubts && a.quietly(e, s).doubted
}

func (a *Analyzer) exists(e ast.Expr, s *scope) bool {
	switch e.Kind() {
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		if nullsafeFetch(e) {
			return false
		}
		p, ok := a.fetchedProperty(e, s)
		return ok && !p.look.Member().Native().IsNil() && (p.object.IsNil() || a.exists(p.object, s))
	case ast.KindVariable, ast.KindArrayDimFetch:
		return a.setness(e, existence, maybeSet, s) == alwaysSet
	}
	return false
}

func nullsafeFetch(e ast.Expr) bool {
	p, ok := ast.As[ast.PropertyFetch](e)
	return ok && p.Nullsafe()
}

func (a *Analyzer) presence(t types.Type) setness {
	if t.IsNil() {
		return maybeSet
	}
	return alwaysSet
}

func (a *Analyzer) nullness(t types.Type) setness {
	switch {
	case a.neverNull(t):
		return alwaysSet
	case a.allOf(t, isNull):
		return neverSet
	}
	return maybeSet
}

func (a *Analyzer) falsiness(t types.Type) setness {
	switch a.nullness(t) {
	case neverSet:
		return neverSet
	case alwaysSet:
		switch a.truthOf(t) {
		case types.AlwaysTruthy:
			return alwaysSet
		case types.AlwaysFalsy:
			return neverSet
		}
	}
	return maybeSet
}

func (a *Analyzer) setness(e ast.Expr, check setCheck, found setness, s *scope) setness {
	switch e.Kind() {
	case ast.KindVariable:
		return a.variableSetness(ast.Narrow[ast.Variable](e), check, found, s)
	case ast.KindArrayDimFetch:
		return a.offsetSetness(ast.Narrow[ast.ArrayDimFetch](e), check, found, s)
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		if !nullsafeFetch(e) {
			return a.propertySetness(e, check, found, s)
		}
	}
	if found != maybeSet {
		return found
	}
	return check.holds(a, a.expr(e, s))
}

func (a *Analyzer) variableSetness(v ast.Variable, check setCheck, found setness, s *scope) setness {
	switch a.presenceOf(ast.VariableName(a.src.Text, v), s) {
	case maybePresent:
		return maybeSet
	case absent:
		if found == maybeSet {
			return neverSet
		}
	case present:
		if found == maybeSet && ast.VariableName(a.src.Text, v) != superSession {
			return check.holds(a, a.expr(v.Expr(), s))
		}
	}
	return found
}

func (a *Analyzer) atFileLevel() bool {
	return a.fn.subject.name == token.TextNone && a.fn.lambda == noLambda
}

func (a *Analyzer) presenceOf(name string, s *scope) presence {
	global := a.atFileLevel()
	found, ok := s.get(name)
	switch {
	case global && (name == argc || name == argv):
		return maybePresent
	case ok && !found.maybe || superglobals[name]:
		return present
	case ok || s.mayHold(name) || global || s.creates():
		return maybePresent
	}
	return absent
}

func (a *Analyzer) offsetSetness(d ast.ArrayDimFetch, check setCheck, found setness, s *scope) setness {
	container := a.unfolded(a.expr(d.Array(), s))
	if !a.allOf(container, a.offsetContainer) {
		if found != maybeSet {
			return maybeSet
		}
		return a.undefinedWithin(d.Array(), s)
	}
	key := a.expr(d.Dim(), s)
	held := a.offsetPresence(container, key)
	if held == absent {
		return neverSet
	}
	if _, tracked := a.trackedOffset(d, key, s); held != present && !tracked {
		return maybeSet
	}
	if found == maybeSet {
		found = check.holds(a, a.heldValue(d, container, key, s))
	}
	if found == maybeSet {
		return maybeSet
	}
	return a.setness(d.Array(), check, found, s)
}

func (a *Analyzer) heldValue(d ast.ArrayDimFetch, container, key types.Type, s *scope) types.Type {
	if a.anyOf(container, isObject) {
		return a.offsetValue(offsetSiteOf(d), container, key)
	}
	if a.allOf(key, literalKey) {
		return a.expr(d.Expr(), s)
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range container.Atoms() {
		v, ok := a.arrayElement(atom, a.arena.CastKey(key))
		if !ok || !isArray(atom) {
			return a.expr(d.Expr(), s)
		}
		a.typeBuf = append(a.typeBuf, v)
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func (a *Analyzer) trackedOffset(d ast.ArrayDimFetch, key types.Type, s *scope) (types.Type, bool) {
	if t, ok := a.pathType(d.Expr(), s); ok {
		return t, true
	}
	held, ok := a.literalPathHeld(d, key, s)
	return held.typ, ok
}

func (a *Analyzer) undefinedWithin(e ast.Expr, s *scope) setness {
	switch e.Kind() {
	case ast.KindVariable:
		if a.presenceOf(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e)), s) == absent {
			return neverSet
		}
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](e)
		container := a.unfolded(a.expr(d.Array(), s))
		if a.allOf(container, a.offsetContainer) && a.offsetPresence(container, a.expr(d.Dim(), s)) == absent {
			return neverSet
		}
		return a.undefinedWithin(d.Array(), s)
	case ast.KindPropertyFetch:
		if p := ast.Narrow[ast.PropertyFetch](e); !p.Nullsafe() {
			return a.undefinedWithin(p.Object(), s)
		}
	}
	return maybeSet
}

func (a *Analyzer) heldByProperty(e ast.Expr, p fetchedProperty, s *scope) types.Type {
	if a.infersAsPsalm() {
		if held, tracked := a.pathType(e, s); tracked {
			return held
		}
	}
	return a.propertyType(p.class, p.look, p.receiver)
}

type fetchedProperty struct {
	class    codex.Class
	look     codex.Lookup
	receiver types.Type
	object   ast.Expr
}

func (a *Analyzer) propertySetness(e ast.Expr, check setCheck, found setness, s *scope) setness {
	p, ok := a.fetchedProperty(e, s)
	if !ok {
		if found != maybeSet || p.object.IsNil() {
			return maybeSet
		}
		return a.undefinedWithin(p.object, s)
	}
	if a.mayBeUninitialized(e, p, s) || !a.fetchable(e, p) {
		return maybeSet
	}
	if found == maybeSet {
		found = check.holds(a, a.heldByProperty(e, p, s))
	}
	if found == maybeSet || p.object.IsNil() {
		return found
	}
	return a.setness(p.object, check, found, s)
}

func (a *Analyzer) fetchedProperty(e ast.Expr, s *scope) (fetchedProperty, bool) {
	var p fetchedProperty
	var name string
	switch e.Kind() {
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](e)
		p.object = fetch.Object()
		written, named := codex.PropertyName(fetch, a.src.Text)
		p.receiver = a.quietlyApart(p.object, s).typ
		if !named || p.receiver.NumAtoms() != 1 || p.receiver.Kind() != types.KindNamed {
			return p, false
		}
		class, known := a.classNamed(p.receiver.Class())
		if !known {
			return p, false
		}
		name, p.class = written, a.reachedOn(class, written, codex.Class.Property)
	case ast.KindStaticPropertyFetch:
		fetch := ast.Narrow[ast.StaticPropertyFetch](e)
		if _, byName := codex.ClassOf(fetch.Class(), a.src); !byName {
			p.object = fetch.Class()
		}
		v, named := ast.As[ast.Variable](fetch.Name())
		target, known := a.class(fetch.Class(), s)
		if !named || !known {
			return p, false
		}
		name, p.class, p.receiver = ast.VariableName(a.src.Text, v), target.class, target.receiver
	default:
		return p, false
	}
	look, ok := a.reachedProperty(p.class, name, token.TextGet)
	p.look = look
	return p, ok
}

func (a *Analyzer) mayBeUninitialized(e ast.Expr, p fetchedProperty, s *scope) bool {
	m := p.look.Member()
	if m.Native().IsNil() || !m.Value().IsNil() || m.Flags()&(symbols.Promoted|symbols.Readonly) == symbols.Promoted|symbols.Readonly {
		return false
	}
	if _, tracked := a.pathType(e, s); tracked {
		return false
	}
	return !isThis(p.object, a.src.Text) || !a.constructorSets(p.look)
}

func (a *Analyzer) fetchable(e ast.Expr, p fetchedProperty) bool {
	m := p.look.Member()
	static := m.Flags()&symbols.Static != 0
	return m.Origin() == codex.Declared && static == (e.Kind() == ast.KindStaticPropertyFetch) &&
		(p.look.Declaring().Name() == p.class.Name() || a.visible(p.class, p.look, p.look.Visibility()))
}

func isThis(e ast.Expr, src string) bool {
	v, ok := ast.As[ast.Variable](e)
	return ok && ast.VariableName(src, v) == token.TextThis
}

func (a *Analyzer) constructorSets(property codex.Lookup) bool {
	w := a.walking
	if !a.fn.inClass || w.class != a.fn.class || a.fn.closure || a.fn.lambda != noLambda || a.fn.static || strings.EqualFold(a.fn.subject.name, token.TextUnserializeMethod) || w.trait != (codex.Class{}) || property.Declaring().Name() != w.class.Name() {
		return false
	}
	if property.Member().Flags()&symbols.Promoted != 0 {
		return true
	}
	if strings.EqualFold(a.fn.subject.name, token.TextConstructor) {
		return false
	}
	for _, m := range w.members.All() {
		if method, ok := ast.As[ast.Method](m); ok && strings.EqualFold(method.Name().Span().Text(a.src.Text), token.TextConstructor) {
			return a.sets(method.Body(), property.Name())
		}
	}
	return false
}

func (a *Analyzer) sets(body ast.Block, property string) bool {
	for _, statement := range body.Stmts().All() {
		if a.assignsOwn(statement, property) {
			return true
		}
		if ast.HasReturn(statement) {
			return false
		}
	}
	return false
}

func (a *Analyzer) assignsOwn(statement ast.Stmt, property string) bool {
	_, ok := a.ownAssignment(statement, property)
	return ok
}

func (a *Analyzer) ownAssignment(statement ast.Stmt, property string) (ast.Expr, bool) {
	e, ok := ast.As[ast.ExprStmt](statement)
	if !ok {
		return ast.Expr{}, false
	}
	for assign, ok := ast.As[ast.Assign](e.Expr()); ok && assign.Op() == token.Equals; assign, ok = ast.As[ast.Assign](assign.Value()) {
		if a.targetsOwn(assign.Target(), property) {
			return assign.Value(), true
		}
	}
	return ast.Expr{}, false
}

func (a *Analyzer) targetsOwn(target ast.Expr, property string) bool {
	for _, item := range codex.Destructured(target).All() {
		if !item.IsNil() && a.targetsOwn(item.Value(), property) {
			return true
		}
	}
	fetch, ok := ast.As[ast.PropertyFetch](target)
	if !ok || !isThis(fetch.Object(), a.src.Text) {
		return false
	}
	name, ok := codex.PropertyName(fetch, a.src.Text)
	return ok && name == property
}

func (a *Analyzer) offsetContainer(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindShape, types.KindList, types.KindArray, types.KindString, types.KindStringLit, types.KindNull:
		return true
	case types.KindNamed:
		k, ok := a.classNamed(atom.Class())
		return ok && a.hasArrayAccess(k)
	}
	return false
}

func (a *Analyzer) offsetPresence(container, key types.Type) presence {
	if key.IsNil() || container.NumAtoms() == 0 {
		return maybePresent
	}
	out := a.atomPresence(container.Atom(0), key)
	for atom := range container.Atoms() {
		if a.atomPresence(atom, key) != out {
			return maybePresent
		}
	}
	return out
}

func (a *Analyzer) atomPresence(container, key types.Type) presence {
	if isArray(container) && container.Kind() != types.KindShape && container.Value().Kind() == types.KindNever {
		return absent
	}
	switch container.Kind() {
	case types.KindNull:
		return absent
	case types.KindShape:
		return a.shapeHolds(container, a.arena.CastKey(key))
	case types.KindList:
		if container.NonEmpty() && isZeroLit(key) {
			return present
		}
		return a.castKeyPresence(a.arena.ListKey(container), key)
	case types.KindArray:
		return a.castKeyPresence(container.Key(), key)
	case types.KindString:
		if a.anyOf(key, mayBeStringOffset) {
			return maybePresent
		}
		return absent
	case types.KindStringLit:
		return a.stringPresence(int64(len(container.Literal())), key)
	case types.KindNamed:
		accepted := a.offsetSetFit(container, offsetSetKey, func(declared types.Type) bool {
			return a.keyPresence(declared, key) != absent
		})
		if accepted == offsetRejected {
			return absent
		}
	}
	return maybePresent
}

func (a *Analyzer) castKeyPresence(held, key types.Type) presence {
	if a.anyOf(key, mayCastToInt) {
		return maybePresent
	}
	return a.keyPresence(held, a.arena.CastKey(key))
}

func mayCastToInt(t types.Type) bool {
	return t.Kind() == types.KindString && t.StringFlags()&types.NonDecimalInt == 0
}

func mayBeStringOffset(t types.Type) bool {
	switch t.Kind() {
	case types.KindClassString, types.KindClassStringLit:
		return false
	case types.KindStringLit:
		_, err := strconv.ParseInt(strings.Trim(t.Literal(), token.TextSpaces), decimalBase, wordBits)
		return err == nil
	}
	return true
}

func (a *Analyzer) stringPresence(length int64, key types.Type) presence {
	switch {
	case !a.anyOf(key, mayBeStringOffset):
		return absent
	case !a.allOf(key, isInt):
		return maybePresent
	}
	held := a.arena.IntRange(types.Range{Min: -length, Max: length - 1, HasMin: true, HasMax: true})
	switch {
	case length == 0:
		return absent
	case a.check.Contains(held, key):
		return present
	}
	return a.keyPresence(held, key)
}

func (a *Analyzer) shapeHolds(shape, key types.Type) presence {
	if a.allOf(key, literalKey) {
		return a.shapePresence(shape, key)
	}
	if shape.Unsealed() && a.keyPresence(shape.Key(), key) != absent || shape.Len() > 0 && a.anyOf(key, mayCastToInt) {
		return maybePresent
	}
	for item := range shape.Elems() {
		if a.keyPresence(item.Key(), key) != absent {
			return maybePresent
		}
	}
	return absent
}

func (a *Analyzer) keyPresence(held, key types.Type) presence {
	if held.IsNil() || !a.check.Disjoint(a.expand(held), a.expand(key)) {
		return maybePresent
	}
	return absent
}
