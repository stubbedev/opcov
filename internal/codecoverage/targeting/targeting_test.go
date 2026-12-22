package targeting_test

import (
	"strings"
	"testing"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
	"github.com/stubbedev/opcov/internal/codecoverage/targeting"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	testClassFile = "tests/ATest.php"
	otherFile     = "tests/copy/ATest.php"
	testID        = "ATest::testIt"
	errRead       = "reading %s: %v"
	errRefuses    = "planning %s over %q fails with %v, want %q"
)

func suite(t *testing.T, version token.Version, files []targeting.TestFile) targeting.Suite {
	t.Helper()
	suites := make([]targeting.Suite, len(files))
	for index, file := range files {
		read, err := targeting.ReadClasses(file, version, analysis.Release14)
		if err != nil {
			t.Fatalf(errRead, file.Path, err)
		}
		suites[index] = read
	}
	return targeting.MergeSuites(suites)
}

func TestPlanRefusesATestWhoseDeclarationsCannotBeRead(t *testing.T) {
	plain := "<?php class ATest { function testIt() {} }"
	for _, each := range []struct {
		name  string
		files []targeting.TestFile
		want  string
	}{
		{"no class", nil, "no PHP file in the directories of the tests declares ATest"},
		{"unparsable file", []targeting.TestFile{{Path: testClassFile, Text: plain + "}"}}, "no PHP file in the directories of the tests declares ATest"},
		{"two classes", []targeting.TestFile{{Path: testClassFile, Text: plain}, {Path: otherFile, Text: plain}}, "test class ATest is declared in both " + testClassFile + " and " + otherFile},
		{"method elsewhere", []targeting.TestFile{{Path: testClassFile, Text: "<?php class ATest extends Elsewhere {}"}}, "cannot find the method of test " + testID},
		{"class constant", []targeting.TestFile{{Path: testClassFile, Text: `<?php #[PHPUnit\Framework\Attributes\CoversClass(Names::FOO)] class ATest { function testIt() {} }`}}, "cannot evaluate argument className of #[CoversClass] on test class ATest in " + testClassFile},
	} {
		t.Run(each.name, func(t *testing.T) {
			version, err := token.ParseVersion("8.5.0")
			if err != nil {
				t.Fatal(err)
			}
			tests, err := report.NewTestTable([]report.Subject{report.TestName(testID)})
			if err != nil {
				t.Fatal(err)
			}
			_, err = targeting.NewPlan(suite(t, version, each.files), targeting.NewSources(nil, nil), tests, nil)
			if err == nil || !strings.Contains(err.Error(), each.want) {
				t.Errorf(errRefuses, testID, each.files, err, each.want)
			}
		})
	}
}
