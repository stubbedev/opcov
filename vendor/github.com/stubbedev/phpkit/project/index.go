package project

import (
	"cmp"
	"hash/maphash"
	"iter"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// Index has what the files of a project declare, by name.
type Index struct {
	version      token.Version
	autoload     *composer.Autoload
	loadOrder    map[string]int
	loadFirst    []string
	ids          map[string]fileID
	files        []indexed
	unused       []fileID
	decls        declarations
	declared     sync.Once
	builtins     func() *symbols.Table
	includePaths []string
	projectDirs  []string
	graph        *links
	graphLock    sync.Mutex
	supply       supplies
}

const (
	builtinsFile fileID = 0
	anywhere            = token.TextNone
)

type declarations struct {
	classes   declared[symbols.ClassSymbol]
	aliases   declared[symbols.AliasSymbol]
	functions declared[symbols.FunctionSymbol]
	constants declared[symbols.ConstantSymbol]
}

// New makes an empty index over the symbols of PHP itself.
func New(autoload *composer.Autoload, version token.Version) *Index {
	return newIndex(autoload, version, func() *symbols.Table { return builtins.Table(version) })
}

// NewWithBuiltins makes an index on a symbol table of the builtins that a caller
// kept from an earlier process, for the version of PHP that table is of.
func NewWithBuiltins(autoload *composer.Autoload, table *symbols.Table) *Index {
	return newIndex(autoload, table.Version(), func() *symbols.Table { return table })
}

func newIndex(autoload *composer.Autoload, version token.Version, builtin func() *symbols.Table) *Index {
	seed := maphash.MakeSeed()
	x := &Index{
		version:   version,
		builtins:  builtin,
		autoload:  autoload,
		loadOrder: map[string]int{},
		ids:       map[string]fileID{},
		files:     []indexed{builtinsFile: {path: builtins.Path}},
		decls: declarations{
			classes:   newDeclared(names.Class, seed, (*symbols.Table).NumClasses, (*symbols.Table).ClassAt),
			aliases:   newDeclared(names.Class, seed, (*symbols.Table).NumAliases, (*symbols.Table).AliasAt),
			functions: newDeclared(names.Function, seed, (*symbols.Table).NumFunctions, (*symbols.Table).FunctionAt),
			constants: newDeclared(names.Constant, seed, (*symbols.Table).NumConstants, (*symbols.Table).ConstantAt),
		},
	}
	if autoload != nil {
		x.includePaths = autoload.IncludePaths()
		x.projectDirs = []string{autoload.Dir()}
		for i, path := range autoload.Files() {
			if _, ok := x.loadOrder[hostfs.Key(path)]; !ok {
				x.loadOrder[hostfs.Key(path)] = i
			}
		}
	}
	return x
}

type indexed struct {
	path  string
	table *symbols.Table
}

// Set puts the symbols of a file in place of those it had.
func (x *Index) Set(path string, t *symbols.Table) {
	x.Remove(path)
	id := fileID(len(x.files))
	if n := len(x.unused); n > 0 {
		id, x.unused = x.unused[n-1], x.unused[:n-1]
		x.files[id] = indexed{path, t}
	} else {
		x.files = append(x.files, indexed{path, t})
	}
	x.ids[hostfs.Key(path)] = id
	x.declare(id)
	x.graph = nil
	x.forgetSupplied()
}

func (x *Index) indexed(path string) (indexed, bool) {
	id, ok := x.ids[hostfs.Key(path)]
	if !ok {
		id, ok = x.ids[hostfs.Key(x.Physical(path))]
	}
	if !ok {
		return indexed{}, false
	}
	return x.files[id], true
}

// Physical gives the path under which a file is to be set, for one that may lead through the
// symbolic links of the project.
func (x *Index) Physical(path string) string { return physical(x.autoload, path) }

func (x *Index) declare(id fileID) {
	d := &x.decls
	d.classes.addAll(x.files, id)
	d.aliases.addAll(x.files, id)
	d.functions.addAll(x.files, id)
	d.constants.addAll(x.files, id)
}

func (x *Index) declarations() *declarations {
	x.declared.Do(func() {
		x.files[builtinsFile].table = x.builtins()
		x.declare(builtinsFile)
	})
	return &x.decls
}

// Remove takes the symbols of a file out.
func (x *Index) Remove(path string) {
	key := hostfs.Key(path)
	id, ok := x.ids[key]
	if !ok {
		return
	}
	delete(x.ids, key)
	d := &x.decls
	d.classes.removeAll(x.files, id)
	d.aliases.removeAll(x.files, id)
	d.functions.removeAll(x.files, id)
	d.constants.removeAll(x.files, id)
	x.files[id] = indexed{}
	x.unused = append(x.unused, id)
	x.graph = nil
	x.forgetSupplied()
}

// SetLoadOrder names the files that run before all others, which decides between two
// declarations of a name.
func (x *Index) SetLoadOrder(files []string) {
	x.loadFirst = slices.Clone(files)
	x.graph = nil
}

// Table gives the symbols of a file, also of one that SupplyClasses made.
func (x *Index) Table(path string) (*symbols.Table, bool) {
	if f, ok := x.indexed(path); ok {
		return f.table, true
	}
	r, ok := x.suppliedAt(path)
	if !ok {
		return nil, false
	}
	return r.table, true
}

// Len gives how many files the index has.
func (x *Index) Len() int { return len(x.ids) }

// AutoloadFile gives the file of the index in which Composer looks for a class.
func (x *Index) AutoloadFile(class string) (string, bool) {
	if x.autoload == nil {
		return token.TextNone, false
	}
	for candidate := range x.autoload.Candidates(lexer.TrimLeadingSeparator(class)) {
		if f, ok := x.indexed(candidate); ok {
			return f.path, true
		}
	}
	return token.TextNone, false
}

func notAutoloaded() (string, bool) { return token.TextNone, false }

func alwaysRuns[S any](S) bool { return true }

type flagged interface{ Flags() symbols.Flags }

func unguarded[S flagged](s S) bool { return s.Flags()&symbols.Guarded == 0 }

type located interface{ Span() ast.Span }

type policy[S located] struct {
	autoloaded func() (string, bool)
	runsIn     func(S) bool
	undecided  func([]Decl[S]) (Decl[S], bool)
}

var (
	aliasPolicy         = policy[symbols.AliasSymbol]{notAutoloaded, alwaysRuns[symbols.AliasSymbol], lastPath[symbols.AliasSymbol]}
	functionPolicy      = policy[symbols.FunctionSymbol]{notAutoloaded, unguarded[symbols.FunctionSymbol], lastUnguarded[symbols.FunctionSymbol]}
	constantPolicy      = policy[symbols.ConstantSymbol]{notAutoloaded, unguarded[symbols.ConstantSymbol], lastUnguarded[symbols.ConstantSymbol]}
	constantValuePolicy = policy[symbols.ConstantSymbol]{notAutoloaded, unguarded[symbols.ConstantSymbol], onlyUnguarded[symbols.ConstantSymbol]}
)

func lastPath[S any](decls []Decl[S]) (Decl[S], bool) {
	return slices.MaxFunc(decls, func(a, b Decl[S]) int { return strings.Compare(a.Path, b.Path) }), true
}

func lastUnguarded[S flagged](decls []Decl[S]) (Decl[S], bool) {
	guards := func(d Decl[S]) symbols.Flags { return d.Symbol.Flags() & symbols.Guarded }
	return slices.MaxFunc(decls, func(a, b Decl[S]) int {
		return cmp.Or(cmp.Compare(guards(b), guards(a)), strings.Compare(a.Path, b.Path))
	}), true
}

type precedence struct {
	loadOrder map[string]int
	execution execution
}

func (x *Index) precedence() precedence { return precedence{x.loadOrder, x} }

func earliest[S any](decls []Decl[S], rank func(Decl[S]) (uint32, bool)) (Decl[S], bool) {
	first, at := -1, uint32(0)
	for i, d := range decls {
		if r, ok := rank(d); ok && (first < 0 || r < at) {
			first, at = i, r
		}
	}
	if first < 0 {
		return Decl[S]{}, false
	}
	return decls[first], true
}

func onlyUnguarded[S flagged](decls []Decl[S]) (Decl[S], bool) {
	found := -1
	for i, d := range decls {
		if !unguarded(d.Symbol) {
			continue
		}
		if found >= 0 {
			return Decl[S]{}, false
		}
		found = i
	}
	if found < 0 {
		return Decl[S]{}, false
	}
	return decls[found], true
}

func choose[S located](decls []Decl[S], from string, p policy[S], order precedence) (Decl[S], bool) {
	if i := slices.IndexFunc(decls, func(d Decl[S]) bool { return d.Path == from && p.runsIn(d.Symbol) }); i >= 0 {
		return decls[i], true
	}
	if file, ok := p.autoloaded(); ok {
		if i := slices.IndexFunc(decls, func(d Decl[S]) bool { return d.Path == file }); i >= 0 {
			return decls[i], true
		}
	}
	if d, ok := earliest(decls, func(d Decl[S]) (uint32, bool) {
		o, ok := order.loadOrder[hostfs.Key(d.Path)]
		return uint32(o), ok
	}); ok {
		return d, true
	}
	if executed := order.execution.executionOrder(); executed != nil {
		if d, ok := earliest(decls, func(d Decl[S]) (uint32, bool) { return executed.rank(d.Path, d.Symbol.Span().Start) }); ok {
			return d, true
		}
	}
	return p.undecided(decls)
}

// Classes gives every declaration of a class.
func (x *Index) Classes(name string) []Decl[symbols.ClassSymbol] {
	name = lexer.TrimLeadingSeparator(name)
	if decls := x.declarations().classes.matches(x.files, name); len(decls) > 0 {
		return decls
	}
	if d, ok := x.supplied(name); ok {
		return []Decl[symbols.ClassSymbol]{d}
	}
	return nil
}

// Class gives the declaration of a class that PHP would load.
func (x *Index) Class(name string) (Decl[symbols.ClassSymbol], bool) {
	return x.class(lexer.TrimLeadingSeparator(name), nil)
}

func (x *Index) class(name string, seen map[string]bool) (Decl[symbols.ClassSymbol], bool) {
	autoloaded := func() (string, bool) { return x.AutoloadFile(name) }
	if d, ok := chosen(&x.declarations().classes, x.files, name, anywhere, policy[symbols.ClassSymbol]{autoloaded, alwaysRuns[symbols.ClassSymbol], lastPath[symbols.ClassSymbol]}, x.precedence()); ok {
		return d, true
	}
	if d, ok := x.aliased(name, seen); ok {
		return d, true
	}
	return x.supplied(name)
}

func (x *Index) aliased(name string, seen map[string]bool) (Decl[symbols.ClassSymbol], bool) {
	alias, ok := chosen(&x.declarations().aliases, x.files, name, anywhere, aliasPolicy, x.precedence())
	if !ok {
		return Decl[symbols.ClassSymbol]{}, false
	}
	key := names.Key(names.Class, name)
	if seen[key] {
		return Decl[symbols.ClassSymbol]{}, false
	}
	if seen == nil {
		seen = map[string]bool{}
	}
	seen[key] = true
	return x.class(alias.Symbol.Original(), seen)
}

// Aliases gives the calls of class_alias() that make a name.
func (x *Index) Aliases(name string) []Decl[symbols.AliasSymbol] {
	return x.declarations().aliases.matches(x.files, lexer.TrimLeadingSeparator(name))
}

// FindsClass tells whether PHP certainly finds a class that the project has by a name in the case it
// is written in: one that is declared so, as a class or by class_alias(), or that the files
// declare which run before all others.
func (x *Index) FindsClass(name string) bool {
	name = lexer.TrimLeadingSeparator(name)
	return slices.ContainsFunc(x.Classes(name), func(d Decl[symbols.ClassSymbol]) bool {
		_, first := x.loadOrder[hostfs.Key(d.Path)]
		return d.Symbol.Name() == name || first && unguarded(d.Symbol)
	}) || slices.ContainsFunc(x.Aliases(name), func(d Decl[symbols.AliasSymbol]) bool { return d.Symbol.Name() == name })
}

// OnlyClass tells whether a class has one declaration, and no more.
func (x *Index) OnlyClass(name string) bool {
	name = lexer.TrimLeadingSeparator(name)
	d := x.declarations().classes
	if _, _, declared := d.matching(x.files, d.heads[d.hash(name)], name); declared {
		return d.once(x.files, name)
	}
	_, supplied := x.supplied(name)
	return supplied
}

// OnlyFunction is OnlyClass for a function.
func (x *Index) OnlyFunction(name string) bool {
	return x.declarations().functions.once(x.files, lexer.TrimLeadingSeparator(name))
}

// Functions gives every declaration of a function.
func (x *Index) Functions(name string) []Decl[symbols.FunctionSymbol] {
	return x.declarations().functions.matches(x.files, lexer.TrimLeadingSeparator(name))
}

// Function gives the declaration of a function that is used where several are.
func (x *Index) Function(name string) (Decl[symbols.FunctionSymbol], bool) {
	return x.FunctionFrom(anywhere, name)
}

// FunctionFrom gives the declaration that a call in file reaches: one in the same file goes
// first.
func (x *Index) FunctionFrom(file, name string) (Decl[symbols.FunctionSymbol], bool) {
	return chosen(&x.declarations().functions, x.files, lexer.TrimLeadingSeparator(name), file, functionPolicy, x.precedence())
}

// Constants gives every definition of a constant.
func (x *Index) Constants(name string) []Decl[symbols.ConstantSymbol] {
	return x.declarations().constants.matches(x.files, lexer.TrimLeadingSeparator(name))
}

// ConstantNames gives the names of all constants that the files define.
func (x *Index) ConstantNames() iter.Seq[string] {
	return func(yield func(string) bool) {
		x.declarations()
		for _, f := range x.files {
			if f.table == nil {
				continue
			}
			for k := range f.table.Constants() {
				if !yield(k.Name()) {
					return
				}
			}
		}
	}
}

// Constant gives the definition of a constant that is used where several are.
func (x *Index) Constant(name string) (Decl[symbols.ConstantSymbol], bool) {
	return x.ConstantFrom(anywhere, name)
}

// ConstantFrom gives the definition that a use in file reaches: one in the same file goes
// first.
func (x *Index) ConstantFrom(file, name string) (Decl[symbols.ConstantSymbol], bool) {
	return chosen(&x.declarations().constants, x.files, lexer.TrimLeadingSeparator(name), file, constantPolicy, x.precedence())
}
