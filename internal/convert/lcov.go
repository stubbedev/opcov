package convert

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"slices"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/view"
)

const (
	lcovTest         = "TN:\n"
	lcovSource       = "SF:%s\n"
	lcovFunction     = "FN:%s,%s\n"
	lcovFunctionData = "FNDA:%d,%s\n"
	lcovFunctions    = "FNF:%d\nFNH:%d\n"
	lcovBranch       = "BRDA:%s,%d,%d,%d\n"
	lcovUnreached    = "BRDA:%s,%d,%d,-\n"
	lcovBranches     = "BRF:%d\nBRH:%d\n"
	lcovLine         = "DA:%s,%d\n"
	lcovLines        = "LF:%d\nLH:%d\n"
	lcovEnd          = "end_of_record\n"
)

type named struct {
	entry    cfg.Line
	function *view.FunctionView
}

func compareBranches(a, b view.Branch) int {
	return cmp.Or(cfg.CompareLines(a.Line, b.Line), cmp.Compare(a.Block, b.Block), cmp.Compare(a.Number, b.Number))
}

func record(out *bytes.Buffer, file *view.FileView) {
	out.WriteString(lcovTest)
	fmt.Fprintf(out, lcovSource, file.Disk)
	var functions []named
	var branches []view.Branch
	for index := range file.Functions {
		function := &file.Functions[index]
		branches = append(branches, function.Branches...)
		if entry, known := function.Entry(); known {
			functions = append(functions, named{entry: entry, function: function})
		}
	}
	for _, each := range functions {
		fmt.Fprintf(out, lcovFunction, each.entry, each.function.Key)
	}
	for _, each := range functions {
		fmt.Fprintf(out, lcovFunctionData, each.function.Tests, each.function.Key)
	}
	totals := file.Totals()
	fmt.Fprintf(out, lcovFunctions, totals.Functions.Total, totals.Functions.Covered)
	slices.SortStableFunc(branches, compareBranches)
	for _, branch := range branches {
		if tests, reached := branch.Taken.Tests(); reached {
			fmt.Fprintf(out, lcovBranch, branch.Line, branch.Block, branch.Number, tests)
			continue
		}
		fmt.Fprintf(out, lcovUnreached, branch.Line, branch.Block, branch.Number)
	}
	fmt.Fprintf(out, lcovBranches, totals.Branches.Total, totals.Branches.Covered)
	for index := range file.Lines {
		if line := &file.Lines[index]; line.Executable() {
			fmt.Fprintf(out, lcovLine, line.Line, line.Tests)
		}
	}
	fmt.Fprintf(out, lcovLines, totals.Lines.Total, totals.Lines.Covered)
	out.WriteString(lcovEnd)
}

func writeLcov(c *context, out io.Writer) error {
	return each(c,
		func(_ int, file *view.FileView, _ report.FileCoverage) ([]byte, error) {
			var content bytes.Buffer
			record(&content, file)
			return content.Bytes(), nil
		},
		func(content []byte) error {
			_, err := out.Write(content)
			return err
		})
}
