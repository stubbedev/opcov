package graph_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/graph"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
)

const (
	projectFixture = "../../testdata/projects/project"

	report           = "app/Services/Report.php"
	routesScript     = "app/routes.php"
	overriding       = "app/Uses/Overriding.php"
	runs             = "app/Actions/Runs.php"
	pinger           = "app/Proof/Pinger.php"
	shapesPath       = "app/Proof/Shapes.php"
	makerPath        = "app/Sharing/Maker.php"
	firstPath        = "app/Sharing/First.php"
	secondPath       = "app/Sharing/Second.php"
	chainPath        = "app/Sharing/Chain.php"
	bystanderPath    = "app/Sharing/Bystander.php"
	render           = "    public function render(): string\n    {\n        return '';\n    }\n"
	headRender       = "    public function render(): string\n    {\n        return 'head';\n    }\n"
	renderer         = "\n    public function renderer(): string\n    {\n        return $this->render();\n    }\n"
	override         = "    public function render(): string\n    {\n        return 'own';\n    }\n"
	routesSource     = "<?php\n\nuse App\\Services\\Report;\n\n(new Report())->renderer();\n"
	overridingSource = "<?php\n\nnamespace App\\Uses;\n\nuse App\\Services\\OverridingReport;\n\nfinal class Overriding\n{\n    public function run(OverridingReport $report): string\n    {\n        return $report->render();\n    }\n}\n\nfinal class Caller\n{\n    public function call(Overriding $overriding, OverridingReport $report): string\n    {\n        return $overriding->run($report);\n    }\n}\n"
	chainSource      = "<?php\n\nnamespace App\\Sharing;\n\nfinal class Chain\n{\n    public function go(Maker $maker): string\n    {\n        return $maker->make()->run();\n    }\n}\n"
)

type files map[string]*string

type sides struct {
	head        map[string]string
	base        files
	baseChanges []changes.File
	headChanges []changes.File
	depth       uint32
}

func revision(t *testing.T, overlay map[string]index.Overlaid, changed []changes.File) graph.Revision {
	t.Helper()
	p, err := index.Open(projectFixture)
	if err != nil {
		t.Fatal(err)
	}
	if p, err = p.Overlaid(overlay); err != nil {
		t.Fatal(err)
	}
	x, err := index.Build(p, index.NewScans(nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = x.Close() })
	plugins := consumers.Runtime(x)
	return graph.Revision{Index: x, Searcher: consumers.New(x, plugins), Changes: changed}
}

func (s sides) graph(t *testing.T) graph.Graph {
	t.Helper()
	head := map[string]index.Overlaid{}
	for path, contents := range s.head {
		head[path] = index.Contents([]byte(contents))
	}
	base := maps.Clone(head)
	for path, contents := range s.base {
		if contents == nil {
			base[path] = index.Absent()
			continue
		}
		base[path] = index.Contents([]byte(*contents))
	}
	walked, err := graph.Walk(revision(t, base, s.baseChanges), revision(t, head, s.headChanges), routes.Table{}, nil, s.depth)
	if err != nil {
		t.Fatal(err)
	}
	return walked
}

func (s sides) walk(t *testing.T) map[string]any {
	t.Helper()
	data, err := json.Marshal(s.graph(t))
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	return document
}

func replaced(t *testing.T, source, from, to string) string {
	t.Helper()
	if !strings.Contains(source, from) {
		t.Fatalf("the source holds no %q", from)
	}
	return strings.Replace(source, from, to, 1)
}

func lineOf(source, needle string) uint32 {
	return uint32(strings.Count(source[:strings.Index(source, needle)], "\n") + 1)
}

func span(source, block string) changes.LineRange {
	first := lineOf(source, block)
	return changes.LineRange{First: first, Last: first + uint32(strings.Count(strings.TrimRight(block, "\n"), "\n"))}
}

func line(source, needle string) changes.LineRange {
	at := lineOf(source, needle)
	return changes.LineRange{First: at, Last: at}
}

func parts(path string, ranges []changes.LineRange, deletions ...uint32) changes.File {
	change := changes.File{Path: path, Ranges: ranges}
	for _, before := range deletions {
		change.Deletions = append(change.Deletions, changes.Deletion{Before: before})
	}
	return change
}

func whole(path string) changes.File { return changes.File{Path: path, Whole: true} }

func list(document map[string]any, key string) []map[string]any {
	var items []map[string]any
	for _, item := range document[key].([]any) {
		items = append(items, item.(map[string]any))
	}
	return items
}

func place(location any) string {
	if location == nil {
		return "-"
	}
	l := location.(map[string]any)
	return fmt.Sprintf("%s:%v-%v", l["path"], l["first"], l["last"])
}

func lines(sites any) string {
	var found []string
	for _, site := range sites.([]any) {
		found = append(found, fmt.Sprint(site.(map[string]any)["line"]))
	}
	return strings.Join(found, ",")
}

func described(document map[string]any) []string {
	var found []string
	for _, n := range list(document, "nodes") {
		found = append(found, fmt.Sprintf("%v %s %s %s | %s | %s", n["depth"], n["change"], n["kind"], n["id"], place(n["base"]), place(n["head"])))
	}
	for _, e := range list(document, "edges") {
		found = append(found, fmt.Sprintf("%s %s -> %s | %s | %s", e["change"], e["from"], e["to"], lines(e["base"]), lines(e["head"])))
	}
	return found
}

func reencoded(t *testing.T, document string) string {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(document), &value); err != nil {
		t.Fatal(err)
	}
	return encoded(t, value)
}

func encoded(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func scenario(t *testing.T) map[string]any {
	t.Helper()
	p, err := index.Open(projectFixture)
	if err != nil {
		t.Fatal(err)
	}
	x, err := index.Build(p, index.NewScans(nil))
	if err != nil {
		t.Fatal(err)
	}
	source, ok := x.Source(report)
	if !ok {
		t.Fatalf("the fixture has no %s", report)
	}
	original := source.Src
	if err := x.Close(); err != nil {
		t.Fatal(err)
	}
	headReport := replaced(t, original, render, headRender)
	baseReport := replaced(t, replaced(t, original, render, render+renderer), override, "")
	headBody, baseBody := line(headReport, "        return 'head';"), line(baseReport, "        return '';")
	return sides{
		head: map[string]string{report: headReport, overriding: overridingSource},
		base: files{report: new(baseReport), routesScript: new(routesSource)},
		baseChanges: []changes.File{
			parts(report, []changes.LineRange{baseBody, span(baseReport, renderer)}, lineOf(baseReport, "class Unrelated")-2),
			parts(routesScript, []changes.LineRange{{First: 1, Last: 5}}),
		},
		headChanges: []changes.File{parts(report, []changes.LineRange{headBody, span(headReport, override)}, headBody.First+2)},
		depth:       2,
	}.walk(t)
}

func TestBothSidesAreSearchedForEveryTargetSoEdgesCompare(t *testing.T) {
	document := scenario(t)
	want := []string{
		`0 added method method App\Services\OverridingReport::render | - | app/Services/Report.php:32-35`,
		`0 body_changed method method App\Services\Report::render | app/Services/Report.php:20-23 | app/Services/Report.php:20-23`,
		`0 removed method method App\Services\Report::renderer | app/Services/Report.php:25-28 | -`,
		`1 unchanged method method App\Uses\Lookalike::run | app/Uses/Lookalike.php:9-14 | app/Uses/Lookalike.php:9-14`,
		`1 unchanged method method App\Uses\Overriding::run | app/Uses/Overriding.php:9-12 | app/Uses/Overriding.php:9-12`,
		`1 unchanged method method App\Uses\Receivers::run | app/Uses/Receivers.php:13-24 | app/Uses/Receivers.php:13-24`,
		`1 removed script script app/routes.php | app/routes.php:5-5 | -`,
		`2 unchanged method method App\Uses\Caller::call | app/Uses/Overriding.php:17-20 | app/Uses/Overriding.php:17-20`,
		`removed method App\Services\Report::renderer -> method App\Services\OverridingReport::render | 27 | `,
		`removed method App\Services\Report::renderer -> method App\Services\Report::render | 27 | `,
		`kept method App\Uses\Caller::call -> method App\Uses\Overriding::run | 19 | 19`,
		`kept method App\Uses\Lookalike::run -> method App\Services\Report::renderer | 11 | 11`,
		`kept method App\Uses\Overriding::run -> method App\Services\OverridingReport::render | 11 | 11`,
		`no_longer_resolves method App\Uses\Overriding::run -> method App\Services\Report::render | 11 | `,
		`kept method App\Uses\Receivers::run -> method App\Services\OverridingReport::render | 15,16,18,19 | 15,16,18,19`,
		`kept method App\Uses\Receivers::run -> method App\Services\Report::render | 15,16,17,18,19 | 15,16,17,19`,
		`removed script app/routes.php -> method App\Services\Report::renderer | 5 | `,
	}
	if got := described(document); !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAChangedMemberCarriesItsHunksOnEachSide(t *testing.T) {
	document := scenario(t)
	var changed []string
	var script string
	for _, n := range list(document, "nodes") {
		if n["depth"] == float64(0) {
			changed = append(changed, fmt.Sprintf("%s %s", n["id"], encoded(t, n["changed"])))
		}
		if n["id"] == "script "+routesScript {
			script = encoded(t, n["changed"])
		}
	}
	want := []string{
		`method App\Services\OverridingReport::render {"base":null,"head":{"ranges":[[32,35]],"removed_before":[]}}`,
		`method App\Services\Report::render {"base":{"ranges":[[22,22]],"removed_before":[]},"head":{"ranges":[[22,22]],"removed_before":[]}}`,
		`method App\Services\Report::renderer {"base":{"ranges":[[25,28]],"removed_before":[]},"head":null}`,
	}
	if !slices.Equal(changed, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(changed, "\n"), strings.Join(want, "\n"))
	}
	if want := `{"base":{"ranges":[[1,5]],"removed_before":[]},"head":null}`; script != want {
		t.Errorf("routes.php holds no function, so all of its changed lines are the script's: got %s, want %s", script, want)
	}
}

func TestTheDocumentNamesItsVersionDepthAndBothIndexes(t *testing.T) {
	document := scenario(t)
	indexes := document["index"].(map[string]any)
	got := fmt.Sprint(document["version"], document["depth"], indexes["base"].(map[string]any)["sources"], indexes["head"].(map[string]any)["sources"])
	if want := "1 2 32 31"; got != want {
		t.Errorf("version, depth and sources: got %s, want %s", got, want)
	}
}

func TestACallDroppedFromATraitMethodIsRemovedFromEachUsingClass(t *testing.T) {
	p, err := index.Open(projectFixture)
	if err != nil {
		t.Fatal(err)
	}
	x, err := index.Build(p, index.NewScans(nil))
	if err != nil {
		t.Fatal(err)
	}
	source, _ := x.Source(runs)
	original := source.Src
	if err := x.Close(); err != nil {
		t.Fatal(err)
	}
	head := replaced(t, replaced(t, original, "        (new static())->handle();\n", ""),
		"    public function handle(): void\n    {\n    }\n",
		"    public function handle(): void\n    {\n        echo 'published';\n    }\n")
	dropped, echo := line(original, "        (new static())->handle();"), line(head, "        echo 'published';")
	document := sides{
		head:        map[string]string{runs: head},
		base:        files{runs: new(original)},
		baseChanges: []changes.File{parts(runs, []changes.LineRange{dropped}, echo.First+2)},
		headChanges: []changes.File{parts(runs, []changes.LineRange{echo}, dropped.First)},
		depth:       1,
	}.walk(t)
	var edges []string
	for _, e := range described(document) {
		if strings.Contains(e, ` -> method App\Actions\Publish::handle`) {
			edges = append(edges, e)
		}
	}
	want := []string{`removed method App\Actions\Publish::run -> method App\Actions\Publish::handle | 9 | `}
	if !slices.Equal(edges, want) {
		t.Errorf("the call left Runs::run, whose lines changed, so Publish's copy lost it: got %q, want %q", edges, want)
	}
}

func proofClass(name, body string) string {
	return fmt.Sprintf("<?php\n\nnamespace App\\Proof;\n\nfinal class %s\n{\n%s}\n", name, body)
}

func proofGraph(t *testing.T) map[string]any {
	t.Helper()
	ping := func(returned string) string {
		return proofClass("Pinger", fmt.Sprintf("    public function ping(): string\n    {\n        return '%s';\n    }\n", returned))
	}
	changed := []changes.File{whole(pinger)}
	return sides{
		head: map[string]string{
			pinger:                  ping("head"),
			"app/Proof/Typed.php":   proofClass("Typed", "    public function run(Pinger $pinger): string\n    {\n        return $pinger->ping();\n    }\n"),
			"app/Proof/Untyped.php": proofClass("Untyped", "    public function run(Pinger $pinger): string\n    {\n        return $this->later([$pinger, 'ping']);\n    }\n\n    private function later($callback): string\n    {\n        return '';\n    }\n"),
			"app/Proof/Loose.php":   proofClass("Loose", "    public function run($pinger): string\n    {\n        return $pinger->ping();\n    }\n"),
			"app/Proof/Above.php":   proofClass("Above", "    public function run(Untyped $untyped): string\n    {\n        return $untyped->run(null);\n    }\n"),
		},
		base:        files{pinger: new(ping("base"))},
		baseChanges: changed,
		headChanges: changed,
		depth:       2,
	}.walk(t)
}

func risks(document map[string]any) []string {
	var found []string
	listed := document["risks"].(map[string]any)
	for _, kind := range []string{"stops_resolving", "starts_resolving", "untouched_signature_callers", "unproven_uses"} {
		for _, link := range listed[kind].([]any) {
			l := link.(map[string]any)
			found = append(found, fmt.Sprintf("%s %s -> %s", kind, l["from"], l["to"]))
		}
	}
	return found
}

const looseUse = `[{"path":"app/Proof/Loose.php","line":9,"member":"method App\\Proof\\Loose::run","target":"method App\\Proof\\Pinger::ping","reason":"receiver"}]`

func TestANodeIsProvenOnlyThroughAChainOfTypedEdges(t *testing.T) {
	document := proofGraph(t)
	var got []string
	for _, e := range list(document, "edges") {
		got = append(got, fmt.Sprintf("%s %s -> %s", e["resolution"], e["from"], e["to"]))
	}
	for _, n := range list(document, "nodes") {
		got = append(got, fmt.Sprintf("%s %s", n["resolution"], n["id"]))
	}
	want := []string{
		`typed method App\Proof\Above::run -> method App\Proof\Untyped::run`,
		`typed method App\Proof\Typed::run -> method App\Proof\Pinger::ping`,
		`by_name method App\Proof\Untyped::run -> method App\Proof\Pinger::ping`,
		`typed method App\Proof\Pinger::ping`,
		`typed method App\Proof\Typed::run`,
		`by_name method App\Proof\Untyped::run`,
		`by_name method App\Proof\Above::run`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("Above reaches ping only through the callable Untyped hands to an untyped parameter: got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got, want := encoded(t, document["unresolved_uses"]), reencoded(t, `{"base":`+looseUse+`,"head":`+looseUse+`}`); got != want {
		t.Errorf("a call on an untyped receiver is listed apart on both sides: got %s, want %s", got, want)
	}
}

func TestAnUnprovenUseIsARiskAndCountsApartInTheImpact(t *testing.T) {
	document := proofGraph(t)
	if got, want := risks(document), []string{`unproven_uses method App\Proof\Untyped::run -> method App\Proof\Pinger::ping`}; !slices.Equal(got, want) {
		t.Errorf("risks: got %q, want %q", got, want)
	}
	if got, want := encoded(t, document["risks"].(map[string]any)["untyped_uses"]), reencoded(t, looseUse); got != want {
		t.Errorf("untyped uses: got %s, want %s", got, want)
	}
	for _, n := range list(document, "nodes") {
		if n["id"] != `method App\Proof\Pinger::ping` {
			continue
		}
		if got, want := encoded(t, n["impact"]), `{"callers":3,"entry_points":0,"proven_callers":1}`; got != want {
			t.Errorf("Typed, Untyped and Above reach ping; only Typed through typed calls: got %s, want %s", got, want)
		}
	}
}

func TestAModifiedMemberSaysWhetherItsDeclarationOrOnlyItsBodyChanged(t *testing.T) {
	base := proofClass("Shapes", "    public function body(): string\n    {\n        return 'base';\n    }\n\n"+
		"    public function spaced(int $a, string $b = 'x'): string\n    {\n        return 'base';\n    }\n\n"+
		"    public function commented(int $a): string\n    {\n        return 'base';\n    }\n\n"+
		"    public function returns(): string\n    {\n        return 'base';\n    }\n\n"+
		"    /**\n     * @return list<int>\n     */\n    public function documented(): array\n    {\n        return [];\n    }\n\n"+
		"    public function defaulted(string $a = 'a b'): string\n    {\n        return $a;\n    }\n\n"+
		"    public function layout(): string\n    {\n        return 'same';\n    }\n\n"+
		"    public const LIMIT = 1;\n")
	head := proofClass("Shapes", "    public function body(): string\n    {\n        return 'head';\n    }\n\n"+
		"    public function spaced(\n        int $a,\n        string $b = 'x',\n    ): string\n    {\n        return 'base';\n    }\n\n"+
		"    public function commented(/* the count */ int $a): string\n    {\n        return 'base';\n    }\n\n"+
		"    public function returns(): ?string\n    {\n        return 'base';\n    }\n\n"+
		"    /**\n     * @return list<string>\n     */\n    public function documented(): array\n    {\n        return [];\n    }\n\n"+
		"    public function defaulted(string $a = 'a  b'): string\n    {\n        return $a;\n    }\n\n"+
		"    public function layout(): string\n    {\n        // still the same\n            return 'same';\n    }\n\n"+
		"    public const LIMIT = 2;\n")
	changed := []changes.File{whole(shapesPath)}
	document := sides{head: map[string]string{shapesPath: head}, base: files{shapesPath: new(base)}, baseChanges: changed, headChanges: changed, depth: 2}.walk(t)
	var got []string
	for _, n := range list(document, "nodes") {
		got = append(got, fmt.Sprintf("%s %s", n["change"], n["id"]))
	}
	want := []string{
		`body_changed method App\Proof\Shapes::body`,
		`formatting_changed method App\Proof\Shapes::commented`,
		`signature_changed method App\Proof\Shapes::defaulted`,
		`signature_changed method App\Proof\Shapes::documented`,
		`formatting_changed method App\Proof\Shapes::layout`,
		`signature_changed method App\Proof\Shapes::returns`,
		`formatting_changed method App\Proof\Shapes::spaced`,
		`signature_changed constant App\Proof\Shapes::LIMIT`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func maker(returned string) string {
	return fmt.Sprintf("<?php\n\nnamespace App\\Sharing;\n\nfinal class Maker\n{\n    public function make(): %[1]s\n    {\n        return new %[1]s();\n    }\n}\n", returned)
}

func runner(class string) string {
	return fmt.Sprintf("<?php\n\nnamespace App\\Sharing;\n\nfinal class %[1]s\n{\n    public function run(): string\n    {\n        return '%[1]s';\n    }\n}\n", class)
}

func TestTheRisksNameUntouchedCodeAChangeReachesDifferently(t *testing.T) {
	changed := []changes.File{whole(makerPath), whole(firstPath), whole(secondPath)}
	document := sides{
		head:        map[string]string{makerPath: maker("Second"), firstPath: runner("First"), secondPath: runner("Second"), chainPath: chainSource, bystanderPath: "<?php\n"},
		base:        files{makerPath: new(maker("First"))},
		baseChanges: changed,
		headChanges: changed,
		depth:       2,
	}.walk(t)
	want := []string{
		`stops_resolving method App\Sharing\Chain::go -> method App\Sharing\First::run`,
		`starts_resolving method App\Sharing\Chain::go -> method App\Sharing\Second::run`,
		`untouched_signature_callers method App\Sharing\Chain::go -> method App\Sharing\Maker::make`,
	}
	if got := risks(document); !slices.Equal(got, want) {
		t.Errorf("Chain is outside the diff and its run call moved from First to Second: got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestTheMarkdownSummaryListsEachRiskAndFoldsCallersByNamespace(t *testing.T) {
	changed := []changes.File{whole(makerPath), whole(firstPath), whole(secondPath)}
	walked := sides{
		head:        map[string]string{makerPath: maker("Second"), firstPath: runner("First"), secondPath: runner("Second"), chainPath: chainSource},
		base:        files{makerPath: new(maker("First"))},
		baseChanges: changed,
		headChanges: changed,
		depth:       1,
	}.graph(t)
	var rendered strings.Builder
	if err := walked.RenderMarkdown(&rendered, nil); err != nil {
		t.Fatal(err)
	}
	want := `## Change review

3 changed members (2 formatting only, 1 signature changed); 1 unchanged members and scripts use them within depth 1.

### Risks

#### Untouched code that stops reaching a member (1)

These callers are outside the diff, and their call resolved on the base but not on the head.

- ` + "`method App\\Sharing\\Chain::go` → `method App\\Sharing\\First::run`" + `

#### Untouched code that now reaches a member (1)

These callers are outside the diff, and their call resolves to this member only on the head.

- ` + "`method App\\Sharing\\Chain::go` → `method App\\Sharing\\Second::run`" + `

#### Untouched callers of changed signatures (1)

These callers are outside the diff and call a member whose declaration changed.

- ` + "`method App\\Sharing\\Chain::go` → `method App\\Sharing\\Maker::make`" + `

### Changed members, by impact

| Member | Change | Callers (proven) | Entry points |
| --- | --- | --- | --- |
| ` + "`method App\\Sharing\\First::run`" + ` | formatting only | 1 (1) | 0 |
| ` + "`method App\\Sharing\\Maker::make`" + ` | signature changed | 1 (1) | 0 |
| ` + "`method App\\Sharing\\Second::run`" + ` | formatting only | 1 (1) | 0 |

### Unchanged callers by namespace (1)

The unchanged members and scripts that use the change, per namespace, with how many a chain of typed calls connects to it.

- ` + "`App\\Sharing`" + `: 1 (1 proven)

`
	if got := rendered.String(); got != want {
		t.Errorf("each risk is its own list, the changed members are a table, and the one unchanged caller folds into its namespace:\ngot\n%s\nwant\n%s", got, want)
	}
}

func sharedClass(name, header, members string) index.Overlaid {
	return index.Contents([]byte("<?php\n\nnamespace App\\Shared;\n\n" + header + "class " + name + "\n{\n" + members + "}\n"))
}

func TestABaseSharesTheHeadsFactsTheDiffCannotReach(t *testing.T) {
	const (
		maker     = "app/Shared/Maker.php"
		first     = "app/Shared/First.php"
		second    = "app/Shared/Second.php"
		chain     = "app/Shared/Chain.php"
		held      = "app/Shared/Held.php"
		holding   = "app/Shared/Holding.php"
		bystander = "app/Shared/Bystander.php"
		boots     = "app/Shared/Boots.php"
		resolving = "app/Shared/Resolving.php"
		republish = "app/Actions/Republish.php"
		keyed     = "app/Shared/Keyed.php"
		rekeying  = "app/Shared/Rekeying.php"
		locating  = "app/Shared/Locating.php"
		keeping   = "app/Shared/Keeping.php"
		unkeeping = "app/Shared/Unkeeping.php"
		migration = "database/migrations/2020_create_posts.php"
		guards    = "config/auth.php"
		unindexed = "tests/Unit/PostTest.php"
		commented = "app/Shared/Commented.php"
	)
	emptyScript := index.Contents([]byte("<?php\n"))
	creates := index.Contents([]byte("<?php\n\nuse Illuminate\\Database\\Migrations\\Migration;\nuse Illuminate\\Database\\Schema\\Blueprint;\nuse Illuminate\\Support\\Facades\\Schema;\n\n" +
		"return new class extends Migration\n{\n    public function up(): void\n    {\n        Schema::create('posts', function (Blueprint $table) {\n            $table->id();\n        });\n    }\n};\n"))
	running := "    public function run(): string\n    {\n        return '';\n    }\n"
	made := func(class, body string) index.Overlaid {
		return sharedClass("Maker", "", "    public function make(): "+class+"\n    {\n        "+body+"\n    }\n")
	}
	holds := func(body string) index.Overlaid {
		return sharedClass("Held", "", "    private First|Second|null $kept = null;\n\n    public function hold(First|Second $given): int\n    {\n        "+body+
			"\n\n        return 1;\n    }\n\n    public function go(): string\n    {\n        return $this->kept->run();\n    }\n")
	}
	binds := func(class string) index.Overlaid {
		return sharedClass("Boots", "", "    public function __construct(private \\Illuminate\\Contracts\\Foundation\\Application $app)\n    {\n    }\n\n"+
			"    public function boot(): void\n    {\n        $this->app->singleton('runner', "+class+"::class);\n    }\n")
	}
	rekeys := func(key string) index.Overlaid {
		return sharedClass("Rekeying", "", "    public function go(): void\n    {\n        Keyed::$key = '"+key+"';\n    }\n")
	}
	unkeeps := func(value string) index.Overlaid {
		return sharedClass("Unkeeping", "", "    public function unkeep(): void\n    {\n        tap(null, static fn () => "+value+");\n    }\n")
	}
	imports := func(statements string) index.Overlaid {
		return sharedClass("Commented", statements+"/** The second of its kind. */\n", running)
	}
	head := map[string]index.Overlaid{
		commented: imports(""),
		keeping:   sharedClass("Keeping", "", "    private static string $locator = First::class;\n\n    public function go(): string\n    {\n        return app(self::$locator)->run();\n    }\n"),
		unkeeping: unkeeps("null"),
		keyed: sharedClass("Keyed", "", "    public static $key = 'keyed';\n\n    public function __construct(private \\Illuminate\\Contracts\\Foundation\\Application $app)\n    {\n    }\n\n"+
			"    public function boot(): void\n    {\n        $this->app->singleton(self::$key, First::class);\n    }\n"),
		rekeying:  rekeys("keyed"),
		locating:  sharedClass("Locating", "", "    public function go(): string\n    {\n        return app('keyed')->run();\n    }\n"),
		boots:     binds("First"),
		resolving: sharedClass("Resolving", "", "    public function go(): string\n    {\n        return app('runner')->run();\n    }\n"),
		maker:     made("First", "return new First();"), first: sharedClass("First", "", running), second: sharedClass("Second", "", running),
		chain:     sharedClass("Chain", "", "    public function go(Maker $maker): string\n    {\n        return $maker->make()->run();\n    }\n"),
		held:      holds("$this->kept = $given;"),
		holding:   sharedClass("Holding", "", "    public function go(Held $held): string\n    {\n        $held->hold(new Second());\n\n        return $held->go();\n    }\n"),
		bystander: sharedClass("Bystander", "", "    public function go(): string\n    {\n        $make = '';\n\n        return $make;\n    }\n"),
	}
	caller := func(class, method string) string {
		return "    public function go(" + class + " $of): void\n    {\n        $of->" + method + "();\n    }\n"
	}
	own := func(method, body string) string {
		return "    public function " + method + "(): void\n    {\n        " + body + "\n    }\n"
	}
	for name, members := range map[string]string{
		"Keeper extends Held": own("store", "$this->hold(new Second());"),
		"Storing":             caller("Keeper", "store"),
		"Lending":             "    public function held(): Held\n    {\n        return new Held();\n    }\n\n" + own("fetch", "$this->held()->hold(new Second());"),
		"Fetching":            caller("Lending", "fetch"),
		"Namesake":            own("hold", "") + "\n" + own("place", "$this->hold();"),
		"Placing":             caller("Namesake", "place"),
	} {
		class, _, _ := strings.Cut(name, " ")
		head["app/Shared/"+class+".php"] = sharedClass(name, "", members)
	}
	for _, c := range []struct {
		name     string
		base     map[string]index.Overlaid
		paths    []string
		shared   []string
		analysed []string
	}{
		{"a body", map[string]index.Overlaid{maker: made("First", "return  $this->made ?? new First();")}, []string{maker}, []string{chain, bystander, first}, []string{maker}},
		{"a return type", map[string]index.Overlaid{maker: made("Second", "return new Second();")}, []string{maker}, []string{bystander, first}, []string{maker, chain}},
		{"a return type beside a file that is no source", map[string]index.Overlaid{maker: made("Second", "return new Second();")}, []string{maker, "README.md", "composer.lock"}, []string{bystander}, []string{chain}},
		{"a setter that stores nothing", map[string]index.Overlaid{held: holds("$given->run();")}, []string{held}, []string{bystander, chain}, []string{held, holding}},
		{"a setter other classes reach through their own methods", map[string]index.Overlaid{held: holds("$given->run();")}, []string{held}, []string{"app/Shared/Placing.php", "app/Shared/Fetching.php"}, []string{"app/Shared/Storing.php"}},
		{"a class the base lacks", map[string]index.Overlaid{bystander: index.Absent()}, []string{bystander}, []string{chain, first}, nil},
		{"a trait user the head lacks", map[string]index.Overlaid{
			republish: index.Contents([]byte("<?php\n\nnamespace App\\Actions;\n\nclass Republish\n{\n    use Runs;\n\n    public function handle(): void\n    {\n    }\n}\n")),
		}, []string{republish}, []string{chain, first}, []string{"app/Actions/Runs.php"}},
		{"a binding outside a provider", map[string]index.Overlaid{boots: binds("Second")}, []string{boots}, nil, []string{resolving}},
		{"a static property that names a container key", map[string]index.Overlaid{rekeying: rekeys("other")}, []string{rekeying}, nil, []string{locating}},
		{"a closure that writes a static property holding a container key", map[string]index.Overlaid{unkeeping: unkeeps("self::$locator = Second::class")}, []string{unkeeping}, []string{bystander, chain}, []string{keeping, unkeeping}},
		{"a class header", map[string]index.Overlaid{first: sharedClass("First", "/** @deprecated */\n", running)}, []string{first}, nil, []string{chain, bystander}},
		{"a class an unchanged file refers to", map[string]index.Overlaid{first: index.Absent()}, []string{first}, nil, []string{chain, bystander}},
		{"the manifest", nil, []string{index.RootManifest}, nil, []string{chain, bystander}},
		{"a migration the head lacks", map[string]index.Overlaid{migration: creates}, []string{migration}, nil, []string{chain, bystander}},
		{"the configuration of the guards", map[string]index.Overlaid{guards: index.Contents([]byte("<?php\n\nreturn ['guards' => ['web' => ['driver' => 'session', 'provider' => 'users']]];\n"))}, []string{guards}, nil, []string{chain, bystander}},
		{"an import a comment has a word of", map[string]index.Overlaid{commented: imports("use App\\Shared\\{First, Second};\n\n")}, []string{commented}, []string{chain, bystander}, []string{commented}},
		{"a test neither side indexes", map[string]index.Overlaid{unindexed: emptyScript}, []string{unindexed}, []string{chain, bystander, maker}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := maps.Clone(head)
			maps.Copy(base, c.base)
			var changed []changes.File
			for _, path := range c.paths {
				changed = append(changed, whole(path))
			}
			walk := func(share bool) (string, map[string]bool) {
				before, after := revision(t, base, changed), revision(t, head, changed)
				shared := map[string]bool{}
				if share {
					for _, path := range before.Searcher.ShareUnaffected(after.Searcher, c.paths) {
						shared[path] = true
					}
				}
				walked, err := graph.Walk(before, after, routes.Table{}, nil, 2)
				if err != nil {
					t.Fatal(err)
				}
				document, err := json.Marshal(walked)
				if err != nil {
					t.Fatal(err)
				}
				return string(document), shared
			}
			alone, _ := walk(false)
			together, shared := walk(true)
			if together != alone {
				t.Errorf("with shared facts the graph is\n%s\nwithout\n%s", together, alone)
			}
			for _, path := range c.shared {
				if !shared[path] {
					t.Errorf("%s is analysed again, want its facts shared", path)
				}
			}
			for _, path := range c.analysed {
				if shared[path] {
					t.Errorf("the facts of %s are shared, want it analysed again", path)
				}
			}
		})
	}
}

func TestTheBaseTakesTheManifestTheDiffChanged(t *testing.T) {
	const base, head = "{\"extra\": {}}\n", "{\"extra\": {\"laravel\": {\"dont-discover\": [\"*\"]}}}\n"
	diff := "--- a/composer.json\n+++ b/composer.json\n@@ -1 +1 @@\n-" + base + "+" + head +
		"--- a/README.md\n+++ b/README.md\n@@ -1 +1 @@\n-a\n+b\n"
	patch, err := changes.Parse("the diff", []byte(diff), 1)
	if err != nil {
		t.Fatal(err)
	}
	overlay, err := graph.BaseOverlay(patch, map[string]index.Overlaid{index.RootManifest: index.Contents([]byte(head))}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if contents, _ := overlay[index.RootManifest].Read(); len(overlay) != 1 || string(contents) != base {
		t.Errorf("the base overlays %d files, with the manifest %q; want only the manifest, %q", len(overlay), contents, base)
	}
}
