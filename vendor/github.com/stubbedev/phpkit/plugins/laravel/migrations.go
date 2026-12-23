package laravel

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/consteval"
	discovery "github.com/stubbedev/phpkit/laravel"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/plugins"
	"github.com/stubbedev/phpkit/token"
)

const msgNoHostname = "a migration path does not depend on the host"

var errNoHostname = errors.New(msgNoHostname)

// migrationSources are where the application keeps its migrations. unread is
// set when a provider registers a path its source does not tell.
type migrationSources struct {
	env    discovery.Environment
	paths  []string
	unread bool
}

func migrationsOf(p plugins.Project) migrationSources {
	root := p.Autoload.Dir()
	return migrationSources{
		env: discovery.Environment{Root: root, Env: p.Host.Environ.Lookup, Version: p.Version, Host: consteval.Host{
			Realpath: func(path string) (string, error) { return filepath.Clean(path), nil },
			Hostname: func() (string, error) { return token.TextNone, errNoHostname },
		}},
		paths: []string{discovery.MigrationsDir(root)},
	}
}

func (m *migrationSources) loaded(f *phpfile.File, call ast.MethodCall) {
	paths, known := m.env.LoadedMigrations(f, call)
	m.paths = append(m.paths, paths...)
	m.unread = m.unread || !known
}

// loadedBy reads the migrations the providers of installed packages register.
func (m *migrationSources) loadedBy(fsys fs.FS, autoload *composer.Autoload, providers []string) error {
	for _, class := range providers {
		f, err := phpfile.OpenClass(fsys, autoload, class)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		ast.Walk(f.Tree.Program().Node(), func(n ast.Node) bool {
			if call, ok := ast.As[ast.MethodCall](n); ok {
				m.loaded(f, call)
			}
			return true
		})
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
