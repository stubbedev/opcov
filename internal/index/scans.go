package index

import (
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/hostfs"

	"github.com/stubbedev/opcov/internal/mapped"
	"github.com/stubbedev/opcov/internal/parallel"
)

type Scans struct {
	previous *Cache
	mapped   *mapped.File
	snapshot *snapshot
	mu       sync.Mutex
	held     map[scanKey]*heldScan
	builtins func() (*codex.File, error)
}

type scanKey struct {
	abs     string
	reach   reach
	written bool
	text    string
}

type heldScan struct {
	once sync.Once
	file scanned
	err  error
}

func NewScans(previous *Cache) *Scans {
	s := &Scans{previous: previous, snapshot: newSnapshot(), held: map[scanKey]*heldScan{}, builtins: sync.OnceValues(previous.scannedBuiltins)}
	if previous != nil {
		s.mapped = previous.mapped
	}
	return s
}

func (x *Index) Scans() *Scans {
	s := NewScans(nil)
	s.mapped = x.mapped.Share()
	s.builtins = func() (*codex.File, error) { return x.codebase.Builtins(), nil }
	for _, f := range x.files {
		f.source.retain()
		held := &heldScan{file: f}
		held.once.Do(func() {})
		s.held[x.project.scanKey(f.source.Abs, f.reach)] = held
	}
	return s
}

func (p *Project) scanKey(abs string, r reach) scanKey {
	key := scanKey{abs: abs, reach: r}
	if entry, ok := p.overlay[abs]; ok {
		key.written, key.text = true, string(entry.contents)
	}
	return key
}

func (s *Scans) once(key scanKey, load func() (scanned, error)) (scanned, error) {
	s.mu.Lock()
	held, ok := s.held[key]
	if !ok {
		held = &heldScan{}
		s.held[key] = held
	}
	s.mu.Unlock()
	held.once.Do(func() {
		if held.file, held.err = load(); held.err == nil {
			held.file.source.retain()
			if held.file.reach.parsed() {
				held.file.source.prepare()
			}
		}
	})
	if held.err != nil {
		return scanned{}, held.err
	}
	held.file.source.retain()
	return held.file, nil
}

func (s *Scans) read(p *Project, v visit) (scanned, error) {
	p.lookups.read.add(hostfs.Name(v.abs))
	return s.once(p.scanKey(v.abs, v.reach), func() (scanned, error) {
		return s.scan(p, v)
	})
}

func (s *Scans) scan(p *Project, v visit) (scanned, error) {
	if _, overlaid := p.overlay[v.abs]; overlaid {
		return scan(p, v)
	}
	path, state := p.Relative(v.abs), fileState{}
	if v.reach == declarations {
		state = s.snapshot.state(v.abs)
		if f, ok, err := s.previous.unread(path, v.abs, state); ok || err != nil {
			return f, err
		}
	}
	src, err := p.source(v.abs)
	if err != nil {
		return scanned{}, err
	}
	return s.previous.load(path, v.abs, src, v.reach, state)
}

func (s *Scans) write(path, abs, text string) (scanned, error) {
	return s.once(scanKey{abs: abs, reach: everything, written: true, text: text}, func() (scanned, error) {
		return s.previous.load(path, abs, text, everything, fileState{})
	})
}

func each(n int, load func(i int) (scanned, error)) ([]scanned, error) {
	files, errs := make([]scanned, n), make([]error, n)
	parallel.For(n, func(i int) { files[i], errs[i] = load(i) })
	return files, errors.Join(errs...)
}

func (s *Scans) Close() error {
	var errs []error
	for _, held := range s.held {
		if held.file.source != nil {
			errs = append(errs, held.file.source.release())
		}
	}
	clear(s.held)
	return errors.Join(append(errs, s.mapped.Close())...)
}

func (s *Source) retain() { s.users.Add(1) }

func (s *Source) release() error {
	if s.users.Add(-1) > 0 {
		return nil
	}
	if tree := s.tree.Load(); tree != nil {
		return tree.Close()
	}
	return nil
}

func (x *Index) fileAt(abs string) int {
	at, _ := slices.BinarySearchFunc(x.files, abs, func(f scanned, abs string) int { return strings.Compare(f.source.Abs, abs) })
	return at
}
