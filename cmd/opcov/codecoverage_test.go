package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/canonical/canonicaltest"
)

const (
	codeCoverageFixtures = "testdata/codecoverage"
	fixtureProject       = "project"
	fixtureGolden        = "golden"
	fixtureReport        = "report.json"
	shaPattern           = `@SHA:([^@]+)@`
	serializedPattern    = `s:\d+:"([^"]*)"`
	serializedLength     = `s:@LEN@:"`
	serializedEnd        = `"`
	convertedName        = "converted"
	errRead              = "reading %s: %v"
	errGolden            = "%s %s differs from %s:\n%s\nwant:\n%s"
	errMissingGolden     = "%s %s wrote %s, which has no golden file"
	errMissingOutput     = "%s %s did not write %s"
	errRefusal           = "convert %v exits %d with %q, want exit code 2 and %q"
	errWrote             = "convert %v wrote %s"
	treeFixture          = "tree"
	targetsFixture       = "targets"
	targetsTests         = "tests"
	targetingFlag        = "--coverage-targeting"
	pathCoverageFlag     = "--path-coverage"
	strictFlag           = "--strict-coverage"
	php12Format          = "php-12"
	errWarnings          = "convert %v warns\n%s\nwant\n%s"
)

var (
	shaReference    = regexp.MustCompile(shaPattern)
	serializedToken = regexp.MustCompile(serializedPattern)
)

type conversion struct {
	golden string
	args   []string
}

var conversions = []conversion{
	{"text.txt", []string{formatFlag, "text"}},
	{"text-colors.txt", []string{formatFlag, "text", "--colors", "--low-upper-bound", "40", "--high-lower-bound", "80"}},
	{"text-uncovered.txt", []string{formatFlag, "text", "--show-uncovered-for-coverage-text"}},
	{"text-summary.txt", []string{formatFlag, "text", "--only-summary-for-coverage-text"}},
	{"crap4j.xml", []string{formatFlag, "crap4j"}},
	{"crap4j-threshold.xml", []string{formatFlag, "crap4j", "--crap4j-threshold", "5"}},
	{"openclover.xml", []string{formatFlag, "openclover"}},
	{"xml", []string{formatFlag, "phpunit-xml"}},
	{"xml-nosource", []string{formatFlag, "phpunit-xml", "--exclude-source-from-xml-coverage"}},
	{"jsonl", []string{formatFlag, "jsonl"}},
	{"coverage.cov", []string{formatFlag, "php"}},
	{"disable-ignore/openclover.xml", []string{formatFlag, "openclover", disableIgnoreFlag}},
	{"ignore-deprecated/openclover.xml", []string{formatFlag, "openclover", "--ignore-deprecated-code"}},
	{"coverage-12.cov", []string{formatFlag, php12Format}},
	{"disregard/coverage-12.cov", []string{formatFlag, php12Format, disableIgnoreFlag, "--ignore-deprecated-code"}},
	{"targeting/coverage.cov", targeted("php")},
	{"targeting/coverage-12.cov", targeted(php12Format)},
	{"targeting/openclover.xml", targeted("openclover")},
	{"targeting/xml", targeted("phpunit-xml")},
	{"strict/coverage.cov", targeted("php", strictFlag)},
	{"strict/coverage-12.cov", targeted(php12Format, strictFlag)},
	{"strict/openclover.xml", targeted("openclover", strictFlag)},
	{"path-coverage/text.txt", []string{formatFlag, "text", pathCoverageFlag}},
	{"path-coverage/text-colors.txt", []string{formatFlag, "text", pathCoverageFlag, "--colors", "--low-upper-bound", "40", "--high-lower-bound", "80"}},
	{"path-coverage/crap4j.xml", []string{formatFlag, "crap4j", pathCoverageFlag}},
	{"path-coverage/xml", []string{formatFlag, "phpunit-xml", pathCoverageFlag}},
	{"path-coverage/coverage.cov", []string{formatFlag, "php", pathCoverageFlag}},
	{"path-coverage/coverage-12.cov", []string{formatFlag, php12Format, pathCoverageFlag}},
	{"path-coverage/disable-ignore.cov", []string{formatFlag, "php", pathCoverageFlag, disableIgnoreFlag}},
	{"path-coverage-targeting/coverage.cov", targeted("php", pathCoverageFlag)},
	{"path-coverage-targeting/coverage-12.cov", targeted(php12Format, pathCoverageFlag)},
}

func targeted(format string, extra ...string) []string {
	return append([]string{formatFlag, format, targetingFlag, rootToken + pathSeparator + targetsTests}, extra...)
}

func located(args []string, root string) []string {
	resolved := make([]string, len(args))
	for index, arg := range args {
		resolved[index] = strings.ReplaceAll(arg, rootToken, root)
	}
	return resolved
}

func copyProject(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(to, strings.TrimPrefix(path, from))
		if entry.IsDir() {
			return os.MkdirAll(target, directoryMode)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, content, fileMode)
	})
	if err != nil {
		t.Fatalf(errSetup, from, err)
	}
}

func instantiateReport(t *testing.T, template, root string) string {
	t.Helper()
	report := strings.ReplaceAll(strings.ReplaceAll(readFile(t, template), lineEnd, ""), rootToken, root)
	report = shaReference.ReplaceAllStringFunc(report, func(token string) string {
		sum := sha256.Sum256([]byte(readFile(t, filepath.Join(root, shaReference.FindStringSubmatch(token)[1]))))
		return hex.EncodeToString(sum[:])
	})
	path := filepath.Join(root, reportName)
	writeFile(t, path, report+lineEnd)
	return path
}

func normalised(output, root string) string {
	output = serializedToken.ReplaceAllStringFunc(output, func(token string) string {
		content := serializedToken.FindStringSubmatch(token)[1]
		if !strings.Contains(content, root) {
			return token
		}
		return serializedLength + strings.ReplaceAll(content, root, rootToken) + serializedEnd
	})
	return strings.ReplaceAll(output, root, rootToken)
}

func writtenFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(path)
		files[filepath.ToSlash(relative)] = string(content)
		return err
	})
	if err != nil {
		t.Fatalf(errRead, root, err)
	}
	return files
}

func TestCodeCoverageFormatsMatchPHPCodeCoverage(t *testing.T) {
	fixtures, err := os.ReadDir(codeCoverageFixtures)
	if err != nil {
		t.Fatalf(errRead, codeCoverageFixtures, err)
	}
	for _, fixture := range fixtures {
		base := filepath.Join(codeCoverageFixtures, fixture.Name())
		root := canonicaltest.TempDir(t)
		copyProject(t, filepath.Join(base, fixtureProject), root)
		report := instantiateReport(t, filepath.Join(base, fixtureReport), root)
		for _, each := range conversions {
			golden := filepath.Join(base, fixtureGolden, filepath.FromSlash(each.golden))
			if !exists(golden) {
				continue
			}
			t.Run(fixture.Name()+pathSeparator+each.golden, func(t *testing.T) {
				out := filepath.Join(t.TempDir(), convertedName)
				args := append([]string{convertCommandName, report, outputFlag, out}, located(each.args, root)...)
				if got := runOpcov(args...); got.code != exitOK {
					t.Fatalf(errConverts, each.golden, got.code, got.stderr)
				}
				wanted, written := writtenFiles(t, golden), writtenFiles(t, out)
				for name, want := range wanted {
					got, found := written[name]
					if !found {
						t.Errorf(errMissingOutput, fixture.Name(), each.golden, name)
						continue
					}
					if got = normalised(got, root); got != want {
						t.Errorf(errGolden, fixture.Name(), each.golden, name, got, want)
					}
				}
				for name := range written {
					if _, found := wanted[name]; !found {
						t.Errorf(errMissingGolden, fixture.Name(), each.golden, name)
					}
				}
			})
		}
	}
}

func treeProject(t *testing.T) (string, string) {
	t.Helper()
	return codeCoverageProject(t, treeFixture)
}

func codeCoverageProject(t *testing.T, fixture string) (string, string) {
	t.Helper()
	base := filepath.Join(codeCoverageFixtures, fixture)
	root := canonicaltest.TempDir(t)
	copyProject(t, filepath.Join(base, fixtureProject), root)
	return root, instantiateReport(t, filepath.Join(base, fixtureReport), root)
}

func TestCodeCoverageOptionsRefuseFormatsTheyDoNotApplyTo(t *testing.T) {
	root, report := treeProject(t)
	for _, each := range []struct {
		args    []string
		message string
	}{
		{[]string{formatFlag, "lcov", "--colors"}, "--colors applies only to --format text"},
		{[]string{formatFlag, "text", "--crap4j-threshold", "5"}, "--crap4j-threshold applies only to --format crap4j"},
		{[]string{formatFlag, "clover", "--ignore-deprecated-code"}, "--ignore-deprecated-code applies only to --format a php-code-coverage format"},
		{[]string{formatFlag, "text", "--low-upper-bound", "high"}, "invalid value 'high' for '--low-upper-bound <N>': invalid digit found in string"},
		{[]string{formatFlag, "text", "--low-upper-bound", "95"}, "--low-upper-bound 95 is larger than --high-lower-bound 90"},
		{[]string{formatFlag, "lcov", targetingFlag, root}, "--coverage-targeting applies only to --format a php-code-coverage format"},
		{[]string{formatFlag, "php", strictFlag}, "--strict-coverage needs --coverage-targeting"},
		{[]string{formatFlag, "php", targetingFlag, filepath.Join(root, "absent")}, "absent: it does not exist"},
		{[]string{formatFlag, "php", targetingFlag, root}, `cannot find the class of test T\CafeTest::testPrix: no PHP file in the directories of the tests declares T\CafeTest`},
	} {
		out := filepath.Join(root, convertedName)
		got := runOpcov(append([]string{convertCommandName, report, outputFlag, out}, each.args...)...)
		if got.code != exitFailed || !strings.Contains(got.stderr, each.message) {
			t.Errorf(errRefusal, each.args, got.code, got.stderr, each.message)
		}
		if exists(out) {
			t.Errorf(errWrote, each.args, out)
		}
	}
}

func TestCoverageFilterKeepsOnlyTheFilesUnderItsDirectories(t *testing.T) {
	root, report := treeProject(t)
	out := filepath.Join(root, convertedName)
	got := runOpcov(convertCommandName, report, outputFlag, out, formatFlag, "lcov", "--coverage-filter", filepath.Join(root, "src", "Model")+pathSeparator, "--coverage-filter", filepath.Join(root, "src", "Service"))
	if got.code != exitOK {
		t.Fatalf(errConverts, "lcov", got.code, got.stderr)
	}
	var files []string
	for line := range strings.SplitSeq(readFile(t, out), lineEnd) {
		if name, found := strings.CutPrefix(line, sourceLinePrefix); found {
			files = append(files, strings.TrimPrefix(name, root+pathSeparator))
		}
	}
	if want := []string{"src/Model/HasName.php", "src/Model/User.php", "src/Service/Mailer.php"}; !slices.Equal(files, want) {
		t.Errorf(errFiles, files, want)
	}
	filtered := runOpcov(convertCommandName, report, outputFlag, out, formatFlag, "text", "--coverage-filter", filepath.Join(root, "src", "Model"))
	if filtered.code != exitOK {
		t.Fatalf(errConverts, "text", filtered.code, filtered.stderr)
	}
	expectContains(t, "text", readFile(t, out), "App\\Model\\User", "App\\Model\\HasName")
	expectLacks(t, "text", readFile(t, out), "App\\Service\\Mailer", "App\\Café\\Menü")
}

func TestCoverageTargetingWarnsAboutTheTestsItLeavesOut(t *testing.T) {
	root, report := codeCoverageProject(t, targetsFixture)
	for _, each := range []struct {
		golden string
		args   []string
	}{
		{"targeting/warnings.txt", targeted("php")},
		{"targeting/warnings-12.txt", targeted(php12Format)},
		{"strict/warnings.txt", targeted("php", strictFlag)},
		{"strict/warnings-12.txt", targeted(php12Format, strictFlag)},
	} {
		args := append([]string{convertCommandName, report, outputFlag, filepath.Join(t.TempDir(), convertedName)}, located(each.args, root)...)
		got := runOpcov(args...)
		want := readFile(t, filepath.Join(codeCoverageFixtures, targetsFixture, fixtureGolden, filepath.FromSlash(each.golden)))
		if warned := strings.ReplaceAll(got.stderr, root, rootToken); got.code != exitOK || warned != want {
			t.Errorf(errWarnings, each.args, warned, want)
		}
	}
}

func TestCoverageTargetingTakesACollectedFileThatDoesNotParse(t *testing.T) {
	root, report := codeCoverageProject(t, targetsFixture)
	writeFile(t, filepath.Join(root, "src", "Broken.php"), brokenSource)
	out := filepath.Join(root, convertedName)
	if got := runOpcov(append([]string{convertCommandName, report, outputFlag, out}, located(targeted("openclover"), root)...)...); got.code != exitOK {
		t.Fatalf(errConverts, "openclover", got.code, got.stderr)
	}
	want := readFile(t, filepath.Join(codeCoverageFixtures, targetsFixture, fixtureGolden, "targeting", "openclover.xml"))
	if got := normalised(readFile(t, out), root); got != want {
		t.Errorf(errGolden, targetsFixture, "openclover", out, got, want)
	}
}

func lineCoveredFunction(t *testing.T, function string) (string, string) {
	t.Helper()
	directory, reportPath := sourcesProject(t, gateSource{"src/f.php", "<?php\nfunction f(): int\n{\n    return 1;\n}\n", `"f":{` + function + `}`})
	writeFile(t, reportPath, strings.Replace(readFile(t, reportPath), `"lines":{}`, `"lines":{"4":[0]}`, 1))
	return directory, reportPath
}

func branchingFunction(decisions int) string {
	var outcomes, nodes []string
	for index := range decisions {
		outcomes = append(outcomes,
			fmt.Sprintf(`{"id":"o%d","site":%d,"kind":"IfTrue","line":4,"span":null,"hits":[0]}`, 2*index, index),
			fmt.Sprintf(`{"id":"o%d","site":%d,"kind":"IfFalse","line":4,"span":null,"hits":[]}`, 2*index+1, index))
		nodes = append(nodes, fmt.Sprintf(`{"ends":false,"next":{"o%d":%d,"o%d":%d}}`, 2*index, index+1, 2*index+1, index+1))
	}
	nodes = append(nodes, `{"ends":true,"next":{}}`)
	return `"span":null,"outcomes":[` + strings.Join(outcomes, ",") + `],"loops":[],"paths":{"graph":{"nodes":[` + strings.Join(nodes, ",") + `],"entries":[0]},"taken":[],"gaps":[]}`
}

func TestConvertRefusesPathCoverageItCannotWriteInFull(t *testing.T) {
	const oneDecision = `"span":null,"outcomes":[{"id":"o0","site":0,"kind":"IfTrue","line":4,"span":null,"hits":[0]},{"id":"o1","site":0,"kind":"IfFalse","line":4,"span":null,"hits":[]}],"loops":[]`
	for _, c := range []struct {
		name     string
		format   string
		function string
		message  string
	}{
		{"unaffected format", "jsonl", oneDecision, "--path-coverage applies only to --format text or crap4j or phpunit-xml or php or php-12"},
		{"not recorded", "php", oneDecision, "the report records no paths for f: run the tests with opcov.path_coverage=1"},
		{"no graph", "php", oneDecision + `,"paths":{"graph":null,"taken":[],"gaps":["irreducible_loop"]}`, "the paths of f could not be recorded (irreducible_loop)"},
		{"too many", "text", branchingFunction(17), "f has 131072 paths, more than the 65536 opcov lists for one function"},
	} {
		t.Run(c.name, func(t *testing.T) {
			directory, reportPath := lineCoveredFunction(t, c.function)
			got := runOpcov(convertCommandName, reportPath, formatFlag, c.format, outputFlag, filepath.Join(directory, convertedName), pathCoverageFlag)
			expectCode(t, got, 2)
			expectText(t, got.stderr, c.message)
		})
	}
}

func TestConvertSaysWhichTakenPathsMayBeMissing(t *testing.T) {
	recorded := strings.Replace(branchingFunction(1), `"gaps":[]`, `"gaps":["too_many_activations"]`, 1)
	directory, reportPath := lineCoveredFunction(t, recorded)
	got := runOpcov(convertCommandName, reportPath, formatFlag, "text", outputFlag, filepath.Join(directory, convertedName), pathCoverageFlag)
	expectCode(t, got, exitOK)
	expectText(t, got.stderr, "some paths of f may be missing as taken: too_many_activations")
}
