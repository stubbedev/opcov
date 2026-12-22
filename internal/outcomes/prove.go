package outcomes

import (
	"cmp"
	"maps"
	"slices"
	"sync"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
)

type Prover struct {
	x         *index.Index
	cfg       analyzer.Config
	analyzers sync.Pool
	facts     func() *facts
}

func New(x *index.Index, plugins []analyzer.Extender) *Prover {
	p := &Prover{x: x, cfg: analyzer.Configure(analyzer.DefaultLevel), facts: sync.OnceValue(func() *facts { return readFacts(x) })}
	p.cfg.Extenders = plugins
	p.analyzers.New = func() any { return analyzer.New(x.Codebase(), p.cfg) }
	return p
}

func inspect(a *analyzer.Analyzer, source *index.Source) analyzer.Result {
	return a.Inspect(analyzer.Input{Tree: source.Tree, Src: source.Src, Names: source.Names, Scan: source.Scan}, types.NewArena())
}

func (p *Prover) retyped(source *index.Source, retyping ...analyzer.Extender) analyzer.Result {
	cfg := p.cfg
	cfg.Extenders = slices.Concat(retyping, p.cfg.Extenders)
	return inspect(analyzer.New(p.x.Codebase(), cfg), source)
}

func (p *Prover) Outcomes(path string, sites Sites) (Outcomes, bool, error) {
	position, indexed := p.x.Position(path)
	if !indexed {
		return Outcomes{}, false, nil
	}
	source := p.x.Sources()[position]
	f := p.analysed(source)
	found := locate(source, sites)
	if err := found.complete(path, sites); err != nil {
		return Outcomes{}, true, err
	}
	return found.prove(f), true, nil
}

func (p *Prover) analysed(source *index.Source) *file {
	return p.analysedSharing(source, map[string]*file{})
}

func (p *Prover) analysedSharing(source *index.Source, declaring map[string]*file) *file {
	a := p.analyzers.Get().(*analyzer.Analyzer)
	result := inspect(a, source)
	p.analyzers.Put(a)
	read := func(result analyzer.Result, refined ...analyzer.Extender) *file {
		retyped := func(retyping analyzer.Extender) analyzer.Result {
			return p.retyped(source, append([]analyzer.Extender{retyping}, refined...)...)
		}
		return newFile(p.x, source, result, retyped, p.declaring(declaring), p.facts)
	}
	f := read(result)
	if refined := f.refinements(); len(refined) > 0 {
		f = read(p.retyped(source, refined.plugin), refined.plugin)
	}
	declaring[source.Path] = f
	return f
}

func (p *Prover) declaring(declaring map[string]*file) func(codex.Member) (*file, bool) {
	return func(member codex.Member) (*file, bool) {
		path := p.x.Project().Relative(member.File().Path())
		if known, analysed := declaring[path]; analysed {
			return known, true
		}
		declared, indexed := p.x.Source(path)
		if !indexed {
			return nil, false
		}
		found := p.analysedSharing(declared, declaring)
		return found, true
	}
}

func (p *Prover) Typed(wanted map[string]Sites) (map[string]Outcomes, error) {
	typed := make(map[string]Outcomes, len(wanted))
	for _, path := range slices.Sorted(maps.Keys(wanted)) {
		answered, indexed, err := p.Outcomes(path, wanted[path])
		if err != nil {
			return nil, err
		}
		if indexed {
			typed[path] = answered
		}
	}
	return typed, nil
}

type located struct {
	branches map[Branch]ast.Expr
	matches  map[uint32]ast.Match
	ends     map[uint32]ast.Block
	loops    map[uint32]ast.Stmt
}

func (l *located) ask(asked map[Branch]bool, at []ast.Span, test Test, operand ast.Expr) {
	for _, span := range at {
		if branch := (Branch{Start: span.Start, End: span.End, Test: test}); asked[branch] {
			l.branches[branch] = operand
		}
	}
}

func binaryTest(op token.Kind) (Test, bool) {
	switch op {
	case token.Coalesce:
		return Coalesce, true
	case token.BooleanAnd, token.And:
		return And, true
	case token.BooleanOr, token.Or:
		return Or, true
	}
	return 0, false
}

func locate(source *index.Source, sites Sites) *located {
	asked := make(map[Branch]bool, len(sites.Branches))
	for _, branch := range sites.Branches {
		asked[branch] = true
	}
	wanted := func(offsets []uint32, at uint32) bool { return slices.Contains(offsets, at) }
	l := &located{branches: map[Branch]ast.Expr{}, matches: map[uint32]ast.Match{}, ends: map[uint32]ast.Block{}, loops: map[uint32]ast.Stmt{}}
	ast.Walk(source.Tree.Program(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindIf:
			statement := ast.Narrow[ast.If](n)
			l.ask(asked, []ast.Span{statement.Cond().OuterSpan()}, If, statement.Cond())
			for _, elseIf := range statement.ElseIfs().All() {
				l.ask(asked, []ast.Span{elseIf.Cond().OuterSpan()}, If, elseIf.Cond())
			}
		case ast.KindTernary:
			ternary := ast.Narrow[ast.Ternary](n)
			test := Ternary
			if ternary.Then().IsNil() {
				test = ShortTernary
			}
			l.ask(asked, []ast.Span{ternary.Span()}, test, ternary.Cond())
		case ast.KindBinary:
			binary := ast.Narrow[ast.Binary](n)
			if test, isTest := binaryTest(binary.Op()); isTest {
				l.ask(asked, []ast.Span{binary.Span()}, test, binary.Left())
			}
		case ast.KindAssign:
			if assign := ast.Narrow[ast.Assign](n); assign.Op() == token.CoalesceEqual {
				l.ask(asked, []ast.Span{assign.Span()}, Coalesce, assign.Target())
			}
		case ast.KindPropertyFetch:
			if fetch := ast.Narrow[ast.PropertyFetch](n); fetch.Nullsafe() {
				l.ask(asked, []ast.Span{fetch.Span()}, Nullsafe, fetch.Object())
			}
		case ast.KindMethodCall:
			if call := ast.Narrow[ast.MethodCall](n); call.Nullsafe() {
				l.ask(asked, []ast.Span{call.Span()}, Nullsafe, call.Object())
			}
		case ast.KindMatch:
			if at := n.Span().Start; wanted(sites.Matches, at) {
				l.matches[at] = ast.Narrow[ast.Match](n)
			}
		case ast.KindBlock:
			if at := n.Span().End; wanted(sites.Ends, at) {
				l.ends[at] = ast.Narrow[ast.Block](n)
			}
		case ast.KindForeach, ast.KindFor:
			if at := n.Span().Start; wanted(sites.Loops, at) {
				l.loops[at] = ast.Narrow[ast.Stmt](n)
			}
		}
		return true
	})
	return l
}

func (l *located) complete(path string, sites Sites) error {
	for _, offset := range sites.Matches {
		if _, found := l.matches[offset]; !found {
			return noMatch(path, offset)
		}
	}
	for _, branch := range sites.Branches {
		if _, found := l.branches[branch]; !found {
			return noBranch(path, branch)
		}
	}
	for _, offset := range sites.Ends {
		if _, found := l.ends[offset]; !found {
			return noEnd(path, offset)
		}
	}
	for _, offset := range sites.Loops {
		if _, found := l.loops[offset]; !found {
			return noLoop(path, offset)
		}
	}
	return nil
}

func sortedKeys[K interface{ ~uint32 }, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func CompareBranches(a, b Branch) int {
	return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(a.End, b.End), cmp.Compare(a.Test, b.Test))
}

func (l *located) prove(f *file) Outcomes {
	var proven Outcomes
	branches := make([]Branch, 0, len(l.branches))
	for branch := range l.branches {
		branches = append(branches, branch)
	}
	slices.SortFunc(branches, CompareBranches)
	for _, branch := range branches {
		if always, typed, decided := f.decide(branch.Test, l.branches[branch]); decided {
			proven.Branches = append(proven.Branches, Decided{Branch: branch, Always: always, Type: typed})
		}
	}
	for _, offset := range sortedKeys(l.matches) {
		if typed, exhaustive := f.exhaustive(l.matches[offset]); exhaustive {
			proven.Matches = append(proven.Matches, Impossible{Offset: offset, Type: typed})
		}
	}
	for _, offset := range sortedKeys(l.ends) {
		if typed, never := f.neverEnding(l.ends[offset]); never {
			proven.Ends = append(proven.Ends, Impossible{Offset: offset, Type: typed})
		}
	}
	for _, offset := range sortedKeys(l.loops) {
		proven.Loops = append(proven.Loops, TypedLoop{Offset: offset, Iteration: f.iteration(l.loops[offset])})
	}
	return proven
}
