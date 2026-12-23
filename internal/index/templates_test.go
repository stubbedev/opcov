package index_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/views"
)

func builtFixture(t *testing.T, name string) *index.Index {
	t.Helper()
	x, err := index.Build(open(t, filepath.Join(fixtures, name)), index.NewScans(nil))
	if err != nil {
		t.Fatalf(errBuild, name, err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	})
	return x
}

func TestEveryTemplateUnderTheViewPathsIsIndexed(t *testing.T) {
	const templates = 26
	x := builtFixture(t, "views")
	if got := x.Views().Templates(); got != templates {
		t.Errorf("%d templates under resources/views, the shop and legacy namespaces and the runtime location, want %d", got, templates)
	}
	rejected := []views.Untyped{{
		Path:  "app/Providers/AppServiceProvider.php",
		Error: "Laravel rejects the Blade directive this file registers: the directive name [not-a-name] is not valid: directive names must only contain alphanumeric characters and underscores",
	}}
	if got := x.ViewsUntyped(); !slices.Equal(got, rejected) {
		t.Errorf("untyped %+v, want %+v", got, rejected)
	}
}

func TestTheViewDirectoriesAProviderLoadsAreExposed(t *testing.T) {
	x := builtFixture(t, "scripts")
	admin, err := filepath.Abs(filepath.Join(fixtures, "scripts", "resources", "views", "admin"))
	if err != nil {
		t.Fatal(err)
	}
	if got := x.Views().Directories(); !slices.Contains(got, admin) {
		t.Errorf("view directories %q, want %s among them", got, admin)
	}
}
