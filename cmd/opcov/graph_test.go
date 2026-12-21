package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	graphReportPath     = "app/Services/Report.php"
	graphReceivers      = "app/Uses/Receivers.php"
	graphLookalike      = "app/Uses/Lookalike.php"
	graphCalendar       = "app/Services/Calendar.php"
	graphCalendarSource = "<?php\n\nnamespace App\\Services;\n\nclass Calendar\n{\n    public function today(Report $report): string\n    {\n        return $report->summary();\n    }\n}\n"
)

func replacedIn(t *testing.T, source, from, to string) string {
	t.Helper()
	if !strings.Contains(source, from) {
		t.Fatalf("the source holds no %q", from)
	}
	return strings.Replace(source, from, to, 1)
}

func changeFile(t *testing.T, root, path string, contents *string) string {
	t.Helper()
	target := filepath.Join(root, path)
	var old *string
	if read, err := os.ReadFile(target); err == nil {
		text := string(read)
		old = &text
	}
	var err error
	if contents == nil {
		err = os.Remove(target)
	} else {
		err = os.WriteFile(target, []byte(*contents), fileMode)
	}
	if err != nil {
		t.Fatal(err)
	}
	return unified(path, old, contents)
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func graphBranch(t *testing.T, root string) string {
	t.Helper()
	report := replacedIn(t, readText(t, filepath.Join(root, graphReportPath)), "    public const LIMIT = 10;\n\n", "")
	report = replacedIn(t, report,
		"    public function render(): string\n    {\n        return '';\n    }\n}\n",
		"    public function render(): string\n    {\n        return $this->summary();\n    }\n\n    public function summary(): string\n    {\n        return 'summary';\n    }\n}\n")
	receivers := replacedIn(t, readText(t, filepath.Join(root, graphReceivers)), "echo Report::LIMIT, $report->title;", "echo $report->summary(), $report->title;")
	calendar := graphCalendarSource
	patch := filepath.Join(root, "branch.diff")
	diff := changeFile(t, root, graphReportPath, &report) + changeFile(t, root, graphReceivers, &receivers) + changeFile(t, root, graphLookalike, nil) + changeFile(t, root, graphCalendar, &calendar)
	if err := os.WriteFile(patch, []byte(diff), fileMode); err != nil {
		t.Fatal(err)
	}
	return patch
}

func graphLines(sites any) string {
	var found []string
	for _, site := range sites.([]any) {
		found = append(found, fmt.Sprint(site.(map[string]any)["line"]))
	}
	return strings.Join(found, ",")
}

func graphPlace(location any) string {
	if location == nil {
		return "-"
	}
	l := location.(map[string]any)
	return fmt.Sprintf("%v-%v", l["first"], l["last"])
}

func describedGraph(t *testing.T, stdout string) []string {
	t.Helper()
	var document map[string][]map[string]any
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
		t.Fatalf("%v: %s", err, stdout)
	}
	document = map[string][]map[string]any{}
	for _, key := range []string{"nodes", "edges"} {
		var items []map[string]any
		if err := json.Unmarshal(raw[key], &items); err != nil {
			t.Fatal(err)
		}
		document[key] = items
	}
	var found []string
	for _, n := range document["nodes"] {
		found = append(found, fmt.Sprintf("%v %s %s | %s | %s", n["depth"], n["change"], n["id"], graphPlace(n["base"]), graphPlace(n["head"])))
	}
	for _, e := range document["edges"] {
		found = append(found, fmt.Sprintf("%s %s -> %s | %s | %s", e["change"], e["from"], e["to"], graphLines(e["base"]), graphLines(e["head"])))
	}
	return found
}

func TestGraphDescribesABranchFromBothSidesOfItsDiff(t *testing.T) {
	root := consumersProject(t)
	patch := graphBranch(t, root)
	got := runOpcovWith("", graphName, "--root", root, "--diff", patch)
	if got.code != exitOK {
		t.Fatalf("exit %d: %s", got.code, got.stderr)
	}
	want := []string{
		`0 added method App\Services\Calendar::today | - | 7-10`,
		`0 formatting_changed method App\Services\Report::__construct | 16-18 | 14-16`,
		`0 body_changed method App\Services\Report::render | 20-23 | 18-21`,
		`0 added method App\Services\Report::summary | - | 23-26`,
		`0 removed method App\Uses\Lookalike::run | 9-14 | -`,
		`0 body_changed method App\Uses\Receivers::run | 13-24 | 13-24`,
		`0 removed constant App\Services\Report::LIMIT | 12-12 | -`,
		`0 formatting_changed property App\Services\Report::title | 14-14 | 12-12`,
		`added method App\Services\Calendar::today -> method App\Services\Report::summary |  | 9`,
		`added method App\Services\Report::render -> method App\Services\Report::summary |  | 20`,
		`kept method App\Uses\Receivers::run -> method App\Services\Report::__construct | 22 | 22`,
		`kept method App\Uses\Receivers::run -> method App\Services\Report::render | 15,16,17,19 | 15,16,17,19`,
		`added method App\Uses\Receivers::run -> method App\Services\Report::summary |  | 23`,
		`removed method App\Uses\Receivers::run -> constant App\Services\Report::LIMIT | 23 | `,
		`kept method App\Uses\Receivers::run -> property App\Services\Report::title | 23 | 23`,
	}
	if described := describedGraph(t, got.stdout); !slices.Equal(described, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(described, "\n"), strings.Join(want, "\n"))
	}
}

func TestGraphRefusesADiffItCannotReverse(t *testing.T) {
	for _, c := range []struct {
		name   string
		patch  func(t *testing.T, root string) string
		stderr string
	}{
		{
			name: "a working tree that is not the diff's head",
			patch: func(t *testing.T, root string) string {
				patch := graphBranch(t, root)
				if err := os.WriteFile(filepath.Join(root, graphReportPath), []byte("<?php\n"), fileMode); err != nil {
					t.Fatal(err)
				}
				return patch
			},
			stderr: "cannot rebuild the base version of app/Services/Report.php from the diff",
		},
		{
			name: "a binary PHP change",
			patch: func(t *testing.T, root string) string {
				patch := filepath.Join(root, "binary.diff")
				diff := "diff --git a/app/Services/Clock.php b/app/Services/Clock.php\nindex 1111111..2222222 100644\nBinary files a/app/Services/Clock.php and b/app/Services/Clock.php differ\n"
				if err := os.WriteFile(patch, []byte(diff), fileMode); err != nil {
					t.Fatal(err)
				}
				return patch
			},
			stderr: "cannot rebuild the base version of app/Services/Clock.php: the diff shows a binary change",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := consumersProject(t)
			got := runOpcovWith("", graphName, "--root", root, "--diff", c.patch(t, root))
			if got.code == exitOK || !strings.Contains(got.stderr, c.stderr) {
				t.Errorf("exit %d\nstdout:\n%s\nstderr:\n%s\nwant stderr holding %q", got.code, got.stdout, got.stderr, c.stderr)
			}
		})
	}
}
