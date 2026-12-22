package report

import (
	"cmp"
	"iter"
	"maps"
	"slices"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/kind"
)

type OutcomeKind struct {
	kind kind.EdgeKind
}

func NewOutcomeKind(edge kind.EdgeKind) (OutcomeKind, error) {
	if !edge.IsOutcome() {
		return OutcomeKind{}, &NotAnOutcomeError{Kind: edge}
	}
	return OutcomeKind{kind: edge}, nil
}

func (k OutcomeKind) Get() kind.EdgeKind {
	return k.kind
}

type MeasuredShape struct {
	shape cfg.LoopShape
}

func NewMeasuredShape(shape cfg.LoopShape) (MeasuredShape, error) {
	if shape == cfg.Unstructured {
		return MeasuredShape{}, &UnstructuredLoopError{}
	}
	return MeasuredShape{shape: shape}, nil
}

func (s MeasuredShape) Get() cfg.LoopShape {
	return s.shape
}

type OutcomeProbe struct {
	ID   OutcomeID
	Site cfg.OpIndex
	Kind OutcomeKind
	Line cfg.Line
	Span *Span
}

type Outcome struct {
	probe OutcomeProbe
	hits  HitSet
}

func NewOutcome(probe OutcomeProbe, hits HitSet) (Outcome, error) {
	if probe.Span != nil && !probe.Span.ContainsLine(probe.Line) {
		return Outcome{}, &LineOutsideSpanError{Line: probe.Line, Span: *probe.Span}
	}
	return Outcome{probe: probe, hits: hits}, nil
}

func (o Outcome) Probe() OutcomeProbe {
	return o.probe
}

func (o Outcome) Hits() HitSet {
	return o.hits
}

func (o Outcome) identity() uint32 {
	return uint32(o.probe.ID)
}

func (o Outcome) label() string {
	return o.probe.ID.String()
}

func (o Outcome) line() cfg.Line {
	return o.probe.Line
}

func (Outcome) collection() Collection {
	return CollectionOutcomes
}

type LoopProbe struct {
	ID   LoopID
	Site cfg.OpIndex
	Kind MeasuredShape
	Line cfg.Line
}

type Loop struct {
	probe  LoopProbe
	zero   *HitSet
	second HitSet
}

func NewLoop(probe LoopProbe, zero *HitSet, second HitSet) Loop {
	return Loop{probe: probe, zero: zero, second: second}
}

func (l Loop) Probe() LoopProbe {
	return l.probe
}

func (l Loop) Zero() (HitSet, bool) {
	if l.zero == nil {
		return HitSet{}, false
	}
	return *l.zero, true
}

func (l Loop) Second() HitSet {
	return l.second
}

func (l Loop) identity() uint32 {
	return uint32(l.probe.ID)
}

func (l Loop) label() string {
	return l.probe.ID.String()
}

func (l Loop) line() cfg.Line {
	return l.probe.Line
}

func (Loop) collection() Collection {
	return CollectionLoops
}

type identified interface {
	identity() uint32
	label() string
	collection() Collection
}

type IDSorted[T identified] struct {
	items []T
}

func NewIDSorted[T identified](items []T) (IDSorted[T], error) {
	var zero T
	err := ensureAscending(items, zero.collection(), compareIdentities[T], T.label)
	if err != nil {
		return IDSorted[T]{}, err
	}
	return IDSorted[T]{items: items}, nil
}

func compareIdentities[T identified](a, b T) int {
	return cmp.Compare(a.identity(), b.identity())
}

func (s IDSorted[T]) Items() []T {
	return slices.Clone(s.items)
}

type Function struct {
	Span     *Span
	Outcomes IDSorted[Outcome]
	Loops    IDSorted[Loop]
	Paths    *Paths
}

func (f Function) sites(key cfg.FunctionKey) iter.Seq2[HitSite, HitSet] {
	return func(yield func(HitSite, HitSet) bool) {
		for _, outcome := range f.Outcomes.items {
			if !yield(OutcomeSite{Function: key, ID: outcome.probe.ID}, outcome.hits) {
				return
			}
		}
		for _, looped := range f.Loops.items {
			if looped.zero != nil && !yield(LoopZeroSite{Function: key, ID: looped.probe.ID}, *looped.zero) {
				return
			}
			if !yield(LoopSecondSite{Function: key, ID: looped.probe.ID}, looped.second) {
				return
			}
		}
		if f.Paths == nil {
			return
		}
		for _, path := range f.Paths.taken {
			if !yield(path.site(key), path.Hits) {
				return
			}
		}
	}
}

func (f Function) resolveTests(key cfg.FunctionKey, refs testRefs) (Function, *badTestRef) {
	outcomes := make([]Outcome, len(f.Outcomes.items))
	for index, outcome := range f.Outcomes.items {
		hits, bad := outcome.hits.resolve(refs, func() HitSite {
			return OutcomeSite{Function: key, ID: outcome.probe.ID}
		})
		if bad != nil {
			return Function{}, bad
		}
		outcomes[index] = Outcome{probe: outcome.probe, hits: hits}
	}
	loops := make([]Loop, len(f.Loops.items))
	for index, looped := range f.Loops.items {
		resolved := Loop{probe: looped.probe}
		if looped.zero != nil {
			zero, bad := looped.zero.resolve(refs, func() HitSite {
				return LoopZeroSite{Function: key, ID: looped.probe.ID}
			})
			if bad != nil {
				return Function{}, bad
			}
			resolved.zero = &zero
		}
		second, bad := looped.second.resolve(refs, func() HitSite {
			return LoopSecondSite{Function: key, ID: looped.probe.ID}
		})
		if bad != nil {
			return Function{}, bad
		}
		resolved.second = second
		loops[index] = resolved
	}
	paths, bad := f.Paths.resolveTests(key, refs)
	if bad != nil {
		return Function{}, bad
	}
	return Function{Span: f.Span, Outcomes: IDSorted[Outcome]{items: outcomes}, Loops: IDSorted[Loop]{items: loops}, Paths: paths}, nil
}

func (f Function) Lines(key cfg.FunctionKey) *cfg.LineSpan {
	if f.Span != nil {
		start, _ := f.Span.Start()
		end, _ := f.Span.End()
		if span, ordered := cfg.NewLineSpan(start, end); ordered {
			return &span
		}
	}
	if closure, isClosure := key.(cfg.ClosureKey); isClosure {
		return &closure.Lines
	}
	return nil
}

type placed interface {
	identified
	line() cfg.Line
}

func keptProbes[T placed](sorted IDSorted[T], excluded func(cfg.Line) bool) IDSorted[T] {
	return IDSorted[T]{items: slices.DeleteFunc(slices.Clone(sorted.items), func(item T) bool { return excluded(item.line()) })}
}

type FileCoverage struct {
	Sha256    Sha256
	Lines     map[cfg.Line]HitSet
	Functions map[cfg.FunctionKey]Function
}

func (f FileCoverage) ExcludingLines(excluded func(cfg.Line) bool) FileCoverage {
	lines := maps.Clone(f.Lines)
	maps.DeleteFunc(lines, func(line cfg.Line, _ HitSet) bool { return excluded(line) })
	functions := make(map[cfg.FunctionKey]Function, len(f.Functions))
	for key, function := range f.Functions {
		if span := function.Lines(key); span != nil && excluded(span.Start()) {
			continue
		}
		functions[key] = Function{
			Span:     function.Span,
			Outcomes: keptProbes(function.Outcomes, excluded),
			Loops:    keptProbes(function.Loops, excluded),
			Paths:    function.Paths,
		}
	}
	return FileCoverage{Sha256: f.Sha256, Lines: lines, Functions: functions}
}

func sortedLines(lines map[cfg.Line]HitSet) []cfg.Line {
	return slices.SortedFunc(maps.Keys(lines), cfg.CompareLines)
}

func sortedKeys(functions map[cfg.FunctionKey]Function) []cfg.FunctionKey {
	return slices.SortedFunc(maps.Keys(functions), cfg.CompareFunctionKeys)
}

func (f FileCoverage) sites() iter.Seq2[HitSite, HitSet] {
	return func(yield func(HitSite, HitSet) bool) {
		for _, line := range sortedLines(f.Lines) {
			if !yield(LineSite{Line: line}, f.Lines[line]) {
				return
			}
		}
		for _, key := range sortedKeys(f.Functions) {
			for site, hits := range f.Functions[key].sites(key) {
				if !yield(site, hits) {
					return
				}
			}
		}
	}
}

func (f FileCoverage) HitSets() iter.Seq[HitSet] {
	return func(yield func(HitSet) bool) {
		for _, hits := range f.sites() {
			if !yield(hits) {
				return
			}
		}
	}
}

func (f FileCoverage) checkTests(tests int) *badTestRef {
	for site, hits := range f.sites() {
		if bad := hits.check(tests, func() HitSite { return site }); bad != nil {
			return bad
		}
	}
	return nil
}

func (f FileCoverage) resolveTests(refs testRefs) (FileCoverage, *badTestRef) {
	lines := make(map[cfg.Line]HitSet, len(f.Lines))
	for _, line := range sortedLines(f.Lines) {
		hits, bad := f.Lines[line].resolve(refs, func() HitSite { return LineSite{Line: line} })
		if bad != nil {
			return FileCoverage{}, bad
		}
		lines[line] = hits
	}
	functions := make(map[cfg.FunctionKey]Function, len(f.Functions))
	for _, key := range sortedKeys(f.Functions) {
		function, bad := f.Functions[key].resolveTests(key, refs)
		if bad != nil {
			return FileCoverage{}, bad
		}
		functions[key] = function
	}
	return FileCoverage{Sha256: f.Sha256, Lines: lines, Functions: functions}, nil
}

func checkKeys(paths PathBase, path SourcePath, file FileCoverage) error {
	if err := paths.admits(path); err != nil {
		return err
	}
	for _, key := range sortedKeys(file.Functions) {
		if named, found := key.NamedFile(); found && named.String() != path.text {
			return &KeyFileMismatchError{Path: path, Key: key}
		}
	}
	return nil
}

func validateEntry(paths PathBase, refs testRefs, path SourcePath, file FileCoverage) (FileCoverage, error) {
	if err := checkKeys(paths, path, file); err != nil {
		return FileCoverage{}, err
	}
	resolved, bad := file.resolveTests(refs)
	if bad != nil {
		return FileCoverage{}, bad.toError(path, refs.count())
	}
	return resolved, nil
}

func checkEntry(paths PathBase, tests int, path SourcePath, file FileCoverage) error {
	if err := checkKeys(paths, path, file); err != nil {
		return err
	}
	if bad := file.checkTests(tests); bad != nil {
		return bad.toError(path, tests)
	}
	return nil
}

type Report struct {
	header Header
	files  map[SourcePath]FileCoverage
}

func NewReport(header Header, files map[SourcePath]FileCoverage) (Report, error) {
	for _, path := range sortedPaths(files) {
		if err := checkEntry(header.Paths, header.Tests.Len(), path, files[path]); err != nil {
			return Report{}, err
		}
	}
	return Report{header: header, files: files}, nil
}

func sortedPaths(files map[SourcePath]FileCoverage) []SourcePath {
	return slices.SortedFunc(maps.Keys(files), CompareSourcePaths)
}

func (r Report) Header() Header {
	return r.header
}

func (r Report) Files() iter.Seq2[SourcePath, FileCoverage] {
	return func(yield func(SourcePath, FileCoverage) bool) {
		for _, path := range sortedPaths(r.files) {
			if !yield(path, r.files[path]) {
				return
			}
		}
	}
}

func (r Report) File(path SourcePath) (FileCoverage, bool) {
	file, found := r.files[path]
	return file, found
}
