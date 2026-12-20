package live

import (
	"errors"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
)

type Sources uint8

const (
	Autoloaded Sources = iota
	WithTests
)

func (s Sources) scoped(p *index.Project) *index.Project {
	if s == WithTests {
		return p.WithDevelopment()
	}
	return p
}

type Answer struct {
	Tree  consumers.Tree
	Index index.Stats
}

type Live struct {
	project  *index.Project
	index    *index.Index
	searcher *consumers.Searcher
	inputs   inputs
}

func Open(root string, sources Sources) (*Live, error) {
	p, err := index.Open(root)
	if err != nil {
		return nil, err
	}
	read, err := readInputs(p.Root())
	if err != nil {
		return nil, err
	}
	p = sources.scoped(p)
	x, err := index.Build(p)
	if err != nil {
		return nil, err
	}
	runtime, err := consumers.Runtime(x)
	if err != nil {
		return nil, errors.Join(err, x.Close())
	}
	return &Live{project: p, index: x, searcher: consumers.New(x, runtime), inputs: read}, nil
}

func (l *Live) Root() string { return l.project.Root() }

func (l *Live) WatchedWithTests() []string { return l.project.WithDevelopment().Entries() }

func (l *Live) Scanned() int { return l.index.Stats().Scanned }

func (l *Live) Warm() int {
	l.searcher.Warm()
	return l.searcher.Analysed()
}

func (w *Live) Answer(q consumers.Query) Answer {
	return Answer{Tree: w.searcher.Answer(q), Index: w.index.Stats()}
}

func (w *Live) Close() error { return w.index.Close() }
