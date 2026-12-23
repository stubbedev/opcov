package index_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	providersName       = "providers"
	providersNamespace  = `App\Providers\`
	conditionalSuffix   = "?"
	gateProvider        = "app/Providers/GateProvider.php"
	cachedConfiguration = "<?php return array (\n  'app' => \n  array (\n    'providers' => \n    array (\n      0 => 'App\\\\Providers\\\\ConfiguredProvider',\n    ),\n  ),\n);\n"
	cachedPackages      = "<?php return array (\n  'shelved/kit' => \n  array (\n    'providers' => \n    array (\n      0 => 'Shelved\\\\Kit\\\\KitServiceProvider',\n    ),\n  ),\n);\n"
	ignoringPackages    = `{"autoload": {"psr-4": {"App\\\\": "app/"}}, "extra": {"laravel": {"dont-discover": ["*"]}}}`
	legacyBootstrap     = "<?php\n\n$app = new Illuminate\\Foundation\\Application(dirname(__DIR__));\n\nreturn $app;\n"
	unconditionalGate   = "<?php\n\nnamespace App\\Providers;\n\nuse Illuminate\\Support\\ServiceProvider;\n\nclass GateProvider extends ServiceProvider\n{\n    public function register(): void\n    {\n        $this->app->register(LocalMailProvider::class);\n    }\n}\n"
	returningGate       = "<?php\n\nnamespace App\\Providers;\n\nuse Illuminate\\Support\\ServiceProvider;\n\nclass GateProvider extends ServiceProvider\n{\n    public function register(): void\n    {\n        if ($this->app->environment('local')) {\n            return;\n        }\n        foreach ([LocalMailProvider::class] as $provider) {\n            $this->app->register($provider);\n        }\n    }\n}\n"
)

func providersOf(t *testing.T, contents map[string]index.Overlaid) *index.Index {
	t.Helper()
	x, err := index.Build(overlay(t, open(t, filepath.Join(fixtures, providersName)).WithEnv(noEnvironment), contents), index.NewScans(nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = x.Close() })
	return x
}

func registeredBy(x *index.Index) []string {
	var found []string
	for _, p := range x.Providers() {
		name := strings.TrimSuffix(strings.TrimPrefix(p.Class, providersNamespace), "Provider")
		if p.Registered == scripts.Conditionally {
			name += conditionalSuffix
		}
		found = append(found, name)
	}
	return found
}

func TestTheProvidersAreTheOnesLaravelRegisters(t *testing.T) {
	const (
		events    = `Illuminate\Events\EventService`
		cache     = `Illuminate\Cache\CacheService`
		files     = `Illuminate\Filesystem\FilesystemService`
		discovers = `Illuminate\Foundation\Support\Providers\EventService`
		toolkit   = `Acme\Toolkit\ToolkitService`
		kit       = `Shelved\Kit\KitService`
	)
	listed := []string{"Listed", "Parent", "Child", "Bundle", "Bundled", "Lazy", "Gate", "LocalMail?", "Dynamic", "Aliasing", discovers, "Booted"}
	swapped := func(from, to string) []string {
		found := slices.Clone(listed)
		found[slices.Index(found, from)] = to
		return found
	}
	for name, c := range map[string]struct {
		overlay map[string]index.Overlaid
		want    []string
	}{
		"every way Laravel registers one": {
			want: slices.Concat([]string{events, cache, toolkit, "Configured", "Replacement", "Built"}, listed),
		},
		"a registration outside a branch": {
			overlay: map[string]index.Overlaid{gateProvider: index.Contents([]byte(unconditionalGate))},
			want:    slices.Concat([]string{events, cache, toolkit, "Configured", "Replacement", "Built"}, swapped("LocalMail?", "LocalMail")),
		},
		"a registration a branch may return before": {
			overlay: map[string]index.Overlaid{gateProvider: index.Contents([]byte(returningGate))},
			want:    slices.Concat([]string{events, cache, toolkit, "Configured", "Replacement", "Built"}, listed),
		},
		"an application built without the builder": {
			overlay: map[string]index.Overlaid{scripts.BootstrapScript: index.Contents([]byte(legacyBootstrap))},
			want:    []string{events, cache, toolkit, "Configured", "Replacement"},
		},
		"the framework configuration": {
			overlay: map[string]index.Overlaid{"config/app.php": index.Absent()},
			want:    slices.Concat([]string{events, cache, files, toolkit, "Built"}, listed),
		},
		"the framework configuration, ignoring every package": {
			overlay: map[string]index.Overlaid{"config/app.php": index.Absent(), index.RootManifest: index.Contents([]byte(ignoringPackages))},
			want:    slices.Concat([]string{events, cache, files, "Built"}, listed),
		},
		"a cached package manifest": {
			overlay: map[string]index.Overlaid{"bootstrap/cache/packages.php": index.Contents([]byte(cachedPackages))},
			want:    slices.Concat([]string{events, cache, kit, "Configured", "Replacement", "Built"}, listed),
		},
		"a cached configuration": {
			overlay: map[string]index.Overlaid{"bootstrap/cache/config.php": index.Contents([]byte(cachedConfiguration))},
			want:    []string{events, toolkit, "Configured", discovers},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := registeredBy(providersOf(t, c.overlay)); !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestAProviderRegistrationOpcovCannotEvaluateIsReported(t *testing.T) {
	want := map[string]string{
		"app/Providers/DynamicProvider.php": "line 11 registers a service provider opcov cannot evaluate, so the bindings it makes are not read",
		"config/app.php":                    "the providers entry is a value opcov cannot evaluate, so the service providers it lists are not read",
		"bootstrap/providers.php":           "it returns a value opcov cannot evaluate, so the service providers it lists are not read",
		scripts.BootstrapScript:             "line 7 passes service providers opcov cannot evaluate, so the providers it registers are not read",
	}
	const unread = "read()"
	x := providersOf(t, map[string]index.Overlaid{
		"config/app.php":          index.Contents([]byte("<?php\n\nreturn ['providers' => " + unread + "];\n")),
		"bootstrap/providers.php": index.Contents([]byte("<?php\n\nreturn " + unread + ";\n")),
		scripts.BootstrapScript: index.Contents([]byte("<?php\n\nuse App\\Providers\\DynamicProvider;\nuse Illuminate\\Foundation\\Application;\n\n" +
			"return Application::configure(basePath: dirname(__DIR__))\n    ->withProviders(" + unread + ")\n    ->withProviders([DynamicProvider::class])\n    ->create();\n")),
	})
	got := map[string]string{}
	for _, u := range x.Unfollowed() {
		got[u.Path] = u.Error()
	}
	for path, message := range want {
		if got[path] != message {
			t.Errorf("%s: got %q, want %q", path, got[path], message)
		}
	}
}

func TestEditingATraitAProviderRegistersThroughRebuildsTheFrameworkFacts(t *testing.T) {
	const registers = "app/Support/RegistersMail.php"
	trait := func(registered string) []byte {
		return []byte("<?php\n\nnamespace App\\Support;\n\ntrait RegistersMail\n{\n    private function mail(): void\n    {\n        " + registered + "\n    }\n}\n")
	}
	registering := trait("$this->app->register(\\App\\Providers\\LocalMailProvider::class);")
	x := providersOf(t, map[string]index.Overlaid{
		registers: index.Contents(registering),
		gateProvider: index.Contents([]byte("<?php\n\nnamespace App\\Providers;\n\nuse App\\Support\\RegistersMail;\nuse Illuminate\\Support\\ServiceProvider;\n\n" +
			"class GateProvider extends ServiceProvider\n{\n    use RegistersMail;\n\n    public function register(): void\n    {\n        $this->mail();\n    }\n}\n")),
	})
	if found := registeredBy(x); !slices.Contains(found, "LocalMail") {
		t.Fatalf("providers = %q, want LocalMail through the trait", found)
	}
	edited, err := x.Edit(registers, trait(""))
	if err != nil {
		t.Fatal(err)
	}
	if edited.Rebuild != index.FrameworkFacts {
		t.Errorf("Edit(%s) = %s, want %s", registers, edited.Rebuild, index.FrameworkFacts)
	}
}

func TestAMacroMayReplaceTheMethodOfAClassThatSharesItsHolder(t *testing.T) {
	const (
		macros   = "app/Support/Macros.php"
		provider = `Illuminate\Support\ServiceProvider`
		child    = `App\Providers\LocalMailProvider`
	)
	for name, c := range map[string]struct {
		statement string
		want      bool
	}{
		"on the class":        {statement: `\Illuminate\Support\ServiceProvider::macro('Chunk', fn () => 1);`, want: true},
		"on a subclass":       {statement: `\App\Providers\LocalMailProvider::macro('chunk', fn () => 1);`, want: true},
		"by an unread name":   {statement: `\Illuminate\Support\ServiceProvider::macro($name, fn () => 1);`, want: true},
		"through a mixin":     {statement: `\Illuminate\Support\ServiceProvider::mixin($name);`, want: true},
		"on an unread class":  {statement: `$name::macro('chunk', fn () => 1);`, want: true},
		"on the class itself": {statement: `self::macro('chunk', fn () => 1);`, want: true},
		"under another name":  {statement: `\Illuminate\Support\ServiceProvider::macro('each', fn () => 1);`},
		"on an unrelated one": {statement: `\Illuminate\Support\Collection::macro('chunk', fn () => 1);`},
	} {
		t.Run(name, func(t *testing.T) {
			x := providersOf(t, map[string]index.Overlaid{macros: index.Contents([]byte("<?php\n\nnamespace App\\Support;\n\nfinal class Macros\n{\n    public function add($name): void\n    {\n        " + c.statement + "\n    }\n}\n"))})
			for _, class := range []string{provider, child} {
				if got := x.Hierarchy().MayHoldMacro(class, "chunk"); got != c.want {
					t.Errorf("MayHoldMacro(%s) = %v, want %v", class, got, c.want)
				}
			}
		})
	}
}

func TestEditingInACastReplacementRebuildsTheFrameworkFacts(t *testing.T) {
	const tuning = "app/Support/Tuning.php"
	tune := func(statement string) []byte {
		return []byte("<?php\n\nnamespace App\\Support;\n\nfinal class Tuning\n{\n    public function tune($model): void\n    {\n        " + statement + "\n    }\n}\n")
	}
	replaces := tune("$model->mergeCasts(['type' => 'string']);")
	for name, c := range map[string]struct {
		before, after []byte
		recasts       bool
	}{
		"added":   {before: tune(""), after: replaces, recasts: false},
		"removed": {before: replaces, after: tune(""), recasts: true},
	} {
		t.Run(name, func(t *testing.T) {
			x := providersOf(t, map[string]index.Overlaid{tuning: index.Contents(c.before)})
			if got := x.Hierarchy().RecastsAtRuntime(); got != c.recasts {
				t.Errorf("RecastsAtRuntime() = %v, want %v", got, c.recasts)
			}
			edited, err := x.Edit(tuning, c.after)
			if err != nil {
				t.Fatal(err)
			}
			if edited.Rebuild != index.FrameworkFacts {
				t.Errorf("Edit(%s) = %s, want %s", tuning, edited.Rebuild, index.FrameworkFacts)
			}
		})
	}
}
