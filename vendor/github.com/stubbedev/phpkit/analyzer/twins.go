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

// Users of a trait that nothing but their names tells apart are twins: the
// methods of the trait give each of them the same, with its own name. The first
// two twins are analysed, the second standing for all that follow. Those take
// over every method that gave both the same and showed no extension the class,
// and are asked the questions that extensions answered about it. A twin that
// something else names is analysed on its own.
const (
	analysedTwins = 2
	leastTwins    = analysedTwins + 2
)

type twinGroup struct {
	classes []codex.Class
	watch   *types.Watch
	methods []twinMethod
	passes  [analysedTwins]twinPass
	shared  bool
}

// twinMethod is a method of the trait: the nodes in it, whether the twins
// share it, and the nodes whose types name the class.
type twinMethod struct {
	id          ast.NodeID
	first, last ast.NodeID
	shared      bool
	naming      []namingNode
}

type namingNode struct {
	at   ast.NodeID
	node recordedNode
}

// twinPass is what the methods of the trait gave one class.
type twinPass struct {
	nodes  []recordedNode
	gave   []twinGave
	asks   []twinAsk
	issues []Issue
}

type marks struct{ scopes, sites, issues, declarations int }

type twinGave struct {
	from, to marks
	refused  bool
	passes   uint32
}

type askKind uint8

const (
	askedMethod askKind = iota
	askedProperty
	askedPropertyType
	askedRefusal
)

type twinAsk struct {
	kind     askKind
	of       MemberAccess
	declared types.Type
	callee   Callee
	gives    types.Type
	ok       bool
}

// twin is a user of the trait and its place among its twins.
type twin struct {
	group *twinGroup
	at    int
	in    renamer
	kept  renamer
}

// renamer renames types of one arena, each once.
type renamer struct {
	arena *types.Arena
	by    types.Renaming
	known map[types.ID]renamed
}

type renamed struct {
	id types.ID
	ok bool
}

func renamerOf(a *types.Arena, from, to codex.Class) renamer {
	return renamer{arena: a, by: types.Rename(from.Name(), to.Name()), known: map[types.ID]renamed{}}
}

func (r *renamer) id(id types.ID) (types.ID, bool) {
	if id == 0 {
		return 0, true
	}
	out, known := r.known[id]
	if !known {
		watch := r.arena.Watch(nil)
		t, ok := r.arena.Rename(r.arena.Type(id), r.by)
		r.arena.Watch(watch)
		out = renamed{t.ID(), ok}
		r.known[id] = out
	}
	return out.id, out.ok
}

func (r *renamer) typ(t types.Type) (types.Type, bool) {
	if t.IsNil() {
		return t, true
	}
	id, ok := r.id(t.ID())
	return r.arena.Type(id), ok
}

func (r *renamer) names(t types.Type) bool {
	if t.IsNil() {
		return false
	}
	id, ok := r.id(t.ID())
	return !ok || id != t.ID()
}

func (r *renamer) node(n recordedNode) (recordedNode, bool) {
	typ, typed := r.id(n.typ)
	native, natively := r.id(n.native)
	return recordedNode{typ: typ, native: native, fact: n.fact}, typed && natively
}

func (r *renamer) callee(c Callee) (Callee, bool) {
	class, ok := r.by.Text(c.Class)
	return Callee{Class: class, Name: c.Name}, ok
}

func (r *renamer) issue(i Issue) (Issue, bool) {
	var ok [4]bool
	i.subject.class, ok[0] = r.by.Text(i.subject.class)
	i.subject.value, ok[1] = r.typ(i.subject.value)
	i.types[0], ok[2] = r.typ(i.types[0])
	i.types[1], ok[3] = r.typ(i.types[1])
	_, named := r.by.Text(i.name)
	return i, named && ok == [4]bool{true, true, true, true}
}

// twinsOf gives each user its place among its twins, and none to a user with
// too few of them.
func (a *Analyzer) twinsOf(users []codex.Class, decl symbols.ClassDecl) []twin {
	if a.rec == nil || len(users) < a.leastTwins {
		return nil
	}
	out := make([]twin, len(users))
	var groups []*twinGroup
	for i, user := range users {
		if user.Decl().Kind() != symbols.Class || user.Decl().File() == a.file || anonymousClass(user) {
			continue
		}
		at := slices.IndexFunc(groups, func(g *twinGroup) bool {
			first := g.classes[0]
			return codex.Twins(first.Decl(), user.Decl(), a, func(x, y codex.Member) bool { return a.reachAlike(first, x, user, y) })
		})
		if at < 0 {
			at = len(groups)
			groups = append(groups, &twinGroup{})
		}
		out[i] = twin{group: groups[at], at: len(groups[at].classes)}
		groups[at].classes = append(groups[at].classes, user)
	}
	var methods []twinMethod
	for i := range out {
		if g := out[i].group; g == nil || len(g.classes) < a.leastTwins {
			out[i].group = nil
			continue
		} else if g.methods == nil {
			if methods == nil {
				methods = a.twinMethods(decl)
			}
			g.methods = slices.Clone(methods)
		}
	}
	return out
}

func (a *Analyzer) twinMethods(decl symbols.ClassDecl) []twinMethod {
	var out []twinMethod
	for _, member := range decl.Members.All() {
		method, ok := ast.As[ast.Method](member)
		if !ok || method.Body().IsNil() {
			continue
		}
		m := twinMethod{id: method.ID(), first: method.ID(), last: method.ID(), shared: !strings.EqualFold(method.Name().Span().Text(a.src.Text), token.TextConstructor)}
		ast.Walk(method.Node(), func(n ast.Node) bool {
			m.first, m.last = min(m.first, n.ID()), max(m.last, n.ID())
			m.shared = m.shared && n.Kind() != ast.KindClassDecl
			return true
		})
		out = append(out, m)
	}
	return out
}

// reachAlike reports whether calling a method of one class and a method of the
// other comes to write the same properties.
func (a *Analyzer) reachAlike(k codex.Class, x codex.Member, l codex.Class, y codex.Member) bool {
	mine, theirs := a.reach(k, x), a.reach(l, y)
	return mine.unknown == theirs.unknown && mine.escapes == theirs.escapes && mine.properties.equal(theirs.properties)
}

func (a *Analyzer) reach(k codex.Class, m codex.Member) ownUse {
	look, ok := k.MethodFrom(m)
	if !ok {
		return ownUse{unknown: true}
	}
	var own ownUse
	a.callsWrite(k, []ownCall{{look: look, exact: true}}, nil, &own)
	return own
}

func (g *twinGroup) names() []string {
	out := make([]string, len(g.classes))
	for i, k := range g.classes {
		out[i] = k.Name()
	}
	return out
}

// enterTwin starts the pass of a user, and gives what leaves it.
func (a *Analyzer) enterTwin(t *twin) func() {
	g := t.group
	if g == nil {
		return func() {}
	}
	if t.at >= analysedTwins {
		if !g.shared || g.watch.Sighted(t.at) || !a.answersAlike(t) {
			return func() {}
		}
		a.twin = t
		return func() { a.twin = nil }
	}
	if g.watch == nil {
		g.watch = types.NewWatch(g.names())
		a.forgetTypes()
	}
	other := g.classes[analysedTwins-1-t.at]
	t.in, t.kept = renamerOf(a.arena, g.classes[t.at], other), renamerOf(a.rec.arena, g.classes[t.at], other)
	g.passes[t.at].gave = make([]twinGave, len(g.methods))
	if t.at == analysedTwins-1 {
		g.shared = !g.watch.Sighted(t.at)
	}
	a.twin = t
	outer := a.arena.Watch(g.watch)
	return func() {
		a.arena.Watch(outer)
		a.twin = nil
		if t.at == analysedTwins-1 {
			a.settleTwins(t)
			return
		}
		p := &g.passes[t.at]
		p.nodes, p.issues = slices.Clone(a.rec.nodes), a.issues
	}
}

func (t *twin) analysed() bool { return t != nil && t.at < analysedTwins }

func (t *twin) class() codex.Class { return t.group.classes[t.at] }

func (t *twin) method(m ast.Method) int {
	return slices.IndexFunc(t.group.methods, func(known twinMethod) bool { return known.id == m.ID() })
}

func (a *Analyzer) marks() marks {
	return marks{scopes: len(a.rec.scopes), sites: len(a.rec.sites), issues: len(a.issues), declarations: len(a.declarationBuf)}
}

func (a *Analyzer) twinMethod(k, trait codex.Class, m ast.Method) {
	t := a.twin
	i := t.method(m)
	if !t.analysed() {
		if t.group.methods[i].shared {
			a.takeOver(t, i)
			return
		}
		a.method(k, trait, m)
		return
	}
	a.forgetFollowed()
	gave := &t.group.passes[t.at].gave[i]
	gave.from, gave.passes = a.marks(), a.rec.passes
	a.refusedTwin = false
	a.method(k, trait, m)
	gave.to, gave.refused = a.marks(), a.refusedTwin
}

// showsTwin keeps the twins from sharing a method that shows an extension the
// class.
func (a *Analyzer) showsTwin(class string, shown ...types.Type) {
	if !a.twin.analysed() || a.refusedTwin {
		return
	}
	a.refusedTwin = class == a.twin.class().Name() || slices.ContainsFunc(shown, a.twin.in.names)
}

func (a *Analyzer) readsTwin(f *codex.File) {
	if a.twin.analysed() && f == a.twin.class().Decl().File() {
		a.refusedTwin = true
	}
}

// asked keeps a question about the class that an extension answered, to ask it
// about the twins too.
func (a *Analyzer) asked(q twinAsk) {
	if !a.twin.analysed() || q.of.Class != a.twin.class() && !a.twin.in.names(q.of.Receiver) && !a.twin.in.names(q.declared) {
		return
	}
	p := &a.twin.group.passes[a.twin.at]
	if !slices.Contains(p.asks, q) {
		p.asks = append(p.asks, q)
	}
}

func (a *Analyzer) answer(q twinAsk) twinAsk {
	switch q.kind {
	case askedMethod:
		m, ok := a.askMethod(q.of)
		q.callee, q.gives, q.ok = m.Callee, m.Callable, ok
	case askedProperty:
		q.gives, q.ok = a.askProperty(q.of)
	case askedPropertyType:
		q.gives, q.ok = a.askPropertyType(q.of, q.declared)
	case askedRefusal:
		q.ok = a.askRefusal(q.of)
	}
	return q
}

func (a *Analyzer) answersAlike(t *twin) bool {
	g := t.group
	from := g.classes[analysedTwins-1]
	t.in, t.kept = renamerOf(a.arena, from, t.class()), renamerOf(a.rec.arena, from, t.class())
	for _, q := range g.passes[analysedTwins-1].asks {
		asked, ok := t.in.ask(q, from, t.class())
		if !ok || a.answer(asked) != asked {
			return false
		}
	}
	return true
}

func (r *renamer) ask(q twinAsk, from, to codex.Class) (twinAsk, bool) {
	if q.of.Class == from {
		q.of.Class = to
	}
	var ok [4]bool
	q.of.Receiver, ok[0] = r.typ(q.of.Receiver)
	q.declared, ok[1] = r.typ(q.declared)
	q.gives, ok[2] = r.typ(q.gives)
	q.callee, ok[3] = r.callee(q.callee)
	return q, ok == [4]bool{true, true, true, true}
}

// settleTwins decides after the second twin which methods all of them share.
func (a *Analyzer) settleTwins(t *twin) {
	g := t.group
	first, second := &g.passes[0], &g.passes[1]
	second.nodes, second.issues = a.rec.nodes, a.issues
	forth := renamerOf(a.arena, g.classes[0], g.classes[1])
	kept := renamerOf(a.rec.arena, g.classes[0], g.classes[1])
	for i := range g.methods {
		m, x, y := &g.methods[i], &first.gave[i], &second.gave[i]
		m.shared = m.shared && g.shared && !x.refused && !y.refused && a.sameNodes(m, first, second, &kept, &t.kept) &&
			a.sameScopes(x, y, &kept, &t.kept) && a.sameCallees(x, y, &kept, &t.kept) && a.sameIssues(x, y, &forth, &t.in) && a.sameDeclarations(x, y, g)
	}
	first.nodes, second.nodes, second.issues = nil, nil, nil
	first.issues = nil
	a.reserveTakeovers(g)
}

func (a *Analyzer) reserveTakeovers(g *twinGroup) {
	var each marks
	var vars, paths, dependencies uint32
	for i, m := range g.methods {
		if !m.shared {
			continue
		}
		from, to := g.passes[analysedTwins-1].gave[i].from, g.passes[analysedTwins-1].gave[i].to
		each.scopes += to.scopes - from.scopes
		each.sites += to.sites - from.sites
		each.issues += to.issues - from.issues
		each.declarations += to.declarations - from.declarations
		if v, p, ok := entriesOf(a.rec.scopes[from.scopes:to.scopes]); ok {
			vars, paths = vars+v.last-v.first, paths+p.last-p.first
		}
		for _, d := range a.declarationBuf[from.declarations:to.declarations] {
			dependencies += d.to - d.from
		}
	}
	in, twins := a.rec, len(g.classes)-analysedTwins
	in.scopes, in.sites = slices.Grow(in.scopes, twins*each.scopes), slices.Grow(in.sites, twins*each.sites)
	in.vars, in.paths = slices.Grow(in.vars, twins*int(vars)), slices.Grow(in.paths, twins*int(paths))
	a.issues = slices.Grow(a.issues, twins*each.issues)
	a.declarationBuf = slices.Grow(a.declarationBuf, twins*each.declarations)
	a.dependencyBuf = slices.Grow(a.dependencyBuf, twins*int(dependencies))
}

func entriesOf(scopes []statementScope) (vars, paths entryRange, ok bool) {
	if len(scopes) == 0 {
		return entryRange{}, entryRange{}, false
	}
	vars, paths = scopes[0].vars, scopes[0].paths
	for _, s := range scopes {
		vars, paths = vars.with(s.vars), paths.with(s.paths)
	}
	return vars, paths, true
}

func (a *Analyzer) sameNodes(m *twinMethod, x, y *twinPass, forth, back *renamer) bool {
	for at := m.first; at <= m.last; at++ {
		mine, theirs := x.nodes[at], y.nodes[at]
		there, ok := forth.node(mine)
		_, known := back.node(theirs)
		if !ok || !known || there != theirs {
			return false
		}
		if mine != theirs {
			m.naming = append(m.naming, namingNode{at, theirs})
		}
	}
	return true
}

func (a *Analyzer) sameScopes(x, y *twinGave, forth, back *renamer) bool {
	in := a.rec
	return slices.EqualFunc(in.scopes[x.from.scopes:x.to.scopes], in.scopes[y.from.scopes:y.to.scopes], func(s, t statementScope) bool {
		return s.stmt == t.stmt && sameEntries(in.vars, s.vars, t.vars, forth, back) && sameEntries(in.paths, s.paths, t.paths, forth, back)
	})
}

func sameEntries(entries []scopeEntry, x, y entryRange, forth, back *renamer) bool {
	return slices.EqualFunc(entries[x.first:x.last], entries[y.first:y.last], func(s, t scopeEntry) bool {
		there, ok := forth.id(s.typ)
		_, known := back.id(t.typ)
		return ok && known && s.named == t.named && there == t.typ
	})
}

func (a *Analyzer) sameCallees(x, y *twinGave, forth, back *renamer) bool {
	in := a.rec
	return slices.EqualFunc(in.sites[x.from.sites:x.to.sites], in.sites[y.from.sites:y.to.sites], func(s, t resolution) bool {
		there, ok := forth.callee(s.callee)
		_, known := back.callee(t.callee)
		return ok && known && s.kind == t.kind && s.site.node == t.site.node && s.site.direct == t.site.direct && s.site.pass-x.passes == t.site.pass-y.passes && there == t.callee
	})
}

func (a *Analyzer) sameIssues(x, y *twinGave, forth, back *renamer) bool {
	return slices.EqualFunc(a.issues[x.from.issues:x.to.issues], a.issues[y.from.issues:y.to.issues], func(i, j Issue) bool {
		there, ok := forth.issue(i)
		_, known := back.issue(j)
		return ok && known && there == j
	})
}

func (a *Analyzer) sameDeclarations(x, y *twinGave, g *twinGroup) bool {
	from, to := a.lowered(g.classes[0].Name()), a.lowered(g.classes[1].Name())
	return slices.EqualFunc(a.declarationBuf[x.from.declarations:x.to.declarations], a.declarationBuf[y.from.declarations:y.to.declarations], func(d, e declaration) bool {
		return d.key.of(from, to) == e.key && d.possiblyPure == e.possiblyPure &&
			slices.EqualFunc(a.dependencyBuf[d.from:d.to], a.dependencyBuf[e.from:e.to], func(k, l callableKey) bool { return k.of(from, to) == l })
	})
}

func (k callableKey) of(from, to loweredName) callableKey {
	if k.class == from {
		k.class = to
	}
	return k
}

// takeOver gives a class what a shared method gave its analysed twin.
func (a *Analyzer) takeOver(t *twin, i int) {
	in, g := a.rec, t.group
	gave := &g.passes[analysedTwins-1].gave[i]
	for _, n := range g.methods[i].naming {
		in.nodes[n.at], _ = t.kept.node(n.node)
	}
	in.takeScopes(in.scopes[gave.from.scopes:gave.to.scopes], &t.kept)
	base := in.passes
	for _, r := range in.sites[gave.from.sites:gave.to.sites] {
		r.callee, _ = t.kept.callee(r.callee)
		r.site.pass, r.site.user = base+r.site.pass-gave.passes, in.user
		in.passes = max(in.passes, r.site.pass)
		in.sites = append(in.sites, r)
	}
	for _, issue := range a.issues[gave.from.issues:gave.to.issues] {
		issue, _ = t.in.issue(issue)
		a.issues = append(a.issues, issue)
	}
	from, to := a.lowered(g.classes[analysedTwins-1].Name()), a.lowered(t.class().Name())
	for _, d := range a.declarationBuf[gave.from.declarations:gave.to.declarations] {
		dependencies := a.dependencyBuf[d.from:d.to]
		d.key, d.from = d.key.of(from, to), uint32(len(a.dependencyBuf))
		for _, k := range dependencies {
			a.dependencyBuf = append(a.dependencyBuf, k.of(from, to))
		}
		d.to = uint32(len(a.dependencyBuf))
		a.declarationBuf = append(a.declarationBuf, d)
	}
}

func (in *recorder) takeScopes(scopes []statementScope, r *renamer) {
	vars, paths, ok := entriesOf(scopes)
	if !ok {
		return
	}
	var atVars, atPaths uint32
	in.vars, atVars = takeEntries(in.vars, vars, r)
	in.paths, atPaths = takeEntries(in.paths, paths, r)
	defer in.leavesBody(len(in.scopes))
	for _, s := range scopes {
		in.scopes = append(in.scopes, statementScope{stmt: s.stmt, vars: s.vars.moved(vars.first, atVars), paths: s.paths.moved(paths.first, atPaths)})
	}
}

func (r entryRange) with(o entryRange) entryRange {
	return entryRange{first: min(r.first, o.first), last: max(r.last, o.last)}
}

func (r entryRange) moved(from, to uint32) entryRange {
	return entryRange{first: r.first - from + to, last: r.last - from + to}
}

func takeEntries(entries []scopeEntry, r entryRange, by *renamer) ([]scopeEntry, uint32) {
	at := uint32(len(entries))
	for _, e := range entries[r.first:r.last] {
		e.typ, _ = by.id(e.typ)
		entries = append(entries, e)
	}
	return entries, at
}
