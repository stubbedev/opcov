package codecoverage

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	PHPCodeCoverageVersion = "14.5.2"
	cloverProjectName      = "OpenClover Coverage"
	cloverGenerated        = "0"
	cloverCoverage         = "coverage"
	cloverProject          = "project"
	cloverPackage          = "package"
	cloverFile             = "file"
	cloverClass            = "class"
	cloverLine             = "line"
	cloverMetrics          = "metrics"
	cloverMethod           = "method"
	cloverStatement        = "stmt"
	attrClover             = "clover"
	attrGenerated          = "generated"
	attrTimestamp          = "timestamp"
	attrName               = "name"
	attrPath               = "path"
	attrFiles              = "files"
	attrLoc                = "loc"
	attrNcloc              = "ncloc"
	attrClasses            = "classes"
	attrComplexity         = "complexity"
	attrElements           = "elements"
	attrCoveredElements    = "coveredelements"
	attrConditionals       = "conditionals"
	attrCoveredConds       = "coveredconditionals"
	attrStatements         = "statements"
	attrCoveredStatements  = "coveredstatements"
	attrMethods            = "methods"
	attrCoveredMethods     = "coveredmethods"
	attrNum                = "num"
	attrType               = "type"
	attrCount              = "count"
	attrSignature          = "signature"
	attrVisibility         = "visibility"
	namespaceSeparator     = `\`
)

func itoa(value int) string {
	return strconv.Itoa(value)
}

func utoa(value uint64) string {
	return strconv.FormatUint(value, decimalBase)
}

func coverageMetrics(complexity int, totals *Totals, leading ...attribute) *element {
	elements := totals.Methods.Total + totals.Lines.Total + totals.Branches.Total
	covered := totals.Methods.Covered + totals.Lines.Covered + totals.Branches.Covered
	return newElement(cloverMetrics, append(leading,
		attribute{attrComplexity, itoa(complexity)},
		attribute{attrElements, utoa(elements)},
		attribute{attrCoveredElements, utoa(covered)},
		attribute{attrConditionals, utoa(totals.Branches.Total)},
		attribute{attrCoveredConds, utoa(totals.Branches.Covered)},
		attribute{attrStatements, utoa(totals.Lines.Total)},
		attribute{attrCoveredStatements, utoa(totals.Lines.Covered)},
		attribute{attrMethods, utoa(totals.Methods.Total)},
		attribute{attrCoveredMethods, utoa(totals.Methods.Covered)},
	)...)
}

func sizeMetrics(totals *Totals) []attribute {
	return []attribute{
		{attrLoc, itoa(totals.Code.Lines)},
		{attrNcloc, itoa(totals.Code.NonComment)},
		{attrClasses, utoa(totals.ClassesAndTraits().Total)},
	}
}

func methodCount(lines map[int]int, method *Method) int {
	count := 0
	for line := method.StartLine; line <= method.EndLine; line++ {
		if tests, executable := lines[line]; executable {
			count = max(count, tests)
		}
	}
	return count
}

func cloverFileElement(file *File, entry *Entry) (*element, string) {
	totals := entry.Totals
	tests := make(map[int]int, len(file.Data.Lines))
	for _, line := range file.Data.Lines {
		if line.Dead {
			continue
		}
		tests[line.Number] = len(line.Hits)
	}
	node := newElement(cloverFile, attribute{attrName, ensureUTF8(entry.Name)}, attribute{attrPath, ensureUTF8(entry.Path)})
	node.add(coverageMetrics(totals.Complexity(), &totals, sizeMetrics(&totals)...))
	lines := make(map[int][]attribute)
	namespace := crapGlobalPackage
	for _, unit := range file.ClassesAndTraits() {
		var unitTotals Totals
		if unit.Namespace != "" {
			namespace = unit.Namespace
		}
		for index := range unit.Methods {
			method := &unit.Methods[index]
			if method.Lines.Total == 0 {
				continue
			}
			unitTotals.Methods.Add(method.Tested())
			unitTotals.Lines.Absorb(method.Lines)
			lines[method.StartLine] = []attribute{
				{attrNum, itoa(method.StartLine)},
				{attrType, cloverMethod},
				{attrComplexity, itoa(method.Measured.Complexity)},
				{attrCount, itoa(methodCount(tests, method))},
				{attrSignature, ensureUTF8(method.Signature)},
				{attrVisibility, method.Visibility.String()},
			}
		}
		unitTotals.Branches = unit.Branches
		name := strings.ReplaceAll(unit.Name, unit.Namespace+namespaceSeparator, "")
		node.add(newElement(cloverClass, attribute{attrName, ensureUTF8(name)}).add(coverageMetrics(unit.Complexity, &unitTotals)))
	}
	for _, line := range file.Data.Lines {
		if _, taken := lines[line.Number]; taken || line.Dead {
			continue
		}
		lines[line.Number] = []attribute{
			{attrNum, itoa(line.Number)},
			{attrType, cloverStatement},
			{attrCount, itoa(len(line.Hits))},
		}
	}
	for _, number := range slices.Sorted(maps.Keys(lines)) {
		node.add(newElement(cloverLine, lines[number]...))
	}
	return node, namespace
}

type packageMetrics struct {
	node       *element
	totals     Totals
	complexity int
}

func OpenClover(m *Model) string {
	project := m.Tree.Root.Totals
	projectNode := newElement(cloverProject, attribute{attrTimestamp, cloverGenerated}, attribute{attrName, ensureUTF8(cloverProjectName)})
	projectNode.add(coverageMetrics(project.Complexity(), &project, append([]attribute{{attrFiles, itoa(project.Files)}}, sizeMetrics(&project)...)...))
	var packages []*packageMetrics
	byName := make(map[string]*packageMetrics)
	for _, entry := range m.Tree.Ordered {
		file := m.Files[entry.Index]
		node, name := cloverFileElement(file, entry)
		found, exists := byName[name]
		if !exists {
			found = &packageMetrics{node: newElement(cloverPackage, attribute{attrName, ensureUTF8(name)})}
			byName[name] = found
			packages = append(packages, found)
		}
		found.totals.Absorb(entry.Totals)
		found.complexity += entry.Totals.Complexity()
		found.node.add(node)
	}
	for _, found := range packages {
		found.node.children = append([]*element{coverageMetrics(found.complexity, &found.totals)}, found.node.children...)
		projectNode.add(found.node)
	}
	root := newElement(cloverCoverage, attribute{attrClover, PHPCodeCoverageVersion}, attribute{attrGenerated, cloverGenerated}).add(projectNode)
	return domDeclaration + root.fragment(0)
}
