package blade

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/token"
)

const fixtureRoot = "../../crates/opcov-php/tests/fixtures/blade"

func fixturePath(t *testing.T, parts ...string) string {
	t.Helper()
	root, err := filepath.Abs(fixtureRoot)
	if err != nil {
		t.Fatalf("resolving the fixture root: %v", err)
	}
	return filepath.Join(append([]string{root}, parts...)...)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(contents)
}

type fixtureLookup struct {
	classes map[string][]string
}

func (f fixtureLookup) Class(name string) (ClassShape, bool) {
	for class, parameters := range f.classes {
		if strings.EqualFold(class, name) {
			return ClassShape{Parameters: parameters}, true
		}
	}
	return ClassShape{}, false
}

func (fixtureLookup) Entry(path string) (Entry, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return File, false
	}
	if info.IsDir() {
		return Directory, true
	}
	return File, true
}

func (fixtureLookup) Contents(path string) (string, bool) {
	contents, err := os.ReadFile(path)
	return string(contents), err == nil
}

func hashedClasses(t *testing.T) []string {
	t.Helper()
	return strings.Split(strings.TrimRight(readFile(t, fixturePath(t, "hash_names.txt")), "\n"), "\n")
}

func fixture(t *testing.T) fixtureLookup {
	t.Helper()
	classes := map[string][]string{
		`App\View\Components\Alert`:        {"type", "message"},
		`App\View\Components\Forms\Input`:  {"name", "label"},
		`Vendor\Package\Components\Card`:   {"title"},
		`Illuminate\View\DynamicComponent`: {"component"},
		`A\B`:                              nil,
		`A\Bcde`:                           nil,
		`Ab\Cdefghijk`:                     nil,
	}
	for _, class := range hashedClasses(t) {
		classes[class] = nil
	}
	return fixtureLookup{classes: classes}
}

func environment(t *testing.T, livewire bool) *Environment {
	t.Helper()
	views := NewViews([]string{fixturePath(t, "views")})
	components := NewComponents(`App\`)
	components.Component(`App\View\Components\Alert`, "notice", "")
	components.ComponentNamespace(`Vendor\Package\Components`, "pkg")
	components.AnonymousComponentPath(views, fixturePath(t, "kit"), "kit")
	components.Component(`A\B`, "hash-tiny", "")
	components.Component(`A\Bcde`, "hash-small", "")
	components.Component(`Ab\Cdefghijk`, "hash-medium", "")
	for index, alias := range []string{"hash-mid", "hash-long", "hash-huge"} {
		components.Component(hashedClasses(t)[index], alias, "")
	}
	var directives Directives
	must(t, directives.Directive("datetime", TemplateHandler{
		TextPiece("<?php echo ("),
		ExpressionPiece{},
		TextPiece(")->format('m/d/Y H:i'); ?>"),
	}))
	must(t, directives.Condition("admin"))
	must(t, directives.AliasComponent("components.panel", "box"))
	must(t, directives.AliasInclude("partials.card", "card"))
	built := &Environment{
		BasePath:   "/srv/app",
		Views:      views,
		Components: components,
		Directives: directives,
	}
	if livewire {
		built.Livewire = &Livewire{
			Finder:  NewLivewireFinder(`App\Livewire`),
			Markers: MarkersInjected,
			Keys:    SmartKeysEnabled,
			Cache:   "/srv/app/storage/framework/views/livewire",
		}
	}
	return built
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func templates(t *testing.T, directory string) []string {
	t.Helper()
	found, err := filepath.Glob(fixturePath(t, directory, "*"+bladeExtension))
	if err != nil {
		t.Fatalf("listing %s fixtures: %v", directory, err)
	}
	if len(found) == 0 {
		t.Fatalf("no %s fixtures", directory)
	}
	slices.Sort(found)
	return found
}

func compileSource(t *testing.T, source, path string, env *Environment) *Compiled {
	t.Helper()
	compiled, err := Compile(source, path, env, fixture(t))
	if err != nil {
		t.Fatalf("compiling %q: %v", source, err)
	}
	return compiled
}

func compileFixture(t *testing.T, template string, livewire bool) *Compiled {
	t.Helper()
	compiled, err := Compile(readFile(t, template), "", environment(t, livewire), fixture(t))
	if err != nil {
		t.Fatalf("%s failed to compile: %v", template, err)
	}
	return compiled
}

func assertParses(t *testing.T, php, subject string) {
	t.Helper()
	if _, err := parser.Parse(php, token.Latest); err != nil {
		t.Errorf("%s compiled to PHP that does not parse: %v", subject, err)
	}
}

func assertEqual[T any](t *testing.T, got, want T, message string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got: %#v\nwant: %#v", message, got, want)
	}
}

func TestTemplatesCompileExactlyAsLaravel(t *testing.T) {
	for _, suite := range []struct {
		directory string
		livewire  bool
	}{
		{"laravel", false},
		{"quirks", false},
		{"livewire", true},
	} {
		for _, template := range templates(t, suite.directory) {
			t.Run(suite.directory+"/"+filepath.Base(template), func(t *testing.T) {
				compiled := compileFixture(t, template, suite.livewire)
				want := readFile(t, strings.Replace(template, bladeExtension, phpExtension, 1))
				if compiled.PHP() != want {
					t.Errorf("%s differs from the compiled output:\n%s", template, lineDiff(compiled.PHP(), want))
				}
			})
		}
	}
}

func lineDiff(got, want string) string {
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(want, "\n")
	for index := range max(len(gotLines), len(wantLines)) {
		var left, right string
		if index < len(gotLines) {
			left = gotLines[index]
		}
		if index < len(wantLines) {
			right = wantLines[index]
		}
		if left != right {
			return "first difference at line " + strconv.Itoa(index+1) + "\n got: " + left + "\nwant: " + right
		}
	}
	return "identical lines"
}

func TestIslandsAreExtractedExactlyAsLivewireWritesThem(t *testing.T) {
	compiled := compileFixture(t, fixturePath(t, "livewire", "islands.blade.php"), true)
	got := map[string]string{}
	for _, island := range compiled.Islands() {
		got[island.Token] = island.Source
		assertParses(t, island.Compiled.PHP(), "island "+island.Token)
	}
	written, err := filepath.Glob(fixturePath(t, "livewire", "islands.islands", "*"+bladeExtension))
	must(t, err)
	want := map[string]string{}
	for _, path := range written {
		want[strings.TrimSuffix(filepath.Base(path), bladeExtension)] = readFile(t, path)
	}
	assertEqual(t, got, want, "island sources differ from Livewire's extracted files")
}

func TestCompiledTemplatesParse(t *testing.T) {
	for _, suite := range []struct {
		directory string
		livewire  bool
	}{
		{"laravel", false},
		{"livewire", true},
	} {
		for _, template := range templates(t, suite.directory) {
			assertParses(t, compileFixture(t, template, suite.livewire).PHP(), template)
		}
	}
}

func methodOffset(t *testing.T, php, method string) int {
	t.Helper()
	previous := token.Kind(0)
	hasPrevious := false
	for _, found := range lexer.Lex(php, token.Latest) {
		if found.Kind == token.Identifier && found.Text(php) == method && hasPrevious && previous == token.ObjectOperator {
			return int(found.Start)
		}
		if !found.Kind.IsTrivia() {
			previous, hasPrevious = found.Kind, true
		}
	}
	t.Fatalf("%s is not called in the compiled PHP", method)
	return 0
}

func TestMethodCallsMapBackToTheirTemplateLines(t *testing.T) {
	template := "<ul>\n@foreach ($order->lines() as $line)\n    <li>{{ $line->total() }}</li>\n@endforeach\n</ul>\n<x-alert type=\"info\" :message=\"$flash->text()\" />\n@php\n    $summary = $order->summary();\n@endphp\n"
	compiled := compileSource(t, template, "", environment(t, false))
	assertParses(t, compiled.PHP(), "the template")
	for _, method := range []string{"lines", "total", "text", "summary"} {
		call := strings.Index(template, "->"+method+"(") + 2
		before := template[:call]
		want := Location{
			Offset: uint32(call),
			Line:   uint32(strings.Count(before, "\n") + 1),
			Column: uint32(call - (strings.LastIndex(before, "\n") + 1) + 1),
		}
		location, ok := compiled.Locate(methodOffset(t, compiled.PHP(), method))
		if !ok {
			t.Fatalf("%s has no template location", method)
		}
		assertEqual(t, location, want, method+" maps to the wrong template position")
	}
}

func TestGeneratedCodeMapsToTheConstructThatProducedIt(t *testing.T) {
	compiled := compileSource(t, "a\n  @if($x)\nb\n@endif\n", "", environment(t, false))
	endif, ok := compiled.Locate(strings.Index(compiled.PHP(), "endif"))
	if !ok || endif.Line != 4 {
		t.Errorf("@endif output maps to line %d, want 4", endif.Line)
	}
	opening, ok := compiled.Locate(strings.Index(compiled.PHP(), "<?php if"))
	if !ok || opening.Line != 2 || opening.Column != 3 {
		t.Errorf("@if output maps to %d:%d, want 2:3", opening.Line, opening.Column)
	}
}

type inclusionSummary struct {
	inclusion Inclusion
	names     []string
	line      uint32
}

func TestViewReferencesAreCollected(t *testing.T) {
	summarize := func(compiled *Compiled, withLine bool) []inclusionSummary {
		var found []inclusionSummary
		for _, view := range compiled.References().Views {
			summary := inclusionSummary{inclusion: view.Inclusion, names: view.Names}
			if withLine {
				summary.line = view.Location.Line
			}
			found = append(found, summary)
		}
		return found
	}
	includes := compileFixture(t, fixturePath(t, "laravel", "includes.blade.php"), false)
	assertEqual(t, summarize(includes, true), []inclusionSummary{
		{InclusionInclude, []string{"partials.header"}, 1},
		{InclusionInclude, []string{"partials.nav"}, 2},
		{InclusionIncludeIf, []string{"partials.optional"}, 3},
		{InclusionIncludeWhen, []string{"partials.admin"}, 4},
		{InclusionIncludeUnless, []string{"partials.visible"}, 5},
		{InclusionIncludeFirst, []string{"custom.footer", "partials.footer"}, 6},
		{InclusionIncludeIsolated, []string{"partials.isolated"}, 7},
		{InclusionEach, []string{"partials.item", "partials.empty"}, 8},
		{InclusionEach, []string{"partials.row"}, 9},
		{InclusionComponent, []string{"components.legacy"}, 39},
		{InclusionComponentFirst, []string{"custom.alert", "components.alert"}, 45},
	}, "include, each and component references")
	layouts := compileFixture(t, fixturePath(t, "laravel", "layouts.blade.php"), false)
	assertEqual(t, summarize(layouts, false), []inclusionSummary{
		{inclusion: InclusionExtends, names: []string{"layouts.app"}},
		{inclusion: InclusionExtendsFirst, names: []string{"custom.layout", "layouts.app"}},
	}, "extends references")
}

func TestInjectionsAbilitiesAndUnknownDirectivesAreReported(t *testing.T) {
	type injection struct {
		variable string
		class    *string
	}
	includes := compileFixture(t, fixturePath(t, "laravel", "includes.blade.php"), false)
	var injections []injection
	for _, found := range includes.References().Injections {
		injections = append(injections, injection{found.Variable, found.Class})
	}
	assertEqual(t, injections, []injection{
		{"metrics", new(`App\Services\MetricsService`)},
		{"clock", new(`App\Support\Clock`)},
	}, "@inject references")

	type ability struct {
		authorization Authorization
		abilities     []string
		arguments     []string
	}
	conditionals := compileFixture(t, fixturePath(t, "laravel", "conditionals.blade.php"), false)
	var abilities []ability
	for _, found := range conditionals.References().Abilities {
		abilities = append(abilities, ability{found.Authorization, found.Abilities, found.Arguments})
	}
	post := []string{"$post"}
	assertEqual(t, abilities, []ability{
		{AuthorizationCan, []string{"update"}, post},
		{AuthorizationElsecan, []string{"view"}, post},
		{AuthorizationCannot, []string{"delete"}, post},
		{AuthorizationElsecannot, []string{"archive"}, post},
		{AuthorizationCanany, []string{"edit", "publish"}, post},
		{AuthorizationElsecanany, []string{"read"}, post},
	}, "@can family abilities")

	type directive struct {
		name        string
		arguments   *string
		recognition Recognition
		line        uint32
	}
	custom := compileFixture(t, fixturePath(t, "laravel", "custom.blade.php"), false)
	var directives []directive
	for _, found := range custom.References().Directives {
		directives = append(directives, directive{found.Name, found.Arguments, found.Recognition, found.Location.Line})
	}
	assertEqual(t, directives, []directive{
		{"unknownDirective", new("($foo)"), RecognitionUnknown, 15},
		{"click", nil, RecognitionUnknown, 16},
		{"media", new("(max-width: 600px)"), RecognitionUnknown, 17},
	}, "unrecognised directives are reported with their line")
}

func TestOpaqueCustomDirectivesAreReportedNotDropped(t *testing.T) {
	env := environment(t, false)
	must(t, env.Directives.Directive("money", OpaqueHandler{}))
	compiled := compileSource(t, "<p>@money($order->total())</p>", "", env)
	assertEqual(t, compiled.PHP(), "<p></p>", "an opaque directive compiles to nothing")
	directives := compiled.References().Directives
	if len(directives) == 0 {
		t.Fatal("the opaque directive is not reported")
	}
	assertEqual(t, directives[0].Name, "money", "the opaque directive is reported")
	assertEqual(t, directives[0].Recognition, RecognitionOpaque, "it is reported as opaque")
	assertEqual(t, directives[0].Arguments, new("($order->total())"), "with its arguments")
}

func TestComponentTagsAreResolvedWithTheirAttributes(t *testing.T) {
	type component struct {
		name   string
		target ComponentTarget
		line   uint32
	}
	compiled := compileFixture(t, fixturePath(t, "laravel", "components.blade.php"), false)
	var components []component
	for _, found := range compiled.References().Components {
		components = append(components, component{found.Name, found.Target, found.Location.Line})
	}
	index := slices.IndexFunc(components, func(found component) bool { return found.name == "kit::button" })
	if index < 0 {
		t.Fatal("kit::button is not reported")
	}
	kit := components[index].target
	if kit.Kind != ComponentView || !strings.HasSuffix(kit.Name, "::button") {
		t.Errorf("kit::button resolves to %#v, want an anonymous view through the kit path", kit)
	}
	alert := ComponentTarget{Kind: ComponentClass, Name: `App\View\Components\Alert`}
	assertEqual(t, components, []component{
		{"alert", alert, 1},
		{"notice", alert, 2},
		{"forms.input", ComponentTarget{Kind: ComponentClass, Name: `App\View\Components\Forms\Input`}, 3},
		{"pkg::card", ComponentTarget{Kind: ComponentClass, Name: `Vendor\Package\Components\Card`}, 4},
		{"kit::button", kit, 10},
		{"panel", ComponentTarget{Kind: ComponentView, Name: "components.panel"}, 11},
		{"menu", ComponentTarget{Kind: ComponentView, Name: "components.menu.index"}, 14},
		{"dynamic-component", ComponentTarget{Kind: ComponentClass, Name: `Illuminate\View\DynamicComponent`}, 15},
		{"alert", alert, 16},
	}, "component tags and their resolution")
}

func TestComponentTagAttributesAreReported(t *testing.T) {
	components := compileFixture(t, fixturePath(t, "laravel", "components.blade.php"), false).References().Components
	assertEqual(t, components[0].Segments, []string{"alert"}, "x-alert segments")
	assertEqual(t, components[0].Attributes, []Attribute{
		{Name: "type", Value: AttributeValue{Kind: AttributeLiteral, Text: "'error'"}},
		{Name: "message", Value: AttributeValue{Kind: AttributeExpression, Text: "$errors->first('email')"}},
		{Name: "class", Value: AttributeValue{Kind: AttributeLiteral, Text: "'mt-4'"}},
	}, "x-alert attributes")
	assertEqual(t, components[3].Namespace, new("pkg"), "x-pkg::card namespace")
	if !slices.Contains(components[2].Attributes, Attribute{Name: "required", Value: AttributeValue{Kind: AttributeFlag}}) {
		t.Error("valueless attributes are flags")
	}
}

func TestMissingComponentsFailLikeLaravel(t *testing.T) {
	_, err := Compile("<x-missing-thing />", "", environment(t, false), fixture(t))
	var failure *ComponentError
	if !errors.As(err, &failure) {
		t.Fatalf("a missing component is a component error, got %v", err)
	}
	assertEqual(t, failure.Err, error(&MissingComponentError{Component: "missing-thing"}), "names the component")
	assertEqual(t, failure.Location.Line, uint32(1), "points at the tag")
}

func TestMalformedLoopsFailLikeLaravel(t *testing.T) {
	_, err := Compile("@foreach($items)\n@endforeach", "", environment(t, false), fixture(t))
	var malformed *MalformedError
	if !errors.As(err, &malformed) || malformed.Directive != "foreach" {
		t.Errorf("a @foreach without `as` is malformed, got %v", err)
	}
}

func TestLivewireComponentsAndWireDirectivesAreCollected(t *testing.T) {
	type keyed struct {
		key  *string
		line uint32
	}
	references := compileFixture(t, fixturePath(t, "livewire", "tags.blade.php"), true).References().Livewire
	var keys []keyed
	var names []LivewireName
	for _, reference := range references {
		keys = append(keys, keyed{reference.Key, reference.Location.Line})
		names = append(names, reference.Component)
	}
	assertEqual(t, keys, []keyed{
		{new("'counter-main'"), 2},
		{new("'list-'.e($listId).''"), 3},
		{new("$range"), 7},
		{nil, 8},
		{nil, 9},
		{nil, 15},
	}, "livewire keys and lines")
	assertEqual(t, names, []LivewireName{
		{LivewireLiteral, "counter"},
		{LivewireLiteral, "todo-list"},
		{LivewireLiteral, "stats-panel"},
		{LivewireDynamic, "$dynamicName"},
		{LivewireDynamic, "$widget"},
		{LivewireLiteral, "admin.users-table"},
	}, "every Livewire component reference in template order")
	assertEqual(t, references[0].Arguments, LivewireArguments(AttributeArguments{
		{Name: "count", Value: AttributeValue{Kind: AttributeExpression, Text: "$start"}},
		{Name: "label", Value: AttributeValue{Kind: AttributeLiteral, Text: "'Clicks'"}},
	}), "livewire tag attributes")
}

func TestWireDirectivesNameTheMembersTheyUse(t *testing.T) {
	type wire struct {
		name       string
		kind       WireKind
		references []WireReference
	}
	read := func(path ...string) WireReference { return WireReference{Path: path, Invocation: InvocationRead} }
	call := func(path ...string) WireReference { return WireReference{Path: path, Invocation: InvocationCall} }
	directives := compileFixture(t, fixturePath(t, "livewire", "directives.blade.php"), true).References().Wire
	var found []wire
	for _, directive := range directives {
		found = append(found, wire{directive.Name, directive.Kind, directive.References})
	}
	assertEqual(t, found, []wire{
		{"click", WireAction, []WireReference{read("increment")}},
		{"click", WireAction, []WireReference{call("save"), read("item", "id")}},
		{"submit", WireAction, []WireReference{read("submitForm")}},
		{"model", WireModel, []WireReference{read("form", "email")}},
		{"loading", WireOther, nil},
		{"target", WireTarget, []WireReference{read("save"), read("submitForm")}},
		{"poll", WireAction, []WireReference{read("refreshStats")}},
		{"init", WireAction, []WireReference{read("loadData")}},
		{"show", WireReactive, []WireReference{read("isOpen")}},
		{"text", WireReactive, []WireReference{read("$parent", "count")}},
		{"click", WireAction, []WireReference{call("$set")}},
		{"click", WireAction, []WireReference{read("$refresh")}},
	}, "wire directives with the members they name")
	assertEqual(t, directives[1].Modifiers, []string{"prevent"}, "wire:click.prevent modifiers")
}

func TestViewsResolveToFilesLikeTheFileViewFinder(t *testing.T) {
	views := NewViews([]string{"/app/resources/views"})
	views.AddNamespace("mail", "/app/vendor/mail")
	candidates, err := views.Candidates("emails.welcome")
	must(t, err)
	assertEqual(t, candidates, []string{
		"/app/resources/views/emails/welcome.blade.php",
		"/app/resources/views/emails/welcome.php",
		"/app/resources/views/emails/welcome.css",
		"/app/resources/views/emails/welcome.html",
	}, "dot names become paths under each view path")
	hinted, err := views.Candidates("mail::html.button")
	must(t, err)
	assertEqual(t, hinted[0], "/app/vendor/mail/html/button.blade.php", "hinted names use the namespace paths")
	for _, failure := range []struct {
		name string
		want error
	}{
		{"unknown::x", &UnknownHintError{Hint: "unknown"}},
		{"a::b::c", &InvalidViewNameError{Name: "a::b::c"}},
	} {
		_, err := views.Candidates(failure.name)
		assertEqual(t, err, failure.want, failure.name+" is rejected")
	}
	local := NewViews([]string{fixturePath(t, "views")})
	found, err := local.Find("components.menu.index", fixture(t))
	must(t, err)
	assertEqual(t, found, fixturePath(t, "views", "components", "menu", "index.blade.php"), "find returns the first existing candidate")
}

func TestComponentsResolveLikeTheComponentTagCompiler(t *testing.T) {
	env := environment(t, false)
	lookup := fixture(t)
	for _, resolution := range []struct {
		name string
		want ComponentTarget
	}{
		{"forms.input", ComponentTarget{Kind: ComponentClass, Name: `App\View\Components\Forms\Input`}},
		{"panel", ComponentTarget{Kind: ComponentView, Name: "components.panel"}},
		{"menu", ComponentTarget{Kind: ComponentView, Name: "components.menu.index"}},
		{"mail::message", ComponentTarget{Kind: ComponentMail, Name: "mail::message"}},
	} {
		target, err := env.Components.Resolve(resolution.name, env.Views, lookup)
		must(t, err)
		assertEqual(t, target, resolution.want, resolution.name+" resolution")
	}
	nested := fixtureLookup{classes: map[string][]string{`App\View\Components\Table\Table`: nil, "Unrelated": nil}}
	table, err := env.Components.Resolve("table", env.Views, nested)
	must(t, err)
	assertEqual(t, table, ComponentTarget{Kind: ComponentClass, Name: `App\View\Components\Table\Table`}, "a self-named nested class is found")

	aliased := NewComponents(`App\`)
	aliased.Component(`App\View\Components\Missing`, "gone", "")
	_, err = aliased.Resolve("gone", env.Views, lookup)
	assertEqual(t, err, error(&MissingAliasError{Alias: `App\View\Components\Missing`, Component: "gone"}), "an alias to nothing fails like Laravel")

	generated := NewComponents(`App\`)
	generated.Component(`App\View\Components\Forms\DatePicker`, "", "")
	generated.Component(`Vendor\Ui\FancyButton`, "", "ui")
	for _, derived := range []struct {
		name  string
		class string
	}{
		{"forms:date-picker", `App\View\Components\Forms\DatePicker`},
		{"ui-fancy-button", `Vendor\Ui\FancyButton`},
	} {
		_, err := generated.Resolve(derived.name, env.Views, fixtureLookup{classes: map[string][]string{derived.class: nil}})
		if err != nil {
			t.Errorf("derived alias %s does not resolve: %v", derived.name, err)
		}
	}
}

type treeLookup struct {
	files   map[string]*string
	classes []string
}

func (t treeLookup) Class(name string) (ClassShape, bool) {
	return ClassShape{}, slices.Contains(t.classes, name)
}

func (t treeLookup) Entry(path string) (Entry, bool) {
	contents, ok := t.files[path]
	if !ok {
		return File, false
	}
	if contents == nil {
		return Directory, true
	}
	return File, true
}

func (t treeLookup) Contents(path string) (string, bool) {
	contents := t.files[path]
	if contents == nil {
		return "", false
	}
	return *contents, true
}

func TestLivewireComponentsResolveLikeLivewire4(t *testing.T) {
	finder := NewLivewireFinder(`App\Livewire`)
	finder.AddLocation("/app/resources/views/components", "")
	finder.AddNamespace("admin", "/app/modules/admin", `Modules\Admin\Livewire`)
	single := "<?php\n\nuse Livewire\\Component;\n\nnew #[Layout('app')] class extends Component {\n    public $count = 0;\n};\n?>\n<div>{{ $count }}</div>\n"
	tree := treeLookup{
		files: map[string]*string{
			"/app/resources/views/components/\u26A1counter.blade.php":      new(single),
			"/app/resources/views/components/post/editor":                  nil,
			"/app/resources/views/components/post/editor/editor.php":       new(""),
			"/app/resources/views/components/post/editor/editor.blade.php": new(""),
			"/app/resources/views/components/plain.blade.php":              new("<div></div>"),
		},
		classes: []string{`App\Livewire\Dashboard\Stats`, `App\Livewire\Settings\Index`, `Modules\Admin\Livewire\UsersTable`},
	}
	for _, resolution := range []struct {
		name  string
		want  LivewireTarget
		found bool
	}{
		{"dashboard.stats", LivewireTarget{Kind: LivewireClass, Name: `App\Livewire\Dashboard\Stats`}, true},
		{"settings", LivewireTarget{Kind: LivewireClass, Name: `App\Livewire\Settings\Index`}, true},
		{"admin::users-table", LivewireTarget{Kind: LivewireClass, Name: `Modules\Admin\Livewire\UsersTable`}, true},
		{"counter", LivewireTarget{Kind: LivewireSingleFile, Name: "/app/resources/views/components/\u26A1counter.blade.php"}, true},
		{"post/editor", LivewireTarget{Kind: LivewireMultiFile, Name: "/app/resources/views/components/post/editor"}, true},
		{"plain", LivewireTarget{}, false},
	} {
		target, found := finder.Resolve(resolution.name, tree)
		assertEqual(t, found, resolution.found, resolution.name+" is found")
		assertEqual(t, target, resolution.want, resolution.name+" resolution")
	}
	for _, detection := range []struct {
		contents string
		want     bool
	}{
		{single, true},
		{"<?php $x = new Foo; ?>", false},
	} {
		assertEqual(t, IsSingleFileComponent(detection.contents), detection.want, "single-file detection of "+detection.contents)
	}
}

func TestInvalidDirectiveNamesAreRejected(t *testing.T) {
	var directives Directives
	for _, registration := range []struct {
		name  string
		valid bool
	}{
		{"bad-name", false},
		{"pkg::name", true},
	} {
		err := directives.Directive(registration.name, OpaqueHandler{})
		assertEqual(t, err == nil, registration.valid, registration.name+" validity")
	}
}

func TestEchoSettingsChangeTheEchoFormat(t *testing.T) {
	env := environment(t, false)
	env.Echo = EchoNotDoubleEncoded
	env.Stringables = StringablesRegistered
	assertEqual(t, compileSource(t, "{{ $a }}", "", env).PHP(),
		"<?php $__bladeCompiler = app('blade.compiler'); ?><?php echo e($__bladeCompiler->applyEchoHandler($a), false); ?>",
		"withoutDoubleEncoding and stringable handlers")
}

func TestOnceWithoutAnIDGetsADeterministicUniqueID(t *testing.T) {
	template := "@once\na\n@endonce\n@once\nb\n@endonce\n@pushOnce('scripts')\nc\n@endPushOnce\n"
	first := compileSource(t, template, "", environment(t, false)).PHP()
	second := compileSource(t, template, "", environment(t, false)).PHP()
	assertEqual(t, first, second, "ids are stable across compiles")
	marker := "hasRenderedOnce('"
	var ids []string
	for rest := first; ; {
		at := strings.Index(rest, marker)
		if at < 0 {
			break
		}
		rest = rest[at+len(marker):]
		ids = append(ids, rest[:36])
	}
	if len(ids) != 3 {
		t.Fatalf("every once block gets an id, got %v", ids)
	}
	if ids[0] == ids[1] || ids[1] == ids[2] {
		t.Errorf("ids are unique per block: %v", ids)
	}
	for _, id := range ids {
		var groups []int
		for group := range strings.SplitSeq(id, "-") {
			groups = append(groups, len(group))
		}
		assertEqual(t, groups, []int{8, 4, 4, 4, 12}, id+" is shaped like a UUID")
	}
	elsewhere := compileSource(t, template, "/srv/app/resources/views/other.blade.php", environment(t, false)).PHP()
	if first == elsewhere {
		t.Error("ids differ between views")
	}
}

func TestShortOpenTagsFollowTheIniSetting(t *testing.T) {
	template := "{{ $a }}<? echo '{{ $b }}' ?>{{ $c }}"
	for _, setting := range []struct {
		tags ShortOpenTag
		want string
	}{
		{ShortOpenTagDisabled, "<?php echo e($a); ?><? echo '<?php echo e($b); ?>' ?><?php echo e($c); ?>"},
		{ShortOpenTagEnabled, "<?php echo e($a); ?><? echo '{{ $b }}' ?><?php echo e($c); ?>"},
	} {
		env := environment(t, false)
		env.ShortOpenTag = setting.tags
		assertEqual(t, compileSource(t, template, "", env).PHP(), setting.want, "short_open_tag setting")
	}
}

func TestLocationsOutsideTheOutputAreAbsent(t *testing.T) {
	compiled := compileSource(t, "{{ $a }}", "", environment(t, false))
	if _, ok := compiled.Locate(len(compiled.PHP())); ok {
		t.Error("past the end has no origin")
	}
	if _, ok := compiled.Locate(0); !ok {
		t.Error("the first byte has an origin")
	}
}

func TestWireAttributesInsideVerbatimBlocksAreReported(t *testing.T) {
	type named struct {
		member string
		line   uint32
	}
	template := "@verbatim\n<button wire:click=\"refresh\">{{ raw }}</button>\n@endverbatim\n{{-- <a wire:click=\"hidden\"> --}}\n"
	var names []named
	for _, wire := range compileSource(t, template, "", environment(t, true)).References().Wire {
		names = append(names, named{wire.References[0].Path[0], wire.Location.Line})
	}
	assertEqual(t, names, []named{{"refresh", 2}}, "verbatim markup is rendered, comments are not")
}

func TestRegisteredComponentsResolveThroughTheirRegistrations(t *testing.T) {
	lookup := fixture(t)
	views := NewViews([]string{fixturePath(t, "views")})
	views.AddNamespace("ui", fixturePath(t, "views"))
	components := NewComponents(`App\`)
	components.AnonymousComponentNamespace("components/menu", "nav")
	for _, resolution := range []struct {
		name string
		want ComponentTarget
	}{
		{"nav::index", ComponentTarget{Kind: ComponentView, Name: "components.menu.index"}},
		{"ui::panel", ComponentTarget{Kind: ComponentView, Name: "ui::components.panel"}},
	} {
		target, err := components.Resolve(resolution.name, views, lookup)
		must(t, err)
		assertEqual(t, target, resolution.want, resolution.name+" resolution")
	}
	finder := NewLivewireFinder(`App\Livewire`)
	finder.AddClassComponent("checkout", `\Shop\Livewire\Checkout`)
	finder.AddClassComponent("", `Shop\Livewire\Cart`)
	tree := treeLookup{classes: []string{`Shop\Livewire\Checkout`}}
	for _, resolution := range []struct {
		name  string
		want  LivewireTarget
		found bool
	}{
		{"checkout", LivewireTarget{Kind: LivewireClass, Name: `Shop\Livewire\Checkout`}, true},
		{"missing", LivewireTarget{}, false},
	} {
		target, found := finder.Resolve(resolution.name, tree)
		assertEqual(t, found, resolution.found, resolution.name+" is found")
		assertEqual(t, target, resolution.want, resolution.name+" resolution")
	}
}
