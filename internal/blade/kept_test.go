package blade_test

import (
	"reflect"
	"testing"

	"github.com/stubbedev/opcov/internal/blade"
)

type project struct {
	classes map[string][]string
	files   map[string]bool
}

func (p project) Class(name string) (blade.ClassShape, bool) {
	parameters, ok := p.classes[name]
	return blade.ClassShape{Parameters: parameters}, ok
}

func (p project) Entry(path string) (blade.Entry, bool) { return blade.File, p.files[path] }

func (project) Contents(string) (string, bool) { return "", false }

func TestAKeptTemplateIsUsedOnlyWhileItsInputsStayTheSame(t *testing.T) {
	const (
		path     = "/app/resources/views/page.blade.php"
		template = "<x-alert :kind=\"$kind\" other=\"1\" />\n@shout($name)\n"
		alert    = `App\View\Components\Alert`
	)
	environment := func(shout string) *blade.Environment {
		e := &blade.Environment{BasePath: "/app", Views: blade.NewViews([]string{"/app/resources/views"}), Components: blade.NewComponents(`App\`)}
		e.Directives.Directive("shout", blade.TemplateHandler{blade.TextPiece(shout), blade.ExpressionPiece{}})
		return e
	}
	compile := func(kept []byte, e *blade.Environment, source, path string, p project) (*blade.Compiled, blade.Kept, string) {
		t.Helper()
		keeper, err := blade.NewKeeper(e)
		if err != nil {
			t.Fatal(err)
		}
		compiled, stored, err := keeper.Compile(kept, source, path, p)
		if err != nil {
			return compiled, stored, err.Error()
		}
		return compiled, stored, ""
	}
	first := project{classes: map[string][]string{alert: {"kind"}}}
	_, kept, failure := compile(nil, environment("shout"), template, path, first)
	if failure != "" || !kept.Fresh {
		t.Fatalf("the first compilation: fresh %v, failure %q", kept.Fresh, failure)
	}
	for name, c := range map[string]struct {
		environment *blade.Environment
		template    string
		path        string
		project     project
		fresh       bool
	}{
		"nothing":               {environment("shout"), template, path, first, false},
		"another class appears": {environment("shout"), template, path, project{classes: map[string][]string{alert: {"kind"}, `App\Other`: nil}}, false},
		"the text":              {environment("shout"), template + "more", path, first, true},
		"the path":              {environment("shout"), template, "/app/resources/views/other.blade.php", first, true},
		"a directive":           {environment("whisper"), template, path, first, true},
		"a constructor":         {environment("shout"), template, path, project{classes: map[string][]string{alert: {"kind", "other"}}}, true},
		"a view in its place":   {environment("shout"), template, path, project{files: map[string]bool{"/app/resources/views/components/alert.blade.php": true}}, true},
		"the component is gone": {environment("shout"), template, path, project{}, true},
	} {
		t.Run(name, func(t *testing.T) {
			got, stored, gotFailure := compile(kept.Stored, c.environment, c.template, c.path, c.project)
			want, alone, wantFailure := compile(nil, c.environment, c.template, c.path, c.project)
			if stored.Fresh != c.fresh {
				t.Errorf("compiled again: %v, want %v", stored.Fresh, c.fresh)
			}
			if !reflect.DeepEqual(got, want) || gotFailure != wantFailure {
				t.Errorf("got %+v (%s), want %+v (%s)", got, gotFailure, want, wantFailure)
			}
			again, _, againFailure := compile(alone.Stored, c.environment, c.template, c.path, c.project)
			if !reflect.DeepEqual(again, want) || againFailure != wantFailure {
				t.Errorf("kept it is %+v (%s), want %+v (%s)", again, againFailure, want, wantFailure)
			}
		})
	}
}
