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
	handedKey       = "\\handed\\"
	handedNativeKey = handedKey + "native\\"
	handedOtherKey  = handedKey + "other\\"
	memberKey       = handedKey + "member\\"

	// handingLimit is how many methods that return what another one hands out are followed.
	handingLimit = 4

	msgOtherWritten = "nothing shows what the reference in %s is meant to hold, and a write leaves it holding %s"
	msgOtherKept    = "%s keeps a reference to %s, and nothing shows what that is meant to hold"
)

// lentSlot is what a reference is to: a property, or an item in one.
type lentSlot struct {
	// declared is what the property may hold there, or nil for anything.
	declared types.Type
	// native is the type that PHP keeps the property to whatever is written to it.
	native types.Type
	// property is the literal name of the property, or nil where that is not known.
	property types.Type
	// other tells that the reference may be to something that is not known.
	other bool
}

func (a *Analyzer) lentSlotOf(property ast.Expr, s *scope) (slot lentSlot, ok bool) {
	p, ok := a.fetchedProperty(property, s)
	if !ok {
		return lentSlot{}, false
	}
	slot.declared = a.propertyType(p.class, p.look, p.receiver)
	slot.property = a.arena.StringLit(p.look.Name())
	if native := p.look.Member().Native(); !native.IsNil() {
		slot.native = a.boundNative(native, nil, callee{receiver: p.receiver, class: p.class})
	}
	return slot, true
}

// referredSlots gives the properties that a variable refers to.
func (a *Analyzer) referredSlots(name string, s *scope) (slots []lentSlot) {
	if !a.reports(codes(KeptReference)) {
		return nil
	}
	if handed, refers := s.get(handedKey + name); refers {
		native, _ := s.get(handedNativeKey + name)
		slots = append(slots, lentSlot{declared: handed.typ, native: native.typ})
	}
	if s.find(handedOtherKey+name) >= 0 {
		slots = append(slots, lentSlot{other: true})
	}
	for _, r := range s.references.named(s.vars.names.find(name)) {
		if r.property.IsNil() || len(r.keys) > 0 {
			continue
		}
		if slot, ok := a.lentSlotOf(r.property, s); ok {
			slots = append(slots, slot)
		}
	}
	return slots
}

// item gives the slot that the offsets of an expression lead to.
func (l lentSlot) item(e ast.Expr, a *Analyzer) lentSlot {
	if l.other {
		return l
	}
	for ; e.Kind() == ast.KindArrayDimFetch; e = ast.Narrow[ast.ArrayDimFetch](e).Array() {
		if l.native = (types.Type{}); l.declared.IsNil() || !a.allOf(l.declared, isArray) {
			return lentSlot{}
		}
		_, l.declared = a.keyValue(l.declared)
	}
	return l
}

// refused gives what a write leaves in the slot where that is not meant to hold it. Nothing
// is left of what PHP refuses to write there.
func (l lentSlot) refused(written types.Type, a *Analyzer) (left types.Type, refused bool) {
	if !l.native.IsNil() {
		written = a.storedAs(l.native, written)
	}
	return written, !l.declared.IsNil() && !a.check.Contains(l.declared, written)
}

// handedSlots gives the slots that a call may give a reference to, which are those of what
// a function returning by reference returns.
func (a *Analyzer) handedSlots(call ast.Expr, s *scope) (slots []lentSlot) {
	other := []lentSlot{{other: true}}
	switch call.Kind() {
	case ast.KindCall:
		callee := ast.Narrow[ast.Call](call).Callee()
		if fetch, ok := ast.As[ast.ConstFetch](callee); ok {
			if fn, _, found := a.functionIn(a.src, fetch.Name()); found {
				return a.slotsHandedBy(declared{member: fn, name: fn.Name(), kind: FunctionCall, ok: true})
			}
		}
		return other
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](call)
		name, named := codex.MemberName(m.Name(), a.src.Text)
		receiver := a.quietly(m.Object(), s).typ
		if !named || receiver.IsNil() {
			return other
		}
		return a.slotsHandedBeneath(receiver, func(class codex.Class, atom types.Type) []lentSlot {
			return a.slotsHandedByMethod(class, name, MethodCall, atom.Instance())
		})
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](call)
		receiver := a.quietly(p.Object(), s).typ
		if receiver.IsNil() || !a.allOf(receiver, a.ofKnownClass) || a.seesProperty(receiver, p) {
			return nil
		}
		return a.slotsHandedBeneath(receiver, func(class codex.Class, atom types.Type) []lentSlot {
			return a.slotsHandedByMethod(class, token.TextGet, MethodCall, atom.Instance())
		})
	case ast.KindStaticCall:
		c := ast.Narrow[ast.StaticCall](call)
		name, named := codex.MemberName(c.Name(), a.src.Text)
		a.quiet++
		target, known := a.class(c.Class(), s)
		a.quiet--
		if !named || !known {
			return other
		}
		_, written := codex.ClassOf(c.Class(), a.src)
		slots = a.slotsHandedByMethod(target.class, name, StaticCall, written && target.late != types.Static)
	}
	return slots
}

// slotsHandedBeneath gives the slots that a method may hand out of each object a value may be.
func (a *Analyzer) slotsHandedBeneath(receiver types.Type, handed func(class codex.Class, atom types.Type) []lentSlot) (slots []lentSlot) {
	for atom := range receiver.Atoms() {
		if isNull(atom) {
			continue
		}
		if !a.ofKnownClass(atom) {
			return []lentSlot{{other: true}}
		}
		class, _ := a.classNamed(atom.Class())
		slots = append(slots, handed(class, atom)...)
	}
	return slots
}

// ofKnownClass tells whether a value is null or an object of a class that is known.
func (a *Analyzer) ofKnownClass(atom types.Type) bool {
	if atom.Kind() != types.KindNamed {
		return isNull(atom)
	}
	_, known := a.classNamed(atom.Class())
	return known
}

// slotsHandedByMethod gives the slots that a method hands out, and one that is not known where
// another may run in its place, which none does for a class that is known exactly.
func (a *Analyzer) slotsHandedByMethod(class codex.Class, name string, kind CallKind, exact bool) []lentSlot {
	look, ok := class.Method(name)
	if !ok {
		return nil
	}
	slots := a.slotsHandedBy(declared{member: look.Member(), look: look, class: class, name: name, kind: kind, ok: true})
	if look.Member().Flags()&symbols.ByRef != 0 && !exact && !exactTarget(look.Member(), look.Declaring()) && !final(class.Decl()) {
		slots = append(slots, lentSlot{other: true})
	}
	return slots
}

func (a *Analyzer) slotsHandedBy(d declared) (slots []lentSlot) {
	if d.member.Flags()&symbols.ByRef == 0 {
		return nil
	}
	other := []lentSlot{{other: true}}
	if a.handing == handingLimit || !a.readable(d.member.File()) {
		return other
	}
	a.handing++
	defer func() { a.handing-- }()
	defer a.enterFile(d.member.File())()
	defer a.leaveFollowed(a.enterFollowed())
	f, body, inner, ok := a.followedEntry(d)
	if !ok {
		return other
	}
	defer a.leaveBody(inner)
	enclosing := a.fn
	defer func() { a.fn = enclosing }()
	f.body = body
	a.fn = f
	for returned := range ast.Returns(body) {
		value := returned.Value()
		if value.IsNil() {
			continue
		}
		for _, slot := range a.slotsReturned(offsetBase(value), inner) {
			if slot = slot.item(value, a); slot.declared.IsNil() && !isUnknown(f.returns) {
				slot.declared = f.returns
			}
			slots = append(slots, slot)
		}
	}
	return slots
}

// slotsReturned gives the slots that returning an expression by reference hands out. There
// are none of a variable that nothing else refers to, nor of a value of its own.
func (a *Analyzer) slotsReturned(value ast.Expr, s *scope) []lentSlot {
	switch value.Kind() {
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		if slot, ok := a.lentSlotOf(value, s); ok {
			return []lentSlot{slot}
		}
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return a.handedSlots(value, s)
	case ast.KindVariable:
		name := ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](value))
		if !a.aliased(name) {
			return nil
		}
		if slot, ok := a.slotOutside(name, s); ok {
			return []lentSlot{slot}
		}
	case ast.KindVariableVariable:
	default:
		return nil
	}
	return []lentSlot{{other: true}}
}

// slotOutside gives what a static or a global variable of the body is stated to hold. One of
// which nothing is stated may hold anything that the function may return.
func (a *Analyzer) slotOutside(name string, s *scope) (slot lentSlot, ok bool) {
	named := func(e ast.Expr) bool {
		v, is := ast.As[ast.Variable](e)
		return is && ast.VariableName(a.src.Text, v) == name
	}
	refers := false
	ast.WalkOwnCode(a.fn.body.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindAssign:
			as := ast.Narrow[ast.Assign](n)
			refers = refers || as.ByRef() && named(as.Target())
		case ast.KindStatic, ast.KindGlobal:
			names, only := a.boundByStatement(ast.Narrow[ast.Stmt](n))
			if !slices.Contains(names, name) {
				break
			}
			ok = true
			if declared, stated := a.statedOutside(ast.Narrow[ast.Stmt](n), name, only && len(names) == 1, s); stated {
				slot.declared = declared
			}
		}
		return !isDeclaration(n)
	})
	return slot, ok && !refers
}

func (a *Analyzer) statedOutside(st ast.Stmt, name string, only bool, s *scope) (types.Type, bool) {
	mark, outer := len(a.declared), a.declaredFrom
	a.quiet++
	a.inlineDoc(st, s)
	a.quiet--
	a.declaredFrom = mark
	defer func() { a.declared, a.declaredFrom = a.declared[:mark], outer }()
	if declared, stated := a.annotation(name); stated {
		return declared, true
	}
	if only {
		if declared, stated := a.annotation(token.TextNone); stated {
			return declared, true
		}
	}
	if declared := a.global(name, types.Type{}); st.Kind() == ast.KindGlobal && !declared.IsNil() {
		return declared, true
	}
	return types.Type{}, false
}

// handedReferred notes what a variable is a reference to that a call gave. Where it may be
// to several slots it holds what all of them are meant to, and PHP refuses what none takes.
func (a *Analyzer) handedReferred(name string, value ast.Expr, s *scope) {
	if a.peeking() {
		return
	}
	var shared lentSlot
	slots, other := a.handedSlots(value, s), false
	property := a.arena.Never()
	for _, slot := range slots {
		other = other || slot.other || slot.declared.IsNil()
		property = a.eitherNamed(property, slot.property)
		if slot.other {
			s.put(variable{name: s.arena.Text(handedOtherKey, name), path: true})
		}
		if slot.declared.IsNil() {
			continue
		}
		if slot.native.IsNil() {
			slot.native = a.arena.Mixed(types.MixedAny)
		}
		if !shared.declared.IsNil() {
			slot = lentSlot{declared: a.sharedDeclared(shared.declared, slot.declared), native: a.arena.Union(shared.native, slot.native)}
		}
		shared = slot
	}
	if !shared.declared.IsNil() {
		s.put(variable{name: s.arena.Text(handedKey, name), valued: documented(shared.declared), path: true})
		s.put(variable{name: s.arena.Text(handedNativeKey, name), valued: documented(shared.native), path: true})
	}
	switch {
	case other:
		s.reachMembers(name, property, a.anyWritten())
	case len(slots) > 0:
		s.reachMembers(name, property, documented(shared.declared))
	}
}

// eitherNamed gives the literal names of what may be one or another property, or nil where
// one of them has no known name.
func (a *Analyzer) eitherNamed(x, y types.Type) types.Type {
	if x.IsNil() || y.IsNil() {
		return types.Type{}
	}
	return a.arena.Union(x, y)
}

// reachMembers notes that a variable is a reference to a property of an object that is not
// known, or to what another reference is to where there is none, and what it may be written.
func (s *scope) reachMembers(name string, property types.Type, written valued) {
	s.keepReference(name, written)
	s.put(variable{name: s.arena.Text(memberKey, name), valued: documented(property), path: true})
}

// membersReached forgets the properties that a write to a variable may have written.
func (a *Analyzer) membersReached(name string, s *scope) {
	property, reaches := s.get(memberKey + name)
	if !reaches {
		return
	}
	var buf [literalBuffer]string
	properties, named := literalStrings(buf[:0], property.typ)
	if !named {
		properties = []string{token.TextNone}
	}
	if property.typ.Kind() != types.KindNever {
		a.forgetMembers(s, properties, func(_, rest string) bool {
			return strings.Contains(rest, token.TextLeftParen) || slices.ContainsFunc(properties, func(written string) bool { return readsProperty(rest, written) })
		})
	}
	a.keptWrittenBut(s, func(kept string) bool { return kept == name })
}

// sharedDeclared gives what two slots are both meant to hold.
func (a *Analyzer) sharedDeclared(x, y types.Type) types.Type {
	if x == y {
		return x
	}
	return a.check.Intersect(a.arena, x, y)
}

func isHandedKey(name string) bool { return strings.HasPrefix(name, handedKey) }

// handedJoined joins what two branches know of the slot that a variable refers to, as
// handedReferred does for the slots of one call.
func (a *Analyzer) handedJoined(own, other *variable) valued {
	switch {
	case strings.HasPrefix(own.name, handedOtherKey):
		return own.valued
	case strings.HasPrefix(own.name, memberKey):
		return documented(a.eitherNamed(own.typ, other.typ))
	case strings.HasPrefix(own.name, handedNativeKey):
		return documented(a.either(own.typ, other.typ))
	}
	return documented(a.sharedDeclared(own.typ, other.typ))
}

// handedWritten reports what a write leaves in the property that a variable refers to.
func (a *Analyzer) handedWritten(target ast.Expr, value valued, s *scope) {
	if root := itemRoot(target); root.Kind() == ast.KindPropertyFetch {
		if a.strict&StrictAliases != 0 && root.ID() != target.ID() && !value.typ.IsNil() {
			a.itemHandedWritten(root, target, value, s)
		}
		return
	}
	if s.vars.count(markedVariable) == 0 {
		return
	}
	v, ok := dimRoot(target)
	if !ok {
		return
	}
	name := ast.VariableName(a.src.Text, v)
	a.membersReached(name, s)
	held, ok := s.get(name)
	if a.strict&StrictAliases == 0 || !ok || held.typ.IsNil() {
		return
	}
	if handed, refers := s.get(handedKey + name); refers {
		native, _ := s.get(handedNativeKey + name)
		if left, refused := (lentSlot{declared: handed.typ, native: native.typ}).refused(held.typ, a); refused {
			a.breach(UnprovenWrite, target.Span(), msgReferencedWrite, v.Span().Text(a.src.Text), left, handed.typ)
			return
		}
	}
	if s.find(handedOtherKey+name) >= 0 {
		a.breach(UnprovenWrite, target.Span(), msgOtherWritten, v.Span().Text(a.src.Text), held.typ)
	}
}

// itemHandedWritten reports what a write to an item leaves in what &__get() hands out for a
// property that is not there.
func (a *Analyzer) itemHandedWritten(root, target ast.Expr, value valued, s *scope) {
	for _, slot := range a.handedSlots(root, s) {
		if slot.other {
			a.breach(UnprovenWrite, target.Span(), msgOtherWritten, root.Span().Text(a.src.Text), value.typ)
			return
		}
		if slot = slot.item(target, a); slot.declared.IsNil() {
			continue
		}
		if left, refused := slot.refused(value.typ, a); refused {
			a.breach(UnprovenWrite, target.Span(), msgReferencedWrite, root.Span().Text(a.src.Text), left, slot.declared)
			return
		}
	}
}

// handedProperties gives the names of the properties that the methods of a class hand out
// by reference, which any code may write to then.
func (a *Analyzer) handedProperties(class codex.Class) (names []string, unnamed bool) {
	for look := range a.unchecked(class, referredInheritance) {
		m := look.Member()
		if m.Kind() != symbols.Method || m.Flags()&symbols.ByRef == 0 || a.cb.Builtin(m.File()) {
			continue
		}
		if !a.readable(m.File()) {
			return nil, true
		}
		leave := a.enterFile(m.File())
		for returned := range ast.Returns(declarationAt[ast.Method](a.tree, m.Span()).Body()) {
			value := returned.Value()
			if value.IsNil() {
				continue
			}
			switch state := codex.StateOf(value, token.TextThis, a.src.Text); {
			case state.Written == 0:
			case state.Property == token.TextNone:
				unnamed = true
			case !slices.Contains(names, state.Property):
				names = append(names, strings.Clone(state.Property))
			}
		}
		leave()
	}
	return names, unnamed
}

func (a *Analyzer) handsOut(class codex.Class, property string) bool {
	names, unnamed := a.handedProperties(class)
	return unnamed || slices.Contains(names, property)
}
