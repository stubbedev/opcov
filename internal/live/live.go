package live

import (
	"errors"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/outcomes"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/scripts"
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

func (s Sources) persisted() bool { return s == Autoloaded }

type Answer struct {
	Tree       consumers.Tree
	Index      index.Stats
	Unfollowed []scripts.Unfollowed
	Routes     []routes.Entered
}

type Live struct {
	project  *index.Project
	index    *index.Index
	searcher *consumers.Searcher
	prover   *outcomes.Prover
	inputs   inputs
}

func Open(root string, sources Sources, store Store) (*Live, error) {
	p, err := index.Open(root)
	if err != nil {
		return nil, err
	}
	read, err := readInputs(p.Root())
	if err != nil {
		return nil, err
	}
	cachePath := CachePath(p.Root())
	previous, err := store.read(cachePath)
	if err != nil {
		return nil, err
	}
	p = sources.scoped(p)
	built, err := index.BuildCached(p, previous)
	if err != nil {
		return nil, err
	}
	x := built.Index
	if built.Changed && sources.persisted() {
		if err := write(cachePath, built.Cache); err != nil {
			return nil, errors.Join(err, x.Close())
		}
	}
	plugins, err := consumers.Runtime(x)
	if err != nil {
		return nil, errors.Join(err, x.Close())
	}
	return &Live{project: p, index: x, searcher: consumers.New(x, plugins), prover: outcomes.New(x, plugins), inputs: read}, nil
}

func (l *Live) Root() string { return l.project.Root() }

func (l *Live) WatchedWithTests() []string { return l.project.WithDevelopment().Entries() }

func (l *Live) ScriptDirectories() []string { return l.index.ScriptDirectories() }

func (l *Live) Scanned() int { return l.index.Stats().Scanned }

func (l *Live) Warm() int {
	l.searcher.Warm()
	return l.searcher.Analysed()
}

func (w *Live) Route(listed routes.Routes) error { return w.searcher.Route(listed) }

func (w *Live) Answer(q consumers.Query) (Answer, error) {
	tree := w.searcher.Answer(q)
	members, err := tree.Members()
	if err != nil {
		return Answer{}, err
	}
	answer := Answer{Tree: tree, Index: w.index.Stats(), Unfollowed: w.index.Unfollowed()}
	if w.searcher.Listed() != nil {
		answer.Routes = w.searcher.Routes().Entered(members)
	}
	return answer, nil
}

func (w *Live) Outcomes(wanted map[string]outcomes.Sites) (map[string]outcomes.Outcomes, error) {
	return w.prover.Typed(wanted)
}

func (w *Live) Close() error { return w.index.Close() }
