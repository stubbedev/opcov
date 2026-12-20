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
	index    *index.Index
	searcher *consumers.Searcher
}

func Open(root string, sources Sources) (*Live, error) {
	p, err := index.Open(root)
	if err != nil {
		return nil, err
	}
	x, err := index.Build(sources.scoped(p))
	if err != nil {
		return nil, err
	}
	runtime, err := consumers.Runtime(x)
	if err != nil {
		return nil, errors.Join(err, x.Close())
	}
	return &Live{index: x, searcher: consumers.New(x, runtime)}, nil
}

func (w *Live) Answer(q consumers.Query) Answer {
	return Answer{Tree: w.searcher.Answer(q), Index: w.index.Stats()}
}

func (w *Live) Close() error { return w.index.Close() }
