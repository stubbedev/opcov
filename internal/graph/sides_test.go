package graph_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/changes"
)

const (
	republishPath  = "app/Actions/Republish.php"
	holderPath     = "app/Inferred/Holder.php"
	repoPath       = "app/Inferred/Repo.php"
	otherRepoPath  = "app/Inferred/OtherRepo.php"
	readerPath     = "app/Inferred/Reader.php"
	attributesPath = "app/Models/Usergroup.php"
	bootPath       = "app/Proof/boot.php"
	allowEntry     = "        'allow_ai_assistant' => false,\n"
	allowRead      = "return $this->attributes['allow_ai_assistant']"
	showRead       = "return $this->attributes['show_brand_section']"
	defaultsEnd    = "    ];"
	attributes     = ` -> property App\Models\Usergroup::attributes`
	allowReader    = `method App\Models\Usergroup::getAllowAiAssistantAttribute` + attributes
	showReader     = `method App\Models\Usergroup::getShowBrandSectionAttribute` + attributes
	bootSource     = "<?php\n\nuse App\\Proof\\Pinger;\n\n(new Pinger())->ping();\n\nfunction helper(): string\n{\n    return (new Pinger())->ping();\n}\n\n(new Pinger())->ping();\n"
	pingerSource   = "<?php\n\nnamespace App\\Proof;\n\nfinal class Pinger\n{\n    public function ping(): string\n    {\n        return 'ping';\n    }\n}\n"
	republished    = "<?php\n\nnamespace App\\Actions;\n\nclass Republish\n{\n    use Runs;\n\n    public function handle(): void\n    {\n    }\n}\n"
	readerSource   = "<?php\n\nnamespace App\\Inferred;\n\nfinal class Reader extends Holder\n{\n    public function read(): int\n    {\n        return $this->repo->fetch();\n    }\n}\n"
)

func holderOf(class string) string {
	return fmt.Sprintf("<?php\n\nnamespace App\\Inferred;\n\nclass Holder\n{\n    protected $repo;\n\n    public function setRepo(%s $repo): void\n    {\n        $this->repo = $repo;\n    }\n}\n", class)
}

func fetching(class string) string {
	return fmt.Sprintf("<?php\n\nnamespace App\\Inferred;\n\nclass %s\n{\n    public function fetch(): int\n    {\n        return 1;\n    }\n}\n", class)
}

func usergroup(extra string) string {
	return "<?php\n\nnamespace App\\Models;\n\nclass Usergroup\n{\n    protected $attributes = [\n        'show_brand_section' => false,\n" + extra + "    ];\n\n    public function getShowBrandSectionAttribute(): bool\n    {\n        return $this->attributes['show_brand_section'] ?? false;\n    }\n\n    public function getAllowAiAssistantAttribute(): bool\n    {\n        return $this->attributes['allow_ai_assistant'] ?? false;\n    }\n}\n"
}

func wholly(paths ...string) []changes.File {
	changed := make([]changes.File, len(paths))
	for i, path := range paths {
		changed[i] = whole(path)
	}
	return changed
}

func TestAnUnchangedFileResolvesItsUsesOnEachSide(t *testing.T) {
	narrow, wide := usergroup(""), usergroup(allowEntry)
	entry := []changes.File{parts(attributesPath, []changes.LineRange{line(wide, allowEntry)})}
	gap := []changes.File{parts(attributesPath, nil, lineOf(narrow, defaultsEnd))}
	made := wholly(makerPath, firstPath, secondPath)
	inferred := wholly(holderPath, repoPath, otherRepoPath)
	for _, c := range []struct {
		name   string
		sides  sides
		needle string
		want   []string
	}{
		{
			name: "the return type of a method it calls changed",
			sides: sides{
				head:        map[string]string{makerPath: maker("Second"), firstPath: runner("First"), secondPath: runner("Second"), chainPath: chainSource},
				base:        files{makerPath: new(maker("First"))},
				baseChanges: made, headChanges: made,
			},
			needle: `Chain::go -> method App\Sharing\`,
			want: []string{
				`no_longer_resolves method App\Sharing\Chain::go -> method App\Sharing\First::run | 9 | `,
				`kept method App\Sharing\Chain::go -> method App\Sharing\Maker::make | 9 | 9`,
				`now_resolves method App\Sharing\Chain::go -> method App\Sharing\Second::run |  | 9`,
			},
		},
		{
			name: "the type written to a property it reads changed",
			sides: sides{
				head:        map[string]string{repoPath: fetching("Repo"), otherRepoPath: fetching("OtherRepo"), holderPath: holderOf("OtherRepo"), readerPath: readerSource},
				base:        files{holderPath: new(holderOf("Repo"))},
				baseChanges: inferred, headChanges: inferred,
			},
			needle: "Reader::read -> method",
			want: []string{
				`now_resolves method App\Inferred\Reader::read -> method App\Inferred\OtherRepo::fetch |  | 9`,
				`no_longer_resolves method App\Inferred\Reader::read -> method App\Inferred\Repo::fetch | 9 | `,
			},
		},
		{
			name:   "the class that used its trait is deleted",
			sides:  sides{base: files{republishPath: new(republished)}, baseChanges: wholly(republishPath)},
			needle: ` -> method App\Actions\Republish::handle`,
			want:   []string{`no_longer_resolves method App\Actions\Republish::run -> method App\Actions\Republish::handle | 9 | `},
		},
		{
			name:   "a key is added to a default array",
			sides:  sides{head: map[string]string{attributesPath: wide}, base: files{attributesPath: new(narrow)}, baseChanges: gap, headChanges: entry},
			needle: attributes,
			want: []string{
				fmt.Sprintf("kept %s | %d | %d", allowReader, lineOf(narrow, allowRead), lineOf(wide, allowRead)),
				fmt.Sprintf("no_longer_resolves %s | %d | ", showReader, lineOf(narrow, showRead)),
			},
		},
		{
			name:   "a key is removed from a default array",
			sides:  sides{head: map[string]string{attributesPath: narrow}, base: files{attributesPath: new(wide)}, baseChanges: entry, headChanges: gap},
			needle: attributes,
			want: []string{
				fmt.Sprintf("kept %s | %d | %d", allowReader, lineOf(wide, allowRead), lineOf(narrow, allowRead)),
				fmt.Sprintf("now_resolves %s |  | %d", showReader, lineOf(narrow, showRead)),
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.sides.depth = 2
			var got []string
			for _, described := range described(c.sides.walk(t)) {
				if strings.Contains(described, c.needle) {
					got = append(got, described)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}

func TestAScriptCarriesTheChangedLinesOutsideItsFunctions(t *testing.T) {
	changed := wholly(bootPath, pinger)
	document := sides{head: map[string]string{pinger: pingerSource, bootPath: bootSource}, baseChanges: changed, headChanges: changed, depth: 2}.walk(t)
	for _, n := range list(document, "nodes") {
		if n["id"] != "script "+bootPath {
			continue
		}
		want := `{"ranges":[[1,6],[11,12]],"removed_before":[]}`
		if got := encoded(t, n["changed"].(map[string]any)["head"]); got != want {
			t.Errorf("changed lines %s, want %s", got, want)
		}
		return
	}
	t.Errorf("no node for %s", bootPath)
}
