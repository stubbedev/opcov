package live

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/local"
	"github.com/stubbedev/opcov/internal/output"
)

const (
	cacheName     = "index-go.cache"
	noticeRebuild = "opcov: rebuilding the index cache %s, because %v\n"
	errCacheRead  = "cannot read %s: %w"
	errNotice     = "cannot write a notice: %w"
)

type Store struct {
	Identity []byte
	Notices  io.Writer
}

func CachePath(root string) string { return local.Path(root, cacheName) }

func (s Store) read(path string) (*index.Cache, error) {
	data, err := os.ReadFile(path) //nolint:gosec
	if errors.Is(err, fs.ErrNotExist) {
		return index.NewCache(s.Identity), nil
	}
	if err != nil {
		return nil, fmt.Errorf(errCacheRead, path, err)
	}
	c, err := index.DecodeCache(data, s.Identity)
	if errors.Is(err, index.ErrCorruptCache) {
		if _, err := fmt.Fprintf(s.Notices, noticeRebuild, path, err); err != nil {
			return nil, fmt.Errorf(errNotice, err)
		}
		return index.NewCache(s.Identity), nil
	}
	return c, err
}

func write(path string, c *index.Cache) error {
	if err := local.CreateParent(path); err != nil {
		return err
	}
	return output.WriteAtomically(path, func(w *bufio.Writer) error { return c.Encode(w) })
}

func (s Store) Build(p *index.Project, sources Sources) (*index.Index, error) {
	cachePath := CachePath(p.Root())
	previous, err := s.read(cachePath)
	if err != nil {
		return nil, err
	}
	built, err := index.BuildCached(p, previous)
	if err != nil {
		return nil, err
	}
	if built.Changed && sources.persisted() {
		if err := write(cachePath, built.Cache); err != nil {
			return nil, errors.Join(err, built.Index.Close())
		}
	}
	return built.Index, nil
}
