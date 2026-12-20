package filter

import (
	"encoding/hex"
	"strings"

	"github.com/stubbedev/opcov/internal/report"
)

const (
	evalLocationEnd   = ") : "
	evalLocationStart = "("
	evalDigestBytes   = 8
	evalSourceMarker  = " #"
	schemeSeparator   = "://"
	dataScheme        = "data"
	dataSeparator     = ":"
	minSchemeLength   = 2
	schemeSymbols     = "+-."
)

func EvalHost(reported string) (string, bool) {
	host, found := compilingFile(reported)
	if !found {
		return none, false
	}
	for outer, nested := compilingFile(host); nested; outer, nested = compilingFile(host) {
		host = outer
	}
	return host, true
}

func compilingFile(description string) (string, bool) {
	located, name, found := strings.CutLast(description, evalLocationEnd)
	if !found {
		return none, false
	}
	file, line, found := strings.CutLast(located, evalLocationStart)
	if !found || len(name) == 0 || len(file) == 0 || len(line) == 0 {
		return none, false
	}
	if strings.IndexFunc(line, func(r rune) bool { return !isDigit(r) }) >= 0 {
		return none, false
	}
	return file, true
}

func StreamScheme(path string) (string, bool) {
	length := strings.IndexFunc(path, func(r rune) bool { return !isSchemeRune(r) })
	if length < 0 {
		length = len(path)
	}
	if length < minSchemeLength {
		return none, false
	}
	scheme, rest := path[:length], path[length:]
	if strings.HasPrefix(rest, schemeSeparator) || (scheme == dataScheme && strings.HasPrefix(rest, dataSeparator)) {
		return scheme, true
	}
	return none, false
}

func isDigit(r rune) bool {
	return asciiDigitFirst <= r && r <= asciiDigitLast
}

func isSchemeRune(r rune) bool {
	return isDigit(r) || (asciiLowerFirst <= r && r <= asciiLowerLast) || (asciiUpperFirst <= r && r <= asciiUpperLast) || strings.ContainsRune(schemeSymbols, r)
}

func EvalSource(compiled string, digest report.Sha256) string {
	return compiled + evalSourceMarker + hex.EncodeToString(digest[:evalDigestBytes])
}
