package codecoverage

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	mainName          = "{main}"
	closureOpen       = "{closure:"
	closureClose      = "}"
	anonymousPrefix   = "class@anonymous@"
	locationColon     = ":"
	ordinalMark       = "#"
	methodArrow       = "->"
	propertySigil     = "$"
	hookSeparator     = "::"
	sourceLineBreak   = "\n"
	blankCharacters   = " \t\n\r\x00\x0B"
	firstLoopBranchAt = 1
	loopBranchStride  = 2
)

type Hits []report.TestIndex

type Line struct {
	Number int
	Hits   Hits
	Dead   bool
}

type Branch struct {
	ID   int
	Site int
	Line int
	Hits Hits
}

type FunctionCoverage struct {
	Name     string
	Branches []Branch
	Paths    []Path
}

type Data struct {
	Path      string
	Lines     []Line
	Functions []FunctionCoverage
	Tests     []report.TestIndex
	Notices   []string
}

type Admits func(line int) bool

type Scope func(test report.TestIndex, path string) (Admits, bool)

func (d Data) Within(scope Scope) Data {
	admitted := make(map[report.TestIndex]Admits, len(d.Tests))
	scoped := Data{Path: d.Path, Lines: make([]Line, len(d.Lines)), Functions: make([]FunctionCoverage, len(d.Functions))}
	for _, test := range d.Tests {
		if admits, recorded := scope(test, d.Path); recorded {
			admitted[test] = admits
			scoped.Tests = append(scoped.Tests, test)
		}
	}
	keep := func(hits Hits, line int) Hits {
		var kept Hits
		for _, test := range hits {
			if admits, recorded := admitted[test]; recorded && admits(line) {
				kept = append(kept, test)
			}
		}
		return kept
	}
	for index, line := range d.Lines {
		line.Hits = keep(line.Hits, line.Number)
		scoped.Lines[index] = line
	}
	for index, function := range d.Functions {
		branches := make([]Branch, len(function.Branches))
		for position, branch := range function.Branches {
			branch.Hits = keep(branch.Hits, branch.Line)
			branches[position] = branch
		}
		scoped.Functions[index] = FunctionCoverage{Name: function.Name, Branches: branches, Paths: function.pathsWithin(admitted)}
	}
	return scoped
}

func (f FunctionCoverage) pathsWithin(admitted map[report.TestIndex]Admits) []Path {
	lines := make(map[int]int, len(f.Branches))
	for _, branch := range f.Branches {
		lines[branch.ID] = branch.Line
	}
	paths := make([]Path, len(f.Paths))
	for index, path := range f.Paths {
		var kept Hits
		for _, test := range path.Hits {
			admits, recorded := admitted[test]
			if recorded && !slices.ContainsFunc(path.Branches, func(id int) bool { return !admits(lines[id]) }) {
				kept = append(kept, test)
			}
		}
		path.Hits = kept
		paths[index] = path
	}
	return paths
}

func ordinal(number uint32) string {
	if number == 0 {
		return ""
	}
	return ordinalMark + strconv.FormatUint(uint64(number), decimalBase)
}

func ownerName(class cfg.ClassRef, disk string) string {
	if anonymous, isAnonymous := class.(cfg.AnonymousClass); isAnonymous {
		return anonymousPrefix + disk + locationColon + anonymous.Lines.String() + ordinal(anonymous.Ordinal)
	}
	return class.(cfg.NamedClass).Name.Bytes()
}

func functionName(key cfg.FunctionKey, disk string) string {
	switch named := key.(type) {
	case cfg.MainKey:
		return mainName
	case cfg.NamedFunctionKey:
		return named.Name.Bytes()
	case cfg.MethodKey:
		return ownerName(named.Class, disk) + methodArrow + named.Method.Bytes()
	case cfg.PropertyHookKey:
		return ownerName(named.Class, disk) + methodArrow + propertySigil + named.Property.Bytes() + hookSeparator + named.Hook.String()
	}
	closure := key.(cfg.ClosureKey)
	return closureOpen + disk + locationColon + closure.Lines.String() + closureClose + ordinal(closure.Ordinal)
}

type testFilter struct {
	tests report.TestTable
}

func (f testFilter) hits(set report.HitSet) Hits {
	var found Hits
	for _, index := range set.Indexes() {
		if _, isTest := f.tests.Test(index); isTest {
			found = append(found, index)
		}
	}
	return found
}

func lineNumber(line cfg.Line) int {
	return int(line.Get())
}

func blankLines(source string) map[int]bool {
	blank := make(map[int]bool)
	for index, text := range strings.Split(source, sourceLineBreak) {
		if strings.Trim(text, blankCharacters) == "" {
			blank[index+1] = true
		}
	}
	return blank
}

func branchesOf(filter testFilter, function report.Function) []Branch {
	var branches []Branch
	firstLoop := 0
	for _, outcome := range function.Outcomes.Items() {
		probe := outcome.Probe()
		firstLoop = max(firstLoop, int(probe.ID)+firstLoopBranchAt)
		if !probe.Kind.Get().CountsTowardVerdict() {
			continue
		}
		branches = append(branches, Branch{ID: int(probe.ID), Site: int(probe.Site), Line: lineNumber(probe.Line), Hits: filter.hits(outcome.Hits())})
	}
	for _, loop := range function.Loops.Items() {
		probe := loop.Probe()
		zero := firstLoop + loopBranchStride*int(probe.ID)
		branch := func(id int, hits report.HitSet) Branch {
			return Branch{ID: id, Site: int(probe.Site), Line: lineNumber(probe.Line), Hits: filter.hits(hits)}
		}
		if hits, measured := loop.Zero(); measured {
			branches = append(branches, branch(zero, hits))
		}
		branches = append(branches, branch(zero+1, loop.Second()))
	}
	return branches
}

type Ignored map[int]bool

func IgnoredLines(lines []int) Ignored {
	ignored := make(Ignored, len(lines))
	for _, line := range lines {
		ignored[line] = true
	}
	return ignored
}

func Collect(tests report.TestTable, disk string, file report.FileCoverage, filter lineFilter, detail PathDetail) (Data, error) {
	hits := testFilter{tests: tests}
	tested := make(map[report.TestIndex]bool)
	data := Data{Path: disk}
	numbers := make([]int, 0, len(file.Lines))
	byTest := make(map[report.TestIndex][]int)
	for _, line := range slices.SortedFunc(maps.Keys(file.Lines), cfg.CompareLines) {
		number := lineNumber(line)
		numbers = append(numbers, number)
		for _, test := range hits.hits(file.Lines[line]) {
			tested[test] = true
			byTest[test] = append(byTest[test], number)
		}
	}
	executable := newRawLines(numbers, notExecuted)
	filter.apply(executable)
	position := make(map[int]int, len(executable.order))
	for _, number := range executable.order {
		position[number] = len(data.Lines)
		data.Lines = append(data.Lines, Line{Number: number, Dead: executable.status[number] == notExecutable})
	}
	for _, test := range slices.Sorted(maps.Keys(byTest)) {
		ran := newRawLines(byTest[test], executed)
		filter.apply(ran)
		for _, number := range ran.order {
			if ran.status[number] < executed {
				continue
			}
			index, present := position[number]
			if !present {
				index = len(data.Lines)
				position[number] = index
				data.Lines = append(data.Lines, Line{Number: number})
			}
			data.Lines[index].Hits = append(data.Lines[index].Hits, test)
		}
	}
	for _, key := range slices.SortedFunc(maps.Keys(file.Functions), cfg.CompareFunctionKeys) {
		branches := branchesOf(hits, file.Functions[key])
		if len(branches) == 0 {
			continue
		}
		for _, branch := range branches {
			for _, test := range branch.Hits {
				tested[test] = true
			}
		}
		kept := slices.DeleteFunc(slices.Clone(branches), func(branch Branch) bool { return filter.ignored[branch.Line] })
		function := FunctionCoverage{Name: functionName(key, disk), Branches: kept}
		if detail == WithPaths {
			recorded := file.Functions[key].Paths
			paths, err := pathsOf(place{disk: disk, key: key}, recorded, branches, kept, hits)
			if err != nil {
				return Data{}, err
			}
			function.Paths = paths
			if gaps := recorded.Gaps(); len(gaps) > 0 {
				data.Notices = append(data.Notices, fmt.Sprintf(warnPathsPartial, disk, key, pathGaps(gaps)))
			}
		}
		data.Functions = append(data.Functions, function)
	}
	data.Tests = slices.Sorted(maps.Keys(tested))
	return data, nil
}
