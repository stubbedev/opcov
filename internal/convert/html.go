package convert

import (
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/source"
	"github.com/stubbedev/opcov/internal/view"
)

const (
	htmlStyle = "body{font-family:system-ui,sans-serif;margin:1rem;color:#1f2328;background:#fff}" +
		"table{border-collapse:collapse}" +
		".summary td,.summary th{padding:.25rem .75rem;border-bottom:1px solid #d0d7de;text-align:left}" +
		".source{width:100%;font-family:ui-monospace,monospace;font-size:13px}" +
		".source td{padding:0 .5rem;white-space:pre;vertical-align:top}" +
		".source td.n,.source td.t,.source td.b{text-align:right;color:#57606a}" +
		".source td.o{color:#57606a}" +
		"tr.covered td.s{background:#dafbe1}" +
		"tr.uncovered td.s{background:#ffebe9}" +
		"tr.partial td.s{background:#fff8c5}" +
		"tr.outside td.s{background:#ddf4ff}" +
		"@media (prefers-color-scheme:dark){body{color:#e6edf3;background:#0d1117}" +
		"tr.covered td.s{background:#12361f}tr.uncovered td.s{background:#4b1d1d}tr.partial td.s{background:#3d3410}" +
		"tr.outside td.s{background:#0c2d6b}}"
	htmlHead = "<!DOCTYPE html>\n<html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>opcov coverage</title><style>" +
		htmlStyle + "</style></head><body>\n"
	htmlIntro        = "<h1>opcov coverage</h1><p>Lines %s, branches %s, functions %s. Counts are numbers of tests; what ran outside every test (the bootstrap, data providers, class setup, between tests) is named beside its line and is not counted.</p>\n"
	htmlSummaryStart = "<table class=\"summary\"><thead><tr><th>File</th><th>Lines</th><th>Branches</th><th>Functions</th></tr></thead><tbody>\n"
	htmlSummaryRow   = "<tr><td><a href=\"#f%d\">%s</a></td><td>%s</td><td>%s</td><td>%s</td></tr>\n"
	htmlSummaryEnd   = "</tbody></table>\n"
	htmlSectionStart = "<section id=\"f%d\"><h2>%s</h2><table class=\"source\">\n"
	htmlSourceRow    = "<tr class=\"%s\"><td class=\"n\">%d</td><td class=\"t\">%s</td><td class=\"b\">%s</td><td class=\"o\">%s</td><td class=\"s\">%s</td></tr>\n"
	htmlSectionEnd   = "</table></section>\n"
	htmlEnd          = "</body></html>\n"
	htmlShare        = "%d/%d (%s)"
	htmlBranches     = "%d/%d"
	rowPlain         = "plain"
	rowOutside       = "outside"
	rowUncovered     = "uncovered"
	rowPartial       = "partial"
	rowCovered       = "covered"
	bucketSeparator  = ", "
	sourceLineEnd    = "\n"
	sourceReturn     = "\r"
	replacement      = "\uFFFD"
)

var htmlEscaper = strings.NewReplacer(
	"&", entityAmpersand,
	"<", entityLessThan,
	">", entityGreaterThan,
	`"`, entityQuote,
)

func share(tally view.Tally) string {
	return fmt.Sprintf(htmlShare, tally.Covered, tally.Total, tally.Percent())
}

func rowClass(line *view.LineView) string {
	switch {
	case line == nil, !line.Executable() && line.Branches.Total == 0:
		return rowPlain
	case !line.Covered() && len(line.Outside) > 0:
		return rowOutside
	case !line.Covered():
		return rowUncovered
	case line.Branches.Covered < line.Branches.Total:
		return rowPartial
	}
	return rowCovered
}

func sourceLines(text string) []string {
	var lines []string
	for len(text) > 0 {
		line, rest, ended := strings.Cut(text, sourceLineEnd)
		if ended {
			line = strings.TrimSuffix(line, sourceReturn)
		}
		lines = append(lines, line)
		text = rest
	}
	return lines
}

type continuation struct {
	length int
	low    byte
	high   byte
}

const (
	continuationLow  = 0x80
	continuationHigh = 0xBF
)

func leadContinuation(lead byte) (continuation, bool) {
	switch {
	case lead >= 0xC2 && lead <= 0xDF:
		return continuation{1, continuationLow, continuationHigh}, true
	case lead == 0xE0:
		return continuation{2, 0xA0, continuationHigh}, true
	case lead == 0xED:
		return continuation{2, continuationLow, 0x9F}, true
	case lead >= 0xE1 && lead <= 0xEF:
		return continuation{2, continuationLow, continuationHigh}, true
	case lead == 0xF0:
		return continuation{3, 0x90, continuationHigh}, true
	case lead == 0xF4:
		return continuation{3, continuationLow, 0x8F}, true
	case lead >= 0xF1 && lead <= 0xF3:
		return continuation{3, continuationLow, continuationHigh}, true
	}
	return continuation{}, false
}

func invalidPrefix(content []byte) int {
	expected, isLead := leadContinuation(content[0])
	if !isLead {
		return 1
	}
	length := 1
	low, high := expected.low, expected.high
	for length <= expected.length && length < len(content) && content[length] >= low && content[length] <= high {
		length++
		low, high = continuationLow, continuationHigh
	}
	return length
}

func lossy(content []byte) string {
	if utf8.Valid(content) {
		return string(content)
	}
	var out strings.Builder
	out.Grow(len(content))
	for len(content) > 0 {
		r, size := utf8.DecodeRune(content)
		if r != utf8.RuneError || size > 1 {
			out.Write(content[:size])
			content = content[size:]
			continue
		}
		out.WriteString(replacement)
		content = content[invalidPrefix(content):]
	}
	return out.String()
}

func sourceSection(out *bytes.Buffer, index int, file *view.FileView, text string) {
	fmt.Fprintf(out, htmlSectionStart, index, htmlEscaper.Replace(file.Path.String()))
	next := 0
	for position, content := range sourceLines(text) {
		number := uint32(position + 1)
		var line *view.LineView
		if next < len(file.Lines) && file.Lines[next].Line.Get() == number {
			line = &file.Lines[next]
			next++
		}
		var tests, branches, outside string
		if line != nil {
			if line.Executable() {
				tests = strconv.Itoa(line.Tests)
			}
			if line.Branches.Total > 0 {
				branches = fmt.Sprintf(htmlBranches, line.Branches.Covered, line.Branches.Total)
			}
			names := make([]string, len(line.Outside))
			for bucket, outsider := range line.Outside {
				names[bucket] = outsider.String()
			}
			outside = strings.Join(names, bucketSeparator)
		}
		fmt.Fprintf(out, htmlSourceRow, rowClass(line), number, tests, branches, htmlEscaper.Replace(outside), htmlEscaper.Replace(content))
	}
	out.WriteString(htmlSectionEnd)
}

type summaryRow struct {
	path   report.SourcePath
	totals view.Totals
}

func writeHTML(c *context, out io.Writer) error {
	var files []summaryRow
	var all view.Totals
	err := each(c,
		func(_ int, file *view.FileView, _ report.FileCoverage) (summaryRow, error) {
			return summaryRow{path: file.Path, totals: file.Totals()}, nil
		},
		func(row summaryRow) error {
			all.Absorb(row.totals)
			files = append(files, row)
			return nil
		})
	if err != nil {
		return err
	}
	var head bytes.Buffer
	head.WriteString(htmlHead)
	fmt.Fprintf(&head, htmlIntro, share(all.Lines), share(all.Branches), share(all.Functions))
	head.WriteString(htmlSummaryStart)
	for index, row := range files {
		fmt.Fprintf(&head, htmlSummaryRow, index, htmlEscaper.Replace(row.path.String()), share(row.totals.Lines), share(row.totals.Branches), share(row.totals.Functions))
	}
	head.WriteString(htmlSummaryEnd)
	if _, err := out.Write(head.Bytes()); err != nil {
		return err
	}
	paths := c.Header.Paths
	err = each(c,
		func(index int, file *view.FileView, coverage report.FileCoverage) ([]byte, error) {
			if index >= len(files) || files[index].path != file.Path {
				return nil, c.changed()
			}
			content, err := source.ReadVerified(paths, file.Path, coverage)
			if err != nil {
				return nil, err
			}
			var section bytes.Buffer
			sourceSection(&section, index, file, lossy(content))
			return section.Bytes(), nil
		},
		func(section []byte) error {
			_, err := out.Write(section)
			return err
		})
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, htmlEnd)
	return err
}
