package gate

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	cliDocs     = "../../docs/cli.md"
	textOpening = "Text output:\n\n```\n"
	jsonOpening = "JSON output (one line):\n\n```json\n"
	blockEnd    = "```"
)

func documented(t *testing.T, opening string) string {
	t.Helper()
	docs, err := os.ReadFile(cliDocs)
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(docs), opening)
	if !found {
		t.Fatalf("docs/cli.md has no %q block", opening)
	}
	block, _, _ := strings.Cut(rest, blockEnd)
	return block
}

func line(t *testing.T, number uint32) cfg.Line {
	t.Helper()
	l, valid := cfg.NewLine(number)
	if !valid {
		t.Fatalf("line %d", number)
	}
	return l
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func documentedResult(t *testing.T) Result {
	t.Helper()
	iterated := `list<App\Row>`
	l1 := LoopFinding{ID: 1, Kind: cfg.Foreach, Line: line(t, 13)}
	return Result{
		Files: []FileResult{{
			Path: must(report.NewSourcePath("app/Foo.php")),
			Functions: []FunctionResult{{
				Key:            must(cfg.ParseFunctionKey(`App\Foo::bar`)),
				Span:           syntax.Span{Start: syntax.Position{Line: line(t, 7), Column: 5}, End: syntax.Position{Line: line(t, 27), Column: 6}},
				InReport:       true,
				UnseenOutcomes: []OutcomeFinding{{ID: 6, Kind: kind.LoopSkip, Line: line(t, 13)}},
				ImpossibleOutcomes: []ImpossibleOutcome{
					{Outcome: OutcomeFinding{ID: 7, Kind: kind.IfFalse, Line: line(t, 15)}, Because: MarkedImpossible{Reason: "every caller passes a flag"}},
					{Outcome: OutcomeFinding{ID: 9, Kind: kind.MatchNoArm, Line: line(t, 21)}, Because: TypeProof{Type: `enum(App\Suit)`, Is: Exhaustive}},
				},
				LoopsNeverZero:  []NeverZero{{Loop: l1, Iterates: &iterated}},
				LoopsNonEmpty:   []NonEmptyLoop{{Loop: LoopFinding{ID: 2, Kind: cfg.Foreach, Line: line(t, 18)}, Because: MarkedNonEmpty{Reason: "rows come from a fixed table"}}},
				LoopsNeverTwice: []LoopFinding{l1},
				StrayMarkers:    []MarkerFinding{{Line: line(t, 25), Problem: "no loop starts on this line"}},
				Lines:           []LineTests{{Line: line(t, 9), Tests: []string{`T\A::one`, `T\B::two`}}},
			}},
		}},
		Unloaded:   []UnloadedFile{{Path: must(report.NewSourcePath("app/New.php")), Parts: &ChangedParts{Lines: []uint32{3, 4, 5}, RemovedBefore: []uint32{9}}}},
		Unmeasured: []Unmeasured{{Path: "README.md", Reason: notPHP}},
	}
}

func TestTheDocumentedOutputsAreTheGateOutputs(t *testing.T) {
	result := documentedResult(t)
	var text bytes.Buffer
	if err := RenderText(&text, &result); err != nil {
		t.Fatal(err)
	}
	if want := documented(t, textOpening); text.String() != want {
		t.Errorf("text:\n%s\nwant:\n%s", text.String(), want)
	}
	var written bytes.Buffer
	if err := RenderJSON(&written, &result); err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(written.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(documented(t, jsonOpening)), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("json:\n%s\nwant every field docs/cli.md shows, spelled and nested as the gate writes it", written.String())
	}
}
