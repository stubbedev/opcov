package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testVersion     = "0.0.0-test"
	versionToken    = "{{version}}"
	fixtureSource   = "app/Foo.php"
	fixtureDir      = "../../crates/opcov-cli/tests/fixtures"
	goldenDir       = "../../crates/opcov-cli/tests/golden"
	appDir          = "app"
	reportName      = "report.json"
	rootToken       = "@ROOT@"
	shaToken        = "@SHA@"
	outcomesToken   = "@OUTCOMES@"
	functionsToken  = "@FUNCTIONS@"
	reportClose     = "}}"
	reportTail      = reportClose + lineEnd
	evalPath        = "app/Foo.php(12) : eval()'d code #0123456789abcdef"
	evalSource      = "return 1;"
	evalEntryFormat = `,"%[1]s":{"sha256":"%[2]s","lines":{"1":[0]},"functions":{"{main}@%[1]s":{"span":null,"outcomes":[],"loops":[]}}}`
	directoryMode   = 0o755
	fileMode        = 0o644
	errSetup        = "setting up %s: %v"
	errNoRoot       = "%s holds no root element"

	reportHeader = `{"schema":"opcov-report/2","generator":{"opcov":"1.0.0","php":"8.5.12","zts":false,"vm":"HYBRID"},"settings":{"collect_paths":["app"],"exclude_paths":[],"exclude_pattern":null},"paths":{"mode":"relative","root":"@ROOT@"},"tests":["T\\A::one","T\\B::two"],"files":{`
	fooEntry     = `"app/Foo.php":{"sha256":"@SHA@","lines":{"9":[0,1],"10":[0,1],"11":[0],"13":[1],"14":[1],"16":[1],"21":[],"27":[1],"28":[1]},"functions":{"{main}@app/Foo.php":{"span":null,"outcomes":[],"loops":[]},"App\\helper":{"span":[25,1,29,2],"outcomes":[],"loops":[]},"App\\Foo::bar":{"span":[7,5,17,6],"outcomes":[{"id":"o1","site":2,"kind":"CoalesceValue","line":9,"span":[9,18,9,33],"hits":[1]},{"id":"o2","site":2,"kind":"CoalesceFallback","line":9,"span":[9,18,9,33],"hits":[0]},{"id":"o3","site":4,"kind":"IfTrue","line":10,"span":null,"hits":[0]},{"id":"o4","site":4,"kind":"IfFalse","line":10,"span":null,"hits":[1]},{"id":"o5","site":7,"kind":"LoopBack","line":13,"span":null,"hits":[1]},{"id":"o6","site":7,"kind":"LoopExit","line":13,"span":null,"hits":[]},{"id":"o7","site":11,"kind":"Engine","line":16,"span":null,"hits":[]}@OUTCOMES@],"loops":[{"id":"l1","site":7,"kind":"Foreach","line":13,"zero":[],"second":[]}]},"App\\Foo::baz":{"span":[19,5,22,6],"outcomes":[],"loops":[]}@FUNCTIONS@,"{closure}@app/Foo.php:27-27":{"span":[27,10,27,36],"outcomes":[],"loops":[]}}}`
)

type extras struct {
	outcomes  string
	functions string
}

type ran struct {
	code   int
	stdout string
	stderr string
}

func runOpcov(args ...string) ran { return runOpcovWith("", args...) }

func runOpcovWith(stdin string, args ...string) ran {
	var stdout, stderr bytes.Buffer
	code := run(args, testVersion, streams{in: strings.NewReader(stdin), out: &stdout, err: &stderr})
	return ran{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func digest(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func reportOf(root, entries string) string {
	return strings.ReplaceAll(reportHeader, rootToken, root) + entries + reportTail
}

func fooReport(root, sha string, added extras) string {
	entry := strings.NewReplacer(shaToken, sha, outcomesToken, added.outcomes, functionsToken, added.functions).Replace(fooEntry)
	return reportOf(root, entry)
}

func withEvalEntry(report string) string {
	entry := fmt.Sprintf(evalEntryFormat, evalPath, digest([]byte(evalSource)))
	files := strings.TrimSuffix(strings.TrimRight(report, lineEnd), reportClose)
	return files + entry + reportTail
}

func workspace(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.MkdirAll(filepath.Join(directory, appDir), directoryMode); err != nil {
		t.Fatalf(errSetup, directory, err)
	}
	return directory
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), fileMode); err != nil {
		t.Fatalf(errSetup, path, err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf(errSetup, path, err)
	}
	return string(content)
}

func project(t *testing.T, added extras) (string, string) {
	t.Helper()
	return projectWith(t, readFile(t, filepath.Join(fixtureDir, fixtureSource)), added)
}

func projectWith(t *testing.T, source string, added extras) (string, string) {
	t.Helper()
	directory := workspace(t)
	writeFile(t, filepath.Join(directory, fixtureSource), source)
	reportPath := filepath.Join(directory, reportName)
	writeFile(t, reportPath, fooReport(directory, digest([]byte(source)), added))
	return directory, reportPath
}

func golden(t *testing.T, name string) string {
	t.Helper()
	return strings.ReplaceAll(readFile(t, filepath.Join(goldenDir, name)), versionToken, testVersion)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}

type node struct {
	name       string
	attributes map[string]string
	children   []*node
}

func parseXML(t *testing.T, document string) *node {
	t.Helper()
	decoder := xml.NewDecoder(strings.NewReader(document))
	root := &node{}
	stack := []*node{root}
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf(errSetup, document, err)
		}
		switch element := token.(type) {
		case xml.StartElement:
			child := &node{name: element.Name.Local, attributes: make(map[string]string)}
			for _, attribute := range element.Attr {
				child.attributes[attribute.Name.Local] = attribute.Value
			}
			parent := stack[len(stack)-1]
			parent.children = append(parent.children, child)
			stack = append(stack, child)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
	if len(root.children) != 1 {
		t.Fatalf(errNoRoot, document)
	}
	return root.children[0]
}

func (n *node) attribute(name string) (string, bool) {
	value, present := n.attributes[name]
	return value, present
}

func (n *node) names() []string {
	names := make([]string, len(n.children))
	for index, child := range n.children {
		names[index] = child.name
	}
	return names
}

func (n *node) descendants() iter.Seq[*node] {
	return func(yield func(*node) bool) {
		n.walk(yield)
	}
}

func (n *node) walk(yield func(*node) bool) bool {
	if !yield(n) {
		return false
	}
	for _, child := range n.children {
		if !child.walk(yield) {
			return false
		}
	}
	return true
}

func (n *node) tagged(name string) []*node {
	var found []*node
	for each := range n.descendants() {
		if each.name == name {
			found = append(found, each)
		}
	}
	return found
}
