package consumers_test

import (
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

func TestABaseSharingTheHeadsInferenceAnswersLikeOneThatInfersAlone(t *testing.T) {
	const (
		source = "app/Shared/Source.php"
		child  = "app/Shared/ChildSource.php"
	)
	class := func(header, body string) index.Overlaid {
		return index.Contents([]byte("<?php\n\nnamespace App\\Shared;\n\nclass " + header + "\n{\n" + body + "}\n"))
	}
	fetches := "    public function fetch(): int\n    {\n        return 1;\n    }\n"
	makes := func(returned, class string) string {
		return "    public function make()" + returned + "\n    {\n        return new " + class + "();\n    }\n"
	}
	shared := map[string]index.Overlaid{
		"app/Shared/Repo.php":      class("Repo", fetches),
		"app/Shared/OtherRepo.php": class("OtherRepo", fetches),
		source:                     class("Source", makes("", "Repo")),
		"app/Shared/Relay.php":     class("Relay", "    public function pass(Source $source)\n    {\n        return $source->make();\n    }\n"),
		"app/Shared/Caller.php":    class("Caller", "    public function run(Relay $relay, Source $source): int\n    {\n        return $relay->pass($source)->fetch();\n    }\n"),
	}
	var request target.Request
	for _, written := range []string{`method App\Shared\Repo::fetch`, `method App\Shared\OtherRepo::fetch`} {
		parsed, err := target.Parse(written)
		if err != nil {
			t.Fatal(err)
		}
		request.Targets = append(request.Targets, parsed)
	}
	for name, head := range map[string]map[string]index.Overlaid{
		"another body":                          {source: class("Source", makes("", "OtherRepo"))},
		"an override declaring its return type": {child: class("ChildSource extends Source", makes(": OtherRepo", "OtherRepo"))},
		"an override declaring none":            {child: class("ChildSource extends Source", makes("", "OtherRepo"))},
	} {
		for warmth, warm := range map[string]bool{"cold": false, "warm": true} {
			t.Run(name+" "+warmth, func(t *testing.T) {
				project := func(changed map[string]index.Overlaid) *index.Project {
					opened, err := index.Open(filepath.Join(fixtures, "project"))
					if err != nil {
						t.Fatal(err)
					}
					overlay := maps.Clone(shared)
					maps.Copy(overlay, changed)
					if opened, err = opened.Overlaid(overlay); err != nil {
						t.Fatal(err)
					}
					return opened
				}
				donor, base := searcher(t, project(head)), searcher(t, project(nil))
				if warm {
					donor.Warm()
				}
				base.ShareUnaffected(donor, slices.Collect(maps.Keys(head)))
				got, want := base.Uses(request).Uses, searcher(t, project(nil)).Uses(request).Uses
				if !reflect.DeepEqual(got, want) {
					t.Errorf("sharing with the head the base finds\n%v\nalone\n%v", got, want)
				}
			})
		}
	}
}
