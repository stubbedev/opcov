package scripts

import (
	"cmp"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/parallel"
)

type deferral uint8

const (
	byProvider deferral = iota
	byAbstractClass
)

type pendingLoad struct {
	includer  string
	inclusion inclusion
	late      string
}

type deferredLoad struct {
	includer  string
	inclusion inclusion
	deferral  deferral
}

type provided struct {
	file       string
	late       string
	inclusions []inclusion
}

type Codebase struct {
	Sources   []Parsed
	Declarers func(methods map[string]bool) map[string]int
}

type resolution struct {
	matched    bool
	files      []string
	unresolved []Unfollowed
}

type Loaded struct {
	Includer string
	Line     int
	Files    []string
}

type loadSite struct {
	includer string
	line     int
}

type Follower struct {
	files      Files
	app        Application
	resolver   *resolver
	pending    []pendingLoad
	deferred   []deferredLoad
	provided   []provided
	unfollowed map[Unfollowed]bool
	loaded     map[loadSite][]string
	registered []Provider
	followed   []string
	declaring  []string
	running    map[string]bool
	configured Configuration
	views      []ViewPath
}

type ViewPath struct {
	Registration Registration
	Namespace    string
	Directory    string
}

func Follow(files Files, app Application, packages Packages) (*Follower, []string, error) {
	configured, err := loadConfiguration(files, app, packages.FrameworkConfig)
	if err != nil {
		return nil, nil, err
	}
	f := &Follower{files: files, app: app, configured: configured, resolver: newResolver(files, app), unfollowed: map[Unfollowed]bool{}, loaded: map[loadSite][]string{}}
	for _, line := range app.unresolved {
		f.unfollowed[Unfollowed{Path: BootstrapScript, Line: line, Cause: UnevaluatedApplicationPath}] = true
	}
	registering, err := registerProviders(files, app, f.resolver, packages)
	if err != nil {
		return nil, nil, err
	}
	for u := range registering.unevaluated {
		u.Path = f.relative(u.Path)
		f.unfollowed[u] = true
	}
	f.registered = registering.found
	f.followed = slices.Sorted(maps.Keys(registering.files))
	f.run(registering.found, packages.Defaults)
	if err := f.provide(registering.found); err != nil {
		return nil, nil, err
	}
	loaded := app.scripts(files, f.resolver)
	for _, p := range f.provided {
		loaded = append(loaded, f.include(p.file, p.inclusions, p.late)...)
	}
	return f, loaded, nil
}

func (f *Follower) Providers() []Provider { return f.registered }

func (f *Follower) Configuration() Configuration { return f.configured }

func (f *Follower) ProviderFiles() []string { return f.followed }

func (f *Follower) ProviderDeclarations() []string { return f.declaring }

func (f *Follower) Runs(provider string) bool { return f.running[classKey(provider)] }

func (f *Follower) run(registered []Provider, defaults []string) {
	f.running = map[string]bool{}
	declaring := map[string]bool{}
	for _, provider := range registered {
		for class := range f.resolver.inherited(provider.Class) {
			f.running[classKey(class.name())] = true
			declaring[class.path] = true
		}
	}
	for _, provider := range defaults {
		if class, ok := f.resolver.class(provider); ok {
			declaring[class.path] = true
		}
	}
	f.declaring = slices.Sorted(maps.Keys(declaring))
}

func (f *Follower) Directories() []string {
	return []string{f.app.config, f.app.bootstrap, f.app.migrations()}
}

func (f *Follower) relative(abs string) string {
	relative, err := filepath.Rel(f.files.Root(), abs)
	if err != nil {
		return filepath.ToSlash(abs)
	}
	return filepath.ToSlash(relative)
}

func (f *Follower) report(includer string, line int) {
	f.unfollowed[Unfollowed{Path: f.relative(includer), Line: line, Cause: UnevaluatedLoad}] = true
}

func sameClass(left, right string) bool {
	return classKey(left) == classKey(right)
}

func (f *Follower) isProvider(class string) bool {
	return slices.ContainsFunc(f.resolver.lineage(class), func(s shape) bool { return sameClass(s.name, ServiceProvider) })
}

func (f *Follower) provide(registered []Provider) error {
	for _, provider := range registered {
		lineage := f.resolver.lineage(provider.Class)
		if !slices.ContainsFunc(lineage, func(s shape) bool { return sameClass(s.name, ServiceProvider) }) {
			continue
		}
		for position, s := range lineage {
			if IsFramework(s.name) {
				break
			}
			p, err := Parse(f.files, s.path)
			if err != nil {
				return err
			}
			loads := p.inclusions()
			if err := p.Tree().Close(); err != nil {
				return err
			}
			below := lineage[:position]
			var inclusions []inclusion
			for _, i := range loads {
				declaredHere := i.enclosing != nil && sameClass(i.enclosing.name, s.name)
				runs := i.within == token.TextNone || !slices.ContainsFunc(below, func(lower shape) bool { return lower.overrides(i.within) })
				if declaredHere && runs {
					inclusions = append(inclusions, i)
				}
			}
			f.provided = append(f.provided, provided{file: s.path, late: provider.Class, inclusions: inclusions})
		}
	}
	return nil
}

func (f *Follower) Visit(p Parsed) []string {
	return f.include(p.Abs, p.inclusions(), token.TextNone)
}

func (f *Follower) include(includer string, inclusions []inclusion, late string) []string {
	var loaded []string
	for _, i := range inclusions {
		if late == token.TextNone {
			provider := i.enclosingClass() != token.TextNone && f.isProvider(i.enclosingClass())
			if provider || i.enclosing != nil && i.enclosing.abstract {
				d := byAbstractClass
				if provider {
					d = byProvider
				}
				f.deferred = append(f.deferred, deferredLoad{includer: includer, inclusion: i, deferral: d})
				continue
			}
		}
		if takesArguments(i.location) {
			f.pending = append(f.pending, pendingLoad{includer: includer, inclusion: i, late: late})
			continue
		}
		if i.view != nil {
			views, ok := f.viewPaths(i, frameOf(includer, i.enclosing, late))
			switch {
			case ok:
				f.views = append(f.views, views...)
			case i.loading == certain:
				f.report(includer, i.line)
			}
			continue
		}
		files, ok := f.evaluated(i, frameOf(includer, i.enclosing, late))
		switch {
		case ok:
			f.load(includer, i.line, files)
			loaded = append(loaded, files...)
		case i.loading == certain:
			f.report(includer, i.line)
		}
	}
	return f.scripts(loaded)
}

func (f *Follower) viewPaths(i inclusion, fr frame) ([]ViewPath, bool) {
	directories, ok := f.resolver.values(i.location, fr)
	if !ok {
		return nil, false
	}
	namespace := token.TextNone
	if _, none := i.view.namespace.(unknown); !none {
		if namespace, ok = f.resolver.oneOf(i.view.namespace, fr); !ok {
			return nil, false
		}
	}
	var found []ViewPath
	for _, directory := range directories {
		if directory = normalized(directory); f.files.IsDir(directory) {
			found = append(found, ViewPath{Registration: i.view.registration, Namespace: namespace, Directory: directory})
		}
	}
	return found, true
}

func (f *Follower) Views() []ViewPath {
	views := slices.Clone(f.views)
	slices.SortFunc(views, func(a, b ViewPath) int {
		return cmp.Or(cmp.Compare(a.Registration, b.Registration), cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Directory, b.Directory))
	})
	return slices.Compact(views)
}

func (f *Follower) scripts(files []string) []string {
	return slices.DeleteFunc(files, func(file string) bool { return !within(f.files.Root(), file) })
}

func (f *Follower) evaluated(i inclusion, fr frame) ([]string, bool) {
	values, ok := f.resolver.values(i.location, fr)
	if !ok {
		return nil, false
	}
	var files []string
	for _, value := range values {
		if file := normalized(value); path.IsAbs(file) && f.files.IsFile(file) {
			files = append(files, file)
		}
	}
	slices.Sort(files)
	return slices.Compact(files), true
}

func (f *Follower) reaches(site callSite, i inclusion, late string) (string, bool) {
	if i.enclosing == nil || i.method == token.TextNone || !strings.EqualFold(site.method, i.method) {
		return token.TextNone, false
	}
	var start string
	switch {
	case site.receiver == unknownReceiver && late != token.TextNone:
		return late, true
	case site.receiver == unknownReceiver:
		return i.enclosing.name, true
	case site.owner.relation == named:
		start = site.owner.class
	case site.caller == nil:
		return token.TextNone, false
	case site.owner.relation == parent:
		start = site.caller.parent
	default:
		start = site.caller.name
	}
	method := lower(i.method)
	for current, depth := start, 0; current != token.TextNone && depth < maxDepth; depth++ {
		if sameClass(current, i.enclosing.name) {
			return start, true
		}
		s, ok := f.resolver.shape(current)
		if !ok || s.methods[method] {
			return token.TextNone, false
		}
		current = s.parent
	}
	return token.TextNone, false
}

type sited struct {
	caller string
	site   callSite
}

func (f *Follower) callSites(c Codebase, methods map[string]bool) []sited {
	found := make([][]sited, len(c.Sources))
	parallel.For(len(c.Sources), func(i int) {
		p := c.Sources[i]
		if !p.names(methods) {
			return
		}
		for _, site := range collect(p, methods).calls {
			found[i] = append(found[i], sited{caller: p.Abs, site: site})
		}
	})
	return slices.Concat(found...)
}

func (f *Follower) called(p pendingLoad, sites []sited, unique bool) resolution {
	var c resolution
	for _, s := range sites {
		lateClass, ok := f.reaches(s.site, p.inclusion, p.late)
		if !ok {
			continue
		}
		outer := frameOf(s.caller, s.site.caller, token.TextNone)
		inner := frameOf(p.includer, p.inclusion.enclosing, lateClass)
		inner.arguments = f.resolver.argumentValues(s.site.arguments, outer)
		files, ok := f.evaluated(p.inclusion, inner)
		switch {
		case ok:
			c.matched = true
			c.files = append(c.files, files...)
		case unique || s.site.receiver == classReceiver:
			c.matched = true
			c.unresolved = append(c.unresolved, Unfollowed{Path: f.relative(s.caller), Line: s.site.line, Cause: UnevaluatedLoad})
		}
	}
	slices.Sort(c.files)
	c.files = slices.Compact(c.files)
	return c
}

func (f *Follower) resolvePending(c Codebase) []resolution {
	methods := map[string]bool{}
	for _, p := range f.pending {
		if p.inclusion.method != token.TextNone {
			methods[lower(p.inclusion.method)] = true
		}
	}
	resolved := make([]resolution, len(f.pending))
	if len(methods) == 0 {
		return resolved
	}
	sites, declarers := f.callSites(c, methods), c.Declarers(methods)
	for i, p := range f.pending {
		unique := p.inclusion.method != token.TextNone && declarers[lower(p.inclusion.method)] <= 1
		resolved[i] = f.called(p, sites, unique)
	}
	return resolved
}

func (f *Follower) Settle(c Codebase) []string {
	var loaded []string
	for i, resolved := range f.resolvePending(c) {
		f.load(f.pending[i].includer, f.pending[i].inclusion.line, resolved.files)
		loaded = append(loaded, resolved.files...)
	}
	return f.scripts(loaded)
}

func (f *Follower) load(includer string, line int, files []string) {
	if len(files) == 0 {
		return
	}
	at := loadSite{includer: includer, line: line}
	merged := append(f.loaded[at], files...)
	slices.Sort(merged)
	f.loaded[at] = slices.Compact(merged)
}

func (f *Follower) Loaded() []Loaded {
	all := make([]Loaded, 0, len(f.loaded))
	for at, files := range f.loaded {
		all = append(all, Loaded{Includer: at.includer, Line: at.line, Files: files})
	}
	slices.SortFunc(all, func(a, b Loaded) int { return cmp.Or(cmp.Compare(a.Includer, b.Includer), cmp.Compare(a.Line, b.Line)) })
	return all
}

func (f *Follower) Unfollowed(c Codebase) []Unfollowed {
	for i, resolved := range f.resolvePending(c) {
		if p := f.pending[i]; !resolved.matched && p.inclusion.loading == certain {
			f.report(p.includer, p.inclusion.line)
		}
		for _, u := range resolved.unresolved {
			f.unfollowed[u] = true
		}
	}
	for _, d := range f.deferred {
		covered := slices.ContainsFunc(f.provided, func(p provided) bool { return p.file == d.includer })
		if !covered && d.deferral == byAbstractClass && d.inclusion.loading == certain {
			f.report(d.includer, d.inclusion.line)
		}
	}
	return slices.SortedFunc(maps.Keys(f.unfollowed), func(a, b Unfollowed) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Error(), b.Error()))
	})
}

func IsFramework(class string) bool {
	return strings.HasPrefix(strings.TrimPrefix(class, token.TextNamespaceSeparator), frameworkNamespace)
}

func (f *Follower) Application() Application { return f.app }

func (a Application) Base() string { return a.base }

func (a Application) Resources() string { return a.directory(rootResources) }

func (a Application) Storage() string { return a.directory(rootStorage) }

func (a Application) ConfigFile(name string) string { return path.Join(a.config, name+scriptSuffix) }

type SettingEntry struct {
	Key    string
	Keyed  bool
	Values []string
	Known  bool
}

func (f *Follower) Setting(file, key string) ([]SettingEntry, bool, error) {
	var entries []SettingEntry
	found := false
	_, err := readParsed(f.files, file, func(p Parsed) {
		var value ast.Expr
		if value, found = configured(p, key); found {
			entries = f.settingEntries(p, file, value)
		}
	})
	return entries, found, err
}

func (f *Follower) settingEntries(p Parsed, file string, value ast.Expr) []SettingEntry {
	r := reader{src: p.Src, names: p.Names()}
	fr := frameOf(file, nil, token.TextNone)
	evaluated := func(e ast.Expr) SettingEntry {
		values, known := f.resolver.values(r.location(e), fr)
		return SettingEntry{Values: values, Known: known}
	}
	array, ok := ast.As[ast.Array](value)
	if !ok {
		return []SettingEntry{evaluated(value)}
	}
	entries := make([]SettingEntry, 0, array.Items().Len())
	for _, item := range array.Items().All() {
		if item.IsNil() {
			continue
		}
		entry := evaluated(item.Value())
		if !item.Key().IsNil() {
			entry.Key, entry.Keyed = r.stringLiteral(item.Key())
		}
		entries = append(entries, entry)
	}
	return entries
}

func (a Application) App() string { return a.app }
