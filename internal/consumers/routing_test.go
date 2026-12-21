package consumers_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
)

const listedSettings = `[{"domain": null, "method": "GET|HEAD", "uri": "orders/create", "name": null, "action": "App\\Http\\Controllers\\AdminController@settings", "middleware": []}]`

func TestListedRoutesReplaceTheRouteScriptsInTheSearch(t *testing.T) {
	project, err := index.Open(fixtures + "/testing_edges")
	if err != nil {
		t.Fatal(err)
	}
	s := searcher(t, project.WithDevelopment())
	request, err := target.DecodeRequest([]byte(`{"targets": ["method App\\Http\\Controllers\\AdminController::settings"], "within": ["tests/Feature/OrderTest.php"]}`))
	if err != nil {
		t.Fatal(err)
	}
	listed, err := routes.Parse("routes.json", []byte(listedSettings))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		listed *routes.Routes
		want   []string
	}{
		{"the scripts", nil, []string{"64 typed", "74 by_name"}},
		{"the listed routes", &listed, []string{"47 typed", "74 by_name"}},
	} {
		if tc.listed != nil {
			if err := s.Route(*tc.listed); err != nil {
				t.Fatal(err)
			}
		}
		var got []string
		for _, use := range s.Uses(request).Uses {
			got = append(got, fmt.Sprintf("%d %s", use.Line, use.Resolution))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
