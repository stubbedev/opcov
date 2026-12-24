package canonical_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stubbedev/opcov/internal/canonical"
	"github.com/stubbedev/opcov/internal/canonical/canonicaltest"
)

func TestPhysicalNamesAPathByItsRealDirectoryEvenWhenItIsGone(t *testing.T) {
	resolved := canonicaltest.TempDir(t)
	if err := os.WriteFile(filepath.Join(resolved, "kept.php"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(canonicaltest.TempDir(t), "link")
	if err := os.Symlink(resolved, link); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, want string }{
		{filepath.Join(link, "kept.php"), filepath.Join(resolved, "kept.php")},
		{filepath.Join(link, "deleted.php"), filepath.Join(resolved, "deleted.php")},
		{filepath.Join(link, "gone", "deleted.php"), filepath.Join(resolved, "gone", "deleted.php")},
	} {
		if got, err := canonical.Physical(c.path); err != nil || got != c.want {
			t.Errorf("Physical(%s) = %q, %v; want %q", c.path, got, err, c.want)
		}
	}
	if _, found, err := canonical.Path(filepath.Join(link, "deleted.php")); found || err != nil {
		t.Errorf("Path of a missing file: found %v, %v; want not found and no error", found, err)
	}
}
