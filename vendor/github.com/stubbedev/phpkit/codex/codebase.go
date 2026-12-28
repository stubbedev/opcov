package codex

import (
	"cmp"
	"fmt"
	"iter"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/project"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	errSupplied  = "codex: parsing the supplied source of %s at %s: %v"
	ownClass     = -1
	keyBuffer    = 128
	parentsChunk = 256
)

type classMap = map[string]*class

type source struct {
	path    string
	file    *File
	aliases []string
}

type Codebase struct {
	index     *project.Index
	builtins  *File
	version   token.Version
	supplying bool
	supplies  []string
	supplied  map[string]*File
	files     map[string]source
	read      atomic.Pointer[classMap]
	mu        sync.Mutex
	dirty     classMap
	misses    int
	users     map[string][]*class
	traitUses map[string][]string
	shadows   map[ClassLike]*class
	visiting  []string
	parents   []*class
	kept      []*class
	scratch   []resolved
	owners    []owner
	checkers  sync.Pool
}

func New(index *project.Index, version token.Version) *Codebase {
	return NewWithBuiltins(index, Builtins(version))
}

// NewWithBuiltins creates a codebase on builtins a caller kept from an earlier
// process, see DecodeBuiltins, instead of scanning them.
func NewWithBuiltins(index *project.Index, builtins *File) *Codebase {
	c := &Codebase{index: index, builtins: builtins, version: builtins.version, files: map[string]source{}, users: map[string][]*class{}, traitUses: map[string][]string{}}
	c.checkers.New = func() any { return types.NewChecker(c) }
	c.read.Store(&classMap{})
	return c
}

func (c *Codebase) Set(path string, f *File) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := hostfs.Key(path)
	old := c.files[key]
	c.dropShadows(old.file)
	c.indexTraitUses(key, old.file, f)
	now := source{path: path, file: f, aliases: c.aliasKeys(path)}
	c.files[key] = now
	return c.retrySupply(c.invalidateAll(old, now))
}

func (c *Codebase) SupplyClasses(s project.ClassSource) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.index.SupplyClasses(s)
	c.supplying = s != nil
	c.retrySupply(nil)
}

func (c *Codebase) retrySupply(changed []string) []string {
	for _, key := range c.supplies {
		changed = c.invalidate(key, changed)
	}
	c.supplies = c.supplies[:0]
	clear(c.supplied)
	return changed
}

func (c *Codebase) Remove(path string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := hostfs.Key(path)
	old, ok := c.files[key]
	if !ok {
		return nil
	}
	delete(c.files, key)
	c.dropShadows(old.file)
	c.indexTraitUses(key, old.file, nil)
	return c.retrySupply(c.invalidateAll(old, source{aliases: c.aliasKeys(path)}))
}

func (c *Codebase) aliasKeys(path string) []string {
	t, ok := c.index.Table(path)
	if !ok {
		return nil
	}
	var keys []string
	for a := range t.Aliases() {
		keys = append(keys, token.ToLowerASCII(a.Name()))
	}
	return keys
}

func (c *Codebase) invalidateAll(sources ...source) []string {
	var changed []string
	for _, s := range sources {
		if s.file != nil {
			for k := range s.file.Classes() {
				changed = c.invalidate(token.ToLowerASCII(k.Name()), changed)
			}
		}
		for _, key := range s.aliases {
			changed = c.invalidate(key, changed)
		}
	}
	return changed
}

func (c *Codebase) invalidate(key string, changed []string) []string {
	if cl, ok := c.entries()[key]; ok && !cl.stale.Load() {
		cl.stale.Store(true)
		delete(c.dirty, key)
		changed = append(changed, key)
	}
	users := c.users[key]
	delete(c.users, key)
	for _, u := range users {
		if !u.stale.Load() {
			changed = c.invalidate(u.key, changed)
		}
	}
	return changed
}

func (c *Codebase) entries() classMap {
	if c.dirty != nil {
		return c.dirty
	}
	return *c.read.Load()
}

func (c *Codebase) cached(key []byte) (*class, bool) {
	cl, ok := c.entries()[string(key)]
	if !ok || cl.stale.Load() {
		return nil, false
	}
	if c.dirty == nil {
		return cl, true
	}
	if c.misses++; c.misses >= len(c.dirty) {
		published := c.dirty
		c.read.Store(&published)
		c.dirty, c.misses = nil, 0
	}
	return cl, true
}

func (c *Codebase) store(cl *class) {
	if c.dirty == nil {
		read := *c.read.Load()
		c.dirty = make(classMap, len(read)+1)
		for k, v := range read {
			if !v.stale.Load() {
				c.dirty[k] = v
			}
		}
	}
	c.dirty[cl.key] = cl
}

func (c *Codebase) depend(user *class, key string) {
	users := c.users[key]
	if len(users) == cap(users) {
		users = slices.DeleteFunc(users, func(u *class) bool { return u.stale.Load() })
	}
	c.users[key] = append(users, user)
}

func (c *Codebase) file(path string) (*File, bool) {
	if path == builtins.Path {
		return c.builtins, true
	}
	s, ok := c.files[hostfs.Key(path)]
	return s.file, ok
}

func startAt[R any](records []R, span func(*R) ast.Span, start uint32) int {
	return sort.Search(len(records), func(i int) bool { return span(&records[i]).Start >= start })
}

func at[R any](records []R, span func(*R) ast.Span, want ast.Span) (int, bool) {
	i := startAt(records, span, want.Start)
	return i, i < len(records) && span(&records[i]) == want
}

func cut[R any](records []R, l list) []R { return records[l.first : l.first+l.count] }

func classSpan(r *classRecord) ast.Span       { return r.span }
func memberSpan(r *memberRecord) ast.Span     { return r.span }
func constantSpan(r *constantRecord) ast.Span { return r.span }

func (c *Codebase) decl(name string) (ClassLike, bool) {
	if path, start, ok := ParseAnonymousClassName(name); ok {
		return c.anonymous(name, path, start)
	}
	d, ok := c.index.Class(name)
	if !ok {
		if c.supplying {
			c.supplies = append(c.supplies, token.ToLowerASCII(name))
		}
		return ClassLike{}, false
	}
	f, ok := c.declaringFile(name, d.Path)
	if !ok {
		return ClassLike{}, false
	}
	i, ok := at(f.classes, classSpan, d.Symbol.Span())
	return ClassLike{f, uint32(i)}, ok
}

func (c *Codebase) declaringFile(name, path string) (*File, bool) {
	if f, ok := c.file(path); ok {
		return f, true
	}
	return c.suppliedFile(name, path)
}

func (c *Codebase) anonymous(name, path string, start uint32) (ClassLike, bool) {
	f, ok := c.declaringFile(name, path)
	if !ok {
		return ClassLike{}, false
	}
	classes := f.classes
	i := startAt(classes, classSpan, start)
	return ClassLike{f, uint32(i)}, i < len(classes) && f.str(classes[i].name) == name
}

func (c *Codebase) suppliedFile(name, path string) (*File, bool) {
	src, ok := c.index.Supplied(path)
	if !ok {
		return nil, false
	}
	c.supplies = append(c.supplies, token.ToLowerASCII(name))
	key := hostfs.Key(path)
	if f, ok := c.supplied[key]; ok {
		return f, true
	}
	f, err := scanSupplied(path, src, c.version)
	if err != nil {
		panic(fmt.Sprintf(errSupplied, name, path, err))
	}
	if c.supplied == nil {
		c.supplied = map[string]*File{}
	}
	c.supplied[key] = f
	return f, true
}

func scanSupplied(path, src string, version token.Version) (*File, error) {
	var f *File
	err := parser.Inspect(src, version, func(t *ast.File) {
		names.Inspect(t, src, func(resolved *names.Table) { f = Scan(path, t, src, resolved, symbols.Build(t, src, resolved)) })
	})
	return f, err
}

// Builtins is the file that declares what PHP and its extensions define.
func (c *Codebase) Builtins() *File { return c.builtins }

func (c *Codebase) Builtin(f *File) bool { return f == c.builtins }

func (c *Codebase) Version() token.Version { return c.version }

func (c *Codebase) Function(name string) (Member, bool) {
	d, ok := c.index.Function(name)
	if !ok {
		return Member{}, false
	}
	f, ok := c.file(d.Path)
	if !ok {
		return Member{}, false
	}
	i, ok := at(f.functions, memberSpan, d.Symbol.Span())
	return Member{f, uint32(i), fileFunctions}, ok
}

func (c *Codebase) Constant(name string) (Constant, bool) {
	d, ok := c.index.Constant(name)
	if !ok {
		return Constant{}, false
	}
	f, ok := c.file(d.Path)
	if !ok {
		return Constant{}, false
	}
	constants := f.constants()
	i, _ := at(constants, constantSpan, d.Symbol.Span())
	for ; i < len(constants) && constants[i].span == d.Symbol.Span(); i++ {
		if k := (Constant{f, uint32(i)}); k.NameSpan() == d.Symbol.NameSpan() && k.Name() == d.Symbol.Name() {
			return k, true
		}
	}
	return Constant{}, false
}

// DefinesFirst tells whether the define() whose name argument is at nameSpan
// of path can only find its constant undefined: it is guarded by defined(), or
// it is the one declaration of the constant.
func (c *Codebase) DefinesFirst(name, path string, nameSpan ast.Span) bool {
	declared := c.index.Constants(name)
	for _, d := range declared {
		if d.Path == path && d.Symbol.NameSpan() == nameSpan {
			return len(declared) == 1 || d.Symbol.Flags()&symbols.Guarded != 0
		}
	}
	return false
}

func (c *Codebase) Overridable(k Constant) bool {
	if c.Builtin(k.File()) {
		return false
	}
	declared := c.index.Constants(k.Name())
	return len(declared) > 1 || len(declared) == 1 && declared[0].Symbol.Flags()&symbols.Guarded != 0
}

type ancestor struct {
	cls  *class
	args list
}

type owner int16

type resolved struct {
	name       string
	member     uint32
	docs       uint32
	owner      owner
	docsOwner  owner
	kind       symbols.MemberKind
	visibility symbols.Visibility
	final      bool
}

type memberTable struct {
	members []resolved
	places  memberPlaces
}

type class struct {
	cb        *Codebase
	key       string
	decl      ClassLike
	ancestors []ancestor
	args      []types.Type
	parents   []*class
	members   memberTable
	arena     *types.Arena
	resolved  atomic.Bool
	stale     atomic.Bool
}

type Class struct {
	c *class
}

func (c *Codebase) Class(name string) (Class, bool) {
	name = lexer.TrimLeadingSeparator(name)
	var buf [keyBuffer]byte
	key := token.AppendLowerASCII(buf[:0], name)
	if cl, ok := (*c.read.Load())[string(key)]; ok && !cl.stale.Load() {
		return cl.view()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cl, _ := c.populate(name, key)
	if cl == nil {
		return Class{}, false
	}
	return cl.view()
}

func (c *Codebase) Declared(decl ClassLike) Class {
	if k, ok := c.Class(decl.Name()); ok && k.Decl() == decl {
		return k
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cl, ok := c.shadows[decl]; ok && !cl.stale.Load() {
		return Class{cl}
	}
	cl := &class{cb: c, key: token.ToLowerASCII(decl.Name()), decl: decl}
	c.link(cl)
	if c.shadows == nil {
		c.shadows = map[ClassLike]*class{}
	}
	c.shadows[decl] = cl
	return Class{cl}
}

func (c *Codebase) dropShadows(f *File) {
	if f == nil {
		return
	}
	for decl := range c.shadows {
		if decl.f == f {
			delete(c.shadows, decl)
		}
	}
}

func (cl *class) found() bool { return cl.decl.f != nil }

func (cl *class) declaring(o owner) ClassLike {
	if o == ownClass {
		return cl.decl
	}
	return cl.ancestors[o].cls.decl
}

func (cl *class) member(o owner, i uint32) Member { return Member{cl.declaring(o).f, i, classMembers} }

func (cl *class) memberOf(r *resolved) Member { return cl.member(r.owner, r.member) }

func (cl *class) docsOf(r *resolved) Member { return cl.member(r.docsOwner, r.docs) }

func (cl *class) view() (Class, bool) {
	if !cl.found() {
		return Class{}, false
	}
	return Class{cl}, true
}

func (c *Codebase) populate(name string, key []byte) (*class, string) {
	if cl, ok := c.cached(key); ok {
		return cl, cl.key
	}
	for _, v := range c.visiting {
		if v == string(key) {
			return nil, v
		}
	}
	cl := &class{cb: c, key: string(key)}
	c.visiting = append(c.visiting, cl.key)
	defer func() { c.visiting = c.visiting[:len(c.visiting)-1] }()
	if decl, ok := c.decl(name); ok {
		cl.decl = decl
		c.link(cl)
	}
	c.store(cl)
	return cl, cl.key
}

func (c *Codebase) dependency(user *class, name string) *class {
	var buf [keyBuffer]byte
	p, key := c.populate(name, token.AppendLowerASCII(buf[:0], name))
	c.depend(user, key)
	if p == nil || !p.found() {
		return nil
	}
	return p
}

func (c *Codebase) link(cl *class) {
	if declName := cl.decl.Name(); !strings.EqualFold(declName, cl.key) {
		c.depend(cl, token.ToLowerASCII(declName))
	}
	base := len(c.parents)
	defer func() { c.parents = c.parents[:base] }()
	r, f := cl.decl.r(), cl.decl.f
	if r.parent.length > 0 {
		c.parents = append(c.parents, c.inherit(cl, f.str(r.parent)))
	}
	interfaces := cut(f.names(), r.interfaces)
	declared := len(c.parents)
	c.parents = append(c.parents, make([]*class, len(interfaces))...)
	for _, typed := range [...]bool{true, false} {
		for i, n := range interfaces {
			if name := f.str(n); cl.inheritsTyped(name) == typed {
				p := c.inherit(cl, name)
				c.parents[declared+i] = p
			}
		}
	}
	for _, n := range cut(f.names(), r.traits) {
		c.parents = append(c.parents, c.inherit(cl, f.str(n)))
	}
	for _, n := range implicitInterfaces(cl.decl, c.version) {
		c.parents = append(c.parents, c.inherit(cl, n))
	}
	cl.parents = c.keepParents(c.parents[base:])
	if cl.arena != nil {
		cl.arena.Freeze()
	}
}

func (c *Codebase) keepParents(parents []*class) []*class {
	if cap(c.kept)-len(c.kept) < len(parents) {
		c.kept = make([]*class, 0, max(parentsChunk, len(parents)))
	}
	at := len(c.kept)
	c.kept = append(c.kept, parents...)
	return c.kept[at:len(c.kept):len(c.kept)]
}

func (c *Codebase) inherit(cl *class, name string) *class {
	p := c.dependency(cl, name)
	if p == nil {
		return nil
	}
	bind := cl.addAncestor
	if p.decl.Kind() == symbols.Trait {
		bind = cl.bindTrait
	}
	args := cl.argsFor(p.decl)
	bind(p, args)
	for _, a := range p.ancestors {
		first := len(cl.args)
		for _, arg := range cut(p.args, a.args) {
			cl.args = append(cl.args, cl.ownArena().Map(arg, func(atom types.Type) (types.Type, bool) {
				return p.decl.argOf(cut(cl.args, args), atom)
			}))
		}
		if !bind(a.cls, list{uint32(first), uint32(len(cl.args) - first)}) {
			cl.args = cl.args[:first]
		}
	}
	return p
}

func (cl *class) ownArena() *types.Arena {
	if cl.arena == nil {
		cl.arena = types.NewArena()
		cl.arena.KeepArraysApart(true)
	}
	return cl.arena
}

func implicitInterfaces(decl ClassLike, version token.Version) []string {
	_, stringable := decl.DeclaredMethod(token.TextToString)
	switch {
	case decl.Kind() == symbols.Enum && decl.Backing().IsNil():
		return []string{token.TextUnitEnum}
	case decl.Kind() == symbols.Enum:
		return []string{token.TextBackedEnum}
	case version >= token.PHP80 && stringable:
		return []string{token.TextStringable}
	}
	return nil
}

func (c ClassLike) DeclaredMethod(name string) (Member, bool) {
	for m := range c.Members() {
		if m.Kind() == symbols.Method && strings.EqualFold(m.Name(), name) {
			return m, true
		}
	}
	return Member{}, false
}

func (c ClassLike) tagged(kind symbols.MemberKind, name string) (uint32, bool) {
	own := c.r().members
	for i := own.first; i < own.first+own.count; i++ {
		if r := &c.f.members[i]; r.origin != Declared && r.kind == kind && kind.CompareName(c.f.str(r.name), name) == 0 {
			return i, true
		}
	}
	return 0, false
}

func (cl *class) addAncestor(p *class, args list) bool {
	if strings.EqualFold(p.decl.Name(), cl.decl.Name()) || cl.ancestorIndex(p.decl.Name()) != ownClass {
		return false
	}
	cl.ancestors = append(cl.ancestors, ancestor{p, args})
	return true
}

func (cl *class) bindTrait(p *class, args list) bool {
	if i := cl.ancestorIndex(p.decl.Name()); i != ownClass {
		cl.ancestors[i].args = args
		return true
	}
	return cl.addAncestor(p, args)
}

func (cl *class) ancestorIndex(name string) int {
	for i := range cl.ancestors {
		decl := cl.ancestors[i].cls.decl
		if int(decl.r().name.length) == len(name) && token.EqualFoldASCII(decl.Name(), name) {
			return i
		}
	}
	return ownClass
}

func (cl *class) inheritsTyped(parent string) bool {
	for h := range cl.decl.Inherits() {
		if strings.EqualFold(h.Name(), parent) && h.NumArgs() > 0 {
			return true
		}
	}
	return false
}

func (cl *class) argsFor(parent ClassLike) list {
	first := len(cl.args)
	given, declared := Inherit{}, false
	for h := range cl.decl.Inherits() {
		if strings.EqualFold(h.Name(), parent.Name()) {
			given, declared = h, true
			break
		}
	}
	for i := range parent.NumTemplates() {
		if declared && i < given.NumArgs() {
			cl.args = append(cl.args, given.Arg(i))
		} else {
			cl.args = append(cl.args, templateArg(parent.Template(i), cl.ownArena))
		}
	}
	return list{uint32(first), uint32(len(cl.args) - first)}
}

func templateArg(t Template, arena func() *types.Arena) types.Type {
	switch {
	case !t.Default().IsNil():
		return t.Default()
	case !t.Bound().IsNil():
		return t.Bound()
	}
	return arena().ExplicitMixed()
}

func (c ClassLike) argOf(args []types.Type, atom types.Type) (types.Type, bool) {
	if i, ok := c.templateIndex(atom); ok && i < len(args) {
		return args[i], true
	}
	return types.Type{}, false
}

func (c ClassLike) templateIndex(atom types.Type) (int, bool) {
	if atom.Kind() != types.KindTemplate || !strings.EqualFold(atom.Owner(), c.Name()) {
		return 0, false
	}
	for i, t := range cut(c.f.templates(), c.r().templates) {
		if c.f.str(t.name) == atom.Name() {
			return i, true
		}
	}
	return 0, false
}

func unbound(types.Type) (types.Type, bool) { return types.Type{}, false }

func compareMember(kind symbols.MemberKind, name string, r *resolved) int {
	if c := cmp.Compare(r.kind, kind); c != 0 {
		return c
	}
	return kind.CompareName(r.name, name)
}

func compareResolved(a, b resolved) int { return compareMember(b.kind, b.name, &a) }

type memberSet struct {
	cl     *class
	out    []resolved
	owners []owner
}

func (s *memberSet) add(r resolved) { s.out = append(s.out, r) }

func declaredOnly(r *memberRecord) bool { return r.origin == Declared }
func pseudoOnly(r *memberRecord) bool   { return r.origin != Declared }

// hidden reports whether a class keeps the member to itself, so that another of
// that name takes its place in the classes below. A private method is inherited.
func hidden(r *memberRecord) bool {
	return r.kind != symbols.Method && r.visibility == symbols.Private && r.origin == Declared
}

func visibleDeclared(r *memberRecord) bool { return declaredOnly(r) && !hidden(r) }
func pseudoOrHidden(r *memberRecord) bool  { return pseudoOnly(r) || hidden(r) }

type memberPass struct {
	own, parent func(*memberRecord) bool
}

var memberPasses = [...]memberPass{{declaredOnly, visibleDeclared}, {pseudoOnly, pseudoOrHidden}}

type directParents struct {
	all      []*class
	traitsAt int
	traits   int
}

func (cl *class) directParents() directParents {
	r := cl.decl.r()
	inherited := int(r.interfaces.count)
	if r.parent.length > 0 {
		inherited++
	}
	return directParents{all: cl.parents, traitsAt: inherited, traits: int(r.traits.count)}
}

func (d directParents) traitClasses() []*class { return d.all[d.traitsAt : d.traitsAt+d.traits] }

func (d directParents) inherited() [2][]*class {
	return [2][]*class{d.all[:d.traitsAt], d.all[d.traitsAt+d.traits:]}
}

// table gives the members of the class, which are resolved the first time that
// something asks for them.
func (cl *class) table() *memberTable {
	if !cl.resolved.Load() {
		cl.cb.mu.Lock()
		defer cl.cb.mu.Unlock()
		cl.cb.resolveMembers(cl)
	}
	return &cl.members
}

func (c *Codebase) resolveMembers(cl *class) {
	if cl.resolved.Load() {
		return
	}
	for _, a := range cl.ancestors {
		c.resolveMembers(a.cls)
	}
	direct := cl.directParents()
	set := memberSet{cl: cl, out: c.scratch[:0], owners: c.owners[:0]}
	f, own := cl.decl.f, cl.decl.r().members
	records := f.members
	for _, pass := range memberPasses {
		for i := own.first; i < own.first+own.count; i++ {
			if r := &records[i]; pass.own(r) {
				set.add(set.documented(resolved{name: f.str(r.name), member: i, docs: i, owner: ownClass, docsOwner: ownClass, kind: r.kind, visibility: r.visibility}))
			}
		}
		for _, t := range direct.traitClasses() {
			if t != nil {
				set.addTrait(t, pass.own)
			}
		}
		for _, parents := range direct.inherited() {
			for _, p := range parents {
				if p != nil {
					set.addInherited(p, pass.parent)
				}
			}
		}
	}
	slices.SortStableFunc(set.out, compareResolved)
	set.settle()
	members := slices.Clone(set.out)
	cl.members, cl.parents = memberTable{members, placeMembers(members)}, nil
	cl.resolved.Store(true)
	c.scratch, c.owners = set.out[:0], set.owners[:0]
}

// settle keeps the first member of each name. A magic member the class itself
// documents describes the declared one the class inherits.
func (s *memberSet) settle() {
	kept := s.out[:0]
	for _, r := range s.out {
		if len(kept) == 0 || compareResolved(kept[len(kept)-1], r) != 0 {
			kept = append(kept, r)
			continue
		}
		switch held := &kept[len(kept)-1]; {
		case s.satisfies(r, *held):
			*held = r
		case r.owner == ownClass && s.describes(r, *held):
			held.docs, held.docsOwner = r.docs, r.docsOwner
		}
	}
	s.out = kept
}

// satisfies reports whether a method stands in for the abstract one of a trait.
func (s *memberSet) satisfies(r, held resolved) bool {
	return held.kind == symbols.Method && held.owner != ownClass && r.owner != ownClass && s.cl.declaring(held.owner).Kind() == symbols.Trait &&
		s.cl.memberOf(&held).Flags()&symbols.Abstract != 0 && s.concrete(r)
}

func (s *memberSet) concrete(r resolved) bool {
	declaring, m := s.cl.declaring(r.owner).Kind(), s.cl.memberOf(&r)
	return m.Origin() == Declared && m.Flags()&symbols.Abstract == 0 && declaring != symbols.Interface && (declaring == symbols.Trait || r.visibility != symbols.Private)
}

func (s *memberSet) describes(magic, inherited resolved) bool {
	if inherited.owner == ownClass || inherited.docsOwner == ownClass || inherited.visibility == symbols.Private {
		return false
	}
	m, declared := s.cl.memberOf(&magic), s.cl.memberOf(&inherited)
	return documented(m) && m.Origin() != PseudoPropertyWrite && (m.Flags()^declared.Flags())&symbols.Static == 0
}

func (s *memberSet) owner(from *class, o owner) owner {
	return owner(s.cl.ancestorIndex(from.declaring(o).Name()))
}

func (s *memberSet) mapOwners(from *class) {
	s.owners = append(s.owners[:0], s.owner(from, ownClass))
	for i := range from.ancestors {
		s.owners = append(s.owners, s.owner(from, owner(i)))
	}
}

func (s *memberSet) mapped(o owner) owner { return s.owners[o-ownClass] }

func (s *memberSet) addInherited(p *class, keep func(*memberRecord) bool) {
	s.mapOwners(p)
	for _, r := range p.members.members {
		if !keep(p.memberOf(&r).r()) {
			continue
		}
		r.owner, r.docsOwner = s.mapped(r.owner), s.mapped(r.docsOwner)
		s.add(r)
	}
}

func (s *memberSet) addTrait(t *class, keep func(*memberRecord) bool) {
	s.mapOwners(t)
	for _, r := range t.members.members {
		if !keep(t.memberOf(&r).r()) {
			continue
		}
		r.owner, r.docsOwner = s.mapped(r.owner), s.mapped(r.docsOwner)
		r = s.documented(r)
		for a := range s.cl.decl.Adaptations() {
			if !a.Applies(t.decl.Name(), r.name) {
				continue
			}
			visibility, changes := a.Visibility()
			if a.Alias() != token.TextNone {
				alias := r
				alias.kind, alias.name, alias.final = symbols.Method, a.Alias(), a.Final()
				if changes {
					alias.visibility = visibility
				}
				s.add(alias)
				continue
			}
			r.final = r.final || a.Final()
			if changes {
				r.visibility = visibility
			}
		}
		if r.kind != symbols.Method || !s.cl.decl.Excluded(t.decl.Name(), r.name) {
			s.add(r)
		}
	}
}

func (s *memberSet) documented(r resolved) resolved {
	m := s.cl.memberOf(&r)
	if documented(m) {
		return r
	}
	for _, a := range s.cl.ancestors {
		if inherited, ok := a.overridden(r.kind, r.name); ok && inherited.visibility != symbols.Private && s.documents(a.cls.docsOf(inherited), m) {
			r.docs, r.docsOwner = inherited.docs, s.owner(a.cls, inherited.docsOwner)
			break
		}
	}
	return r
}

// overridden gives the member of the ancestor that one of that name overrides.
// The body a trait brings is not overridden but replaced.
func (a ancestor) overridden(kind symbols.MemberKind, name string) (*resolved, bool) {
	r, ok := a.cls.members.lookup(kind, name)
	if ok && kind == symbols.Method && a.cls.decl.Kind() == symbols.Trait && a.cls.memberOf(r).Flags()&symbols.Abstract == 0 {
		return nil, false
	}
	return r, ok
}

func (s *memberSet) documents(inherited, m Member) bool {
	return documented(inherited) || s.cl.cb.Builtin(inherited.File()) && !s.cl.cb.Builtin(m.File()) && typed(inherited)
}

func typed(m Member) bool {
	r := m.r()
	return r.native != 0 || slices.ContainsFunc(cut(m.f.params, r.params), func(p paramRecord) bool { return p.native != 0 })
}

func documented(m Member) bool {
	r := m.r()
	if r.docType != 0 {
		return true
	}
	for _, p := range cut(m.f.params, r.params) {
		if p.docType != 0 || p.closureThis != 0 {
			return true
		}
	}
	return false
}

func (t *memberTable) lookup(kind symbols.MemberKind, name string) (*resolved, bool) {
	if t.places != nil {
		return t.places.find(t.members, kind, name)
	}
	for i := range t.members {
		if r := &t.members[i]; r.names(kind, name) {
			return r, true
		}
	}
	return nil, false
}

func (k Class) Decl() ClassLike { return k.c.decl }
func (k Class) Name() string    { return k.c.decl.Name() }

func (k Class) Ancestors() iter.Seq[ClassLike] {
	return func(yield func(ClassLike) bool) {
		for _, a := range k.c.ancestors {
			if !yield(a.cls.decl) {
				return
			}
		}
	}
}

func (k Class) Extends(name string) bool {
	return strings.EqualFold(k.Name(), name) || k.c.ancestorIndex(name) != ownClass
}

func (k Class) ArgsOf(ancestorName string) ([]types.Type, bool) {
	i := k.c.ancestorIndex(ancestorName)
	if i == ownClass {
		return nil, false
	}
	args := k.c.ancestors[i].args
	return slices.Clip(cut(k.c.args, args)), true
}

func (k Class) ArgOf(dst *types.Arena, ancestorName string, template types.Type) types.Type {
	i := k.c.ancestorIndex(ancestorName)
	if i == ownClass {
		return template
	}
	from := k.c.ancestors[i]
	if arg, ok := from.cls.decl.argOf(cut(k.c.args, from.args), template); ok {
		return dst.Import(arg)
	}
	return template
}

func (k Class) Binding(dst *types.Arena, named types.Type) types.Mapping {
	decl := k.c.decl
	if decl.NumTemplates() == 0 {
		return unbound
	}
	return func(atom types.Type) (types.Type, bool) {
		return decl.boundArg(dst, named, atom)
	}
}

func (k Class) Bind(dst *types.Arena, named, atom types.Type) (types.Type, bool) {
	return k.c.decl.boundArg(dst, named, atom)
}

func (c ClassLike) boundArg(dst *types.Arena, named, atom types.Type) (types.Type, bool) {
	i, ok := c.templateIndex(atom)
	switch {
	case !ok:
		return types.Type{}, false
	case i < named.Len():
		arg := named.At(i)
		variance, inner, projected := arg.Projection()
		if !projected {
			return arg, true
		}
		if variance == types.Covariant {
			return inner, true
		}
	}
	return templateArg(c.Template(i), func() *types.Arena { return dst }), true
}

func (k Class) member(kind symbols.MemberKind, name string) (Lookup, bool) {
	r, ok := k.c.table().lookup(kind, name)
	if !ok {
		return Lookup{}, false
	}
	return Lookup{k.c, *r}, true
}

func (k Class) Method(name string) (Lookup, bool)   { return k.member(symbols.Method, name) }
func (k Class) Property(name string) (Lookup, bool) { return k.member(symbols.Property, name) }
func (k Class) Constant(name string) (Lookup, bool) { return k.member(symbols.Constant, name) }
func (k Class) Case(name string) (Lookup, bool)     { return k.member(symbols.Case, name) }

func (k Class) MethodFrom(declared Member) (Lookup, bool) {
	if look, ok := k.Method(declared.Name()); ok && look.Member() == declared {
		return look, true
	}
	for a := range k.c.decl.Adaptations() {
		if a.Alias() == token.TextNone || !strings.EqualFold(a.Method(), declared.Name()) {
			continue
		}
		if look, ok := k.Method(a.Alias()); ok && look.Member() == declared {
			return look, true
		}
	}
	for look := range k.Members() {
		if look.Member() == declared {
			return look, true
		}
	}
	return Lookup{}, false
}

func (k Class) Members() iter.Seq[Lookup] {
	return func(yield func(Lookup) bool) {
		for _, r := range k.c.table().members {
			if !yield(Lookup{k.c, r}) {
				return
			}
		}
	}
}

type Lookup struct {
	c *class
	r resolved
}

func (l Lookup) Member() Member                 { return l.c.memberOf(&l.r) }
func (l Lookup) Name() string                   { return l.r.name }
func (l Lookup) Visibility() symbols.Visibility { return l.r.visibility }
func (l Lookup) Final() bool                    { return l.r.final || l.Member().Flags()&symbols.Final != 0 }

func (l Lookup) Called() Lookup {
	if l.Member().Flags()&symbols.Abstract != 0 || l.Declaring().Kind() == symbols.Interface {
		if tagged, ok := l.Tagged(); ok {
			return tagged
		}
	}
	return l
}

func (l Lookup) Tagged() (Lookup, bool) {
	for o := owner(ownClass); o <= l.r.owner; o++ {
		if at, ok := l.c.declaring(o).tagged(l.r.kind, l.r.name); ok {
			tagged := l.r
			tagged.member, tagged.owner, tagged.docs, tagged.docsOwner = at, o, at, o
			return Lookup{l.c, tagged}, true
		}
	}
	return l, false
}

// Restrictions tell that the property cannot be read or cannot be written. A
// virtual one that lacks a hook still has what its parents give it.
func (l Lookup) Restrictions() symbols.Flags {
	missing := l.Member().Flags() & (symbols.Unreadable | symbols.Unwritable)
	for _, a := range l.c.ancestors {
		if missing == 0 {
			break
		}
		if a.cls.decl.Kind() != symbols.Class {
			continue
		}
		if inherited, ok := a.cls.table().lookup(symbols.Property, l.r.name); ok && inherited.visibility != symbols.Private && a.cls.memberOf(inherited).Origin() == Declared {
			missing &= a.cls.memberOf(inherited).Flags()
		}
	}
	return missing
}

func (l Lookup) Declaring() ClassLike { return l.c.declaring(l.r.owner) }

func (l Lookup) inClass(dst *types.Arena, t types.Type, o owner) types.Type {
	if t.IsNil() || o == ownClass {
		return dst.Import(t)
	}
	from := l.c.ancestors[o]
	decl := from.cls.decl
	args := cut(l.c.args, from.args)
	trait := decl.Kind() == symbols.Trait
	var into types.Mapping
	into = func(atom types.Type) (types.Type, bool) {
		if atom.Kind() == types.KindClassConst && (trait || atom.Late() != types.Exact) && strings.EqualFold(atom.Class(), decl.Name()) {
			return dst.ClassConst(l.c.decl.Name(), atom.Late(), atom.Name()), true
		}
		if trait && isTraitParent(atom, decl) {
			return l.c.parentType(dst), true
		}
		if atom.Kind() != types.KindNamed || !strings.EqualFold(atom.Class(), decl.Name()) || !trait && atom.Late() == types.Exact {
			return decl.argOf(args, atom)
		}
		if atom.Len() != l.c.decl.NumTemplates() {
			return dst.Named(l.c.decl.Name(), atom.Late()), true
		}
		mapped := make([]types.Type, atom.Len())
		for i := range mapped {
			mapped[i] = dst.Map(atom.At(i), into)
		}
		return dst.Named(l.c.decl.Name(), atom.Late(), mapped...), true
	}
	return dst.Map(t, into)
}

func isTraitParent(atom types.Type, trait ClassLike) bool {
	return atom.Kind() == types.KindTemplate && atom.Name() == token.TextParent && strings.EqualFold(atom.Owner(), trait.Name())
}

func (c *class) parentType(dst *types.Arena) types.Type {
	if parent, ok := c.decl.Enclosing().ParentType(dst); ok {
		return parent
	}
	return dst.Object()
}

func (l Lookup) Type(dst *types.Arena) types.Type {
	m := l.Member()
	if doc, o := l.docType(); !doc.IsNil() {
		if o == l.r.owner {
			return l.inClass(dst, doc, o)
		}
		return l.decided(dst, m.Native(), l.inClass(dst, doc, o))
	}
	if native := m.Native(); !native.IsNil() || l.r.kind != symbols.Constant {
		return l.inClass(dst, native, l.r.owner)
	}
	return l.inClass(dst, m.Value(), l.r.owner)
}

func (l Lookup) Decided(dst *types.Arena, decide func(native, doc types.Type) types.Type) types.Type {
	native := l.Member().Native()
	doc, o := l.docType()
	if doc.IsNil() || o != l.r.owner || l.Declaring().Kind() == symbols.Trait {
		return decide(l.inClass(dst, native, l.r.owner), l.Type(dst))
	}
	return l.inClass(dst, decide(dst.Import(native), dst.Import(doc)), l.r.owner)
}

func (l Lookup) Documented() bool { return !l.c.docsOf(&l.r).DocType().IsNil() }

func (l Lookup) docType() (types.Type, owner) {
	docs := l.c.docsOf(&l.r)
	if doc := docs.DocType(); !doc.IsNil() {
		return doc, l.r.docsOwner
	}
	if l.r.docsOwner != l.r.owner {
		return l.inheritedType(docs), l.r.docsOwner
	}
	if l.r.kind != symbols.Method || !documented(docs) {
		return types.Type{}, l.r.owner
	}
	for _, a := range l.c.ancestors {
		r, ok := a.overridden(l.r.kind, l.r.name)
		if !ok || r.visibility == symbols.Private {
			continue
		}
		if doc := l.inheritedType(a.cls.docsOf(r)); !doc.IsNil() {
			return doc, owner(l.c.ancestorIndex(a.cls.declaring(r.docsOwner).Name()))
		}
	}
	return types.Type{}, l.r.owner
}

func (l Lookup) inheritedType(docs Member) types.Type {
	if doc := docs.DocType(); !doc.IsNil() || !l.c.cb.Builtin(docs.File()) || l.c.cb.Builtin(l.Member().File()) {
		return doc
	}
	return docs.Native()
}

func (l Lookup) ValueType(dst *types.Arena) types.Type {
	if value := l.Member().Value(); !value.IsNil() {
		return l.inClass(dst, value, l.r.owner)
	}
	return l.Type(dst)
}

func (l Lookup) decided(dst *types.Arena, native, doc types.Type) types.Type {
	if native.IsNil() {
		return doc
	}
	own := l.inClass(dst, native, l.r.owner)
	if l.c.cb.contains(own, l.c.cb.Expand(dst, doc)) {
		return doc
	}
	if inherited, o := l.beneathMagic(); !inherited.IsNil() {
		return l.inClass(dst, inherited, o)
	}
	return own
}

// beneathMagic gives the doc type a magic member hides from the one it describes.
func (l Lookup) beneathMagic() (types.Type, owner) {
	if l.c.docsOf(&l.r).Origin() == Declared {
		return types.Type{}, ownClass
	}
	for _, a := range l.c.ancestors {
		r, ok := a.cls.table().lookup(l.r.kind, l.r.name)
		if !ok {
			continue
		}
		if docs := a.cls.docsOf(r); docs.Origin() == Declared {
			return docs.DocType(), owner(l.c.ancestorIndex(a.cls.declaring(r.docsOwner).Name()))
		}
	}
	return types.Type{}, ownClass
}

func (l Lookup) InClass(dst *types.Arena, declared types.Type) types.Type {
	return l.inClass(dst, declared, l.r.owner)
}

func (l Lookup) Native(dst *types.Arena) types.Type { return l.InClass(dst, l.Member().Native()) }

func (l Lookup) IfThisIs(dst *types.Arena) types.Type {
	return l.inClass(dst, l.c.docsOf(&l.r).IfThisIs(), l.r.docsOwner)
}

func (l Lookup) SelfOut(dst *types.Arena) types.Type {
	return l.inClass(dst, l.c.docsOf(&l.r).SelfOut(), l.r.docsOwner)
}

func (l Lookup) Params() iter.Seq[Param] {
	return func(yield func(Param) bool) { l.Member().Params()(yield) }
}

func (l Lookup) ParamType(dst *types.Arena, i int) types.Type {
	m := l.Member()
	if i >= m.NumParams() {
		return types.Type{}
	}
	p := m.Param(i)
	if doc := p.Documented(); !doc.IsNil() {
		return l.inClass(dst, doc, l.r.owner)
	}
	if doc, o, ok := l.inheritedParamDoc(i, p.Name(), Lookup.documented); ok {
		return l.inClass(dst, doc, o)
	}
	return l.inClass(dst, p.Native(), l.r.owner)
}

func (l Lookup) ParamOut(dst *types.Arena, i int) types.Type {
	m := l.Member()
	if i >= m.NumParams() || m.Param(i).Flags()&symbols.ByRef == 0 {
		return types.Type{}
	}
	p := m.Param(i)
	if out := p.Out(); !out.IsNil() {
		return l.inClass(dst, out, l.r.owner)
	}
	if out, o, ok := l.inheritedParamDoc(i, p.Name(), Lookup.writtenOut); ok {
		return l.inClass(dst, out, o)
	}
	return types.Type{}
}

func (l Lookup) documented(p Param) types.Type {
	if doc := p.Documented(); !doc.IsNil() || !l.c.cb.Builtin(p.f) || l.c.cb.Builtin(l.Member().File()) {
		return doc
	}
	return p.Native()
}

func (l Lookup) writtenOut(p Param) types.Type { return p.Out() }

func (l Lookup) inheritedParamDoc(i int, name string, read func(Lookup, Param) types.Type) (types.Type, owner, bool) {
	byName := strings.EqualFold(l.r.name, token.TextConstructor)
	if l.r.docsOwner != l.r.owner {
		if doc, ok := l.paramDoc(l.c.docsOf(&l.r), paramPlace{i, name, byName}, read); ok {
			return doc, l.r.docsOwner, true
		}
	}
	for _, a := range l.c.ancestors {
		r, ok := a.overridden(l.r.kind, l.r.name)
		if !ok || byName && l.c.cb.Builtin(a.cls.decl.File()) {
			continue
		}
		if doc, ok := l.paramDoc(a.cls.docsOf(r), paramPlace{i, name, byName}, read); ok {
			return doc, owner(l.c.ancestorIndex(a.cls.declaring(r.docsOwner).Name())), true
		}
	}
	return types.Type{}, ownClass, false
}

func (l Lookup) MalformedDoc() bool {
	if l.Member().Body()&MalformedDoc != 0 {
		return true
	}
	return slices.ContainsFunc(l.c.ancestors, func(a ancestor) bool {
		r, ok := a.cls.table().lookup(l.r.kind, l.r.name)
		return ok && a.cls.memberOf(r).Body()&MalformedDoc != 0
	})
}

func (l Lookup) ThrowsDoc() Member {
	m, _ := l.c.methodThrows(l.r.name)
	return m
}

func (cl *class) methodThrows(name string) (Member, bool) {
	r, ok := cl.table().lookup(symbols.Method, name)
	if !ok {
		return Member{}, false
	}
	if r.owner != ownClass && cl.declaring(r.owner).Kind() != symbols.Trait {
		return cl.ancestors[r.owner].cls.methodThrows(name)
	}
	own := cl.memberOf(r)
	if own.signature().throws.count > 0 {
		return own, true
	}
	if from, ok := cl.inheritedThrows(name); ok {
		return from, true
	}
	return own, own.Doc()&Commented != 0
}

func (cl *class) inheritedThrows(name string) (Member, bool) {
	r, f := cl.decl.r(), cl.decl.f
	if r.parent.length > 0 {
		if m, ok := cl.parentThrows(f.str(r.parent), name); ok {
			return m, true
		}
	}
	for _, n := range cut(f.names(), r.interfaces) {
		if m, ok := cl.parentThrows(f.str(n), name); ok {
			return m, true
		}
	}
	for _, n := range cut(f.names(), r.traits) {
		i := cl.ancestorIndex(f.str(n))
		if i == ownClass {
			continue
		}
		t := cl.ancestors[i].cls
		if inTrait, ok := t.table().lookup(symbols.Method, name); ok && inTrait.owner == ownClass {
			if m := t.memberOf(inTrait); m.Flags()&symbols.Abstract != 0 && m.Doc()&Commented != 0 {
				return m, true
			}
		}
	}
	return Member{}, false
}

func (cl *class) parentThrows(parent, name string) (Member, bool) {
	i := cl.ancestorIndex(parent)
	if i == ownClass {
		return Member{}, false
	}
	p := cl.ancestors[i].cls
	if r, ok := p.table().lookup(symbols.Method, name); !ok || r.visibility == symbols.Private {
		return Member{}, false
	}
	return p.methodThrows(name)
}

type paramPlace struct {
	at     int
	name   string
	byName bool
}

func (l Lookup) paramDoc(m Member, place paramPlace, read func(Lookup, Param) types.Type) (types.Type, bool) {
	i := place.at
	if place.byName {
		i = slices.IndexFunc(cut(m.f.params, m.r().params), func(p paramRecord) bool { return m.f.str(p.name) == place.name })
	}
	if i < 0 || i >= m.NumParams() {
		return types.Type{}, false
	}
	doc := read(l, m.Param(i))
	return doc, !doc.IsNil()
}

func (l Lookup) ParamClosureThis(dst *types.Arena, i int) types.Type {
	if docs := l.c.docsOf(&l.r); i < docs.NumParams() {
		return l.inClass(dst, docs.Param(i).ClosureThis(), l.r.docsOwner)
	}
	return types.Type{}
}

type TraitUser struct {
	Path  string
	Class ClassLike
}

func (c *Codebase) TraitUsers(trait string) []TraitUser {
	return c.TraitUsersWithin(trait, func(string) bool { return true })
}

func (c *Codebase) TraitUsersWithin(trait string, within func(path string) bool) []TraitUser {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []TraitUser
	traits := []string{trait}
	for next := 0; next < len(traits); next++ {
		name := traits[next]
		var buf [keyBuffer]byte
		for _, key := range c.traitUses[string(appendTraitKey(buf[:0], name))] {
			src := c.files[key]
			if !within(src.path) {
				continue
			}
			for k := range src.file.Classes() {
				if !usesTrait(k, name) {
					continue
				}
				if k.Kind() != symbols.Trait {
					out = append(out, TraitUser{Path: src.path, Class: k})
					continue
				}
				if !slices.ContainsFunc(traits, func(seen string) bool { return sameTrait(seen, k.Name()) }) {
					traits = append(traits, k.Name())
				}
			}
		}
	}
	slices.SortFunc(out, func(x, y TraitUser) int {
		return cmp.Or(cmp.Compare(x.Path, y.Path), cmp.Compare(x.Class.Span().Start, y.Class.Span().Start))
	})
	return out
}

func traitKey(name string) string { return token.ToLowerASCII(lexer.TrimLeadingSeparator(name)) }

func appendTraitKey(dst []byte, name string) []byte {
	return token.AppendLowerASCII(dst, lexer.TrimLeadingSeparator(name))
}

func sameTrait(x, y string) bool {
	return token.EqualFoldASCII(lexer.TrimLeadingSeparator(x), lexer.TrimLeadingSeparator(y))
}

func (c *Codebase) indexTraitUses(key string, old, now *File) {
	for _, f := range [...]*File{old, now} {
		if f == nil {
			continue
		}
		for k := range f.Classes() {
			for used := range k.Traits() {
				t := traitKey(used)
				keys := slices.DeleteFunc(c.traitUses[t], func(k string) bool { return k == key })
				if f == now {
					keys = append(keys, key)
				}
				if len(keys) == 0 {
					delete(c.traitUses, t)
					continue
				}
				c.traitUses[t] = keys
			}
		}
	}
}

func usesTrait(k ClassLike, trait string) bool {
	for used := range k.Traits() {
		if sameTrait(used, trait) {
			return true
		}
	}
	return false
}
