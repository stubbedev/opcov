package convert

import (
	"bytes"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/view"
)

const (
	cloverCoverage       = "coverage"
	cloverProject        = "project"
	cloverPackage        = "package"
	cloverFile           = "file"
	cloverClass          = "class"
	cloverLine           = "line"
	cloverMetrics        = "metrics"
	cloverMethod         = "method"
	cloverStatement      = "stmt"
	cloverCondition      = "cond"
	attrClover           = "clover"
	attrGenerated        = "generated"
	attrTimestamp        = "timestamp"
	attrName             = "name"
	attrPath             = "path"
	attrNamespace        = "namespace"
	attrPackages         = "packages"
	attrFiles            = "files"
	attrClasses          = "classes"
	attrComplexity       = "complexity"
	attrMethods          = "methods"
	attrCoveredMethods   = "coveredmethods"
	attrConditionals     = "conditionals"
	attrCoveredConds     = "coveredconditionals"
	attrStatements       = "statements"
	attrCoveredStmts     = "coveredstatements"
	attrElements         = "elements"
	attrCoveredElements  = "coveredelements"
	attrNum              = "num"
	attrType             = "type"
	attrCount            = "count"
	attrTrueCount        = "truecount"
	attrFalseCount       = "falsecount"
	namespaceSeparator   = `\`
	cloverFileDepth      = 2
	cloverPackagedFileAt = 3
	decimal              = 10
)

type counts struct {
	totals   view.Totals
	classes  uint64
	files    uint64
	packages uint64
}

func (c *counts) absorb(other counts) {
	c.totals.Absorb(other.totals)
	c.classes += other.classes
	c.files += other.files
	c.packages += other.packages
}

type level uint8

const (
	levelClass level = iota
	levelFile
	levelPackage
	levelProject
)

func number(value uint64) string {
	return strconv.FormatUint(value, decimal)
}

func metrics(xml *xmlWriter, of counts, at level) error {
	totals := of.totals
	elements := totals.Lines.Total + totals.Branches.Total + totals.Functions.Total
	covered := totals.Lines.Covered + totals.Branches.Covered + totals.Functions.Covered
	var attributes []attribute
	if at == levelProject {
		attributes = append(attributes, attribute{attrPackages, number(of.packages)})
	}
	if at >= levelPackage {
		attributes = append(attributes, attribute{attrFiles, number(of.files)})
	}
	if at != levelClass {
		attributes = append(attributes, attribute{attrClasses, number(of.classes)})
	}
	attributes = append(attributes,
		attribute{attrComplexity, complexity},
		attribute{attrMethods, number(totals.Functions.Total)},
		attribute{attrCoveredMethods, number(totals.Functions.Covered)},
		attribute{attrConditionals, number(totals.Branches.Total)},
		attribute{attrCoveredConds, number(totals.Branches.Covered)},
		attribute{attrStatements, number(totals.Lines.Total)},
		attribute{attrCoveredStmts, number(totals.Lines.Covered)},
		attribute{attrElements, number(elements)},
		attribute{attrCoveredElements, number(covered)},
	)
	return xml.empty(cloverMetrics, attributes...)
}

func namespace(class cfg.ClassRef) (string, bool) {
	named, isNamed := class.(cfg.NamedClass)
	if !isNamed {
		return "", false
	}
	space, _, found := strings.CutLast(named.Name.String(), namespaceSeparator)
	return space, found
}

func classes(file *view.FileView) []cfg.ClassRef {
	var found []cfg.ClassRef
	for _, unit := range file.Units() {
		if class, isClass := unit.Class(); isClass {
			found = append(found, class)
		}
	}
	return found
}

func packageOf(file *view.FileView) (string, bool) {
	for _, class := range classes(file) {
		if space, found := namespace(class); found {
			return space, true
		}
	}
	return "", false
}

func fileCounts(file *view.FileView) counts {
	return counts{totals: file.Totals(), classes: uint64(len(classes(file))), files: 1}
}

type lineEntry struct {
	method    *view.FunctionView
	statement *view.LineView
}

func lineElement(xml *xmlWriter, line cfg.Line, entry lineEntry) error {
	num := attribute{attrNum, line.String()}
	if entry.method != nil {
		return xml.empty(cloverLine, num,
			attribute{attrType, cloverMethod},
			attribute{attrName, entry.method.MemberName()},
			attribute{attrComplexity, complexity},
			attribute{attrCount, strconv.Itoa(entry.method.Tests)})
	}
	statement := entry.statement
	if statement.Branches.Total > 0 {
		return xml.empty(cloverLine, num,
			attribute{attrType, cloverCondition},
			attribute{attrCount, strconv.Itoa(statement.Tests)},
			attribute{attrTrueCount, number(statement.Branches.Covered)},
			attribute{attrFalseCount, number(statement.Branches.Uncovered())})
	}
	return xml.empty(cloverLine, num, attribute{attrType, cloverStatement}, attribute{attrCount, strconv.Itoa(statement.Tests)})
}

func lineEntries(file *view.FileView) map[cfg.Line]lineEntry {
	entries := make(map[cfg.Line]lineEntry, len(file.Lines))
	for index := range file.Lines {
		entries[file.Lines[index].Line] = lineEntry{statement: &file.Lines[index]}
	}
	for index := range file.Functions {
		if start, known := file.Functions[index].Start(); known {
			entries[start] = lineEntry{method: &file.Functions[index]}
		}
	}
	return entries
}

func fileElement(xml *xmlWriter, file *view.FileView) error {
	location := file.Location
	return xml.element(cloverFile, []attribute{{attrName, location}, {attrPath, location}}, func() error {
		if err := metrics(xml, fileCounts(file), levelFile); err != nil {
			return err
		}
		for _, class := range classes(file) {
			attributes := []attribute{{attrName, class.String()}}
			if space, found := namespace(class); found {
				attributes = append(attributes, attribute{attrNamespace, space})
			}
			err := xml.element(cloverClass, attributes, func() error {
				return metrics(xml, counts{totals: file.UnitTotals(view.ClassUnit(class))}, levelClass)
			})
			if err != nil {
				return err
			}
		}
		entries := lineEntries(file)
		for _, line := range slices.SortedFunc(maps.Keys(entries), cfg.CompareLines) {
			if err := lineElement(xml, line, entries[line]); err != nil {
				return err
			}
		}
		return nil
	})
}

type packageKey struct {
	name  string
	named bool
}

func comparePackages(a, b packageKey) int {
	switch {
	case a.named == b.named:
		return strings.Compare(a.name, b.name)
	case a.named:
		return 1
	}
	return -1
}

type cloverPackageSummary struct {
	counts counts
	files  []int
}

type fileSummary struct {
	sequence int
	key      packageKey
	counts   counts
}

func writeClover(c *context, out io.Writer) error {
	packages := make(map[packageKey]*cloverPackageSummary)
	var members []bool
	err := each(c,
		func(sequence int, file *view.FileView, _ report.FileCoverage) (fileSummary, error) {
			name, named := packageOf(file)
			return fileSummary{sequence: sequence, key: packageKey{name: name, named: named}, counts: fileCounts(file)}, nil
		},
		func(summary fileSummary) error {
			members = append(members, summary.key.named)
			found, exists := packages[summary.key]
			if !exists {
				found = &cloverPackageSummary{}
				packages[summary.key] = found
			}
			found.counts.absorb(summary.counts)
			found.files = append(found.files, summary.sequence)
			return nil
		})
	if err != nil {
		return err
	}
	order := slices.SortedFunc(maps.Keys(packages), comparePackages)
	var project counts
	for _, key := range order {
		if key.named {
			packages[key].counts.packages = 1
		}
		project.absorb(packages[key].counts)
	}
	spooled, err := newSpool()
	if err != nil {
		return err
	}
	defer spooled.file.Close()
	err = each(c,
		func(sequence int, file *view.FileView, _ report.FileCoverage) ([]byte, error) {
			if sequence >= len(members) {
				return nil, c.changed()
			}
			depth := cloverFileDepth
			if members[sequence] {
				depth = cloverPackagedFileAt
			}
			var content bytes.Buffer
			if err := fileElement(fragment(&content, depth), file); err != nil {
				return nil, err
			}
			return content.Bytes(), nil
		},
		spooled.push)
	if err != nil {
		return err
	}
	if err := spooled.finish(); err != nil {
		return err
	}
	xml, err := beginXML(out, "")
	if err != nil {
		return err
	}
	if err := xml.open(cloverCoverage, attribute{attrClover, c.Version}, attribute{attrGenerated, timestamp}); err != nil {
		return err
	}
	if err := xml.open(cloverProject, attribute{attrTimestamp, timestamp}); err != nil {
		return err
	}
	if err := metrics(xml, project, levelProject); err != nil {
		return err
	}
	var buffer []byte
	for _, key := range order {
		summary := packages[key]
		if key.named {
			if err := xml.open(cloverPackage, attribute{attrName, key.name}); err != nil {
				return err
			}
			if err := metrics(xml, summary.counts, levelPackage); err != nil {
				return err
			}
		}
		for _, sequence := range summary.files {
			if buffer, err = spooled.chunk(sequence, buffer); err != nil {
				return err
			}
			if err := xml.raw(buffer); err != nil {
				return err
			}
		}
		if key.named {
			if err := xml.close(cloverPackage); err != nil {
				return err
			}
		}
	}
	if err := xml.close(cloverProject); err != nil {
		return err
	}
	return xml.close(cloverCoverage)
}
