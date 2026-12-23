package consumers

import (
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	inferenceRounds = 4
	lastRound       = inferenceRounds - 1
	unsettled       = inferenceRounds
)

type inferredType struct {
	typ   types.Type
	asked map[memberRef]bool
	depth int
}

type inferredBody struct {
	once sync.Once
	path string
	read atomic.Pointer[inferredType]
}

type inferenceRound struct {
	read     sync.Map
	answered sync.Map
	readers  sync.Pool
}

type inferredReturns struct {
	s       *Searcher
	h       *index.Hierarchy
	callees []analyzer.Callee
	rounds  [inferenceRounds]inferenceRound
	from    *inferredReturns
	touched func(*index.Source) bool
	failed  sync.Map
}

func (r *inferredReturns) fail(path string, err error) {
	r.failed.LoadOrStore(Untyped{Path: path, Error: err.Error()}, true)
}

func (r *inferredReturns) failures() []Untyped {
	var failures []Untyped
	r.failed.Range(func(failure, _ any) bool {
		failures = append(failures, failure.(Untyped))
		return true
	})
	return failures
}

func (s *Searcher) returnedTypes() analyzer.Extensions {
	returned := s.returned()
	return inferredPlugin(returned.callees, func(callee memberRef) types.Type { return returned.answer(callee, lastRound).typ })()
}

func (s *Searcher) inferReturns() *inferredReturns {
	h := s.x.Hierarchy()
	var callees []analyzer.Callee
	for _, source := range s.x.Sources() {
		if _, template := s.x.Views().Template(source.Path); template {
			continue
		}
		for d := range ownBodies(source) {
			if refinable(h, d.member) {
				callees = append(callees, analyzer.Callee{Class: d.class, Name: d.member.Name()})
			}
		}
	}
	return s.returnsOver(callees)
}

func (s *Searcher) returnsOver(callees []analyzer.Callee) *inferredReturns {
	r := &inferredReturns{s: s, h: s.x.Hierarchy(), callees: callees}
	for round := range r.rounds {
		r.rounds[round].readers.New = func() any { return r.newBodyReader(round) }
	}
	return r
}

func (s *Searcher) infers(returns *inferredReturns) {
	s.returned = func() *inferredReturns { return returns }
	s.analyzers = s.analyzersWith()
}

func (s *Searcher) reinferReturns(touched func(*index.Source) bool, names index.Names) {
	before := s.returned()
	after := s.returnsOver(before.callees)
	after.from, after.touched = before, oncePerSource(touched)
	after.differing(before.all(), names)
	after.from = nil
	s.infers(after)
}

func (s *Searcher) shareReturns(donor *Searcher, touched func(*index.Source) bool, names index.Names) index.Names {
	given, own := donor.returned(), s.inferReturns()
	touched = oncePerSource(touched)
	own.from, own.touched = given, touched
	paths := map[string]bool{}
	for _, side := range []*Searcher{s, donor} {
		for _, source := range side.x.Sources() {
			if touched(source) {
				paths[source.Path] = true
			}
		}
	}
	moved := own.moved(given, slices.Sorted(maps.Keys(paths)))
	if len(moved) == 0 {
		s.infers(given)
		return moved
	}
	own.differing(given.all(), names)
	s.infers(own)
	s.spread(moved)
	return moved
}

func oncePerSource(decide func(*index.Source) bool) func(*index.Source) bool {
	var decided sync.Map
	return func(source *index.Source) bool {
		if known, ok := decided.Load(source.Path); ok {
			return known.(bool)
		}
		known, _ := decided.LoadOrStore(source.Path, decide(source))
		return known.(bool)
	}
}

func (s *Searcher) spread(moved index.Names) {
	pending := s.x.Sources()
	for grown := 0; grown < len(moved); {
		grown = len(moved)
		var left []*index.Source
		for _, source := range pending {
			if !moved.MentionedIn(source.Src) {
				left = append(left, source)
				continue
			}
			s.addInferred(source, moved)
		}
		pending = left
	}
}

func (s *Searcher) addInferred(source *index.Source, into index.Names) {
	for d := range ownBodies(source) {
		if refinable(s.x.Hierarchy(), d.member) {
			into.Add(d.member.Name())
		}
	}
}

func (r *inferredReturns) known(body memberRef, round int) (*inferredType, bool) {
	for k := range r.rounds {
		found, ok := r.rounds[k].read.Load(body)
		if !ok {
			continue
		}
		if read := found.(*inferredBody).read.Load(); read != nil && (k == round || read.depth <= min(k, round)) {
			return read, true
		}
	}
	return nil, false
}

func (r *inferredReturns) returnedBy(source *index.Source, declared ownBody, round int) *inferredType {
	at := refOf(declared.class, declared.member.Name())
	if known, ok := r.known(at, round); ok {
		return known
	}
	found, _ := r.rounds[round].read.LoadOrStore(at, &inferredBody{path: source.Path})
	body := found.(*inferredBody)
	body.once.Do(func() { body.read.Store(r.settled(r.reading(source, declared, at, round), round)) })
	return body.read.Load()
}

func (r *inferredReturns) reading(source *index.Source, declared ownBody, at memberRef, round int) *inferredType {
	if r.from != nil && !r.touched(source) {
		if known, ok := r.from.known(at, round); ok && r.agrees(known.asked, round) {
			return &inferredType{typ: known.typ, asked: known.asked}
		}
	}
	if block, ok := bodyAt(source, declared.member.Span()); !ok || !traceable(block) {
		return &inferredType{}
	}
	readers := &r.rounds[round].readers
	reader := readers.Get().(*bodyReader)
	defer readers.Put(reader)
	return reader.read(source, declared.member)
}

func (r *inferredReturns) agrees(asked map[memberRef]bool, round int) bool {
	if round == 0 {
		return true
	}
	for callee := range asked {
		if !sameType(r.answer(callee, round-1).typ, r.from.answer(callee, round-1).typ) {
			return false
		}
	}
	return true
}

func (r *inferredReturns) settled(read *inferredType, round int) *inferredType {
	for callee := range read.asked {
		if round == 0 {
			read.depth = unsettled
			return read
		}
		read.depth = max(read.depth, min(r.answer(callee, round-1).depth+1, unsettled))
	}
	return read
}

type placedType struct {
	path  string
	body  memberRef
	round int
	read  *inferredType
}

func (r *inferredReturns) all() []placedType {
	var found []placedType
	for round := range r.rounds {
		r.rounds[round].read.Range(func(at, held any) bool {
			body := held.(*inferredBody)
			if read := body.read.Load(); read != nil {
				found = append(found, placedType{path: body.path, body: at.(memberRef), round: round, read: read})
			}
			return true
		})
	}
	return found
}

func (r *inferredReturns) at(path string, body memberRef, round int) types.Type {
	if source, ok := r.s.x.Source(path); ok {
		for declared := range ownBodies(source) {
			if refOf(declared.class, declared.member.Name()) == body && refinable(r.h, declared.member) {
				return r.returnedBy(source, declared, round).typ
			}
		}
	}
	return types.Type{}
}

func (r *inferredReturns) differing(before []placedType, into index.Names) {
	differs := make([]bool, len(before))
	parallel.For(len(before), func(i int) {
		b := before[i]
		differs[i] = !sameType(b.read.typ, r.at(b.path, b.body, b.round))
	})
	for i, b := range before {
		if differs[i] {
			into.Add(b.body.method)
		}
	}
}

func (r *inferredReturns) moved(other *inferredReturns, paths []string) index.Names {
	moved, called := index.Names{}, index.Names{}
	for _, callee := range slices.Concat(r.callees, other.callees) {
		called.Add(callee.Name)
	}
	for _, path := range paths {
		if !slices.Equal(r.s.declaredReturns(path), other.s.declaredReturns(path)) {
			r.s.addCalled(path, called, moved)
			other.s.addCalled(path, called, moved)
			continue
		}
		source, ok := r.s.x.Source(path)
		if !ok {
			continue
		}
		for declared := range ownBodies(source) {
			body := refOf(declared.class, declared.member.Name())
			if refinable(r.h, declared.member) && !r.repeats(other, path, body) {
				moved.Add(declared.member.Name())
			}
		}
	}
	return moved
}

func (s *Searcher) addCalled(path string, called, into index.Names) {
	source, ok := s.x.Source(path)
	if !ok {
		return
	}
	for declared := range ownBodies(source) {
		if name := declared.member.Name(); called.MentionedIn(name) {
			into.Add(name)
		}
	}
}

func (r *inferredReturns) repeats(other *inferredReturns, path string, body memberRef) bool {
	for round := range r.rounds {
		if !sameType(r.at(path, body, round), other.at(path, body, round)) {
			return false
		}
	}
	return true
}

func (s *Searcher) declaredReturns(path string) []string {
	source, ok := s.x.Source(path)
	if !ok {
		return nil
	}
	var found []string
	for d := range ownBodies(source) {
		found = append(found, fmt.Sprint(d.class, token.TextDoubleColon, d.member.Name(), d.member.Flags(), d.member.Type()))
	}
	return found
}

func sameType(a, b types.Type) bool {
	if a.IsNil() || b.IsNil() {
		return a.IsNil() == b.IsNil()
	}
	return types.Compare(a, b) == 0
}

func refinable(h *index.Hierarchy, member codex.Member) bool {
	declared := member.Type()
	return declared.IsNil() || anyAtom(declared, func(atom types.Type) bool {
		switch atom.Kind() {
		case types.KindArray, types.KindList:
			return atom.Value().IsNil() || isMixed(atom.Value())
		case types.KindNamed:
			k, ok := h.Class(atom.Class())
			return ok && atom.Len() == 0 && extension.Generic(k)
		}
		return false
	})
}

func (r *inferredReturns) answer(callee memberRef, round int) inferredType {
	memo := &r.rounds[round].answered
	if known, ok := memo.Load(callee); ok {
		return known.(inferredType)
	}
	known, _ := memo.LoadOrStore(callee, r.joined(callee, round))
	return known.(inferredType)
}

func (r *inferredReturns) joined(callee memberRef, round int) inferredType {
	if callee.class == "" {
		function, ok := r.h.Codebase().Function(callee.method)
		if !ok {
			return inferredType{}
		}
		return r.returned(ownBody{member: function}, round)
	}
	declared, ok := r.h.Lookup(target.Method, callee.class, callee.method)
	if !ok {
		return inferredType{}
	}
	implementations, ok := r.h.Implementations(callee.class, callee.method)
	if !ok || slices.ContainsFunc(implementations, func(run codex.Lookup) bool { return run.Member().Type().IsNil() && !r.h.Owns(run.Member()) }) {
		return inferredType{}
	}
	var found inferredType
	returned := make([]types.Type, len(implementations))
	for i, run := range implementations {
		body := r.returned(ownBody{class: run.Declaring().Name(), member: run.Member()}, round)
		found.depth = max(found.depth, body.depth)
		if body.typ.IsNil() {
			return found
		}
		returned[i] = body.typ
	}
	switch len(returned) {
	case 0:
		return inferredType{}
	case 1:
		found.typ = returned[0]
	default:
		joined := types.NewArena()
		joined.NormalizeAgainst(r.h.Codebase())
		found.typ = joined.Union(returned...)
		joined.Freeze()
	}
	found.typ = refining(r.h, declared.Member(), found.typ)
	return found
}

func (r *inferredReturns) returned(run ownBody, round int) inferredType {
	declared := inferredType{typ: run.member.Type()}
	if !refinable(r.h, run.member) {
		return declared
	}
	source, ok := r.s.x.Source(r.s.x.Project().Relative(run.member.File().Path()))
	if !ok {
		return declared
	}
	read := r.returnedBy(source, run, round)
	declared.depth = read.depth
	if typ := refining(r.h, run.member, read.typ); !typ.IsNil() {
		declared.typ = typ
	}
	return declared
}

func refining(h *index.Hierarchy, member codex.Member, returned types.Type) types.Type {
	declared := member.Type()
	if declared.IsNil() || returned.IsNil() || types.NewChecker(h.Codebase()).Contains(declared, returned) {
		return returned
	}
	return types.Type{}
}

type bodyReader struct {
	returns  *inferredReturns
	round    int
	analyzer *analyzer.Analyzer
	asked    map[memberRef]bool
}

func (r *inferredReturns) newBodyReader(round int) *bodyReader {
	reader := &bodyReader{returns: r, round: round}
	reader.analyzer = r.s.analyzerWith(r.s.extenders(inferredPlugin(r.callees, reader.answer)))
	return reader
}

func (r *bodyReader) answer(callee memberRef) types.Type {
	if !r.asked[callee] {
		r.asked[memberRef{class: strings.Clone(callee.class), method: strings.Clone(callee.method)}] = true
	}
	if r.round == 0 {
		return types.Type{}
	}
	return r.returns.answer(callee, r.round-1).typ
}

func inferredPlugin(callees []analyzer.Callee, answer func(memberRef) types.Type) analyzer.Extender {
	return func() analyzer.Extensions {
		return analyzer.Extensions{ReturnTypes: extension.ReturnTypes([]extension.Return{{On: callees, Of: func(call analyzer.Call) (types.Type, bool) {
			inferred := answer(refOf(call.Callee.Class, call.Callee.Name))
			if inferred.IsNil() {
				return types.Type{}, false
			}
			return call.Arena.Map(inferred, extension.Late(call.Receiver)), true
		}}})}
	}
}

func (r *bodyReader) read(source *index.Source, member codex.Member) *inferredType {
	r.asked = map[memberRef]bool{}
	read := &inferredType{asked: r.asked}
	isolated, err := index.Reparse(source, source.Isolated(member.Span()))
	if err != nil {
		r.returns.fail(source.Path, err)
		return read
	}
	isolated.Scan = source.Scan
	if _, result := inspectWith(isolated, r.analyzer); result != nil {
		if block, ok := bodyAt(isolated, member.Span()); ok {
			kept := types.NewArena()
			kept.NormalizeAgainst(r.returns.h.Codebase())
			read.typ = returnedBy(kept, block, result)
			kept.Freeze()
		}
	}
	if err := isolated.Tree.Close(); err != nil {
		r.returns.fail(source.Path, err)
	}
	return read
}

func bodyAt(source *index.Source, declaration ast.Span) (ast.Block, bool) {
	var found ast.Block
	ast.Walk(source.Tree.Program().Node(), func(n ast.Node) bool {
		if n.Span() == declaration {
			switch n.Kind() {
			case ast.KindMethod:
				found = ast.Narrow[ast.Method](n).Body()
			case ast.KindFunctionDecl:
				found = ast.Narrow[ast.FunctionDecl](n).Body()
			}
		}
		return found.IsNil() && n.Span().Start <= declaration.Start && declaration.End <= n.Span().End
	})
	return found, !found.IsNil()
}

type ownBody struct {
	class  string
	member codex.Member
}

func ownBodies(source *index.Source) iter.Seq[ownBody] {
	return func(yield func(ownBody) bool) {
		for class := range source.Scan.Classes() {
			for member := range class.Members() {
				if member.Kind() == symbols.Method && !yield(ownBody{class: class.Name(), member: member}) {
					return
				}
			}
		}
		for function := range source.Scan.Functions() {
			if !yield(ownBody{member: function}) {
				return
			}
		}
	}
}

func returnedBy(dst *types.Arena, block ast.Block, result *analyzer.Result) types.Type {
	values := returnsOf(block.Node())
	returned := make([]types.Type, 0, len(values)+1)
	for _, value := range values {
		typ := result.TypeOf(value.ID())
		if typ.IsNil() || types.HasTemplate(typ) || anyAtom(typ, isMixed) {
			return types.Type{}
		}
		returned = append(returned, typ)
	}
	if mayReturnNothing(block) {
		returned = append(returned, dst.Null())
	}
	joined := dst.Union(returned...)
	if joined.Kind() == types.KindNever {
		return types.Type{}
	}
	return joined
}

func isMixed(atom types.Type) bool { return atom.Kind() == types.KindMixed }

func traceable(block ast.Block) bool {
	if len(returnsOf(block.Node())) == 0 {
		return false
	}
	found := false
	ast.Walk(block.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindAssign:
			found = found || ast.Narrow[ast.Assign](n).ByRef()
		case ast.KindArrayItem:
			found = found || ast.Narrow[ast.ArrayItem](n).ByRef()
		case ast.KindClosureUse:
			found = found || ast.Narrow[ast.ClosureUse](n).ByRef()
		case ast.KindForeach:
			found = found || ast.Narrow[ast.Foreach](n).ByRef()
		}
		return !found
	})
	codex.WalkOwnCode(block.Node(), func(n ast.Node) bool {
		found = found || n.Kind() == ast.KindYield || n.Kind() == ast.KindYieldFrom
		return !found && n.Kind() != ast.KindClosure && n.Kind() != ast.KindArrowFunction
	})
	return !found
}

func mayReturnNothing(block ast.Block) bool {
	bare := false
	codex.WalkOwnCode(block.Node(), func(n ast.Node) bool {
		if returned, ok := ast.As[ast.Return](n); ok {
			bare = bare || returned.Value().IsNil()
		}
		return n.Kind() != ast.KindClosure && n.Kind() != ast.KindArrowFunction
	})
	return bare || !leaves(block)
}

func leaves(block ast.Block) bool {
	var last ast.Stmt
	for _, statement := range block.Stmts().All() {
		last = statement
	}
	if last.IsNil() {
		return false
	}
	if expression, ok := ast.As[ast.ExprStmt](last); ok {
		return expression.Expr().Kind() == ast.KindThrow
	}
	return last.Kind() == ast.KindReturn
}
