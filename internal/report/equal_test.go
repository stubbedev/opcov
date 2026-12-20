package report

import (
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
)

const (
	equalCases     = "header_equal.cases"
	errHeaderEqual = "%s and %s: Equal = %v, want %v"
)

func headerOf(tb testing.TB, document string) Header {
	tb.Helper()
	reader, err := OpenReport(strings.NewReader(document))
	if err != nil {
		tb.Fatal(err)
	}
	return reader.Header()
}

func TestHeadersAreEqualOnlyWhenEveryFieldAndTestIsEqual(t *testing.T) {
	head := testdata(t, streamHeadFile)
	base := headerOf(t, head+documentTail)
	for _, fields := range casefile.Fixed(t, equalCases, 3) {
		from, to, want := fields[0], fields[1], casefile.Bool(t, fields[2])
		other := headerOf(t, strings.Replace(head, from, to, 1)+documentTail)
		if got := base.Equal(other); got != want {
			t.Errorf(errHeaderEqual, from, to, got, want)
		}
	}
}
