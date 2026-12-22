package codecoverage

import (
	"crypto/sha1" //nolint:gosec
	"encoding/hex"
	"fmt"
	"maps"
	"slices"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/report"
)

const errAnalyse = "cannot analyse %s: %w"

type Processed struct {
	Path   string
	Data   Data
	Found  analysis.Result
	Source Source
}

func Reported(file report.FileCoverage) bool {
	return len(file.Lines) > 0
}

func Process(tests report.TestTable, version token.Version, options analysis.Options, disk string, coverage report.FileCoverage, content []byte, detail PathDetail) (Processed, error) {
	text := string(content)
	found, err := analysis.Analyse(text, version, options)
	if err != nil {
		return Processed{}, fmt.Errorf(errAnalyse, disk, err)
	}
	digest := sha1.Sum(content) //nolint:gosec
	ignored := Ignored{}
	if options.Annotations == analysis.HonourAnnotations {
		ignored = IgnoredLines(found.Ignored)
	}
	data, err := Collect(tests, disk, coverage, newLineFilter(text, ignored, &found, options.Release), detail)
	if err != nil {
		return Processed{}, err
	}
	return Processed{
		Path:   disk,
		Data:   data,
		Found:  found,
		Source: Source{Text: text, Version: version, SHA1: hex.EncodeToString(digest[:])},
	}, nil
}

type Model struct {
	Tree    Tree
	Files   []*File
	Sources []Source
	Tests   Tests
	Loaded  []string
}

func NewModel(processed []Processed, loaded []string, tests report.TestTable) Model {
	paths := make([]string, len(processed))
	model := Model{Files: make([]*File, len(processed)), Sources: make([]Source, len(processed)), Loaded: loaded}
	parallel.For(len(processed), func(index int) {
		file := NewFile(processed[index].Data, processed[index].Found)
		model.Files[index] = &file
	})
	ran := make(map[report.TestIndex]bool)
	for index := range processed {
		paths[index] = processed[index].Path
		model.Sources[index] = processed[index].Source
		for _, test := range processed[index].Data.Tests {
			ran[test] = true
		}
	}
	model.Tree = NewTree(paths)
	for index, file := range model.Files {
		model.Tree.Record(index, file.Totals())
	}
	model.Tests = Tests{Names: tests.Tests(), Ran: slices.Sorted(maps.Keys(ran))}
	return model
}

func (m *Model) Classes() Classes {
	var classes Classes
	for _, entry := range m.Tree.Ordered {
		classes.Add(m.Files[entry.Index].ClassSummaries())
	}
	return classes
}
