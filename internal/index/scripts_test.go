package index_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/phpkit/composer"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	scriptsName = "scripts"
	webRoutes   = "routes/web.php"
	apiRoutes   = "routes/api.php"
	queueConfig = "<?php\n\nreturn [];\n"
)

var loadedScripts = []string{
	"bootstrap/app.php",
	"bootstrap/providers.php",
	"config/app.php",
	"config/logging.php",
	"config/services/ledger.php",
	"database/migrations/2024_01_01_000000_create_orders.php",
	"modules/billing/late.php",
	"modules/billing/migrations/2024_02_01_000000_create_invoices.php",
	"modules/billing/registered.php",
	"modules/billing/routes.php",
	"modules/billing/schema/2024_03_01_000000_create_payments.php",
	"modules/forwarding/booted.php",
	"routes/all/deep/five.php",
	"routes/api.php",
	"routes/channels.php",
	"routes/console.php",
	"routes/extra.php",
	"routes/found/four.php",
	"routes/helped.php",
	"routes/inherited.php",
	"routes/instance.php",
	"routes/listed/one.php",
	"routes/listed/two.php",
	"routes/modules/alpha.php",
	"routes/modules/beta.php",
	"routes/required.php",
	"routes/scanned/three.php",
	"routes/then.php",
	"routes/web.php",
	"routes/web/nested.php",
	"vendor/acme/package/routes/acme.php",
}

var noEnvironment = composer.Environ(nil)

func scriptsProject(t *testing.T, contents map[string]*string) *index.Project {
	t.Helper()
	p := open(t, filepath.Join(fixtures, scriptsName)).WithEnv(noEnvironment)
	overlaid := map[string]index.Overlaid{}
	for path, given := range contents {
		overlaid[path] = index.Absent()
		if given != nil {
			overlaid[path] = index.Contents([]byte(*given))
		}
	}
	return overlay(t, p, overlaid)
}

func fixtureText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtures, scriptsName, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func edited(t *testing.T, path string, replacements ...string) *string {
	t.Helper()
	text := strings.NewReplacer(replacements...).Replace(fixtureText(t, path))
	return &text
}

func loadedBy(t *testing.T, p *index.Project) ([]string, *index.Index) {
	t.Helper()
	x, err := index.Build(p, index.NewScans(nil))
	if err != nil {
		t.Fatalf(errBuild, p.Root(), err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	})
	var found []string
	for _, source := range x.Sources() {
		if _, template := x.Views().Template(source.Path); !template && !p.Covers(source.Abs) {
			found = append(found, source.Path)
		}
	}
	return found, x
}

func unevaluated(path string, line int) scripts.Unfollowed {
	return scripts.Unfollowed{Path: path, Line: line, Cause: scripts.UnevaluatedLoad}
}

func TestTheScriptsAreTheFilesTheApplicationLoadsAndNoOthers(t *testing.T) {
	found, x := loadedBy(t, scriptsProject(t, nil))
	if !slices.Equal(found, loadedScripts) {
		t.Errorf("scripts = %q, want %q", found, loadedScripts)
	}
	want := []scripts.Unfollowed{unevaluated(apiRoutes, 8), unevaluated(webRoutes, 19)}
	if got := x.Unfollowed(); !slices.Equal(got, want) {
		t.Errorf("Unfollowed() = %+v, want %+v", got, want)
	}
}

func TestAFileNamedByAMethodParameterIsFoundFromEachCall(t *testing.T) {
	helped := `\App\Support\Routes::register(__DIR__ . '/helped.php');`
	inherited := `\App\Support\AdminRoutes::register(__DIR__ . '/inherited.php');`
	found, x := loadedBy(t, scriptsProject(t, map[string]*string{webRoutes: edited(t, webRoutes, helped, "")}))
	if slices.Contains(found, "routes/helped.php") {
		t.Errorf("without the call, nothing loads the helped routes: %q", found)
	}
	if !slices.Contains(x.Unfollowed(), unevaluated(apiRoutes, 8)) {
		t.Errorf("a call whose argument opcov cannot evaluate is reported where it calls: %+v", x.Unfollowed())
	}
	_, uncalled := loadedBy(t, scriptsProject(t, map[string]*string{
		webRoutes: edited(t, webRoutes, helped, "", inherited, ""),
		apiRoutes: edited(t, apiRoutes, `\App\Support\Routes::register($elsewhere);`, ""),
	}))
	if !slices.Contains(uncalled.Unfollowed(), unevaluated("app/Support/Routes.php", 11)) {
		t.Errorf("a parameter no call fills is reported where it loads: %+v", uncalled.Unfollowed())
	}
}

func TestTheApplicationBasePathFollowsAppBasePath(t *testing.T) {
	bootstrap := edited(t, scripts.BootstrapScript, "configure(basePath: dirname(__DIR__))", "configure(basePath: $_ENV['APP_BASE_PATH'] ?? dirname(__DIR__))")
	p := scriptsProject(t, map[string]*string{scripts.BootstrapScript: bootstrap, "alternate/config/queue.php": new(queueConfig)})
	alternate := filepath.Join(p.Root(), "alternate")
	found, _ := loadedBy(t, p.WithEnv(composer.Environ([]string{"APP_BASE_PATH=" + alternate})))
	if !slices.Contains(found, "alternate/config/queue.php") || slices.Contains(found, "config/app.php") {
		t.Errorf("the config directory follows the environment's base path: %q", found)
	}
	_, defaulted := loadedBy(t, scriptsProject(t, map[string]*string{scripts.BootstrapScript: bootstrap}))
	for _, u := range defaulted.Unfollowed() {
		if u.Path == scripts.BootstrapScript {
			t.Errorf("without the variable, the fallback applies: %+v", u)
		}
	}
	_, unset := loadedBy(t, scriptsProject(t, map[string]*string{
		scripts.BootstrapScript: edited(t, scripts.BootstrapScript, "configure(basePath: dirname(__DIR__))", "configure(basePath: $_ENV['APP_BASE_PATH'])"),
	}))
	want := scripts.Unfollowed{Path: scripts.BootstrapScript, Line: 16, Cause: scripts.UnevaluatedApplicationPath}
	if !slices.Contains(unset.Unfollowed(), want) {
		t.Errorf("the unevaluated base path is reported: %+v", unset.Unfollowed())
	}
}

func TestTheConfiguredPathsMoveTheConfigAndProviderScripts(t *testing.T) {
	bootstrap := edited(t, scripts.BootstrapScript,
		"->withExceptions(", "->withProviders([], withBootstrapProviders: false)\n    ->withExceptions(",
		"    ->create();", "    ->create()\n    ->useConfigPath(base_path('settings'));")
	found, _ := loadedBy(t, scriptsProject(t, map[string]*string{scripts.BootstrapScript: bootstrap, "settings/queue.php": new(queueConfig)}))
	if !slices.Contains(found, "settings/queue.php") {
		t.Errorf("the configured config path is indexed: %q", found)
	}
	for _, script := range found {
		if strings.HasPrefix(script, "config/") || strings.HasSuffix(script, "providers.php") {
			t.Errorf("neither the default config path nor the disabled provider list is indexed: %q", found)
		}
	}
}

func TestTheScriptsAreFoundThroughTheOverlay(t *testing.T) {
	found, _ := loadedBy(t, scriptsProject(t, map[string]*string{
		webRoutes:                  edited(t, webRoutes, "require __DIR__ . '/web/nested.php';", "require __DIR__ . '/legacy.php';"),
		"routes/legacy.php":        new("<?php\n\nApp\\Services\\Ledger::record('legacy');\n"),
		"routes/modules/gamma.php": new("<?php\n"),
		"routes/modules/beta.php":  nil,
	}))
	for _, expected := range []string{"routes/legacy.php", "routes/modules/gamma.php"} {
		if !slices.Contains(found, expected) {
			t.Errorf("%s is loaded: %q", expected, found)
		}
	}
	for _, absent := range []string{"routes/web/nested.php", "routes/modules/beta.php"} {
		if slices.Contains(found, absent) {
			t.Errorf("%s is not loaded: %q", absent, found)
		}
	}
}
