package analyzer

import (
	"cmp"
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const scannedNames = 256

type scannedMethod struct {
	method  ast.Method
	name    string
	trait   codex.Class
	file    *codex.File
	at      int
	writes  []string
	assigns []string
	calls   []scannedCall
	unknown bool
}

type scannedCall struct {
	name  string
	exact bool
}

type classScan struct {
	methods          []scannedMethod
	own              int
	places           map[string]int
	positions        []int
	ranked           []walkedStmt
	contained        []ast.NodeID
	closures         scannedMethod
	nonPlain         []string
	handedOut        []scannedCall
	handsOutClosures bool
	thisEscapes      bool
	overrides        []overrideWrite
	letOut           ownUse
	letOutKnown      bool
	outside          ownUse
	outsideKnown     bool
}

type overrideWrite struct {
	property string
	writers  []string
	unseen   bool
}

type assignment struct {
	property string
	typ      types.Type
}

type bodyScan struct {
	a     *Analyzer
	site  bodySite
	class *classScan
	at    int
}

func (a *Analyzer) addScanned(c *classScan, m scannedMethod, src codex.Source) {
	at := len(c.methods)
	c.methods = slices.Grow(c.methods, 1)[:at+1]
	held := c.methods[at]
	m.writes, m.assigns, m.calls = held.writes[:0], held.assigns[:0], held.calls[:0]
	c.methods[at] = m
	c.contained = c.contained[:0]
	declaring := a.walking.class
	if m.trait != (codex.Class{}) {
		declaring = m.trait
	}
	look, _ := declaring.Method(m.name)
	b := bodyScan{a: a, site: bodySite{ownedBy: siteOwner{class: a.walking.class, declaring: declaring}, member: look.Member(), body: m.method.Body().Node(), src: src}, class: c, at: at}
	b.walk(b.site.body, false)
}

func (c *classScan) declaredMethod(member codex.Member) (*scannedMethod, bool) {
	at := member.Span()
	declares := func(m *scannedMethod) bool { return m.file == member.File() && m.method.Span() == at }
	i, found := slices.BinarySearchFunc(c.methods[:c.own], at.Start, func(m scannedMethod, start uint32) int { return cmp.Compare(m.method.Span().Start, start) })
	if found && declares(&c.methods[i]) {
		return &c.methods[i], true
	}
	for i := c.own; i < len(c.methods); i++ {
		if declares(&c.methods[i]) {
			return &c.methods[i], true
		}
	}
	return nil, false
}

func (c *classScan) walkedBefore(m *scannedMethod, current string) bool {
	walking, ok := c.method(current)
	return ok && c.positions[m.at] < c.positions[walking.at]
}

func (c *classScan) declaredAt(at int) (*scannedMethod, bool) {
	i, found := slices.BinarySearchFunc(c.methods[:c.own], at, func(m scannedMethod, at int) int { return cmp.Compare(m.at, at) })
	if !found {
		return nil, false
	}
	return &c.methods[i], true
}

func (b *bodyScan) scanned() *scannedMethod { return &b.class.methods[b.at] }

func (c *classScan) index(name string) int {
	if c.places != nil {
		return placeOf(c.places, name)
	}
	return slices.IndexFunc(c.methods, func(m scannedMethod) bool { return strings.EqualFold(m.name, name) })
}

func (c *classScan) method(name string) (*scannedMethod, bool) {
	i := c.index(name)
	if i < 0 {
		return nil, false
	}
	return &c.methods[i], true
}

func addName(names []string, name string) []string {
	if slices.ContainsFunc(names, func(n string) bool { return n == name }) {
		return names
	}
	return append(names, name)
}

func addNames(names []string, added iter.Seq[string]) []string {
	for name := range added {
		names = addName(names, name)
	}
	return names
}

func (b *bodyScan) walk(root ast.Node, closure bool) {
	ast.WalkOwnCode(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindFunctionDecl:
			return false
		case ast.KindClosure:
			if n.ID() != root.ID() {
				b.class.handsOutClosures = true
				b.walk(ast.Narrow[ast.Closure](n).Body().Node(), true)
				return false
			}
		case ast.KindArrowFunction:
			if n.ID() != root.ID() {
				b.class.handsOutClosures = true
				b.walk(ast.Narrow[ast.ArrowFunction](n).Body().Node(), true)
				return false
			}
		}
		b.enter(n, closure)
		return true
	})
}

func (b *bodyScan) enter(n ast.Node, closure bool) {
	codex.ThisOperands(n, b.site.src, b.holdThis)
	if !b.a.lentToCall(b.site, n, func(property string) { b.wrote(property, closure) }) {
		b.unknown(closure)
	}
	e := ast.Narrow[ast.Expr](n)
	switch n.Kind() {
	case ast.KindVariable:
		if codex.IsThis(e, b.site.src.Text) && !slices.Contains(b.class.contained, n.ID()) {
			b.unknown(closure)
			b.class.thisEscapes = true
		}
	case ast.KindMethodCall:
		b.methodCall(ast.Narrow[ast.MethodCall](e), closure)
	case ast.KindStaticCall:
		b.staticCall(ast.Narrow[ast.StaticCall](e), closure)
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](e)
		b.write(as.Target(), !as.ByRef() && as.Target().Kind() == ast.KindPropertyFetch, closure)
		if as.ByRef() {
			b.write(as.Value(), false, closure)
		}
	case ast.KindPostfix:
		b.write(ast.Narrow[ast.Postfix](e).Operand(), false, closure)
	case ast.KindUnary:
		if u := ast.Narrow[ast.Unary](e); u.Op() == token.Increment || u.Op() == token.Decrement {
			b.write(u.Operand(), false, closure)
		}
	case ast.KindUnset:
		for _, v := range ast.Narrow[ast.Unset](n).Vars().All() {
			b.write(v, false, closure)
		}
	case ast.KindForeach:
		f := ast.Narrow[ast.Foreach](n)
		b.write(f.Key(), false, closure)
		b.write(f.Value(), false, closure)
		if f.ByRef() {
			b.write(f.Subject(), false, closure)
		}
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			b.write(item.Value(), false, closure)
		}
	case ast.KindInclude, ast.KindEval:
		b.unknown(closure)
	}
}

func (b *bodyScan) unknown(closure bool) {
	b.scanned().unknown = true
	if closure {
		b.class.closures.unknown = true
	}
}

func (b *bodyScan) holdThis(e ast.Expr, use codex.ThisUse) {
	b.class.contained = append(b.class.contained, e.ID())
	if use == codex.ThisLetOut {
		b.class.thisEscapes = true
	}
}

func (b *bodyScan) methodCall(m ast.MethodCall, closure bool) {
	if !codex.IsThis(m.Object(), b.site.src.Text) {
		return
	}
	name, ok := codex.MemberName(m.Name(), b.site.src.Text)
	if !ok {
		b.unknown(closure)
		return
	}
	b.called(scannedCall{name: name}, m.Args().RestPlaceholder(), closure)
}

func (b *bodyScan) staticCall(c ast.StaticCall, closure bool) {
	class := c.Class()
	late, self := codex.SelfNamed(class, b.site.src)
	exact := false
	switch {
	case codex.IsThis(class, b.site.src.Text):
	case self:
		exact = late == types.Exact
	case class.Kind() == ast.KindConstFetch:
		return
	default:
		b.unknown(closure)
		return
	}
	name, ok := codex.MemberName(c.Name(), b.site.src.Text)
	if !ok {
		b.unknown(closure)
		return
	}
	b.called(scannedCall{name: name, exact: exact}, c.Args().RestPlaceholder(), closure)
}

func (b *bodyScan) called(call scannedCall, firstClass, closure bool) {
	if firstClass {
		b.class.handedOut = append(b.class.handedOut, call)
		return
	}
	b.scanned().calls = append(b.scanned().calls, call)
	if closure {
		b.class.closures.calls = append(b.class.closures.calls, call)
	}
}

func (b *bodyScan) write(target ast.Expr, plain, closure bool) {
	if target.IsNil() {
		return
	}
	if target.Kind() == ast.KindArray || target.Kind() == ast.KindList {
		for _, item := range arrayItems(target).All() {
			if !item.IsNil() {
				b.write(item.Value(), false, closure)
			}
		}
		return
	}
	for target.Kind() == ast.KindArrayDimFetch {
		target = ast.Narrow[ast.ArrayDimFetch](target).Array()
	}
	if target.Kind() != ast.KindPropertyFetch {
		return
	}
	name, ok := codex.PropertyName(ast.Narrow[ast.PropertyFetch](target), b.site.src.Text)
	if !ok {
		b.unknown(closure)
		return
	}
	if plain && !closure {
		m := b.scanned()
		m.writes, m.assigns = addName(m.writes, name), addName(m.assigns, name)
		return
	}
	b.wrote(name, closure)
}

func (b *bodyScan) wrote(property string, closure bool) {
	m := b.scanned()
	m.writes = addName(m.writes, property)
	if closure {
		b.class.closures.writes = addName(b.class.closures.writes, property)
	}
	b.class.nonPlain = addName(b.class.nonPlain, property)
}

func arrayItems(e ast.Expr) ast.Nodes[ast.ArrayItem] {
	if e.Kind() == ast.KindList {
		return ast.Narrow[ast.List](e).Items()
	}
	return ast.Narrow[ast.Array](e).Items()
}

func (a *Analyzer) classScan() *classScan {
	if a.walking.scan != nil {
		return a.walking.scan
	}
	c := a.freshScan(scannable(a.walking.members))
	a.walking.scan = c
	for i, m := range a.walking.members.All() {
		if method, ok := ast.As[ast.Method](m); ok && !method.Body().IsNil() {
			a.addScanned(c, scannedMethod{method: method, name: method.Name().Span().Text(a.src.Text), file: a.file, at: i}, a.src)
		}
	}
	c.own = len(c.methods)
	for i, m := range a.walking.members.All() {
		if use, ok := ast.As[ast.TraitUse](m); ok {
			for _, name := range use.Traits().All() {
				a.scanTrait(c, names.NameOf(a.src.Names, name, a.src.Text), i)
			}
		}
	}
	if len(c.methods) > scannedNames {
		c.places = placesByName(len(c.methods), func(i int) (string, bool) { return c.methods[i].name, true })
	}
	c.walkPositions(a.walking.members, a.src.Text)
	if a.walking.class.Decl().Parent() != token.TextNone {
		a.overrideWrites(c)
	}
	return c
}

func (a *Analyzer) freshScan(methods int) *classScan {
	n := len(a.spareScans)
	if n == 0 {
		return &classScan{methods: make([]scannedMethod, 0, methods)}
	}
	c := a.spareScans[n-1]
	a.spareScans = a.spareScans[:n-1]
	c.methods = slices.Grow(c.methods, methods)
	return c
}

func (a *Analyzer) leaveWalk(outer walking) {
	if c := a.walking.scan; c != nil && c != outer.scan {
		c.empty()
		a.spareScans = append(a.spareScans, c)
	}
	a.walking = outer
}

func (c *classScan) empty() {
	for i := range c.methods {
		c.methods[i].empty()
	}
	c.closures.empty()
	*c = classScan{
		methods: c.methods[:0], positions: c.positions[:0], ranked: emptied(c.ranked), closures: c.closures,
		nonPlain: emptied(c.nonPlain), handedOut: emptied(c.handedOut), contained: c.contained[:0], overrides: emptied(c.overrides),
	}
}

func (m *scannedMethod) empty() {
	*m = scannedMethod{writes: emptied(m.writes), assigns: emptied(m.assigns), calls: emptied(m.calls)}
}

func emptied[T any](s []T) []T {
	clear(s)
	return s[:0]
}

func scannable(members ast.Nodes[ast.Member]) int {
	n := 0
	for _, m := range members.All() {
		if method, ok := ast.As[ast.Method](m); ok && !method.Body().IsNil() {
			n++
		}
	}
	return n
}

func (a *Analyzer) scanTrait(c *classScan, name string, at int) {
	trait, _ := a.cb.Class(name)
	file := trait.Decl().File()
	in := a.fileInput(file)
	decl := classDeclAt(in.Tree, trait.Decl().Span())
	src := codex.Source{Path: in.Scan.Path(), Text: in.Src, Names: in.Names, In: trait.Decl().Enclosing()}
	for _, m := range decl.Members.All() {
		method, ok := ast.As[ast.Method](m)
		if !ok || method.Body().IsNil() {
			continue
		}
		scanned := scannedMethod{method: method, name: method.Name().Span().Text(in.Src), trait: trait, file: file, at: at}
		replaced := c.index(scanned.name) >= 0
		a.addScanned(c, scanned, src)
		if replaced {
			c.methods = c.methods[:len(c.methods)-1]
		}
	}
}

func classDeclAt(tree *ast.File, at ast.Span) symbols.ClassDecl {
	var found symbols.ClassDecl
	ast.Walk(tree.Program(), func(n ast.Node) bool {
		if decl, ok := symbols.ClassDeclOf(n); ok && decl.Span == at {
			found = decl
			return false
		}
		span := n.Span()
		return found.Span != at && span.Start <= at.Start && at.End <= span.End
	})
	return found
}

func (a *Analyzer) overrideWrites(c *classScan) {
	k := a.walking.class
	var properties []string
	for look := range k.OwnMembers() {
		if look.Member().Kind() == symbols.Property && look.Member().Flags()&symbols.Static == 0 && ownWritten(k, look) {
			properties = append(properties, look.Name())
		}
	}
	if len(properties) == 0 {
		return
	}
	parent, hasParent := a.cb.Class(k.Decl().Parent())
	for look := range k.Members() {
		if look.Member().Kind() != symbols.Method || look.Visibility() == symbols.Private || strings.EqualFold(look.Name(), token.TextConstructor) {
			continue
		}
		if _, ok := c.method(look.Name()); !ok {
			continue
		}
		if hasParent {
			overridden, ok := parent.Method(look.Name())
			if !ok || overridden.Visibility() == symbols.Private {
				continue
			}
		}
		c.overrides = a.overrideWritesOf(c, look.Name(), properties, c.overrides)
	}
}

func (a *Analyzer) overrideWritesOf(c *classScan, root string, properties []string, out []overrideWrite) []overrideWrite {
	written, escapes, known := a.collectWrites(c, root)
	for _, property := range properties {
		if known && !slices.Contains(written, property) {
			continue
		}
		w := overrideWrite{property: property, unseen: !known || slices.Contains(c.nonPlain, property)}
		if !w.unseen {
			for _, name := range c.followedMethods(root, escapes) {
				if m, _ := c.method(name); slices.Contains(m.assigns, property) {
					w.writers = append(w.writers, m.name)
				}
			}
			if len(w.writers) == 0 {
				continue
			}
		}
		out = append(out, w)
	}
	return out
}

func ownWritten(k codex.Class, property codex.Lookup) bool {
	switch property.Visibility() {
	case symbols.Private:
		return true
	case symbols.Protected:
		return k.Decl().Flags()&symbols.Final != 0
	}
	return false
}

const walkBuffer = 16

func (a *Analyzer) collectWrites(c *classScan, root string) ([]string, bool, bool) {
	k := a.walking.class
	handler, magic := k.Method(token.TextCall)
	magic = magic && ownCode(k, handler)
	var written []string
	var visitedBuf [walkBuffer]string
	var pendingBuf [walkBuffer]scannedCall
	visited, pending := visitedBuf[:0], append(pendingBuf[:0], scannedCall{name: root, exact: true})
	escapes, followedOut, closures := false, false, false
	for {
		if len(pending) == 0 {
			if !escapes || followedOut {
				break
			}
			followedOut = true
			pending = append(pending, c.handedOut...)
			closures = c.handsOutClosures
			if c.thisEscapes {
				for _, m := range c.methods {
					if look, ok := k.Method(m.name); ok && look.Visibility() != symbols.Private && !strings.EqualFold(m.name, token.TextConstructor) {
						pending = append(pending, scannedCall{name: m.name, exact: true})
					}
				}
			}
			if !closures {
				continue
			}
			if c.closures.unknown {
				return nil, false, false
			}
			for _, name := range c.closures.writes {
				written = addName(written, name)
			}
			pending = append(pending, c.closures.calls...)
			continue
		}
		call := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		look, ok := k.Method(call.name)
		if !ok || !ownCode(k, look) {
			if magic {
				return nil, false, false
			}
			escapes = true
			continue
		}
		m := look.Member()
		scanned, ok := c.method(call.name)
		if !ok || m.Flags()&symbols.Abstract != 0 {
			escapes = true
			continue
		}
		if !call.exact && !runsExactly(declared{member: m, class: k}) {
			escapes = true
		}
		if slices.ContainsFunc(visited, func(v string) bool { return strings.EqualFold(v, call.name) }) {
			continue
		}
		visited = append(visited, call.name)
		if scanned.unknown || m.Body(a).GivesThis() || m.Body(a).Flags()&codex.WritesAnyProperty != 0 {
			return nil, false, false
		}
		escapes = escapes || m.Body(a).Flags()&codex.RunsOutside != 0
		for _, name := range scanned.writes {
			written = addName(written, name)
		}
		pending = append(pending, scanned.calls...)
	}
	if !escapes {
		escapes = slices.ContainsFunc(written, func(name string) bool {
			look, ok := k.Property(name)
			return !ok || !ownCode(k, look)
		})
	}
	return written, escapes, true
}

func (c *classScan) followedMethods(root string, escapes bool) []string {
	var pendingBuf [walkBuffer]scannedCall
	pending := append(pendingBuf[:0], scannedCall{name: root})
	if escapes {
		pending = append(pending, c.handedOut...)
	}
	var visited []string
	for len(pending) > 0 {
		call := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		m, ok := c.method(call.name)
		if !ok || slices.Contains(visited, m.name) {
			continue
		}
		visited = append(visited, m.name)
		pending = append(pending, m.calls...)
	}
	return visited
}

func (a *Analyzer) overrideAssigned(property string) (types.Type, bool) {
	c := a.classScan()
	var union types.Type
	for _, w := range c.overrides {
		if w.property != property {
			continue
		}
		if w.unseen {
			return types.Type{}, false
		}
		for _, name := range w.writers {
			t, ok := a.walkedAssigned(c, name, property)
			if !ok {
				return types.Type{}, false
			}
			union = a.arena.Union(union, t)
		}
	}
	return union, true
}

func (a *Analyzer) walkedAssigned(c *classScan, writer, property string) (types.Type, bool) {
	m, _ := c.method(writer)
	if !c.walkedBefore(m, a.walking.current) {
		return types.Type{}, false
	}
	exit := a.walkOf(m)
	var union types.Type
	seen := false
	for _, as := range a.calledAssigned[exit.assignedFrom:exit.assignedTo] {
		if as.property != property {
			continue
		}
		if types.HasTemplate(as.typ) {
			return types.Type{}, false
		}
		union, seen = a.arena.Union(union, as.typ), true
	}
	return union, seen
}
