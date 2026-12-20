package codecoverage

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	jsonlCoverage        = "coverage.jsonl"
	jsonlTests           = "tests.jsonl"
	jsonlMeta            = "meta.json"
	jsonlSchemaVersion   = 1
	jsonlGenerator       = "php-code-coverage " + PHPCodeCoverageVersion
	jsonlGeneratedAt     = "1970-01-01T00:00:00+00:00"
	jsonlRangeSeparator  = "-"
	jsonlMethodSeparator = "::"
	jsonlRecordEnd       = "\n"
	jsonlPrettyIndent    = "    "
	stateUncovered       = "uncovered"
	statePartial         = "partial"
	stateCovered         = "covered"
	keyFile              = "file"
	keyExecutable        = "executable"
	keyExecuted          = "executed"
	keyUncovered         = "uncovered"
	keySymbols           = "symbols"
	keyName              = "name"
	keyLines             = "lines"
	keyState             = "state"
	keyBranches          = "branches"
	keyTotal             = "total"
	keyTest              = "test"
	keyCovers            = "covers"
	keySchemaVersion     = "schemaVersion"
	keyGenerator         = "generator"
	keyGeneratedAt       = "generatedAt"
	keySourceRoot        = "sourceRoot"
	keyBranchCoverage    = "branchCoverage"
	keyFiles             = "files"
	keyExecutableLines   = "executableLines"
	keyExecutedLines     = "executedLines"
	jsonUnicodeEscape    = `\u%04x`
	minimumBranches      = 2
)

var jsonEscapes = map[rune]string{
	'"':      `\"`,
	'\\':     `\\`,
	'\b':     `\b`,
	'\f':     `\f`,
	'\n':     `\n`,
	'\r':     `\r`,
	'\t':     `\t`,
	'\u2028': `\u2028`,
	'\u2029': `\u2029`,
}

type jsonField struct {
	key   string
	value any
}

type jsonObject []jsonField

func writeJSONString(out *strings.Builder, text string) {
	out.WriteByte('"')
	for _, character := range text {
		if escaped, found := jsonEscapes[character]; found {
			out.WriteString(escaped)
			continue
		}
		if character < firstPrintable {
			fmt.Fprintf(out, jsonUnicodeEscape, character)
			continue
		}
		out.WriteRune(character)
	}
	out.WriteByte('"')
}

func writeJSON(out *strings.Builder, value any) {
	switch typed := value.(type) {
	case string:
		writeJSONString(out, typed)
	case int:
		out.WriteString(strconv.Itoa(typed))
	case uint64:
		out.WriteString(strconv.FormatUint(typed, decimalBase))
	case bool:
		out.WriteString(strconv.FormatBool(typed))
	case []string:
		out.WriteByte('[')
		for index, item := range typed {
			if index > 0 {
				out.WriteByte(',')
			}
			writeJSONString(out, item)
		}
		out.WriteByte(']')
	case []jsonObject:
		out.WriteByte('[')
		for index, item := range typed {
			if index > 0 {
				out.WriteByte(',')
			}
			writeJSON(out, item)
		}
		out.WriteByte(']')
	case jsonObject:
		out.WriteByte('{')
		for index, field := range typed {
			if index > 0 {
				out.WriteByte(',')
			}
			writeJSONString(out, field.key)
			out.WriteByte(':')
			writeJSON(out, field.value)
		}
		out.WriteByte('}')
	}
}

func prettyFlatJSON(object jsonObject) string {
	var out strings.Builder
	out.WriteString("{\n")
	for index, field := range object {
		out.WriteString(jsonlPrettyIndent)
		writeJSONString(&out, field.key)
		out.WriteString(": ")
		writeJSON(&out, field.value)
		if index < len(object)-1 {
			out.WriteByte(',')
		}
		out.WriteByte('\n')
	}
	out.WriteString("}\n")
	return out.String()
}

func bounds(start, end int) string {
	if start == end {
		return strconv.Itoa(start)
	}
	return strconv.Itoa(start) + jsonlRangeSeparator + strconv.Itoa(end)
}

func ranges(lines []int) []string {
	if len(lines) == 0 {
		return nil
	}
	sorted := slices.Compact(slices.Sorted(slices.Values(lines)))
	var encoded []string
	start, end := sorted[0], sorted[0]
	for _, line := range sorted[1:] {
		if line == end+1 {
			end = line
			continue
		}
		encoded = append(encoded, bounds(start, end))
		start, end = line, line
	}
	return append(encoded, bounds(start, end))
}

type branchSummary struct {
	executed  int
	total     int
	uncovered []int
}

func summariseBranches(branches []Branch) branchSummary {
	summary := branchSummary{total: len(branches)}
	for _, branch := range branches {
		if len(branch.Hits) == 0 {
			summary.uncovered = append(summary.uncovered, branch.Line)
			continue
		}
		summary.executed++
	}
	return summary
}

type symbol struct {
	name     string
	start    int
	end      int
	branches []Branch
	measured bool
}

func fileSymbols(file *File) []symbol {
	functions := make(map[string][]Branch, len(file.Data.Functions))
	for _, function := range file.Data.Functions {
		functions[function.Name] = function.Branches
	}
	measured := len(file.Data.Functions) > 0
	var symbols []symbol
	for _, unit := range file.ClassesAndTraits() {
		for _, method := range unit.Methods {
			symbols = append(symbols, symbol{
				name: unit.Name + jsonlMethodSeparator + method.Name, start: method.StartLine, end: method.EndLine,
				branches: functions[unit.Name+methodArrow+method.Name], measured: measured,
			})
		}
	}
	for _, function := range file.Functions {
		symbols = append(symbols, symbol{name: function.NamespacedName, start: function.StartLine, end: function.EndLine, branches: functions[function.NamespacedName], measured: measured})
	}
	slices.SortStableFunc(symbols, func(a, b symbol) int {
		return cmp.Or(cmp.Compare(a.start, b.start), strings.Compare(a.name, b.name))
	})
	return symbols
}

func symbolRecord(each symbol, lines map[int]int) (jsonObject, bool) {
	executable := 0
	var uncovered []int
	for line := each.start; line <= each.end; line++ {
		tests, found := lines[line]
		if !found {
			continue
		}
		executable++
		if tests == 0 {
			uncovered = append(uncovered, line)
		}
	}
	if executable == 0 {
		return nil, false
	}
	branched := each.measured && len(each.branches) >= minimumBranches
	var branches branchSummary
	if branched {
		branches = summariseBranches(each.branches)
	}
	state := stateCovered
	switch {
	case len(uncovered) == executable:
		state = stateUncovered
	case len(uncovered) > 0, branched && len(branches.uncovered) > 0:
		state = statePartial
	}
	record := jsonObject{{keyName, ensureUTF8(each.name)}, {keyLines, bounds(each.start, each.end)}, {keyState, state}}
	if state == statePartial && len(uncovered) > 0 {
		record = append(record, jsonField{keyUncovered, ranges(uncovered)})
	}
	if branched {
		summary := jsonObject{{keyExecuted, branches.executed}, {keyTotal, branches.total}}
		if state != stateUncovered && len(branches.uncovered) > 0 {
			summary = append(summary, jsonField{keyUncovered, ranges(branches.uncovered)})
		}
		record = append(record, jsonField{keyBranches, summary})
	}
	return record, true
}

func fileRecord(file *File, relative string, totals *Totals) jsonObject {
	lines := make(map[int]int, len(file.Data.Lines))
	var uncovered []int
	for _, line := range file.Data.Lines {
		if line.Dead {
			continue
		}
		lines[line.Number] = len(line.Hits)
		if len(line.Hits) == 0 {
			uncovered = append(uncovered, line.Number)
		}
	}
	record := jsonObject{{keyFile, ensureUTF8(relative)}, {keyExecutable, totals.Lines.Total}, {keyExecuted, totals.Lines.Covered}}
	if len(uncovered) > 0 {
		record = append(record, jsonField{keyUncovered, ranges(uncovered)})
	}
	var symbols []jsonObject
	for _, each := range fileSymbols(file) {
		if found, kept := symbolRecord(each, lines); kept {
			symbols = append(symbols, found)
		}
	}
	if len(symbols) > 0 {
		record = append(record, jsonField{keySymbols, symbols})
	}
	return record
}

func record(object jsonObject) string {
	var out strings.Builder
	writeJSON(&out, object)
	return out.String() + jsonlRecordEnd
}

func JSONL(m *Model) []Document {
	root := m.Tree.Root.Name
	byPath := make(map[string]*Entry)
	for _, entry := range m.Tree.Ordered {
		if entry.Totals.Lines.Total == 0 {
			continue
		}
		byPath[strings.TrimPrefix(entry.Path, root+pathSeparator)] = entry
	}
	paths := slices.Sorted(maps.Keys(byPath))
	var coverage, tests strings.Builder
	covers := make(map[string]jsonObject)
	branchCoverage := false
	for _, relative := range paths {
		entry := byPath[relative]
		file := m.Files[entry.Index]
		branchCoverage = branchCoverage || len(file.Data.Functions) > 0
		coverage.WriteString(record(fileRecord(file, relative, &entry.Totals)))
		byTest := make(map[string][]int)
		for _, line := range file.Data.Lines {
			for _, test := range line.Hits {
				name := m.Tests.Names[test]
				byTest[name] = append(byTest[name], line.Number)
			}
		}
		for name, lines := range byTest {
			covers[name] = append(covers[name], jsonField{relative, ranges(lines)})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(covers)) {
		tests.WriteString(record(jsonObject{{keyTest, ensureUTF8(name)}, {keyCovers, covers[name]}}))
	}
	meta := jsonObject{
		{keySchemaVersion, jsonlSchemaVersion},
		{keyGenerator, jsonlGenerator},
		{keyGeneratedAt, jsonlGeneratedAt},
		{keySourceRoot, ensureUTF8(root)},
		{keyBranchCoverage, branchCoverage},
		{keyFiles, len(paths)},
		{keyExecutableLines, m.Tree.Root.Totals.Lines.Total},
		{keyExecutedLines, m.Tree.Root.Totals.Lines.Covered},
	}
	return []Document{
		{Path: jsonlCoverage, Content: coverage.String()},
		{Path: jsonlTests, Content: tests.String()},
		{Path: jsonlMeta, Content: prettyFlatJSON(meta)},
	}
}
