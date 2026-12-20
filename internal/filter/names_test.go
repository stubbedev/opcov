package filter_test

import (
	"encoding/hex"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/filter"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	evalCompiled   = "/srv/app/x.php(12) : eval()'d code"
	evalHostFile   = "/srv/app/x.php"
	evalBody       = "return 1;"
	evalOtherBody  = "return 2;"
	evalMarker     = " #"
	evalDigitCount = 16
	evalHostCases  = "eval_host.txt"
	evalHostNone   = "eval_host_none.txt"
	schemeCases    = "stream_scheme.txt"
	schemeNone     = "stream_scheme_none.txt"
	errFound       = "%s(%q) = %q, %v; want %q"
	errNotNone     = "%s(%q) = %q, want none"
	errEvalSource  = "EvalSource = %q, want %q"
	errSameName    = "another source at the same site got the same name %q"
	nameEvalHost   = "EvalHost"
	nameScheme     = "StreamScheme"
)

func TestEvalHost(t *testing.T) {
	for _, c := range casefile.Fixed(t, evalHostCases, 2) {
		host, found := filter.EvalHost(c[0])
		if !found || host != c[1] {
			t.Errorf(errFound, nameEvalHost, c[0], host, found, c[1])
		}
	}
}

func TestEvalHostRejectsNamesWithoutAHostLocation(t *testing.T) {
	for _, reported := range casefile.Strings(t, evalHostNone) {
		if host, found := filter.EvalHost(reported); found {
			t.Errorf(errNotNone, nameEvalHost, reported, host)
		}
	}
}

func TestEvalSourceIsNamedByTheFirstEightBytesOfItsSha256(t *testing.T) {
	digest := report.Digest([]byte(evalBody))
	named := filter.EvalSource(evalCompiled, digest)
	if want := evalCompiled + evalMarker + hex.EncodeToString(digest[:])[:evalDigitCount]; named != want {
		t.Errorf(errEvalSource, named, want)
	}
	if host, found := filter.EvalHost(named); !found || host != evalHostFile {
		t.Errorf(errFound, nameEvalHost, named, host, found, evalHostFile)
	}
	if other := filter.EvalSource(evalCompiled, report.Digest([]byte(evalOtherBody))); other == named {
		t.Errorf(errSameName, named)
	}
}

func TestStreamScheme(t *testing.T) {
	for _, c := range casefile.Fixed(t, schemeCases, 2) {
		scheme, found := filter.StreamScheme(c[0])
		if !found || scheme != c[1] {
			t.Errorf(errFound, nameScheme, c[0], scheme, found, c[1])
		}
	}
}

func TestPlainPathsHaveNoScheme(t *testing.T) {
	for _, path := range casefile.Strings(t, schemeNone) {
		if scheme, found := filter.StreamScheme(path); found {
			t.Errorf(errNotNone, nameScheme, path, scheme)
		}
	}
}
