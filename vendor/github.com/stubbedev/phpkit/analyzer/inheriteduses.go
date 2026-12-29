package analyzer

import (
	"encoding/binary"
	"iter"
	"slices"
	"strings"
	"unsafe"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// leastHeirs is how many classes ask what methods they inherit do before the answers are
// shared between them.
const leastHeirs = 3

// inheritedUses shares between classes what the methods do that they inherit: the same in
// all that have methods of their own for the same ones of those that inherited code calls.
type inheritedUses struct {
	bases map[string]*inheritedCalls
	heirs map[heirKey]*heir
	known map[viewKey]heirView
	views [][]loweredName
	last  string
	asked int
}

func newMethodUses() methodUses {
	return methodUses{places: map[methodUseKey]int{}, lambdas: map[string]propertySet{}, inherited: inheritedUses{bases: map[string]*inheritedCalls{}, heirs: map[heirKey]*heir{}, known: map[viewKey]heirView{}}}
}

func (u *inheritedUses) reset() {
	clear(u.bases)
	clear(u.heirs)
	clear(u.known)
	clear(u.views)
	u.views, u.last, u.asked = u.views[:0], token.TextNone, 0
}

// from tells whether enough classes asked, of which this is one.
func (u *inheritedUses) from(class string) bool {
	if u.last != class {
		u.last, u.asked = class, u.asked+1
	}
	return u.asked >= leastHeirs
}

// inheritedCalls is what the methods call that were reached in a class: methods of their
// own object, and those of classes that they name.
type inheritedCalls struct {
	walked  map[codex.Member]bool
	called  map[loweredName]bool
	names   []loweredName
	classes map[loweredName]bool
}

func (c *inheritedCalls) add(name loweredName) {
	if !c.called[name] {
		c.called[name], c.names = true, append(c.names, name)
	}
}

type heirKey struct{ class, base string }

// heir is a class as the methods see it that it inherits. Of the names they call, own holds
// those that it has a method of its own for, in order; seen of them were looked up. It is
// apart where its own methods do not tell all.
type heir struct {
	methods map[loweredName]string
	own     []loweredName
	seen    int
	view    heirView
	apart   bool
}

type viewKey struct {
	base  string
	own   string
	final bool
}

// heirView numbers what classes have in common for which inherited methods do the same.
type heirView int

const noView heirView = 0

func (u *inheritedUses) replaced(view heirView, name loweredName) bool {
	_, own := slices.BinarySearch(u.views[view-1], name)
	return own
}

// viewOf gives what a class has in common with others for an inherited method and those that
// it comes to call. There is nothing where they may tell the class by anything else.
func (a *Analyzer) viewOf(class codex.Class, look codex.Lookup, kind ownUseKind) heirView {
	u := &a.methodUses.inherited
	if !u.from(class.Name()) {
		return noView
	}
	base, h := a.heirOf(class, look)
	if h == nil || (kind == propertiesWritten || kind == propertiesSeenWritten || kind == propertiesDeclaredWritten) && len(h.own) > 0 && (a.writesThrough(class, token.TextSet) || a.writesThrough(class, token.TextGet)) {
		return noView
	}
	if h.view == noView {
		key := viewKey{base: base.Name(), own: namesKey(h.own), final: class.Decl().Flags()&symbols.Final != 0}
		if h.view = u.known[key]; h.view == noView {
			u.views = append(u.views, h.own)
			h.view = heirView(len(u.views))
			u.known[key] = h.view
		}
	}
	return h.view
}

// sharedUse gives the methods of its own that a class comes to run by a method that it
// inherits, and adds what the inherited ones do that run until then. It is worked out once for
// all classes that have the same in common.
func (a *Analyzer) sharedUse(class codex.Class, look codex.Lookup, ask useAsk, own *methodUse) (iter.Seq[string], bool) {
	if ask.view != noView {
		return nil, false
	}
	ask.view = a.viewOf(class, look, ask.kind)
	if ask.view == noView {
		return nil, false
	}
	w := &a.methodUses
	if ask.kind == propertiesWritten && len(w.inherited.views[ask.view-1]) == 0 {
		return nil, true
	}
	shared := w.found[a.useOf(class, look, ask)]
	own.escapes, own.unknown, own.bodies = own.escapes || shared.escapes, shared.unknown, shared.bodies
	own.properties, own.replaced, own.givesThis = shared.properties, shared.replaced, own.givesThis || shared.givesThis
	if len(shared.replacements) == 0 {
		return nil, true
	}
	return slices.Values(shared.replacements), true
}

// replacedCall names the method that a class with the view has of its own for a call in an
// inherited one, if it has any.
func (a *Analyzer) replacedCall(class codex.Class, look codex.Lookup, name string, view heirView) (string, bool) {
	if reachedFrom(a.classWithBody(class, look), class, name, codex.Class.Method) != class {
		return token.TextNone, false
	}
	u := &a.methodUses.inherited
	if u.replaced(view, a.lowered(name)) {
		return name, true
	}
	called, ok := class.Method(name)
	return token.TextCall, (!ok || called.Member().Origin() == codex.PseudoMethod) && u.replaced(view, a.lowered(token.TextCall))
}

func namesKey(names []loweredName) string {
	out := make([]byte, 0, len(names)*int(unsafe.Sizeof(loweredName(0))))
	for _, name := range names {
		out = binary.LittleEndian.AppendUint32(out, uint32(name))
	}
	return string(out)
}

// heirOf gives the nearest ancestor of a class that has a method of its own for one that a
// method they inherit comes to call, and the class as an heir of it.
func (a *Analyzer) heirOf(class codex.Class, look codex.Lookup) (codex.Class, *heir) {
	parent, ok := a.cb.Class(class.Decl().Parent())
	if !ok || parent.Extends(class.Name()) {
		return codex.Class{}, nil
	}
	base := parent
	if !ownCode(parent, look) {
		if above, h := a.heirOf(parent, look); h != nil && len(h.own) == 0 {
			base = above
		}
	}
	calls := a.callsInherited(base, look)
	u, key := &a.methodUses.inherited, heirKey{class: class.Name(), base: base.Name()}
	h, known := u.heirs[key]
	if !known {
		h = a.newHeir(class, base)
		u.heirs[key] = h
	}
	a.replacesOf(h, class, base, calls)
	if h.apart || calls.classes[a.lowered(class.Name())] || len(calls.classes) > 0 && a.cb.HasAliases() {
		return codex.Class{}, nil
	}
	return base, h
}

// newHeir finds the methods that a class does not have from its base.
func (a *Analyzer) newHeir(class, base codex.Class) *heir {
	h := &heir{methods: map[loweredName]string{}}
	for k, ok := class, true; !strings.EqualFold(k.Name(), base.Name()); k, ok = a.cb.Class(k.Decl().Parent()) {
		if !ok {
			h.apart = true
			break
		}
		decl := k.Decl()
		for m := range decl.Members(a) {
			if m.Kind() == symbols.Method {
				h.methods[a.lowered(m.Name())] = m.Name()
			}
		}
		for adaptation := range decl.Adaptations() {
			h.methods[a.lowered(adaptation.Alias())] = adaptation.Alias()
		}
		for name := range decl.Traits() {
			h.apart = h.apart || base.Extends(name)
			a.addMethods(h, name)
		}
		for name := range decl.Interfaces() {
			a.addMethods(h, name)
		}
	}
	return h
}

func (a *Analyzer) addMethods(h *heir, class string) {
	k, ok := a.cb.Class(class)
	if !ok {
		return
	}
	for look := range k.Members() {
		if look.Member().Kind() == symbols.Method {
			h.methods[a.lowered(look.Name())] = look.Name()
		}
	}
}

// replacesOf adds to what a class has of its own the names that inherited methods were found to
// call since.
func (a *Analyzer) replacesOf(h *heir, class, base codex.Class, calls *inheritedCalls) {
	if h.seen == len(calls.names) {
		return
	}
	var own []loweredName
	if len(h.methods) < len(calls.names)-h.seen {
		for name := range h.methods {
			if calls.called[name] {
				own = append(own, name)
			}
		}
	} else {
		own = slices.Clone(h.own)
		for _, name := range calls.names[h.seen:] {
			if _, ok := h.methods[name]; ok {
				own = append(own, name)
			}
		}
	}
	h.seen = len(calls.names)
	if len(own) == len(h.own) {
		return
	}
	slices.Sort(own)
	h.own, h.view = own, noView
	for _, name := range own {
		mine, _ := class.Method(h.methods[name])
		theirs, inherited := base.Method(h.methods[name])
		h.apart = h.apart || inherited && (mine.Member().Flags()^theirs.Member().Flags())&symbols.Static != 0
	}
}

// callsInherited gives what the methods call that were reached from any one method that heirs
// of a class have from it, after following this one.
func (a *Analyzer) callsInherited(base codex.Class, look codex.Lookup) *inheritedCalls {
	bases := a.methodUses.inherited.bases
	c, known := bases[base.Name()]
	if !known {
		c = &inheritedCalls{walked: map[codex.Member]bool{}, called: map[loweredName]bool{}, classes: map[loweredName]bool{}}
		bases[base.Name()] = c
		for _, handler := range [...]string{token.TextSet, token.TextGet} {
			c.add(a.lowered(handler))
			if handling, ok := base.Method(handler); ok {
				a.followInherited(c, base, handling)
			}
		}
	}
	a.followInherited(c, base, look)
	return c
}

func (a *Analyzer) followInherited(c *inheritedCalls, base codex.Class, look codex.Lookup) {
	pending := []codex.Lookup{look}
	for len(pending) > 0 {
		look := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if c.walked[look.Member()] {
			continue
		}
		c.walked[look.Member()] = true
		follow := func(name string) {
			c.add(a.lowered(name))
			called, ok := a.methodCalledFrom(base, look, name)
			if !ok || called.Member().Origin() == codex.PseudoMethod {
				c.add(a.lowered(token.TextCall))
				called, ok = base.Method(token.TextCall)
			}
			if ok {
				pending = append(pending, called)
			}
		}
		for name := range look.Member().Body(a).Calls() {
			follow(name)
		}
		if look.Member().Body(a).Flags()&codex.CallsNamedClass != 0 {
			a.namedInherited(base, look, c, follow)
		}
	}
}

// namedInherited follows the calls in a method that name a class: the one that has the method
// stands for that of the object.
func (a *Analyzer) namedInherited(base codex.Class, look codex.Lookup, c *inheritedCalls, follow func(name string)) {
	if !a.followable(look.Member().File()) {
		return
	}
	site, ok := a.methodSite(base, look)
	owner, owned := site.owner()
	if !ok || !owned {
		return
	}
	ast.WalkOwnCode(site.body, func(n ast.Node) bool {
		call, ok := ast.As[ast.StaticCall](n)
		if !ok {
			return true
		}
		ref, named := codex.ClassOf(call.Class(), site.src)
		if !named {
			return true
		}
		if class, ok := a.siteClass(site, call.Class()); ok && strings.EqualFold(class.Name(), base.Name()) && call.Name().Kind() == ast.KindIdentifierExpr {
			follow(call.Name().Span().Text(site.src.Text))
		}
		if !strings.EqualFold(ref.Name, owner.declaring.Name()) {
			c.classes[a.lowered(ref.Name)] = true
		}
		return true
	})
}
