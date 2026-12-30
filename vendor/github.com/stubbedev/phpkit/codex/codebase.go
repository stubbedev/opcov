package codex

import (
	"cmp"
	"iter"
	"maps"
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
	"github.com/stubbedev/phpkit/project"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	ownClass     = -1
	keyBuffer    = 128
	parentsChunk = 256
)

type classMap = map[string]*class

type source struct {
	table   *symbols.Table
	path    string
	file    *File
	aliases []string
}

// Codebase tells what all files declare. Each analysis has a view of its own, which notes
// what it is asked for in the Asks that it is told to keep that in.
type Codebase struct {
	d        *declarations
	checkers sync.Pool
	asker
}

// declarations are what the views of a codebase share.
type declarations struct {
	index    *project.Index
	builtins *File
	// builtinHeirs is which of the builtins are built on what.
	builtinHeirs func() heirs
	version      token.Version
	supplying    bool
	supplies     []string
	files        map[string]source
	// sorted is the keys of files, until one is added or taken out.
	sorted    atomic.Pointer[[]string]
	read      atomic.Pointer[classMap]
	mu        sync.Mutex
	dirty     classMap
	misses    int
	users     map[string][]*class
	traitUses map[string][]string
	aliases   map[string]int
	// aliasedTraits are those of the aliases under which a trait is used, or nil until they
	// are asked for again.
	aliasedTraits []string
	shadows       map[ClassLike]*class
	visiting      []string
	parents       []*class
	kept          []*class
	scratch       []resolved
	owners        []owner
	fromParent    [len(memberPasses)][]resolved
	derived       derived
	declared      declared
	lineage       lineage
	answered      []ask
}

// New makes a codebase over the files that index has and the symbols of PHP.
func New(index *project.Index, version token.Version) *Codebase {
	return NewWithBuiltins(index, Builtins(version))
}

// NewWithBuiltins creates a codebase on builtins a caller kept from an earlier
// process, see DecodeBuiltins, instead of scanning them.
func NewWithBuiltins(index *project.Index, builtins *File) *Codebase {
	d := &declarations{index: index, builtins: builtins, builtinHeirs: sync.OnceValue(func() heirs { return heirsIn(builtins) }), version: builtins.version, files: map[string]source{}, users: map[string][]*class{}, traitUses: map[string][]string{}, aliases: map[string]int{}}
	d.read.Store(&classMap{})
	return d.view()
}

func (c *declarations) view() *Codebase {
	view := &Codebase{d: c}
	view.checkers.New = func() any { return types.NewChecker(view) }
	return view
}

// Set puts the declarations of a file in place of those it had and gives the classes that may
// have changed, in lower case but for the paths in the names of anonymous ones.
func (c *Codebase) Set(path string, f *File) []string {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	key := hostfs.Key(path)
	old, had := c.d.files[key]
	now := c.d.source(path)
	now.path, now.file = path, f
	c.d.forget(standsOver(old, now))
	if !had {
		c.d.sorted.Store(nil)
	}
	c.d.relate(old.file, f)
	c.d.dropShadows(old.file)
	c.d.indexTraitUses(key, old.file, f)
	if old.table == nil || now.table == nil || !old.table.DeclaresAs(now.table) {
		c.d.declared.chosenAnew()
	}
	c.d.files[key] = now
	c.d.indexAliases(old.aliases, now.aliases)
	return c.d.retrySupply(c.d.invalidateUnset(old, now, c.d.invalidateExtended(old, now, c.d.invalidateRechosen(old, now, c.d.invalidateAll(old, now)))))
}

// SupplyClasses asks s for the classes that no file declares.
func (c *Codebase) SupplyClasses(s project.ClassSource) {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	c.d.forget(nothingStands)
	c.d.declared.chosenAnew()
	c.d.index.SupplyClasses(s, scanSupplied)
	c.d.supplying = s != nil
	c.d.retrySupply(nil)
}

func (c *declarations) retrySupply(changed []string) []string {
	for _, key := range c.supplies {
		changed = c.invalidate(key, changed)
	}
	c.supplies = c.supplies[:0]
	return changed
}

// Remove takes the declarations of a file out and gives the classes that may have changed, as
// Set does.
func (c *Codebase) Remove(path string) []string {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	key := hostfs.Key(path)
	old, ok := c.d.files[key]
	if !ok {
		return nil
	}
	now := c.d.source(path)
	c.d.forget(standsOver(old, now))
	c.d.relate(old.file, nil)
	c.d.declared.chosenAnew()
	delete(c.d.files, key)
	c.d.sorted.Store(nil)
	c.d.indexAliases(old.aliases, nil)
	c.d.dropShadows(old.file)
	c.d.indexTraitUses(key, old.file, nil)
	return c.d.retrySupply(c.d.invalidateUnset(old, now, c.d.invalidateExtended(old, now, c.d.invalidateRechosen(old, now, c.d.invalidateAll(old, now)))))
}

// source gives what the index has of a file.
func (c *declarations) source(path string) source {
	t, ok := c.index.Table(path)
	if !ok {
		return source{}
	}
	s := source{table: t}
	for a := range t.Aliases() {
		s.aliases = append(s.aliases, token.ToLowerASCII(a.Name()))
	}
	return s
}

func (c *declarations) indexAliases(old, now []string) {
	if len(old)+len(now) > 0 {
		c.lineage, c.aliasedTraits = nil, nil
	}
	for _, key := range now {
		c.aliases[key]++
	}
	for _, key := range old {
		if c.aliases[key]--; c.aliases[key] == 0 {
			delete(c.aliases, key)
		}
	}
}

func (c *declarations) invalidateAll(sources ...source) []string {
	var changed []string
	for _, s := range sources {
		if s.file != nil {
			for k := range s.file.Classes() {
				changed = c.invalidate(classKey(k.Name()), changed)
			}
		}
		for _, key := range s.aliases {
			changed = c.invalidate(key, changed)
		}
	}
	return changed
}

// invalidateRechosen lets go of the classes of which another declaration is taken, where there
// are several, since a file came, went or includes others.
func (c *declarations) invalidateRechosen(old, now source, changed []string) []string {
	if old.table != nil && now.table != nil && old.table.LinksAs(now.table) {
		return changed
	}
	var rechosen []string
	for _, cl := range c.entries() {
		if cl.stale.Load() || !cl.found() {
			continue
		}
		name := cl.decl.Name()
		if len(c.index.Classes(name)) < 2 {
			continue
		}
		if decl, ok := c.decl(name); !ok || decl != cl.decl {
			rechosen = append(rechosen, classKey(name))
		}
	}
	slices.Sort(rechosen)
	first := len(changed)
	for _, key := range rechosen {
		changed = c.invalidate(key, changed)
	}
	for _, key := range changed[first:] {
		c.answered = append(c.answered, ofClass.about(key))
	}
	return changed
}

func (c *declarations) invalidate(key string, changed []string) []string {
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

func (c *declarations) entries() classMap {
	if c.dirty != nil {
		return c.dirty
	}
	return *c.read.Load()
}

func (c *declarations) cached(key []byte) (*class, bool) {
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

func (c *declarations) store(cl *class) {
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

func (c *declarations) depend(user *class, key string) {
	users := c.users[key]
	if len(users) == cap(users) {
		users = slices.DeleteFunc(users, func(u *class) bool { return u.stale.Load() })
	}
	c.users[key] = append(users, user)
}

func (c *declarations) file(path string) (*File, bool) {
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

func (c *declarations) decl(name string) (ClassLike, bool) {
	if path, start, ok := ParseAnonymousClassName(name); ok {
		return c.anonymous(name, path, start)
	}
	d, ok := c.index.Class(name)
	if !ok {
		if c.supplying {
			c.supplies = append(c.supplies, classKey(name))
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

func (c *declarations) declaringFile(name, path string) (*File, bool) {
	if f, ok := c.file(path); ok {
		return f, true
	}
	return c.suppliedFile(name, path)
}

func (c *declarations) anonymous(name, path string, start uint32) (ClassLike, bool) {
	f, ok := c.declaringFile(name, path)
	if !ok {
		return ClassLike{}, false
	}
	classes := f.classes
	i := startAt(classes, classSpan, start)
	return ClassLike{f, uint32(i)}, i < len(classes) && f.str(classes[i].name) == name
}

func (c *declarations) suppliedFile(name, path string) (*File, bool) {
	supplied, ok := c.index.SuppliedFile(path)
	if !ok {
		return nil, false
	}
	c.supplies = append(c.supplies, classKey(name))
	return supplied.(*File), true
}

func scanSupplied(path, src string, tree *ast.File, resolved *names.Table, table *symbols.Table) project.SuppliedFile {
	return Scan(path, tree, src, resolved, table)
}

// Builtins is the file that declares what PHP and its extensions define.
func (c *Codebase) Builtins() *File { return c.d.builtins }

// Files gives all that is declared: PHP's own stubs, then the files of the project by path.
func (c *Codebase) Files() iter.Seq[*File] {
	return func(yield func(*File) bool) {
		c.note(ofFiles.about(token.TextNone))
		if !yield(c.d.builtins) {
			return
		}
		sorted := c.d.sorted.Load()
		if sorted == nil {
			paths := slices.Sorted(maps.Keys(c.d.files))
			sorted = &paths
			c.d.sorted.Store(sorted)
		}
		for _, path := range *sorted {
			if f := c.d.files[path].file; f != nil && !yield(f) {
				return
			}
		}
	}
}

// Builtin tells whether f holds the declarations of PHP itself.
func (c *Codebase) Builtin(f *File) bool { return c.d.builtin(f) }

func (c *declarations) builtin(f *File) bool { return f == c.builtins }

// Version is that of the PHP which the code is read for.
func (c *Codebase) Version() token.Version { return c.d.version }

// Function finds a function by its full name, whatever its case.
func (c *Codebase) Function(name string) (Member, bool) { return c.FunctionFrom(token.TextNone, name) }

// FunctionFrom finds the function that a call in file reaches where several files declare it.
func (c *Codebase) FunctionFrom(file, name string) (Member, bool) {
	c.noteName(ofFunction, name)
	d, ok := c.d.index.FunctionFrom(file, name)
	if !ok {
		return Member{}, false
	}
	f, ok := c.d.file(d.Path)
	if !ok {
		return Member{}, false
	}
	i, ok := at(f.functions, memberSpan, d.Symbol.Span())
	return Member{f, uint32(i), fileFunctions}, ok
}

// Constant finds a constant by its full name.
func (c *Codebase) Constant(name string) (Constant, bool) {
	return c.ConstantFrom(token.TextNone, name)
}

// ConstantFrom finds the constant that a use in file reaches where several files define it.
func (c *Codebase) ConstantFrom(file, name string) (Constant, bool) {
	c.noteName(ofConstant, name)
	d, ok := c.d.index.ConstantFrom(file, name)
	if !ok {
		return Constant{}, false
	}
	return c.d.declaredConstant(d)
}

func (c *declarations) declaredConstant(d project.Decl[symbols.ConstantSymbol]) (Constant, bool) {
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

// DefinesFirst tells of a define() in a file whether it is the only one of its constant, and
// whether the code around it tests that the constant is not there yet.
func (c *Codebase) DefinesFirst(name, path string, nameSpan ast.Span) (alone, guarded bool) {
	c.noteName(ofConstant, name)
	declared := c.d.index.Constants(name)
	for _, d := range declared {
		if d.Path == path && d.Symbol.NameSpan() == nameSpan {
			return len(declared) == 1, d.Symbol.Flags()&symbols.Guarded != 0
		}
	}
	return false, false
}

// RivalConstants gives the other declarations of the name of a constant.
func (c *Codebase) RivalConstants(file string, k Constant) iter.Seq[Constant] {
	return func(yield func(Constant) bool) {
		if c.Builtin(k.File()) {
			return
		}
		c.noteName(ofConstant, k.Name())
		declared := c.d.index.Constants(k.Name())
		if len(declared) == 1 && declared[0].Symbol.Flags()&(symbols.Guarded|symbols.Asked) == 0 {
			return
		}
		for _, d := range declared {
			if k.File().Path() == file && d.Path != file {
				continue
			}
			if rival, ok := c.d.declaredConstant(d); ok && !yield(rival) {
				return
			}
		}
	}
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

type class struct {
	d         *declarations
	key       string
	ask       ask
	decl      ClassLike
	ancestors []ancestor
	places    ancestorPlaces
	args      []types.Type
	parents   []*class
	members   memberTable
	arena     *types.Arena
	resolved  atomic.Bool
	stale     atomic.Bool
	// parted tells that something that the class or an ancestor names above it is not there, or
	// that another class of the name hides this one, to which its ancestors may lead back.
	parted bool
}

// Class is a class with all that it inherits, as a Codebase sees it.
type Class struct {
	c  *class
	by *Codebase
}

// Class finds a class, interface, trait or enum by its full name, whatever its case, or by an
// alias of it.
func (c *Codebase) Class(name string) (Class, bool) {
	if c.classes == nil {
		return c.classNamed(name)
	}
	held := c.classes.of(name)
	if held.class != nil && held.name == name && !held.stale.Load() {
		return held.seen(c)
	}
	k, ok := c.classNamed(name)
	if ok && k.Name() == name {
		*held = namedClass{k.Name(), k.c}
	}
	return k, ok
}

func (c *Codebase) classNamed(name string) (Class, bool) {
	name = lexer.TrimLeadingSeparator(name)
	var buf [keyBuffer]byte
	key := appendClassKey(buf[:0], name)
	if cl, ok := (*c.d.read.Load())[string(key)]; ok && !cl.stale.Load() {
		return cl.seen(c)
	}
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	cl, _ := c.d.populate(name, key)
	return cl.seen(c)
}

// Declared gives the class of a declaration, also of one that another of the same name hides.
func (c *Codebase) Declared(decl ClassLike) Class {
	if k, ok := c.Class(decl.Name()); ok && k.Decl() == decl {
		return k
	}
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	if cl, ok := c.d.shadows[decl]; ok && !cl.stale.Load() {
		return Class{cl, c}
	}
	cl := newClass(c.d, classKey(decl.Name()))
	cl.decl = decl
	c.d.link(cl)
	cl.parted = true
	if c.d.shadows == nil {
		c.d.shadows = map[ClassLike]*class{}
	}
	c.d.shadows[decl] = cl
	return Class{cl, c}
}

func (c *declarations) dropShadows(f *File) {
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

func newClass(d *declarations, key string) *class {
	return &class{d: d, key: key, ask: ofClass.about(key)}
}

func (cl *class) seen(by *Codebase) (Class, bool) {
	by.note(cl.ask)
	if !cl.found() {
		return Class{}, false
	}
	return Class{cl, by}, true
}

func (c *declarations) populate(name string, key []byte) (*class, string) {
	if cl, ok := c.cached(key); ok {
		return cl, cl.key
	}
	for _, v := range c.visiting {
		if v == string(key) {
			return nil, v
		}
	}
	cl := newClass(c, string(key))
	c.visiting = append(c.visiting, cl.key)
	defer func() { c.visiting = c.visiting[:len(c.visiting)-1] }()
	if decl, ok := c.decl(name); ok {
		cl.decl = decl
		c.link(cl)
	} else {
		for _, alias := range c.index.Aliases(name) {
			c.dependency(cl, alias.Symbol.Original())
		}
	}
	c.store(cl)
	return cl, cl.key
}

func (c *declarations) dependency(user *class, name string) *class {
	var buf [keyBuffer]byte
	p, key := c.populate(name, appendClassKey(buf[:0], name))
	c.depend(user, key)
	if p == nil || !p.found() {
		return nil
	}
	return p
}

func (c *declarations) link(cl *class) {
	if declName := cl.decl.Name(); !strings.EqualFold(declName, cl.key) {
		c.depend(cl, classKey(declName))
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
	cl.parted = slices.ContainsFunc(cl.parents, func(p *class) bool { return p == nil || p.parted })
	if cl.arena != nil {
		cl.arena.Freeze()
	}
}

func (c *declarations) keepParents(parents []*class) []*class {
	if cap(c.kept)-len(c.kept) < len(parents) {
		c.kept = make([]*class, 0, max(parentsChunk, len(parents)))
	}
	at := len(c.kept)
	c.kept = append(c.kept, parents...)
	return c.kept[at:len(c.kept):len(c.kept)]
}

func (c *declarations) inherit(cl *class, name string) *class {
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
	_, stringable := decl.declaredMethod(token.TextToString)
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

func (c ClassLike) declaredMethod(name string) (Member, bool) {
	for m := range c.members() {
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
	cl.places = placeAncestor(cl.places, cl.ancestors)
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
	if cl.places != nil {
		return cl.places.find(cl.ancestors, name)
	}
	for i := range cl.ancestors {
		if cl.ancestors[i].named(name) {
			return i
		}
	}
	return ownClass
}

func (a *ancestor) named(name string) bool {
	decl := a.cls.decl
	return int(decl.r().name.length) == len(name) && token.EqualFoldASCII(decl.Name(), name)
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
	cl      *class
	out     []resolved
	owners  []owner
	parents [len(memberPasses)][]resolved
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

// parent gives the class that the class extends.
func (cl *class) parent(direct directParents) *class {
	if cl.decl.r().parent.length == 0 {
		return nil
	}
	return direct.all[0]
}

func (d directParents) traitClasses() []*class { return d.all[d.traitsAt : d.traitsAt+d.traits] }

func (d directParents) inherited() [2][]*class {
	return [2][]*class{d.all[:d.traitsAt], d.all[d.traitsAt+d.traits:]}
}

// table gives the members of the class, which are resolved the first time that
// something asks for them.
func (cl *class) table() *memberTable {
	if !cl.resolved.Load() {
		cl.d.mu.Lock()
		defer cl.d.mu.Unlock()
		cl.d.resolveMembers(cl)
	}
	return &cl.members
}

func (c *declarations) resolveMembers(cl *class) {
	if cl.resolved.Load() {
		return
	}
	for _, a := range cl.ancestors {
		c.resolveMembers(a.cls)
	}
	direct := cl.directParents()
	set := memberSet{cl: cl, out: c.scratch[:0], owners: c.owners[:0], parents: c.fromParent}
	parent := cl.parent(direct)
	var places [len(memberPasses)]int
	f, own := cl.decl.f, cl.decl.r().members
	records := f.members
	for at, pass := range memberPasses {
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
		places[at] = len(set.out)
		for _, parents := range direct.inherited() {
			for _, p := range parents {
				if p != nil && p != parent {
					set.addInherited(p, pass.parent)
				}
			}
		}
	}
	var below *class
	switch {
	case parent == nil:
	case parent.members.sharedWith(len(set.out)):
		below = parent
		set.addParent(parent, places, parent.members.named(set.out))
	default:
		set.addParent(parent, places, parent.members.all())
	}
	slices.SortStableFunc(set.out, compareResolved)
	set.settle()
	cl.members, cl.parents = set.table(below), nil
	cl.resolved.Store(true)
	c.scratch, c.owners, c.fromParent = set.out[:0], set.owners[:0], set.parents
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
	for r := range p.members.all() {
		if !keep(p.memberOf(&r).r()) {
			continue
		}
		r.owner, r.docsOwner = s.mapped(r.owner), s.mapped(r.docsOwner)
		s.add(r)
	}
}

func (s *memberSet) addTrait(t *class, keep func(*memberRecord) bool) {
	s.mapOwners(t)
	for r := range t.members.all() {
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
		if inherited, ok := a.overridden(r.kind, r.name); ok && s.documents(a.cls.docsOf(&inherited), m) {
			r.docs, r.docsOwner = inherited.docs, s.owner(a.cls, inherited.docsOwner)
			break
		}
	}
	return r
}

// overridden gives the member of the ancestor that one of that name overrides.
// The body a trait brings is not overridden but replaced, and neither is what the
// ancestor only has a tag for or keeps private.
func (a ancestor) overridden(kind symbols.MemberKind, name string) (resolved, bool) {
	r, ok := a.cls.members.lookup(kind, name)
	if ok && (a.cls.memberOf(&r).Origin() != Declared || r.visibility == symbols.Private && a.cls.decl.Kind() != symbols.Trait) {
		return resolved{}, false
	}
	if ok && kind == symbols.Method && a.cls.decl.Kind() == symbols.Trait && a.cls.memberOf(&r).Flags()&symbols.Abstract == 0 {
		return resolved{}, false
	}
	return r, ok
}

func (s *memberSet) documents(inherited, m Member) bool {
	return documented(inherited) || s.cl.d.builtin(inherited.File()) && !s.cl.d.builtin(m.File()) && typed(inherited)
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

// Decl is the declaration of the class, without what it inherits.
func (k Class) Decl() ClassLike { return k.c.decl }
func (k Class) Name() string    { return k.c.decl.Name() }

// Whole tells whether all that the class and its ancestors name above them was found, and no other
// class hides this one. A class that inherits from itself never is whole, for what closes the
// circle is left out.
func (k Class) Whole() bool { return !k.c.parted }

// Ancestors gives all classes, interfaces and traits that the class has its members from,
// directly or not.
func (k Class) Ancestors() iter.Seq[ClassLike] {
	return func(yield func(ClassLike) bool) {
		for _, a := range k.c.ancestors {
			if !yield(a.cls.decl) {
				return
			}
		}
	}
}

// DeclaredAbove gives the methods of a name that the ancestors of the class declare.
func (k Class) DeclaredAbove(method string) iter.Seq2[ClassLike, Member] {
	return func(yield func(ClassLike, Member) bool) {
		k.by.noteMember(k.c.ask, hashMember(symbols.Method, method))
		for _, a := range k.c.ancestors {
			if m, ok := a.cls.declaredMethod(method); ok && !yield(a.cls.decl, m) {
				return
			}
		}
	}
}

func (cl *class) declaredMethod(name string) (Member, bool) {
	r, ok := cl.table().lookup(symbols.Method, name)
	switch {
	case !ok:
		return Member{}, false
	case r.owner == ownClass:
		return cl.memberOf(&r), true
	}
	return cl.decl.declaredMethod(name)
}

// Extends tells whether the class is or has name as an ancestor, which may be an alias.
func (k Class) Extends(name string) bool {
	if strings.EqualFold(k.Name(), name) || k.c.ancestorIndex(name) != ownClass {
		return true
	}
	original, aliased := k.by.Aliased(name)
	return aliased && k.Extends(original)
}

func (k Class) ancestorIndex(name string) int {
	if i := k.c.ancestorIndex(name); i != ownClass {
		return i
	}
	if original, ok := k.by.Aliased(name); ok {
		return k.c.ancestorIndex(original)
	}
	return ownClass
}

// HasAliases tells whether class_alias() names any class.
func (c *Codebase) HasAliases() bool {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	return len(c.d.aliases) > 0
}

// Aliased gives the class that class_alias() gave a name to, and false for the name of a class
// itself.
func (c *Codebase) Aliased(name string) (string, bool) {
	k, ok := c.Class(name)
	if !ok || strings.EqualFold(k.Name(), lexer.TrimLeadingSeparator(name)) {
		return token.TextNone, false
	}
	return k.Name(), true
}

// ArgsOf gives what the class passes for the templates of an ancestor.
func (k Class) ArgsOf(ancestorName string) ([]types.Type, bool) {
	i := k.ancestorIndex(ancestorName)
	if i == ownClass {
		return nil, false
	}
	args := k.c.ancestors[i].args
	return slices.Clip(cut(k.c.args, args)), true
}

// ArgOf gives what the class passes for one template of an ancestor, and the template itself
// where it passes none.
func (k Class) ArgOf(dst *types.Arena, ancestorName string, template types.Type) types.Type {
	i := k.ancestorIndex(ancestorName)
	if i == ownClass {
		return template
	}
	from := k.c.ancestors[i]
	if arg, ok := from.cls.decl.argOf(cut(k.c.args, from.args), template); ok {
		return dst.Import(arg)
	}
	return template
}

// Binding maps the templates of the class to the arguments of named, a type of that class.
func (k Class) Binding(dst *types.Arena, named types.Type) types.Mapping {
	decl := k.c.decl
	if decl.NumTemplates() == 0 {
		return unbound
	}
	return func(atom types.Type) (types.Type, bool) {
		return decl.boundArg(dst, named, atom)
	}
}

// Bind gives the argument of named for the template atom.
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

// Member finds a member of a kind as Method, Property, Constant and Case do.
func (k Class) Member(kind symbols.MemberKind, name string) (Lookup, bool) {
	hash := hashMember(kind, name)
	k.by.noteMember(k.c.ask, hash)
	r, ok := k.c.table().find(hash, kind, name)
	if !ok {
		return Lookup{}, false
	}
	return Lookup{k.c, k.by, r}, true
}

// tableRead gives the members of the class to who goes through them.
func (k Class) tableRead() *memberTable {
	k.by.note(ofMembers.of(k.c.ask))
	return k.c.table()
}

// Method finds a method, whatever its case, that the class declares, inherits or has from a
// trait or a tag.
func (k Class) Method(name string) (Lookup, bool) { return k.Member(symbols.Method, name) }

// Property finds a property by its name without $.
func (k Class) Property(name string) (Lookup, bool) { return k.Member(symbols.Property, name) }

// Constant finds a class constant, but no case.
func (k Class) Constant(name string) (Lookup, bool) { return k.Member(symbols.Constant, name) }

// Case finds a case of an enum.
func (k Class) Case(name string) (Lookup, bool) { return k.Member(symbols.Case, name) }

// MethodFrom finds the method that the class has from a declaration, also under the name that
// a use statement gave it.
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

// Members gives all members, own and inherited.
func (k Class) Members() iter.Seq[Lookup] {
	return func(yield func(Lookup) bool) {
		for r := range k.tableRead().all() {
			if !yield(Lookup{k.c, k.by, r}) {
				return
			}
		}
	}
}

// OwnMembers gives the members that the class declares and those it has from its traits.
func (k Class) OwnMembers() iter.Seq[Lookup] {
	return func(yield func(Lookup) bool) {
		for _, r := range k.tableRead().members {
			if (r.owner == ownClass || k.c.uses(k.c.declaring(r.owner))) && !yield(Lookup{k.c, k.by, r}) {
				return
			}
		}
	}
}

func (cl *class) uses(trait ClassLike) bool {
	for name := range cl.decl.Traits() {
		if strings.EqualFold(name, trait.Name()) {
			return true
		}
	}
	return false
}

// Base gives a class that the class extends and to which it adds little.
func (k Class) Base() (Class, bool) {
	t := k.tableRead()
	if t.below == nil {
		return Class{}, false
	}
	return Class{t.below.parent, k.by}, true
}

// Beyond gives in order the members of the names that not only the base of the class gives it,
// and those of the names that some members of the base have.
func (k Class) Beyond(handed []Lookup) iter.Seq[Lookup] {
	return func(yield func(Lookup) bool) {
		own := k.tableRead().members
		for _, h := range handed {
			for len(own) > 0 && compareResolved(own[0], h.r) < 0 {
				if !yield(Lookup{k.c, k.by, own[0]}) {
					return
				}
				own = own[1:]
			}
			if len(own) > 0 && compareResolved(own[0], h.r) == 0 {
				continue
			}
			if look, ok := k.Member(h.r.kind, h.r.name); ok && !yield(look) {
				return
			}
		}
		for _, r := range own {
			if !yield(Lookup{k.c, k.by, r}) {
				return
			}
		}
	}
}

// Lookup is a member as a class has it: declared by it, inherited or taken from a trait, with its
// types in terms of the class.
type Lookup struct {
	c  *class
	by *Codebase
	r  resolved
}

// Member is the declaration that was found.
func (l Lookup) Member() Member { return l.c.memberOf(&l.r) }

// Name is the one the class has the member under, which differs for a trait method with an
// alias.
func (l Lookup) Name() string { return l.r.name }

// Visibility is that in the class, which may differ from the one declared in a trait.
func (l Lookup) Visibility() symbols.Visibility { return l.r.visibility }

func (l Lookup) Final() bool { return l.r.final || l.Member().Flags()&symbols.Final != 0 }

// Called gives the method of a tag in place of an abstract one, and otherwise the same.
func (l Lookup) Called() Lookup {
	if l.Member().Flags()&symbols.Abstract != 0 || l.Declaring().Kind() == symbols.Interface {
		if tagged, ok := l.Tagged(); ok {
			return tagged
		}
	}
	return l
}

// Tagged gives the member that a doc comment of the class declares by this name, or else the one
// looked up.
func (l Lookup) Tagged() (Lookup, bool) {
	for o := owner(ownClass); o <= l.r.owner; o++ {
		if at, ok := l.c.declaring(o).tagged(l.r.kind, l.r.name); ok {
			tagged := l.r
			tagged.member, tagged.owner, tagged.docs, tagged.docsOwner = at, o, at, o
			return Lookup{l.c, l.by, tagged}, true
		}
	}
	return l, false
}

// Overridden gives the declarations of a method that this one overrides, as the class sees them.
func (l Lookup) Overridden() iter.Seq[Lookup] {
	return func(yield func(Lookup) bool) {
		if l.r.kind != symbols.Method || l.r.visibility == symbols.Private {
			return
		}
		for _, a := range l.c.ancestors {
			if a.cls.decl.Kind() == symbols.Trait {
				continue
			}
			r, ok := a.cls.table().lookup(symbols.Method, l.r.name)
			if !ok || r.visibility == symbols.Private || r.owner != ownClass && a.cls.declaring(r.owner).Kind() != symbols.Trait {
				continue
			}
			r.owner, r.docsOwner = owner(l.c.ancestorIndex(a.cls.declaring(r.owner).Name())), owner(l.c.ancestorIndex(a.cls.declaring(r.docsOwner).Name()))
			if above := (Lookup{l.c, l.by, r}); above.Member() != l.Member() && !yield(above) {
				return
			}
		}
	}
}

// Asserting gives the declaration whose assertions hold after a call: an overridden one where
// the method has none of its own.
func (l Lookup) Asserting() Lookup {
	if l.Member().NumAssertions() > 0 {
		return l
	}
	for above := range l.Overridden() {
		if above.Member().NumAssertions() > 0 {
			return above
		}
	}
	return l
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
		if inherited, ok := a.cls.table().lookup(symbols.Property, l.r.name); ok && inherited.visibility != symbols.Private && a.cls.memberOf(&inherited).Origin() == Declared {
			missing &= a.cls.memberOf(&inherited).Flags()
		}
	}
	return missing
}

// Declaring is the class or trait that declares the member.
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

// Type is what the member has or returns for the class: of the docblock, also an inherited
// one, or else the native type.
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

// Decided gives the type of a member that decide makes of its native type and that of its doc
// comment.
func (l Lookup) Decided(dst *types.Arena, decide func(native, doc types.Type) types.Type) types.Type {
	native := l.Member().Native()
	doc, o := l.docType()
	if doc.IsNil() || o != l.r.owner || l.Declaring().Kind() == symbols.Trait {
		return decide(l.inClass(dst, native, l.r.owner), l.Type(dst))
	}
	return l.inClass(dst, decide(dst.Import(native), dst.Import(doc)), l.r.owner)
}

// Documented tells whether the type is of a docblock, which may be an inherited one.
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
		if doc := l.inheritedType(a.cls.docsOf(&r)); !doc.IsNil() {
			return doc, owner(l.c.ancestorIndex(a.cls.declaring(r.docsOwner).Name()))
		}
	}
	return types.Type{}, l.r.owner
}

func (l Lookup) GlobalReturn(dst *types.Arena) types.Type {
	if doc := l.Member().GlobalReturn(); !doc.IsNil() || l.Documented() {
		return l.InClass(dst, doc)
	}
	for _, a := range l.c.ancestors {
		if r, ok := a.overridden(l.r.kind, l.r.name); ok {
			if doc := a.cls.docsOf(&r).GlobalReturn(); !doc.IsNil() {
				return l.inClass(dst, doc, owner(l.c.ancestorIndex(a.cls.declaring(r.docsOwner).Name())))
			}
		}
	}
	return types.Type{}
}

func (l Lookup) inheritedType(docs Member) types.Type {
	if doc := docs.DocType(); !doc.IsNil() || !l.by.Builtin(docs.File()) || l.by.Builtin(l.Member().File()) {
		return doc
	}
	return docs.Native()
}

// ValueType is that of the value a constant or case has, and else the Type.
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
	expanded := l.by.Expand(dst, doc)
	if l.by.contains(own, expanded) {
		return doc
	}
	if l.r.kind == symbols.Method {
		if kept := l.by.within(dst, own, expanded); !kept.IsNil() {
			return kept
		}
	}
	if inherited, o := l.beneathMagic(); !inherited.IsNil() {
		return l.inClass(dst, inherited, o)
	}
	return own
}

// within gives the members of a union that a native type allows: an overriding
// method that returns less than the one it takes its docs from.
func (c *Codebase) within(dst *types.Arena, native, doc types.Type) types.Type {
	kept := types.Type{}
	for atom := range doc.Atoms() {
		if !c.contains(native, atom) {
			continue
		}
		if kept.IsNil() {
			kept = atom
		} else {
			kept = dst.Union(kept, atom)
		}
	}
	return kept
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
		if docs := a.cls.docsOf(&r); docs.Origin() == Declared {
			return docs.DocType(), owner(l.c.ancestorIndex(a.cls.declaring(r.docsOwner).Name()))
		}
	}
	return types.Type{}, ownClass
}

// InClass gives a type written at the declaration as the class sees it: with its templates,
// self and static replaced.
func (l Lookup) InClass(dst *types.Arena, declared types.Type) types.Type {
	return l.inClass(dst, declared, l.r.owner)
}

// Native is the type that PHP enforces.
func (l Lookup) Native(dst *types.Arena) types.Type { return l.InClass(dst, l.Member().Native()) }

// IfThisIs is the type that the object must have for the method to be called.
func (l Lookup) IfThisIs(dst *types.Arena) types.Type {
	return l.inClass(dst, l.c.docsOf(&l.r).IfThisIs(), l.r.docsOwner)
}

// SelfOut is the type that the object has after the call.
func (l Lookup) SelfOut(dst *types.Arena) types.Type {
	return l.inClass(dst, l.c.docsOf(&l.r).SelfOut(), l.r.docsOwner)
}

// Params gives the parameters of a method in order.
func (l Lookup) Params() iter.Seq[Param] {
	return func(yield func(Param) bool) { l.Member().Params()(yield) }
}

// ParamType is what parameter i takes, by its docblock or else its native type.
func (l Lookup) ParamType(dst *types.Arena, i int) types.Type {
	return l.paramType(dst, i, func(ClassLike) bool { return true })
}

// ParamTypeOfContract gives the type of a parameter as the classes above declare it, whose
// constructors count only where these must be kept.
func (l Lookup) ParamTypeOfContract(dst *types.Arena, i int) types.Type {
	return l.paramType(dst, i, ClassLike.KeepsConstructor)
}

func (l Lookup) paramType(dst *types.Arena, i int, documents func(ClassLike) bool) types.Type {
	m := l.Member()
	if i >= m.NumParams() {
		return types.Type{}
	}
	p := m.Param(i)
	if doc := p.Documented(); !doc.IsNil() {
		return l.inClass(dst, doc, l.r.owner)
	}
	if doc, o, ok := l.inheritedParamDoc(i, p.Name(), Lookup.documented, documents); ok {
		return l.inClass(dst, doc, o)
	}
	return l.inClass(dst, p.Native(), l.r.owner)
}

// ParamOut is what a variable passed by reference as argument i holds after the call.
func (l Lookup) ParamOut(dst *types.Arena, i int) types.Type {
	m := l.Member()
	if i >= m.NumParams() || m.Param(i).Flags()&symbols.ByRef == 0 {
		return types.Type{}
	}
	p := m.Param(i)
	if out := p.Out(); !out.IsNil() {
		return l.inClass(dst, out, l.r.owner)
	}
	if out, o, ok := l.inheritedParamDoc(i, p.Name(), Lookup.writtenOut, func(ClassLike) bool { return true }); ok {
		return l.inClass(dst, out, o)
	}
	return types.Type{}
}

func (l Lookup) documented(p Param) types.Type {
	if p.Doc()&TypedByProperty != 0 {
		return types.Type{}
	}
	if doc := p.Documented(); !doc.IsNil() || !l.by.Builtin(p.f) || l.by.Builtin(l.Member().File()) {
		return doc
	}
	return p.Native()
}

func (l Lookup) writtenOut(p Param) types.Type { return p.Out() }

func (l Lookup) inheritedParamDoc(i int, name string, read func(Lookup, Param) types.Type, documents func(ClassLike) bool) (types.Type, owner, bool) {
	byName := strings.EqualFold(l.r.name, token.TextConstructor)
	if from := l.c.declaring(l.r.docsOwner); l.r.docsOwner != l.r.owner && (!byName || (l.by.Builtin(l.Member().File()) || !l.by.Builtin(from.File())) && documents(from)) {
		if doc, ok := l.paramDoc(l.c.docsOf(&l.r), paramPlace{i, name, byName}, read); ok {
			return doc, l.r.docsOwner, true
		}
	}
	for _, a := range l.c.ancestors {
		r, ok := a.overridden(l.r.kind, l.r.name)
		if !ok || byName && (l.by.Builtin(a.cls.declaring(r.owner).File()) || !documents(a.cls.decl)) {
			continue
		}
		if doc, ok := l.paramDoc(a.cls.docsOf(&r), paramPlace{i, name, byName}, read); ok {
			return doc, owner(l.c.ancestorIndex(a.cls.declaring(r.docsOwner).Name())), true
		}
	}
	return types.Type{}, ownClass, false
}

// ThrowsDoc gives the method whose docblock says what is thrown, which may be an inherited
// one.
func (l Lookup) ThrowsDoc() Member {
	if l.Member().Kind() != symbols.Method {
		return l.Member()
	}
	m, _ := l.c.methodThrows(l.r.name)
	return m
}

func (cl *class) methodThrows(name string) (Member, bool) {
	r, ok := cl.table().lookup(symbols.Method, name)
	if !ok {
		return Member{}, false
	}
	if r.owner != ownClass && cl.declaring(r.owner).Kind() != symbols.Trait {
		return cl.ancestors[r.owner].cls.methodThrows(cl.memberOf(&r).Name())
	}
	own := cl.memberOf(&r)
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
			if m := t.memberOf(&inTrait); m.Flags()&symbols.Abstract != 0 && m.Doc()&Commented != 0 {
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

// ParamClosureThis is what $this is in a closure passed as argument i.
func (l Lookup) ParamClosureThis(dst *types.Arena, i int) types.Type {
	if docs := l.c.docsOf(&l.r); i < docs.NumParams() {
		return l.inClass(dst, docs.Param(i).ClosureThis(), l.r.docsOwner)
	}
	return types.Type{}
}

// TraitUser is a class that uses a trait, and the file it is in.
type TraitUser struct {
	Path  string
	Class ClassLike
}

// TraitUsers gives the classes that use a trait, also through other traits.
func (c *Codebase) TraitUsers(trait string) []TraitUser {
	return c.TraitUsersWithin(trait, func(string) bool { return true })
}

// TraitUsersWithin gives those TraitUsers whose file within accepts.
func (c *Codebase) TraitUsersWithin(trait string, within func(path string) bool) []TraitUser {
	c.note(ofTraitUsers.of(ofClass.about(lexer.TrimLeadingSeparator(trait))))
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	var out []TraitUser
	traits := []string{trait}
	for next := 0; next < len(traits); next++ {
		name := traits[next]
		for _, alias := range c.d.traitAliases() {
			c.noteName(ofClass, alias)
			if original, ok := c.d.decl(alias); ok && sameTrait(original.Name(), name) {
				traits = withTrait(traits, alias)
			}
		}
		var buf [keyBuffer]byte
		for _, key := range c.d.traitUses[string(appendTraitKey(buf[:0], name))] {
			src := c.d.files[key]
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
				traits = withTrait(traits, k.Name())
			}
		}
	}
	slices.SortFunc(out, func(x, y TraitUser) int {
		return cmp.Or(cmp.Compare(x.Path, y.Path), cmp.Compare(x.Class.Span().Start, y.Class.Span().Start))
	})
	return out
}

func withTrait(traits []string, name string) []string {
	if slices.ContainsFunc(traits, func(seen string) bool { return sameTrait(seen, name) }) {
		return traits
	}
	return append(traits, name)
}

func traitKey(name string) string { return token.ToLowerASCII(lexer.TrimLeadingSeparator(name)) }

func appendTraitKey(dst []byte, name string) []byte {
	return token.AppendLowerASCII(dst, lexer.TrimLeadingSeparator(name))
}

func sameTrait(x, y string) bool {
	return token.EqualFoldASCII(lexer.TrimLeadingSeparator(x), lexer.TrimLeadingSeparator(y))
}

func (c *declarations) traitAliases() []string {
	if c.aliasedTraits == nil {
		c.aliasedTraits = []string{}
		for alias := range c.aliases {
			if len(c.traitUses[alias]) > 0 {
				c.aliasedTraits = append(c.aliasedTraits, alias)
			}
		}
		slices.Sort(c.aliasedTraits)
	}
	return c.aliasedTraits
}

func (c *declarations) indexTraitUses(key string, old, now *File) {
	for _, f := range [...]*File{old, now} {
		if f == nil {
			continue
		}
		for k := range f.Classes() {
			for used := range k.Traits() {
				t := traitKey(used)
				c.aliasedTraits = nil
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
