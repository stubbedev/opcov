package consumers_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	editCases     = "testdata/edits"
	editedSection = "edited"
	rebuildLine   = "rebuild: %s"
)

type editCase struct {
	Targets []string `json:"targets"`
	Edit    string   `json:"edit"`
}

func TestEdit(t *testing.T) {
	eachArchive(t, editCases, func(t *testing.T, a archive) []string {
		var c editCase
		if err := json.Unmarshal([]byte(a.header), &c); err != nil {
			t.Fatalf("edit: %v", err)
		}
		overlay := a.overlay()
		delete(overlay, editedSection)
		s := searcher(t, a.project(t, overlay))
		var request target.Request
		for _, written := range c.Targets {
			parsed, err := target.Parse(written)
			if err != nil {
				t.Fatalf("target %s: %v", written, err)
			}
			request.Targets = append(request.Targets, parsed)
		}
		s.Uses(request)
		rebuild, err := s.Edit(c.Edit, []byte(a.sections[editedSection]))
		if err != nil {
			t.Fatalf("edit %s: %v", c.Edit, err)
		}
		got := []string{fmt.Sprintf(rebuildLine, rebuild)}
		for _, use := range s.Uses(request).Uses {
			got = append(got, fmt.Sprintf(useLine, use.Path, use.Line, use.Target, use.Resolution))
		}
		return got
	})
}

func TestAnEditedBodyDecidesAgainWhatACallerNarrowed(t *testing.T) {
	const (
		contextPath = "app/Edited/Context.php"
		contextCode = "<?php\n\nnamespace App\\Edited;\n\nfinal class Context\n{\n    public ?Store $store = null;\n\n    public function save(): int\n    {\n        return $this->store->write();\n    }\n\n    public function size(): int\n    {\n        return 1;\n    }\n}\n"
		storeCode   = "<?php\n\nnamespace App\\Edited;\n\ninterface Store\n{\n    public function write(): int;\n}\n"
		cloudCode   = "<?php\n\nnamespace App\\Edited;\n\nfinal class CloudStore implements Store\n{\n    public function write(): int\n    {\n        return 1;\n    }\n}\n"
		callerCode  = "<?php\n\nnamespace App\\Edited;\n\nfinal class Caller\n{\n    public function run(Context $context): void\n    {\n        $context->store = new CloudStore();\n        $context->size();\n        $context->save();\n    }\n}\n"
		caller      = `method App\Edited\Caller::run`
	)
	project, err := index.Open(filepath.Join(fixtures, "project"))
	if err != nil {
		t.Fatal(err)
	}
	project, err = project.Overlaid(map[string]index.Overlaid{
		contextPath:                 index.Contents([]byte(contextCode)),
		"app/Edited/Store.php":      index.Contents([]byte(storeCode)),
		"app/Edited/CloudStore.php": index.Contents([]byte(cloudCode)),
		"app/Edited/FileStore.php":  index.Contents([]byte(strings.Replace(cloudCode, "CloudStore", "FileStore", 1))),
		"app/Edited/Caller.php":     index.Contents([]byte(callerCode)),
	})
	if err != nil {
		t.Fatal(err)
	}
	s := searcher(t, project)
	wanted, err := target.Parse(`method App\Edited\FileStore::write`)
	if err != nil {
		t.Fatal(err)
	}
	reached := func() bool {
		tree := s.Answer(consumers.Query{Request: target.Request{Targets: []target.Target{wanted}}, Depth: 2})
		return slices.ContainsFunc(tree.Consumers, func(c consumers.Consumer) bool { return c.Member == caller })
	}
	if reached() {
		t.Errorf("%s narrowed the store to CloudStore, but reaches %s", caller, wanted)
	}
	edited := strings.Replace(contextCode, "return 1;", "$this->store = new FileStore();\n\n        return 1;", 1)
	rebuild, err := s.Edit(contextPath, []byte(edited))
	if err != nil || rebuild != index.InPlace {
		t.Fatalf("edit %s: %v, %v", contextPath, rebuild, err)
	}
	if !reached() {
		t.Errorf("Context::size now sets a FileStore, but %s does not reach %s", caller, wanted)
	}
}

func TestAnEditedSetterDecidesAgainWhatItsCallersHold(t *testing.T) {
	const (
		contextPath = "app/Edited/Context.php"
		stores      = "$this->store = $store;"
	)
	context := func(body string) string {
		return "<?php\n\nnamespace App\\Edited;\n\nfinal class Context\n{\n    private CloudStore|FileStore|null $store = null;\n\n    public function set(CloudStore|FileStore $store): int\n    {\n        return $this->keep($store);\n    }\n\n" +
			"    private function keep(CloudStore|FileStore $store): int\n    {\n        " + body + "\n\n        return 1;\n    }\n\n    public function save(): int\n    {\n        return $this->store->write();\n    }\n}\n"
	}
	store := func(name string) index.Overlaid {
		return index.Contents([]byte("<?php\n\nnamespace App\\Edited;\n\nfinal class " + name + "\n{\n    public function write(): int\n    {\n        return 1;\n    }\n}\n"))
	}
	project, err := index.Open(filepath.Join(fixtures, "project"))
	if err != nil {
		t.Fatal(err)
	}
	project, err = project.Overlaid(map[string]index.Overlaid{
		contextPath: index.Contents([]byte(context("$store->write();"))), "app/Edited/CloudStore.php": store("CloudStore"), "app/Edited/FileStore.php": store("FileStore"),
		"app/Edited/Caller.php": index.Contents([]byte("<?php\n\nnamespace App\\Edited;\n\nfinal class Caller\n{\n    public function run(Context $context): void\n    {\n        $context->set(new CloudStore());\n        $context->save();\n    }\n}\n")),
	})
	if err != nil {
		t.Fatal(err)
	}
	s := searcher(t, project)
	wanted, err := target.Parse(`method App\Edited\FileStore::write`)
	if err != nil {
		t.Fatal(err)
	}
	saves := func() bool {
		tree := s.Answer(consumers.Query{Request: target.Request{Targets: []target.Target{wanted}}, Depth: 2})
		return slices.ContainsFunc(tree.Consumers, func(c consumers.Consumer) bool {
			return c.Member == `method App\Edited\Caller::run` && slices.Contains(c.Uses, `method App\Edited\Context::save`)
		})
	}
	if !saves() {
		t.Error("Context::set stores nothing, so Caller::run may save to a FileStore")
	}
	if rebuild, err := s.Edit(contextPath, []byte(context(stores))); err != nil || rebuild != index.InPlace {
		t.Fatalf("edit %s: %v, %v", contextPath, rebuild, err)
	}
	if saves() {
		t.Error("Context::set now stores the CloudStore it is given, but Caller::run still saves to a FileStore")
	}
}
