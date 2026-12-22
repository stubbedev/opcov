package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stubbedev/opcov/internal/live"
)

const sheetsSource = `<?php

namespace App;

abstract class Sheets
{
    /** @return non-empty-list<string> */
    protected function sheetsFor(string $file): array
    {
        return [$file];
    }
}
`

const builderSource = `<?php

namespace App;

final class Builder extends Sheets
{
    /** @return positive-int */
    private function width(): int
    {
        return 1;
    }

    public function build(array $files, array $rows): array
    {
        $out = [];
        foreach ($this->sheetsFor('x') as $sheet) {
            $out[] = $sheet;
        }
        foreach ($rows as $row) { // opcov: non-empty rows come from a fixed table
            $out[] = $row;
        }
        foreach ($files as $file) {
            $out[] = $file;
        }
        // opcov: non-empty the loop that stood here is gone
        return $out;
    }
}
`

const builderFunctions = `"App\\Builder::build":{"span":null,"outcomes":[{"id":"o1","site":4,"kind":"LoopBack","line":16,"span":null,"hits":[0]},{"id":"o2","site":4,"kind":"LoopExit","line":16,"span":null,"hits":[0]},{"id":"o3","site":9,"kind":"LoopBack","line":19,"span":null,"hits":[0]},{"id":"o4","site":9,"kind":"LoopExit","line":19,"span":null,"hits":[0]},{"id":"o5","site":14,"kind":"LoopBack","line":22,"span":null,"hits":[0]},{"id":"o6","site":14,"kind":"LoopExit","line":22,"span":null,"hits":[0]}],"loops":[{"id":"l1","site":4,"kind":"Foreach","line":16,"zero":[],"second":[0]},{"id":"l2","site":9,"kind":"Foreach","line":19,"zero":[],"second":[0]},{"id":"l3","site":14,"kind":"Foreach","line":22,"zero":[],"second":[0]}]}`

const (
	buildKey     = `App\Builder::build`
	builderPath  = "app/Builder.php"
	builderEntry = "app/Builder.php:15"
	psr4Map      = "autoload_psr4.php"

	servedOutcomesLog = "typed the outcomes of 1 file(s)"
)

func builderProject(t *testing.T) (string, string) {
	t.Helper()
	directory, reportPath := sourcesProject(t, gateSource{builderPath, builderSource, builderFunctions})
	writeIn(t, directory, "app/Sheets.php", sheetsSource)
	return directory, reportPath
}

func returningProject(t *testing.T, sheetsFor string) (string, string) {
	t.Helper()
	directory, reportPath := builderProject(t)
	composerProject(t, directory)
	writeIn(t, directory, "app/Sheets.php", "<?php\n\nnamespace App;\n\nabstract class Sheets\n{\n    protected function sheetsFor(string $file): array\n    {\n"+sheetsFor+"    }\n}\n")
	return directory, reportPath
}

func TestGateListsAForeachOverAMethodAParentClassDeclaresNonEmpty(t *testing.T) {
	directory, reportPath := builderProject(t)
	composerProject(t, directory)
	got := runGate(t, directory, reportPath, "--files", builderEntry, "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	build := result.function(buildKey)
	result.expect("the inherited return type and the marker acknowledge their loops", build["loops_non_empty"], `[
		{"id":"l1","kind":"Foreach","line":16,"because":{"by":"type","type":"non-empty-list<string>"}},
		{"id":"l2","kind":"Foreach","line":19,"because":{"by":"marker","reason":"rows come from a fixed table"}}]`)
	result.expect("an undocumented parameter may be empty", build["loops_never_zero"], `[{"id":"l3","kind":"Foreach","line":22,"iterates":"array"}]`)
	result.expect("a marker on no loop is a finding", build["stray_markers"], `[{"line":25,"problem":"no loop starts on this line"}]`)
	result.expect("findings", result.value["findings"], `2`)
	expectText(t, runGate(t, directory, reportPath, "--files", builderEntry).stdout,
		"    loop l1 (Foreach, line 16) cannot run zero times: it iterates non-empty-list<string>\n",
		"    loop l2 (Foreach, line 19) cannot run zero times: marked non-empty: rows come from a fixed table\n",
		"    loop l3 (Foreach, line 22) never ran zero times; it iterates array, which may be empty\n",
		"    opcov marker on line 25: no loop starts on this line\n")
}

func TestARunningServerTypesTheLoopsLikeAnIndexBuiltInProcess(t *testing.T) {
	isolateRuntime(t)
	directory, reportPath := builderProject(t)
	composerProject(t, directory)
	s := startServe(t, directory)
	served := runGate(t, directory, reportPath, "--files", builderEntry, "--format", "json")
	s.waitFor(t, servedOutcomesLog)
	expectCode(t, served, 1)
	stopServe(t, directory, s)
	inProcess := runGate(t, directory, reportPath, "--files", builderEntry, "--format", "json")
	if served.stdout != inProcess.stdout {
		t.Errorf("served:\n%s\nin process:\n%s", served.stdout, inProcess.stdout)
	}
	result := gateResult(t, served)
	result.expect("the server types l1 by its inherited return", result.function(buildKey)["loops_non_empty"].([]any)[0].(map[string]any)["because"], `{"by":"type","type":"non-empty-list<string>"}`)
}

func TestGateTypesTheLoopsFromTheIndexCacheItWrites(t *testing.T) {
	isolateRuntime(t)
	directory, reportPath := builderProject(t)
	composerProject(t, directory)
	cold := runGate(t, directory, reportPath, "--files", builderEntry, "--format", "json")
	expectCode(t, cold, 1)
	before, err := os.Stat(live.CachePath(directory))
	if err != nil {
		t.Fatalf("the gate wrote no index cache: %v", err)
	}
	if warm := runGate(t, directory, reportPath, "--files", builderEntry, "--format", "json"); warm != cold {
		t.Errorf("from the cache:\n%+v\nbuilt cold:\n%+v", warm, cold)
	}
	after, err := os.Stat(live.CachePath(directory))
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("an unchanged project rewrote the index cache")
	}
}

func TestGateDoesNotTypeAForeachWithoutAComposerProject(t *testing.T) {
	directory, reportPath := builderProject(t)
	got := runGate(t, directory, reportPath, "--files", builderEntry, "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	result.expect("no index can type $this->sheetsFor()", result.function(buildKey)["loops_never_zero"], `[{"id":"l1","kind":"Foreach","line":16},{"id":"l3","kind":"Foreach","line":22}]`)
	result.expect("l1, l3 and the stray marker", result.value["findings"], `3`)
}

func TestGateFailsWhenTheComposerProjectCannotBeIndexed(t *testing.T) {
	directory, reportPath := builderProject(t)
	composerProject(t, directory)
	removeIn(t, directory, filepath.Join(composerDirectory, psr4Map))
	got := runGate(t, directory, reportPath, "--files", builderEntry)
	expectCode(t, got, 2)
	expectText(t, got.stderr, "cannot type the changed outcomes in ", "; the analyzer's types were needed to decide loop l1 (Foreach, line 16) of app/Builder.php and 2 more")
}

func TestGateNeedsNoProjectForAFunctionWhoseLoopsRanZeroTimes(t *testing.T) {
	directory, reportPath := builderProject(t)
	composerProject(t, directory)
	removeIn(t, directory, filepath.Join(composerDirectory, psr4Map))
	for _, line := range []string{"16", "19", "22"} {
		editReport(t, reportPath, `"line":`+line+`,"zero":[]`, `"line":`+line+`,"zero":[0]`)
	}
	got := runGate(t, directory, reportPath, "--files", builderEntry, "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	result.expect("only the stray marker and the marker on l2, which ran zero times; the broken project is never opened", result.value["findings"], `2`)
}

func TestGateTypesAForeachOverAMethodByItsReturns(t *testing.T) {
	directory, reportPath := returningProject(t, "        if ($file === '') {\n            return ['default'];\n        }\n        return [$file];\n")
	result := gateResult(t, runGate(t, directory, reportPath, "--files", builderEntry, "--format", "json"))
	iterated := result.function(buildKey)["loops_non_empty"].([]any)[0].(map[string]any)
	result.expect("both returns are non-empty literals, so the method is typed by them", []any{iterated["id"], iterated["because"].(map[string]any)["by"]}, `["l1","type"]`)

	directory, reportPath = returningProject(t, "        return $file === '' ? [] : [$file];\n")
	result = gateResult(t, runGate(t, directory, reportPath, "--files", builderEntry, "--format", "json"))
	unproven := result.function(buildKey)["loops_never_zero"].([]any)[0].(map[string]any)
	if unproven["id"] != "l1" || unproven["iterates"] == "array" {
		t.Errorf("the ternary can return [], so the loop names the type of the method's returns: %s", result.stdout)
	}
}

const slicerSource = `<?php

namespace App;

final class Slicer
{
    /** @return non-empty-list<int> */
    private function ids(): array
    {
        return [1];
    }

    public function run(): void
    {
        foreach (array_slice($this->ids(), 0, -1) as $id) {
            echo $id;
        }
    }
}
`

const slicerFunctions = `"App\\Slicer::run":{"span":[13,5,18,6],"outcomes":[{"id":"o1","site":3,"kind":"LoopBack","line":15,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":"LoopExit","line":15,"span":null,"hits":[0]}],"loops":[{"id":"l1","site":3,"kind":"Foreach","line":15,"zero":[],"second":[0]}]}`

func TestGateSaysAForeachOverASliceDependsOnTheData(t *testing.T) {
	directory, reportPath := typedProject(t, gateSource{"app/Slicer.php", slicerSource, slicerFunctions})
	got := runGate(t, directory, reportPath, "--files", "app/Slicer.php:15", "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	result.expect("array_slice of a non-empty list can drop its only element", result.function(`App\Slicer::run`)["loops_never_zero"], `[{"id":"l1","kind":"Foreach","line":15,"iterates":"list<int>"}]`)
	result.expect("findings", result.value["findings"], `1`)
}

const sweeperSource = `<?php

namespace App;

final class Sweeper
{
    private const int MAX_SWEEPS = 3;

    public function sweep(int $limit): int
    {
        $total = 0;
        for ($sweep = 1; $sweep <= self::MAX_SWEEPS; $sweep++) {
            $total += $sweep;
        }
        for ($late = 5; $late < self::MAX_SWEEPS; $late++) {
            $total += $late;
        }
        for ($bounded = 0; $bounded < $limit; $bounded++) {
            $total += $bounded;
        }
        return $total;
    }
}
`

const sweeperFunctions = `"App\\Sweeper::sweep":{"span":null,"outcomes":[{"id":"o1","site":4,"kind":"LoopBack","line":12,"span":null,"hits":[0]},{"id":"o2","site":4,"kind":"LoopExit","line":12,"span":null,"hits":[0]},{"id":"o3","site":9,"kind":"LoopBack","line":15,"span":null,"hits":[0]},{"id":"o4","site":9,"kind":"LoopExit","line":15,"span":null,"hits":[0]},{"id":"o5","site":14,"kind":"LoopBack","line":18,"span":null,"hits":[0]},{"id":"o6","site":14,"kind":"LoopExit","line":18,"span":null,"hits":[0]}],"loops":[{"id":"l1","site":4,"kind":"PreTest","line":12,"zero":[],"second":[0]},{"id":"l2","site":9,"kind":"PreTest","line":15,"zero":[],"second":[0]},{"id":"l3","site":14,"kind":"PreTest","line":18,"zero":[],"second":[0]}]}`

func TestGateListsAForLoopWhoseFirstCheckHoldsOnConstantBounds(t *testing.T) {
	directory, reportPath := typedProject(t, gateSource{"app/Sweeper.php", sweeperSource, sweeperFunctions})
	got := runGate(t, directory, reportPath, "--files", "app/Sweeper.php:11", "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	sweep := result.function(`App\Sweeper::sweep`)
	result.expect("1 <= self::MAX_SWEEPS holds before the first iteration", sweep["loops_non_empty"], `[{"id":"l1","kind":"PreTest","line":12,"because":{"by":"bounds","first":{"left":1,"comparison":"<=","right":3}}}]`)
	result.expect("5 < 3 skips the loop, and a parameter bound can be anything", sweep["loops_never_zero"], `[{"id":"l2","kind":"PreTest","line":15},{"id":"l3","kind":"PreTest","line":18}]`)
	result.expect("l2 and l3", result.value["findings"], `2`)
	expectText(t, runGate(t, directory, reportPath, "--files", "app/Sweeper.php:11").stdout,
		"    loop l1 (PreTest, line 12) cannot run zero times: its first check always holds: 1 <= 3\n",
		"    loop l2 (PreTest, line 15) never ran zero times\n",
		"    loop l3 (PreTest, line 18) never ran zero times\n")
}

const exporterSource = `<?php

namespace App;

use Illuminate\Database\Query\Builder;
use Illuminate\Support\Collection;

final class Exporter
{
    public function grouped(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows): void {
            foreach ($rows->keyBy('client_id') as $clientRows) {
                $this->send($clientRows);
            }
            foreach ($rows->filter() as $kept) {
                $this->send($kept);
            }
        });
    }

    private function send(mixed $value): void
    {
    }
}
`

const exporterFunctions = `"{closure}@app/Exporter.php:12-19":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":"LoopBack","line":13,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":"LoopExit","line":13,"span":null,"hits":[0]},{"id":"o3","site":8,"kind":"LoopBack","line":16,"span":null,"hits":[0]},{"id":"o4","site":8,"kind":"LoopExit","line":16,"span":null,"hits":[0]}],"loops":[{"id":"l1","site":3,"kind":"Foreach","line":13,"zero":[],"second":[0]},{"id":"l2","site":8,"kind":"Foreach","line":16,"zero":[],"second":[0]}]}`

func TestGateListsAForeachOverTheChunkAQueryBuilderPassesItsCallback(t *testing.T) {
	directory, reportPath := sourcesProject(t, gateSource{"app/Exporter.php", exporterSource, exporterFunctions})
	laravelProject(t, directory)
	got := runGate(t, directory, reportPath, "--files", "app/Exporter.php:13", "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	callback := result.function("{closure}@app/Exporter.php:12-19")
	result.expect("chunk calls its callback only with a non-empty chunk, and keying its rows keeps every row", callback["loops_non_empty"].([]any)[0].(map[string]any)["id"], `"l1"`)
	result.expect("filter may drop every row", callback["loops_never_zero"].([]any)[0].(map[string]any)["id"], `"l2"`)
}

const keyedExporter = `<?php

namespace App;

use App\Models\Client;
use App\Models\File;
use Illuminate\Support\Collection;

final class Exporter
{
    public function owners(): void
    {
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Client::whereIn('id', $files->pluck('client_id')->all())->get() as $owner) {
                $this->send($owner);
            }
        });
    }

    public function reviewers(): void
    {
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Client::whereIn('id', $files->pluck('reviewer_id')->all())->get() as $reviewer) {
                $this->send($reviewer);
            }
        });
    }

    private function send(mixed $value): void
    {
    }
}
`

const keyedMigration = `<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('clients', function (Blueprint $table) {
            $table->id();
        });
        Schema::create('files', function (Blueprint $table) {
            $table->id();
            $table->foreignId('client_id')->constrained();
            $table->foreignId('reviewer_id')->nullable()->constrained('clients');
        });
    }
};
`

const modelSource = "<?php\n\nnamespace App\\Models;\n\nuse Illuminate\\Database\\Eloquent\\Model;\n\nfinal class %s extends Model\n{\n}\n"

func keyedLoop(closure string, line int) string {
	return fmt.Sprintf(`"{closure}@app/Exporter.php:%s":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":"LoopBack","line":%d,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":"LoopExit","line":%d,"span":null,"hits":[0]}],"loops":[{"id":"l1","site":3,"kind":"Foreach","line":%d,"zero":[],"second":[0]}]}`, closure, line, line, line)
}

func TestGateHoldsAForeachOverAQueryOnTheRowsAChunkPointsAt(t *testing.T) {
	loops := map[string]int{"13-17": 14, "22-26": 23}
	directory, reportPath := sourcesProject(t, gateSource{"app/Exporter.php", keyedExporter, keyedLoop("13-17", loops["13-17"]) + "," + keyedLoop("22-26", loops["22-26"])})
	laravelProject(t, directory)
	writeIn(t, directory, "app/Models/Client.php", fmt.Sprintf(modelSource, "Client"))
	writeIn(t, directory, "app/Models/File.php", fmt.Sprintf(modelSource, "File"))
	writeIn(t, directory, "database/migrations/2024_01_01_000000_create_tables.php", keyedMigration)
	got := runGate(t, directory, reportPath, "--files", "app/Exporter.php", "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	for closure, line := range loops {
		looped := result.function("{closure}@app/Exporter.php:" + closure)["loops_never_zero"].([]any)
		if len(looped) != 1 || looped[0].(map[string]any)["line"] != float64(line) {
			t.Errorf("whether a query on the ids a chunk holds finds a row is a fact about the data, not a type: %s", got.stdout)
		}
	}
}

const optionsSource = `<?php

namespace App;

use App\Models\Client;

final class Options
{
    public function first(Client $element): ?string
    {
        foreach ($element->options as $option) {
            return $option->name;
        }
        return null;
    }
}
`

const optionsLoop = `"App\\Options::first":{"span":null,"outcomes":[{"id":"o1","site":4,"kind":"LoopEnter","line":11,"span":null,"hits":[%s]},{"id":"o2","site":4,"kind":"LoopSkip","line":11,"span":null,"hits":[%s]}],"loops":[{"id":"l1","site":4,"kind":"Foreach","line":11,"zero":[%s],"second":[]}]}`

func TestGateOverAMergedReportKeepsTheZeroRunOneOfItsPartsRecords(t *testing.T) {
	const optionsKey = `App\Options::first`
	directory, reportPath := sourcesProject(t, gateSource{"app/Options.php", optionsSource, fmt.Sprintf(optionsLoop, "0", "", "")})
	laravelProject(t, directory)
	writeIn(t, directory, "app/Models/Client.php", fmt.Sprintf(modelSource, "Client"))
	emptyRun, whole := filepath.Join(directory, firstName), filepath.Join(directory, outName)
	writeFile(t, emptyRun, readFile(t, reportPath))
	editReport(t, emptyRun, fmt.Sprintf(optionsLoop, "0", "", ""), fmt.Sprintf(optionsLoop, "", "1", "1"))
	loopsNeverZero := func(path string) (gateJSON, any) {
		result := gateResult(t, runGate(t, directory, path, "--files", "app/Options.php:11", "--format", "json"))
		return result, result.function(optionsKey)["loops_never_zero"]
	}
	result, entered := loopsNeverZero(reportPath)
	result.expect("the run whose element has options never iterates zero times", entered.([]any)[0].(map[string]any)["id"], `"l1"`)
	for _, parts := range [][]string{{reportPath, emptyRun}, {emptyRun, reportPath}} {
		if got := runMerge(append(parts, outputFlag, whole)...); got.code != exitOK {
			t.Fatalf(errExit, got.code, exitOK, got.stderr)
		}
		result, zero := loopsNeverZero(whole)
		result.expect("the run whose element has none is kept", zero, `[]`)
		result.expect("both sides of the loop were taken", result.function(optionsKey)["unseen_outcomes"], `[]`)
	}
}
