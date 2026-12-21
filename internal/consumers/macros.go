package consumers

import (
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/parallel"
)

const macroCallback = 1

type macroClosure struct {
	name      string
	receivers []string
	untyped   []bool
}

func (c *collector) macroClosure(name string, receivers Classes, callback ast.Expr) {
	var params ast.Nodes[ast.Param]
	switch callback.Kind() {
	case ast.KindClosure:
		params = ast.Narrow[ast.Closure](callback).Params()
	case ast.KindArrowFunction:
		params = ast.Narrow[ast.ArrowFunction](callback).Params()
	default:
		return
	}
	untyped := make([]bool, params.Len())
	for i, param := range params.All() {
		untyped[i] = param.Type().IsNil() && !param.ByRef() && !param.Variadic()
	}
	if slices.Contains(untyped, true) {
		c.registered.macros = append(c.registered.macros, macroClosure{name: strings.ToLower(name), receivers: receivers.Known, untyped: untyped})
	}
}

type observed struct {
	unseen bool
	calls  [][]types.Type
}

func (o observed) at(arena *types.Arena, position int) types.Type {
	supplied := make([]types.Type, len(o.calls))
	for i, call := range o.calls {
		if position >= len(call) || call[position].IsNil() {
			return types.Type{}
		}
		supplied[i] = call[position]
	}
	if o.unseen || len(supplied) == 0 {
		return types.Type{}
	}
	return arena.Union(supplied...)
}

type macroCalls struct {
	source      *index.Source
	result      *analyzer.Result
	wanted      map[string]bool
	registering map[ast.NodeID]bool
	found       map[string]*observed
}

func (m *macroCalls) of(name string) (*observed, bool) {
	name = strings.ToLower(name)
	if !m.wanted[name] {
		return nil, false
	}
	seen, ok := m.found[name]
	if !ok {
		seen = &observed{}
		m.found[name] = seen
	}
	return seen, true
}

func (m *macroCalls) visit(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		m.called(call.Name(), call.Args(), partiallyApplied(call.Expr()))
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](n)
		m.called(call.Name(), call.Args(), partiallyApplied(call.Expr()))
	case ast.KindLiteral:
		literal := ast.Narrow[ast.Literal](n).Expr()
		text, ok := ast.StringValue(literal, m.source.Src)
		if !ok || m.registering[literal.ID()] {
			break
		}
		if seen, ok := m.of(text); ok {
			seen.unseen = true
		}
	}
	return true
}

func (m *macroCalls) called(callee ast.Expr, args ast.ArgList, partial bool) {
	name, ok := memberName(callee, m.source.Src)
	if !ok {
		return
	}
	if strings.EqualFold(name, methodMacro) && args.Args().Len() > 0 {
		m.registering[args.Args().At(0).Value().ID()] = true
		return
	}
	seen, ok := m.of(name)
	if !ok {
		return
	}
	seen.unseen = seen.unseen || partial
	var supplied []types.Type
	for _, arg := range args.Args().All() {
		if arg.Unpack() || !arg.Name().IsNil() {
			break
		}
		supplied = append(supplied, m.portable(arg.Value()))
	}
	seen.calls = append(seen.calls, supplied)
}

func (m *macroCalls) portable(value ast.Expr) types.Type {
	if m.result == nil {
		return types.Type{}
	}
	t := m.result.TypeOf(value.ID())
	if t.IsNil() || anyAtom(t, func(atom types.Type) bool {
		return atom.Kind() == types.KindTemplate || atom.Kind() == types.KindNamed && atom.Late() != types.Exact
	}) {
		return types.Type{}
	}
	return t
}

type closureKey struct{ path, name string }

type macroParameters struct {
	arena    *types.Arena
	supplied map[closureKey][]types.Type
	callees  []analyzer.Callee
}

func (m macroParameters) plugin() analyzer.Extensions {
	return analyzer.Extensions{ClosureParams: []analyzer.ClosureParamsExtension{m}}
}

func (m macroParameters) Callees() []analyzer.Callee { return m.callees }

func (m macroParameters) ClosureParams(c analyzer.Call, arg int) ([]types.Type, bool) {
	if arg != macroCallback || len(c.Args) == 0 {
		return nil, false
	}
	name, ok := literalText(c.Args[0])
	if !ok {
		return nil, false
	}
	supplied, ok := m.supplied[closureKey{path: c.File().Scan.Path(), name: strings.ToLower(name)}]
	if !ok {
		return nil, false
	}
	params := make([]types.Type, len(supplied))
	for i, t := range supplied {
		if t.IsNil() {
			params[i] = c.Arena.Mixed(types.MixedAny)
			continue
		}
		params[i] = c.Arena.Import(t)
	}
	return params, true
}

func (s *Searcher) narrowed(registering []int, mixed mixedMethods) map[int]*facts {
	narrowed := map[int]*facts{}
	analyzers := s.analyzers
	if parameters := s.macroParameters(registering); len(parameters.supplied) > 0 {
		analyzers = s.analyzersWith(parameters.plugin)
		for at := range parameters.supplied {
			if i, ok := s.holding(at.path); ok {
				narrowed[i] = nil
			}
		}
	}
	for method := range mixed {
		class, ok := s.x.Hierarchy().Class(method.class)
		if !ok {
			continue
		}
		if i, ok := s.holding(class.Decl().File().Path()); ok {
			narrowed[i] = nil
		}
	}
	files := slices.Sorted(maps.Keys(narrowed))
	found := make([]*facts, len(files))
	parallel.For(len(files), func(at int) { found[at] = s.analyse(s.x.Sources()[files[at]], analyzers, mixed) })
	for at, i := range files {
		narrowed[i] = found[at]
	}
	return narrowed
}

func (s *Searcher) holding(abs string) (int, bool) {
	return s.x.Position(s.x.Project().Relative(abs))
}

func (s *Searcher) macroParameters(registering []int) macroParameters {
	wanted := map[string]bool{}
	for _, i := range registering {
		for _, m := range s.facts(i).registered.macros {
			wanted[m.name] = true
		}
	}
	parameters := macroParameters{arena: types.NewArena(), supplied: map[closureKey][]types.Type{}}
	if len(wanted) == 0 {
		return parameters
	}
	calls := s.macroCalls(parameters.arena, wanted)
	callees := map[analyzer.Callee]bool{}
	for _, i := range registering {
		for _, m := range s.facts(i).registered.macros {
			supplied := make([]types.Type, len(m.untyped))
			for position, untyped := range m.untyped {
				if untyped {
					supplied[position] = calls[m.name].at(parameters.arena, position)
				}
			}
			if !slices.ContainsFunc(supplied, func(t types.Type) bool { return !t.IsNil() }) {
				continue
			}
			parameters.supplied[closureKey{path: s.x.Sources()[i].Abs, name: m.name}] = supplied
			for _, class := range m.receivers {
				callees[analyzer.Callee{Class: class, Name: methodMacro}] = true
			}
		}
	}
	parameters.arena.Freeze()
	parameters.callees = slices.Collect(maps.Keys(callees))
	return parameters
}

func (s *Searcher) macroCalls(arena *types.Arena, wanted map[string]bool) map[string]observed {
	var mentioning []int
	for i := range s.x.Sources() {
		if mentions(s.lowered[i], wanted) {
			mentioning = append(mentioning, i)
		}
	}
	read := make([]macroCalls, len(mentioning))
	parallel.For(len(mentioning), func(at int) {
		source := s.x.Sources()[mentioning[at]]
		read[at] = macroCalls{source: source, wanted: wanted, registering: map[ast.NodeID]bool{}, found: map[string]*observed{}}
		_, read[at].result = s.inspect(source, s.analyzers)
		ast.Walk(source.Tree.Program().Node(), read[at].visit)
	})
	merged := map[string]observed{}
	for _, file := range read {
		for name, seen := range file.found {
			total := merged[name]
			total.unseen = total.unseen || seen.unseen
			for _, call := range seen.calls {
				imported := make([]types.Type, len(call))
				for i, t := range call {
					if !t.IsNil() {
						imported[i] = arena.Import(t)
					}
				}
				total.calls = append(total.calls, imported)
			}
			merged[name] = total
		}
	}
	return merged
}
