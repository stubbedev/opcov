package routes_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	gateFixture  = "../../crates/opcov-php/tests/fixtures/gate"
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
	x, err := index.Build(project)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	})
	plugins, err := consumers.Runtime(x)
	if err != nil {
		t.Fatal(err)
	}
	declared, err := routes.Parse(gateFixture, []byte(authorized))
	if err != nil {
		t.Fatal(err)
	}
	table, err := routes.NewTable(declared, x.Hierarchy(), project, consumers.New(x, plugins).Gate())
	if err != nil {
		t.Fatal(err)
	}
	return table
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
