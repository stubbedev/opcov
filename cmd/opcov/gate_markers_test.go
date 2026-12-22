package main

import (
	"fmt"
	"strings"
	"testing"
)

const markedSource = `<?php

namespace App;

final class Marked
{
    public function pick(CleanType $type, ?CleanType $maybe, bool $flag): string
    {
        if ($flag) { // opcov: impossible IfFalse every caller passes true
            $type = $type ?? CleanType::ADMIN; // opcov: impossible CoalesceFallback the type is never null
        }

        return ($maybe ?? $type)->value; // opcov: impossible CoalesceFallback maybe is set whenever this runs
    }

    public function arm(int $count): string
    {
        return match ($count) { // opcov: impossible MatchArm(1) a count is never one here
            0 => 'none',
            1 => 'one',
            default => 'many',
        };
    }
}
`

const markedFunctions = `"App\\Marked::pick":{"span":null,"outcomes":[{"id":"o1","site":2,"kind":"IfTrue","line":9,"span":null,"hits":[0]},{"id":"o2","site":2,"kind":"IfFalse","line":9,"span":null,"hits":[]},{"id":"o3","site":4,"kind":"CoalesceValue","line":10,"span":null,"hits":[0]},{"id":"o4","site":4,"kind":"CoalesceFallback","line":10,"span":null,"hits":[]},{"id":"o5","site":6,"kind":"CoalesceValue","line":13,"span":null,"hits":[0]},{"id":"o6","site":6,"kind":"CoalesceFallback","line":13,"span":null,"hits":[]}],"loops":[]},"App\\Marked::arm":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":18,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":18,"span":null,"hits":[]},{"id":"o3","site":3,"kind":{"MatchArm":2},"line":18,"span":null,"hits":[0]}],"loops":[]}`

const (
	markedPath = "app/Marked.php"
	pickKey    = `App\Marked::pick`
	armKey     = `App\Marked::arm`
)

func markedSources(functions string) []gateSource {
	return []gateSource{{"app/CleanType.php", cleanType, ""}, {markedPath, markedSource, functions}}
}

func TestGateMarkerRulesOutTheOutcomeItNamesAndIsAFindingWhenTheTypeAlreadyDoes(t *testing.T) {
	directory, reportPath := typedProject(t, markedSources(markedFunctions)...)
	got := runGate(t, directory, reportPath, "--files", markedPath, "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	pick := result.function(pickKey)
	result.expect("unseen", pick["unseen_outcomes"], `[]`)
	result.expect("the markers rule out a bool's false side and a nullable's fallback; the type already rules out the fallback of a CleanType", pick["impossible_outcomes"], `[
		{"id":"o2","kind":"IfFalse","line":9,"span":null,"by":"marker","reason":"every caller passes true"},
		{"id":"o4","kind":"CoalesceFallback","line":10,"span":null,"by":"type","type":"App\\CleanType","is":"non_null"},
		{"id":"o6","kind":"CoalesceFallback","line":13,"span":null,"by":"marker","reason":"maybe is set whenever this runs"}]`)
	result.expect("the redundant marker", pick["stray_markers"], `[{"line":10,"problem":"the marker is redundant: outcome o4 CoalesceFallback cannot be taken: its operand has type App\\CleanType, which is never null"}]`)
	arm := result.function(armKey)
	result.expect("a marker names a match arm by its number", arm["impossible_outcomes"], `[{"id":"o2","kind":{"MatchArm":1},"line":18,"span":null,"by":"marker","reason":"a count is never one here"}]`)
	result.expect("unseen", arm["unseen_outcomes"], `[]`)
	result.expect("only the redundant marker", result.value["findings"], `1`)
	expectText(t, runGate(t, directory, reportPath, "--files", markedPath).stdout,
		"    outcome o2 IfFalse at line 9 cannot be taken: marked impossible: every caller passes true\n",
		"    opcov marker on line 10: the marker is redundant: outcome o4 CoalesceFallback cannot be taken: its operand has type App\\CleanType, which is never null\n")
}

func TestGateTrustsAMarkerUncheckedWithoutAComposerProject(t *testing.T) {
	directory, reportPath := sourcesProject(t, markedSources(markedFunctions)...)
	got := runGate(t, directory, reportPath, "--files", markedPath, "--format", "json")
	expectCode(t, got, 0)
	result := gateResult(t, got)
	result.expect("nothing types the outcome, so the marker cannot be redundant", result.function(pickKey)["impossible_outcomes"].([]any)[1], `{"id":"o4","kind":"CoalesceFallback","line":10,"span":null,"by":"marker","reason":"the type is never null"}`)
}

const endedSource = `<?php

namespace App;

final class Ended
{
    public function abort(): void
    {
        $this->fail();
    } // opcov: impossible fail() always throws

    public function stop(): void
    {
        $this->halt();
    } // opcov: impossible halt() never returns

    private function fail(): void
    {
        throw new \RuntimeException('failed');
    }

    private function halt(): never
    {
        throw new \RuntimeException('halted');
    }
}
`

const (
	endedPath = "app/Ended.php"
	abortKey  = `App\Ended::abort`
)

func TestGateMarkerOnAClosingLineSaysItCannotRun(t *testing.T) {
	directory, reportPath := linesProject(t, endedPath, endedSource, `"9":[0],"10":[],"14":[0],"15":[]`, `"App\\Ended::abort":{"span":[7,5,10,6],"outcomes":[],"loops":[]},"App\\Ended::stop":{"span":[12,5,15,6],"outcomes":[],"loops":[]}`)
	composerProject(t, directory)
	result := gateResult(t, runGate(t, directory, reportPath, "--files", "app/Ended.php:9", "app/Ended.php:14", "--format", "json"))
	abort := result.function(abortKey)
	result.expect("uncovered", abort["uncovered_lines"], `[]`)
	result.expect("the marker rules out the closing line", abort["unreachable_lines"], `[{"line":10,"by":"marker","reason":"fail() always throws"}]`)
	stop := result.function(`App\Ended::stop`)
	result.expect("never", stop["unreachable_lines"], `[{"line":15,"by":"type","type":"never"}]`)
	result.expect("redundant", stop["stray_markers"], `[{"line":15,"problem":"the marker is redundant: line 15 cannot run: the statement before it has type never"}]`)
	result.expect("findings", result.value["findings"], `1`)
	expectText(t, runGate(t, directory, reportPath, "--files", "app/Ended.php:9").stdout, "    line 10 cannot run: marked impossible: fail() always throws\n")
}

func TestGateMarkerOnAnOutcomeATestTookIsStale(t *testing.T) {
	taken := strings.NewReplacer(
		`"kind":"IfFalse","line":9,"span":null,"hits":[]`, `"kind":"IfFalse","line":9,"span":null,"hits":[1]`,
		`"kind":{"MatchArm":1},"line":18,"span":null,"hits":[]`, `"kind":{"MatchArm":1},"line":18,"span":null,"hits":[0,1]`,
	).Replace(markedFunctions)
	directory, reportPath := sourcesProject(t, markedSources(taken)...)
	got := runGate(t, directory, reportPath, "--files", markedPath, "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	pick := result.function(pickKey)
	result.expect("a test took the side the marker rules out", pick["stray_markers"], `[{"line":9,"problem":"the marker is stale: outcome o2 IfFalse was taken in T\\B::two"}]`)
	result.expect("the markers on outcomes no test took still hold", pick["impossible_outcomes"], `[
		{"id":"o4","kind":"CoalesceFallback","line":10,"span":null,"by":"marker","reason":"the type is never null"},
		{"id":"o6","kind":"CoalesceFallback","line":13,"span":null,"by":"marker","reason":"maybe is set whenever this runs"}]`)
	result.expect("arm", result.function(armKey)["stray_markers"], `[{"line":18,"problem":"the marker is stale: outcome o2 MatchArm(1) was taken in T\\A::one, T\\B::two"}]`)
	result.expect("findings", result.value["findings"], `2`)
	expectText(t, runGate(t, directory, reportPath, "--files", markedPath).stdout, "    opcov marker on line 9: the marker is stale: outcome o2 IfFalse was taken in T\\B::two\n")
}

func TestGateLoopAndClosingMarkersOnWhatRanAreStale(t *testing.T) {
	ranZero := strings.Replace(builderFunctions, `"line":19,"zero":[],"second":[0]`, `"line":19,"zero":[1],"second":[0]`, 1)
	directory, reportPath := sourcesProject(t, gateSource{builderPath, builderSource, ranZero})
	result := gateResult(t, runGate(t, directory, reportPath, "--files", builderEntry, "--format", "json"))
	build := result.function(buildKey)
	result.expect("stale loop marker", build["stray_markers"], `[{"line":19,"problem":"the marker is stale: loop l2 ran zero times in T\\B::two"},{"line":25,"problem":"no loop starts on this line"}]`)
	result.expect("non-empty", build["loops_non_empty"], `[]`)

	directory, reportPath = linesProject(t, endedPath, endedSource, `"9":[0],"10":[0]`, `"App\\Ended::abort":{"span":[7,5,10,6],"outcomes":[],"loops":[]}`)
	result = gateResult(t, runGate(t, directory, reportPath, "--files", "app/Ended.php:9", "--format", "json"))
	result.expect("stale closing marker", result.function(abortKey)["stray_markers"], `[{"line":10,"problem":"the marker is stale: line 10 ran in T\\A::one"}]`)
}

func TestGateLoopMarkerTheIteratedTypeAlreadyProvesIsRedundant(t *testing.T) {
	marked := strings.Replace(builderSource, "foreach ($this->sheetsFor('x') as $sheet) {", "foreach ($this->sheetsFor('x') as $sheet) { // opcov: non-empty every file has a sheet", 1)
	directory, reportPath := sourcesProject(t, gateSource{builderPath, marked, builderFunctions})
	writeIn(t, directory, "app/Sheets.php", sheetsSource)
	composerProject(t, directory)
	result := gateResult(t, runGate(t, directory, reportPath, "--files", builderEntry, "--format", "json"))
	build := result.function(buildKey)
	result.expect("typed", build["loops_non_empty"].([]any)[0], `{"id":"l1","kind":"Foreach","line":16,"because":{"by":"type","type":"non-empty-list<string>"}}`)
	result.expect("redundant", build["stray_markers"], `[{"line":16,"problem":"the marker is redundant: loop l1 cannot run zero times: it iterates non-empty-list<string>"},{"line":25,"problem":"no loop starts on this line"}]`)
}

const waitingSource = `<?php

namespace App;

final class Waiting
{
    public function tagBackupSkip(): int
    {
        $clients = $this->selectedClients();
        if ($clients->isEmpty()) {
            return 1;
        }

        $isExecuting = (bool) $this->option('execute');
        foreach ($clients as $client) { // opcov: non-empty the isEmpty() guard returns first, and option() only reads input
            $isExecuting = $client !== null;
        }

        return 0;
    }

    public function rawContent(int $clientId, $fileIds): array
    {
        $contentByFileId = [];
        foreach ($fileIds->chunk(500) as $fileIdChunk) {
            foreach ($this->fetchRawContentRows($clientId, $fileIdChunk) as $row) {
                foreach ($row->files as $file) { // opcov: non-empty files are eager-loaded with the filter that selected the row
                    $contentByFileId[$file->id] = $row->content;
                }
            }
        }

        return $contentByFileId;
    }

    /** @param list<array{0: string, 1: int}> $categoryMappings */
    public function writeValues(array $targetIds, array $valuesByTargetId, array $categoryMappings, array $metas): int
    {
        $written = 0;
        foreach ($metas as $meta) {
            foreach ($categoryMappings as $mappingIndex => [$mapping, $element]) { // opcov: non-empty a group exists only once an entry was written into it
                $written++;
            }
        }
        foreach ($targetIds as $targetId => $categoryItemId) {
            foreach ($valuesByTargetId[$targetId] as $mappingIndex => $values) { // opcov: non-empty the target ids are array_intersect_key of the written values
                $written++;
            }
        }

        return $written;
    }

    public function exportOwners($query): void
    {
        $query->chunk(100, function ($files): void {
            foreach (Owner::query()->whereIn('id', $files->pluck('owner_id'))->get() as $owner) { // opcov: non-empty owner_id is a NOT NULL foreign key, so every file has an owner
                $owner->touch();
            }
        });
    }

    public function groupRows($rows): int
    {
        $count = 0;
        foreach ($rows->groupBy('kind') as $kind => $group) {
            foreach ($group as $row) { // opcov: non-empty groupBy puts every row in the group of its kind
                $count++;
            }
        }

        return $count;
    }

    public function queueExtractionJobs($client, bool $force): int
    {
        $fileCount = $this->getFilesToExtract($client, $force)->count();
        if (empty($fileCount)) {
            return 0;
        }

        foreach ($this->getBoundaryFileIds($client, $force) as $boundaryFileId) { // opcov: non-empty count() was positive, so chunkById yields a boundary
            $fileCount--;
        }

        return $fileCount;
    }
}
`

type markedFunction struct {
	key     string
	reasons []string
}

func markedLoops(t *testing.T, source string, functions []markedFunction) string {
	t.Helper()
	site := 0
	entries := make([]string, 0, len(functions))
	for _, function := range functions {
		var outcomes, loops []string
		for index, reason := range function.reasons {
			at := strings.Index(source, reason)
			if at < 0 {
				t.Fatalf("no %q in the source", reason)
			}
			site += 2
			line := strings.Count(source[:at], "\n") + 1
			number := index + 1
			back := 2*number - 1
			outcomes = append(outcomes, fmt.Sprintf(`{"id":"o%d","site":%d,"kind":"LoopBack","line":%d,"span":null,"hits":[0]},{"id":"o%d","site":%d,"kind":"LoopExit","line":%d,"span":null,"hits":[0]}`, back, site, line, back+1, site, line))
			loops = append(loops, fmt.Sprintf(`{"id":"l%d","site":%d,"kind":"Foreach","line":%d,"zero":[],"second":[0]}`, number, site, line))
		}
		entries = append(entries, fmt.Sprintf(`%q:{"span":null,"outcomes":[%s],"loops":[%s]}`, function.key, strings.Join(outcomes, ","), strings.Join(loops, ",")))
	}
	return strings.Join(entries, ",")
}

func TestGateMarkersAcknowledgeLoopsOnlyFactsAboutTheDataMakeNonEmpty(t *testing.T) {
	functions := []markedFunction{
		{`App\Waiting::tagBackupSkip`, []string{"the isEmpty() guard returns first"}},
		{`App\Waiting::rawContent`, []string{"files are eager-loaded"}},
		{`App\Waiting::writeValues`, []string{"a group exists only once", "the target ids are array_intersect_key"}},
		{"{closure}@app/Waiting.php:56-60", []string{"owner_id is a NOT NULL foreign key"}},
		{`App\Waiting::groupRows`, []string{"groupBy puts every row"}},
		{`App\Waiting::queueExtractionJobs`, []string{"count() was positive"}},
	}
	directory, reportPath := sourcesProject(t, gateSource{"app/Waiting.php", waitingSource, markedLoops(t, waitingSource, functions)})
	got := runGate(t, directory, reportPath, "--files", "app/Waiting.php", "--format", "json")
	expectCode(t, got, 0)
	result := gateResult(t, got)
	for _, function := range functions {
		found := result.function(function.key)
		acknowledged := found["loops_non_empty"].([]any)
		if len(acknowledged) != len(function.reasons) {
			t.Fatalf("%s acknowledges %d loops, want %d: %s", function.key, len(acknowledged), len(function.reasons), got.stdout)
		}
		for index, known := range acknowledged {
			because := known.(map[string]any)["because"].(map[string]any)
			reason, _ := because["reason"].(string)
			if because["by"] != "marker" || !strings.HasPrefix(reason, function.reasons[index]) {
				t.Errorf("%s: %v", function.key, because)
			}
		}
		result.expect(function.key, found["stray_markers"], `[]`)
	}
}

const joinedSource = `<?php

namespace App;

final class Joined
{
    public function marked(File $file): ?string
    {
        return $file->provenance()?->label(); // opcov: impossible NullsafeNull the inner join selects only files with a provenance
    }

    public function unmarked(File $file): ?string
    {
        return $file->provenance()?->label();
    }
}
`

const joinedFile = `<?php

namespace App;

final class File
{
    public function __construct(private ?Provenance $provenance)
    {
    }

    public function provenance(): ?Provenance
    {
        return $this->provenance;
    }
}
`

const joinedProvenance = `<?php

namespace App;

final class Provenance
{
    public function label(): string
    {
        return 'generated';
    }
}
`

func TestGateMarkerRulesOutTheNullSideOfANullsafeCallOnlyTheQueryRulesOut(t *testing.T) {
	const nullsafe = `"App\\Joined::%s":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":"NullsafeValue","line":%d,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":"NullsafeNull","line":%d,"span":null,"hits":[]}],"loops":[]}`
	functions := fmt.Sprintf(nullsafe, "marked", 9, 9) + "," + fmt.Sprintf(nullsafe, "unmarked", 14, 14)
	directory, reportPath := typedProject(t, gateSource{"app/File.php", joinedFile, ""}, gateSource{"app/Joined.php", joinedSource, functions}, gateSource{"app/Provenance.php", joinedProvenance, ""})
	got := runGate(t, directory, reportPath, "--files", "app/Joined.php", "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	marked := result.function(`App\Joined::marked`)
	result.expect("the marker answers for what the query guarantees", marked["impossible_outcomes"], `[{"id":"o2","kind":"NullsafeNull","line":9,"span":null,"by":"marker","reason":"the inner join selects only files with a provenance"}]`)
	result.expect("the return type is nullable, so the marker is not redundant", marked["stray_markers"], `[]`)
	result.expect("without the marker the null side is still asked for", result.function(`App\Joined::unmarked`)["unseen_outcomes"], `[{"id":"o2","kind":"NullsafeNull","line":14,"span":null}]`)
	result.expect("findings", result.value["findings"], `1`)
}

func TestGateTellsTheCasesOfASwitchFromTheArmsOfAMatch(t *testing.T) {
	const (
		path = "src/kinds.php"
		src  = `<?php
function kinds(int $a, int $b): string
{
    $r = match ($a) { 1 => 'x', default => 'z' };
    switch (true) { // opcov: impossible SwitchCase(1) nobody passes two
        case $b === 1:
            return $r;
        case $b === 2:
            return 'q';
        default:
            return 'd';
    }
}
`
		functions = `"kinds":{"span":null,"outcomes":[{"id":"o0","site":4,"kind":{"MatchArm":0},"line":4,"span":null,"hits":[0]},{"id":"o1","site":5,"kind":{"MatchArm":1},"line":4,"span":null,"hits":[0]},{"id":"o2","site":11,"kind":{"MatchArm":0},"line":6,"span":null,"hits":[]},{"id":"o3","site":13,"kind":{"MatchArm":1},"line":8,"span":null,"hits":[]},{"id":"o4","site":14,"kind":{"MatchArm":2},"line":8,"span":null,"hits":[0]}],"loops":[]}`
	)
	directory, reportPath := sourcesProject(t, gateSource{path, src, functions})
	got := runGate(t, directory, reportPath, "--files", path, "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	kinds := result.function("kinds")
	result.expect("a case is unseen although the match took the arm of its number", kinds["unseen_outcomes"], `[{"id":"o2","kind":{"SwitchCase":0},"line":6,"span":null}]`)
	result.expect("a marker names a case of switch (true)", kinds["impossible_outcomes"], `[{"id":"o3","kind":{"SwitchCase":1},"line":8,"span":null,"by":"marker","reason":"nobody passes two"}]`)
}
