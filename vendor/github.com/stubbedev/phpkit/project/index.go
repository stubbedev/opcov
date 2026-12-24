package project

import (
	"hash/maphash"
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

const builtinsFile fileID = 0

type declarations struct {
	classes   declared[symbols.ClassSymbol]
	aliases   declared[symbols.AliasSymbol]
	functions declared[symbols.FunctionSymbol]
	constants declared[symbols.ConstantSymbol]
}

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
		return indexed{}, false
	}
	return x.files[id], true
}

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

func (x *Index) SetLoadOrder(files []string) {
	x.loadFirst = slices.Clone(files)
	x.graph = nil
}

func (x *Index) Table(path string) (*symbols.Table, bool) {
	if f, ok := x.indexed(path); ok {
		return f.table, true
	}
	c, ok := x.suppliedAt(path)
	return c.table, ok
}

func (x *Index) Len() int { return len(x.ids) }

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
	undecided  func([]Decl[S]) (Decl[S], bool)
}

var (
	aliasPolicy    = policy[symbols.AliasSymbol]{notAutoloaded, onlyWhere(alwaysRuns[symbols.AliasSymbol])}
	functionPolicy = policy[symbols.FunctionSymbol]{notAutoloaded, onlyWhere(unguarded[symbols.FunctionSymbol])}
	constantPolicy = policy[symbols.ConstantSymbol]{notAutoloaded, onlyWhere(unguarded[symbols.ConstantSymbol])}
)

func onlyWhere[S any](keep func(S) bool) func([]Decl[S]) (Decl[S], bool) {
	return func(decls []Decl[S]) (Decl[S], bool) { return only(decls, keep) }
}

func lastPath[S any](decls []Decl[S]) (Decl[S], bool) {
	return slices.MaxFunc(decls, func(a, b Decl[S]) int { return strings.Compare(a.Path, b.Path) }), true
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

func only[S any](decls []Decl[S], keep func(S) bool) (Decl[S], bool) {
	found := -1
	for i, d := range decls {
		if !keep(d.Symbol) {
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

func choose[S located](decls []Decl[S], p policy[S], order precedence) (Decl[S], bool) {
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

func (x *Index) Class(name string) (Decl[symbols.ClassSymbol], bool) {
	return x.class(lexer.TrimLeadingSeparator(name), nil)
}

func (x *Index) class(name string, seen map[string]bool) (Decl[symbols.ClassSymbol], bool) {
	autoloaded := func() (string, bool) { return x.AutoloadFile(name) }
	if d, ok := chosen(&x.declarations().classes, x.files, name, policy[symbols.ClassSymbol]{autoloaded, lastPath[symbols.ClassSymbol]}, x.precedence()); ok {
		return d, true
	}
	if d, ok := x.aliased(name, seen); ok {
		return d, true
	}
	return x.supplied(name)
}

func (x *Index) aliased(name string, seen map[string]bool) (Decl[symbols.ClassSymbol], bool) {
	alias, ok := chosen(&x.declarations().aliases, x.files, name, aliasPolicy, x.precedence())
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

func (x *Index) Aliases(name string) []Decl[symbols.AliasSymbol] {
	return x.declarations().aliases.matches(x.files, lexer.TrimLeadingSeparator(name))
}

func (x *Index) Functions(name string) []Decl[symbols.FunctionSymbol] {
	return x.declarations().functions.matches(x.files, lexer.TrimLeadingSeparator(name))
}

func (x *Index) Function(name string) (Decl[symbols.FunctionSymbol], bool) {
	return chosen(&x.declarations().functions, x.files, lexer.TrimLeadingSeparator(name), functionPolicy, x.precedence())
}

func (x *Index) Constants(name string) []Decl[symbols.ConstantSymbol] {
	return x.declarations().constants.matches(x.files, lexer.TrimLeadingSeparator(name))
}

func (x *Index) Constant(name string) (Decl[symbols.ConstantSymbol], bool) {
	return chosen(&x.declarations().constants, x.files, lexer.TrimLeadingSeparator(name), constantPolicy, x.precedence())
}
