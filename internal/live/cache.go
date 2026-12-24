package live

import (
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/local"
	"github.com/stubbedev/opcov/internal/mapped"
)

const (
	cacheName     = "index-go.cache"
	resultsName   = "results-go.cache"
	noticeRebuild = "opcov: rebuilding the %s cache %s, because %v\n"
	indexCache    = "index"
	resultsCache  = "results"
	errCacheRead  = "cannot read %s: %w"
	errNotice     = "cannot write a notice: %w"
)

type Store struct {
	Identity []byte
	Notices  io.Writer
}

func CachePath(root string) string { return local.Path(root, cacheName) }

func (s Store) scans(root string) (*index.Scans, error) {
	previous, err := s.read(CachePath(root))
	if err != nil {
		return nil, err
	}
	return index.NewScans(previous), nil
}

func (s Store) read(path string) (*index.Cache, error) {
	c, err := index.ReadCache(path, s.Identity)
	if errors.Is(err, fs.ErrNotExist) {
		return index.NewCache(s.Identity), nil
	}
	if errors.Is(err, index.ErrCorruptCache) {
		return index.NewCache(s.Identity), s.rebuilding(indexCache, path, err)
	}
	if err != nil {
		return nil, fmt.Errorf(errCacheRead, path, err)
	}
	return c, nil
}

func (s Store) rebuilding(cache, path string, because error) error {
	if _, err := fmt.Fprintf(s.Notices, noticeRebuild, cache, path, because); err != nil {
		return fmt.Errorf(errNotice, err)
	}
	return nil
}

func write(path string, save func(path string) error) error {
	if err := local.CreateParent(path); err != nil {
		return err
	}
	return save(path)
}

func ResultsPath(root string) string { return local.Path(root, resultsName) }

func (s Store) results(root string) (file *mapped.File, held *consumers.Results, err error) {
	path := ResultsPath(root)
	file, held, err = consumers.ReadResults(path, s.Identity)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil, nil
	case errors.Is(err, consumers.ErrCorruptResults):
		return nil, nil, s.rebuilding(resultsCache, path, err)
	case err != nil:
		return nil, nil, fmt.Errorf(errCacheRead, path, err)
	}
	return file, held, nil
}

func (l *Live) Save() error { return l.store.save(l.Root(), l.sources, l.searcher) }

func (s Store) save(root string, sources Sources, searcher *consumers.Searcher) error {
	if !sources.persisted() {
		return nil
	}
	held, err := searcher.Results()
	if err != nil || held == nil {
		return err
	}
	return write(ResultsPath(root), func(path string) error { return held.Write(path, s.Identity) })
}

type searched struct {
	index, donor *index.Index
	searcher     *consumers.Searcher
	results      *mapped.File
}

func (s searched) close() error {
	err := s.index.Close()
	if s.donor != nil {
		err = errors.Join(err, s.donor.Close())
	}
	return errors.Join(err, s.results.Close())
}

func (s Store) search(p *index.Project, sources Sources) (found searched, err error) {
	scans, err := s.scans(p.Root())
	if err != nil {
		return searched{}, err
	}
	found, err = s.searchWith(p, scans, sources)
	return found, errors.Join(err, scans.Close())
}

func (s Store) searchWith(p *index.Project, scans *index.Scans, sources Sources) (found searched, err error) {
	if found.index, err = build(p, scans, sources); err != nil {
		return searched{}, err
	}
	found.searcher = consumers.New(found.index, consumers.Runtime(found.index))
	if !sources.persisted() {
		return found, nil
	}
	file, held, err := s.results(p.Root())
	found.results = file
	if held != nil {
		found.donor, err = found.searcher.Reuse(held, func(changed map[string]index.Overlaid) (*index.Index, error) {
			before, err := p.Overlaid(changed)
			if err != nil {
				return nil, err
			}
			return index.Build(before, scans)
		})
	}
	if err != nil {
		return searched{}, errors.Join(err, found.close())
	}
	return found, nil
}

func (s Store) Build(p *index.Project, sources Sources) (*index.Index, error) {
	scans, err := s.scans(p.Root())
	if err != nil {
		return nil, err
	}
	x, err := build(p, scans, sources)
	if err := errors.Join(err, scans.Close()); err != nil {
		return nil, err
	}
	return x, nil
}

func build(p *index.Project, scans *index.Scans, sources Sources) (*index.Index, error) {
	return index.BuildCached(p, scans, func(c *index.Cache) error {
		if !sources.persisted() {
			return nil
		}
		return write(CachePath(p.Root()), c.Write)
	})
}
