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

type setterPath struct {
	key string
	typ types.Type
}

type setterWrite struct {
	property string
	param    int
}

type setterWalk struct {
	a       *Analyzer
	class   codex.Class
	untold  codex.BodyFlags
	through []codex.Member
	writes  []setterWrite
}

type fluentCall struct {
	call    ast.Expr
	object  string
	certain bool
}

type propertyWrites struct {
	a        *Analyzer
	class    codex.Class
	property string
	untold   codex.BodyFlags
	visited  []codex.Member
}

func (a *Analyzer) setterCalled(object string, d declared, args []argument, s *scope) {
	walk := &a.setterWalk
	walk.begin(a, d.class)
	walk.follow(d.look)
	for _, w := range walk.writes {
		if t, ok := a.setterStored(d, w, args); ok {
			s.setterWrote(object+pathSeparator+w.property, t)
		}
	}
}

func (w *setterWalk) begin(a *Analyzer, k codex.Class) {
	w.a, w.class, w.untold = a, k, a.setterUntold(k)
	w.through, w.writes = w.through[:0], w.writes[:0]
}

func (w *setterWalk) follow(look codex.Lookup) {
	mark, depth := len(w.writes), len(w.through)
	if !w.collect(look) {
		w.writes = w.writes[:mark]
	}
	w.through = w.through[:depth]
}

func (w *setterWalk) collect(look codex.Lookup) bool {
	m := look.Member()
	w.a.readsTwin(m.File())
	if m.Flags()&symbols.Static != 0 || m.Body()&w.untold != 0 || slices.Contains(w.through, m) || writesHooked(w.class, m) {
		return false
	}
	callees := w.a.setterCalleesOf(w.class, look)
	if callees.unknown {
		return false
	}
	for stored := range m.Stores() {
		if ownProperty(w.class, look, stored.Property) && !callees.writes(stored.Property) && !w.a.laterWritten(w.class, m, stored.Property, w.untold, codex.Member{}) {
			w.writes = append(w.writes, setterWrite{property: stored.Property, param: stored.Param})
		}
	}
	w.through = append(w.through, m)
	if m.Body()&codex.ReturnsThis == 0 && returnsThisOn(w.class, look, nil) {
		for passed := range m.PassesThroughChain() {
			if !w.pass(m, passed, callees) {
				return false
			}
		}
		return true
	}
	for passed := range m.Passes() {
		if !w.pass(m, passed, callees) {
			return false
		}
	}
	return true
}

func (w *setterWalk) pass(m codex.Member, passed codex.Passed, callees setterCallees) bool {
	called, ok := w.class.Method(passed.Method)
	if !ok || passed.Arg >= called.Member().NumParams() {
		return true
	}
	if called.Member().Param(passed.Arg).Flags()&symbols.ByRef != 0 {
		return false
	}
	mark := len(w.writes)
	w.follow(called)
	kept := w.writes[:mark]
	for _, write := range w.writes[mark:] {
		if write.param == passed.Arg && !writesNamed(m, write.property) && !callees.writes(write.property) && !w.a.laterWritten(w.class, m, write.property, w.untold, called.Member()) {
			kept = append(kept, setterWrite{property: write.property, param: passed.Param})
		}
	}
	w.writes = kept
	return true
}

func ownProperty(k codex.Class, method codex.Lookup, property string) bool {
	look, ok := k.Property(property)
	switch {
	case !ok || look.Member().Flags()&symbols.Static != 0:
		return false
	case look.Declaring().Name() == method.Declaring().Name():
		return true
	case look.Visibility() == symbols.Private:
		return ownCode(k, look) && ownCode(k, method)
	}
	for m := range method.Declaring().Members() {
		if m.Kind() == symbols.Property && m.Visibility() == symbols.Private && m.Name() == property {
			return false
		}
	}
	return true
}

func (a *Analyzer) setterUntold(k codex.Class) codex.BodyFlags {
	if untold, ok := a.setterUntolds[k.Name()]; ok {
		return untold
	}
	untold := codex.WritesUnnamed
	if !final(k.Decl()) || handsThisOut(k) {
		untold |= codex.RunsOutside
	}
	a.setterUntolds[k.Name()] = untold
	return untold
}

func handsThisOut(k codex.Class) bool {
	handsOut := func(m codex.Member) bool { return m.Kind() == symbols.Method && m.Body()&codex.HandsThisOut != 0 }
	for look := range k.Members() {
		if handsOut(look.Member()) {
			return true
		}
	}
	for ancestor := range k.Ancestors() {
		for m := range ancestor.Members() {
			if handsOut(m) {
				return true
			}
		}
	}
	return false
}

func (a *Analyzer) laterWritten(k codex.Class, m codex.Member, property string, untold codex.BodyFlags, writer codex.Member) bool {
	a.readsTwin(m.File())
	for name := range m.CallsAnywhere() {
		called, ok := k.Method(name)
		if !ok || called.Member() != writer && (&propertyWrites{a: a, class: k, property: property, untold: untold}).in(called) {
			return true
		}
	}
	return false
}

func (a *Analyzer) setterReceiver(object ast.Expr, inner fluentCall) (fluentCall, bool) {
	if inner.object != token.TextNone && inner.call == object {
		return inner, true
	}
	key, ok := a.stateKey(object)
	return fluentCall{object: key, certain: true}, ok
}

func fluentReturned(call ast.Expr, on fluentCall, called declared, returned types.Type) fluentCall {
	if !called.ok {
		return fluentCall{}
	}
	switch {
	case returnsThisOn(called.class, called.look, nil):
	case returned.Kind() == types.KindNamed && strings.EqualFold(returned.Class(), called.class.Name()):
		on.certain = false
	default:
		return fluentCall{}
	}
	return fluentCall{call: call, object: on.object, certain: on.certain}
}

func returnsThisOn(k codex.Class, look codex.Lookup, through []codex.Member) bool {
	m := look.Member()
	if m.Body()&codex.ReturnsThis != 0 {
		return true
	}
	if m.Flags()&symbols.Static != 0 || slices.Contains(through, m) {
		return false
	}
	chained := false
	for name := range m.ReturnedChain() {
		called, ok := k.Method(name)
		if !ok || called.Member().Flags()&symbols.Static != 0 || !dispatchedFrom(k, look, called) || !returnsThisOn(k, called, append(through, m)) {
			return false
		}
		chained = true
	}
	return chained
}

func dispatchedFrom(k codex.Class, caller, called codex.Lookup) bool {
	if called.Visibility() == symbols.Private {
		return strings.EqualFold(called.Declaring().Name(), caller.Declaring().Name())
	}
	for m := range caller.Declaring().Members() {
		if m.Kind() == symbols.Method && m.Visibility() == symbols.Private && strings.EqualFold(m.Name(), called.Name()) {
			return false
		}
	}
	return final(k.Decl()) || called.Member().Flags()&symbols.Final != 0
}

func (a *Analyzer) settersKept(held []setterPath, object string, called declared) []setterPath {
	return slices.DeleteFunc(held, func(p setterPath) bool {
		return pathUnder(p.key, object) && (!called.ok || !a.keepsSetter(called, p.key[len(object):]))
	})
}

func (a *Analyzer) keepsSetter(called declared, rest string) bool {
	property, ok := propertyOf(rest)
	writes := propertyWrites{a: a, class: called.class, property: property, untold: a.setterUntold(called.class)}
	if rest != pathSeparator+property {
		writes.untold |= codex.RunsOutside
	}
	return ok && !writes.in(called.look)
}

func (w *propertyWrites) in(look codex.Lookup) bool {
	w.a.readsTwin(look.Member().File())
	m := look.Member()
	if slices.Contains(w.visited, m) {
		return false
	}
	w.visited = append(w.visited, m)
	if m.Body()&w.untold != 0 || abstract(look) || m.Origin() != codex.Declared || writesHooked(w.class, m) || writesNamed(m, w.property) || w.a.setterCalleesOf(w.class, look).writes(w.property) {
		return true
	}
	for name := range m.CallsAnywhere() {
		called, ok := w.class.Method(name)
		if !ok || w.in(called) {
			return true
		}
	}
	return false
}

func writesNamed(m codex.Member, property string) bool {
	for name := range m.WritesAnywhere() {
		if name == property {
			return true
		}
	}
	for name := range m.Lends() {
		if name == property {
			return true
		}
	}
	return false
}

func writesHooked(k codex.Class, m codex.Member) bool {
	for name := range m.WritesAnywhere() {
		if look, ok := k.Property(name); ok && look.Member().Body()&codex.HookedProperty != 0 {
			return true
		}
	}
	return false
}

func (a *Analyzer) setterStored(d declared, w setterWrite, args []argument) (types.Type, bool) {
	param := d.look.Member().Param(w.param)
	value := param.Default()
	for i, arg := range args {
		if arg.unpack {
			return types.Type{}, false
		}
		if arg.name == param.Name() || arg.name == token.TextNone && i == w.param {
			value = arg.typ
		}
	}
	look, ok := d.class.Property(w.property)
	if !ok || value.IsNil() {
		return types.Type{}, false
	}
	for _, native := range [...]types.Type{param.Native(), look.Member().Native()} {
		if value = a.setterCoerced(value, native); value.IsNil() {
			return types.Type{}, false
		}
	}
	return value, true
}

func (a *Analyzer) setterCoerced(value, native types.Type) types.Type {
	if native.IsNil() {
		return value
	}
	native = a.expand(a.arena.Import(native))
	if a.check.Contains(native, value) {
		return value
	}
	if kept := a.check.Intersect(a.arena, value, native); kept.Kind() != types.KindNever {
		return kept
	}
	return native
}

func (s *scope) setterWrote(key string, t types.Type) {
	s.forgetSetters(func(known string) bool { return pathUnder(known, key) || known == key })
	s.setters = append(s.setters, setterPath{key: key, typ: t})
}

func (s *scope) forgetSetters(forgotten func(key string) bool) {
	if len(s.setters) > 0 {
		s.setters = slices.DeleteFunc(s.setters, func(p setterPath) bool { return forgotten(p.key) })
	}
}

func (s *scope) setterPath(key string) (types.Type, bool) {
	for _, p := range s.setters {
		if p.key == key {
			return p.typ, true
		}
	}
	return types.Type{}, false
}

func (s *scope) held(key string) (types.Type, bool) {
	if t, ok := s.setterPath(key); ok {
		return t, true
	}
	v, ok := s.get(key)
	return v.typ, ok && v.path && !v.typ.IsNil()
}

func (a *Analyzer) joinSetters(dst, src *scope) []setterPath {
	if len(dst.setters)+len(src.setters) == 0 {
		return dst.setters
	}
	joined := make([]setterPath, 0, len(dst.setters)+len(src.setters))
	for _, p := range dst.setters {
		if other, ok := src.held(p.key); ok {
			joined = append(joined, setterPath{key: p.key, typ: a.join(p.typ, other)})
		}
	}
	for _, p := range src.setters {
		if _, joinedAlready := dst.setterPath(p.key); joinedAlready {
			continue
		}
		if own, ok := dst.held(p.key); ok {
			joined = append(joined, setterPath{key: p.key, typ: a.join(own, p.typ)})
		}
	}
	return joined
}

func sameSetters(x, y []setterPath) bool {
	return len(x) == len(y) && !slices.ContainsFunc(x, func(p setterPath) bool { return !slices.Contains(y, p) })
}

func (s *scope) heldPaths() []variable {
	if len(s.setters) == 0 {
		return s.vars
	}
	paths := make([]variable, 0, len(s.vars)+len(s.setters))
	for _, v := range s.vars {
		if _, written := s.setterPath(v.name); !written {
			paths = append(paths, v)
		}
	}
	for _, p := range s.setters {
		paths = append(paths, variable{name: p.key, valued: documented(p.typ), path: true})
	}
	return paths
}
