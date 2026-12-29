package project

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/symbols"
)

// ClassSource gives the source of a class that no file declares, when it is asked for the
// class. What it gives does not bind closures into the scope of another class, as nobody
// knows of them before that. SupplyErrors reports a class that does, but one that was never
// asked for is not checked.
type ClassSource func(name string) (path, src string, ok bool)

type suppliedClass struct {
	decl  Decl[symbols.ClassSymbol]
	table *symbols.Table
	src   string
	err   error
	ok    bool
}

type supplies struct {
	mu     sync.Mutex
	source ClassSource
	byName map[string]suppliedClass
	byPath map[string]string
}

// SupplyClasses asks s for the classes that no file declares.
func (x *Index) SupplyClasses(s ClassSource) {
	x.supply.mu.Lock()
	defer x.supply.mu.Unlock()
	x.supply.source = s
	x.supply.forget()
}

func (s *supplies) forget() { s.byName, s.byPath = nil, nil }

func (x *Index) forgetSupplied() {
	x.supply.mu.Lock()
	defer x.supply.mu.Unlock()
	x.supply.forget()
}

// Supplied gives the source of a class file that SupplyClasses made.
func (x *Index) Supplied(path string) (string, bool) {
	c, ok := x.suppliedAt(path)
	return c.src, ok
}

func (x *Index) suppliedAt(path string) (suppliedClass, bool) {
	s := &x.supply
	s.mu.Lock()
	defer s.mu.Unlock()
	name, ok := s.byPath[hostfs.Key(path)]
	return s.byName[name], ok
}

func (x *Index) supplied(name string) (Decl[symbols.ClassSymbol], bool) {
	s := &x.supply
	var buf [keyBuffer]byte
	key := names.AppendKey(buf[:0], names.Class, name)
	s.mu.Lock()
	source := s.source
	got, seen := s.byName[string(key)]
	s.mu.Unlock()
	if source == nil || seen {
		return got.decl, got.ok
	}
	got = x.supplyClass(source, name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byName == nil {
		s.byName, s.byPath = map[string]suppliedClass{}, map[string]string{}
	}
	s.byName[string(key)] = got
	if got.ok {
		s.byPath[hostfs.Key(got.decl.Path)] = string(key)
	}
	return got.decl, got.ok
}

func (x *Index) supplyClass(source ClassSource, name string) suppliedClass {
	path, src, ok := source(name)
	if !ok {
		return suppliedClass{}
	}
	var table *symbols.Table
	var bound []string
	err := parser.Inspect(src, x.version, func(tree *ast.File) {
		names.Inspect(tree, src, func(resolved *names.Table) {
			table = symbols.Build(tree, src, resolved)
			bound = boundScopes(tree, src, resolved, table)
		})
	})
	if err != nil {
		return suppliedClass{err: fmt.Errorf(errSupplied, name, path, err)}
	}
	for i := range table.NumClasses() {
		if c := table.ClassAt(i); names.SameName(names.Class, c.Name(), name) {
			return suppliedClass{decl: Decl[symbols.ClassSymbol]{path, c}, table: table, src: src, err: bindingErrors(name, path, bound), ok: true}
		}
	}
	return suppliedClass{err: fmt.Errorf(errSuppliedElsewhere, path, name)}
}

func bindingErrors(name, path string, bound []string) error {
	errs := make([]error, len(bound))
	for i, scope := range bound {
		errs[i] = fmt.Errorf(errSuppliedBinding, name, path, scope)
	}
	return errors.Join(errs...)
}

// SupplyErrors joins what went wrong while classes were supplied.
func (x *Index) SupplyErrors() error {
	s := &x.supply
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(s.byName)) {
		errs = append(errs, s.byName[key].err)
	}
	return errors.Join(errs...)
}
