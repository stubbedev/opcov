package index

import (
	"slices"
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
	scans    *Scans
	declared map[string]codex.ClassLike
	mu       sync.Mutex
	known    map[string]*blade.ClassShape
}

func newShapes(p *Project, scans *Scans, files []scanned) *shapes {
	declared := map[string]codex.ClassLike{}
	for _, f := range files {
		for class := range f.source.Scan.Classes() {
			key := strings.ToLower(class.Name())
			if _, ok := declared[key]; !ok {
				declared[key] = class
			}
		}
	}
	return &shapes{p: p, scans: scans, declared: declared, known: map[string]*blade.ClassShape{}}
}

func (s *shapes) lookup(name string) (codex.ClassLike, bool) {
	if class, ok := s.declared[strings.ToLower(name)]; ok {
		return class, true
	}
	abs, ok := s.p.ClassFile(name)
	if !ok {
		return codex.ClassLike{}, false
	}
	f, err := s.scans.read(s.p, visit{abs: abs, reach: declarations})
	if err != nil {
		return codex.ClassLike{}, false
	}
	for class := range f.source.Scan.Classes() {
		if strings.EqualFold(class.Name(), name) {
			return class, true
		}
	}
	return codex.ClassLike{}, false
}

func constructorParameters(class codex.ClassLike) ([]string, bool) {
	for m := range class.Members(codex.Unnoted{}) {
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
	name = strings.TrimPrefix(name, token.TextNamespaceSeparator)
	key := strings.ToLower(name)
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
	if class, ok := s.lookup(name); ok {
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

func (w *walker) templates(follower *scripts.Follower, providers []scripts.Provider) (*views.Catalog, []views.Untyped, error) {
	var hooks views.Hooks
	var untyped []views.Untyped
	for _, f := range w.files {
		if !f.reach.parsed() {
			continue
		}
		found := f.source.hooks()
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
		Lookup:       newShapes(w.p, w.scans, w.files),
		Kept:         w.scans.previous.keptTemplates(),
	}, w.p)
	if err != nil {
		return nil, nil, err
	}
	w.kept = compiled.Kept
	templates := make(map[string]bool, len(compiled.Files))
	for _, file := range compiled.Files {
		templates[hostfs.Key(file.Abs)] = compiled.Catalog.Holds(file.Abs)
	}
	w.files = slices.DeleteFunc(w.files, func(f scanned) bool { return templates[hostfs.Key(f.source.Abs)] })
	parsed, err := each(len(compiled.Files), func(i int) (scanned, error) {
		file := compiled.Files[i]
		if !templates[hostfs.Key(file.Abs)] {
			return scanned{}, nil
		}
		return w.scans.write(file.Path, file.Abs, file.Contents)
	})
	if err != nil {
		return nil, nil, err
	}
	for i, f := range parsed {
		abs := compiled.Files[i].Abs
		if !templates[hostfs.Key(abs)] {
			w.claim(abs, everything)
			continue
		}
		w.seen[hostfs.Key(abs)] = everything
		w.files = append(w.files, f)
		w.lookup(f)
	}
	if err := w.drain(); err != nil {
		return nil, nil, err
	}
	return compiled.Catalog, append(untyped, compiled.Untyped...), nil
}
