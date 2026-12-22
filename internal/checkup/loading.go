package checkup

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
)

const (
	codeBuildMismatch   = "build-mismatch"
	codeVersionMismatch = "version-mismatch"
	codeNotLoaded       = "extension-not-loaded"

	initializeFailure = "opcov: Unable to initialize module"
	dynamicFailure    = "Unable to load dynamic library"
	extensionName     = "opcov"
	undefinedSymbol   = "undefined symbol: "
	symbolEnd         = ") \t\n\r"
	moduleCompiled    = "Module compiled with"
	apiKey            = "module API="
	buildKey          = "build ID="
	buildSeparator    = ","
	threadSafePart    = "TS"
	debugPart         = "debug"
	threadSafe        = "ZTS (thread-safe)"
	notThreadSafe     = "NTS (non-thread-safe)"
	debugSuffix       = " debug"
	knownPHP          = "PHP %s"
	unknownPHP        = "the PHP with module API %d"
	versionSeparator  = "."

	problemSymbol  = "the opcov extension is a %s build, but this PHP is %s, so loading it fails on the missing symbol %s"
	problemAPI     = "the opcov extension was built for %s (module API %d), but this PHP is %s (module API %d), so PHP refuses to load it"
	problemBuild   = "the opcov extension is a %s build (build ID %s), but this PHP is %s (build ID %s), so PHP refuses to load it"
	problemVersion = "the opcov extension is version %[1]s, but this opcov CLI is version %[2]s; reports and settings are only guaranteed to agree within one compatibility line (the same major version, or the same minor version before 1.0)"
	problemLoad    = "%s does not load the opcov extension"
	fixBuild       = "install the %s build of opcov for this PHP"
	fixAPI         = "install the opcov build for %s"
	fixVersion     = "install the extension and the CLI from the same opcov release (%s)"
	fixLoad        = "add extension=opcov (or the full path of opcov.so) to an INI file this PHP reads; `php --ini` lists them"
)

var (
	phpCompiled    = []string{"PHP    compiled with", "PHP compiled with"}
	ntsOnlySymbols = []string{"executor_globals", "compiler_globals"}
	ztsOnlySymbols = []string{"tsrm_get_ls_cache", "executor_globals_offset", "compiler_globals_offset"}
)

func textLines(output string) []string {
	var lines []string
	for line := range strings.Lines(output) {
		if body, terminated := strings.CutSuffix(line, lineEnd); terminated {
			line = strings.TrimSuffix(body, carriageReturn)
		}
		lines = append(lines, line)
	}
	return lines
}

func compiledValue(output, key string, prefixes ...string) (string, bool) {
	for _, prefix := range prefixes {
		for _, line := range textLines(output) {
			rest, described := strings.CutPrefix(strings.TrimSpace(line), prefix)
			if value, keyed := strings.CutPrefix(strings.TrimSpace(rest), key); described && keyed {
				return strings.TrimSpace(value), true
			}
		}
	}
	return "", false
}

func compiledAPI(output string, prefixes ...string) (uint32, bool) {
	value, found := compiledValue(output, apiKey, prefixes...)
	api, err := strconv.ParseUint(value, 10, 32)
	return uint32(api), found && err == nil
}

func phpMinor(api uint32) string {
	if version, known := cfg.PHPVersionFromModuleAPI(api); known {
		return fmt.Sprintf(knownPHP, version)
	}
	return fmt.Sprintf(unknownPHP, api)
}

func buildFlavour(build string) string {
	parts := strings.Split(build, buildSeparator)
	flavour := notThreadSafe
	if slices.Contains(parts, threadSafePart) {
		flavour = threadSafe
	}
	if slices.Contains(parts, debugPart) {
		flavour += debugSuffix
	}
	return flavour
}

func missingSymbol(output string) (string, bool) {
	for _, line := range textLines(output) {
		if !strings.Contains(line, dynamicFailure) || !strings.Contains(line, extensionName) {
			continue
		}
		_, symbol, found := strings.Cut(line, undefinedSymbol)
		if end := strings.IndexAny(symbol, symbolEnd); end >= 0 {
			symbol = symbol[:end]
		}
		return symbol, found
	}
	return "", false
}

func threadSafetyMismatch(output string) (Finding, bool) {
	symbol, missing := missingSymbol(output)
	if !missing {
		return Finding{}, false
	}
	var built, running string
	switch {
	case slices.Contains(ntsOnlySymbols, symbol):
		built, running = notThreadSafe, threadSafe
	case slices.Contains(ztsOnlySymbols, symbol):
		built, running = threadSafe, notThreadSafe
	default:
		return Finding{}, false
	}
	return newFinding(codeBuildMismatch, fmt.Sprintf(problemSymbol, built, running, symbol), fmt.Sprintf(fixBuild, running)), true
}

func buildMismatch(output string) (Finding, bool) {
	if !strings.Contains(output, initializeFailure) {
		return threadSafetyMismatch(output)
	}
	moduleAPI, moduleKnown := compiledAPI(output, moduleCompiled)
	phpAPI, phpKnown := compiledAPI(output, phpCompiled...)
	if moduleKnown && phpKnown {
		php := phpMinor(phpAPI)
		return newFinding(codeBuildMismatch, fmt.Sprintf(problemAPI, phpMinor(moduleAPI), moduleAPI, php, phpAPI), fmt.Sprintf(fixAPI, php)), true
	}
	moduleBuild, moduleKnown := compiledValue(output, buildKey, moduleCompiled)
	phpBuild, phpKnown := compiledValue(output, buildKey, phpCompiled...)
	if !moduleKnown || !phpKnown {
		return Finding{}, false
	}
	php := buildFlavour(phpBuild)
	return newFinding(codeBuildMismatch, fmt.Sprintf(problemBuild, buildFlavour(moduleBuild), moduleBuild, php, phpBuild), fmt.Sprintf(fixBuild, php)), true
}

func notLoaded(phpBinary, output string) Finding {
	if mismatch, found := buildMismatch(output); found {
		return mismatch
	}
	return newFinding(codeNotLoaded, fmt.Sprintf(problemLoad, phpBinary), fixLoad)
}

type compatibility struct {
	major uint64
	minor uint64
}

func compatibilityLine(version string) (compatibility, bool) {
	parts := strings.Split(version, versionSeparator)
	if len(parts) < 2 {
		return compatibility{}, false
	}
	major, majorErr := strconv.ParseUint(parts[0], 10, 64)
	minor, minorErr := strconv.ParseUint(parts[1], 10, 64)
	if majorErr != nil || minorErr != nil {
		return compatibility{}, false
	}
	if major > 0 {
		minor = 0
	}
	return compatibility{major: major, minor: minor}, true
}

func versionMismatch(extension, cli string) (Finding, bool) {
	theirs, known := compatibilityLine(extension)
	ours, stamped := compatibilityLine(cli)
	if known && stamped && theirs == ours {
		return Finding{}, false
	}
	return newFinding(codeVersionMismatch, fmt.Sprintf(problemVersion, extension, cli), fmt.Sprintf(fixVersion, cli)), true
}
