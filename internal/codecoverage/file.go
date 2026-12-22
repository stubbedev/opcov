package codecoverage

import (
	"maps"
	"math/big"
	"strconv"

	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
	"github.com/stubbedev/opcov/internal/view"
)

const (
	fullCoverage      = 100
	percent           = 100
	crapSafeCoverage  = 95
	crapExponent      = 3
	bigFloatPrecision = 2048
)

type Measured struct {
	Lines      view.Tally
	Branches   view.Tally
	Paths      view.Tally
	Complexity int
	Coverage   float64
	Crap       string
}

func (m Measured) Tested() bool {
	return m.Coverage == fullCoverage
}

type Method struct {
	analysis.Method
	Measured
}

type UnitKind uint8

const (
	ClassUnit UnitKind = iota
	TraitUnit
)

type Unit struct {
	Kind      UnitKind
	Name      string
	Namespace string
	StartLine int
	Methods   []Method
	Measured
}

func (u *Unit) counted() bool {
	for _, method := range u.Methods {
		if method.Lines.Total > 0 {
			return true
		}
	}
	return false
}

type Function struct {
	analysis.Function
	Measured
}

type File struct {
	Data      Data
	Classes   []Unit
	Traits    []Unit
	Functions []Function
	Lines     view.Tally
	Branches  view.Tally
	Paths     view.Tally
	Code      analysis.LinesOfCode
}

func ratio(tally view.Tally) float64 {
	return float64(tally.Covered) / float64(tally.Total) * percent
}

func lineCoverage(lines view.Tally) float64 {
	if lines.Total == 0 {
		return fullCoverage
	}
	return ratio(lines)
}

func ratioOrNone(tally view.Tally) float64 {
	if tally.Total == 0 {
		return 0
	}
	return ratio(tally)
}

func cube(value float64) float64 {
	exact := new(big.Float).SetPrec(bigFloatPrecision).SetFloat64(value)
	product := new(big.Float).SetPrec(bigFloatPrecision).Mul(exact, exact)
	product.Mul(product, exact)
	rounded, _ := product.Float64()
	return rounded
}

func crapIndex(complexity int, coverage float64) string {
	switch {
	case coverage == 0:
		return strconv.Itoa(complexity*complexity + complexity)
	case coverage >= crapSafeCoverage:
		return strconv.Itoa(complexity)
	}
	squared := float64(complexity * complexity)
	return fixed(squared*cube(1-coverage/percent) + float64(complexity))
}

func (m *Measured) settle() {
	lines := lineCoverage(m.Lines)
	m.Coverage = lines
	if branches := ratioOrNone(m.Branches); branches > 0 {
		m.Coverage = branches
	}
	crapCoverage := lines
	if paths := ratioOrNone(m.Paths); paths > 0 {
		crapCoverage = paths
	}
	m.Crap = crapIndex(m.Complexity, crapCoverage)
}

func (f FunctionCoverage) tallies() (branches, paths view.Tally) {
	for _, branch := range f.Branches {
		branches.Add(len(branch.Hits) > 0)
	}
	for _, path := range f.Paths {
		paths.Add(len(path.Hits) > 0)
	}
	return branches, paths
}

type lineOwners map[int][]*view.Tally

func (o lineOwners) claim(start, end int, owners ...*view.Tally) {
	for line := start; line <= end; line++ {
		o[line] = owners
	}
}

func units(kind UnitKind, found []analysis.Unit, functions map[string]FunctionCoverage, owners lineOwners, file *File) []Unit {
	measured := make([]Unit, len(found))
	for index, unit := range found {
		measured[index] = Unit{Kind: kind, Name: unit.NamespacedName, Namespace: unit.Namespace, StartLine: unit.StartLine, Methods: make([]Method, len(unit.Methods))}
		for position, method := range unit.Methods {
			branches, paths := functions[unit.NamespacedName+methodArrow+method.Name].tallies()
			measured[index].Methods[position] = Method{Method: method, Measured: Measured{Branches: branches, Paths: paths, Complexity: method.Complexity}}
			measured[index].Branches.Absorb(branches)
			measured[index].Paths.Absorb(paths)
			file.Branches.Absorb(branches)
			file.Paths.Absorb(paths)
		}
	}
	for index := range measured {
		for position := range measured[index].Methods {
			method := &measured[index].Methods[position]
			owners.claim(method.StartLine, method.EndLine, &measured[index].Lines, &method.Lines)
		}
	}
	return measured
}

func NewFile(data Data, found analysis.Result) File {
	functions := make(map[string]FunctionCoverage, len(data.Functions))
	for _, function := range data.Functions {
		functions[function.Name] = function
	}
	file := File{Data: data, Code: found.Lines}
	owners := make(lineOwners)
	file.Classes = units(ClassUnit, found.Classes, functions, owners, &file)
	file.Traits = units(TraitUnit, found.Traits, functions, owners, &file)
	file.Functions = make([]Function, len(found.Functions))
	for index, function := range found.Functions {
		branches, paths := functions[function.NamespacedName].tallies()
		file.Functions[index] = Function{Function: function, Measured: Measured{Branches: branches, Paths: paths, Complexity: function.Complexity}}
		file.Branches.Absorb(branches)
		file.Paths.Absorb(paths)
		owners.claim(function.StartLine, function.EndLine, &file.Functions[index].Lines)
	}
	for _, line := range data.Lines {
		if line.Dead || line.Number > found.Lines.Lines {
			continue
		}
		executed := len(line.Hits) > 0
		file.Lines.Add(executed)
		for _, owner := range owners[line.Number] {
			owner.Add(executed)
		}
	}
	settleUnits(file.Traits)
	settleUnits(file.Classes)
	for index := range file.Functions {
		file.Functions[index].settle()
	}
	return file
}

func settleUnits(units []Unit) {
	for index := range units {
		unit := &units[index]
		for position := range unit.Methods {
			unit.Methods[position].settle()
			unit.Complexity += unit.Methods[position].Measured.Complexity
		}
		unit.settle()
	}
}

type Totals struct {
	Code               analysis.LinesOfCode
	Lines              view.Tally
	Branches           view.Tally
	Paths              view.Tally
	Classes            view.Tally
	Traits             view.Tally
	Methods            view.Tally
	Functions          view.Tally
	WithoutBranchData  int
	Files              int
	classComplexity    map[string]int
	traitComplexity    map[string]int
	functionComplexity map[string]int
}

func unitTotals(units []Unit, kinds *view.Tally, methods *view.Tally, complexity map[string]int) {
	for index := range units {
		unit := &units[index]
		complexity[unit.Name] = unit.Complexity
		if unit.counted() {
			kinds.Total++
		}
		if unit.Lines.Total > 0 && unit.Tested() {
			kinds.Covered++
		}
		for _, method := range unit.Methods {
			if method.Lines.Total > 0 {
				methods.Add(method.Tested())
			}
		}
	}
}

func (f *File) Totals() Totals {
	totals := Totals{
		Code:               f.Code,
		Lines:              f.Lines,
		Branches:           f.Branches,
		Paths:              f.Paths,
		Files:              1,
		classComplexity:    make(map[string]int, len(f.Classes)),
		traitComplexity:    make(map[string]int, len(f.Traits)),
		functionComplexity: make(map[string]int, len(f.Functions)),
	}
	if len(f.Data.Functions) == 0 {
		totals.WithoutBranchData = 1
	}
	unitTotals(f.Classes, &totals.Classes, &totals.Methods, totals.classComplexity)
	unitTotals(f.Traits, &totals.Traits, &totals.Methods, totals.traitComplexity)
	for _, function := range f.Functions {
		totals.Functions.Add(function.Tested())
		totals.functionComplexity[function.NamespacedName] = function.Measured.Complexity
	}
	return totals
}

func (t *Totals) Absorb(other Totals) {
	t.Code.Lines += other.Code.Lines
	t.Code.Comments += other.Code.Comments
	t.Code.NonComment += other.Code.NonComment
	for _, pair := range [][2]*view.Tally{
		{&t.Lines, &other.Lines},
		{&t.Branches, &other.Branches},
		{&t.Paths, &other.Paths},
		{&t.Classes, &other.Classes},
		{&t.Traits, &other.Traits},
		{&t.Methods, &other.Methods},
		{&t.Functions, &other.Functions},
	} {
		pair[0].Absorb(*pair[1])
	}
	t.WithoutBranchData += other.WithoutBranchData
	t.Files += other.Files
	t.classComplexity = merged(t.classComplexity, other.classComplexity)
	t.traitComplexity = merged(t.traitComplexity, other.traitComplexity)
	t.functionComplexity = merged(t.functionComplexity, other.functionComplexity)
}

func merged(into, from map[string]int) map[string]int {
	if into == nil {
		into = make(map[string]int, len(from))
	}
	maps.Copy(into, from)
	return into
}

func (t *Totals) ClassesAndTraits() view.Tally {
	both := t.Classes
	both.Absorb(t.Traits)
	return both
}

func (t *Totals) Complexity() int {
	units := maps.Clone(t.classComplexity)
	if units == nil {
		units = make(map[string]int)
	}
	maps.Copy(units, t.traitComplexity)
	total := 0
	for _, complexity := range units {
		total += complexity
	}
	for _, complexity := range t.functionComplexity {
		total += complexity
	}
	return max(0, total)
}

type namedOrder[T any] struct {
	order  []string
	values map[string]T
}

func (n *namedOrder[T]) put(name string, value T) {
	if n.values == nil {
		n.values = make(map[string]T)
	}
	if _, seen := n.values[name]; !seen {
		n.order = append(n.order, name)
	}
	n.values[name] = value
}

func (n *namedOrder[T]) list() []T {
	listed := make([]T, len(n.order))
	for index, name := range n.order {
		listed[index] = n.values[name]
	}
	return listed
}

func (f *File) ClassesAndTraits() []*Unit {
	var merged namedOrder[*Unit]
	for _, units := range [][]Unit{f.Classes, f.Traits} {
		for index := range units {
			merged.put(units[index].Name, &units[index])
		}
	}
	return merged.list()
}
