package consumers_test

import (
	"encoding/json"
	"fmt"
	"testing"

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
