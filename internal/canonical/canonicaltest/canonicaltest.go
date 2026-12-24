package canonicaltest

import (
	"testing"

	"github.com/stubbedev/opcov/internal/canonical"
)

func TempDir(t *testing.T) string {
	t.Helper()
	dir, err := canonical.Existing(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
