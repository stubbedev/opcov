package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type receiverEffect uint8

const (
	keepsReceiver receiverEffect = iota
	mayWriteReceiver
	writesReceiver
)

type ownWrites struct {
	properties []string
	letOut     []string
	escapes    bool
	unknown    bool
}

func (w ownWrites) writes(property string) bool {
	return slices.Contains(w.properties, property) || slices.Contains(w.letOut, property)
}

type ownWalk struct {
	pending    []ownCall
	visited    map[codex.Member]uint32
	walk       uint32
	properties []string
}

func receiverEffectOf(m codex.Member) receiverEffect {
	returns := m.Type()
	switch {
	case returns.Kind() == types.KindVoid && !anyParam(m, callablePure):
		return writesReceiver
	case m.Doc()&codex.Pure != 0:
		return keepsReceiver
	case m.Doc()&codex.Impure != 0, isThisType(returns), statesWritingReceiver(m):
		return writesReceiver
	}
	return mayWriteReceiver
}

func statesWritingReceiver(m codex.Member) bool {
	const stated = codex.Restricted | codex.WritesOwnProperties
	return m.Capabilities()&stated == stated
}

func callablePure(p codex.Param) bool { return p.Doc()&codex.PureUnlessCallableIsImpure != 0 }

func (a *Analyzer) receiverWritten(object ast.Expr, d declared, s *scope) {
	if codex.IsThis(object, a.src.Text) && a.fn.inClass || receiverEffectOf(d.member) != writesReceiver {
		return
	}
	if key, ok := a.stateKey(object); ok {
		a.stateWritten(key, s)
	}
}

func (a *Analyzer) thisWritten(d declared, exactly bool, s *scope) bool {
	effect := receiverEffectOf(d.member)
	if effect == keepsReceiver {
		return true
	}
	own := a.ownWrites(d, exactly)
	switch {
	case own.unknown && effect == writesReceiver:
		a.stateWritten(token.TextThis, s)
	case own.unknown:
	case effect == writesReceiver:
		a.ownPropertiesWritten(own, s)
	default:
		s.mutateObject(token.TextThis, func(rest string) bool {
			property, isProperty := propertyOf(rest)
			return isProperty && slices.Contains(own.properties, property)
		})
	}
	return !own.unknown
}

func (a *Analyzer) staticStateWritten(k codex.Class, m codex.Member, s *scope) {
	if receiverEffectOf(m) == writesReceiver && a.withinHierarchyOf(k) {
		a.forgetStaticState(k, s)
	}
}

func (a *Analyzer) stateWritten(key string, s *scope) {
	s.mutateObject(key, everyPath)
	if key == token.TextThis && a.fn.inClass {
		a.forgetStaticState(a.fn.class, s)
	}
}

func (a *Analyzer) outsideCalled(callable types.Type, s *scope) {
	if !a.allOf(callable, pureCallable) {
		a.anythingRan(s)
	}
	if !a.fn.inClass || a.features&FeatureTrustCallables != 0 || a.allOf(callable, func(atom types.Type) bool { return pureCallable(atom) || a.runsElsewhere(atom) }) {
		return
	}
	a.ownPropertiesWritten(a.outsideWrites(), s)
}

func (a *Analyzer) runsElsewhere(callable types.Type) bool {
	origin, ok := callable.Origin()
	if !ok || origin.Class == token.TextNone {
		return ok
	}
	k, ok := a.cb.Class(origin.Class)
	return ok && !a.withinHierarchyOf(k)
}

func (a *Analyzer) ownPropertiesWritten(own ownWrites, s *scope) {
	if own.unknown {
		a.stateWritten(token.TextThis, s)
		return
	}
	s.mutateObject(token.TextThis, func(rest string) bool {
		property, isProperty := propertyOf(rest)
		return !isProperty || own.writes(property) || !a.preservable(property, own.escapes)
	})
	a.forgetStaticState(a.fn.class, s)
}

// outsideWrites gives what code this method does not call itself may write: the
// class's closures and every method that can be reached from outside of it.
func (a *Analyzer) outsideWrites() ownWrites {
	class := a.fn.class
	if !a.ownFollowed() {
		return ownWrites{unknown: true}
	}
	c := a.classScan()
	if c.outsideKnown {
		return c.outside
	}
	c.outsideKnown = true
	if c.closures.unknown {
		c.outside.unknown = true
		return c.outside
	}
	walk := &a.ownWalk
	walk.begin()
	walk.call(class, c.closures.calls)
	walk.call(class, c.handedOut)
	walk.reachable(class)
	own := ownWrites{properties: slices.Clone(c.closures.writes)}
	walk.follow(class, &own)
	own.escapes = true
	c.outside = own
	return own
}

func (a *Analyzer) ownFollowed() bool {
	return !a.fn.lambda && a.walking.class == a.fn.class && a.walking.trait == (codex.Class{}) && a.traitsFollowed(a.fn.class)
}

func (a *Analyzer) forgetStaticState(k codex.Class, s *scope) {
	short := k.Name()[strings.LastIndexByte(k.Name(), token.CharBackslash)+1:]
	written := func(v variable) bool {
		owner, _, ok := strings.Cut(v.name, token.TextDoubleColon)
		if !v.path || !ok {
			return false
		}
		switch strings.ToLower(owner) {
		case token.TextSelf, token.TextStatic, token.TextParent:
			return true
		}
		return strings.EqualFold(owner, short) || strings.EqualFold(strings.TrimPrefix(owner, token.TextNamespaceSeparator), k.Name())
	}
	var keys []string
	for _, v := range s.vars {
		if written(v) {
			keys = append(keys, v.name)
		}
	}
	for _, key := range keys {
		s.dropPath(key)
	}
}

func (a *Analyzer) preservable(property string, escapes bool) bool {
	look, ok := a.fn.class.Property(property)
	if !ok || look.Declaring().Name() != a.fn.class.Name() {
		return false
	}
	if readonlyMember(look) {
		return true
	}
	return !escapes || look.Visibility() == symbols.Private
}

func propertyOf(rest string) (string, bool) {
	name, tail, ok := splitMember(rest)
	if !ok || strings.Contains(tail, token.TextLeftParen) {
		return token.TextNone, false
	}
	return name, true
}

func splitMember(rest string) (name, tail string, ok bool) {
	member, ok := strings.CutPrefix(rest, pathSeparator)
	if !ok {
		return token.TextNone, rest, false
	}
	name, tail = splitLabel(member)
	return name, tail, true
}

func splitLabel(text string) (label, tail string) {
	for end := range len(text) {
		if !lexer.IsLabelChar(text[end]) {
			return text[:end], text[end:]
		}
	}
	return text, token.TextNone
}

type ownCall struct {
	look  codex.Lookup
	exact bool
}

func (a *Analyzer) ownWrites(d declared, exactly bool) ownWrites {
	class := a.fn.class
	if !a.ownFollowed() {
		return ownWrites{unknown: true}
	}
	walk := &a.ownWalk
	walk.begin()
	walk.pending = append(walk.pending, ownCall{look: d.look, exact: exactly})
	own := ownWrites{properties: walk.properties[:0]}
	walk.follow(class, &own)
	walk.properties = own.properties
	if own.escapes && !own.unknown {
		letOut := a.letOutWrites(class)
		own.letOut, own.unknown = letOut.properties, letOut.unknown
	}
	return own
}

func (w *ownWalk) begin() {
	if w.visited == nil {
		w.visited = map[codex.Member]uint32{}
	}
	w.pending = w.pending[:0]
	w.walk++
}

func (w *ownWalk) follow(class codex.Class, own *ownWrites) {
	for len(w.pending) > 0 {
		call := w.pending[len(w.pending)-1]
		w.pending = w.pending[:len(w.pending)-1]
		m := call.look.Member()
		if !ownCode(class, call.look) || m.Flags()&symbols.Abstract != 0 {
			own.escapes = true
			continue
		}
		if !call.exact && !runsExactly(declared{member: m, class: class}) {
			own.escapes = true
		}
		if w.visited[m] == w.walk {
			continue
		}
		w.visited[m] = w.walk
		body := m.Body()
		if body&codex.WritesAnyProperty != 0 {
			own.unknown = true
			return
		}
		own.escapes = own.escapes || body&codex.RunsOutside != 0
		for property := range m.Writes() {
			own.properties = addName(own.properties, property)
		}
		for name := range m.Calls() {
			called, ok := class.Method(name)
			if !ok {
				own.escapes = true
				continue
			}
			w.pending = append(w.pending, ownCall{look: called})
		}
	}
}

func (a *Analyzer) letOutWrites(k codex.Class) ownWrites {
	c := a.classScan()
	if c.letOutKnown {
		return c.letOut
	}
	c.letOutKnown = true
	if c.handsOutClosures && c.closures.unknown {
		c.letOut.unknown = true
		return c.letOut
	}
	walk := &a.ownWalk
	walk.begin()
	walk.call(k, c.handedOut)
	from := len(a.letOut)
	own := ownWrites{properties: a.letOut[from:]}
	if c.handsOutClosures {
		for _, name := range c.closures.writes {
			own.properties = addName(own.properties, name)
		}
		walk.call(k, c.closures.calls)
	}
	walk.thisLetOut(k)
	walk.follow(k, &own)
	a.letOut = append(a.letOut[:from], own.properties...)
	own.properties = a.letOut[from:len(a.letOut):len(a.letOut)]
	c.letOut = own
	return own
}

func (w *ownWalk) call(k codex.Class, calls []scannedCall) {
	for _, call := range calls {
		if look, ok := k.Method(call.name); ok {
			w.pending = append(w.pending, ownCall{look: look, exact: call.exact})
		}
	}
}

func (w *ownWalk) thisLetOut(k codex.Class) {
	letOut := false
	for look := range k.Members() {
		if look.Member().Kind() == symbols.Method && ownCode(k, look) && look.Member().Body()&codex.LetsThisOut != 0 {
			letOut = true
			break
		}
	}
	if letOut {
		w.reachable(k)
	}
}

func (w *ownWalk) reachable(k codex.Class) {
	for look := range k.Members() {
		if look.Member().Kind() == symbols.Method && ownCode(k, look) && look.Visibility() != symbols.Private && !strings.EqualFold(look.Name(), token.TextConstructor) {
			w.pending = append(w.pending, ownCall{look: look, exact: true})
		}
	}
}

func ownCode(k codex.Class, look codex.Lookup) bool {
	declaring := look.Declaring().Name()
	if declaring == k.Name() {
		return true
	}
	for trait := range k.Decl().Traits() {
		if strings.EqualFold(trait, declaring) {
			return true
		}
	}
	return false
}

func (a *Analyzer) traitsFollowed(k codex.Class) bool {
	for range k.Decl().Adaptations() {
		return false
	}
	for name := range k.Decl().Traits() {
		t, ok := a.cb.Class(name)
		if !ok || t.Decl().Kind() != symbols.Trait || !a.analysed(t.Decl().File().Path()) || !a.readable(t.Decl().File()) {
			return false
		}
		for range t.Decl().Traits() {
			return false
		}
	}
	return true
}

func lambdaWritten(k codex.Class, property string) bool {
	for look := range k.Members() {
		m := look.Member()
		if m.Kind() != symbols.Method || !ownCode(k, look) {
			continue
		}
		for written := range m.LambdaWrites() {
			if written == property {
				return true
			}
		}
	}
	return false
}
