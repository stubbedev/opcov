package laravel

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// Findings are what one file tells Discover. They follow from the path and the
// text of the file and the version of PHP, so a caller may keep them for as
// long as those stay the same.
type Findings struct {
	version     token.Version
	macros      []macro
	additions   []addition
	bindings    []foundBinding
	constructed []string
	contextuals []ContextualBinding
	accessors   []foundAccessor
	models      []foundModel
	attributes  []foundAttribute
	migrates    bool
	ownQuery    bool
	arena       *types.Arena
}

type foundBinding struct {
	abstract string
	bound    bound
	extends  bool
	replaces bool
}

type foundAccessor struct{ facade, accessor string }

type foundModel struct {
	class string
	model discovery.Model
}

type foundAttribute struct {
	member extension.Member
	read   accessor
}

// Held gives what Find found in the file at path, when the caller has it.
type Held func(path string) (*Findings, bool)

// Find reads one file for Discover.
func Find(f *phpfile.File, version token.Version) *Findings {
	found := &Findings{version: version}
	found.walk(f, f.Tree.Program().Node(), place{})
	if slices.ContainsFunc(found.bindings, foundBinding.unknown) {
		found.constructed = everyConstructed(f)
	}
	if addsByName(f) {
		found.additions = append(found.additions, addition{})
	}
	if found.arena != nil {
		found.arena.Freeze()
	}
	return found
}

func (found *Findings) types() *types.Arena {
	if found.arena == nil {
		found.arena = types.NewArena()
	}
	return found.arena
}

func (found *Findings) bind(abstract string, b bound) {
	b.concrete = strings.Clone(b.concrete)
	found.bindings = append(found.bindings, foundBinding{abstract: strings.Clone(abstract), bound: b})
}

// unknown tells that only the aliases of the container can name what the
// binding gives.
func (b foundBinding) unknown() bool {
	return !b.extends && !b.bound.named && b.bound.concrete == token.TextNone
}

func everyConstructed(f *phpfile.File) []string {
	var classes []string
	ast.Walk(f.Tree.Program().Node(), func(n ast.Node) bool {
		if n.Kind() == ast.KindNew {
			classes = append(classes, strings.Clone(constructed(f, ast.Narrow[ast.Expr](n))))
		}
		return true
	})
	slices.Sort(classes)
	return slices.Compact(classes)
}

// add takes in what a file told. Later declarations win.
func (app *App) add(found *Findings) {
	app.macros = append(app.macros, found.macros...)
	app.additions = append(app.additions, found.additions...)
	app.ownQuery = app.ownQuery || found.ownQuery
	app.contextuals = append(app.contextuals, found.contextuals...)
	for _, b := range found.bindings {
		app.bindFound(b, found.constructed)
	}
	for _, a := range found.accessors {
		app.accessors[a.facade] = a.accessor
	}
	for _, m := range found.models {
		app.models[m.class] = m.model
	}
	for _, a := range found.attributes {
		app.attributes[a.member] = a.read
	}
}

func (app *App) bindFound(b foundBinding, constructed []string) {
	aliased := app.bindings[b.abstract]
	switch {
	case b.extends:
		app.extended[b.abstract] = true
		if b.replaces {
			app.bind(b.abstract, bound{shared: app.bound[b.abstract].shared})
		}
		return
	case b.unknown() && len(aliased) > 0:
		b.bound.concrete = aliased[0]
		b.bound.settled = slices.ContainsFunc(constructed, func(class string) bool { return strings.EqualFold(class, aliased[0]) })
	}
	app.bind(b.abstract, b.bound)
}

// scan takes the findings of every source in order, reading the files whose
// findings are not held. Where the migrations of a file are depends on the
// environment, so a file that registers some is always read.
func (app *App) scan(reader *hostfs.Reader, sources []string, held Held) error {
	findings := make(map[string]*Findings, len(sources))
	read := make([]string, 0, len(sources))
	for _, path := range sources {
		found, ok := held(path)
		if ok {
			findings[path] = found
		}
		if !ok || found.migrates && !app.loading.packaged(path) {
			read = append(read, path)
		}
	}
	err := phpfile.Scan(reader, read, Reads, func(f *phpfile.File) {
		found, ok := findings[f.Name]
		if !ok {
			found = Find(f, app.version)
			findings[f.Name] = found
		}
		if found.migrates && !app.loading.packaged(f.Name) {
			app.loading.scan(f)
		}
	})
	if err != nil {
		return err
	}
	for _, path := range sources {
		found, ok := findings[path]
		if !ok {
			continue
		}
		if found.version != app.version {
			return fmt.Errorf(errFindingsVersion, path, found.version, app.version)
		}
		app.add(found)
	}
	return nil
}
