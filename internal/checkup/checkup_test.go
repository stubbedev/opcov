package checkup

import (
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/failure"
)

const (
	cliVersion       = "0.7.0"
	binary           = "php"
	apiMismatch      = "PHP Warning:  PHP Startup: opcov: Unable to initialize module\nModule compiled with module API=20250925\nPHP    compiled with module API=20240924\nThese options need to match\n in Unknown on line 0\n"
	flavourMismatch  = "Warning: PHP Startup: opcov: Unable to initialize module\nModule compiled with build ID=API20250925,NTS\nPHP    compiled with build ID=API20250925,TS\nThese options need to match\n"
	loaderMismatch   = "Warning: PHP Startup: Unable to load dynamic library '/x/opcov.so' (tried: /x/opcov.so (/x/opcov.so: undefined symbol: executor_globals), /lib/opcov.so.so (cannot open)) in Unknown on line 0"
	loadedChild      = `{"loaded":true,"php":"8.5.12","zts":false,"sapi":"cli","ini_file":null,"scanned_files":"/etc/php/a.ini,\n/etc/php/b.ini","version":"` + cliVersion + `"`
	unloadedChild    = `{"loaded":false,"php":"8.5.12","zts":false,"sapi":"cli","ini_file":null,"scanned_files":null}`
	quietStatus      = `,"status":{"off_reason":null,"off_code":null,"vm_kind":"HYBRID","conflicts":[]}}`
	passingProbe     = `,"probe":{"covered":[4,5],"executable":[4,5,7],"outcomes":1}`
	wrongProbe       = `,"probe":{"covered":[4],"executable":[4,5,7],"outcomes":0}`
	conflictingChild = `,"refusal":"opcov\\CannotCollectException: opcov cannot collect coverage: ...","status":{"off_reason":"a (see https://x#opcache-jit); b (see https://x#opcache-optimizer)","off_code":"opcache-jit","vm_kind":"HYBRID","conflicts":[{"code":"opcache-jit","problem":"jit on","fix":"set opcache.jit=disable"},{"code":"opcache-optimizer","problem":"optimizer on","fix":"set opcache.optimization_level=0"}]}}`
	threadedChild    = `,"refusal":"x","status":{"off_reason":"a second PHP thread started (see https://x#second-thread)","off_code":"second-thread","vm_kind":"HYBRID","conflicts":[]}}`
	refusingChild    = `,"refusal":"Error: boom (see https://x#y)"` + quietStatus
)

func assessed(t *testing.T, child, output string) Checkup {
	t.Helper()
	parsed, err := parseChild([]byte(child))
	if err != nil {
		t.Fatal(err)
	}
	return assess(binary, cliVersion, &parsed, output)
}

func TestABuildMismatchNamesBothBuilds(t *testing.T) {
	for _, c := range []struct{ output, problem, fix string }{
		{apiMismatch, "the opcov extension was built for PHP 8.5 (module API 20250925), but this PHP is PHP 8.4 (module API 20240924), so PHP refuses to load it", "install the opcov build for PHP 8.4"},
		{strings.Replace(apiMismatch, "20250925", "7", 1), "the opcov extension was built for the PHP with module API 7 (module API 7), but this PHP is PHP 8.4 (module API 20240924), so PHP refuses to load it", "install the opcov build for PHP 8.4"},
		{flavourMismatch, "the opcov extension is a NTS (non-thread-safe) build (build ID API20250925,NTS), but this PHP is ZTS (thread-safe) (build ID API20250925,TS), so PHP refuses to load it", "install the ZTS (thread-safe) build of opcov for this PHP"},
		{strings.Replace(flavourMismatch, ",TS", ",NTS,debug", 1), "the opcov extension is a NTS (non-thread-safe) build (build ID API20250925,NTS), but this PHP is NTS (non-thread-safe) debug (build ID API20250925,NTS,debug), so PHP refuses to load it", "install the NTS (non-thread-safe) debug build of opcov for this PHP"},
		{loaderMismatch, "the opcov extension is a NTS (non-thread-safe) build, but this PHP is ZTS (thread-safe), so loading it fails on the missing symbol executor_globals", "install the ZTS (thread-safe) build of opcov for this PHP"},
		{strings.Replace(loaderMismatch, "executor_globals)", "tsrm_get_ls_cache)", 1), "the opcov extension is a ZTS (thread-safe) build, but this PHP is NTS (non-thread-safe), so loading it fails on the missing symbol tsrm_get_ls_cache", "install the NTS (non-thread-safe) build of opcov for this PHP"},
	} {
		if finding, found := buildMismatch(c.output); !found || finding != newFinding(codeBuildMismatch, c.problem, c.fix) {
			t.Errorf("%s\ngot %+v", c.output, finding)
		}
	}
	if finding, found := buildMismatch(strings.Replace(loaderMismatch, "executor_globals)", "something_else)", 1)); found {
		t.Errorf("another missing symbol is no build mismatch, got %+v", finding)
	}
}

func TestEachStateOfThePHPGivesItsFindings(t *testing.T) {
	for _, c := range []struct {
		name     string
		child    string
		output   string
		codes    []string
		selfTest SelfTest
	}{
		{"not loaded", unloadedChild, "", []string{codeNotLoaded}, NotRun},
		{"not loaded because of a mismatch", unloadedChild, apiMismatch, []string{codeBuildMismatch}, NotRun},
		{"passing", loadedChild + passingProbe + quietStatus, "", nil, Passed},
		{"conflicts explain the refusal", loadedChild + conflictingChild, "", []string{"opcache-jit", "opcache-optimizer"}, NotRun},
		{"off without a conflict", loadedChild + threadedChild, "", []string{"second-thread"}, NotRun},
		{"a wrong probe result", loadedChild + wrongProbe + quietStatus, "", []string{codeSelfTest}, Failed},
		{"an unexplained refusal", loadedChild + refusingChild, "", []string{codeSelfTest}, Failed},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := assessed(t, c.child, c.output)
			var codes []string
			for _, finding := range got.Findings {
				codes = append(codes, finding.Code)
			}
			if !slices.Equal(codes, c.codes) || got.SelfTest != c.selfTest {
				t.Errorf("got %v and self-test %d, want %v and %d", codes, got.SelfTest, c.codes, c.selfTest)
			}
			if clean := got.Verdict() == failure.Clean; clean != (len(c.codes) == 0) {
				t.Errorf("clean is %v with %v", clean, codes)
			}
		})
	}
}

func TestFindingsAreRenderedWithTheirFixAndLink(t *testing.T) {
	var text, encoded strings.Builder
	threaded := assessed(t, loadedChild+threadedChild, "")
	if err := RenderText(&text, &threaded); err != nil {
		t.Fatal(err)
	}
	want := "opcov doctor: php\n  PHP 8.5.12 NTS (cli), opcov 0.7.0, VM HYBRID\n  php.ini: (none)\n  scanned: /etc/php/a.ini\n  scanned: /etc/php/b.ini\n  probe self-test: not run\n" +
		"problem [second-thread]: a second PHP thread started\n  fix: follow the troubleshooting entry\n  see: https://github.com/stubbedev/opcov/blob/main/docs/troubleshooting.md#second-thread\ndoctor: 1 problem(s)\n"
	if text.String() != want {
		t.Errorf("got\n%s\nwant\n%s", text.String(), want)
	}
	if err := RenderJSON(&encoded, &threaded); err != nil {
		t.Fatal(err)
	}
	want = `{"php_binary":"php","runtime":{"php":"8.5.12","zts":false,"sapi":"cli","opcov":"0.7.0","vm_kind":"HYBRID","ini_file":null,"scanned_files":["/etc/php/a.ini","/etc/php/b.ini"]},"self_test":"not_run",` +
		`"findings":[{"code":"second-thread","problem":"a second PHP thread started","fix":"follow the troubleshooting entry","link":"https://github.com/stubbedev/opcov/blob/main/docs/troubleshooting.md#second-thread"}],"startup_output":""}` + "\n"
	if encoded.String() != want {
		t.Errorf("got\n%s\nwant\n%s", encoded.String(), want)
	}
}

func TestExtensionsFromAnotherCompatibilityLineAreReported(t *testing.T) {
	for _, c := range []struct {
		extension, cli string
		mismatch       bool
	}{
		{cliVersion, cliVersion, false},
		{"0.7.9", "0.7.0", false},
		{"0.2.0", "0.1.0", true},
		{"1.4.0", "1.0.2", false},
		{"2.0.0", "1.0.0", true},
		{"nonsense", cliVersion, true},
		{"nonsense", "nonsense", true},
	} {
		finding, found := versionMismatch(c.extension, c.cli)
		if found != c.mismatch || (found && finding.Code != codeVersionMismatch) {
			t.Errorf("%s with %s: got %v, %+v", c.extension, c.cli, found, finding)
		}
	}
}
