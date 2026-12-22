package index

import (
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/blade"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/views"
)

const maxShapeDepth = 16

type shapes struct {
	p        *Project
	declared map[string]codex.ClassLike
	mu       sync.Mutex
	known    map[string]*blade.ClassShape
}

func newShapes(p *Project, files []scanned) *shapes {
	declared := map[string]codex.ClassLike{}
	for _, f := range files {
		for class := range f.source.Scan.Classes() {
			key := strings.ToLower(class.Name())
			if _, ok := declared[key]; !ok {
				declared[key] = class
			}
		}
	}
	return &shapes{p: p, declared: declared, known: map[string]*blade.ClassShape{}}
}

func (s *shapes) lookup(key string) (codex.ClassLike, bool) {
	if class, ok := s.declared[key]; ok {
		return class, true
	}
	abs, ok := s.p.ClassFile(key)
	if !ok {
		return codex.ClassLike{}, false
	}
	f, err := scan(s.p, visit{abs: abs, reach: declarations}, nil)
	if err != nil {
		return codex.ClassLike{}, false
	}
	for class := range f.source.Scan.Classes() {
		if strings.EqualFold(class.Name(), key) {
			return class, true
		}
	}
	return codex.ClassLike{}, false
}

func constructorParameters(class codex.ClassLike) ([]string, bool) {
	for m := range class.Members() {
		if m.Kind() != symbols.Method || !strings.EqualFold(m.Name(), token.TextConstructor) {
			continue
		}
		var parameters []string
		for param := range m.Params() {
			parameters = append(parameters, strings.TrimPrefix(param.Name(), token.TextVariablePrefix))
		}
		return parameters, true
	}
	return nil, false
}

func (s *shapes) shape(name string, depth int) (blade.ClassShape, bool) {
	key := strings.ToLower(strings.TrimPrefix(name, token.TextNamespaceSeparator))
	s.mu.Lock()
	known, cached := s.known[key]
	s.mu.Unlock()
	if cached {
		if known == nil {
			return blade.ClassShape{}, false
		}
		return *known, true
	}
	var found *blade.ClassShape
	if class, ok := s.lookup(key); ok {
		parameters, declared := constructorParameters(class)
		if !declared && class.Parent() != "" && depth < maxShapeDepth {
			if parent, ok := s.shape(class.Parent(), depth+1); ok {
				parameters = parent.Parameters
			}
		}
		found = &blade.ClassShape{Parameters: parameters}
	}
	s.mu.Lock()
	s.known[key] = found
	s.mu.Unlock()
	if found == nil {
		return blade.ClassShape{}, false
	}
	return *found, true
}

func (s *shapes) Class(name string) (blade.ClassShape, bool) { return s.shape(name, 0) }

func (s *shapes) Entry(path string) (blade.Entry, bool) {
	switch {
	case s.p.IsFile(path):
		return blade.File, true
	case s.p.IsDir(path):
		return blade.Directory, true
	}
	return 0, false
}

func (s *shapes) Contents(path string) (string, bool) {
	data, err := s.p.Read(path)
	if err != nil {
		return "", false
	}
	return string(data), true
}

func (s *Source) viewHooks() views.Hooks { return views.Collect(s.Tree, s.Src, s.Names) }

func (w *walker) templates(follower *scripts.Follower, providers []scripts.Provider) (*views.Catalog, []views.Untyped, error) {
	var hooks views.Hooks
	var untyped []views.Untyped
	for _, f := range w.files {
		if f.reach != everything {
			continue
		}
		found := f.source.viewHooks()
		untyped = append(untyped, views.Rejected(f.source.Path, found)...)
		hooks.Extend(found)
	}
	app := follower.Application()
	namespace, _ := w.p.AppNamespace(app.Base(), app.App())
	classes := make([]string, len(providers))
	for i, provider := range providers {
		classes[i] = provider.Class
	}
	compiled, err := views.Compile(&views.Inputs{
		Files:        w.p,
		Settings:     follower,
		Application:  app,
		Hooks:        hooks,
		Paths:        follower.Views(),
		Providers:    classes,
		AppNamespace: namespace,
		Lookup:       newShapes(w.p, w.files),
	}, w.p)
	if err != nil {
		return nil, nil, err
	}
	for _, file := range compiled.Files {
		if !compiled.Catalog.Holds(file.Abs) {
			w.claim(file.Abs, everything)
			continue
		}
		f, err := parse(file.Path, file.Abs, file.Contents, everything)
		if err != nil {
			return nil, nil, err
		}
		w.seen[hostfs.Key(file.Abs)] = everything
		w.files = append(w.files, f)
		w.lookup(f)
	}
	if err := w.drain(); err != nil {
		return nil, nil, err
	}
	return compiled.Catalog, append(untyped, compiled.Untyped...), nil
}
