package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	fixedRoot               = "/srv/app"
	fixedSha                = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	evalSite                = "Foo.php(12)"
	convertCommandName      = "convert"
	formatFlag              = "--format"
	disableIgnoreFlag       = "--" + argDisableIgnore
	ignoreAnnotation        = "@codeCoverageIgnore"
	lineIgnore              = " // " + ignoreAnnotation
	ignoredDoc              = "    /** " + ignoreAnnotation + " */"
	annotations             = 3
	loopLine                = "foreach ($items as $item) {"
	loopBodyLine            = "$label .= $item;"
	beforeBaz               = "\n    public function baz("
	lcovLineThirteen        = "DA:13,"
	lcovLineFourteen        = "DA:14,"
	lcovLineTwentyOne       = "DA:21,"
	lcovLoopBranch          = "BRDA:13,"
	lcovBaz                 = "App\\Foo::baz"
	cloverLineThirteen      = `<line num="13"`
	cloverLineFourteen      = `<line num="14"`
	cloverLineTwentyOne     = `<line num="21"`
	cloverBaz               = `name="baz"`
	coberturaLineThirteen   = `<line number="13"`
	coberturaLineFourteen   = `<line number="14"`
	coberturaLineTwentyOne  = `<line number="21"`
	coberturaBaz            = `<method name="baz"`
	htmlLineThirteen        = `<td class="n">13</td><td class="t">1</td>`
	htmlLineFourteen        = `<td class="n">14</td><td class="t">1</td>`
	outFormat               = "out.%s"
	lcovFormat              = "lcov"
	cloverFormat            = "clover"
	coberturaFormat         = "cobertura"
	htmlFormat              = "html"
	unknownFormat           = "cov"
	lcovGolden              = "report.lcov"
	cloverGolden            = "report.clover.xml"
	coberturaGolden         = "report.cobertura.xml"
	missingReport           = "missing.json"
	lineThirteenRan         = `"13":[1]`
	lineThirteenNot         = `"13":[]`
	oddPath                 = `app/A&B<'>.php`
	oddLocation             = "/srv/app/" + oddPath
	staleSource             = "<?php\n"
	staleMessage            = "changed since the report was written"
	pathSeparator           = "/"
	sourceLinePrefix        = "SF:"
	testsFrom               = `"tests":["T\\A::one","T\\B::two"]`
	testsTo                 = `"tests":["T\\A::one","T\\B::two",{"bucket":"providers","class":"T\\A"},{"bucket":"between_tests"}]`
	lineNineFrom            = `"9":[0,1]`
	lineNineTo              = `"9":[0,1,2,3]`
	lineTwentyOneFrom       = `"21":[]`
	lineTwentyOneTo         = `"21":[2,3]`
	loopExitFrom            = `"kind":"LoopExit","line":13,"span":null,"hits":[]`
	loopExitTo              = `"kind":"LoopExit","line":13,"span":null,"hits":[3]`
	manyFiles               = 240
	manyNamespaces          = 3
	brokenEntry             = 150
	noBrokenEntry           = -1
	staleEntry              = 120
	manyPathFormat          = "app/F%04d.php"
	manySourceFormat        = "<?php\nnamespace Ns%d;\nclass C%d\n{\n    public function run(): int\n    {\n        return 1;\n    }\n}\n"
	manyEntryFormat         = `"%s":{"sha256":"%s","lines":{"7":%s},"functions":{"Ns%d\\C%d::run":{"span":[5,5,8,6],"outcomes":[],"loops":[]}}}`
	manyReportFormat        = `{"schema":"opcov-report/2","generator":{"opcov":"1.0.0","php":"8.5.12","zts":false,"vm":"HYBRID"},"settings":{"collect_paths":["app"],"exclude_paths":[],"exclude_pattern":null},"paths":{"mode":"relative","root":"%s"},"tests":["T::one"],"files":{%s}}` + "\n"
	manyNamespace           = "Ns%d"
	manyBrokenHit           = "[5]"
	manyHit                 = "[0]"
	manyMissed              = "[]"
	entrySeparator          = ","
	sectionFormat           = `<section id="f%d">`
	manyStaleSource         = "<?php\n// changed\n"
	packagedFileIndent      = "\n      <file "
	errConverts             = "convert to %s exits %d: %s"
	errFormatOutput         = "%s output:\n%s\nwant:\n%s"
	errContains             = "%s output lacks %q:\n%s"
	errContainsNot          = "%s output holds %q:\n%s"
	errDiffers              = "%s output differs between runs"
	errAttribute            = "<%s> lacks the attribute %s"
	errAttributeValue       = "<%s> %s=%q, want %q"
	errInteger              = "<%s> %s=%q is not an integer"
	errChildren             = "<%s> children %v, want %v"
	errNamed                = "%s does not hold the escaped path:\n%s"
	errPackages             = "%d packages, want %d"
	errFiles                = "files %v, want %v"
	errRefuseExit           = "%s exits %d, want %d: %s"
	attrName                = "name"
	tagMetrics              = "metrics"
	tagPackage              = "package"
	attrType                = "type"
	attrLineRate            = "line-rate"
	attrComplexity          = "complexity"
	attrTimestamp           = "timestamp"
	fixtureLocation         = "/srv/app/app/Foo.php"
	attrNumber              = "number"
	attrNum                 = "num"
	tagMethods              = "methods"
	tagMethod               = "method"
	tagLines                = "lines"
	tagLine                 = "line"
	attrGenerated           = "generated"
	attrFilename            = "filename"
	tagFile                 = "file"
	htmlDoctype             = "<!DOCTYPE html>"
	attrConditionCoverage   = "condition-coverage"
	lineCondition           = "cond"
	attrClover              = "clover"
	attrBranchRate          = "branch-rate"
	namespaceApp            = "App"
	lineThirteen            = "13"
	attrVersion             = "version"
	attrTrueCount           = "truecount"
	branchTrue              = "true"
	htmlUncoveredLine       = `<tr class="uncovered"><td class="n">21</td><td class="t">0</td>`
	htmlPartialLine         = `<tr class="partial"><td class="n">13</td><td class="t">1</td><td class="b">1/4</td>`
	htmlOutsideLine         = `<tr class="outside"><td class="n">21</td><td class="t">0</td><td class="b"></td><td class="o">data providers of T\A, between tests</td>`
	errNotRewritten         = "the fixture lacks the rewritten parts"
	htmlEscapedSource       = `<td class="s">&lt;?php</td>`
	htmlLineNineTests       = `<td class="n">9</td><td class="t">2</td>`
	htmlLastLine            = `<td class="n">29</td>`
	lineStatement           = "stmt"
	attrStatements          = "statements"
	tagSources              = "sources"
	attrSignature           = "signature"
	tagProject              = "project"
	attrPath                = "path"
	tagPackages             = "packages"
	attrNamespace           = "namespace"
	metricsFirst            = "metrics first"
	lineKinds               = "method, stmt or cond"
	mainFunction            = "{main}"
	attrLinesValid          = "lines-valid"
	attrLinesCovered        = "lines-covered"
	htmlLineTotals          = "Lines 8/9 (88%)"
	attrHits                = "hits"
	lcovBarFunction         = "FN:9,App\\Foo::bar\n"
	attrFalseCount          = "falsecount"
	attrElements            = "elements"
	coberturaDoctype        = `<!DOCTYPE coverage SYSTEM "http://cobertura.sourceforge.net/xml/coverage-04.dtd">`
	attrCoveredStatements   = "coveredstatements"
	attrCoveredMethods      = "coveredmethods"
	attrCoveredElements     = "coveredelements"
	attrCoveredConditionals = "coveredconditionals"
	conditionOnBranches     = "condition-coverage exactly on branch lines"
	attrConditionals        = "conditionals"
	tagClasses              = "classes"
	tagClass                = "class"
	lcovEngineBranch        = "BRDA:16,"
	lcovLoopBranches        = "BRDA:13,5,2,0\nBRDA:13,5,3,0\n"
	lcovUnreachedBranch     = "BRDA:13,4,6,-\n"
	lcovUnseenOutcome       = "BRDA:13,4,6,0\n"
	lcovTakenBranch         = "BRDA:13,4,5,1\n"
	attrBranchesValid       = "branches-valid"
	attrBranchesCovered     = "branches-covered"
	attrBranch              = "branch"
	classFoo                = `App\Foo`
	threeUntaken            = "3"
	oneTaken                = "1"
	loopConditionCoverage   = "25% (1/4)"
	fixtureLineRate         = "0.8888"
	decimalBase             = 10
	bitSize64               = 64
)

var allFormats = []string{lcovFormat, cloverFormat, coberturaFormat, htmlFormat}

func convertTo(t *testing.T, directory, reportPath, format string, flags ...string) string {
	t.Helper()
	out := filepath.Join(directory, fmt.Sprintf(outFormat, format))
	got := runOpcov(append([]string{convertCommandName, reportPath, formatFlag, format, outputFlag, out}, flags...)...)
	if got.code != exitOK {
		t.Fatalf(errConverts, format, got.code, got.stderr)
	}
	return readFile(t, out)
}

func fixedReport(t *testing.T, report string) (string, string) {
	t.Helper()
	directory := workspace(t)
	path := filepath.Join(directory, reportName)
	writeFile(t, path, report)
	return directory, path
}

func converted(t *testing.T, format string) string {
	t.Helper()
	directory, path := fixedReport(t, fooReport(fixedRoot, fixedSha, extras{}))
	first := convertTo(t, directory, path, format, disableIgnoreFlag)
	if second := convertTo(t, directory, path, format, disableIgnoreFlag); second != first {
		t.Errorf(errDiffers, format)
	}
	return first
}

func expectContains(t *testing.T, format, output string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(output, part) {
			t.Errorf(errContains, format, part, output)
		}
	}
}

func expectLacks(t *testing.T, format, output string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(output, part) {
			t.Errorf(errContainsNot, format, part, output)
		}
	}
}

func expectAttributes(t *testing.T, element *node, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, present := element.attribute(name); !present {
			t.Errorf(errAttribute, element.name, name)
		}
	}
}

func expectAttribute(t *testing.T, element *node, name, want string) {
	t.Helper()
	if got, _ := element.attribute(name); got != want {
		t.Errorf(errAttributeValue, element.name, name, got, want)
	}
}

func expectInteger(t *testing.T, element *node, name string) {
	t.Helper()
	value, _ := element.attribute(name)
	if _, err := strconv.ParseUint(value, decimalBase, bitSize64); err != nil {
		t.Errorf(errInteger, element.name, name, value)
	}
}

func expectChildren(t *testing.T, element *node, want ...string) {
	t.Helper()
	if got := element.names(); !slices.Equal(got, want) {
		t.Errorf(errChildren, element.name, got, want)
	}
}

func TestLcovMatchesTheDocumentedMapping(t *testing.T) {
	lcov := converted(t, lcovFormat)
	if want := golden(t, lcovGolden); lcov != want {
		t.Errorf(errFormatOutput, lcovFormat, lcov, want)
	}
	expectContains(t, lcovFormat, lcov,
		lcovUnseenOutcome,
		lcovLoopBranches,
		lcovBarFunction)
	expectLacks(t, lcovFormat, lcov, lcovEngineBranch, mainFunction)
}

func TestLcovMarksBranchesOnUnexecutedLinesAsNotReached(t *testing.T) {
	unexecuted := strings.Replace(fooReport(fixedRoot, fixedSha, extras{}), lineThirteenRan, lineThirteenNot, 1)
	directory, path := fixedReport(t, unexecuted)
	lcov := convertTo(t, directory, path, lcovFormat, disableIgnoreFlag)
	expectContains(t, lcovFormat, lcov, lcovUnreachedBranch, lcovTakenBranch)
}

func TestCloverHasTheStructureOfThePHPCloverSchema(t *testing.T) {
	clover := converted(t, cloverFormat)
	if want := golden(t, cloverGolden); clover != want {
		t.Errorf(errFormatOutput, cloverFormat, clover, want)
	}
	coverage := parseXML(t, clover)
	expectAttributes(t, coverage, attrClover, attrGenerated)
	expectInteger(t, coverage, attrGenerated)
	expectChildren(t, coverage, tagProject)
	projectNode := coverage.children[0]
	expectInteger(t, projectNode, attrTimestamp)
	if got := projectNode.names()[:2]; !slices.Equal(got, []string{tagMetrics, tagPackage}) {
		t.Errorf(errChildren, projectNode.name, got, []string{tagMetrics, tagPackage})
	}
	for _, metrics := range coverage.tagged(tagMetrics) {
		expectAttributes(t, metrics, attrComplexity, attrElements, attrCoveredElements, attrConditionals, attrCoveredConditionals, attrStatements, attrCoveredStatements, attrCoveredMethods, tagMethods)
	}
	pkg := projectNode.children[1]
	expectAttribute(t, pkg, attrName, namespaceApp)
	expectChildren(t, pkg, tagMetrics, tagFile)
	file := pkg.children[1]
	expectAttribute(t, file, attrName, fixtureLocation)
	expectAttribute(t, file, attrPath, fixtureLocation)
	if file.children[0].name != tagMetrics {
		t.Errorf(errChildren, file.name, file.names(), metricsFirst)
	}
	expectAttribute(t, file.children[1], attrName, classFoo)
	expectAttribute(t, file.children[1], attrNamespace, namespaceApp)
	var condition *node
	for _, line := range file.children {
		if line.name != tagLine {
			continue
		}
		expectInteger(t, line, attrNum)
		if kind, _ := line.attribute(attrType); !slices.Contains([]string{tagMethod, lineStatement, lineCondition}, kind) {
			t.Errorf(errAttributeValue, line.name, attrType, kind, lineKinds)
		}
		if num, _ := line.attribute(attrNum); num == lineThirteen {
			condition = line
		}
	}
	expectAttribute(t, condition, attrType, lineCondition)
	expectAttribute(t, condition, attrTrueCount, oneTaken)
	expectAttribute(t, condition, attrFalseCount, threeUntaken)
}

func TestCoberturaHasTheStructureOfItsDTD(t *testing.T) {
	cobertura := converted(t, coberturaFormat)
	if want := golden(t, coberturaGolden); cobertura != want {
		t.Errorf(errFormatOutput, coberturaFormat, cobertura, want)
	}
	expectContains(t, coberturaFormat, cobertura, coberturaDoctype)
	coverage := parseXML(t, cobertura)
	expectAttributes(t, coverage, attrLineRate, attrBranchRate, attrLinesCovered, attrLinesValid, attrBranchesCovered, attrBranchesValid, attrComplexity, attrVersion, attrTimestamp)
	expectChildren(t, coverage, tagSources, tagPackages)
	rates := []string{attrLineRate, attrBranchRate, attrComplexity}
	for _, pkg := range coverage.tagged(tagPackage) {
		expectAttributes(t, pkg, append([]string{attrName}, rates...)...)
		expectChildren(t, pkg, tagClasses)
	}
	for _, class := range coverage.tagged(tagClass) {
		expectAttributes(t, class, append([]string{attrName, attrFilename}, rates...)...)
		expectChildren(t, class, tagMethods, tagLines)
	}
	for _, method := range coverage.tagged(tagMethod) {
		expectAttributes(t, method, append([]string{attrName, attrSignature}, rates...)...)
		expectChildren(t, method, tagLines)
	}
	var loopLine *node
	for _, line := range coverage.tagged(tagLine) {
		expectAttributes(t, line, attrNumber, attrHits)
		branch, _ := line.attribute(attrBranch)
		if _, conditional := line.attribute(attrConditionCoverage); (branch == branchTrue) != conditional {
			t.Errorf(errAttribute, line.name, conditionOnBranches)
		}
		if number, _ := line.attribute(attrNumber); number == lineThirteen && loopLine == nil {
			loopLine = line
		}
	}
	expectAttribute(t, loopLine, attrConditionCoverage, loopConditionCoverage)
	expectAttribute(t, coverage, attrLineRate, fixtureLineRate)
}

func TestEvalEntriesAreLeftOutOfEveryFormat(t *testing.T) {
	directory, reportPath := project(t, extras{})
	plain := make(map[string]string, len(allFormats))
	for _, format := range allFormats {
		plain[format] = convertTo(t, directory, reportPath, format)
	}
	writeFile(t, reportPath, withEvalEntry(readFile(t, reportPath)))
	for _, format := range allFormats {
		converted := convertTo(t, directory, reportPath, format)
		expectLacks(t, format, converted, evalSite)
		if converted != plain[format] {
			t.Errorf(errFormatOutput, format, converted, plain[format])
		}
	}
}

func TestXMLEscapesPaths(t *testing.T) {
	odd := strings.ReplaceAll(fooReport(fixedRoot, fixedSha, extras{}), fixtureSource, oddPath)
	directory, path := fixedReport(t, odd)
	for _, format := range []string{cloverFormat, coberturaFormat} {
		document := convertTo(t, directory, path, format, disableIgnoreFlag)
		named := false
		for each := range parseXML(t, document).descendants() {
			name, _ := each.attribute(attrName)
			filename, _ := each.attribute(attrFilename)
			named = named || name == oddPath || filename == oddPath || name == oddLocation
		}
		if !named {
			t.Errorf(errNamed, format, document)
		}
	}
}

func TestHTMLShowsEverySourceLineWithItsCoverage(t *testing.T) {
	directory, reportPath := project(t, extras{})
	html := convertTo(t, directory, reportPath, htmlFormat)
	if !strings.HasPrefix(html, htmlDoctype) {
		t.Errorf(errContains, htmlFormat, htmlDoctype, html)
	}
	expectContains(t, htmlFormat, html,
		htmlEscapedSource,
		htmlUncoveredLine,
		htmlPartialLine,
		htmlLastLine)
}

func TestHTMLRefusesAChangedSourceWithExitCodeTwo(t *testing.T) {
	directory, reportPath := project(t, extras{})
	writeFile(t, filepath.Join(directory, fixtureSource), staleSource)
	out := filepath.Join(directory, fmt.Sprintf(outFormat, htmlFormat))
	got := runOpcov(convertCommandName, reportPath, formatFlag, htmlFormat, outputFlag, out)
	if got.code != exitFailed {
		t.Fatalf(errRefuseExit, htmlFormat, got.code, exitFailed, got.stderr)
	}
	expectContains(t, htmlFormat, got.stderr, staleMessage)
	if exists(out) {
		t.Errorf(errWritten, out)
	}
}

func TestConvertReportsUnreadableInputAndUnknownFormatsWithExitCodeTwo(t *testing.T) {
	directory := workspace(t)
	out := filepath.Join(directory, fmt.Sprintf(outFormat, lcovFormat))
	got := runOpcov(convertCommandName, filepath.Join(directory, missingReport), formatFlag, lcovFormat, outputFlag, out)
	if got.code != exitFailed {
		t.Fatalf(errRefuseExit, missingReport, got.code, exitFailed, got.stderr)
	}
	expectContains(t, lcovFormat, got.stderr, missingReport)
	_, path := fixedReport(t, fooReport(fixedRoot, fixedSha, extras{}))
	if got := runOpcov(convertCommandName, path, formatFlag, unknownFormat, outputFlag, out); got.code != exitFailed {
		t.Errorf(errRefuseExit, unknownFormat, got.code, exitFailed, got.stderr)
	}
}

func withBuckets(t *testing.T, report string) string {
	t.Helper()
	rewritten := strings.NewReplacer(testsFrom, testsTo, lineNineFrom, lineNineTo, lineTwentyOneFrom, lineTwentyOneTo, loopExitFrom, loopExitTo).Replace(report)
	if rewritten == report {
		t.Fatalf(errSetup, reportName, errNotRewritten)
	}
	return rewritten
}

func TestBucketsAreNotCountedAsTestsInLcovCloverOrCobertura(t *testing.T) {
	directory, path := fixedReport(t, withBuckets(t, fooReport(fixedRoot, fixedSha, extras{})))
	for format, name := range map[string]string{lcovFormat: lcovGolden, cloverFormat: cloverGolden, coberturaFormat: coberturaGolden} {
		if got, want := convertTo(t, directory, path, format, disableIgnoreFlag), golden(t, name); got != want {
			t.Errorf(errFormatOutput, format, got, want)
		}
	}
}

func TestHTMLNamesTheBucketsBesideALineAndCountsOnlyTests(t *testing.T) {
	directory, reportPath := project(t, extras{})
	writeFile(t, reportPath, withBuckets(t, readFile(t, reportPath)))
	html := convertTo(t, directory, reportPath, htmlFormat)
	expectContains(t, htmlFormat, html,
		htmlOutsideLine,
		htmlLineNineTests,
		htmlLineTotals)
}

func manyPath(index int) string {
	return fmt.Sprintf(manyPathFormat, index)
}

func manyReport(t *testing.T, broken int) (string, string) {
	t.Helper()
	directory := workspace(t)
	entries := make([]string, manyFiles)
	for index := range manyFiles {
		source := fmt.Sprintf(manySourceFormat, index%manyNamespaces, index)
		writeFile(t, filepath.Join(directory, manyPath(index)), source)
		hit := manyMissed
		switch {
		case index == broken:
			hit = manyBrokenHit
		case index%2 == 0:
			hit = manyHit
		}
		entries[index] = fmt.Sprintf(manyEntryFormat, manyPath(index), digest([]byte(source)), hit, index%manyNamespaces, index)
	}
	reportPath := filepath.Join(directory, reportName)
	writeFile(t, reportPath, fmt.Sprintf(manyReportFormat, directory, strings.Join(entries, entrySeparator)))
	return directory, reportPath
}

func fileName(location string) string {
	return location[strings.LastIndex(location, pathSeparator)+1:]
}

func TestLcovListsFilesInPathOrderWhateverTheWorkerCount(t *testing.T) {
	directory, reportPath := manyReport(t, noBrokenEntry)
	first := convertTo(t, directory, reportPath, lcovFormat)
	var files, want []string
	for line := range strings.Lines(first) {
		if location, isSource := strings.CutPrefix(strings.TrimSuffix(line, lineEnd), sourceLinePrefix); isSource {
			files = append(files, fileName(location))
		}
	}
	for index := range manyFiles {
		want = append(want, fileName(manyPath(index)))
	}
	if !slices.Equal(files, want) {
		t.Errorf(errFiles, files, want)
	}
	if again := convertTo(t, directory, reportPath, lcovFormat); again != first {
		t.Errorf(errDiffers, lcovFormat)
	}
}

func TestCloverGroupsInterleavedNamespacesIntoPackagesInPathOrder(t *testing.T) {
	directory, reportPath := manyReport(t, noBrokenEntry)
	clover := convertTo(t, directory, reportPath, cloverFormat)
	packages := parseXML(t, clover).tagged(tagPackage)
	if len(packages) != manyNamespaces {
		t.Fatalf(errPackages, len(packages), manyNamespaces)
	}
	for namespace, pkg := range packages {
		expectAttribute(t, pkg, attrName, fmt.Sprintf(manyNamespace, namespace))
		var files, want []string
		for _, file := range pkg.children {
			if file.name == tagFile {
				name, _ := file.attribute(attrName)
				files = append(files, fileName(name))
			}
		}
		for index := namespace; index < manyFiles; index += manyNamespaces {
			want = append(want, fileName(manyPath(index)))
		}
		if !slices.Equal(files, want) {
			t.Errorf(errFiles, files, want)
		}
	}
	expectContains(t, cloverFormat, clover, packagedFileIndent)
}

func TestAnInvalidEntryFailsTheConversionNamingItAndWritesNothing(t *testing.T) {
	directory, reportPath := manyReport(t, brokenEntry)
	for _, format := range allFormats {
		out := filepath.Join(directory, fmt.Sprintf(outFormat, format))
		got := runOpcov(convertCommandName, reportPath, formatFlag, format, outputFlag, out)
		if got.code != exitFailed {
			t.Errorf(errRefuseExit, format, got.code, exitFailed, got.stderr)
		}
		expectContains(t, format, got.stderr, manyPath(brokenEntry))
		if exists(out) {
			t.Errorf(errWritten, out)
		}
	}
}

func TestHTMLReadsEverySourceInParallel(t *testing.T) {
	directory, reportPath := manyReport(t, noBrokenEntry)
	html := convertTo(t, directory, reportPath, htmlFormat)
	expectContains(t, htmlFormat, html, fmt.Sprintf(sectionFormat, manyFiles-1))
	writeFile(t, filepath.Join(directory, manyPath(staleEntry)), manyStaleSource)
	out := filepath.Join(directory, fmt.Sprintf(outFormat, htmlFormat))
	got := runOpcov(convertCommandName, reportPath, formatFlag, htmlFormat, outputFlag, out)
	if got.code != exitFailed {
		t.Fatalf(errRefuseExit, htmlFormat, got.code, exitFailed, got.stderr)
	}
	expectContains(t, htmlFormat, got.stderr, manyPath(staleEntry))
}

func annotatedProject(t *testing.T) (string, string) {
	t.Helper()
	source := readFile(t, filepath.Join(fixtureDir, fixtureSource))
	annotated := strings.NewReplacer(loopLine, loopLine+lineIgnore, loopBodyLine, loopBodyLine+lineIgnore, beforeBaz, ignoredDoc+beforeBaz).Replace(source)
	if strings.Count(annotated, ignoreAnnotation) != annotations {
		t.Fatalf(errSetup, fixtureSource, errNotRewritten)
	}
	return projectWith(t, annotated, extras{})
}

func TestEveryFormatLeavesOutWhatTheAnnotationsIgnoreUnlessDisabled(t *testing.T) {
	directory, reportPath := annotatedProject(t)
	for format, counted := range map[string][]string{
		lcovFormat:      {lcovLineThirteen, lcovLineFourteen, lcovLineTwentyOne, lcovLoopBranch, lcovBaz},
		cloverFormat:    {cloverLineThirteen, cloverLineFourteen, cloverLineTwentyOne, cloverBaz},
		coberturaFormat: {coberturaLineThirteen, coberturaLineFourteen, coberturaLineTwentyOne, coberturaBaz},
		htmlFormat:      {htmlLineThirteen, htmlLineFourteen, htmlUncoveredLine},
	} {
		expectLacks(t, format, convertTo(t, directory, reportPath, format), counted...)
		expectContains(t, format, convertTo(t, directory, reportPath, format, disableIgnoreFlag), counted...)
	}
}

func TestHonouringTheAnnotationsNeedsTheSources(t *testing.T) {
	directory, path := fixedReport(t, fooReport(fixedRoot, fixedSha, extras{}))
	for _, format := range allFormats {
		out := filepath.Join(directory, fmt.Sprintf(outFormat, format))
		got := runOpcov(convertCommandName, path, formatFlag, format, outputFlag, out)
		if got.code != exitFailed {
			t.Errorf(errRefuseExit, format, got.code, exitFailed, got.stderr)
		}
		expectContains(t, format, got.stderr, fixtureLocation)
		if exists(out) {
			t.Errorf(errWritten, out)
		}
	}
}
