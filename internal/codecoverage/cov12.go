package codecoverage

import (
	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
)

const (
	cov12Header            = "<?php" + covOpening
	coverageClass          = `SebastianBergmann\CodeCoverage\CodeCoverage`
	ComparatorClass        = `SebastianBergmann\Comparator\Comparator`
	filterClass            = `SebastianBergmann\CodeCoverage\Filter`
	propCacheDirectory     = "cacheDirectory"
	propCheckUnintentional = "checkForUnintentionallyCoveredCode"
	propIncludeUncovered   = "includeUncoveredFiles"
	propIgnoreDeprecated   = "ignoreDeprecatedCode"
	propExcludedParents    = "parentClassesExcludedFromUnintentionallyCoveredCodeCheck"
	propUseAnnotations     = "useAnnotationsForIgnoringCode"
	propFilter             = "filter"
	propFiles              = "files"
	propIsFileCache        = "isFileCache"
	propData               = "data"
	propTests              = "tests"
	coverageProperties     = 9
	filterProperties       = 2
	processedProperties12  = 2
)

type UnlistedCode uint8

const (
	AllowUnlistedCode UnlistedCode = iota
	RefuseUnlistedCode
)

type testNames []string

func (n testNames) hits(w *serialWriter, hits Hits) {
	w.array(len(hits), func() {
		for position, test := range hits {
			w.integer(position)
			w.text(n[test])
		}
	})
}

func trueByPath(w *serialWriter, paths []string) {
	w.array(len(paths), func() {
		for _, path := range paths {
			w.key(path)
			w.boolean(true)
		}
	})
}

func Cov12(m *Model, options analysis.Options, unlisted UnlistedCode) string {
	names := testNames(m.Tests.Names)
	measured := make([]string, len(m.Tree.Ordered))
	for position, entry := range m.Tree.Ordered {
		measured[position] = m.Files[entry.Index].Data.Path
	}
	w := &serialWriter{}
	property := func(name string, value func()) { w.pair(privateProperty(coverageClass, name), value) }
	flag := func(name string, value bool) { property(name, func() { w.boolean(value) }) }
	w.object(coverageClass, coverageProperties, func() {
		property(propCacheDirectory, w.null)
		flag(propCheckUnintentional, unlisted == RefuseUnlistedCode)
		flag(propIncludeUncovered, true)
		flag(propIgnoreDeprecated, options.Deprecated == analysis.IgnoreDeprecated)
		property(propExcludedParents, func() {
			w.array(1, func() {
				w.integer(0)
				w.text(ComparatorClass)
			})
		})
		flag(propUseAnnotations, options.Annotations == analysis.HonourAnnotations)
		property(propFilter, func() {
			w.object(filterClass, filterProperties, func() {
				w.pair(privateProperty(filterClass, propFiles), func() { trueByPath(w, m.Loaded) })
				w.pair(privateProperty(filterClass, propIsFileCache), func() { trueByPath(w, measured) })
			})
		})
		property(propData, func() { processed12(w, m, names) })
		property(propTests, func() { testResults(w, m.Tests) })
	})
	return w.document(cov12Header)
}

func processed12(w *serialWriter, m *Model, names testNames) {
	branched := m.branched()
	w.object(processedData, processedProperties12, func() {
		w.pair(privateProperty(processedData, propLineCoverage), func() {
			w.array(len(m.Tree.Ordered), func() {
				for _, entry := range m.Tree.Ordered {
					data := m.Files[entry.Index].Data
					w.key(data.Path)
					writeLines(w, names, data.Lines)
				}
			})
		})
		w.pair(privateProperty(processedData, propFunctionCoverage), func() {
			w.array(len(branched), func() {
				for _, entry := range branched {
					data := m.Files[entry.Index].Data
					w.key(data.Path)
					functionCoverage(w, names, data.Functions)
				}
			})
		})
	})
}
