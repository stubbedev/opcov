package quote_test

import (
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/quote"
)

const (
	debugCases = "debug.txt"
	errDebug   = "Debug(%q) = %s, want %s"
)

func TestDebugMatchesRustStrDebug(t *testing.T) {
	for _, row := range casefile.Fixed(t, debugCases, 2) {
		if got := quote.Debug(row[0]); got != row[1] {
			t.Errorf(errDebug, row[0], got, row[1])
		}
	}
}
