package graph_test

import (
	"fmt"
	"maps"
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
)

var entryFiles = map[string]string{
	"composer.json": "{\n    \"autoload\": {\"psr-4\": {\"App\\\\\": \"app/\"}},\n    \"autoload-dev\": {\"psr-4\": {\"Tests\\\\\": \"tests/\"}}\n}\n",
	"vendor/phpunit/phpunit/src/Framework/TestCase.php":        "<?php\n\nnamespace PHPUnit\\Framework;\n\nabstract class TestCase\n{\n}\n",
	"vendor/phpunit/phpunit/src/Framework/Attributes/Test.php": "<?php\n\nnamespace PHPUnit\\Framework\\Attributes;\n\n#[\\Attribute]\nfinal class Test\n{\n}\n",
	"vendor/pestphp/pest/src/Functions.php":                    "<?php\n\nfunction it(string $description, ?\\Closure $closure = null): void\n{\n}\n\nfunction test(string $description, ?\\Closure $closure = null): void\n{\n}\n",
	"vendor/composer/autoload_psr4.php":                        "<?php\n\n$vendorDir = dirname(__DIR__);\n$baseDir = dirname($vendorDir);\n\nreturn array(\n    'Illuminate\\\\' => array($vendorDir . '/laravel/framework/src/Illuminate'),\n    'PHPUnit\\\\' => array($vendorDir . '/phpunit/phpunit/src'),\n    'App\\\\' => array($baseDir . '/app'),\n    'Tests\\\\' => array($baseDir . '/tests'),\n);\n",
	"vendor/composer/autoload_files.php":                       "<?php\n\n$vendorDir = dirname(__DIR__);\n$baseDir = dirname($vendorDir);\n\nreturn array(\n    'helpers' => $vendorDir . '/laravel/framework/src/Illuminate/helpers.php',\n    'pest' => $vendorDir . '/pestphp/pest/src/Functions.php',\n);\n",
	"app/Http/Controllers/BaseController.php":                  "<?php\n\nnamespace App\\Http\\Controllers;\n\nclass BaseController\n{\n    public function show(): string\n    {\n        return 'base';\n    }\n}\n",
	"app/Http/Controllers/PingController.php":                  "<?php\n\nnamespace App\\Http\\Controllers;\n\nfinal class PingController extends BaseController\n{\n}\n",
	"app/Http/Controllers/Invoked.php":                         "<?php\n\nnamespace App\\Http\\Controllers;\n\nfinal class Invoked\n{\n    public function __invoke(): string\n    {\n        return 'invoked';\n    }\n}\n",
	"tests/Unit/AbstractCase.php":                              "<?php\n\nnamespace Tests\\Unit;\n\nuse PHPUnit\\Framework\\TestCase;\n\nabstract class AbstractCase extends TestCase\n{\n    public function testShared(): void\n    {\n    }\n}\n",
	"tests/Unit/FirstTest.php":                                 "<?php\n\nnamespace Tests\\Unit;\n\nuse PHPUnit\\Framework\\Attributes\\Test;\n\nfinal class FirstTest extends AbstractCase\n{\n    #[Test]\n    public function pings(): void\n    {\n    }\n\n    public function helper(): void\n    {\n    }\n}\n",
	"tests/Unit/SecondTest.php":                                "<?php\n\nnamespace Tests\\Unit;\n\nfinal class SecondTest extends AbstractCase\n{\n    public function testShared(): void\n    {\n    }\n}\n",
	"tests/Pest/PingPest.php":                                  "<?php\n\nuse App\\Http\\Controllers\\Invoked;\n\nit('pings', function (): void {\n    (new Invoked())();\n    (new Invoked())->__invoke();\n});\n",
}

const entryRouteTable = `[
    {"domain": null, "method": "GET|HEAD", "uri": "ping", "name": "ping.show", "action": "App\\Http\\Controllers\\PingController@show", "middleware": []},
    {"domain": null, "method": "POST", "uri": "invoked", "name": null, "action": "App\\Http\\Controllers\\Invoked", "middleware": []},
    {"domain": null, "method": "DELETE", "uri": "gone", "name": null, "action": "App\\Http\\Controllers\\PingController@gone", "middleware": []},
    {"domain": null, "method": "GET|HEAD", "uri": "up", "name": null, "action": "Closure", "middleware": []},
    {"domain": null, "method": "POST", "uri": "login", "name": null, "action": "Laravel\\Fortify\\Http\\Controllers\\AuthenticatedSessionController@store", "middleware": []},
    {"domain": null, "method": "GET|HEAD", "uri": "deleted", "name": null, "action": "App\\Http\\Controllers\\DeletedController@index", "middleware": []}
]`

func fixtureCopy(t *testing.T, written map[string]string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(projectFixture)); err != nil {
		t.Fatal(err)
	}
	for path, contents := range written {
		target := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func developed(t *testing.T, root string, listed *routes.Routes, changed []changes.File) graph.Revision {
	t.Helper()
	p, err := index.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	x, err := index.Build(p.WithDevelopment())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = x.Close() })
	searcher := consumers.New(x, consumers.Runtime(x))
	if listed != nil {
		if err := searcher.Route(*listed); err != nil {
			t.Fatal(err)
		}
	}
	return graph.Revision{Index: x, Searcher: searcher, Changes: changed}
}

func TestEachNodeListsTheWaysTheFrameworkAndTheTestRunnersEnterIt(t *testing.T) {
	root := fixtureCopy(t, entryFiles)
	var changed []changes.File
	for _, path := range []string{
		"app/Http/Controllers/BaseController.php", "app/Http/Controllers/Invoked.php", "app/Jobs/SendDigest.php", "app/Console/Reindex.php",
		"app/Listeners/CommentSubscriber.php", "app/Observers/PostObserver.php", "tests/Unit/AbstractCase.php", "tests/Unit/FirstTest.php", "tests/Unit/SecondTest.php",
	} {
		changed = append(changed, whole(path))
	}
	listed, err := routes.Parse("routes.json", []byte(entryRouteTable))
	if err != nil {
		t.Fatal(err)
	}
	head := developed(t, root, &listed, changed)
	walked, err := graph.Walk(developed(t, root, &listed, changed), head, head.Searcher.Routes(), nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range walked.Nodes {
		if len(n.Entries) > 0 {
			got = append(got, n.ID.String()+" "+encoded(t, n.Entries))
		}
	}
	modelHook := func(model string) string {
		return `{"kind":"model_hook","model":"App\\Models\\` + model + `","instance":["push","save","saveOrFail"],"query":["create","createMany","createOrFirst","firstOrCreate","forceCreate","save","saveMany","updateOrCreate"]}`
	}
	want := []string{
		`method App\Console\Reindex::handle [{"kind":"command","name":"app:reindex"}]`,
		`method App\Http\Controllers\BaseController::show [{"kind":"route","methods":["GET","HEAD"],"uri":"ping","name":"ping.show","domain":null,"as":"action"}]`,
		`method App\Http\Controllers\Invoked::__invoke [{"kind":"route","methods":["POST"],"uri":"invoked","name":null,"domain":null,"as":"action"}]`,
		`method App\Jobs\SendDigest::failed [{"kind":"job"}]`,
		`method App\Jobs\SendDigest::handle [{"kind":"job"}]`,
		`method App\Listeners\CommentSubscriber::onCreated [{"kind":"listener","events":["App\\Events\\CommentCreated"]},` + modelHook("Comment") + `]`,
		`method App\Observers\PostObserver::created [` + modelHook("Post") + `]`,
		`method Tests\Unit\AbstractCase::testShared [{"kind":"phpunit_test","classes":["Tests\\Unit\\FirstTest"]}]`,
		`method Tests\Unit\FirstTest::pings [{"kind":"phpunit_test","classes":["Tests\\Unit\\FirstTest"]}]`,
		`method Tests\Unit\SecondTest::testShared [{"kind":"phpunit_test","classes":["Tests\\Unit\\SecondTest"]}]`,
		`script tests/Pest/PingPest.php [{"kind":"pest_test"}]`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("a route lands on the method that runs it, inherited or invoked; SecondTest overrides testShared, so only FirstTest runs AbstractCase's; helper is no test; the closure route has no method:\ngot  %q\nwant %q", got, want)
	}
	broken := `[{"route":{"methods":["DELETE"],"uri":"gone","name":null,"domain":null},"as":"action","method":"App\\Http\\Controllers\\PingController@gone"},` +
		`{"route":{"methods":["GET","HEAD"],"uri":"deleted","name":null,"domain":null},"as":"action","method":"App\\Http\\Controllers\\DeletedController@index"}]`
	if got := encoded(t, walked.Risks.BrokenRoutes); got != broken {
		t.Errorf("PingController has no gone method and the autoload maps put the missing DeletedController in app/; the Fortify controller is vendor code the index never read, so nothing says it is gone:\ngot  %s\nwant %s", got, broken)
	}
	var rendered strings.Builder
	if err := walked.RenderMarkdown(&rendered, nil); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"- DELETE `gone` → `App\\Http\\Controllers\\PingController@gone` (action)",
		"- route GET, HEAD `ping` (action) at `method App\\Http\\Controllers\\BaseController::show` (depth 0)",
		"- command `app:reindex` at `method App\\Console\\Reindex::handle` (depth 0)",
		"- queued job at `method App\\Jobs\\SendDigest::handle` (depth 0)",
		"- listener of `App\\Events\\CommentCreated` at `method App\\Listeners\\CommentSubscriber::onCreated` (depth 0)",
		"- model hook of `App\\Models\\Post` at `method App\\Observers\\PostObserver::created` (depth 0)",
		"- PHPUnit test in `Tests\\Unit\\FirstTest` at `method Tests\\Unit\\AbstractCase::testShared` (depth 0)",
		"- Pest test file at `script tests/Pest/PingPest.php` (depth 1)",
	} {
		if !strings.Contains(rendered.String(), line+"\n") {
			t.Errorf("the markdown names each entry point and broken route:\n%s\nnot in\n%s", line, rendered.String())
		}
	}
}

const (
	scriptsFixture       = "../../crates/opcov-php/tests/fixtures/scripts"
	registrationsFixture = "../../crates/opcov-php/tests/fixtures/registrations"
	packagesFixture      = "../../crates/opcov-php/tests/fixtures/packages"
	providersFixture     = "../../crates/opcov-php/tests/fixtures/providers"
	viewsFixture         = "../../crates/opcov-php/tests/fixtures/views"
)

func walkedFixture(t *testing.T, fixture string, overlay map[string]index.Overlaid, edited ...string) graph.Graph {
	t.Helper()
	p, err := index.Open(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if p, err = p.Overlaid(overlay); err != nil {
		t.Fatal(err)
	}
	x, err := index.Build(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = x.Close() })
	var changed []changes.File
	for _, path := range edited {
		changed = append(changed, whole(path))
	}
	r := graph.Revision{Index: x, Searcher: consumers.New(x, consumers.Runtime(x)), Changes: changed}
	walked, err := graph.Walk(r, r, routes.Table{}, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	return walked
}

func TestAChangedTemplateIsANodeCoveringItsWholeFile(t *testing.T) {
	const post = "resources/views/partials/post.blade.php"
	var got []string
	for _, n := range walkedFixture(t, viewsFixture, nil, post).Nodes {
		got = append(got, fmt.Sprintf("%d %s %s:%d-%d", n.Depth, n.ID, n.Head.Path, n.Head.First, n.Head.Last))
	}
	want := []string{
		"0 view partials.post " + post + ":1-2",
		"1 view profile resources/views/profile.blade.php:1-14",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func rootEntries(t *testing.T, fixture string, overlay map[string]index.Overlaid, edited ...string) map[string]string {
	t.Helper()
	found := map[string]string{}
	for _, n := range walkedFixture(t, fixture, overlay, edited...).Nodes {
		if n.Depth == 0 {
			found[n.ID.String()] = encoded(t, n.Entries)
		}
	}
	return found
}

func everyRequest(middleware string) string {
	return `[{"kind":"every_request","middleware":"` + strings.ReplaceAll(middleware, `\`, `\\`) + `"}]`
}

func TestGlobalMiddlewareEntersEveryRequestAndGroupMiddlewareDoesNot(t *testing.T) {
	var paths []string
	for _, name := range []string{"Measure", "Prefixed", "Trim", "Removed", "WebOnly", "Maybe"} {
		paths = append(paths, "app/Http/Middleware/"+name+".php")
	}
	measure := everyRequest(`App\Http\Middleware\Measure`)
	want := map[string]string{
		`method App\Http\Middleware\Maybe::handle`:        `[{"kind":"every_request","middleware":"App\\Http\\Middleware\\Maybe","resolution":"by_name"}]`,
		`method App\Http\Middleware\Measure::__construct`: measure,
		`method App\Http\Middleware\Measure::handle`:      measure,
		`method App\Http\Middleware\Measure::terminate`:   measure,
		`method App\Http\Middleware\Prefixed::handle`:     everyRequest(`App\Http\Middleware\Prefixed`),
		`method App\Http\Middleware\Removed::handle`:      `[]`,
		`method App\Http\Middleware\Trim::handle`:         everyRequest(`App\Http\Middleware\Trim`),
		`method App\Http\Middleware\WebOnly::handle`:      `[]`,
	}
	if got := rootEntries(t, scriptsFixture, nil, paths...); !maps.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestAKernelListsTheGlobalMiddlewareWhenTheApplicationDoesNot(t *testing.T) {
	overlay := map[string]index.Overlaid{
		"bootstrap/app.php": index.Contents([]byte("<?php\n\nreturn Illuminate\\Foundation\\Application::configure(basePath: dirname(__DIR__))->create();\n")),
		"app/Http/Kernel.php": index.Contents([]byte("<?php\n\nnamespace App\\Http;\n\nuse App\\Http\\Middleware\\KernelOnly;\n\n" +
			"final class Kernel extends \\Illuminate\\Foundation\\Http\\Kernel\n{\n    protected $middleware = [KernelOnly::class];\n}\n")),
	}
	found := rootEntries(t, scriptsFixture, overlay, "app/Http/Middleware/KernelOnly.php", "app/Http/Middleware/Measure.php")
	if got, want := found[`method App\Http\Middleware\KernelOnly::handle`], everyRequest(`App\Http\Middleware\KernelOnly`); got != want {
		t.Errorf("KernelOnly: got %s, want %s", got, want)
	}
	if got := found[`method App\Http\Middleware\Measure::handle`]; got != `[]` {
		t.Errorf("Measure: got %s, want []", got)
	}
}

func TestARegisteredProviderEntersThroughRegisterAndBoot(t *testing.T) {
	found := rootEntries(t, registrationsFixture, nil,
		"app/Providers/AppServiceProvider.php", "app/Providers/LazyProvider.php", "app/Providers/UnlistedProvider.php")
	app := func(phase string) string {
		return `{"kind":"provider","provider":"App\\Providers\\AppServiceProvider","phase":"` + phase + `"}`
	}
	want := map[string]string{
		`method App\Providers\AppServiceProvider::register`: app("register"),
		`method App\Providers\AppServiceProvider::boot`:     app("boot"),
		`method App\Providers\AppServiceProvider::warm`:     app("boot"),
		`method App\Providers\LazyProvider::register`: `{"kind":"provider","provider":"App\\Providers\\LazyProvider","phase":"register",` +
			`"load":{"deferred":{"services":["App\\Services\\Lazy"],"events":["App\\Events\\CachesWarmed"]}}}`,
	}
	for member, entry := range want {
		if !strings.Contains(found[member], entry) {
			t.Errorf("%s: got %s, want it to hold %s", member, found[member], entry)
		}
	}
	for member, entries := range found {
		if strings.Contains(member, "UnlistedProvider") && entries != `[]` {
			t.Errorf("UnlistedProvider is never registered, yet %s has %s", member, entries)
		}
	}
}

func TestAConditionallyRegisteredProviderSaysSo(t *testing.T) {
	found := rootEntries(t, providersFixture, nil, "app/Providers/LocalMailProvider.php", "app/Providers/ChildProvider.php", "app/Providers/ReplacedProvider.php")
	entry := func(provider, registered string) string {
		return `[{"kind":"provider","provider":"App\\Providers\\` + provider + `","phase":"register"` + registered + `}]`
	}
	want := map[string]string{
		`method App\Providers\LocalMailProvider::register`: entry("LocalMailProvider", `,"registered":"conditionally"`),
		`method App\Providers\ChildProvider::register`:     entry("ChildProvider", ""),
		`method App\Providers\ReplacedProvider::register`:  `[]`,
	}
	for member, entries := range want {
		if found[member] != entries {
			t.Errorf("%s: got %s, want %s", member, found[member], entries)
		}
	}
}

func nodesEntered(t *testing.T, g graph.Graph) []string {
	t.Helper()
	var entered []string
	for _, n := range g.Nodes {
		if len(n.Entries) > 0 {
			entered = append(entered, n.ID.String()+" "+encoded(t, n.Entries))
		}
	}
	return entered
}

func TestEachRegistrationIsAnEntryPoint(t *testing.T) {
	got := nodesEntered(t, walkedFixture(t, registrationsFixture, nil,
		"app/Providers/AppServiceProvider.php", "app/Providers/LazyProvider.php", "app/Providers/UnlistedProvider.php", "app/Exceptions/Handler.php",
		"app/Support/StrMixin.php", "app/Logging/Tapper.php", "app/Listeners/WarmCaches.php", "app/Support/QuotaPage.php"))
	want := []string{
		`method App\Exceptions\Handler::register [{"kind":"exception_handler","handles":"reported","exceptions":["App\\Exceptions\\PaymentFailed"]}]`,
		`method App\Listeners\WarmCaches::handle [{"kind":"listener","events":["Laravel\\Octane\\Events\\WorkerStarting"]}]`,
		`method App\Logging\Tapper::__invoke [{"kind":"configured","key":"logging.channels.daily.tap"}]`,
		`method App\Providers\AppServiceProvider::boot [{"kind":"provider","provider":"App\\Providers\\AppServiceProvider","phase":"boot"},{"kind":"macro","classes":["Carbon\\Traits\\Macro"],"name":"quarterName"},{"kind":"macro","classes":["Illuminate\\Database\\Eloquent\\Builder"],"name":"whereActive"},{"kind":"macro","classes":["Illuminate\\Database\\Query\\Builder"],"name":"explainPlan"},{"kind":"macro","classes":["Illuminate\\Http\\Request"],"name":"tenant"},{"kind":"macro","classes":["Illuminate\\Support\\Collection"],"name":"evens"},{"kind":"macro","classes":["Illuminate\\Support\\Str"],"name":"handleize"},{"kind":"driver","manager":"Illuminate\\Auth\\AuthManager","driver":"ldap"},{"kind":"driver","manager":"Illuminate\\Auth\\AuthManager","driver":"token"},{"kind":"driver","manager":"Illuminate\\Cache\\CacheManager","driver":"mongo"},{"kind":"driver","manager":"Illuminate\\Filesystem\\FilesystemManager","driver":"dropbox"},{"kind":"driver","manager":"Illuminate\\Log\\LogManager","driver":"graylog"}]`,
		`method App\Providers\AppServiceProvider::register [{"kind":"provider","provider":"App\\Providers\\AppServiceProvider","phase":"register"}]`,
		`method App\Providers\AppServiceProvider::warm [{"kind":"provider","provider":"App\\Providers\\AppServiceProvider","phase":"boot"}]`,
		`method App\Providers\LazyProvider::register [{"kind":"provider","provider":"App\\Providers\\LazyProvider","phase":"register","load":{"deferred":{"services":["App\\Services\\Lazy"],"events":["App\\Events\\CachesWarmed"]}}}]`,
		`method App\Support\StrMixin::slugish [{"kind":"macro","classes":["Illuminate\\Support\\Str"],"name":"slugish"}]`,
		`script bootstrap/app.php [{"kind":"exception_handler","handles":"rendered","exceptions":["App\\Exceptions\\QuotaExceeded"]}]`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestARegisteredMCPServerEntersTheGraph(t *testing.T) {
	const handle = `method App\Mcp\Tools\CurrentWeather::handle`
	walked := walkedFixture(t, packagesFixture, nil, "app/Mcp/Tools/CurrentWeather.php")
	entries := nodesEntered(t, walked)
	want := handle + ` [{"kind":"mcp_server","transport":"web","handle":"/mcp/weather","server":"App\\Mcp\\Servers\\WeatherServer"},` +
		`{"kind":"mcp_server","transport":"local","handle":"weather","server":"App\\Mcp\\Servers\\WeatherServer"}]`
	if !slices.Contains(entries, want) {
		t.Errorf("got\n%s\nwant it to hold\n%s", strings.Join(entries, "\n"), want)
	}
	var rendered strings.Builder
	if err := walked.RenderMarkdown(&rendered, nil); err != nil {
		t.Fatal(err)
	}
	for _, described := range []string{
		"MCP web server `/mcp/weather` (`App\\Mcp\\Servers\\WeatherServer`)",
		"MCP local server `weather` (`App\\Mcp\\Servers\\WeatherServer`)",
	} {
		if !strings.Contains(rendered.String(), described) {
			t.Errorf("%s is not in\n%s", described, rendered.String())
		}
	}
}

const registeringProvider = "app/Providers/PoolProvider.php"

func registeringBoot(body string) map[string]index.Overlaid {
	return map[string]index.Overlaid{registeringProvider: index.Contents([]byte("<?php\n\nnamespace App\\Providers;\n\nuse App\\Exceptions\\QuotaExceeded;\nuse App\\Support\\ReportManager;\n" +
		"use Illuminate\\Foundation\\Configuration\\Exceptions;\nuse Illuminate\\Support\\Facades\\Auth;\nuse Illuminate\\Support\\Facades\\Cache;\nuse Illuminate\\Support\\Str;\n\n" +
		"class PoolProvider extends \\Illuminate\\Support\\ServiceProvider\n{\n    public function boot(mixed $unknown, Exceptions $exceptions): void\n    {\n        " + body +
		"\n    }\n\n    public function quota(QuotaExceeded $exceeded)\n    {\n    }\n\n    public static function build(): mixed\n    {\n    }\n}\n"))}
}

func TestARegistrationReachesWhateverItsCallbackRuns(t *testing.T) {
	const (
		boot   = `method App\Providers\PoolProvider::boot`
		quota  = `method App\Providers\PoolProvider::quota`
		build  = `method App\Providers\PoolProvider::build`
		phased = `{"kind":"provider","provider":"App\\Providers\\PoolProvider","phase":"boot"}`
	)
	driver := func(manager, name, resolution string) string {
		return `{"kind":"driver","manager":"Illuminate\\` + manager + `","driver":` + name + resolution + `}`
	}
	byName := `,"resolution":"by_name"`
	quotaRendered := `{"kind":"exception_handler","handles":"rendered","exceptions":["App\\Exceptions\\QuotaExceeded"]}`
	cases := map[string]struct{ body, member, want string }{
		"a callable array":                {`Cache::extend('a', [$this, 'build']);`, build, driver(`Cache\\CacheManager`, `"a"`, "")},
		"a static callable string":        {`Cache::extend('a', 'App\Providers\PoolProvider::build');`, build, driver(`Cache\\CacheManager`, `"a"`, "")},
		"a first-class callable":          {`Cache::extend('a', $this->build(...));`, build, driver(`Cache\\CacheManager`, `"a"`, "")},
		"a container key helper":          {`app('cache')->extend('a', fn () => null);`, boot, phased + "," + driver(`Cache\\CacheManager`, `"a"`, "")},
		"a custom manager":                {`$this->app->make(ReportManager::class)->extend('a', fn () => null);`, boot, phased + "," + driver(`Support\\Manager`, `"a"`, "")},
		"a name the configuration knows":  {`Cache::extend(config('cache.default'), fn () => null);`, boot, phased + "," + driver(`Cache\\CacheManager`, `null`, "")},
		"a name the environment decides":  {`Cache::extend(config('logging.default'), fn () => null);`, boot, phased + "," + driver(`Cache\\CacheManager`, `null`, byName)},
		"a user provider of no auth":      {`Cache::provider('a', fn () => null);`, boot, phased},
		"a macro on an unknown receiver":  {`$unknown->macro('a', fn () => null);`, boot, phased + `,{"kind":"macro","classes":[],"name":"a"` + byName + `}`},
		"an exception callback method":    {`$exceptions->render([$this, 'quota']);`, quota, quotaRendered},
		"an exception callback reference": {`$exceptions->render($this->quota(...));`, quota, quotaRendered},
		"an untyped exception callback":   {`$exceptions->report(fn ($exception) => null);`, boot, phased + `,{"kind":"exception_handler","handles":"reported","exceptions":[]` + byName + `}`},
		"a callback for any exception":    {`$exceptions->respond(fn ($response) => null);`, boot, phased + `,{"kind":"exception_handler","handles":"rendered","exceptions":[]}`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := rootEntries(t, registrationsFixture, registeringBoot(c.body), registeringProvider)[c.member]
			if want := "[" + c.want + "]"; got != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
		})
	}
}

func TestARegistrationOnAnUntypedReceiverIsReported(t *testing.T) {
	const suffix = " on a receiver opcov cannot type, so the code it registers has no consumers"
	want := map[string]string{
		`$unknown->extend('a', fn () => null);`: `App\Providers\PoolProvider::boot registers a driver` + suffix,
		`Str::mixin($unknown);`:                 `App\Providers\PoolProvider::boot registers a mixin` + suffix,
	}
	for body, message := range want {
		untyped := walkedFixture(t, registrationsFixture, registeringBoot(body), registeringProvider).Untyped.Head
		if !slices.Contains(untyped, consumers.Untyped{Path: registeringProvider, Error: message}) {
			t.Errorf("%s: got %v, want %s", body, untyped, message)
		}
	}
}
