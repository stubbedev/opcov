package codecoverage

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/view"
)

const (
	textColorGreen      = "\x1b[30;42m"
	textColorYellow     = "\x1b[30;43m"
	textColorRed        = "\x1b[37;41m"
	textColorHeader     = "\x1b[1;37;40m"
	textColorReset      = "\x1b[0m"
	textEOL             = "\n"
	textTitle           = "Code Coverage Report:"
	textSummaryTitle    = "Code Coverage Report Summary:"
	textDate            = "  1970-01-01 00:00:00"
	textSummaryHeading  = " Summary:"
	textClasses         = "  Classes:  %7s (%d/%d)"
	textMethods         = "  Methods:  %7s (%d/%d)"
	textPaths           = "  Paths:    %7s (%d/%d)"
	textBranches        = "  Branches: %7s (%d/%d)"
	textLines           = "  Lines:    %7s (%d/%d)"
	textNoBranchData    = "  * %d %s not loaded during test execution and no branch/path data is available for %s" + textEOL
	textOneFile         = "file was"
	textManyFiles       = "files were"
	textIt              = "it"
	textThem            = "them"
	textIndent          = "  "
	textSpace           = " "
	textClassMethods    = "Methods: "
	textClassBranches   = "Branches: "
	textClassPaths      = "Paths: "
	textClassLines      = "Lines: "
	textCountsOpen      = " ("
	textCountsSeparator = "/"
	textCountsClose     = ")"
	textCountWidth      = "%*d"
	textPercent         = "%"
	textFixedPercent    = "%6s%%"
	methodCountWidth    = 2
	lineCountWidth      = 3
	defaultLowUpper     = 50
	defaultHighLower    = 90
)

type Thresholds struct {
	LowUpper  int
	HighLower int
}

func DefaultThresholds() Thresholds {
	return Thresholds{LowUpper: defaultLowUpper, HighLower: defaultHighLower}
}

type TextDetail uint8

const (
	ClassDetail TextDetail = iota
	SummaryOnly
)

type UncoveredClasses uint8

const (
	HideUncovered UncoveredClasses = iota
	ShowUncovered
)

type Colors uint8

const (
	Plain Colors = iota
	Colored
)

type TextOptions struct {
	Thresholds Thresholds
	Detail     TextDetail
	Uncovered  UncoveredClasses
	Colors     Colors
}

type ClassSummary struct {
	Name     string
	Methods  view.Tally
	Lines    view.Tally
	Branches view.Tally
	Paths    view.Tally
}

func classSummary(unit *Unit) ClassSummary {
	summary := ClassSummary{Name: unit.Name}
	for _, method := range unit.Methods {
		if method.Lines.Total == 0 {
			continue
		}
		summary.Methods.Add(method.Tested())
		summary.Lines.Absorb(method.Lines)
		summary.Branches.Absorb(method.Branches)
		summary.Paths.Absorb(method.Paths)
	}
	return summary
}

func (f *File) ClassSummaries() []ClassSummary {
	units := f.ClassesAndTraits()
	summaries := make([]ClassSummary, len(units))
	for index, unit := range units {
		summaries[index] = classSummary(unit)
	}
	return summaries
}

type Classes struct {
	byName map[string]ClassSummary
}

func (c *Classes) Add(summaries []ClassSummary) {
	if c.byName == nil {
		c.byName = make(map[string]ClassSummary)
	}
	for _, summary := range summaries {
		c.byName[summary.Name] = summary
	}
}

func (c *Classes) sorted() []ClassSummary {
	names := slices.Sorted(maps.Keys(c.byName))
	sorted := make([]ClassSummary, len(names))
	for index, name := range names {
		sorted[index] = c.byName[name]
	}
	return sorted
}

func percentage(tally view.Tally) float64 {
	if tally.Total > 0 {
		return float64(tally.Covered) / float64(tally.Total) * percent
	}
	return fullCoverage
}

func percentString(tally view.Tally) string {
	if tally.Total == 0 {
		return ""
	}
	return fixed(phpRound(percentage(tally), fixedFractionSize, towardZero)) + textPercent
}

func percentFixedWidth(tally view.Tally) string {
	if tally.Total == 0 {
		return ""
	}
	return fmt.Sprintf(textFixedPercent, fixed(phpRound(percentage(tally), fixedFractionSize, towardZero)))
}

type textWriter struct {
	options TextOptions
	out     strings.Builder
}

func (w *textWriter) color(tally view.Tally) string {
	if w.options.Colors == Plain {
		return ""
	}
	coverage := percentage(tally)
	switch {
	case coverage >= float64(w.options.Thresholds.HighLower):
		return textColorGreen
	case coverage > float64(w.options.Thresholds.LowUpper):
		return textColorYellow
	}
	return textColorRed
}

func (w *textWriter) reset() string {
	if w.options.Colors == Plain {
		return ""
	}
	return textColorReset
}

func (w *textWriter) header() string {
	if w.options.Colors == Plain {
		return ""
	}
	return textColorHeader
}

func (w *textWriter) line(color string, padding int, text string) {
	if color == "" {
		w.out.WriteString(text + textEOL)
		return
	}
	w.out.WriteString(color + text + strings.Repeat(textSpace, max(0, padding-len(text))) + textColorReset + textEOL)
}

func summaryLine(format string, tally view.Tally) string {
	return fmt.Sprintf(format, percentString(tally), tally.Covered, tally.Total)
}

func counts(tally view.Tally, width int) string {
	return percentFixedWidth(tally) + textCountsOpen + fmt.Sprintf(textCountWidth, width, tally.Covered) + textCountsSeparator + fmt.Sprintf(textCountWidth, width, tally.Total) + textCountsClose
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

func Text(m *Model, options TextOptions) string {
	totals := m.Tree.Root.Totals
	classes := m.Classes()
	w := &textWriter{options: options}
	hasBranches, hasPaths := totals.Branches.Total > 0, totals.Paths.Total > 0
	w.out.WriteString(textEOL + textEOL)
	units := totals.ClassesAndTraits()
	classesLine := summaryLine(textClasses, units)
	methodsLine := summaryLine(textMethods, totals.Methods)
	linesLine := summaryLine(textLines, totals.Lines)
	branchesLine, pathsLine := "", ""
	if hasPaths {
		pathsLine = summaryLine(textPaths, totals.Paths)
	}
	if hasBranches {
		branchesLine = summaryLine(textBranches, totals.Branches)
	}
	padding := max(len(classesLine), len(methodsLine), len(pathsLine), len(branchesLine), len(linesLine))
	header := w.header()
	if options.Detail == SummaryOnly {
		padding = max(padding, len(textSummaryTitle))
		w.line(header, padding, textSummaryTitle)
	} else {
		for _, text := range []string{textTitle, textDate, "", textSummaryHeading} {
			w.line(header, padding, text)
		}
	}
	w.line(w.color(units), padding, classesLine)
	w.line(w.color(totals.Methods), padding, methodsLine)
	if hasPaths {
		w.line(w.color(totals.Paths), padding, pathsLine)
	}
	if hasBranches {
		w.line(w.color(totals.Branches), padding, branchesLine)
		if missing := totals.WithoutBranchData; missing > 0 {
			fmt.Fprintf(&w.out, textNoBranchData, missing, plural(missing, textOneFile, textManyFiles), plural(missing, textIt, textThem))
		}
	}
	w.line(w.color(totals.Lines), padding, linesLine)
	if options.Detail == SummaryOnly {
		return w.out.String() + textEOL
	}
	for _, class := range classes.sorted() {
		if options.Uncovered == HideUncovered && class.Lines.Covered == 0 {
			continue
		}
		reset := w.reset()
		w.out.WriteString(textEOL + class.Name + textEOL)
		w.out.WriteString(textIndent + w.color(class.Methods) + textClassMethods + counts(class.Methods, methodCountWidth) + reset + textSpace)
		if hasPaths {
			w.out.WriteString(textIndent + w.color(class.Paths) + textClassPaths + counts(class.Paths, lineCountWidth) + reset + textSpace)
		}
		if hasBranches {
			w.out.WriteString(textIndent + w.color(class.Branches) + textClassBranches + counts(class.Branches, lineCountWidth) + reset + textSpace)
		}
		w.out.WriteString(textIndent + w.color(class.Lines) + textClassLines + counts(class.Lines, lineCountWidth) + reset)
	}
	return w.out.String() + textEOL
}
