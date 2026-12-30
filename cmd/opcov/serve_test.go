package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stubbedev/phpkit/plugins/laravel/discovery"

	"github.com/stubbedev/opcov/internal/local"
)

const (
	runtimeVariable  = "XDG_RUNTIME_DIR"
	runtimePattern   = "opcov-run"
	serveStartup     = 30 * time.Second
	servePoll        = 20 * time.Millisecond
	settle           = time.Second
	stoppedOutput    = "opcov serve stopped\n"
	notRunningOutput = "opcov serve is not running\n"
	idleLog          = "opcov serve: stopping after 1s without a query"
	analysedLog      = "analysed"
	updatedLog       = "updated"
	rebuiltLog       = "rebuilt"
	servedKey        = "served"
	analysedKey      = "analysed"
	consumersKey     = "consumers"
	pathKey          = "path"
	receivers        = "app/Uses/Receivers.php"
	ledgerTarget     = `method App\Services\Ledger::record`
	ordersTarget     = `method App\Http\Controllers\OrderController::index`
	unresolvedKey    = "unresolved"
	viewsFixture     = "../../testdata/projects/views"
	testingFixture   = "../../testdata/projects/testing_edges"
	renderCall       = "        $report->render();\n"
	composerFile     = "composer.json"
	otherVersion     = "0.0.0-other"
	newSource        = "app/Uses/Fresh.php"
	newSourceCode    = "<?php\n\nnamespace App\\Uses;\n\nuse App\\Services\\Report;\n\nfinal class Fresh\n{\n    public function run(Report $report): void\n    {\n        $report->render();\n    }\n}\n"
	ledgerTest       = "tests/Unit/ReportTest.php"
	ledgerSource     = "<?php\n\nnamespace Tests\\Unit;\n\nuse App\\Services\\Report;\n\nfinal class ReportTest\n{\n    public function test_renders(Report $report): void\n    {\n        $report->render();\n    }\n}\n"
	routedFixture    = "../../testdata/projects/routes"
	routesFile       = "routes.json"
	auditTarget      = `method App\Services\Audit::record`
	routesKey        = "routes"
	memberKey        = "member"
	methodsKey       = "methods"
	uriKey           = "uri"
	longDirectory    = 120
	tooLongSocket    = "is longer than a Unix socket allows; set " + runtimeVariable + " to a short private directory"
	asKey            = "as"
	parametersKey    = "parameters"
	unexpandedRoutes = `[{"domain": null, "method": "GET|HEAD", "uri": "feed", "name": null, "action": "Closure", "middleware": ["web"]}]`
	rustSocketName   = "serve.sock"
	rustSocketPrefix = "opcov-"
	rustSocketSuffix = ".sock"
	rustDigestBytes  = 8
	rustReply        = "{\"error\":\"not a Go client\"}\n"
	devManifest      = "{\"autoload\": {\"psr-4\": {\"App\\\\\": \"app/\"}}, \"autoload-dev\": {\"psr-4\": {\"Tests\\\\\": \"tests/\"}}}\n"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type server struct {
	log  *syncBuffer
	code *int
	done chan struct{}
}

func startServe(t *testing.T, root string, extra ...string) server {
	t.Helper()
	runtime := os.Getenv(runtimeVariable)
	s := server{log: &syncBuffer{}, code: new(int), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		*s.code = run(append([]string{serveName, "--root", root}, extra...), testVersion, streams{in: strings.NewReader(""), out: &bytes.Buffer{}, err: s.log})
	}()
	deadline := time.Now().Add(serveStartup)
	for !strings.Contains(s.log.String(), analysedLog) {
		entries, _ := os.ReadDir(runtime)
		if time.Now().After(deadline) {
			t.Fatalf("opcov serve did not listen and warm up: %d entries in %s, log:\n%s", len(entries), runtime, s.log.String())
		}
		select {
		case <-s.done:
			t.Fatalf("opcov serve exited with %d before it listened:\n%s", *s.code, s.log.String())
		case <-time.After(servePoll):
		}
	}
	t.Cleanup(func() { stopServe(t, root, s) })
	return s
}

func stopServe(t *testing.T, root string, s server) {
	t.Helper()
	select {
	case <-s.done:
		return
	default:
	}
	if got := runOpcov(serveName, "--root", root, "--stop"); got.stdout != stoppedOutput {
		t.Errorf("serve --stop wrote %q, %q", got.stdout, got.stderr)
	}
	<-s.done
	if *s.code != exitOK {
		t.Errorf("opcov serve exited with %d:\n%s", *s.code, s.log.String())
	}
}

func (s server) waitFor(t *testing.T, text string) {
	t.Helper()
	deadline := time.Now().Add(serveStartup)
	for !strings.Contains(s.log.String(), text) {
		if time.Now().After(deadline) {
			t.Fatalf("opcov serve did not log %q:\n%s", text, s.log.String())
		}
		time.Sleep(servePoll)
	}
}

func consumersJSON(t *testing.T, root string, extra ...string) map[string]any {
	t.Helper()
	return searchJSON(t, append([]string{consumersName, "--root", root, "--target", renderTarget}, extra...)...)
}

func searchJSON(t *testing.T, args ...string) map[string]any {
	t.Helper()
	got := runOpcov(append(args, "--format", formatJSON)...)
	if got.code != exitOK {
		t.Fatalf("%v exits %d: %s", args, got.code, got.stderr)
	}
	var answer map[string]any
	if err := json.Unmarshal([]byte(got.stdout), &answer); err != nil {
		t.Fatalf("%v: %v in %s", args, err, got.stdout)
	}
	return answer
}

func withoutOrigin(answer map[string]any) map[string]any {
	stripped := maps.Clone(answer)
	delete(stripped, servedKey)
	delete(stripped, analysedKey)
	return stripped
}

func expectServedLikeInProcess(t *testing.T, root string, extra ...string) map[string]any {
	t.Helper()
	served := consumersJSON(t, root, extra...)
	if served[servedKey] != true {
		t.Fatalf("the server does not answer %v: %v", extra, served)
	}
	alone := consumersJSON(t, root, append(extra, "--"+argNoServe)...)
	if alone[servedKey] != false {
		t.Fatalf("--no-serve is answered by the server: %v", alone)
	}
	if !reflect.DeepEqual(withoutOrigin(served), withoutOrigin(alone)) {
		t.Errorf("served %v\nin process %v", served, alone)
	}
	return served
}

func servedProject(t *testing.T) string {
	t.Helper()
	isolateRuntime(t)
	return consumersProject(t)
}

func isolateRuntime(t *testing.T) {
	t.Helper()
	runtime, err := os.MkdirTemp("", runtimePattern)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(runtime); err != nil {
			t.Error(err)
		}
	})
	t.Setenv(runtimeVariable, runtime)
}

func TestARunningServerAnswersLikeASearchInProcessAndFollowsEdits(t *testing.T) {
	root := servedProject(t)
	s := startServe(t, root)
	expectServedLikeInProcess(t, root)
	edited := filepath.Join(root, receivers)
	writeFile(t, edited, strings.Replace(readFile(t, edited), renderCall, "\n\n"+renderCall, 1))
	s.waitFor(t, updatedLog+" "+receivers)
	after := expectServedLikeInProcess(t, root)
	first := after[consumersKey].([]any)[0].(map[string]any)
	if first[pathKey] != receivers || first["last"] != float64(26) {
		t.Errorf("the edit is not seen: %v", first)
	}
	stopServe(t, root, s)
	if answer := consumersJSON(t, root); answer[servedKey] != false {
		t.Errorf("without a server the search runs in process: %v", answer)
	}
}

func TestTestsIndexTheAutoloadDevSourcesServedAndInProcessAlike(t *testing.T) {
	root := servedProject(t)
	writeFile(t, filepath.Join(root, composerFile), devManifest)
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, ledgerTest)), directoryMode); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, ledgerTest), ledgerSource)
	startServe(t, root)
	tested := expectServedLikeInProcess(t, root, "--"+argTests)
	if !consumerIn(tested, ledgerTest) {
		t.Errorf("--tests searches the autoload-dev sources: %v", tested)
	}
	production := expectServedLikeInProcess(t, root)
	if consumerIn(production, ledgerTest) {
		t.Errorf("without --tests the autoload-dev sources are not searched: %v", production)
	}
}

func consumerIn(answer map[string]any, path string) bool {
	for _, c := range answer[consumersKey].([]any) {
		if c.(map[string]any)[pathKey] == path {
			return true
		}
	}
	return false
}

func TestReadingOrTouchingFilesThroughALinkedRootNeitherRebuildsNorUpdatesTheIndex(t *testing.T) {
	project := servedProject(t)
	root := filepath.Join(filepath.Dir(project), "linked")
	if err := os.Symlink(project, root); err != nil {
		t.Fatal(err)
	}
	s := startServe(t, root)
	for _, path := range []string{composerFile, "vendor/composer/autoload_psr4.php", receivers} {
		readFile(t, filepath.Join(root, path))
	}
	now := time.Now()
	if err := os.Chtimes(filepath.Join(root, composerFile), now, now); err != nil {
		t.Fatal(err)
	}
	if answer := consumersJSON(t, root); answer[servedKey] != true {
		t.Fatalf("the server does not answer: %v", answer)
	}
	time.Sleep(settle)
	if logged := s.log.String(); strings.Contains(logged, rebuiltLog) || strings.Contains(logged, updatedLog) {
		t.Errorf("reading or touching changed the index:\n%s", logged)
	}
}

func TestAnIdleServerStopsAndAStopWithoutOneSaysSo(t *testing.T) {
	root := servedProject(t)
	log := &syncBuffer{}
	code := run([]string{serveName, "--root", root, "--" + argIdleTimeout, "1"}, testVersion, streams{in: strings.NewReader(""), out: &bytes.Buffer{}, err: log})
	if code != exitOK || !strings.Contains(log.String(), idleLog) {
		t.Errorf("exit %d, log:\n%s", code, log.String())
	}
	if got := runOpcov(serveName, "--root", root, "--stop"); got.code != exitOK || got.stdout != notRunningOutput {
		t.Errorf("serve --stop without a server: exit %d, %q, %q", got.code, got.stdout, got.stderr)
	}
}

func TestANewSourceRebuildsTheServedIndex(t *testing.T) {
	root := servedProject(t)
	s := startServe(t, root)
	writeFile(t, filepath.Join(root, newSource), newSourceCode)
	s.waitFor(t, newSource+" is not an indexed project source")
	if answer := expectServedLikeInProcess(t, root); !consumerIn(answer, newSource) {
		t.Errorf("the new source is not searched: %v", answer)
	}
}

func TestAServerWatchesTheScriptDirectoriesARebuildFinds(t *testing.T) {
	root := servedProject(t)
	s := startServe(t, root)
	script := filepath.Join(root, "extra", "web.php")
	if err := os.MkdirAll(filepath.Dir(script), directoryMode); err != nil {
		t.Fatal(err)
	}
	writeFile(t, script, "<?php\n\n(new \\App\\Services\\Report())->render();\n")
	bootstrap := filepath.Join(root, "bootstrap", "app.php")
	writeFile(t, bootstrap, strings.Replace(readFile(t, bootstrap), "<?php\n", "<?php\n\nrequire __DIR__.'/../extra/web.php';\n", 1))
	s.waitFor(t, rebuiltLog)
	writeFile(t, script, "<?php\n\n\n(new \\App\\Services\\Report())->render();\n")
	s.waitFor(t, "extra/web.php")
}

func TestAServerRebuildsForADiscoveryCacheTheApplicationWrites(t *testing.T) {
	root := servedProject(t)
	cache := filepath.Join(root, filepath.FromSlash(discovery.EventsCache))
	if err := os.MkdirAll(filepath.Dir(cache), directoryMode); err != nil {
		t.Fatal(err)
	}
	s := startServe(t, root)
	writeFile(t, cache, "<?php\n\nreturn [];\n")
	s.waitFor(t, discovery.EventsCache+" changed")
}

func copiedServed(t *testing.T, fixture string) string {
	t.Helper()
	isolateRuntime(t)
	root := filepath.Join(t.TempDir(), filepath.Base(fixture))
	copyProject(t, fixture, root)
	return root
}

func TestAServerListsUnresolvedLoadsAndRebuildsForANewScriptInADirectoryItLoads(t *testing.T) {
	root := copiedServed(t, scriptsFixture)
	search := []string{consumersName, "--root", root, "--target", ledgerTarget}
	s := startServe(t, root)
	served, alone := searchJSON(t, search...), searchJSON(t, append(search, "--"+argNoServe)...)
	if served[servedKey] != true || !reflect.DeepEqual(withoutOrigin(served), withoutOrigin(alone)) {
		t.Errorf("served %v\nin process %v", served, alone)
	}
	if second := alone[unresolvedKey].([]any)[1].(map[string]any); second[pathKey] != "routes/web.php" {
		t.Errorf("unresolved loads: %v", alone[unresolvedKey])
	}
	writeFile(t, filepath.Join(root, "routes", "modules", "gamma.php"), "<?php\n\nApp\\Services\\Ledger::record('gamma');\n")
	s.waitFor(t, rebuiltLog)
	expectText(t, runOpcov(search...).stdout, "routes/modules/gamma.php:3-3")
}

func TestAServerRebuildsForANewTemplateInANewViewDirectory(t *testing.T) {
	root := copiedServed(t, viewsFixture)
	s := startServe(t, root)
	template := filepath.Join("resources", "views", "fresh", "added.blade.php")
	path := filepath.Join(root, template)
	if err := os.MkdirAll(filepath.Dir(path), directoryMode); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, "<div></div>\n")
	s.waitFor(t, filepath.ToSlash(template)+" is not an indexed project source")
}

func TestAServerReadsTheRouteTableOfAQueryInPlaceOfTheRouteScripts(t *testing.T) {
	root := copiedServed(t, testingFixture)
	manifest := filepath.Join(root, composerFile)
	writeFile(t, manifest, replacedIn(t, readFile(t, manifest), `"App\\": "app/"`, `"App\\": "app/", "Tests\\": "tests/"`))
	search := []string{consumersName, "--root", root, "--target", ordersTarget}
	routed := append(slices.Clone(search), "--"+argRoutes, filepath.Join(root, routesFile))
	startServe(t, root)
	served := searchJSON(t, routed...)
	if served[servedKey] != true {
		t.Fatalf("the server does not answer: %v", served)
	}
	if alone := searchJSON(t, append(routed, "--"+argNoServe)...); !reflect.DeepEqual(withoutOrigin(served), withoutOrigin(alone)) {
		t.Errorf("served %v\nin process %v", served, alone)
	}
	if scripted := searchJSON(t, append(search, "--"+argNoServe)...); reflect.DeepEqual(scripted[consumersKey], served[consumersKey]) {
		t.Errorf("the listed routes name no route orders.index, so only the scripts connect the test that requests it: %v", served[consumersKey])
	}
}

func TestAServerRefusesAClientOfAnotherVersion(t *testing.T) {
	root := servedProject(t)
	startServe(t, root)
	var stdout, stderr bytes.Buffer
	code := run([]string{consumersName, "--root", root, "--target", renderTarget}, otherVersion, streams{in: strings.NewReader(""), out: &stdout, err: &stderr})
	want := "opcov serve: opcov serve " + testVersion + " cannot answer opcov " + otherVersion + ": restart opcov serve\n"
	if code != exitFailed || stderr.String() != want {
		t.Errorf("exit %d, stderr %q; want %q", code, stderr.String(), want)
	}
}

func enteredRoutes(t *testing.T, answer map[string]any) []string {
	t.Helper()
	var lines []string
	for _, entered := range answer[routesKey].([]any) {
		e := entered.(map[string]any)
		for _, route := range e[routesKey].([]any) {
			r := route.(map[string]any)
			parameters, err := json.Marshal(r[parametersKey])
			if err != nil {
				t.Fatal(err)
			}
			lines = append(lines, fmt.Sprintf("%s %s %s as %s %s", e[memberKey], r[methodsKey].([]any)[0], r[uriKey], r[asKey], parameters))
		}
	}
	return lines
}

func TestARunningServerListsTheRoutesThatEnterEachConsumerLikeASearchInProcess(t *testing.T) {
	root := copiedServed(t, routedFixture)
	startServe(t, root)
	search := []string{consumersName, "--root", root, "--target", auditTarget, "--" + argRoutes, filepath.Join(root, routesFile)}
	served := searchJSON(t, search...)
	if served[servedKey] != true {
		t.Fatalf("the server does not answer: %v", served)
	}
	want := []string{
		`method App\Http\Controllers\PostController::update PUT posts/{post} as action null`,
		`method App\Http\Middleware\Authenticate::terminate GET posts/{post} as middleware []`,
		`method App\Http\Middleware\Authenticate::terminate PUT posts/{post} as middleware ["sanctum"]`,
	}
	if got := enteredRoutes(t, served); !slices.Equal(got, want) {
		t.Errorf("entered by\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	alone := searchJSON(t, append(search, "--"+argNoServe)...)
	if !reflect.DeepEqual(withoutOrigin(served), withoutOrigin(alone)) {
		t.Errorf("served %v\nin process %v", served, alone)
	}
	text := runOpcov(append(search, "--"+argNoServe)...)
	wantText := "entered by routes:\n" +
		"  method App\\Http\\Controllers\\PostController::update\tPUT posts/{post} (action)\n" +
		"  method App\\Http\\Middleware\\Authenticate::terminate\tGET|HEAD posts/{post} (middleware)\n" +
		"  method App\\Http\\Middleware\\Authenticate::terminate\tPUT posts/{post} (middleware with sanctum)\n"
	if text.code != exitOK || !strings.Contains(text.stdout, wantText) {
		t.Errorf("exit %d, stdout:\n%s\nstderr: %s", text.code, text.stdout, text.stderr)
	}
}

func TestAServerStartedWithRoutesListsThemForAQueryThatPassesNone(t *testing.T) {
	root := copiedServed(t, routedFixture)
	startServe(t, root, "--"+argRoutes, filepath.Join(root, routesFile))
	search := []string{consumersName, "--root", root, "--target", auditTarget}
	served := searchJSON(t, search...)
	if served[servedKey] != true {
		t.Fatalf("the server does not answer: %v", served)
	}
	want := []string{
		`method App\Http\Controllers\PostController::update PUT posts/{post} as action null`,
		`method App\Http\Middleware\Authenticate::terminate GET posts/{post} as middleware []`,
		`method App\Http\Middleware\Authenticate::terminate PUT posts/{post} as middleware ["sanctum"]`,
	}
	if got := enteredRoutes(t, served); !slices.Equal(got, want) {
		t.Errorf("entered by\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if alone := searchJSON(t, append(search, "--"+argNoServe)...); len(enteredRoutes(t, alone)) > 0 {
		t.Errorf("a search in process without routes lists %v", enteredRoutes(t, alone))
	}
}

func TestConsumersRefusesRoutesWhoseMiddlewareNamesNoClass(t *testing.T) {
	root := filepath.Join(t.TempDir(), filepath.Base(routedFixture))
	copyProject(t, routedFixture, root)
	routes := filepath.Join(root, routesFile)
	writeFile(t, routes, unexpandedRoutes)
	got := runOpcov(consumersName, "--root", root, "--target", auditTarget, "--"+argRoutes, routes, "--"+argNoServe)
	want := "cannot read the routes " + routes + ": the route GET|HEAD feed runs the middleware \"web\", which names no class"
	if got.code != exitFailed || !strings.HasPrefix(got.stderr, want) {
		t.Errorf("exit %d, stderr %q; want it to start with %q", got.code, got.stderr, want)
	}
}

func shortProject(t *testing.T) string {
	t.Helper()
	parent, err := os.MkdirTemp("", runtimePattern)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(parent); err != nil {
			t.Error(err)
		}
	})
	root := filepath.Join(parent, filepath.Base(consumersFixture))
	copyProject(t, consumersFixture, root)
	return root
}

func rustSocketPath(t *testing.T, root string) string {
	t.Helper()
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	runtime := os.Getenv(runtimeVariable)
	if runtime == "" {
		return local.Path(canonical, rustSocketName)
	}
	digest := sha256.Sum256([]byte(canonical))
	return filepath.Join(runtime, rustSocketPrefix+hex.EncodeToString(digest[:rustDigestBytes])+rustSocketSuffix)
}

func TestAGoClientLeavesARustServerAlone(t *testing.T) {
	for _, tc := range []struct {
		name    string
		runtime bool
	}{{"runtime directory", true}, {"project directory", false}} {
		t.Run(tc.name, func(t *testing.T) {
			isolateRuntime(t)
			root := shortProject(t)
			if !tc.runtime {
				t.Setenv(runtimeVariable, "")
			}
			socket := rustSocketPath(t, root)
			if err := local.CreateParent(socket); err != nil {
				t.Fatal(err)
			}
			listener, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			var accepted sync.WaitGroup
			connections := 0
			accepted.Go(func() {
				for {
					conn, err := listener.Accept()
					if err != nil {
						return
					}
					connections++
					_, _ = conn.Write([]byte(rustReply))
					_ = conn.Close()
				}
			})
			if answer := consumersJSON(t, root); answer[servedKey] != false {
				t.Errorf("the Go client was answered by the Rust socket: %v", answer)
			}
			if got := runOpcov(serveName, "--root", root, "--stop"); got.code != exitOK || got.stdout != notRunningOutput {
				t.Errorf("serve --stop beside a Rust server: exit %d, %q, %q", got.code, got.stdout, got.stderr)
			}
			if err := listener.Close(); err != nil {
				t.Fatal(err)
			}
			accepted.Wait()
			if connections != 0 {
				t.Errorf("the Go client connected to the Rust socket %d times", connections)
			}
		})
	}
}

func TestARunningServerDescribesAChangeLikeAGraphInProcess(t *testing.T) {
	root := servedProject(t)
	s := startServe(t, root)
	report := filepath.Join(root, graphReportPath)
	source := readFile(t, report)
	if lines := strings.Split(source, "\n"); lines[21] != "        return '';" {
		t.Fatalf("the fixture's render returns on line 22, not %q", lines[21])
	}
	writeFile(t, report, strings.Replace(source, "        return '';", "        return 'served';", 1))
	diff := filepath.Join(t.TempDir(), "render.diff")
	writeFile(t, diff, "--- a/app/Services/Report.php\n+++ b/app/Services/Report.php\n@@ -22 +22 @@\n-        return '';\n+        return 'served';\n")
	for _, format := range []string{formatJSON, formatMarkdown} {
		served := graphWith(t, root, "--diff", diff, "--"+formatLong, format)
		s.waitFor(t, "described a change")
		if alone := graphWith(t, root, "--diff", diff, "--"+formatLong, format, "--"+argNoServe); served != alone {
			t.Errorf("%s: the server's warm head index describes the change as a fresh one does:\nserved\n%s\nin process\n%s", format, served, alone)
		}
	}
}

func TestOnlyServeNeedsASocketPathThatFits(t *testing.T) {
	t.Setenv(runtimeVariable, "")
	root := filepath.Join(t.TempDir(), strings.Repeat("p", longDirectory), filepath.Base(consumersFixture))
	copyProject(t, consumersFixture, root)
	if answer := consumersJSON(t, root); answer[servedKey] != false {
		t.Errorf("consumers searches in process: %v", answer)
	}
	patch := graphBranch(t, root)
	served := runOpcov(graphName, "--root", root, "--diff", patch)
	inProcess := runOpcov(graphName, "--root", root, "--diff", patch, "--"+argNoServe)
	if served.code != exitOK || served.stdout != inProcess.stdout {
		t.Errorf("graph exits %d: %s\nstdout:\n%s\nwant the in-process description:\n%s", served.code, served.stderr, served.stdout, inProcess.stdout)
	}
	refused := runOpcov(serveName, "--root", root)
	if refused.code != exitFailed || !strings.Contains(refused.stderr, tooLongSocket) {
		t.Errorf("serve exits %d, stderr %q; want it to hold %q", refused.code, refused.stderr, tooLongSocket)
	}
}
