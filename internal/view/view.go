package view

import (
	"iter"
	"maps"
	"math/bits"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	ratioScale     = 10_000
	percentScale   = 100
	nothingToCover = "1"
	fullPercent    = "100"
	percentSign    = "%"
	decimalPoint   = "."
	fractionDigits = 4
	zeroDigit      = "0"
	decimalBase    = 10
	Unowned        = -1
)

type Taken struct {
	tests   int
	reached bool
}

func Unreached() Taken {
	return Taken{}
}

func TakenBy(tests int) Taken {
	return Taken{tests: tests, reached: true}
}

func (t Taken) Tests() (int, bool) {
	return t.tests, t.reached
}

func (t Taken) Covered() bool {
	return t.tests > 0
}

type Branch struct {
	Line   cfg.Line
	Block  uint64
	Number uint64
	Taken  Taken
}

type Tally struct {
	Total   uint64
	Covered uint64
}

func (t *Tally) Add(covered bool) {
	t.Total++
	if covered {
		t.Covered++
	}
}

func (t *Tally) Absorb(other Tally) {
	t.Total += other.Total
	t.Covered += other.Covered
}

func (t Tally) Uncovered() uint64 {
	return t.Total - t.Covered
}

func (t Tally) scaled(scale uint64) (uint64, bool) {
	if t.Total == 0 {
		return 0, false
	}
	high, low := bits.Mul64(t.Covered, scale)
	quotient, _ := bits.Div64(high, low, t.Total)
	return quotient, true
}

func (t Tally) Ratio() string {
	permyriad, measured := t.scaled(ratioScale)
	if !measured {
		return nothingToCover
	}
	whole := strconv.FormatUint(permyriad/ratioScale, decimalBase)
	fraction := permyriad % ratioScale
	if fraction == 0 {
		return whole
	}
	digits := strconv.FormatUint(fraction, decimalBase)
	digits = strings.Repeat(zeroDigit, fractionDigits-len(digits)) + digits
	return whole + decimalPoint + strings.TrimRight(digits, zeroDigit)
}

func (t Tally) Percent() string {
	percent, measured := t.scaled(percentScale)
	if !measured {
		return fullPercent + percentSign
	}
	return strconv.FormatUint(percent, decimalBase) + percentSign
}

type Unit struct {
	class cfg.ClassRef
}

func FileUnit() Unit {
	return Unit{}
}

func ClassUnit(class cfg.ClassRef) Unit {
	return Unit{class: class}
}

func (u Unit) Class() (cfg.ClassRef, bool) {
	return u.class, u.class != nil
}

func compareUnits(a, b Unit) int {
	left, leftClass := a.Class()
	right, rightClass := b.Class()
	switch {
	case leftClass && rightClass:
		return cfg.CompareClasses(left, right)
	case leftClass == rightClass:
		return 0
	case leftClass:
		return 1
	}
	return -1
}

type FunctionView struct {
	Key       cfg.FunctionKey
	Range     *cfg.LineSpan
	Unit      Unit
	Branches  []Branch
	Tests     int
	firstLine *cfg.Line
}

func (f *FunctionView) Start() (cfg.Line, bool) {
	if f.Range == nil {
		return cfg.Line{}, false
	}
	return f.Range.Start(), true
}

func (f *FunctionView) Entry() (cfg.Line, bool) {
	if f.firstLine != nil {
		return *f.firstLine, true
	}
	return f.Start()
}

func (f *FunctionView) MemberName() string {
	switch key := f.Key.(type) {
	case cfg.MethodKey:
		return key.Method.String()
	case cfg.PropertyHookKey:
		return key.Member()
	}
	return f.Key.String()
}

type LineView struct {
	Line     cfg.Line
	Hits     *report.HitSet
	Tests    int
	Outside  []report.Bucket
	Owner    int
	Branches Tally
}

func (l *LineView) Executable() bool {
	return l.Hits != nil
}

func (l *LineView) Covered() bool {
	return l.Tests > 0
}

func testCount(tests report.TestTable, hits report.HitSet) int {
	count := 0
	for _, index := range hits.Indexes() {
		if _, isTest := tests.Test(index); isTest {
			count++
		}
	}
	return count
}

func buckets(tests report.TestTable, hits report.HitSet) []report.Bucket {
	var found []report.Bucket
	for _, index := range hits.Indexes() {
		subject, _ := tests.Subject(index)
		if bucket, isBucket := subject.(report.Bucket); isBucket {
			found = append(found, bucket)
		}
	}
	return found
}

type FileView struct {
	Path      report.SourcePath
	Location  string
	Disk      string
	Lines     []LineView
	Functions []FunctionView
}

type Totals struct {
	Lines     Tally
	Branches  Tally
	Functions Tally
}

func (t *Totals) Absorb(other Totals) {
	t.Lines.Absorb(other.Lines)
	t.Branches.Absorb(other.Branches)
	t.Functions.Absorb(other.Functions)
}

func (f *FileView) UnitOfLine(line *LineView) Unit {
	if line.Owner == Unowned {
		return FileUnit()
	}
	return f.Functions[line.Owner].Unit
}

func (f *FileView) Totals() Totals {
	return f.totals(func(Unit) bool { return true })
}

func (f *FileView) UnitTotals(unit Unit) Totals {
	return f.totals(func(other Unit) bool { return other == unit })
}

func (f *FileView) totals(wanted func(Unit) bool) Totals {
	totals := LineTotals(func(yield func(*LineView) bool) {
		for index := range f.Lines {
			line := &f.Lines[index]
			if wanted(f.UnitOfLine(line)) && !yield(line) {
				return
			}
		}
	})
	for index := range f.Functions {
		function := &f.Functions[index]
		if function.Range == nil || !wanted(function.Unit) {
			continue
		}
		totals.Functions.Add(function.Tests > 0)
	}
	return totals
}

func (f *FileView) Units() []Unit {
	units := make([]Unit, 0, len(f.Functions)+1)
	for index := range f.Functions {
		units = append(units, f.Functions[index].Unit)
	}
	for index := range f.Lines {
		units = append(units, f.UnitOfLine(&f.Lines[index]))
	}
	slices.SortFunc(units, compareUnits)
	return slices.Compact(units)
}

func LineTotals(lines iter.Seq[*LineView]) Totals {
	var totals Totals
	for line := range lines {
		if line.Executable() {
			totals.Lines.Add(line.Covered())
		}
		totals.Branches.Absorb(line.Branches)
	}
	return totals
}

type keyRange struct {
	key  cfg.FunctionKey
	span *cfg.LineSpan
}

func rangeOf(key cfg.FunctionKey, function report.Function) *cfg.LineSpan {
	if function.Span != nil {
		start, _ := function.Span.Start()
		end, _ := function.Span.End()
		if span, ordered := cfg.NewLineSpan(start, end); ordered {
			return &span
		}
	}
	if closure, isClosure := key.(cfg.ClosureKey); isClosure {
		return &closure.Lines
	}
	return nil
}

func contains(outer, inner cfg.LineSpan) bool {
	return cfg.CompareLines(outer.Start(), inner.Start()) <= 0 && cfg.CompareLines(inner.End(), outer.End()) <= 0
}

func hasLine(span cfg.LineSpan, line cfg.Line) bool {
	return cfg.CompareLines(span.Start(), line) <= 0 && cfg.CompareLines(line, span.End()) <= 0
}

func innermost(ranges []keyRange, admits func(keyRange) bool) int {
	best := Unowned
	for index, candidate := range ranges {
		if candidate.span == nil || !admits(candidate) {
			continue
		}
		if best == Unowned || deeper(*candidate.span, *ranges[best].span) {
			best = index
		}
	}
	return best
}

func deeper(candidate, current cfg.LineSpan) bool {
	if order := cfg.CompareLines(candidate.Start(), current.Start()); order != 0 {
		return order > 0
	}
	return cfg.CompareLines(candidate.End(), current.End()) < 0
}

func directUnit(key cfg.FunctionKey) (Unit, bool) {
	switch member := key.(type) {
	case cfg.MethodKey:
		return ClassUnit(member.Class), true
	case cfg.PropertyHookKey:
		return ClassUnit(member.Class), true
	case cfg.ClosureKey:
		return Unit{}, false
	}
	return FileUnit(), true
}

func units(ranges []keyRange) []Unit {
	found := make([]Unit, len(ranges))
	for index, own := range ranges {
		if unit, direct := directUnit(own.key); direct {
			found[index] = unit
			continue
		}
		if own.span == nil {
			found[index] = FileUnit()
			continue
		}
		container := innermost(ranges, func(other keyRange) bool {
			_, nested := other.key.(cfg.ClosureKey)
			return !nested && contains(*other.span, *own.span)
		})
		if container == Unowned {
			found[index] = FileUnit()
			continue
		}
		found[index], _ = directUnit(ranges[container].key)
	}
	return found
}

func taken(tests report.TestTable, lines map[cfg.Line]report.HitSet, line cfg.Line, hits report.HitSet) Taken {
	count := testCount(tests, hits)
	lineHits, executable := lines[line]
	reached := executable && testCount(tests, lineHits) > 0
	if !reached && count == 0 {
		return Unreached()
	}
	return TakenBy(count)
}

func branches(tests report.TestTable, lines map[cfg.Line]report.HitSet, ordinal uint64, function report.Function) []Branch {
	outcomeBlock := ordinal * 2
	loopBlock := outcomeBlock + 1
	var found []Branch
	for _, outcome := range function.Outcomes.Items() {
		probe := outcome.Probe()
		if !probe.Kind.Get().CountsTowardVerdict() {
			continue
		}
		found = append(found, Branch{
			Line:   probe.Line,
			Block:  outcomeBlock,
			Number: uint64(probe.ID),
			Taken:  taken(tests, lines, probe.Line, outcome.Hits()),
		})
	}
	for _, looped := range function.Loops.Items() {
		probe := looped.Probe()
		zero := uint64(probe.ID) * 2
		branch := func(number uint64, hits report.HitSet) Branch {
			return Branch{Line: probe.Line, Block: loopBlock, Number: number, Taken: taken(tests, lines, probe.Line, hits)}
		}
		if hits, measured := looped.Zero(); measured {
			found = append(found, branch(zero, hits))
		}
		found = append(found, branch(zero+1, looped.Second()))
	}
	return found
}

func Of(paths report.PathBase, tests report.TestTable, path report.SourcePath, file report.FileCoverage) FileView {
	keys := slices.SortedFunc(maps.Keys(file.Functions), cfg.CompareFunctionKeys)
	ranges := make([]keyRange, len(keys))
	for index, key := range keys {
		ranges[index] = keyRange{key: key, span: rangeOf(key, file.Functions[key])}
	}
	owners := units(ranges)
	branchLines := make(map[cfg.Line]Tally)
	functions := make([]FunctionView, len(keys))
	for index, key := range keys {
		found := branches(tests, file.Lines, uint64(index), file.Functions[key])
		for _, branch := range found {
			tally := branchLines[branch.Line]
			tally.Add(branch.Taken.Covered())
			branchLines[branch.Line] = tally
		}
		functions[index] = FunctionView{Key: key, Range: ranges[index].span, Unit: owners[index], Branches: found}
	}
	numbers := slices.Collect(maps.Keys(file.Lines))
	for line := range branchLines {
		if _, executable := file.Lines[line]; !executable {
			numbers = append(numbers, line)
		}
	}
	slices.SortFunc(numbers, cfg.CompareLines)
	functionTests := make([]map[report.TestIndex]struct{}, len(functions))
	lines := make([]LineView, len(numbers))
	for position, line := range numbers {
		view := LineView{
			Line:     line,
			Owner:    innermost(ranges, func(candidate keyRange) bool { return hasLine(*candidate.span, line) }),
			Branches: branchLines[line],
		}
		if hits, executable := file.Lines[line]; executable {
			view.Hits = &hits
			view.Tests = testCount(tests, hits)
			view.Outside = buckets(tests, hits)
			if owner := view.Owner; owner != Unowned {
				if functionTests[owner] == nil {
					functionTests[owner] = make(map[report.TestIndex]struct{})
				}
				for _, index := range hits.Indexes() {
					if _, isTest := tests.Test(index); isTest {
						functionTests[owner][index] = struct{}{}
					}
				}
				if functions[owner].firstLine == nil {
					functions[owner].firstLine = &line
				}
			}
		}
		lines[position] = view
	}
	for index := range functions {
		functions[index].Tests = len(functionTests[index])
	}
	return FileView{
		Path:      path,
		Location:  paths.Location(path),
		Disk:      paths.DiskPath(path),
		Lines:     lines,
		Functions: functions,
	}
}
