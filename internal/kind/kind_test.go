package kind_test

import (
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/kind"
)

const (
	namedCases     = "named.txt"
	unnamedCases   = "unnamed.txt"
	errNamed       = "Named(%s) = %s, %t, want the kind back"
	errUnnamed     = "Named(%s) = %s, want no kind"
	expectedKinds  = 25
	errKindsListed = "%d kinds listed, want %d"
)

func TestEveryKindIsNamedByItsDebugSpelling(t *testing.T) {
	names := casefile.Strings(t, namedCases)
	if len(names) != expectedKinds {
		t.Fatalf(errKindsListed, len(names), expectedKinds)
	}
	for _, name := range names {
		found, ok := kind.Named(name)
		if !ok || found.String() != name {
			t.Errorf(errNamed, name, found, ok)
		}
	}
	for _, name := range casefile.Strings(t, unnamedCases) {
		if found, ok := kind.Named(name); ok {
			t.Errorf(errUnnamed, name, found)
		}
	}
}
