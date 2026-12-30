package live

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/phpkit/plugins/laravel/discovery"

	"github.com/stubbedev/opcov/internal/canonical/canonicaltest"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	fixtures         = "../../testdata/projects"
	projectFixture   = "project"
	derivedFixture   = "live_derived"
	viewsFixture     = "views"
	containerApp     = "container"
	eloquentFixture  = "eloquent"
	scriptsFixture   = "scripts"
	guardsFixture    = "inferred_receivers"
	providersFixture = "providers"
	servedBuild      = "a served build"
	freshBuild       = "a fresh build"
	editedInPlace    = "edited in place"
	leftAlone        = "left alone"
	fileMode         = 0o600
	directoryMode    = 0o755

	receiversPath   = "app/Uses/Receivers.php"
	commentPath     = "app/Models/Comment.php"
	printerPath     = "app/Reports/Printer.php"
	locatorPath     = "app/Reports/Locator.php"
	sendReceiptPath = "app/Receipts/SendReceipt.php"
	setupPath       = "app/Search/Setup.php"
	webPath         = "routes/web.php"
	construction    = "        new InjectedIndexer(new FileIndexStrategy());\n"

	relationSource = "<?php\n\nnamespace App\\Models;\n\nuse Illuminate\\Database\\Eloquent\\Relations\\HasMany;\n\nfinal class RankedMany extends HasMany\n{\n    public function ranked(): static\n    {\n        return $this;\n    }\n}\n"
	querySource    = "<?php\n\nnamespace App\\Models;\n\nuse Illuminate\\Database\\Query\\Builder;\n\nfinal class RawQuery extends Builder\n{\n    public function raw(): static\n    {\n        return $this;\n    }\n}\n"
	customSource   = "<?php\n\nnamespace App\\Uses;\n\nuse App\\Models\\RankedMany;\nuse App\\Models\\RawQuery;\n\nfinal class Custom\n{\n    public function run(RankedMany $relation, RawQuery $query): void\n    {\n        $relation->ranked()->ranked();\n        $query->raw()->raw();\n    }\n}\n"
)

var (
	projectTargets = []string{
		`method App\Services\Report::render`, `method App\Services\Report::__construct`, `constant App\Services\Report::LIMIT`, `property App\Services\Report::title`,
		`method App\Actions\Publish::handle`, `method App\Jobs\SendDigest::handle`, `method App\Jobs\SendDigest::failed`, `method App\Jobs\PlainHandler::handle`, `method App\Listeners\PostSubscriber::onPublished`,
		`method App\Models\Post::publish`, `method App\Models\Comment::approve`, `method App\Observers\PostObserver::created`, `method App\Models\MakesSlug::bootMakesSlug`, `method App\Listeners\CommentSubscriber::onCreated`,
		`method App\Models\PostBuilder::published`, `method App\Models\Comment::scopeVisible`, `method App\Services\Clock::now`, `method App\Console\Reindex::handle`, `method App\Uses\Receivers::run`,
	}
	derivedTargets = []string{
		`method App\Reports\Report::render`, `method App\Reports\Summary::render`, `method App\Search\QdrantIndexStrategy::buildDocument`, `method App\Search\FileIndexStrategy::buildDocument`,
		`method App\Mail\AcceptedMail::create`, `method App\Mail\DeclinedMail::create`,
	}
	livewireTargets  = []string{`method App\Livewire\Inbox::reload`}
	containerTargets = []string{`method App\Services\BillingService::invoice`, `method App\Services\AcmeTenant::identify`, `method App\Services\OtherTenant::identify`}
	eloquentTargets  = []string{`method Carbon\Carbon::format`, `method Carbon\CarbonImmutable::format`, `method App\Models\AuthorBuilder::active`, `method App\Models\RankedMany::ranked`, `method App\Models\RawQuery::raw`}
	aliasedTargets   = []string{`method App\Services\AliasedService::aliased`}
	userTargets      = []string{`method App\Models\User::rename`}
	listenerTargets  = []string{`method App\Listeners\Tally::handle`}
	ledgerTargets    = []string{`method App\Services\Ledger::record`}
)

const (
	guardProviderPath   = "app/Providers/GuardProvider.php"
	guardProviderSource = "<?php\n\nnamespace App\\Providers;\n\nuse Illuminate\\Auth\\AuthManager;\n\nclass GuardProvider\n{\n    public function boot(AuthManager $auth): void\n    {\n        $auth->viaRequest('mobile', fn () => null);\n    }\n}\n"
	listeningPath       = "app/Providers/EventServiceProvider.php"
	listeningSource     = "<?php\n\nnamespace App\\Providers;\n\nuse App\\Events\\CommentCreated;\nuse App\\Events\\PostPublished;\nuse App\\Listeners\\Tally;\nuse Illuminate\\Foundation\\Support\\Providers\\EventServiceProvider as ServiceProvider;\n\nclass EventServiceProvider extends ServiceProvider\n{\n    public function register(): void\n    {\n        $this->listen = [PostPublished::class => [Tally::class]];\n    }\n}\n"
	listenerPath        = "app/Listeners/Tally.php"
	listenerSource      = "<?php\n\nnamespace App\\Listeners;\n\nclass Tally\n{\n    public function handle(object $event): void\n    {\n    }\n}\n"
)

type change struct{ path, from, to string }

type step struct {
	changes []change
	refresh string
}

func edits(changes ...change) step { return step{changes: changes, refresh: editedInPlace} }

func rebuilds(reason index.Rebuild, changed change) step {
	return step{changes: []change{changed}, refresh: fmt.Sprintf(reasonEdit, changed.path, reason)}
}

type session struct {
	root    string
	request target.Request
	live    *Live
}

func open(t *testing.T, root, build string) *Live {
	t.Helper()
	l, err := Open(root, Autoloaded, Store{Identity: []byte(build), Notices: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := l.Close(); err != nil {
			t.Error(err)
		}
	})
	return l
}

func start(t *testing.T, fixture string, targets []string, added map[string]string) *session {
	t.Helper()
	s := &session{root: canonicaltest.TempDir(t)}
	if err := os.CopyFS(s.root, os.DirFS(filepath.Join(fixtures, fixture))); err != nil {
		t.Fatal(err)
	}
	for path, source := range added {
		s.write(t, path, source)
	}
	for _, written := range targets {
		parsed, err := target.Parse(written)
		if err != nil {
			t.Fatal(err)
		}
		s.request.Targets = append(s.request.Targets, parsed)
	}
	s.live = open(t, s.root, servedBuild)
	return s
}

func (s *session) write(t *testing.T, path, source string) {
	t.Helper()
	to := filepath.Join(s.root, path)
	if err := os.MkdirAll(filepath.Dir(to), directoryMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, []byte(source), fileMode); err != nil {
		t.Fatal(err)
	}
}

func (s *session) edit(t *testing.T, c change) {
	t.Helper()
	source, err := os.ReadFile(filepath.Join(s.root, c.path))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), c.from) {
		t.Fatalf("%s holds no %q", c.path, c.from)
	}
	s.write(t, c.path, strings.Replace(string(source), c.from, c.to, 1))
}

func (s *session) answers(l *Live) []string {
	var found []string
	for _, use := range l.searcher.Uses(s.request).Uses {
		found = append(found, fmt.Sprintf("%s:%d %s %s", use.Path, use.Line, use.Target, use.Resolution))
	}
	return found
}

func (s *session) refresh(t *testing.T, paths ...string) string {
	t.Helper()
	changed := make([]string, len(paths))
	for i, path := range paths {
		changed[i] = filepath.Join(s.root, path)
	}
	refreshed, err := s.live.Refresh(changed)
	if err != nil {
		t.Fatal(err)
	}
	switch done := refreshed.(type) {
	case Rebuild:
		return done.Reason
	case Updated:
		slices.Sort(paths)
		if !slices.Equal(done.Files, paths) {
			t.Errorf("updated %q, want %q", done.Files, paths)
		}
		return editedInPlace
	default:
		return leftAlone
	}
}

func (s *session) take(t *testing.T, taken step) []string {
	t.Helper()
	paths := make([]string, len(taken.changes))
	for i, c := range taken.changes {
		s.edit(t, c)
		paths[i] = c.path
	}
	got := s.refresh(t, paths...)
	if got != taken.refresh {
		t.Errorf("editing %q: %s, want %s", paths, got, taken.refresh)
	}
	fresh := open(t, s.root, freshBuild)
	if got != editedInPlace && got != leftAlone {
		s.live = fresh
	}
	answers, want := s.answers(s.live), s.answers(fresh)
	if !slices.Equal(answers, want) {
		t.Errorf("after editing %q the served index answers\n%s\na fresh build\n%s", paths, strings.Join(answers, "\n"), strings.Join(want, "\n"))
	}
	return answers
}

func TestAnEditedFileLeavesTheServedIndexAnsweringLikeAFreshBuild(t *testing.T) {
	for _, c := range []struct {
		name    string
		fixture string
		targets []string
		added   map[string]string
		steps   []step
		moves   bool
	}{
		{name: "bodies of two files", fixture: projectFixture, targets: projectTargets, steps: []step{edits(
			change{receiversPath, "        $report->render();\n", "        $comment = fn (Report $again) => $again->render();\n        $report->render();\n        $report->render();\n"},
			change{"app/Services/Report.php", "        return '';\n", "        $this->render();\n\n        return '';\n"},
		)}},
		{name: "the body of a model", fixture: projectFixture, targets: projectTargets, steps: []step{rebuilds(index.FrameworkFacts, change{commentPath, "    public function approve(): void\n    {\n", "    public function approve(): void\n    {\n        $this->approve();\n"})}},
		{name: "an unchanged file", fixture: projectFixture, targets: projectTargets, steps: []step{{changes: []change{{receiversPath, "        new Report();\n", "        new Report();\n"}}, refresh: leftAlone}}},
		{name: "a declaration", fixture: projectFixture, targets: projectTargets, steps: []step{rebuilds(index.Declarations, change{commentPath, "    public function approve(): void", "    public function approve(int $times = 1): void"})}},
		{name: "a subscriber's map", fixture: projectFixture, targets: projectTargets, moves: true, steps: []step{edits(change{"app/Listeners/PostSubscriber.php", "return [PostPublished::class => 'onPublished'];", `return [\App\Events\CommentCreated::class => 'onPublished'];`})}},
		{name: "a property typed from its writes", fixture: derivedFixture, targets: derivedTargets, steps: []step{
			edits(change{printerPath, "        return $this->report->render();", "        $printed = true;\n        return $this->report->render();"}),
			edits(change{"app/Reports/ResettingPrinter.php", "    public function reset(): void\n    {\n", "    public function reset(): void\n    {\n        $this->report = new Summary();\n"}),
		}},
		{name: "a static property only its default sets", fixture: derivedFixture, targets: derivedTargets, steps: []step{
			edits(change{locatorPath, "        return app(static::$handler)->render();", "        $located = true;\n        return app(static::$handler)->render();"}),
			edits(change{"app/Reports/Configuration.php", "    public function configure(): void\n    {\n", "    public function configure(): void\n    {\n        Locator::$handler = 'App\\Reports\\Summary';\n"}),
		}},
		{name: "a returned class string", fixture: derivedFixture, targets: derivedTargets, steps: []step{
			edits(change{sendReceiptPath, "        $mailClass = $this->mailClass();", "        $sent = true;\n        $mailClass = $this->mailClass();"}),
			edits(change{"app/Receipts/SendAcceptedReceipt.php", "        return AcceptedMail::class;", `        return \App\Mail\DeclinedMail::class;`}),
		}},
		{name: "a property an injected constructor feeds", fixture: derivedFixture, targets: derivedTargets, steps: []step{
			edits(change{setupPath, "    public function prepare(): void\n    {\n", "    public function prepare(): void\n    {\n" + construction}),
			edits(change{setupPath, construction, ""}),
			edits(change{"app/Search/ResetsStrategy.php", "    public function reset(): void\n    {\n", "    public function reset(): void\n    {\n        $this->strategy = new FileIndexStrategy();\n"}),
		}},
		{name: "a constructor the container narrows", fixture: derivedFixture, targets: derivedTargets, moves: true, steps: []step{edits(change{"app/Search/InjectedIndexer.php", "        $this->strategy = $strategy;\n", "        $this->strategy = $strategy;\n        $this->strategy = new FileIndexStrategy();\n"})}},
		{name: "a method whose return another infers", fixture: derivedFixture, targets: derivedTargets, moves: true, steps: []step{edits(change{"app/Assembly/Parts.php", "        return new Report();", `        return new \App\Reports\Summary();`})}},
		{name: "the listeners of a component", fixture: viewsFixture, targets: livewireTargets, moves: true, steps: []step{edits(change{"app/Livewire/Inbox.php", "return ['saved' => 'reload', 'archived' => 'reload'];", "return ['archived' => 'reload'];"})}},
		{name: "the view a component renders", fixture: viewsFixture, targets: livewireTargets, steps: []step{rebuilds(index.FrameworkFacts, change{"app/Livewire/Counter.php", "return view('livewire.counter');", "return view('livewire.search');"})}},
		{name: "a facade's accessor", fixture: containerApp, targets: containerTargets, moves: true, steps: []step{rebuilds(index.FrameworkFacts, change{"app/Facades/Billing.php", "return 'billing';", `return \App\Services\Ledger::class;`})}},
		{name: "a contextual attribute", fixture: containerApp, targets: containerTargets, moves: true, steps: []step{edits(change{"app/Attributes/CurrentTenant.php", "return $container->make('tenant');", `return $container->make(\App\Services\OtherTenant::class);`})}},
		{name: "a static property that names a container key", fixture: providersFixture, targets: aliasedTargets, moves: true, steps: []step{rebuilds(index.FrameworkFacts, change{"app/Support/Reconfigures.php", "AliasingProvider::$changed = 'elsewhere';", "AliasingProvider::$kept = 'elsewhere';"})}},
		{name: "the custom driver of a guard", fixture: guardsFixture, targets: userTargets, added: map[string]string{guardProviderPath: guardProviderSource}, moves: true, steps: []step{rebuilds(index.FrameworkFacts, change{guardProviderPath, "'mobile'", "'session'"})}},
		{name: "the listeners a provider registers", fixture: projectFixture, targets: listenerTargets, added: map[string]string{listeningPath: listeningSource, listenerPath: listenerSource}, moves: true, steps: []step{rebuilds(index.FrameworkFacts, change{listeningPath, "[PostPublished::class", "[CommentCreated::class"})}},
		{name: "a service provider", fixture: containerApp, targets: containerTargets, steps: []step{rebuilds(index.FrameworkFacts, change{"app/Providers/ContainerServiceProvider.php", "fn (): AcmeTenant => new AcmeTenant()", `fn (): \App\Services\OtherTenant => new \App\Services\OtherTenant()`})}},
		{name: "a model's casts", fixture: eloquentFixture, targets: eloquentTargets, moves: true, steps: []step{rebuilds(index.FrameworkFacts, change{"app/Models/Author.php", "return ['born_at' => 'datetime'];", "return ['born_at' => 'immutable_datetime'];"})}},
		{
			name: "builders and a relation", fixture: eloquentFixture, targets: eloquentTargets,
			added: map[string]string{"app/Models/RankedMany.php": relationSource, "app/Models/RawQuery.php": querySource, "app/Uses/Custom.php": customSource},
			steps: []step{
				rebuilds(index.FrameworkFacts, change{"app/Models/AuthorBuilder.php", "    public function active(): static\n    {\n", "    public function active(): static\n    {\n        $active = true;\n"}),
				edits(change{"app/Models/RankedMany.php", "        return $this;", "        $ranked = true;\n        return $this;"}),
				edits(change{"app/Models/RawQuery.php", "        return $this;", "        $raw = true;\n        return $this;"}),
			},
		},
		{name: "a script", fixture: scriptsFixture, targets: ledgerTargets, steps: []step{rebuilds(index.Declarations, change{webPath, "Ledger::record('web')", "Ledger::record('site')"})}},
		{name: "the files a script loads", fixture: scriptsFixture, targets: ledgerTargets, steps: []step{rebuilds(index.Declarations, change{webPath, "require $undecided;", "require __DIR__ . '/dead.php';"})}},
		{name: "a class that names a file the application loads", fixture: scriptsFixture, targets: ledgerTargets, steps: []step{rebuilds(index.FrameworkFacts, change{"app/Providers/BaseModule.php", "'/late.php'", "'/routes.php'"})}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := start(t, c.fixture, c.targets, c.added)
			answers := s.answers(s.live)
			for _, taken := range c.steps {
				before := answers
				if answers = s.take(t, taken); c.moves && slices.Equal(answers, before) {
					t.Errorf("the edit changes no answer: %q", answers)
				}
			}
		})
	}
}

func TestAWrittenOrDeletedFileAsksForARebuildOnlyWhenTheIndexCouldReadIt(t *testing.T) {
	const (
		console = "vendor/laravel/framework/src/Illuminate/Console/Command.php"
		class   = "<?php\n\nnamespace App;\n\nfinal class Fresh\n{\n}\n"
		empty   = "<?php\n"
		cached  = "<?php\n\nreturn [];\n"
	)
	for _, c := range []struct {
		fixture string
		path    string
		source  string
		want    string
	}{
		{projectFixture, bootstrapApp, empty, fmt.Sprintf(reasonBootstrap, bootstrapApp)},
		{projectFixture, "lang/en/messages.php", "<?php\n\nreturn ['hello' => 'Hello'];\n", leftAlone},
		{projectFixture, "app/Fresh.php", class, fmt.Sprintf(reasonNotSource, "app/Fresh.php")},
		{projectFixture, console, class, fmt.Sprintf(reasonNotSource, console)},
		{projectFixture, receiversPath, "", fmt.Sprintf(reasonDeleted, receiversPath)},
		{scriptsFixture, "config/cache.php", cached, fmt.Sprintf(reasonNotSource, "config/cache.php")},
		{scriptsFixture, "routes/modules/gamma.php", empty, fmt.Sprintf(reasonNotSource, "routes/modules/gamma.php")},
		{viewsFixture, "resources/views/livewire/counter.blade.php", "<div></div>\n", fmt.Sprintf(reasonEdit, "resources/views/livewire/counter.blade.php", index.Declarations)},
		{viewsFixture, "resources/views/livewire/added.blade.php", "<div></div>\n", fmt.Sprintf(reasonNotSource, "resources/views/livewire/added.blade.php")},
		{viewsFixture, "resources/views/fresh/added.blade.php", "<div></div>\n", fmt.Sprintf(reasonNotSource, "resources/views/fresh/added.blade.php")},
		{projectFixture, discovery.ConfigCache, cached, fmt.Sprintf(reasonInput, discovery.ConfigCache)},
		{projectFixture, discovery.EventsCache, cached, fmt.Sprintf(reasonInput, discovery.EventsCache)},
		{projectFixture, discovery.PackagesCache, cached, fmt.Sprintf(reasonInput, discovery.PackagesCache)},
		{projectFixture, discovery.RoutesCache, cached, leftAlone},
		{scriptsFixture, "routes/dead.php", empty, fmt.Sprintf(reasonNotSource, "routes/dead.php")},
	} {
		t.Run(c.path, func(t *testing.T) {
			s := start(t, c.fixture, projectTargets, nil)
			if c.source == "" {
				if err := os.Remove(filepath.Join(s.root, c.path)); err != nil {
					t.Fatal(err)
				}
			} else {
				s.write(t, c.path, c.source)
			}
			if got := s.refresh(t, c.path); got != c.want {
				t.Errorf("%s, want %s", got, c.want)
			}
		})
	}
}
