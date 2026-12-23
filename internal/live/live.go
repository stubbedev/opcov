package live

import (
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/outcomes"
	"github.com/stubbedev/opcov/internal/routes"
)

type Sources uint8

const (
	Autoloaded Sources = iota
	WithTests
)

func (s Sources) Scoped(p *index.Project) *index.Project {
	if s == WithTests {
		return p.WithDevelopment()
	}
	return p
}

func (s Sources) persisted() bool { return s == Autoloaded }

type Answer struct {
	Tree       consumers.Tree
	Index      index.Stats
	Unfollowed []consumers.Untyped
	Routes     []routes.Entered
}

type Live struct {
	project  *index.Project
	sources  Sources
	store    Store
	found    searched
	index    *index.Index
	searcher *consumers.Searcher
	prover   *outcomes.Prover
	caches   []string
	inputs   inputs
}

func Open(root string, sources Sources, store Store) (*Live, error) {
	p, err := index.Open(root)
	if err != nil {
		return nil, err
	}
	caches, err := index.DiscoveryCaches(p)
	if err != nil {
		return nil, err
	}
	read, err := readInputs(p.Root(), caches)
	if err != nil {
		return nil, err
	}
	p = sources.Scoped(p)
	found, err := store.search(p, sources)
	if err != nil {
		return nil, err
	}
	x := found.index
	return &Live{project: p, sources: sources, store: store, found: found, index: x, searcher: found.searcher, prover: outcomes.New(x, consumers.Runtime(x)), caches: caches, inputs: read}, nil
}

func (l *Live) Root() string { return l.project.Root() }

func (l *Live) WatchedWithTests() []string { return l.project.WithDevelopment().Entries() }

func (l *Live) ScriptDirectories() []string { return l.index.ScriptDirectories() }

func (l *Live) DiscoveryCaches() []string { return l.caches }

func (l *Live) ViewDirectories() []string { return l.index.Views().Directories() }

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
	answer := Answer{Tree: tree, Index: w.index.Stats(), Unfollowed: consumers.Unresolved(w.index)}
	if w.searcher.Listed() != nil {
		answer.Routes = w.searcher.Routes().Entered(members)
	}
	return answer, nil
}

func (w *Live) Outcomes(wanted map[string]outcomes.Sites) (map[string]outcomes.Outcomes, error) {
	return w.prover.Typed(wanted)
}

func (w *Live) Close() error { return w.found.close() }
