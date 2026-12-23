package routes_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/graph"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	routesFixture  = "../../testdata/projects/routes"
	listedRoutes   = "routes.json"
	controllers    = `method App\Http\Controllers\`
	middlewareRuns = `method App\Http\Middleware\`
)

func routesSearcher(t *testing.T) (*index.Index, *consumers.Searcher) {
	t.Helper()
	project, err := index.Open(routesFixture)
	if err != nil {
		t.Fatal(err)
	}
	x, err := index.Build(project, index.NewScans(nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	})
	return x, consumers.New(x, consumers.Runtime(x))
}

func listedSearcher(t *testing.T) (*index.Index, *consumers.Searcher) {
	t.Helper()
	x, searcher := routesSearcher(t)
	path := filepath.Join(routesFixture, listedRoutes)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := routes.Parse(path, data)
	if err != nil {
		t.Fatal(err)
	}
	if err := searcher.Route(listed); err != nil {
		t.Fatal(err)
	}
	return x, searcher
}

func TestEachListedRouteReachesItsActionItsControllersConstructorAndItsMiddleware(t *testing.T) {
	_, searcher := listedSearcher(t)
	const (
		get  = "GET|HEAD posts/{post}"
		put  = "PUT posts/{post}"
		feed = "GET|HEAD feed"
	)
	authenticated := []string{get + " middleware", put + " middleware with sanctum"}
	for _, c := range []struct {
		target string
		want   []string
	}{
		{controllers + "PostController::show", []string{get + " action"}},
		{controllers + "PostController::update", []string{put + " action"}},
		{controllers + "BaseController::__construct", []string{get + " controller constructor", put + " controller constructor"}},
		{controllers + "Feed::__invoke", []string{feed + " action"}},
		{middlewareRuns + "Authenticate::__construct", authenticated},
		{middlewareRuns + "Authenticate::handle", authenticated},
		{middlewareRuns + "Authenticate::terminate", authenticated},
		{middlewareRuns + "Measures::handle", []string{get + " middleware", "GET|HEAD up middleware"}},
		{middlewareRuns + "Timing::handle", nil},
		{middlewareRuns + "Locale::__invoke", []string{feed + " middleware"}},
		{middlewareRuns + "Hollow::handle", nil},
		{`method Illuminate\Auth\Middleware\Authorize::handle`, nil},
	} {
		t.Run(c.target, func(t *testing.T) {
			member, err := target.Parse(c.target)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, entry := range searcher.Routes().Entering(member) {
				got = append(got, fmt.Sprintf("%s %s", entry.Route, entry.Runs))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestAGraphNamesTheRoutesThatEnterAChangeAndThoseThatCannotRun(t *testing.T) {
	x, searcher := listedSearcher(t)
	side := graph.Revision{Index: x, Searcher: searcher, Changes: []changes.File{
		{Path: "app/Services/Audit.php", Whole: true}, {Path: "app/Http/Controllers/BaseController.php", Whole: true},
	}}
	walked, err := graph.Walk(side, side, searcher.Routes(), nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(walked)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Nodes []struct {
			ID      string `json:"id"`
			Entries []struct {
				Methods []string `json:"methods"`
				URI     string   `json:"uri"`
				As      string   `json:"as"`
			} `json:"entries"`
		} `json:"nodes"`
		Risks struct {
			Broken []struct {
				Route struct {
					URI string `json:"uri"`
				} `json:"route"`
				As     string `json:"as"`
				Method string `json:"method"`
			} `json:"broken_routes"`
		} `json:"risks"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	var entered, broken []string
	for _, n := range document.Nodes {
		ways := []string{n.ID}
		for _, entry := range n.Entries {
			ways = append(ways, fmt.Sprintf("%s %s as %s", entry.Methods[0], entry.URI, entry.As))
		}
		entered = append(entered, strings.Join(ways, " | "))
	}
	for _, b := range document.Risks.Broken {
		broken = append(broken, fmt.Sprintf("%s as %s runs %s", b.Route.URI, b.As, b.Method))
	}
	wantEntered := []string{
		controllers + "BaseController::__construct | GET posts/{post} as controller | PUT posts/{post} as controller",
		`method App\Services\Audit::record`,
		`property App\Http\Controllers\BaseController::audit`,
		controllers + "PostController::update | PUT posts/{post} as action",
		middlewareRuns + "Authenticate::terminate | GET posts/{post} as middleware | PUT posts/{post} as middleware",
	}
	if !slices.Equal(entered, wantEntered) {
		t.Errorf("entered\n%s\nwant\n%s", strings.Join(entered, "\n"), strings.Join(wantEntered, "\n"))
	}
	wantBroken := []string{
		`feed as middleware runs App\Http\Middleware\Hollow@handle`,
		`feed as middleware runs App\Http\Middleware\Missing@handle`,
	}
	if !slices.Equal(broken, wantBroken) {
		t.Errorf("broken %q, want %q", broken, wantBroken)
	}
}

func TestARouteTableOpcovCannotUseIsRefused(t *testing.T) {
	_, searcher := routesSearcher(t)
	for _, c := range []struct{ name, route, want string }{
		{"a middleware group left unexpanded", `"middleware": ["web", "App\\Http\\Middleware\\Authenticate"]`, `the route GET|HEAD up runs the middleware "web", which names no class`},
		{"no middleware", `"where": []`, "missing field `middleware`"},
	} {
		t.Run(c.name, func(t *testing.T) {
			listed, err := routes.Parse(listedRoutes, []byte(`[{"domain": null, "method": "GET|HEAD", "uri": "up", "name": null, "action": "Closure", `+c.route+`}]`))
			if err == nil {
				err = searcher.Route(listed)
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %v, want one saying %q", err, c.want)
			}
		})
	}
}
