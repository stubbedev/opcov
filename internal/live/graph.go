package live

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/graph"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
)

const readAction = "read"

type GraphRequest struct {
	Patch  changes.Patch
	Within []string
	Depth  uint32
	Routes *routes.Routes
	Report string
	Format graph.Format
	Links  *graph.Links
}

func (r GraphRequest) ChangedPaths() []string {
	var paths []string
	for _, file := range r.Patch {
		if file.New != "" {
			paths = append(paths, file.New)
		}
	}
	return paths
}

func (r GraphRequest) paths() []string {
	paths := r.ChangedPaths()
	for _, file := range r.Patch {
		if file.Old != "" {
			paths = append(paths, file.Old)
		}
	}
	return paths
}

type head struct {
	revision graph.Revision
	close    func() error
}

func (r GraphRequest) describe(p *index.Project, headOverlay map[string]index.Overlaid, lend func() (*index.Scans, error), opened func(*index.Scans) (head, error)) ([]byte, error) {
	overlay, err := graph.BaseOverlay(r.Patch, headOverlay, func(path string) ([]byte, error) {
		disk := filepath.Join(p.Root(), path)
		contents, err := os.ReadFile(disk) //nolint:gosec
		if err != nil {
			return nil, failure.IO(readAction, disk, err)
		}
		return contents, nil
	})
	if err != nil {
		return nil, err
	}
	basis, err := p.Overlaid(overlay)
	if err != nil {
		return nil, err
	}
	scans, err := lend()
	if err != nil {
		return nil, err
	}
	type built struct {
		index *index.Index
		err   error
	}
	baseBuilt := make(chan built, 1)
	go func() {
		x, err := index.Build(basis, scans)
		baseBuilt <- built{x, err}
	}()
	h, headErr := opened(scans)
	b := <-baseBuilt
	headErr = errors.Join(headErr, scans.Close())
	switch {
	case headErr != nil && b.err == nil:
		return nil, errors.Join(headErr, b.index.Close())
	case headErr == nil && b.err != nil:
		return nil, errors.Join(b.err, h.close())
	case headErr != nil:
		return nil, errors.Join(headErr, b.err)
	}
	h.revision.Changes = graph.HeadChanges(r.Patch)
	base := graph.Revision{Index: b.index, Searcher: consumers.New(b.index, consumers.Runtime(b.index)), Changes: graph.BaseChanges(r.Patch)}
	base.Searcher.ShareUnaffected(h.revision.Searcher, r.paths())
	rendered, err := r.render(p.Root(), overlay, base, h.revision)
	if err := errors.Join(err, b.index.Close(), h.close()); err != nil {
		return nil, err
	}
	return rendered, nil
}

func (r GraphRequest) render(root string, overlay map[string]index.Overlaid, base, head graph.Revision) ([]byte, error) {
	var listed routes.Table
	if head.Searcher.Listed() != nil {
		listed = head.Searcher.Routes()
	}
	walked, err := graph.Walk(base, head, listed, r.Within, r.Depth)
	if err != nil {
		return nil, err
	}
	if r.Report != "" {
		covered, failed := graph.Measure(r.Report, root, overlay, &walked)
		if failed != nil {
			return nil, failed
		}
		walked.Cover(covered)
	}
	var rendered bytes.Buffer
	if err := walked.Render(&rendered, r.Format, r.Links); err != nil {
		return nil, err
	}
	return rendered.Bytes(), nil
}

func (s Store) Describe(root string, sources Sources, headOverlay map[string]index.Overlaid, r GraphRequest) ([]byte, error) {
	p, err := index.Open(root)
	if err != nil {
		return nil, err
	}
	p = sources.Scoped(p)
	opened := func(scans *index.Scans) (searched, error) { return s.searchWith(p, scans, sources) }
	if len(headOverlay) > 0 {
		if p, err = p.Overlaid(headOverlay); err != nil {
			return nil, err
		}
		opened = func(scans *index.Scans) (searched, error) {
			x, err := index.Build(p, scans)
			if err != nil {
				return searched{}, err
			}
			return searched{index: x, searcher: consumers.New(x, consumers.Runtime(x))}, nil
		}
	}
	return r.describe(p, headOverlay, func() (*index.Scans, error) { return s.scans(p.Root()) }, func(scans *index.Scans) (head, error) {
		found, err := opened(scans)
		if err != nil {
			return head{}, err
		}
		if r.Routes != nil {
			if err := found.searcher.Route(*r.Routes); err != nil {
				return head{}, errors.Join(err, found.close())
			}
		}
		return head{revision: graph.Revision{Index: found.index, Searcher: found.searcher}, close: func() error {
			return errors.Join(s.save(p.Root(), sources, found.searcher), found.close())
		}}, nil
	})
}

func (l *Live) Describe(r GraphRequest) ([]byte, error) {
	return r.describe(l.project, nil, func() (*index.Scans, error) { return l.index.Scans(), nil }, func(*index.Scans) (head, error) {
		return head{revision: graph.Revision{Index: l.index, Searcher: l.searcher}, close: func() error { return nil }}, nil
	})
}
