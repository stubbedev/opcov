package convert

import (
	"bytes"
	"fmt"
	"io"
	"iter"
	"strconv"

	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/view"
)

const (
	coberturaDoctype    = "<!DOCTYPE coverage SYSTEM \"http://cobertura.sourceforge.net/xml/coverage-04.dtd\">\n"
	coberturaCoverage   = "coverage"
	coberturaSources    = "sources"
	coberturaSource     = "source"
	coberturaPackages   = "packages"
	coberturaPackage    = "package"
	coberturaClasses    = "classes"
	coberturaClass      = "class"
	coberturaMethods    = "methods"
	coberturaMethod     = "method"
	coberturaLines      = "lines"
	coberturaLine       = "line"
	attrFilename        = "filename"
	attrLineRate        = "line-rate"
	attrBranchRate      = "branch-rate"
	attrLinesCovered    = "lines-covered"
	attrLinesValid      = "lines-valid"
	attrBranchesCovered = "branches-covered"
	attrBranchesValid   = "branches-valid"
	attrVersion         = "version"
	attrSignature       = "signature"
	attrNumber          = "number"
	attrHits            = "hits"
	attrBranch          = "branch"
	attrConditionCover  = "condition-coverage"
	branchTrue          = "true"
	branchFalse         = "false"
	noSignature         = ""
	conditionCoverage   = "%s (%d/%d)"
)

func coberturaLineElement(xml *xmlWriter, line *view.LineView) error {
	number := attribute{attrNumber, line.Line.String()}
	hits := attribute{attrHits, strconv.Itoa(line.Tests)}
	branches := line.Branches
	if branches.Total == 0 {
		return xml.empty(coberturaLine, number, hits, attribute{attrBranch, branchFalse})
	}
	coverage := fmt.Sprintf(conditionCoverage, branches.Percent(), branches.Covered, branches.Total)
	return xml.empty(coberturaLine, number, hits, attribute{attrBranch, branchTrue}, attribute{attrConditionCover, coverage})
}

func linesElement(xml *xmlWriter, lines iter.Seq[*view.LineView]) error {
	return xml.element(coberturaLines, nil, func() error {
		for line := range lines {
			if err := coberturaLineElement(xml, line); err != nil {
				return err
			}
		}
		return nil
	})
}

func linesWhere(file *view.FileView, keep func(*view.LineView) bool) iter.Seq[*view.LineView] {
	return func(yield func(*view.LineView) bool) {
		for index := range file.Lines {
			if line := &file.Lines[index]; keep(line) && !yield(line) {
				return
			}
		}
	}
}

func rates(totals view.Totals) []attribute {
	return []attribute{{attrLineRate, totals.Lines.Ratio()}, {attrBranchRate, totals.Branches.Ratio()}}
}

func classElement(xml *xmlWriter, file *view.FileView, unit view.Unit) error {
	name := file.Path.String()
	if class, isClass := unit.Class(); isClass {
		name = class.String()
	}
	owned := linesWhere(file, func(line *view.LineView) bool { return file.UnitOfLine(line) == unit })
	attributes := append([]attribute{{attrName, name}, {attrFilename, file.Path.String()}}, rates(file.UnitTotals(unit))...)
	attributes = append(attributes, attribute{attrComplexity, complexity})
	return xml.element(coberturaClass, attributes, func() error {
		err := xml.element(coberturaMethods, nil, func() error {
			for index := range file.Functions {
				function := &file.Functions[index]
				if function.Unit != unit || function.Range == nil {
					continue
				}
				mine := linesWhere(file, func(line *view.LineView) bool { return line.Owner == index })
				attributes := append([]attribute{{attrName, function.MemberName()}, {attrSignature, noSignature}}, rates(view.LineTotals(mine))...)
				attributes = append(attributes, attribute{attrComplexity, complexity})
				if err := xml.element(coberturaMethod, attributes, func() error { return linesElement(xml, mine) }); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		return linesElement(xml, owned)
	})
}

func packageElement(xml *xmlWriter, file *view.FileView) error {
	attributes := append([]attribute{{attrName, file.Path.String()}}, rates(file.Totals())...)
	attributes = append(attributes, attribute{attrComplexity, complexity})
	return xml.element(coberturaPackage, attributes, func() error {
		return xml.element(coberturaClasses, nil, func() error {
			for _, unit := range file.Units() {
				if err := classElement(xml, file, unit); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

func writeCobertura(c *context, out io.Writer) error {
	var totals view.Totals
	err := each(c,
		func(_ int, file *view.FileView, _ report.FileCoverage) (view.Totals, error) {
			return file.Totals(), nil
		},
		func(file view.Totals) error {
			totals.Absorb(file)
			return nil
		})
	if err != nil {
		return err
	}
	xml, err := beginXML(out, coberturaDoctype)
	if err != nil {
		return err
	}
	attributes := append(rates(totals),
		attribute{attrLinesCovered, number(totals.Lines.Covered)},
		attribute{attrLinesValid, number(totals.Lines.Total)},
		attribute{attrBranchesCovered, number(totals.Branches.Covered)},
		attribute{attrBranchesValid, number(totals.Branches.Total)},
		attribute{attrComplexity, complexity},
		attribute{attrVersion, c.Version},
		attribute{attrTimestamp, timestamp})
	if err := xml.open(coberturaCoverage, attributes...); err != nil {
		return err
	}
	if root, relative := c.Header.Paths.Root(); relative {
		err := xml.element(coberturaSources, nil, func() error { return xml.textElement(coberturaSource, root.String()) })
		if err != nil {
			return err
		}
	}
	if err := xml.open(coberturaPackages); err != nil {
		return err
	}
	depth := xml.depth
	err = each(c,
		func(_ int, file *view.FileView, _ report.FileCoverage) ([]byte, error) {
			var content bytes.Buffer
			if err := packageElement(fragment(&content, depth), file); err != nil {
				return nil, err
			}
			return content.Bytes(), nil
		},
		xml.raw)
	if err != nil {
		return err
	}
	if err := xml.close(coberturaPackages); err != nil {
		return err
	}
	return xml.close(coberturaCoverage)
}
