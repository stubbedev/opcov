package filter_test

import (
	"errors"
	"io/fs"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/filter"
)

const (
	inlineCases       = "inline_entries.txt"
	skipReasonCases   = "skip_reasons.txt"
	decisionCases     = "decisions.txt"
	decisionMinFields = 7
	none              = ""
	separator         = ":"
	root              = "/"
	darwin            = "darwin"

	caseSensitive   = "sensitive"
	caseInsensitive = "insensitive"

	kindResolved     = "resolved"
	kindEval         = "eval"
	kindStream       = "stream"
	kindUnresolvable = "unresolvable"

	patternMatched   = "matched"
	patternUnmatched = "unmatched"
	patternFailed    = "failed"

	verdictSelected          = "selected"
	verdictNotCollected      = "not-collected"
	verdictExcludedByPath    = "excluded-by-path"
	verdictExcludedByPattern = "excluded-by-pattern"
	verdictPatternFailed     = "pattern-failed"
	verdictStreamWrapper     = "stream-wrapper"
	verdictUnresolvable      = "unresolvable"

	collectListfile      = "/etc/collect.txt"
	excludeListfile      = "/etc/exclude.txt"
	collectListfileValue = "@" + collectListfile
	excludeListfileValue = "@ " + excludeListfile
	collectListContents  = "\r\n/srv/app\r\n\r\n   \r\n/srv/lib/x.php\r\n"
	excludeListContents  = "/srv/app/vendor\n\n"
	colonListfile        = "/l"
	colonListfileValue   = "@" + colonListfile
	colonListContents    = "/a:b\n"
	colonEntry           = "/a:b"
	emptyListfile        = "/etc/empty.txt"
	emptyListfileValue   = "@" + emptyListfile
	emptyListContents    = "\n  \r\n"
	emptyListfileText    = "opcov.exclude_paths: listfile /etc/empty.txt contains no paths"
	missingListfile      = "/etc/missing.txt"
	missingListfileValue = "@" + missingListfile
	missingListfileText  = "opcov.collect_paths: cannot read listfile /etc/missing.txt: file does not exist"
	bareListfileMarker   = " @ "
	collectIni           = "opcov.collect_paths"
	excludeIni           = "opcov.exclude_paths"
	srvApp               = "/srv/app"
	srvLib               = "/srv/lib/x.php"
	srvVendor            = "/srv/app/vendor"
	srvAppFile           = "/srv/app/x.php"
	srvVendorFile        = "/srv/app/vendor/y.php"
	srvGone              = "/srv/gone"
	unresolvableText     = "opcov.exclude_paths: cannot resolve /srv/gone: file does not exist"
	projectLink          = "/home/me/project"
	projectLinkFile      = "/home/me/project/x.php"
	vendorWithParent     = "/srv/app/../app/vendor"
	varWww               = "/var/www"
	writtenCollect       = " app : src/a.php "
	writtenExclude       = "@list"
	writtenListContents  = "gen\n\n  vendor \n"
	writtenApp           = "app"
	writtenSource        = "src/a.php"
	writtenGen           = "gen"
	writtenVendor        = "vendor"
	relativeResolved     = "relative/app"
	parentResolved       = "/srv/../app"
	fromEntriesCollect   = "/app/src:/app/lib"
	fromEntriesExclude   = "/app/src/gen"
	fromEntriesSource    = "/app/src"
	fromEntriesLib       = "/app/lib"

	referenceComponentList = "a A b ab aB b.php B.PHP"
	rootSeparator          = '/'
	asciiUpperFirst        = 'A'
	asciiUpperLast         = 'Z'
	asciiCaseOffset        = 'a' - 'A'
	referenceSeed          = 0x6f70636f76
	referenceRuns          = 4096
	referenceMaxDepth      = 4
	referenceMaxConfig     = 5
	referenceMaxFiles      = 9

	errUnexpectedListfile = "no listfile expected, asked for %s"
	errParse              = "parse %q, %q: %v"
	errResolve            = "resolve %q, %q: %v"
	errEntries            = "entries of %q, %q = %q, want %q"
	errEmptyCollect       = "IsEmptyCollect = %v, want %v"
	errDecide             = "%v: decide %s %q under collect %q exclude %q = %v, %v; want %v, %v"
	errSkipText           = "%v.String() = %q, want %q"
	errError              = "error = %#v, want %s"
	errErrorText          = "error text = %q, want %q"
	errNotFound           = "error %v does not wrap fs.ErrNotExist"
	errSelectionDiffers   = "selection %#v differs from %#v"
	errIniName            = "%v.IniName() = %q, want %q"
	errHostCase           = "HostCase() = %v, want %v"
	errUnknownField       = "unknown field %q"
	errFieldCount         = "case %q has %d fields, want at least %d"
	errDecision           = "decide %v %v = %v, %v; want %v, %v"
)

var (
	sensitivities = map[string]filter.CaseSensitivity{caseSensitive: filter.Sensitive, caseInsensitive: filter.Insensitive}
	patterns      = map[string]filter.PatternMatch{patternMatched: filter.Matched, patternUnmatched: filter.Unmatched, patternFailed: filter.Failed}
	fileKinds     = map[string]func(string) filter.CompiledFile{
		kindResolved:     filter.ResolvedFile,
		kindEval:         filter.EvalFile,
		kindStream:       filter.StreamWrapperFile,
		kindUnresolvable: filter.UnresolvableFile,
	}
	skipKinds = map[string]filter.SkipKind{
		verdictNotCollected:      filter.NotInCollectPaths,
		verdictExcludedByPath:    filter.ExcludedByPath,
		verdictExcludedByPattern: filter.ExcludedByPattern,
		verdictPatternFailed:     filter.PatternFailed,
		verdictStreamWrapper:     filter.StreamWrapper,
		verdictUnresolvable:      filter.Unresolvable,
	}
	referenceComponents = strings.Fields(referenceComponentList)
	referencePatterns   = []filter.PatternMatch{filter.Matched, filter.Unmatched, filter.Failed}
	referenceCases      = []filter.CaseSensitivity{filter.Sensitive, filter.Insensitive}
)

func field[V any](t *testing.T, table map[string]V, name string) V {
	t.Helper()
	value, found := table[name]
	if !found {
		t.Fatalf(errUnknownField, name)
	}
	return value
}

func noListfiles(t *testing.T) filter.ReadListfile {
	return func(path string) (string, error) {
		t.Fatalf(errUnexpectedListfile, path)
		return none, nil
	}
}

func identity(path string) (string, error) {
	return path, nil
}

func lookup(table map[string]string) func(string) (string, error) {
	return func(path string) (string, error) {
		value, found := table[path]
		if !found {
			return none, fs.ErrNotExist
		}
		return value, nil
	}
}

func parse(t *testing.T, collect, exclude string, read filter.ReadListfile) filter.UnresolvedSelection {
	t.Helper()
	unresolved, err := filter.ParseSelection(collect, exclude, read)
	if err != nil {
		t.Fatalf(errParse, collect, exclude, err)
	}
	return unresolved
}

func selectionWith(t *testing.T, collect, exclude string, realpath filter.Realpath, sensitivity filter.CaseSensitivity) filter.Selection {
	t.Helper()
	selection, err := parse(t, collect, exclude, noListfiles(t)).Resolve(realpath, sensitivity)
	if err != nil {
		t.Fatalf(errResolve, collect, exclude, err)
	}
	return selection
}

func assertEntries(t *testing.T, collect, exclude string, unresolved filter.UnresolvedSelection, want []string) {
	t.Helper()
	if got := slices.Collect(unresolved.Entries()); !slices.Equal(got, want) {
		t.Errorf(errEntries, collect, exclude, got, want)
	}
}

func assertDecision(t *testing.T, selection filter.Selection, file filter.CompiledFile, pattern filter.PatternMatch, want filter.SkipReason, wantSkipped bool) {
	t.Helper()
	if got, skipped := selection.Decide(file, pattern); got != want || skipped != wantSkipped {
		t.Errorf(errDecision, file, pattern, got, skipped, want, wantSkipped)
	}
}

func assertErrorText(t *testing.T, err error, want string) {
	t.Helper()
	if err.Error() != want {
		t.Errorf(errErrorText, err.Error(), want)
	}
}

func TestInlineEntriesKeepOrderCollectBeforeExclude(t *testing.T) {
	for _, c := range casefile.Read(t, inlineCases) {
		assertEntries(t, c[0], c[1], parse(t, c[0], c[1], noListfiles(t)), c[2:])
	}
}

func TestEmptyCollectResolvesToAnEmptySelection(t *testing.T) {
	selection := selectionWith(t, none, none, identity, filter.Sensitive)
	if !selection.IsEmptyCollect() {
		t.Errorf(errEmptyCollect, false, true)
	}
}

func TestListfileWithBlankLinesAndCRLF(t *testing.T) {
	files := lookup(map[string]string{collectListfile: collectListContents, excludeListfile: excludeListContents})
	unresolved := parse(t, collectListfileValue, excludeListfileValue, files)
	assertEntries(t, collectListfileValue, excludeListfileValue, unresolved, []string{srvApp, srvLib, srvVendor})
}

func TestListfileLinesAreNotSplitOnColons(t *testing.T) {
	unresolved := parse(t, colonListfileValue, none, lookup(map[string]string{colonListfile: colonListContents}))
	assertEntries(t, colonListfileValue, none, unresolved, []string{colonEntry})
}

func TestEmptyListfileIsAnErrorNamingIt(t *testing.T) {
	_, err := filter.ParseSelection(root, emptyListfileValue, lookup(map[string]string{emptyListfile: emptyListContents}))
	want := filter.EmptyListfileError{Setting: filter.Exclude, Listfile: emptyListfile}
	if got, ok := errors.AsType[filter.EmptyListfileError](err); !ok || got != want {
		t.Fatalf(errError, err, emptyListfileText)
	}
	assertErrorText(t, err, emptyListfileText)
}

func TestMissingListfileIsAnErrorWrappingTheIOError(t *testing.T) {
	_, err := filter.ParseSelection(missingListfileValue, none, lookup(nil))
	got, ok := errors.AsType[filter.ListfileUnreadableError](err)
	if !ok || got.Setting != filter.Collect || got.Listfile != missingListfile {
		t.Fatalf(errError, err, missingListfileText)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(errNotFound, err)
	}
	assertErrorText(t, err, missingListfileText)
}

func TestAtSignWithoutAListfileIsAnError(t *testing.T) {
	_, err := filter.ParseSelection(bareListfileMarker, none, noListfiles(t))
	if got, ok := errors.AsType[filter.MissingListfileNameError](err); !ok || got.Setting != filter.Collect {
		t.Errorf(errError, err, bareListfileMarker)
	}
}

func TestIniNames(t *testing.T) {
	for setting, want := range map[filter.PathSetting]string{filter.Collect: collectIni, filter.Exclude: excludeIni} {
		if got := setting.IniName(); got != want {
			t.Errorf(errIniName, setting, got, want)
		}
	}
}

func TestSkipReasonsDescribeThemselves(t *testing.T) {
	for _, c := range casefile.Fixed(t, skipReasonCases, 3) {
		reason := filter.SkipReason{Kind: field(t, skipKinds, c[0]), Entry: c[1]}
		if got := reason.String(); got != c[2] {
			t.Errorf(errSkipText, reason, got, c[2])
		}
	}
}

func TestConfiguredEntriesAreKeptAsWrittenWithListfilesExpanded(t *testing.T) {
	unresolved := parse(t, writtenCollect, writtenExclude, func(string) (string, error) { return writtenListContents, nil })
	if got, want := unresolved.CollectEntries(), []string{writtenApp, writtenSource}; !slices.Equal(got, want) {
		t.Errorf(errEntries, writtenCollect, none, got, want)
	}
	if got, want := unresolved.ExcludeEntries(), []string{writtenGen, writtenVendor}; !slices.Equal(got, want) {
		t.Errorf(errEntries, none, writtenExclude, got, want)
	}
}

func TestDecisions(t *testing.T) {
	for _, c := range casefile.Read(t, decisionCases) {
		if len(c) < decisionMinFields {
			t.Fatalf(errFieldCount, c, len(c), decisionMinFields)
		}
		collect, exclude, file, verdict := c[0], c[1], c[4], c[6]
		selection := selectionWith(t, collect, exclude, identity, field(t, sensitivities, c[2]))
		compiled := field(t, fileKinds, c[3])(file)
		pattern := field(t, patterns, c[5])
		want, wantSkipped := filter.SkipReason{}, false
		if verdict != verdictSelected {
			want, wantSkipped = filter.SkipReason{Kind: field(t, skipKinds, verdict), Entry: strings.Join(c[decisionMinFields:], none)}, true
		}
		if got, skipped := selection.Decide(compiled, pattern); got != want || skipped != wantSkipped {
			t.Errorf(errDecide, pattern, c[3], file, collect, exclude, got, skipped, want, wantSkipped)
		}
	}
}

func TestSymlinksAndParentSegmentsResolveThroughTheCallersRealpath(t *testing.T) {
	filesystem := lookup(map[string]string{projectLink: srvApp, vendorWithParent: srvVendor})
	selection := selectionWith(t, projectLink, vendorWithParent, filesystem, filter.Sensitive)
	assertDecision(t, selection, filter.ResolvedFile(srvAppFile), filter.Unmatched, filter.SkipReason{}, false)
	assertDecision(t, selection, filter.ResolvedFile(srvVendorFile), filter.Unmatched, filter.ExcludedBy(srvVendor), true)
	assertDecision(t, selection, filter.ResolvedFile(projectLinkFile), filter.Unmatched, filter.Skip(filter.NotInCollectPaths), true)
}

func TestTheSameDirectoryUnderTwoPathsResolvesToOneEntry(t *testing.T) {
	filesystem := lookup(map[string]string{srvApp: srvApp, varWww: srvApp})
	selection := selectionWith(t, srvApp+separator+varWww, none, filesystem, filter.Sensitive)
	deduplicated := selectionWith(t, srvApp, none, identity, filter.Sensitive)
	if !reflect.DeepEqual(selection, deduplicated) {
		t.Errorf(errSelectionDiffers, selection, deduplicated)
	}
	assertDecision(t, selection, filter.ResolvedFile(srvAppFile), filter.Unmatched, filter.SkipReason{}, false)
}

func TestUnresolvableEntryIsAnErrorNamingIt(t *testing.T) {
	_, err := parse(t, srvApp, srvGone, noListfiles(t)).Resolve(lookup(map[string]string{srvApp: srvApp}), filter.Sensitive)
	got, ok := errors.AsType[filter.EntryUnresolvableError](err)
	if !ok || got.Setting != filter.Exclude || got.Entry != srvGone {
		t.Fatalf(errError, err, unresolvableText)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(errNotFound, err)
	}
	assertErrorText(t, err, unresolvableText)
}

func TestRealpathReturningANonCanonicalPathIsAnError(t *testing.T) {
	for _, resolved := range []string{relativeResolved, parentResolved} {
		_, err := parse(t, writtenApp, none, noListfiles(t)).Resolve(func(string) (string, error) { return resolved, nil }, filter.Sensitive)
		want := filter.NotCanonicalError{Setting: filter.Collect, Entry: writtenApp, Resolved: resolved}
		if got, ok := errors.AsType[filter.NotCanonicalError](err); !ok || got != want {
			t.Errorf(errError, err, resolved)
		}
	}
}

func TestFromEntriesBuildsTheSelectionTheSameSettingsParseTo(t *testing.T) {
	parsed := parse(t, fromEntriesCollect, fromEntriesExclude, noListfiles(t))
	built := filter.SelectionFromEntries([]string{fromEntriesSource, fromEntriesLib}, []string{fromEntriesExclude})
	if !reflect.DeepEqual(built, parsed) {
		t.Errorf(errSelectionDiffers, built, parsed)
	}
}

func TestHostCaseIsInsensitiveOnlyOnMacOS(t *testing.T) {
	want := filter.Sensitive
	if runtime.GOOS == darwin {
		want = filter.Insensitive
	}
	if got := filter.HostCase(); got != want {
		t.Errorf(errHostCase, got, want)
	}
}

func randomPath(random *rand.Rand) string {
	components := make([]string, random.IntN(referenceMaxDepth))
	for i := range components {
		components[i] = referenceComponents[random.IntN(len(referenceComponents))]
	}
	return root + strings.Join(components, root)
}

func randomPaths(random *rand.Rand, minimum, maximum int) []string {
	paths := make([]string, minimum+random.IntN(maximum-minimum+1))
	for i := range paths {
		paths[i] = randomPath(random)
	}
	return paths
}

func normalized(path string, sensitivity filter.CaseSensitivity) string {
	trimmed := strings.TrimRight(path, root)
	if sensitivity == filter.Insensitive {
		return asciiLower(trimmed)
	}
	return trimmed
}

func asciiLower(text string) string {
	folded := []byte(text)
	for i, b := range folded {
		if asciiUpperFirst <= b && b <= asciiUpperLast {
			folded[i] = b + asciiCaseOffset
		}
	}
	return string(folded)
}

func contains(entry, file string, sensitivity filter.CaseSensitivity) bool {
	entry, file = normalized(entry, sensitivity), normalized(file, sensitivity)
	return file == entry || strings.HasPrefix(file, entry+root)
}

func depth(path string) int {
	return len(strings.FieldsFunc(path, func(r rune) bool { return r == rootSeparator }))
}

func reference(collect, exclude []string, file string, pattern filter.PatternMatch, sensitivity filter.CaseSensitivity) (filter.SkipReason, bool) {
	if !slices.ContainsFunc(collect, func(entry string) bool { return contains(entry, file, sensitivity) }) {
		return filter.Skip(filter.NotInCollectPaths), true
	}
	shortest, found := none, false
	for _, entry := range exclude {
		if contains(entry, file, sensitivity) && (!found || depth(entry) < depth(shortest)) {
			shortest, found = entry, true
		}
	}
	if found {
		return filter.ExcludedBy(shortest), true
	}
	switch pattern {
	case filter.Matched:
		return filter.Skip(filter.ExcludedByPattern), true
	case filter.Failed:
		return filter.Skip(filter.PatternFailed), true
	case filter.Unmatched:
	}
	return filter.SkipReason{}, false
}

func TestDecideAgreesWithTheNaiveReference(t *testing.T) {
	random := rand.New(rand.NewPCG(referenceSeed, referenceSeed))
	for range referenceRuns {
		collect := randomPaths(random, 0, referenceMaxConfig-1)
		exclude := randomPaths(random, 0, referenceMaxConfig-1)
		files := randomPaths(random, 1, referenceMaxFiles)
		pattern := referencePatterns[random.IntN(len(referencePatterns))]
		sensitivity := referenceCases[random.IntN(len(referenceCases))]
		collectValue, excludeValue := strings.Join(collect, separator), strings.Join(exclude, separator)
		selection := selectionWith(t, collectValue, excludeValue, identity, sensitivity)
		if got, want := selection.IsEmptyCollect(), len(collect) == 0; got != want {
			t.Fatalf(errEmptyCollect, got, want)
		}
		for _, file := range files {
			want, wantSkipped := reference(collect, exclude, file, pattern, sensitivity)
			if got, skipped := selection.Decide(filter.ResolvedFile(file), pattern); got != want || skipped != wantSkipped {
				t.Fatalf(errDecide, pattern, kindResolved, file, collectValue, excludeValue, got, skipped, want, wantSkipped)
			}
		}
	}
}
