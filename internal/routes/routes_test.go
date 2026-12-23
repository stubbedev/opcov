package routes_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	gateFixture  = "../../testdata/projects/gate"
	postPolicy   = `App\Policies\PostPolicy`
	reportPolicy = `App\Policies\ReportPolicy`
	audit        = `App\Auth\Audit`
	authorized   = `[
		{"domain": null, "method": "PUT", "uri": "posts/{post}", "name": null, "action": "App\\Http\\Controllers\\PostController@edit", "middleware": ["Illuminate\\Auth\\Middleware\\Authorize:update,post"]},
		{"domain": null, "method": "POST", "uri": "posts", "name": null, "action": "App\\Http\\Controllers\\PostController@store", "middleware": ["Illuminate\\Auth\\Middleware\\Authorize:create,App\\Models\\Post"]},
		{"domain": null, "method": "GET|HEAD", "uri": "reports", "name": null, "action": "Closure", "middleware": ["Illuminate\\Auth\\Middleware\\Authorize:export"]}
	]`
)

func gateTable(t *testing.T) routes.Table {
	t.Helper()
	project, err := index.Open(gateFixture)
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
	plugins := consumers.Runtime(x)
	declared, err := routes.Parse(gateFixture, []byte(authorized))
	if err != nil {
		t.Fatal(err)
	}
	searcher := consumers.New(x, plugins)
	if err := searcher.Route(declared); err != nil {
		t.Fatal(err)
	}
	return searcher.Routes()
}

func TestTheRouteTableEntersWhatTheAuthorizeMiddlewareChecks(t *testing.T) {
	table := gateTable(t)
	for _, tc := range []struct {
		name   string
		class  string
		method string
		want   []string
	}{
		{"the post parameter binds the action's Post $post, whose policy has update", postPolicy, "update", []string{"PUT posts/{post} ability update"}},
		{"a fully qualified model names the policy directly", postPolicy, "create", []string{"POST posts ability create"}},
		{"the policy's before runs ahead of each policy method", postPolicy, "before", []string{"POST posts ability create", "PUT posts/{post} ability update"}},
		{"an ability without a model runs its Gate::define callback", reportPolicy, "export", []string{"GET|HEAD reports ability export"}},
		{"every check runs the gate's before callbacks", audit, "inspect", []string{"GET|HEAD reports ability export", "POST posts ability create", "PUT posts/{post} ability update"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, entry := range table.Entering(target.Target{Kind: target.Method, Class: tc.class, Member: tc.method}) {
				got = append(got, fmt.Sprintf("%s %s", entry.Route, entry.Runs))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

const testingEdges = "../../testdata/projects/testing_edges"

func declaredRoute(d routes.Declared) string {
	var line strings.Builder
	line.WriteString(d.Route.String())
	if d.Route.Name != nil {
		line.WriteString(" as " + *d.Route.Name)
	}
	if d.Action != nil {
		line.WriteString(" runs " + d.Action.Class + "@" + d.Action.Method)
	}
	for _, m := range d.Middleware {
		line.WriteString(" through " + m.Class)
		for _, parameter := range m.Parameters {
			line.WriteString(":" + parameter)
		}
	}
	return line.String()
}

func declaredRoutes(t *testing.T, overlay map[string]index.Overlaid) []string {
	t.Helper()
	project, err := index.Open(testingEdges)
	if err != nil {
		t.Fatal(err)
	}
	if project, err = project.Overlaid(overlay); err != nil {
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
	plugins := consumers.Runtime(x)
	var got []string
	for _, d := range consumers.New(x, plugins).Routes().Declared() {
		got = append(got, declaredRoute(d))
	}
	return got
}

func TestTheRouteScriptsDeclareWhatLaravelRegisters(t *testing.T) {
	const (
		profile = `App\Http\Controllers\ProfileController`
		orders  = `App\Http\Controllers\OrderController`
		tracked = ` through App\Http\Middleware\Tracked`
		audited = tracked + ` through App\Http\Middleware\Audit`
	)
	want := []string{
		"GET|HEAD booted as booted runs " + profile + "@booted",
		"GET|HEAD up-check as up.check runs " + profile + "@check",
		`GET|HEAD admin/dashboard as admin.dashboard runs App\Http\Controllers\AdminController@dashboard` + tracked,
		`GET|HEAD admin/settings as admin.settings.index runs App\Http\Controllers\AdminController@settings` + tracked,
		`GET|HEAD api/orders as api.orders.index runs App\Http\Controllers\Api\OrderController@index`,
		`GET|HEAD back/users as back.users.index runs App\Http\Controllers\Back\UserController@index`,
		`GET|HEAD back/users/{users} as back.users.show runs App\Http\Controllers\Back\UserController@show`,
		"GET|HEAD provided as provided runs " + profile + "@provided",
		"GET|HEAD orders as orders.index runs " + orders + "@index" + audited,
		"GET|HEAD orders/create as orders.create runs " + orders + "@create" + audited,
		"POST orders as orders.store runs " + orders + "@store" + audited,
		"GET|HEAD orders/{orders} as orders.show runs " + orders + "@show" + audited,
		"GET|HEAD orders/{orders}/edit as orders.edit runs " + orders + "@edit" + audited,
		"PUT|PATCH orders/{orders} as orders.update runs " + orders + "@update" + audited,
		"DELETE orders/{orders} as orders.destroy runs " + orders + "@destroy" + audited,
		`GET|HEAD reports as reports runs App\Http\Controllers\ReportController@__invoke` + audited + ` through Illuminate\Auth\Middleware\Authenticate:web`,
		"GET|HEAD profile as profile.show runs " + profile + "@show" + tracked,
	}
	if got := declaredRoutes(t, nil); !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

const (
	kernelBootstrap = `<?php

use Illuminate\Foundation\Application;

return Application::configure(basePath: dirname(__DIR__))
    ->withRouting(
        web: __DIR__ . '/../routes/web.php',
    )
    ->create();
`
	frameworkKernel = `<?php

namespace Illuminate\Foundation\Http;

class Kernel
{
    protected $middlewareGroups = [];

    protected $middlewareAliases = [];
}
`
	appKernel = `<?php

namespace App\Http;

use App\Http\Middleware\Audit;
use App\Http\Middleware\Tracked;
use Illuminate\Foundation\Http\Kernel as HttpKernel;

class Kernel extends HttpKernel
{
    protected $middlewareGroups = [
        'web' => [Tracked::class],
        'reporting' => ['audited'],
    ];

    protected $middlewareAliases = [
        'audited' => Audit::class,
    ];
}
`
)

func TestALegacyKernelNamesTheMiddlewareAliasesAndGroups(t *testing.T) {
	got := declaredRoutes(t, map[string]index.Overlaid{
		"bootstrap/app.php": index.Contents([]byte(kernelBootstrap)),
		"vendor/laravel/framework/src/Illuminate/Foundation/Http/Kernel.php": index.Contents([]byte(frameworkKernel)),
		"app/Http/Kernel.php": index.Contents([]byte(appKernel)),
	})
	want := `GET|HEAD reports as reports runs App\Http\Controllers\ReportController@__invoke through App\Http\Middleware\Tracked through App\Http\Middleware\Audit`
	if !slices.Contains(got, want) {
		t.Errorf("got:\n%s\nwant a line:\n%s", strings.Join(got, "\n"), want)
	}
}

func TestARequestPathKeepsOnlyThePathOfTheURL(t *testing.T) {
	text, hole := routes.Text, routes.Hole
	cases := []struct {
		name   string
		pieces []routes.Piece
		want   []routes.Piece
	}{
		{"slashes", []routes.Piece{text("/orders/")}, []routes.Piece{text("orders")}},
		{"query", []routes.Piece{text("/orders?force=1")}, []routes.Piece{text("orders")}},
		{"fragment after a hole", []routes.Piece{text("/orders/"), hole, text("#top")}, []routes.Piece{text("orders/"), hole}},
		{"absolute", []routes.Piece{text("http://localhost/orders/5")}, []routes.Piece{text("orders/5")}},
		{"host from a hole", []routes.Piece{text("https://"), hole, text("/orders")}, []routes.Piece{hole, text("orders")}},
		{"joined", []routes.Piece{text("/orders/"), text("5"), hole, hole}, []routes.Piece{text("orders/5"), hole}},
		{"root", []routes.Piece{text("/")}, nil},
	}
	for _, c := range cases {
		if got := routes.Normalized(c.pieces); !slices.Equal(got, c.want) {
			t.Errorf("%s: Normalized(%v) = %v, want %v", c.name, c.pieces, got, c.want)
		}
	}
}

func TestRunsNamesWhatARouteRuns(t *testing.T) {
	for _, tc := range []struct {
		runs routes.Runs
		want string
	}{
		{routes.Runs{Kind: routes.RunsAction}, "action"},
		{routes.Runs{Kind: routes.RunsController}, "controller constructor"},
		{routes.Runs{Kind: routes.RunsMiddleware}, "middleware"},
		{routes.Runs{Kind: routes.RunsMiddleware, Parameters: []string{"web", "api"}}, "middleware with web,api"},
		{routes.Runs{Kind: routes.RunsAbility, Ability: "update"}, "ability update"},
	} {
		if got := tc.runs.String(); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
