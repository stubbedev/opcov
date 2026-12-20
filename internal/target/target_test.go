package target_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	invalid       = "-"
	errParsed     = "Parse(%q) = %q, %v; want %q"
	errRequest    = "DecodeRequest(%s) = %+v, %v; want %+v"
	errSearches   = "Searches(%q) within %q = %v, want %v"
	errResolution = "%v.Unknown() = %v, %v; want %v"
)

func TestParse(t *testing.T) {
	for _, c := range casefile.Fixed(t, "parse.cases", 2) {
		parsed, err := target.Parse(c[0])
		var invalidTarget *target.Error
		switch {
		case c[1] == invalid && errors.As(err, &invalidTarget):
		case c[1] != invalid && err == nil && parsed.String() == c[1]:
		default:
			t.Errorf(errParsed, c[0], parsed, err, c[1])
		}
	}
}

func TestRequestSearchesItsPaths(t *testing.T) {
	for _, c := range casefile.Fixed(t, "searches.cases", 3) {
		request := target.Request{Within: []string{c[0]}}
		want := c[2] == "yes"
		if got := request.Searches(c[1]); got != want {
			t.Errorf(errSearches, c[1], c[0], got, want)
		}
	}
}

func TestDecodeRequest(t *testing.T) {
	for _, c := range casefile.Fixed(t, "requests.cases", 2) {
		request, err := target.DecodeRequest([]byte(c[0]))
		if c[1] == invalid {
			if err == nil {
				t.Errorf(errRequest, c[0], request, err, c[1])
			}
			continue
		}
		var got strings.Builder
		for _, parsed := range request.Targets {
			got.WriteString(parsed.String() + ";")
		}
		for _, within := range request.Within {
			got.WriteString("within " + within + ";")
		}
		if err != nil || got.String() != c[1] {
			t.Errorf(errRequest, c[0], request, err, c[1])
		}
	}
}

func TestUnresolvedResolutionsCarryTheirReason(t *testing.T) {
	for _, reason := range []target.Unknown{target.UnknownReceiver, target.UnknownName} {
		got, ok := target.Unresolved(reason).Unknown()
		if !ok || got != reason {
			t.Errorf(errResolution, target.Unresolved(reason), got, ok, reason)
		}
	}
	for _, resolution := range []target.Resolution{target.Typed, target.Dispatched, target.ByName} {
		if got, ok := resolution.Unknown(); ok {
			t.Errorf(errResolution, resolution, got, ok, "none")
		}
	}
}
