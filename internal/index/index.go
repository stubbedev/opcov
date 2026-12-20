package index

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/laravel"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/project"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/parallel"
)

const (
	Version = token.Latest

	errRead    = "cannot read %s: %w"
	errAliases = "cannot discover the Laravel aliases of %s: %w"
	errParse   = "cannot parse %s: %w"
)

type Source struct {
	Path       string
	Abs        string
	Src        string
	Tree       *ast.File
	Names      *names.Table
	Scan       *codex.File
	References []string
	includes   []string
}

type Stats struct {
	Scanned int
	Sources int
	Models  int
	Facades int
}

type Index struct {
	project   *Project
	symbols   *project.Index
	codebase  *codex.Codebase
	sources   []*Source
	positions map[string]int
	scanned   int
	read      map[string]bool
	hierarchy *Hierarchy
}

type reach uint8

const (
	everything reach = iota
	declarations
)

type visit struct {
	abs   string
	reach reach
}

type scanned struct {
	source *Source
	table  *symbols.Table
	reach  reach
	cached cachedFile
	fresh  bool
}

func Build(p *Project) (*Index, error) {
	files, err := reachable(p, nil)
	if err != nil {
		return nil, err
	}
	return assemble(p, files), nil
}

func BuildCached(p *Project, previous *Cache) (Cached, error) {
	files, err := reachable(p, previous)
	if err != nil {
		return Cached{}, err
	}
	next, changed := previous.next(files)
	return Cached{Index: assemble(p, files), Cache: next, Changed: changed}, nil
}

func assemble(p *Project, files []scanned) *Index {
	symbolsIndex := project.New(p.Autoload(), Version)
	for _, f := range files {
		symbolsIndex.Set(f.source.Abs, f.table)
	}
	cb := codex.New(symbolsIndex, Version)
	x := &Index{project: p, symbols: symbolsIndex, codebase: cb, positions: map[string]int{}, scanned: len(files), read: make(map[string]bool, len(files)), hierarchy: newHierarchy(cb, files)}
	for _, f := range files {
		cb.Set(f.source.Abs, f.source.Scan)
		x.read[hostfs.Key(f.source.Abs)] = true
		if f.reach == everything {
			x.positions[f.source.Path] = len(x.sources)
			x.sources = append(x.sources, f.source)
		}
	}
	return x
}

func reachable(p *Project, previous *Cache) ([]scanned, error) {
	seen := map[string]bool{}
	var round []visit
	claim := func(abs string, r reach) {
		if key := hostfs.Key(abs); !seen[key] {
			seen[key] = true
			round = append(round, visit{abs, r})
		}
	}
	for _, abs := range p.SourceFiles() {
		claim(abs, everything)
	}
	for _, abs := range p.Autoload().Files() {
		claim(abs, declarations)
	}
	looked := map[string]bool{}
	files, err := aliases(p)
	if err != nil {
		return nil, err
	}
	lookup := func(f scanned) {
		for _, class := range f.source.References {
			lower := strings.ToLower(class)
			if looked[lower] {
				continue
			}
			looked[lower] = true
			if abs, ok := p.ClassFile(class); ok {
				claim(abs, declarations)
			}
		}
		for _, abs := range f.source.includes {
			if p.exists(abs) {
				claim(abs, declarations)
			}
		}
	}
	for _, f := range files {
		lookup(f)
	}
	for len(round) > 0 {
		visits := round
		round = nil
		parsed := make([]scanned, len(visits))
		errs := make([]error, len(visits))
		parallel.For(len(visits), func(i int) { parsed[i], errs[i] = scan(p, visits[i], previous) })
		if err := errors.Join(errs...); err != nil {
			return nil, err
		}
		for _, f := range parsed {
			files = append(files, f)
			lookup(f)
		}
	}
	slices.SortFunc(files, func(a, b scanned) int { return cmp.Compare(a.source.Abs, b.source.Abs) })
	return files, nil
}

func aliases(p *Project) ([]scanned, error) {
	found, err := laravel.Discover(p.FS(), p.Autoload(), p.Env)
	if errors.Is(err, laravel.ErrNotLaravel) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf(errAliases, p.Root(), err)
	}
	f, err := parse(laravel.Path, laravel.Path, found.Source(), declarations)
	if err != nil {
		return nil, err
	}
	f.source.References = slices.Sorted(maps.Values(found))
	return []scanned{f}, nil
}

func scan(p *Project, v visit, previous *Cache) (scanned, error) {
	data, err := p.Read(v.abs)
	if err != nil {
		return scanned{}, fmt.Errorf(errRead, v.abs, err)
	}
	return previous.load(p.Relative(v.abs), v.abs, string(data), v.reach)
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
		Src:        src,
		Names:      resolved,
		Scan:       codex.Scan(v.abs, tree, src, resolved, table),
		References: referencedClasses(tree, src, resolved, v.reach),
		includes:   included(abs, table),
	}
	f := scanned{source: source, table: table, reach: v.reach}
	if v.reach == everything {
		source.Tree = tree
		return f, nil
	}
	source.Src = ""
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
	var doc phpdoc.Doc
	for comment := range tree.Docs() {
		if inBody(comment.Doc.Start) {
			continue
		}
		doc.Parse(src, comment.Doc)
		for name := range doc.Names() {
			found = append(found, resolved.Class(name.Span().Text(src), name.Span().Start))
		}
	}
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

func (x *Index) Project() *Project { return x.project }

func (x *Index) Codebase() *codex.Codebase { return x.codebase }

func (x *Index) Hierarchy() *Hierarchy { return x.hierarchy }

func (x *Index) Sources() []*Source { return x.sources }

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
		Facades: len(x.hierarchy.Descendants(facade)),
	}
}

func (x *Index) Close() error {
	errs := make([]error, len(x.sources))
	for i, source := range x.sources {
		errs[i] = source.Tree.Close()
	}
	return errors.Join(errs...)
}
