package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stubbedev/opcov/internal/canonical/canonicaltest"
	"github.com/stubbedev/opcov/internal/live"
	"github.com/stubbedev/opcov/internal/local"
)

const (
	consumersFixture = "../../testdata/projects/project"
	scriptsFixture   = "../../testdata/projects/scripts"
	renderTarget     = `method App\Services\Report::render`
	settledFiles     = 2100 * time.Millisecond
	rustCacheName    = "index.cache"
	rustCache        = "opcov scan cache 1\n"
	renderDiff       = "diff --git a/app/Services/Report.php b/app/Services/Report.php\n--- a/app/Services/Report.php\n+++ b/app/Services/Report.php\n@@ -21 +21 @@\n-    {\n+    {\n"
)

func consumersProject(t *testing.T) string {
	t.Helper()
	root := filepath.Join(canonicaltest.TempDir(t), filepath.Base(consumersFixture))
	copyProject(t, consumersFixture, root)
	return root
}

func TestConsumersWritesEachFormat(t *testing.T) {
	root := consumersProject(t)
	for _, c := range []struct {
		name   string
		stdin  string
		args   []string
		stdout string
		stderr string
	}{
		{
			name:  "text lists the changed members, the consumers and the uses it could not type",
			args:  []string{"--diff", "-", "--depth", "2"},
			stdin: renderDiff,
			stdout: "changed members:\n" +
				"  app/Services/Report.php:20-23\tmethod App\\Services\\Report::render\n" +
				"consumers:\n" +
				"  app/Uses/Receivers.php:13-24\tmethod App\\Uses\\Receivers::run\t[depth 1] uses method App\\Services\\Report::render\n" +
				"uses opcov could not type, so they are no consumers:\n" +
				"  app/Uses/Receivers.php:21\tmethod App\\Uses\\Receivers::run\tuses method App\\Services\\Report::render: the receiver's type is unknown\n" +
				"consumers: 1 changed member(s), 1 consumer(s), 0 by name, 1 untyped use(s); analysed 30 of 30 project file(s); 53 file(s) indexed, 2 model(s), 1 facade(s)\n",
		},
		{
			name: "json writes the same answer as one object",
			args: []string{"--target", renderTarget, "--format", "json"},
			stdout: `{"changed":[],"consumers":[{"depth":1,"path":"app/Uses/Receivers.php","first":13,"last":24,"member":"method App\\Uses\\Receivers::run","uses":["method App\\Services\\Report::render"],"resolution":"typed"}],` +
				`"unresolved_uses":[{"path":"app/Uses/Receivers.php","line":21,"member":"method App\\Uses\\Receivers::run","target":"method App\\Services\\Report::render","reason":"receiver"}],` +
				`"analysed":30,"untyped":[],"index":{"scanned":53,"sources":30,"models":2,"facades":1},"routes":[],"unresolved":[],"served":false}` + "\n",
		},
		{
			name:   "files lists the typed consumers and counts what it left out on standard error",
			args:   []string{"--target", renderTarget, "--format", "files"},
			stdout: "app/Uses/Receivers.php:13-24\n",
			stderr: "consumers: left out 1 use(s) opcov could not type: their receiver's type or member's name is unknown, so they are no consumers (`opcov consumers` lists them under `uses opcov could not type`)\n",
		},
		{
			name:   "a request and a path limit the search",
			args:   []string{"--request", "-", "--path", "app/Actions", "--format", "files"},
			stdin:  `{"targets": ["method App\\Services\\Report::render"]}`,
			stdout: "",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := runOpcovWith(c.stdin, append([]string{consumersName, "--root", root}, c.args...)...)
			if got.code != exitOK || got.stdout != c.stdout || got.stderr != c.stderr {
				t.Errorf("exit %d\nstdout:\n%s\nstderr:\n%s\nwant stdout:\n%s\nwant stderr:\n%s", got.code, got.stdout, got.stderr, c.stdout, c.stderr)
			}
		})
	}
}

func TestConsumersRefusesInputItCannotRead(t *testing.T) {
	root := consumersProject(t)
	missing := filepath.Join(t.TempDir(), "missing")
	for _, c := range []struct {
		stdin  string
		args   []string
		stderr string
	}{
		{args: []string{"--root", root}, stderr: "no targets: pass --diff, --target or a --request with targets\n"},
		{args: []string{"--root", root, "--target", `method App\Nope`}, stderr: "invalid target \"method App\\\\Nope\": expected `<kind> <Class>::<member>` for method, constant and property, or `<kind> <name>` for function and global-constant\n"},
		{args: []string{"--root", root, "--diff", "-"}, stdin: "@@ -1 +1 @@\n", stderr: "standard input line 1: hunk before a `+++` file header\n"},
		{args: []string{"--root", root, "--depth", "two", "--target", renderTarget}, stderr: "error: invalid value 'two' for '--depth <N>': invalid digit found in string\n\nFor more information, try '--help'.\n\n"},
		{args: []string{"--root", missing, "--target", renderTarget}, stderr: "cannot resolve " + missing + ": No such file or directory (os error 2)\n"},
		{args: []string{"--root", missing, "--target", renderTarget, "--no-serve"}, stderr: "not a composer project: " + filepath.Join(missing, "composer.json") + " does not exist\n"},
	} {
		got := runOpcovWith(c.stdin, append([]string{consumersName}, c.args...)...)
		if got.code != exitFailed || got.stdout != "" || got.stderr != c.stderr {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want exit %d and %q", strings.Join(c.args, " "), got.code, got.stdout, got.stderr, exitFailed, c.stderr)
		}
	}
}

func TestConsumersReusesItsIndexCacheAndRebuildsACorruptOne(t *testing.T) {
	root := consumersProject(t)
	cache := live.CachePath(root)
	search := []string{consumersName, "--root", root, "--target", renderTarget, "--format", "json", "--no-serve"}
	cold := runOpcov(search...)
	if cold.code != exitOK {
		t.Fatalf("exit %d: %s", cold.code, cold.stderr)
	}
	written, err := os.ReadFile(cache)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(cache)
	if err != nil {
		t.Fatal(err)
	}
	if warm := runOpcov(search...); warm != cold {
		t.Errorf("a search from the cache answered %+v, want %+v", warm, cold)
	}
	after, err := os.Stat(cache)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("a search from an unchanged cache rewrote it")
	}
	if err := os.WriteFile(cache, []byte("not an index cache"), fileMode); err != nil {
		t.Fatal(err)
	}
	rebuilt := runOpcov(search...)
	if rebuilt.code != exitOK || rebuilt.stdout != cold.stdout || !strings.Contains(rebuilt.stderr, "opcov: rebuilding the index cache "+cache+", because") {
		t.Errorf("a corrupt cache gave exit %d, stdout %q, stderr %q", rebuilt.code, rebuilt.stdout, rebuilt.stderr)
	}
	rebuiltAt, err := os.Stat(cache)
	if err != nil {
		t.Fatal(err)
	}
	if again := runOpcov(search...); again != cold {
		t.Errorf("a search from the rebuilt cache answered %+v, want %+v", again, cold)
	}
	if replaced, err := os.Stat(cache); err != nil || !replaced.ModTime().Equal(rebuiltAt.ModTime()) {
		t.Errorf("a search from the rebuilt cache rewrote it (%v)", err)
	}
	t.Run("the rebuilt cache has the bytes of the first", func(t *testing.T) {
		if replaced, err := os.ReadFile(cache); err != nil || !bytes.Equal(replaced, written) {
			t.Errorf("the rebuilt cache differs from the first one written (%v)", err)
		}
	})
}

func TestConsumersReusesItsResultsAndRebuildsCorruptOnes(t *testing.T) {
	root := consumersProject(t)
	results := live.ResultsPath(root)
	search := []string{consumersName, "--root", root, "--target", renderTarget, "--format", "json", "--no-serve"}
	time.Sleep(settledFiles)
	cold := runOpcov(search...)
	written, err := os.ReadFile(results)
	if cold.code != exitOK || err != nil {
		t.Fatalf("exit %d, stderr %q, results %v", cold.code, cold.stderr, err)
	}
	before, err := os.Stat(results)
	if err != nil {
		t.Fatal(err)
	}
	if warm := runOpcov(search...); warm != cold {
		t.Errorf("a search from stored results answered %+v, want %+v", warm, cold)
	}
	if after, err := os.Stat(results); err != nil || !os.SameFile(before, after) {
		t.Errorf("a search of an unchanged project rewrote its results (%v)", err)
	}
	written[len(written)/2] ^= 1
	if err := os.WriteFile(results, written, fileMode); err != nil {
		t.Fatal(err)
	}
	rebuilt := runOpcov(search...)
	if rebuilt.code != exitOK || rebuilt.stdout != cold.stdout || !strings.Contains(rebuilt.stderr, "opcov: rebuilding the results cache "+results+", because") {
		t.Errorf("corrupt results gave exit %d, stdout %q, stderr %q", rebuilt.code, rebuilt.stdout, rebuilt.stderr)
	}
	if again := runOpcov(search...); again != cold {
		t.Errorf("a search from the rebuilt results answered %+v, want %+v", again, cold)
	}
}

func TestConsumersLeavesTheRustIndexCacheAlone(t *testing.T) {
	root := consumersProject(t)
	rust := local.Path(root, rustCacheName)
	if err := local.CreateParent(rust); err != nil {
		t.Fatal(err)
	}
	writeFile(t, rust, rustCache)
	got := runOpcov(consumersName, "--root", root, "--target", renderTarget, "--no-serve")
	if got.code != exitOK || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q", got.code, got.stderr)
	}
	if kept, err := os.ReadFile(rust); err != nil || string(kept) != rustCache {
		t.Errorf("the Rust index cache was replaced with %q (%v)", kept, err)
	}
	if _, err := os.Stat(live.CachePath(root)); err != nil {
		t.Errorf("no index cache was written: %v", err)
	}
}

func TestConsumersWithTestsLeavesTheIndexCacheUnwritten(t *testing.T) {
	root := consumersProject(t)
	got := runOpcov(consumersName, "--root", root, "--target", renderTarget, "--tests", "--no-serve")
	if got.code != exitOK {
		t.Fatalf("exit %d: %s", got.code, got.stderr)
	}
	if _, err := os.Stat(live.CachePath(root)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("--tests wrote the index cache: %v", err)
	}
	if _, err := os.Stat(live.ResultsPath(root)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("--tests wrote the results cache: %v", err)
	}
}

func TestConsumersListsTheLoadsItCannotFollowApartFromAnalysisFailures(t *testing.T) {
	root := filepath.Join(t.TempDir(), filepath.Base(scriptsFixture))
	copyProject(t, scriptsFixture, root)
	got := runOpcov(consumersName, "--root", root, "--target", ledgerTarget, "--"+argNoServe)
	expectCode(t, got, exitOK)
	expectText(t, got.stdout, unfollowedHead+"  routes/api.php\tline 8 loads a file whose path opcov cannot evaluate")
	if strings.Contains(got.stdout, untypedHead) {
		t.Errorf("an unresolved load is listed as an analysis failure:\n%s", got.stdout)
	}
}
