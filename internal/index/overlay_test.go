package index_test

import (
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"

	"github.com/stubbedev/opcov/internal/index"
)

const (
	keptMigration    = "database/migrations/2024_01_01_000000_create_orders.php"
	addedMigration   = "database/migrations/2024_05_01_000000_create_added.php"
	createsAdded     = "<?php\nuse Illuminate\\Database\\Migrations\\Migration; use Illuminate\\Database\\Schema\\Blueprint; use Illuminate\\Support\\Facades\\Schema;\nreturn new class extends Migration { public function up(): void { Schema::create('added', function (Blueprint $table) { $table->integer('count'); }); } };\n"
	addedTable       = "added"
	addedColumn      = "count"
	errOverlayListed = "the overlaid tree lists %q, want %q"
)

func migratedProject(t *testing.T, extra ...string) *index.Project {
	t.Helper()
	root := t.TempDir()
	for _, generated := range append(slices.Clone(alwaysGenerated), filesMap) {
		write(t, filepath.Join(root, composerDir, generated), emptyMap)
	}
	write(t, filepath.Join(root, index.RootManifest), "{}")
	write(t, filepath.Join(root, keptMigration), emptyPHP)
	for _, name := range extra {
		write(t, filepath.Join(root, name), createsAdded)
	}
	return open(t, root)
}

func TestTheMigrationsOfAnOverlaidProjectAreThoseOfItsSide(t *testing.T) {
	for name, c := range map[string]struct {
		onDisk  []string
		overlay index.Overlaid
		want    discovery.Presence
	}{
		"a migration the diff adds":    {[]string{addedMigration}, index.Absent(), discovery.Missing},
		"a migration the diff deletes": {nil, index.Contents([]byte(createsAdded)), discovery.Present},
	} {
		t.Run(name, func(t *testing.T) {
			p := overlay(t, migratedProject(t, c.onDisk...), map[string]index.Overlaid{addedMigration: c.overlay})
			read, err := discovery.ReadMigrations(p.FS(), discovery.MigrationsDir(p.Root()))
			if err != nil {
				t.Fatal(err)
			}
			schema := read.Schema(func(string) (discovery.ModelKey, discovery.Presence) { return discovery.ModelKey{}, discovery.Unknown })
			if _, got := schema.Column(addedTable, addedColumn); got != c.want {
				t.Errorf("the column of the migration is %v, want %v", got, c.want)
			}
		})
	}
}

func walkedNames(t *testing.T, fsys fs.FS, root string) []string {
	t.Helper()
	var names []string
	if err := fs.WalkDir(fsys, hostfs.Name(root), func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, hostfs.Abs(name))
		if d.IsDir() {
			relative += "/"
		}
		names = append(names, relative)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return names
}

func TestAnOverlaidTreeListsWhatItsSideHolds(t *testing.T) {
	const sibling = "app/Kept.php"
	for name, c := range map[string]struct{ onDisk, side []string }{
		"a file added":                            {[]string{sibling, "app/New.php"}, []string{sibling}},
		"a file deleted":                          {[]string{sibling}, []string{sibling, "app/Old.php"}},
		"a directory added":                       {[]string{sibling, "app/new/deep/One.php", "app/new/Two.php"}, []string{sibling}},
		"a directory deleted":                     {[]string{sibling}, []string{sibling, "app/old/deep/One.php"}},
		"a directory renamed":                     {[]string{"to/One.php"}, []string{"from/One.php"}},
		"a file that replaces a directory":        {[]string{"app/a.php"}, []string{"app/a.php/One.php"}},
		"a directory that replaces a file":        {[]string{"app/a.php/One.php"}, []string{"app/a.php"}},
		"a directory that keeps one of its files": {[]string{"app/a/One.php", "app/a/Two.php"}, []string{"app/a/Two.php"}},
	} {
		t.Run(name, func(t *testing.T) {
			p, side := migratedProject(t, c.onDisk...), migratedProject(t, c.side...)
			overlaid := map[string]index.Overlaid{}
			for _, file := range c.onDisk {
				overlaid[file] = index.Absent()
			}
			for _, file := range c.side {
				overlaid[file] = index.Contents([]byte(createsAdded))
			}
			got := overlay(t, p, overlaid)
			want := walkedNames(t, side.FS(), side.Root())
			if listed := walkedNames(t, got.FS(), got.Root()); !slices.Equal(listed, want) {
				t.Errorf(errOverlayListed, listed, want)
			}
			directories := map[string]bool{}
			for _, file := range slices.Concat(c.onDisk, c.side) {
				for at := file; at != "."; at = path.Dir(at) {
					directories[at] = true
				}
			}
			for _, at := range slices.Sorted(maps.Keys(directories)) {
				if g, w := got.IsDir(got.Absolute(at)), side.IsDir(side.Absolute(at)); g != w {
					t.Errorf("IsDir(%s) = %v, want %v", at, g, w)
				}
				if g, w := got.IsFile(got.Absolute(at)), side.IsFile(side.Absolute(at)); g != w {
					t.Errorf("IsFile(%s) = %v, want %v", at, g, w)
				}
				if g, w := relatives(got, got.Children(got.Absolute(at))), relatives(side, side.Children(side.Absolute(at))); !slices.Equal(g, w) {
					t.Errorf("Children(%s) = %q, want %q", at, g, w)
				}
			}
		})
	}
}

func relatives(p *index.Project, files []string) []string {
	relative := make([]string, len(files))
	for i, file := range files {
		relative[i] = p.Relative(file)
	}
	return relative
}
