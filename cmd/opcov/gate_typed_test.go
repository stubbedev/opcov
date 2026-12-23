package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const suitSource = `<?php

namespace App;

enum Suit: string
{
    case Hearts = 'h';
    case Spades = 's';

    public function label(): string
    {
        return match ($this) {
            self::Hearts => 'Hearts',
            self::Spades => 'Spades',
        };
    }

    public function isRed(): bool
    {
        return match ($this) {
            self::Hearts => true,
        };
    }
}
`

const labelSource = `<?php

namespace App;

final class Label
{
    public function of(Suit $suit): string
    {
        return match ($suit) {
            Suit::Hearts => 'red',
            Suit::Spades => 'black',
        };
    }
}
`

func enumProject(t *testing.T) (string, string) {
	t.Helper()
	return typedProject(t,
		gateSource{"app/Label.php", labelSource, `"App\\Label::of":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":9,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":9,"span":null,"hits":[1]},{"id":"o3","site":3,"kind":"MatchNoArm","line":9,"span":null,"hits":[]}],"loops":[]}`},
		gateSource{"app/Suit.php", suitSource, `"App\\Suit::isRed":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":20,"span":null,"hits":[0,1]},{"id":"o2","site":3,"kind":"MatchNoArm","line":20,"span":null,"hits":[]}],"loops":[]},"App\\Suit::label":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":12,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":12,"span":null,"hits":[1]},{"id":"o3","site":3,"kind":"MatchNoArm","line":12,"span":null,"hits":[]}],"loops":[]}`},
	)
}

const annotatedSource = `<?php

namespace App;

final class Annotated
{
    #[Route('/a')]
    #[Response]
    private function listFolders(): void
    {
    }
}
`

func TestGateDoesNotSelectAMethodForAChangeInsideOnlyItsAttributes(t *testing.T) {
	directory, reportPath := linesProject(t, "app/Annotated.php", annotatedSource, `"11":[]`, `"App\\Annotated::listFolders":{"span":[7,5,11,6],"outcomes":[],"loops":[]}`)
	got := runGate(t, directory, reportPath, "--files", "app/Annotated.php:7", "--format", "json")
	expectCode(t, got, 0)
	for _, changed := range []string{"9", "11"} {
		got := runGate(t, directory, reportPath, "--files", "app/Annotated.php:"+changed, "--format", "json")
		expectCode(t, got, 1)
		result := gateResult(t, got)
		result.expect("a change on line "+changed+" still selects the method and its closing brace counts", result.function(`App\Annotated::listFolders`)["uncovered_lines"], `[11]`)
	}
}

func TestGateSelectsAMethodByItsDeletedLinesOnlyWhenTheyHeldMoreThanAttributes(t *testing.T) {
	for _, c := range []struct {
		name   string
		source string
		diff   string
		code   int
		keys   []string
	}{
		{
			name:   "deleting the last attribute line above a method does not select it",
			source: strings.Replace(annotatedSource, "    #[Response]\n", "", 1),
			diff:   "--- a/app/Annotated.php\n+++ b/app/Annotated.php\n@@ -6,6 +6,5 @@\n {\n     #[Route('/a')]\n-    #[Response]\n     private function listFolders(): void\n     {\n     }\n",
		},
		{
			name:   "deleting an attribute and the signature above a method still selects it",
			source: strings.Replace(strings.Replace(annotatedSource, "    #[Response]\n", "", 1), "listFolders()", "listFolders(int $count)", 1),
			diff:   "--- a/app/Annotated.php\n+++ b/app/Annotated.php\n@@ -6,6 +6,5 @@\n {\n     #[Route('/a')]\n-    #[Response]\n-    private function listFolders(): void\n+    private function listFolders(int $count): void\n     {\n     }\n",
			code:   1,
			keys:   []string{`App\Annotated::listFolders`},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			directory, reportPath := linesProject(t, "app/Annotated.php", c.source, `"10":[]`, `"App\\Annotated::listFolders":{"span":[7,5,10,6],"outcomes":[],"loops":[]}`)
			patch := filepath.Join(directory, "change.diff")
			writeFile(t, patch, c.diff)
			got := runGate(t, directory, reportPath, "--diff", patch, "--format", "json")
			expectCode(t, got, c.code)
			result := gateResult(t, got)
			expectKeys(t, result, c.keys...)
			if c.code != 0 {
				result.expect("the method is selected and its closing brace counts", result.function(`App\Annotated::listFolders`)["uncovered_lines"], `[10]`)
			}
		})
	}
}

func TestGateDoesNotCountTheNoArmOutcomeOfAMatchNamingEveryCaseOfItsEnum(t *testing.T) {
	directory, reportPath := enumProject(t)
	got := runGate(t, directory, reportPath, "--files", "app/Suit.php", "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	label := result.function(`App\Suit::label`)
	result.expect("`match ($this)` over every case cannot reach MatchNoArm", label["unseen_outcomes"], `[]`)
	result.expect("the outcome stays visible", label["impossible_outcomes"], `[{"id":"o3","kind":"MatchNoArm","line":12,"span":null,"by":"type","type":"$this(App\\Suit)","is":"exhaustive"}]`)
	isRed := result.function(`App\Suit::isRed`)
	result.expect("a match missing a case still counts", isRed["unseen_outcomes"], `[{"id":"o2","kind":"MatchNoArm","line":20,"span":null}]`)
	result.expect("missing case", isRed["impossible_outcomes"], `[]`)
	result.expect("only the incomplete match is a finding", result.value["findings"], `1`)
	expectText(t, runGate(t, directory, reportPath, "--files", "app/Suit.php").stdout,
		"    outcome o3 MatchNoArm at line 12 cannot be taken: every value of its subject's type $this(App\\Suit) has an arm\n")
	got = runGate(t, directory, reportPath, "--files", "app/Label.php", "--format", "json")
	expectCode(t, got, 0)
	result = gateResult(t, got)
	result.expect("the enum is read from app/Suit.php", result.function(`App\Label::of`)["impossible_outcomes"].([]any)[0].(map[string]any)["type"], `"App\\Suit"`)
}

const handoffSource = `<?php

namespace App;

enum Handoff: string
{
    case Pending = 'pending';
    case Authenticated = 'authenticated';
    case Confirmed = 'confirmed';
    case Failed = 'failed';
}
`

const claimSource = `<?php

namespace App;

final class Claim
{
    public static function run(string $id): Handoff
    {
        return Handoff::from($id);
    }
}
`

const pollSource = `<?php

namespace App;

final class Poll
{
    public function status(string $id): array
    {
        $status = Claim::run($id);

        return json_out(match ($status) {
            Handoff::Pending, Handoff::Authenticated => ['status' => 'pending'],
            Handoff::Failed => ['status' => 'failed'],
            Handoff::Confirmed => ['status' => 'confirmed'],
        });
    }
}
`

func matchOutcomes(key string, line, arms int) string {
	outcomes := make([]string, 0, arms+1)
	for arm := range arms {
		outcomes = append(outcomes, fmt.Sprintf(`{"id":"o%d","site":3,"kind":{"MatchArm":%d},"line":%d,"span":null,"hits":[%d]}`, arm+1, arm, line, arm%2))
	}
	outcomes = append(outcomes, fmt.Sprintf(`{"id":"o%d","site":3,"kind":"MatchNoArm","line":%d,"span":null,"hits":[]}`, arms+1, line))
	return fmt.Sprintf(`%q:{"span":null,"outcomes":[%s],"loops":[]}`, key, strings.Join(outcomes, ","))
}

func impossibleType(t *testing.T, result gateJSON, key string) string {
	t.Helper()
	impossible := result.function(key)["impossible_outcomes"].([]any)
	if len(impossible) == 0 {
		t.Fatalf("%s has no impossible outcome: %s", key, result.stdout)
	}
	return impossible[0].(map[string]any)["type"].(string)
}

const documentType = `<?php

namespace App;

enum DocumentType: string
{
    case Folder = 'folder';
    case File = 'file';
}
`

const resourceSource = `<?php

namespace App;

final class Resource
{
    public static function make(string $kind, string $id): ?string
    {
        return match (DocumentType::from($kind)) {
            DocumentType::Folder => $id,
            DocumentType::File => null,
        };
    }
}
`

const ssoStatus = `<?php

namespace App;

enum SsoHandoffStatus: string
{
    case Pending = 'pending';
    case Authenticated = 'authenticated';
    case Confirmed = 'confirmed';
    case Failed = 'failed';
}
`

const claimSsoHandoff = `<?php

namespace App;

/**
 * @method static SsoHandoffStatus run(SsoHandoff $handoff)
 */
final class ClaimSsoHandoff
{
    use Actionable;
}
`

const claimSsoHandoffDeclared = `<?php

namespace App;

enum OtherStatus: string
{
    case Done = 'done';
}

/**
 * @method static SsoHandoffStatus run(SsoHandoff $handoff)
 */
final class ClaimSsoHandoff
{
    use Actionable;

    public static function run(SsoHandoff $handoff): OtherStatus
    {
        return OtherStatus::Done;
    }
}
`

const respondsWithClaim = `<?php

namespace App;

final class Responder
{
    public function claimResponse(array $handoff): array
    {
        return json_out(match (ClaimSsoHandoff::run($handoff)) {
            SsoHandoffStatus::Pending, SsoHandoffStatus::Authenticated => ['status' => 'pending'],
            SsoHandoffStatus::Failed => ['status' => 'failed'],
            SsoHandoffStatus::Confirmed => ['status' => 'confirmed'],
        });
    }
}
`

func TestGateTypesTheSubjectOfAMatchFromWhatReturnsIt(t *testing.T) {
	mixedClaim := strings.Replace(claimSource, "): Handoff", "): mixed", 1)
	rewritten := strings.Replace(pollSource, "        $status = Claim::run($id);\n", "        $status = Claim::run($id);\n        $status = $id;\n", 1)
	pollKey := `App\Poll::status`
	for _, c := range []struct {
		name       string
		sources    []gateSource
		file, key  string
		impossible string
		unseen     string
	}{
		{
			name:       "a returned enum inside an argument",
			sources:    []gateSource{{"app/Claim.php", claimSource, ""}, {"app/Handoff.php", handoffSource, ""}, {"app/Poll.php", pollSource, matchOutcomes(pollKey, 11, 3)}},
			file:       "app/Poll.php",
			key:        pollKey,
			impossible: `App\Handoff`,
		},
		{
			name:       "a native from() call returns the enum or throws",
			sources:    []gateSource{{"app/DocumentType.php", documentType, ""}, {"app/Resource.php", resourceSource, matchOutcomes(`App\Resource::make`, 9, 2)}},
			file:       "app/Resource.php",
			key:        `App\Resource::make`,
			impossible: `App\DocumentType`,
		},
		{
			name:    "tryFrom() returns ?DocumentType, so the null arm is still taken",
			sources: []gateSource{{"app/DocumentType.php", documentType, ""}, {"app/Resource.php", strings.Replace(resourceSource, "DocumentType::from", "DocumentType::tryFrom", 1), matchOutcomes(`App\Resource::make`, 9, 2)}},
			file:    "app/Resource.php",
			key:     `App\Resource::make`,
			unseen:  `[{"id":"o3","kind":"MatchNoArm","line":9,"span":null}]`,
		},
		{
			name:    "a method returning mixed",
			sources: []gateSource{{"app/Claim.php", mixedClaim, ""}, {"app/Handoff.php", handoffSource, ""}, {"app/Poll.php", pollSource, matchOutcomes(pollKey, 11, 3)}},
			file:    "app/Poll.php",
			key:     pollKey,
			unseen:  `[{"id":"o4","kind":"MatchNoArm","line":11,"span":null}]`,
		},
		{
			name:    "a subject assigned twice",
			sources: []gateSource{{"app/Claim.php", claimSource, ""}, {"app/Handoff.php", handoffSource, ""}, {"app/Poll.php", rewritten, matchOutcomes(pollKey, 12, 3)}},
			file:    "app/Poll.php",
			key:     pollKey,
			unseen:  `[{"id":"o4","kind":"MatchNoArm","line":12,"span":null}]`,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			directory, reportPath := typedProject(t, c.sources...)
			result := gateResult(t, runGate(t, directory, reportPath, "--files", c.file, "--format", "json"))
			if c.impossible != "" {
				result.expect("unseen", result.function(c.key)["unseen_outcomes"], `[]`)
				if got := impossibleType(t, result, c.key); got != c.impossible {
					t.Errorf("proven by %s, want %s", got, c.impossible)
				}
				return
			}
			result.expect("unseen", result.function(c.key)["unseen_outcomes"], c.unseen)
			result.expect("impossible", result.function(c.key)["impossible_outcomes"], `[]`)
		})
	}
	responder := `App\Responder::claimResponse`
	for name, claim := range map[string]string{
		"a method tag":                          claimSsoHandoff,
		"a vague method tag":                    strings.Replace(claimSsoHandoff, "@method static SsoHandoffStatus run", "@method static mixed run", 1),
		"a declared run() of another enum type": claimSsoHandoffDeclared,
	} {
		t.Run(name, func(t *testing.T) {
			directory, reportPath := typedProject(t,
				gateSource{"app/ClaimSsoHandoff.php", claim, ""},
				gateSource{"app/Responder.php", respondsWithClaim, matchOutcomes(responder, 9, 3)},
				gateSource{"app/SsoHandoffStatus.php", ssoStatus, ""},
			)
			result := gateResult(t, runGate(t, directory, reportPath, "--files", "app/Responder.php", "--format", "json"))
			result.expect("PHP does not check what __callStatic returns against a tag", result.function(responder)["unseen_outcomes"], `[{"id":"o4","kind":"MatchNoArm","line":9,"span":null}]`)
		})
	}
}

const cleanType = `<?php

namespace App;

enum CleanType: string
{
    case ADMIN = 'admin';
    case NORMAL = 'normal';
}
`

const userQueries = `<?php

namespace App;

final class UserQueries
{
    public function isSsoUser(?bool $isSsoUser): string
    {
        return match ($isSsoUser) {
            null => 'all',
            true => 'sso',
            false => 'local',
        };
    }

    public function ofCleanType(?CleanType $cleanType): string
    {
        return match ($cleanType) {
            null => 'all',
            CleanType::ADMIN => 'admins',
            CleanType::NORMAL => 'normal',
        };
    }
}
`

func TestGateProvesANullableBoolOrEnumMatchWithAnArmForEveryValueExhaustive(t *testing.T) {
	functions := matchOutcomes(`App\UserQueries::isSsoUser`, 9, 3) + "," + matchOutcomes(`App\UserQueries::ofCleanType`, 18, 3)
	directory, reportPath := typedProject(t, gateSource{"app/CleanType.php", cleanType, ""}, gateSource{"app/UserQueries.php", userQueries, functions})
	got := runGate(t, directory, reportPath, "--files", "app/UserQueries.php", "--format", "json")
	expectCode(t, got, 0)
	result := gateResult(t, got)
	for key, typed := range map[string]string{`App\UserQueries::isSsoUser`: "bool|null", `App\UserQueries::ofCleanType`: `App\CleanType|null`} {
		result.expect(key, result.function(key)["unseen_outcomes"], `[]`)
		if got := impossibleType(t, result, key); got != typed {
			t.Errorf("%s: proven by %s, want %s", key, got, typed)
		}
	}
}

const pickerSource = `<?php

namespace App;

final class Picker
{
    public function pick(CleanType $type, ?CleanType $maybe): string
    {
        if ($type instanceof CleanType) {
            $type = $type ?? CleanType::ADMIN;
        }

        return ($maybe ?? $type)->value;
    }
}
`

const pickerFunctions = `"App\\Picker::pick":{"span":null,"outcomes":[{"id":"o1","site":2,"kind":"IfTrue","line":9,"span":null,"hits":[0]},{"id":"o2","site":2,"kind":"IfFalse","line":9,"span":null,"hits":[]},{"id":"o3","site":4,"kind":"CoalesceValue","line":10,"span":null,"hits":[0]},{"id":"o4","site":4,"kind":"CoalesceFallback","line":10,"span":null,"hits":[]},{"id":"o5","site":6,"kind":"CoalesceValue","line":13,"span":null,"hits":[0]},{"id":"o6","site":6,"kind":"CoalesceFallback","line":13,"span":null,"hits":[]}],"loops":[]}`

func TestGateDoesNotCountAnIfOrCoalesceSideTheNarrowedTypeRulesOut(t *testing.T) {
	directory, reportPath := typedProject(t, gateSource{"app/CleanType.php", cleanType, ""}, gateSource{"app/Picker.php", pickerSource, pickerFunctions})
	result := gateResult(t, runGate(t, directory, reportPath, "--files", "app/Picker.php", "--format", "json"))
	pick := result.function(`App\Picker::pick`)
	result.expect("`$maybe` is nullable, so its fallback still counts", pick["unseen_outcomes"], `[{"id":"o6","kind":"CoalesceFallback","line":13,"span":null}]`)
	result.expect("`$type` is always a CleanType", pick["impossible_outcomes"], `[{"id":"o2","kind":"IfFalse","line":9,"span":null,"by":"type","type":"true","is":"truthy"},{"id":"o4","kind":"CoalesceFallback","line":10,"span":null,"by":"type","type":"App\\CleanType","is":"non_null"}]`)
	result.expect("findings", result.value["findings"], `1`)
	expectText(t, runGate(t, directory, reportPath, "--files", "app/Picker.php").stdout,
		"    outcome o4 CoalesceFallback at line 10 cannot be taken: its operand has type App\\CleanType, which is never null\n")
}

const tokensSource = `<?php

namespace App;

final class Tokens
{
    public function ensureTokensLeft(bool $left): void
    {
        if ($left) {
            return;
        }

        $this->throwUsedUp();
    }

    public function returning(): void
    {
        $this->log();
    }

    private function throwUsedUp(): never
    {
        throw new \RuntimeException('used up');
    }

    private function log(): void
    {
    }
}
`

func TestGateDoesNotCountTheClosingBraceAfterACallTypedNever(t *testing.T) {
	directory, reportPath := linesProject(t, "app/Tokens.php", tokensSource, `"9":[0],"10":[0],"13":[0],"14":[],"18":[0],"19":[]`, `"App\\Tokens::ensureTokensLeft":{"span":[7,5,14,6],"outcomes":[],"loops":[]},"App\\Tokens::returning":{"span":[16,5,19,6],"outcomes":[],"loops":[]}`)
	composerProject(t, directory)
	result := gateResult(t, runGate(t, directory, reportPath, "--files", "app/Tokens.php:13", "app/Tokens.php:18", "--format", "json"))
	ensure := result.function(`App\Tokens::ensureTokensLeft`)
	result.expect("control cannot reach the brace after a method declared never", ensure["uncovered_lines"], `[]`)
	result.expect("the line stays visible with the type that proves it", ensure["unreachable_lines"], `[{"line":14,"by":"type","type":"never"}]`)
	result.expect("the brace after a call that returns still counts", result.function(`App\Tokens::returning`)["uncovered_lines"], `[19]`)
	result.expect("findings", result.value["findings"], `1`)
	expectText(t, runGate(t, directory, reportPath, "--files", "app/Tokens.php:13").stdout, "    line 14 cannot run: the statement before it has type never\n")
}

const arrowSource = `<?php

namespace App;

final class Doubled
{
    public function of(array $numbers): array
    {
        return array_map(fn (int $number): ?int => $number * 2, $numbers);
    }
}
`

func TestGateCountsTheLastLineOfAnArrowFunctionThatHasNoClosingBrace(t *testing.T) {
	directory, reportPath := linesProject(t, "app/Doubled.php", arrowSource, `"9":[]`, `"{closure}@app/Doubled.php:9-9":{"span":[9,26,9,68],"outcomes":[],"loops":[]}`)
	composerProject(t, directory)
	result := gateResult(t, runGate(t, directory, reportPath, "--files", "app/Doubled.php:9", "--format", "json"))
	arrow := result.function(`{closure}@app/Doubled.php:9-9`)
	result.expect("the line of the arrow function counts", arrow["uncovered_lines"], `[9]`)
	result.expect("no brace makes the line unreachable", arrow["unreachable_lines"], `[]`)
}

const boardSource = `<?php

namespace App;

final readonly class Board
{
    public function __construct(public Suit $suit) {}

    public function hue(Board $board): string
    {
        return match ($board->suit) {
            Suit::Hearts => 'red',
            Suit::Spades => 'black',
        };
    }
}
`

const castMetric = `<?php

namespace App;

use App\Enums\Kind;
use App\Models\Metric;

final class Report
{
    public function hue(Metric $metric): string
    {
        return match ($metric->type) {
            Kind::One => 'red',
        };
    }

    public function hueOrNone(Metric $metric): string
    {
        return match ($metric->type) {
            null => 'none',
            Kind::One => 'red',
        };
    }
}
`

const castKind = `<?php

namespace App\Enums;

enum Kind: string
{
    case One = 'one';
}
`

const castModel = `<?php

namespace App\Models;

use App\Enums\Kind;
use Illuminate\Database\Eloquent\Model;

final class Metric extends Model
{
    protected $casts = [
        'type' => Kind::class,
    ];
}
`

func TestGateTypesAMatchSubjectReadFromAProperty(t *testing.T) {
	directory, reportPath := typedProject(t, gateSource{"app/Board.php", boardSource, matchOutcomes(`App\Board::hue`, 11, 2)}, gateSource{"app/Suit.php", suitSource, ""})
	got := runGate(t, directory, reportPath, "--files", "app/Board.php", "--format", "json")
	expectCode(t, got, 0)
	result := gateResult(t, got)
	result.expect("`match ($board->suit)` over every case", result.function(`App\Board::hue`)["impossible_outcomes"], `[{"id":"o3","kind":"MatchNoArm","line":11,"span":null,"by":"type","type":"App\\Suit","is":"exhaustive"}]`)
}

func castProject(t *testing.T, changed ...gateSource) gateJSON {
	t.Helper()
	functions := `"App\\Report::hue":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":12,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":"MatchNoArm","line":12,"span":null,"hits":[]}],"loops":[]},"App\\Report::hueOrNone":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":19,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":19,"span":null,"hits":[0]},{"id":"o3","site":3,"kind":"MatchNoArm","line":19,"span":null,"hits":[]}],"loops":[]}`
	directory, reportPath := sourcesProject(t, gateSource{"app/Enums/Kind.php", castKind, ""}, gateSource{"app/Models/Metric.php", castModel, ""}, gateSource{"app/Report.php", castMetric, functions})
	laravelProject(t, directory)
	for _, source := range changed {
		writeIn(t, directory, source.path, source.source)
	}
	return gateResult(t, runGate(t, directory, reportPath, "--files", "app/Report.php", "--format", "json"))
}

func TestGateCountsTheNoArmOutcomeOfAMatchOnACastThatMayReadNull(t *testing.T) {
	result := castProject(t)
	result.expect("the cast reads a null column as null, which no arm names", result.function(`App\Report::hue`)["unseen_outcomes"], `[{"id":"o2","kind":"MatchNoArm","line":12,"span":null}]`)
}

func TestGateTypesAMatchSubjectThroughAnEloquentCast(t *testing.T) {
	result := castProject(t)
	result.expect("findings", result.value["findings"], `1`)
	result.expect("`$metric->type` is typed through its cast", result.function(`App\Report::hueOrNone`)["impossible_outcomes"], `[{"id":"o3","kind":"MatchNoArm","line":19,"span":null,"by":"type","type":"App\\Enums\\Kind|null","is":"exhaustive"}]`)
}

const castTuning = `<?php

namespace App;

use App\Models\Metric;

final class Tuning
{
    public function tune(Metric $metric): void
    {
        %s
    }
}
`

const metricsMigration = `<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('metrics', function (Blueprint $table) {
            $table->id();
            $table->string('type');
        });
    }
};
`

const recastSubclass = `<?php

namespace App\Models;

final class Gauge extends Metric
{
    protected $casts = ['type' => 'string'];
}
`

func modelBody(replaced, replacement string) gateSource {
	return gateSource{path: "app/Models/Metric.php", source: strings.Replace(castModel, replaced, replacement, 1)}
}

func tuning(statement string) gateSource {
	return gateSource{path: "app/Tuning.php", source: fmt.Sprintf(castTuning, statement)}
}

func TestGateDoesNotTrustACastTheProjectCanReplace(t *testing.T) {
	const end = "    ];\n"
	for name, changed := range map[string][]gateSource{
		"mergeCasts":             {tuning(`$metric->mergeCasts(['type' => 'string']);`)},
		"mergeCasts as a string": {tuning(`call_user_func([$metric, 'mergeCasts'], ['type' => 'string']);`)},
		"withCasts":              {tuning(`Metric::query()->withCasts(['type' => 'string'])->get();`)},
		"static withCasts":       {tuning(`Metric::withCasts(['type' => 'string'])->get();`)},
		"an assigned $casts":     {modelBody(end, end+"\n    public function plain(): void\n    {\n        $this->casts = [];\n    }\n")},
		"an assigned cast":       {modelBody(end, end+"\n    public function plain(): void\n    {\n        $this->casts['type'] = 'string';\n    }\n")},
		"an unset cast":          {modelBody(end, end+"\n    public function plain(): void\n    {\n        unset($this->casts['type']);\n    }\n")},
		"a referenced $casts":    {modelBody(end, end+"\n    public function plain(): void\n    {\n        $casts = &$this->casts;\n        $casts = [];\n    }\n")},
		"a passed $casts":        {modelBody(end, end+"\n    public function plain(): void\n    {\n        array_pop($this->casts);\n    }\n")},
		"a legacy accessor":      {modelBody(end, end+"\n    public function getTypeAttribute($value)\n    {\n        return $value;\n    }\n")},
		"an accessor":            {modelBody(end, end+"\n    protected function type(): \\Illuminate\\Database\\Eloquent\\Casts\\Attribute\n    {\n        return \\Illuminate\\Database\\Eloquent\\Casts\\Attribute::make(get: fn ($value) => $value);\n    }\n")},
		"a declared property":    {modelBody(end, end+"\n    public $type;\n")},
		"an overridden reader":   {modelBody(end, end+"\n    public function getAttribute($key)\n    {\n        return 'one';\n    }\n")},
		"a subclass":             {modelBody("final class", "class"), {path: "app/Models/Gauge.php", source: recastSubclass}},
	} {
		t.Run(name, func(t *testing.T) {
			result := castProject(t, changed...)
			result.expect("the cast may be replaced", result.function(`App\Report::hueOrNone`)["unseen_outcomes"], `[{"id":"o3","kind":"MatchNoArm","line":19,"span":null}]`)
		})
	}
}

func TestGateCountsTheNoArmOutcomeOfAMatchOnACastOfARequiredColumn(t *testing.T) {
	result := castProject(t, gateSource{path: "database/migrations/2026_01_01_000000_create_metrics_table.php", source: metricsMigration})
	result.expect("an unsaved model reads null whatever the column requires", result.function(`App\Report::hue`)["unseen_outcomes"], `[{"id":"o2","kind":"MatchNoArm","line":12,"span":null}]`)
}

const enumParam = `<?php

namespace App;

use App\Enums\Target;

final class Report
{
    public function isOn(Target $target): bool
    {
        return match ($target) {
            Target::FILE => true,
            Target::FOLDER => false,
        };
    }
}
`

const paramTarget = `<?php

namespace App\Enums;

enum Target: string
{
    case FILE = 'file';
    case FOLDER = 'folder';
}
`

const namesake = `<?php

namespace App;

enum Collection: string
{
    case One = 'one';
    case Two = 'two';
}
`

const castCollection = `<?php

namespace App\Casts;

enum Collection: string
{
    case One = 'one';
}
`

const paletteSource = `<?php

namespace App;

use App\Casts\Collection;

final class Palette
{
    public function hue(Collection $collection): string
    {
        return match ($collection) {
            Collection::One => 'red',
        };
    }
}
`

func TestGateResolvesTheEnumOfAParameterByItsFullName(t *testing.T) {
	directory, reportPath := sourcesProject(t, gateSource{"app/Report.php", enumParam, matchOutcomes(`App\Report::isOn`, 11, 2)})
	laravelProject(t, directory)
	writeIn(t, directory, "app/Enums/Target.php", paramTarget)
	got := runGate(t, directory, reportPath, "--files", "app/Report.php", "--format", "json")
	expectCode(t, got, 0)
	if typed := impossibleType(t, gateResult(t, got), `App\Report::isOn`); typed != `App\Enums\Target` {
		t.Errorf("a file outside the report names the cases: proven by %s", typed)
	}

	hue := `App\Palette::hue`
	directory, reportPath = typedProject(t, gateSource{"app/Casts/Collection.php", castCollection, ""}, gateSource{"app/Collection.php", namesake, ""}, gateSource{"app/Palette.php", paletteSource, matchOutcomes(hue, 12, 1)})
	got = runGate(t, directory, reportPath, "--files", "app/Palette.php", "--format", "json")
	expectCode(t, got, 0)
	result := gateResult(t, got)
	result.expect("a same basename in another namespace does not answer for the class", result.function(hue)["impossible_outcomes"], `[{"id":"o2","kind":"MatchNoArm","line":12,"span":null,"by":"type","type":"App\\Casts\\Collection","is":"exhaustive"}]`)

	directory, reportPath = typedProject(t, gateSource{"app/Collection.php", strings.Replace(namesake, "    case Two = 'two';\n", "", 1), ""}, gateSource{"app/Palette.php", paletteSource, matchOutcomes(hue, 12, 1)})
	got = runGate(t, directory, reportPath, "--files", "app/Palette.php", "--format", "json")
	expectCode(t, got, 1)
	result = gateResult(t, got)
	result.expect("a file the class is not declared in does not prove the match exhaustive", result.function(hue)["unseen_outcomes"], `[{"id":"o2","kind":"MatchNoArm","line":12,"span":null}]`)
}

const kindsSuit = `<?php

namespace App\Kinds;

enum Suit: string
{
    case Hearts = 'h';
    case Spades = 's';
}
`

const cardsDeckReturnsSuit = `<?php

namespace App\Cards;

use App\Kinds\Suit as Kind;

final class Deck
{
    public static function pick(): Kind
    {
        throw new \LogicException('no card');
    }
}
`

const cardsTable = `<?php

namespace App\Cards;

use App\Kinds\Suit as Kind;

final class Table
{
    public function dealt(): string
    {
        return match (Deck::pick()) {
            Kind::Hearts => 'h',
            Kind::Spades => 's',
        };
    }
}
`

func TestGateTypesAClassTwoFilesDeclareTheSameWhicheverFileSortsFirst(t *testing.T) {
	stale := strings.Replace(cardsDeckReturnsSuit, `use App\Kinds\Suit as Kind;`, `use App\Decks\Pile as Kind;`, 1)
	dealt := `App\Cards\Table::dealt`
	for _, stalePath := range []string{"app/Alpha/Deck.php", "app/Zeta/Deck.php"} {
		t.Run(stalePath, func(t *testing.T) {
			directory, reportPath := typedProject(t,
				gateSource{stalePath, stale, ""},
				gateSource{"app/Cards/Deck.php", cardsDeckReturnsSuit, ""},
				gateSource{"app/Cards/Table.php", cardsTable, matchOutcomes(dealt, 11, 2)},
				gateSource{"app/Kinds/Suit.php", kindsSuit, ""},
			)
			result := gateResult(t, runGate(t, directory, reportPath, "--files", "app/Cards/Table.php", "--format", "json"))
			result.expect("verdict", result.value["verdict"], `"pass"`)
			result.expect("impossible", result.function(dealt)["impossible_outcomes"], `[{"id":"o3","kind":"MatchNoArm","line":11,"span":null,"by":"type","type":"App\\Kinds\\Suit","is":"exhaustive"}]`)
		})
	}
}

const multiCondition = `<?php

namespace App;

final class Offers
{
    public function hasPicksFor(int $type): bool
    {
        return match (true) {
            $type === 1,
            $type === 2,
            $type === 3,
            $type === 4 => true,
            default => false,
        };
    }
}
`

func TestGateTakesAnArmWhoseConditionsSpanLinesWhenAnyOfThemRan(t *testing.T) {
	arms := func(third string) string {
		return `"App\\Offers::hasPicksFor":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":10,"span":null,"hits":[]},{"id":"o2","site":6,"kind":{"MatchArm":0},"line":11,"span":null,"hits":[]},{"id":"o3","site":9,"kind":{"MatchArm":0},"line":12,"span":null,"hits":[` + third + `]},{"id":"o4","site":12,"kind":{"MatchArm":0},"line":13,"span":null,"hits":[]},{"id":"o5","site":13,"kind":{"MatchArm":1},"line":13,"span":null,"hits":[0]}],"loops":[]}`
	}
	for _, c := range []struct {
		hits   string
		code   int
		unseen string
	}{
		{hits: "0", unseen: `[]`},
		{hits: "", code: 1, unseen: `[{"id":"o1","kind":{"MatchArm":0},"line":10,"span":null}]`},
	} {
		directory, reportPath := sourcesProject(t, gateSource{"app/Offers.php", multiCondition, arms(c.hits)})
		got := runGate(t, directory, reportPath, "--files", "app/Offers.php", "--format", "json")
		expectCode(t, got, c.code)
		result := gateResult(t, got)
		result.expect("the arm is taken when one of its lines ran, and listed once otherwise", result.function(`App\Offers::hasPicksFor`)["unseen_outcomes"], c.unseen)
	}
}

func TestGateCountsTheNoArmOutcomeAgainOnceTheEnumGainsACase(t *testing.T) {
	grown := strings.Replace(suitSource, "    case Spades = 's';\n", "    case Spades = 's';\n    case Clubs = 'c';\n", 1)
	directory, reportPath := sourcesProject(t, gateSource{"app/Suit.php", grown, matchOutcomes(`App\Suit::label`, 13, 2)})
	got := runGate(t, directory, reportPath, "--files", "app/Suit.php:13", "--format", "json")
	expectCode(t, got, 1)
	result := gateResult(t, got)
	result.expect("Clubs reaches no arm", result.function(`App\Suit::label`)["unseen_outcomes"], `[{"id":"o3","kind":"MatchNoArm","line":13,"span":null}]`)
}

func removeIn(t *testing.T, directory, relative string) {
	t.Helper()
	if err := os.Remove(filepath.Join(directory, relative)); err != nil {
		t.Fatal(err)
	}
}

const parenthesizedSource = `<?php

namespace App;

final class Wrapped
{
    public function chosen(bool $flag): ?self
    {
        if ((($made = $this->made()))) {
            return $made;
        } elseif (( ($other = $this->made()) )) {
            return $other;
        }
        return null;
    }

    private function made(): self
    {
        return $this;
    }
}
`

func TestGateTypesAConditionInExtraParentheses(t *testing.T) {
	directory, reportPath := typedProject(t, gateSource{"app/Wrapped.php", parenthesizedSource, `"App\\Wrapped::chosen":{"span":null,"outcomes":[{"id":"o0","site":4,"kind":"IfTrue","line":9,"span":null,"hits":[0]},{"id":"o1","site":4,"kind":"IfFalse","line":9,"span":null,"hits":[]},{"id":"o2","site":10,"kind":"IfTrue","line":11,"span":null,"hits":[0]},{"id":"o3","site":10,"kind":"IfFalse","line":11,"span":null,"hits":[]}],"loops":[]}`})
	got := runGate(t, directory, reportPath, "--files", "app/Wrapped.php:7-15")
	expectCode(t, got, 0)
	expectText(t, got.stdout, "outcome o1 IfFalse at line 9 cannot be taken", "outcome o3 IfFalse at line 11 cannot be taken")
}
