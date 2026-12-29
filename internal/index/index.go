package index

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/laravel"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/plugins"
	application "github.com/stubbedev/phpkit/plugins/laravel"
	"github.com/stubbedev/phpkit/project"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/blade"
	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/mapped"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/views"
)

const (
	Version = token.Latest

	errRead      = "cannot read %s: %w"
	errAliases   = "cannot discover the Laravel aliases of %s: %w"
	errPackages  = "cannot read the installed packages of %s: %w"
	errInstalled = "cannot locate the Laravel installation of %s: %w"
	errParse     = "cannot parse %s: %w"
	errProviders = "cannot discover the Laravel providers of %s: %w"
	errRuntime   = "cannot discover the Laravel runtime of %s: %w"
)

type Source struct {
	Path          string
	Abs           string
	Src           string
	Scan          *codex.File
	References    []string
	includes      []string
	parsed        scripts.Parsed
	hooks         func() views.Hooks
	bodies        func() modelBodies
	writesStatics func() bool
	literals      func() []string
	users         atomic.Int32
	tree          atomic.Pointer[ast.File]
}

type Stats struct {
	Scanned int `json:"scanned"`
	Sources int `json:"sources"`
	Models  int `json:"models"`
	Facades int `json:"facades"`
}

type Index struct {
	project    *Project
	builtin    builtin
	symbols    *project.Index
	codebase   *codex.Codebase
	files      []scanned
	sources    []*Source
	providing  []*Source
	positions  map[string]int
	scanned    int
	read       map[string]bool
	hierarchy  *Hierarchy
	unfollowed []scripts.Unfollowed
	loaded     []scripts.Loaded
	scriptDirs []string
	providers  []scripts.Provider
	followed   []string
	configured scripts.Configuration
	layout     scripts.Application
	views      *views.Catalog
	untyped    []views.Untyped
	written    sync.Map
	statics    *staticState
	lookups    *lookups
	mapped     *mapped.File
}

type reach uint8

const (
	everything reach = iota
	provides
	declarations
)

func (r reach) parsed() bool { return r != declarations }

type visit struct {
	abs   string
	reach reach
}

type scanned struct {
	source   *Source
	table    *symbols.Table
	reach    reach
	findings *application.Findings
	cached   cachedFile
	fresh    bool
}

func Build(p *Project, scans *Scans) (*Index, error) {
	walked, err := reachable(p, scans)
	if err != nil {
		return nil, err
	}
	return assemble(p, scans, walked)
}

func BuildCached(p *Project, scans *Scans, save func(*Cache) error) (*Index, error) {
	walked, err := reachable(p, scans)
	if err != nil {
		return nil, err
	}
	next, changed, err := scans.previous.next(walked.files, walked.kept)
	if err != nil {
		return nil, err
	}
	x, err := assemble(p, scans, walked)
	if err != nil || !changed {
		return x, err
	}
	if err := save(next); err != nil {
		return nil, errors.Join(err, x.Close())
	}
	return x, nil
}

func discover(p *Project, packages []composer.Package, files []scanned, providers []scripts.Provider) (*application.App, error) {
	sources := make([]string, 0, len(files)+len(providers))
	findings := make(map[string]*application.Findings, len(files))
	held := heldFS{FS: p.FS(), texts: make(map[string]string, len(files))}
	for _, f := range files {
		if f.source.Abs == laravel.Path || f.findings == nil {
			continue
		}
		sources = append(sources, f.source.Abs)
		findings[f.source.Abs] = f.findings
		if f.reach.parsed() {
			held.texts[hostfs.Name(f.source.Abs)] = f.source.Src
		}
	}
	for _, provider := range providers {
		if abs, ok := p.ClassFile(provider.Class); ok && !slices.Contains(sources, abs) {
			sources = append(sources, abs)
		}
	}
	app, err := application.DiscoverHeld(
		plugins.Project{Host: composer.Host{FS: held, Environ: p.env}, Autoload: p.Autoload(), Packages: packages, Sources: sources, Version: Version},
		func(path string) (*application.Findings, bool) {
			found, ok := findings[path]
			return found, ok
		},
	)
	if err != nil {
		return nil, fmt.Errorf(errRuntime, p.Root(), err)
	}
	return app, nil
}

func DiscoveryCaches(p *Project) ([]string, error) {
	app, ok, err := scripts.ReadApplication(p)
	if err != nil || !ok {
		return nil, err
	}
	return app.DiscoveryCaches(p), nil
}

func assemble(p *Project, scans *Scans, walked walk) (*Index, error) {
	builtin, err := scans.builtin()
	if err != nil {
		return nil, err
	}
	files := walked.files
	for i := range files {
		files[i].cached = cachedFile{}
	}
	symbolsIndex := project.NewWithBuiltins(p.Autoload(), builtin.table)
	for _, f := range files {
		symbolsIndex.Set(f.source.Abs, f.table)
	}
	cb := codex.NewWithBuiltins(symbolsIndex, builtin.scan)
	x := &Index{mapped: scans.mapped.Share(), files: files, project: p, builtin: builtin, lookups: walked.lookups, symbols: symbolsIndex, codebase: cb, positions: map[string]int{}, scanned: len(files), read: make(map[string]bool, len(files)), hierarchy: newHierarchy(cb, files, walked.app), unfollowed: walked.unfollowed, loaded: walked.loaded, providers: walked.providers, followed: walked.followed, configured: walked.configured, layout: walked.layout, views: walked.views, untyped: walked.untyped}
	x.statics = x.newStaticState()
	x.scriptDirs = walked.directories
	for _, f := range files {
		cb.Set(f.source.Abs, f.source.Scan)
		x.read[hostfs.Key(f.source.Abs)] = true
		if f.reach == provides {
			x.providing = append(x.providing, f.source)
		}
		if f.reach != everything {
			continue
		}
		x.positions[f.source.Path] = len(x.sources)
		x.sources = append(x.sources, f.source)
		if walked.directories != nil && !p.Covers(f.source.Abs) {
			x.scriptDirs = append(x.scriptDirs, filepath.Dir(f.source.Abs))
		}
	}
	slices.Sort(x.scriptDirs)
	x.scriptDirs = slices.Compact(x.scriptDirs)
	return x, nil
}

type walk struct {
	files       []scanned
	unfollowed  []scripts.Unfollowed
	loaded      []scripts.Loaded
	directories []string
	providers   []scripts.Provider
	followed    []string
	configured  scripts.Configuration
	layout      scripts.Application
	app         *application.App
	lookups     *lookups
	views       *views.Catalog
	untyped     []views.Untyped
	kept        map[string]blade.Kept
}

type walker struct {
	p        *Project
	scans    *Scans
	seen     map[string]reach
	looked   map[string]bool
	round    []visit
	files    []scanned
	follower *scripts.Follower
	kept     map[string]blade.Kept
}

func (w *walker) claim(abs string, r reach) bool {
	key := hostfs.Key(abs)
	if prev, ok := w.seen[key]; ok && prev <= r {
		return false
	}
	w.seen[key] = r
	w.round = append(w.round, visit{abs, r})
	return true
}

func (w *walker) lookup(f scanned) {
	if f.reach == everything && w.follower != nil {
		for _, abs := range w.follower.Visit(f.source.Parsed()) {
			w.claim(abs, everything)
		}
	}
	for _, class := range f.source.References {
		if fold.Get(w.looked, class) {
			continue
		}
		w.looked[token.ToLowerASCII(class)] = true
		if abs, ok := w.p.ClassFile(class); ok {
			w.claim(abs, declarations)
		}
	}
	for _, abs := range f.source.includes {
		if w.p.IsFile(abs) {
			w.claim(abs, declarations)
		}
	}
}

func (w *walker) drain() error {
	for len(w.round) > 0 {
		visits := w.round
		w.round = nil
		parsed, err := each(len(visits), func(i int) (scanned, error) { return w.scans.read(w.p, visits[i]) })
		if err != nil {
			return err
		}
		for _, f := range parsed {
			w.files = append(w.files, f)
			w.lookup(f)
		}
	}
	return nil
}

func (w *walker) codebase() scripts.Codebase {
	var sources []scripts.Parsed
	for _, f := range w.files {
		if f.reach == everything {
			sources = append(sources, f.source.Parsed())
		}
	}
	return scripts.Codebase{Sources: sources, Declarers: w.declarers}
}

func (w *walker) declarers(methods map[string]bool) map[string]int {
	found := make([][]string, len(w.files))
	parallel.For(len(w.files), func(i int) {
		for class := range w.files[i].source.Scan.Classes() {
			for m := range class.Members(codex.Unnoted{}) {
				if m.Kind() != symbols.Method {
					continue
				}
				if fold.Get(methods, m.Name()) {
					found[i] = append(found[i], token.ToLowerASCII(m.Name()))
				}
			}
		}
	})
	declared := map[string]int{}
	for _, name := range slices.Concat(found...) {
		declared[name]++
	}
	return declared
}

func (w *walker) settle() error {
	for {
		claimed := false
		for _, abs := range w.follower.Settle(w.codebase()) {
			claimed = w.claim(abs, everything) || claimed
		}
		if !claimed {
			return nil
		}
		if err := w.drain(); err != nil {
			return err
		}
	}
}

func (w *walker) facadeRoots(app *application.App) error {
	for _, facade := range app.Facades() {
		root, _ := app.FacadeRootNamed(facade)
		if abs, ok := w.p.ClassFile(root); ok {
			w.claim(abs, declarations)
		}
	}
	return w.drain()
}

func (w *walker) containerKeys(app *application.App) error {
	bound := make([][]string, len(w.files))
	parallel.For(len(w.files), func(i int) {
		if w.files[i].reach != everything {
			return
		}
		for _, key := range w.files[i].source.literals() {
			if concrete, ok := app.Concrete(key); ok {
				bound[i] = append(bound[i], concrete)
			}
		}
	})
	looked := map[string]bool{}
	for _, concrete := range slices.Concat(bound...) {
		if looked[concrete] {
			continue
		}
		looked[concrete] = true
		if abs, ok := w.p.ClassFile(concrete); ok {
			w.claim(abs, declarations)
		}
	}
	return w.drain()
}

func (s *Source) readLiterals() []string {
	var found []string
	for id := range s.Tree().NumNodes() {
		literal, ok := ast.As[ast.Literal](s.Tree().Node(ast.NodeID(id)))
		if !ok {
			continue
		}
		if text, ok := ast.StringValue(literal.Expr(), s.Src); ok && !strings.Contains(text, token.TextNamespaceSeparator) {
			found = append(found, text)
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}

func (w *walker) running() []scanned {
	if w.follower == nil {
		return w.files
	}
	parents := map[string]string{}
	for _, f := range w.files {
		for class := range f.source.Scan.Classes() {
			parents[strings.ToLower(class.Name())] = strings.ToLower(class.Parent())
		}
	}
	provider := strings.ToLower(scripts.ServiceProvider)
	idle := func(class codex.ClassLike) bool {
		if w.follower.Runs(class.Name()) {
			return false
		}
		seen := map[string]bool{}
		for at := parents[strings.ToLower(class.Name())]; at != "" && !seen[at]; at = parents[at] {
			if at == provider {
				return true
			}
			seen[at] = true
		}
		return false
	}
	return slices.DeleteFunc(slices.Clone(w.files), func(f scanned) bool {
		if f.reach == provides {
			return true
		}
		for class := range f.source.Scan.Classes() {
			if idle(class) {
				return true
			}
		}
		return false
	})
}

func reachable(live *Project, scans *Scans) (walk, error) {
	p := live.on(scans.snapshot)
	w := &walker{p: p, scans: scans, seen: map[string]reach{}, looked: map[string]bool{}}
	for _, abs := range p.SourceFiles() {
		w.claim(abs, everything)
	}
	for _, abs := range p.Autoload().Files() {
		w.claim(abs, declarations)
	}
	packages, err := composer.Installed(p.FS(), p.Autoload().VendorDir())
	if err != nil {
		return walk{}, fmt.Errorf(errPackages, p.Root(), err)
	}
	from := laravel.Project{FS: p.FS(), Autoload: p.Autoload(), Env: p.Env, Packages: packages}
	installed, err := installation(from)
	if err != nil {
		return walk{}, fmt.Errorf(errInstalled, p.Root(), err)
	}
	follower, scriptFiles, err := follow(p, from, installed)
	if err != nil {
		return walk{}, err
	}
	w.follower = follower
	for _, abs := range scriptFiles {
		w.claim(abs, everything)
	}
	if follower != nil {
		for _, abs := range follower.ProviderDeclarations() {
			w.claim(abs, provides)
		}
	}
	if installed != nil {
		aliased, err := aliases(p, installed)
		if err != nil {
			return walk{}, err
		}
		w.files = append(w.files, aliased)
		w.lookup(aliased)
	}
	if err := w.drain(); err != nil {
		return walk{}, err
	}
	var unfollowed []scripts.Unfollowed
	var loaded []scripts.Loaded
	var directories, followed []string
	var providers []scripts.Provider
	var configured scripts.Configuration
	layout := scripts.Conventional(p.Root())
	catalog, untyped := &views.Catalog{}, []views.Untyped(nil)
	if follower != nil {
		if err := w.settle(); err != nil {
			return walk{}, err
		}
		unfollowed, loaded, directories = follower.Unfollowed(w.codebase()), follower.Loaded(), follower.Directories()
		providers, followed, configured, layout = follower.Providers(), follower.ProviderFiles(), follower.Configuration(), follower.Application()
		if catalog, untyped, err = w.templates(follower, providers); err != nil {
			return walk{}, err
		}
	}
	var app *application.App
	if installed != nil {
		if app, err = discover(p, packages, w.running(), providers); err != nil {
			return walk{}, err
		}
		if err := w.facadeRoots(app); err != nil {
			return walk{}, err
		}
		if err := w.containerKeys(app); err != nil {
			return walk{}, err
		}
	}
	slices.SortFunc(w.files, func(a, b scanned) int {
		return cmp.Or(cmp.Compare(a.source.Abs, b.source.Abs), cmp.Compare(a.reach, b.reach))
	})
	w.files = slices.CompactFunc(w.files, func(a, b scanned) bool { return a.source.Abs == b.source.Abs })
	return walk{files: w.files, lookups: p.lookups, unfollowed: unfollowed, loaded: loaded, directories: directories, providers: providers, followed: followed, configured: configured, layout: layout, app: app, views: catalog, untyped: untyped, kept: w.kept}, nil
}

func installation(from laravel.Project) (*laravel.Installation, error) {
	installed, err := from.Installation()
	if errors.Is(err, laravel.ErrNotLaravel) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &installed, nil
}

func follow(p *Project, from laravel.Project, installed *laravel.Installation) (*scripts.Follower, []string, error) {
	app, ok, err := scripts.ReadApplication(p)
	if err != nil || !ok {
		return nil, nil, err
	}
	discovered, err := from.Providers()
	if err != nil {
		return nil, nil, fmt.Errorf(errProviders, p.Root(), err)
	}
	known := scripts.Packages{Discovered: discovered}
	if installed != nil {
		known.Defaults, err = installed.DefaultProviders()
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, nil, fmt.Errorf(errProviders, p.Root(), err)
		}
		known.FrameworkConfig = filepath.Dir(installed.ConfigPaths(scripts.AppConfig)[1])
	}
	return scripts.Follow(p, app, known)
}

func (s *Source) hold(src string, syntax func() scripts.Syntax) {
	s.Src = src
	s.parsed = scripts.NewParsed(s.Abs, src, func() scripts.Syntax {
		held := syntax()
		s.tree.Store(held.Tree)
		return held
	})
	s.hooks = sync.OnceValue(func() views.Hooks { return views.Collect(s.Tree(), src, s.Names()) })
	s.bodies = sync.OnceValue(func() modelBodies { return readModelBodies(s) })
	s.literals = sync.OnceValue(s.readLiterals)
	s.writesStatics = sync.OnceValue(s.mayWriteStatics)
}

func (s *Source) Tree() *ast.File { return s.parsed.Tree() }

func (s *Source) Names() *names.Table { return s.parsed.Names() }

func (s *Source) prepare() {
	s.parsed.Inclusions()
	s.hooks()
	s.bodies()
}

// collected is what the index reads from the bodies of a source.
type collected struct {
	inclusions scripts.Inclusions
	hooks      views.Hooks
	bodies     modelBodies
	literals   []string
	statics    bool
	sites      []scripts.CallSites
}

func (s *Source) collected() *collected {
	sites, _ := s.parsed.CallSites()
	return &collected{inclusions: s.parsed.Inclusions(), hooks: s.hooks(), bodies: s.bodies(), literals: s.literals(), statics: s.writesStatics(), sites: sites}
}

func (s *Source) recollect(known *collected) {
	s.parsed = s.parsed.Knowing(known.inclusions, known.sites)
	s.hooks = func() views.Hooks { return known.hooks }
	s.bodies = func() modelBodies { return known.bodies }
	s.literals = func() []string { return known.literals }
	s.writesStatics = func() bool { return known.statics }
}

func (s *Source) Parsed() scripts.Parsed { return s.parsed }

func (s *Source) Lowered() string { return s.parsed.Lowered() }

func aliases(p *Project, installed *laravel.Installation) (scanned, error) {
	found, err := installed.Aliases()
	if err != nil {
		return scanned{}, fmt.Errorf(errAliases, p.Root(), err)
	}
	f, err := parse(laravel.Path, laravel.Path, found.Source(), declarations)
	if err != nil {
		return scanned{}, err
	}
	f.source.References = slices.Sorted(maps.Values(found))
	return f, nil
}

func scan(p *Project, v visit) (scanned, error) {
	src, err := p.source(v.abs)
	if err != nil {
		return scanned{}, err
	}
	return parse(p.Relative(v.abs), v.abs, src, v.reach)
}

func parse(path, abs, src string, r reach) (scanned, error) {
	v := visit{abs: abs, reach: r}
	tree, err := parser.Parse(src, Version)
	if err != nil {
		return scanned{}, fmt.Errorf(errParse, v.abs, err)
	}
	resolved := names.Resolve(tree, src)
	table := symbols.Build(tree, src, resolved)
	source := &Source{
		Path:       path,
		Abs:        v.abs,
		Scan:       codex.Scan(v.abs, tree, src, resolved, table),
		References: referencedClasses(tree, src, resolved, v.reach),
		includes:   included(abs, table),
	}
	f := scanned{source: source, table: table, reach: v.reach}
	if application.Reads([]byte(src)) {
		f.findings = application.Find(phpfile.New(v.abs, src, tree, resolved), Version)
	}
	if v.reach.parsed() {
		source.tree.Store(tree)
		source.hold(src, func() scripts.Syntax { return scripts.Syntax{Tree: tree, Names: resolved} })
		return f, nil
	}
	if err := tree.Close(); err != nil {
		return scanned{}, fmt.Errorf(errParse, v.abs, err)
	}
	return f, nil
}

func included(abs string, table *symbols.Table) []string {
	var paths []string
	for include := range table.Includes() {
		if include.Base() == symbols.FromFile {
			paths = append(paths, filepath.Join(filepath.Dir(abs), include.Path()))
		}
	}
	return paths
}

func referencedClasses(tree *ast.File, src string, resolved *names.Table, r reach) []string {
	var bodies []ast.Span
	if r == declarations {
		bodies = functionBodies(tree)
	}
	inBody := func(offset uint32) bool {
		i, found := slices.BinarySearchFunc(bodies, offset, func(body ast.Span, offset uint32) int {
			switch {
			case body.End <= offset:
				return -1
			case body.Start > offset:
				return 1
			}
			return 0
		})
		return found && i < len(bodies)
	}
	var found []string
	for id, name := range resolved.All() {
		if name.Symbol == names.Class && !inBody(tree.Node(id).Span().Start) {
			found = append(found, name.Name)
		}
	}
	phpdoc.Inspect(func(doc *phpdoc.Doc) {
		for comment := range tree.Docs() {
			if inBody(comment.Doc.Start) {
				continue
			}
			doc.Parse(src, comment.Doc)
			for name := range doc.Names() {
				found = append(found, resolved.Class(name.Span().Text(src), name.Span().Start))
			}
		}
	})
	slices.Sort(found)
	return slices.Compact(found)
}

func functionBodies(tree *ast.File) []ast.Span {
	var bodies []ast.Span
	ast.Walk(tree.Program(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindMethod:
			if body := ast.Narrow[ast.Method](n).Body(); !body.IsNil() {
				bodies = append(bodies, body.Span())
			}
			return false
		case ast.KindFunctionDecl:
			bodies = append(bodies, ast.Narrow[ast.FunctionDecl](n).Body().Span())
			return false
		}
		return true
	})
	return bodies
}

func (s *Source) Isolated(declaration ast.Span) string {
	isolated := []byte(s.Src)
	for _, body := range functionBodies(s.Tree()) {
		if body.Start < declaration.End && declaration.Start < body.End {
			continue
		}
		for at := body.Start + 1; at+1 < body.End; at++ {
			isolated[at] = ' '
		}
	}
	return string(isolated)
}

func (x *Index) Project() *Project { return x.project }

func (x *Index) Codebase() *codex.Codebase { return x.codebase }

func (x *Index) Hierarchy() *Hierarchy { return x.hierarchy }

func (x *Index) Application() (*application.App, bool) {
	return x.hierarchy.app, x.hierarchy.app != nil
}

func (x *Index) Sources() []*Source { return x.sources }

func (x *Index) ProviderSources() []*Source { return x.providing }

func (x *Index) parsedSources() []*Source { return slices.Concat(x.sources, x.providing) }

func (x *Index) Source(path string) (*Source, bool) {
	i, ok := x.Position(path)
	if !ok {
		return nil, false
	}
	return x.sources[i], true
}

func (x *Index) Position(path string) (int, bool) {
	i, ok := x.positions[path]
	return i, ok
}

func (x *Index) Stats() Stats {
	return Stats{
		Scanned: x.scanned,
		Sources: len(x.sources),
		Models:  len(x.hierarchy.Descendants(EloquentModel)),
		Facades: len(x.hierarchy.Facades()),
	}
}

func (x *Index) Unfollowed() []scripts.Unfollowed { return x.unfollowed }

func (x *Index) Loaded() []scripts.Loaded { return x.loaded }

func (x *Index) ScriptDirectories() []string { return x.scriptDirs }

func (x *Index) Configuration() scripts.Configuration { return x.configured }

func (x *Index) Layout() scripts.Application { return x.layout }

func (x *Index) Providers() []scripts.Provider { return x.providers }

func (x *Index) Views() *views.Catalog { return x.views }

func (x *Index) ViewsUntyped() []views.Untyped { return x.untyped }

func (x *Index) Close() error {
	parsed := x.parsedSources()
	errs := make([]error, len(parsed))
	for i, source := range parsed {
		errs[i] = source.release()
	}
	return errors.Join(append(errs, x.mapped.Close())...)
}

func Reparse(source *Source, src string) (*Source, error) {
	f, err := parse(source.Path, source.Abs, src, everything)
	if err != nil {
		return nil, err
	}
	return f.source, nil
}

func (s *Source) Candidates(name ast.Name, symbol names.Symbol) ([]string, bool) {
	resolved, ok := s.Names().Lookup(name.ID())
	if !ok || resolved.Symbol != symbol {
		return nil, false
	}
	if resolved.Fallback {
		return []string{resolved.Name, resolved.Global()}, true
	}
	return []string{resolved.Name}, true
}
