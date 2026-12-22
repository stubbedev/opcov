package codecoverage

import (
	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	covHeader              = "<?php " + analysis.LineComment + " phpunit/php-code-coverage serialization format 4" + covOpening
	covOpening             = "\nreturn \\unserialize(<<<'END_OF_COVERAGE_SERIALIZATION'\n"
	covFooter              = "\nEND_OF_COVERAGE_SERIALIZATION\n);"
	covSerializationFormat = 4
	covTimestamp           = "Thu Jan 1 0:00:00 UTC 1970"
	covRuntimeName         = "PHP"
	covRuntimeVendorURL    = "https://www.php.net/"
	covDriverName          = "opcov"
	processedData          = `SebastianBergmann\CodeCoverage\Data\ProcessedCodeCoverageData`
	processedFunction      = `SebastianBergmann\CodeCoverage\Data\ProcessedFunctionCoverageData`
	processedPath          = `SebastianBergmann\CodeCoverage\Data\ProcessedPathCoverageData`
	processedBranch        = `SebastianBergmann\CodeCoverage\Data\ProcessedBranchCoverageData`
	keyBuildInformation    = "buildInformation"
	keyTimestamp           = "timestamp"
	keyRuntime             = "runtime"
	keyVersion             = "version"
	keyVendorURL           = "vendorUrl"
	keyPHPCodeCoverage     = "phpCodeCoverage"
	keySerialization       = "serializationFormat"
	keyDriverInformation   = "driverInformation"
	keyBasePath            = "basePath"
	keyCodeCoverage        = "codeCoverage"
	keyTestResults         = "testResults"
	keySize                = "size"
	keyStatus              = "status"
	keyTime                = "time"
	propLineCoverage       = "lineCoverage"
	propTestIDToIndex      = "testIdToIndex"
	propNextTestIndex      = "nextTestIndex"
	propFunctionCoverage   = "functionCoverage"
	propSeeded             = "filesSeededFromStaticAnalysis"
	propCollectsHitCounts  = "collectsHitCounts"
	propLineSorted         = "lineCoverageSorted"
	propFunctionSorted     = "functionCoverageSorted"
	propBranches           = "branches"
	propPaths              = "paths"
	propPath               = "path"
	propOpStart            = "op_start"
	propOpEnd              = "op_end"
	propLineStart          = "line_start"
	propLineEnd            = "line_end"
	propHit                = "hit"
	propOut                = "out"
	propOutHit             = "out_hit"
	processedProperties    = 8
	functionProperties     = 2
	branchProperties       = 7
	pathProperties         = 2
	buildEntries           = 3
	runtimeEntries         = 3
	coverageEntries        = 3
	driverEntries          = 2
	covEntries             = 4
	testResultEntries      = 3
	singleHit              = 1
)

type pccIndexes map[report.TestIndex]int

func (p pccIndexes) hits(w *serialWriter, hits Hits) {
	w.array(len(hits), func() {
		for _, test := range hits {
			w.integer(p[test])
			w.integer(singleHit)
		}
	})
}

type hitsWriter interface {
	hits(w *serialWriter, hits Hits)
}

func (m *Model) branched() []*Entry {
	var branched []*Entry
	for _, entry := range m.Tree.Ordered {
		if len(m.Files[entry.Index].Data.Functions) > 0 {
			branched = append(branched, entry)
		}
	}
	return branched
}

func writeLines(w *serialWriter, tests hitsWriter, lines []Line) {
	w.array(len(lines), func() {
		for _, line := range lines {
			w.integer(line.Number)
			if line.Dead {
				w.null()
				continue
			}
			tests.hits(w, line.Hits)
		}
	})
}

func (w *serialWriter) pair(key string, value func()) {
	w.text(key)
	value()
}

func Cov(m *Model, generator report.Generator) string {
	indexes := make(pccIndexes, len(m.Tests.Ran))
	for position, test := range m.Tests.Ran {
		indexes[test] = position
	}
	root := m.Tree.Root.Name
	if len(m.Tree.Ordered) == 0 {
		root = ""
	}
	branched := m.branched()
	renamed := len(m.Tree.Ordered) > 0
	w := &serialWriter{}
	w.array(covEntries, func() {
		w.pair(keyBuildInformation, func() { buildInformation(w, generator) })
		w.pair(keyBasePath, func() { w.text(root) })
		w.pair(keyCodeCoverage, func() {
			w.object(processedData, processedProperties, func() {
				w.pair(privateProperty(processedData, propLineCoverage), func() {
					w.array(len(m.Tree.Ordered), func() {
						for _, entry := range m.Tree.Ordered {
							w.key(entry.Relative)
							writeLines(w, indexes, m.Files[entry.Index].Data.Lines)
						}
					})
				})
				w.pair(privateProperty(processedData, propTestIDToIndex), func() {
					w.array(len(m.Tests.Ran), func() {
						for position, test := range m.Tests.Ran {
							w.key(m.Tests.Names[test])
							w.integer(position)
						}
					})
				})
				w.pair(privateProperty(processedData, propNextTestIndex), func() { w.integer(len(m.Tests.Ran)) })
				w.pair(privateProperty(processedData, propFunctionCoverage), func() {
					w.array(len(branched), func() {
						for _, entry := range branched {
							w.key(entry.Relative)
							functionCoverage(w, indexes, m.Files[entry.Index].Data.Functions)
						}
					})
				})
				w.pair(privateProperty(processedData, propSeeded), func() { w.array(0, func() {}) })
				w.pair(privateProperty(processedData, propCollectsHitCounts), func() { w.boolean(false) })
				w.pair(privateProperty(processedData, propLineSorted), func() { w.boolean(!renamed) })
				w.pair(privateProperty(processedData, propFunctionSorted), func() { w.boolean(!renamed) })
			})
		})
		w.pair(keyTestResults, func() {
			testResults(w, m.Tests)
		})
	})
	return w.document(covHeader)
}

func testResults(w *serialWriter, tests Tests) {
	w.array(len(tests.Ran), func() {
		for _, test := range tests.Ran {
			w.key(tests.Names[test])
			w.array(testResultEntries, func() {
				w.pair(keySize, func() { w.text(unknownTestValue) })
				w.pair(keyStatus, func() { w.text(unknownTestValue) })
				w.pair(keyTime, w.zeroFloat)
			})
		}
	})
}

func (w *serialWriter) document(header string) string {
	return header + w.out.String() + covFooter
}

func buildInformation(w *serialWriter, generator report.Generator) {
	w.array(buildEntries, func() {
		w.pair(keyTimestamp, func() { w.text(covTimestamp) })
		w.pair(keyRuntime, func() {
			w.array(runtimeEntries, func() {
				w.pair(keyName, func() { w.text(covRuntimeName) })
				w.pair(keyVersion, func() { w.text(generator.PHP) })
				w.pair(keyVendorURL, func() { w.text(covRuntimeVendorURL) })
			})
		})
		w.pair(keyPHPCodeCoverage, func() {
			w.array(coverageEntries, func() {
				w.pair(keyVersion, func() { w.text(PHPCodeCoverageVersion) })
				w.pair(keySerialization, func() { w.integer(covSerializationFormat) })
				w.pair(keyDriverInformation, func() {
					w.array(driverEntries, func() {
						w.pair(keyName, func() { w.text(covDriverName) })
						w.pair(keyVersion, func() { w.text(generator.Opcov) })
					})
				})
			})
		})
	})
}

func functionCoverage(w *serialWriter, tests hitsWriter, functions []FunctionCoverage) {
	w.array(len(functions), func() {
		for _, function := range functions {
			w.key(function.Name)
			w.object(processedFunction, functionProperties, func() {
				w.pair(propBranches, func() {
					w.array(len(function.Branches), func() {
						for _, branch := range function.Branches {
							w.integer(branch.ID)
							w.object(processedBranch, branchProperties, func() {
								w.pair(propOpStart, func() { w.integer(branch.Site) })
								w.pair(propOpEnd, func() { w.integer(branch.Site) })
								w.pair(propLineStart, func() { w.integer(branch.Line) })
								w.pair(propLineEnd, func() { w.integer(branch.Line) })
								w.pair(propHit, func() { tests.hits(w, branch.Hits) })
								w.pair(propOut, func() { w.array(0, func() {}) })
								w.pair(propOutHit, func() { w.array(0, func() {}) })
							})
						}
					})
				})
				w.pair(propPaths, func() {
					w.array(len(function.Paths), func() {
						for _, path := range function.Paths {
							w.integer(path.ID)
							w.object(processedPath, pathProperties, func() {
								w.pair(propPath, func() {
									w.array(len(path.Branches), func() {
										for position, branch := range path.Branches {
											w.integer(position)
											w.integer(branch)
										}
									})
								})
								w.pair(propHit, func() { tests.hits(w, path.Hits) })
							})
						}
					})
				})
			})
		}
	})
}
