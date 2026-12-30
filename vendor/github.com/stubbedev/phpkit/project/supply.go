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
	"github.com/stubbedev/phpkit/token"
)

// ClassSource gives the source of a class that no file declares, when it is asked for the
// class. What it gives does not bind closures into the scope of another class, as nobody
// knows of them before that. SupplyErrors reports a class that does, but one that was never
// asked for is not checked.
type ClassSource func(name string) (path, src string, ok bool)

// SuppliedFile is what a SuppliedReader makes of a file.
type SuppliedFile interface{ Path() string }

// SuppliedReader reads more of a supplied file than its symbols, while it is parsed for these.
// What it gives must not hold the tree or the names, which are used again.
type SuppliedReader func(path, src string, tree *ast.File, resolved *names.Table, table *symbols.Table) SuppliedFile

// reading is all that is taken from a supplied file, which only its path and source decide.
type reading struct {
	src   string
	table *symbols.Table
	bound []string
	file  SuppliedFile
	err   error
}

type suppliedClass struct {
	*reading
	decl Decl[symbols.ClassSymbol]
	err  error
}

type supplies struct {
	mu     sync.Mutex
	source ClassSource
	reader SuppliedReader
	byName map[string]suppliedClass
	byPath map[string]string
	// read stays while other files change, as the source may give the same again.
	read map[string]*reading
}

// SupplyClasses asks s for the classes that no file declares, and has their files read by r too,
// unless that is nil.
func (x *Index) SupplyClasses(s ClassSource, r SuppliedReader) {
	x.supply.mu.Lock()
	defer x.supply.mu.Unlock()
	x.supply.source, x.supply.reader, x.supply.read = s, r, nil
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
	r, ok := x.suppliedAt(path)
	if !ok {
		return token.TextNone, false
	}
	return r.src, true
}

// SuppliedFile gives what the reader made of a class file that SupplyClasses made.
func (x *Index) SuppliedFile(path string) (SuppliedFile, bool) {
	r, ok := x.suppliedAt(path)
	if !ok {
		return nil, false
	}
	return r.file, true
}

func (x *Index) suppliedAt(path string) (*reading, bool) {
	s := &x.supply
	s.mu.Lock()
	defer s.mu.Unlock()
	name, ok := s.byPath[hostfs.Key(path)]
	return s.byName[name].reading, ok
}

func (x *Index) supplied(name string) (Decl[symbols.ClassSymbol], bool) {
	s := &x.supply
	var buf [keyBuffer]byte
	key := names.AppendKey(buf[:0], names.Class, name)
	s.mu.Lock()
	source, reader := s.source, s.reader
	got, seen := s.byName[string(key)]
	s.mu.Unlock()
	if source == nil || seen {
		return got.decl, got.reading != nil
	}
	got = x.supplyClass(source, reader, name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byName == nil {
		s.byName, s.byPath = map[string]suppliedClass{}, map[string]string{}
	}
	s.byName[string(key)] = got
	if got.reading != nil {
		s.byPath[hostfs.Key(got.decl.Path)] = string(key)
	}
	return got.decl, got.reading != nil
}

func (x *Index) supplyClass(source ClassSource, reader SuppliedReader, name string) suppliedClass {
	path, src, ok := source(name)
	if !ok {
		return suppliedClass{}
	}
	r := x.readSupplied(path, src, reader)
	if r.err != nil {
		return suppliedClass{err: fmt.Errorf(errSupplied, name, path, r.err)}
	}
	for i := range r.table.NumClasses() {
		if c := r.table.ClassAt(i); names.SameName(names.Class, c.Name(), name) {
			return suppliedClass{reading: r, decl: Decl[symbols.ClassSymbol]{path, c}, err: bindingErrors(name, path, r.bound)}
		}
	}
	return suppliedClass{err: fmt.Errorf(errSuppliedElsewhere, path, name)}
}

func (x *Index) readSupplied(path, src string, reader SuppliedReader) *reading {
	s, key := &x.supply, hostfs.Key(path)
	s.mu.Lock()
	r, ok := s.read[key]
	s.mu.Unlock()
	if ok && r.src == src {
		return r
	}
	r = &reading{src: src}
	r.err = parser.Inspect(src, x.version, func(tree *ast.File) {
		names.Inspect(tree, src, func(resolved *names.Table) {
			r.table = symbols.Build(tree, src, resolved)
			r.bound = boundScopes(tree, src, resolved, r.table)
			if reader != nil {
				r.file = reader(path, src, tree, resolved, r.table)
			}
		})
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.read == nil {
		s.read = map[string]*reading{}
	}
	s.read[key] = r
	return r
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
