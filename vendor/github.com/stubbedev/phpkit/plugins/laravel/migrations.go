package laravel

import (
	"errors"
	"io/fs"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/plugins"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
	"github.com/stubbedev/phpkit/token"
)

const msgNoHostname = "the name of the host is not known"

var errNoHostname = errors.New(msgNoHostname)

// migrationSources are where the application keeps its migrations. unread is
// set when a provider registers a path its source does not tell. What a file that
// is packaged registers counts only when its provider runs, which loadedBy tells.
type migrationSources struct {
	env      discovery.Environment
	packaged func(path string) bool
	paths    []string
	unread   bool
}

func migrationsOf(p plugins.Project) migrationSources {
	return migrationSources{env: EnvironmentOf(p), packaged: p.Autoload.Vendored, paths: []string{discovery.MigrationsDir(p.Autoload.Dir())}}
}

// EnvironmentOf gives what the code of a project may read of where it runs, but the name of the
// host, which is not known.
func EnvironmentOf(p plugins.Project) discovery.Environment {
	return discovery.Environment{Root: p.Autoload.Dir(), Env: p.Host.Environ.Lookup, Version: p.Version, Host: consteval.Host{
		Realpath: func(path string) (string, error) {
			path = p.Autoload.Physical(path)
			_, err := fs.Stat(p.Host.FS, hostfs.Name(path))
			return path, err
		},
		Hostname: func() (string, error) { return token.TextNone, errNoHostname },
	}}
}

func (m *migrationSources) scan(f *phpfile.File) {
	ast.Walk(f.Tree.Program().Node(), func(n ast.Node) bool {
		m.loaded(f, n)
		return true
	})
}

func (m *migrationSources) loaded(f *phpfile.File, call ast.Node) {
	paths, known := m.env.LoadedMigrations(f, call)
	m.paths = append(m.paths, paths...)
	m.unread = m.unread || !known && !slices.ContainsFunc(f.Classes(), discovery.LoadsOnlyWhatItIsTold)
}

// loadedBy reads the migrations the providers of installed packages register,
// themselves or in what they inherit.
func (m *migrationSources) loadedBy(fsys fs.FS, autoload *composer.Autoload, providers []string) error {
	classes, seen := slices.Clone(providers), map[string]bool{}
	for len(classes) > 0 {
		class := classes[0]
		classes = classes[1:]
		key := strings.ToLower(class)
		if discovery.LoadsOnlyWhatItIsTold(class) || seen[key] {
			continue
		}
		seen[key] = true
		f, err := phpfile.OpenClass(fsys, autoload, class)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		m.scan(f)
		classes = append(classes, f.Inherited()...)
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}

func (m migrationSources) read(fsys fs.FS) (discovery.Migrations, error) {
	read, err := discovery.ReadMigrations(fsys, m.paths...)
	if m.unread {
		read = read.WithUnread()
	}
	return read, err
}

// Migrations gives those the application runs: its own, and what its providers
// and those of the installed packages register with loadMigrationsFrom().
func (app *App) Migrations() discovery.Migrations { return app.migrations }
