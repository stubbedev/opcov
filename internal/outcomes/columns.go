package outcomes

import (
	"io/fs"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/plugins/laravel/discovery"

	"github.com/stubbedev/opcov/internal/index"
)

var migrationLoaders = []string{"loadmigrationsfrom", "migrator"}

type migrated struct{ schema discovery.Schema }

func unknownKeys(string) (discovery.ModelKey, discovery.Presence) {
	return discovery.ModelKey{}, discovery.Unknown
}

func readMigrated(x *index.Index) migrated {
	for _, source := range slices.Concat(x.Sources(), x.ProviderSources()) {
		text := source.Lowered()
		if slices.ContainsFunc(migrationLoaders, func(loader string) bool { return strings.Contains(text, loader) }) {
			return migrated{}
		}
	}
	return migratedFrom(x.Project().FS(), discovery.MigrationsDir(x.Project().Autoload().Dir()))
}

func migratedFrom(fsys fs.FS, dir string) migrated {
	read, err := discovery.ReadMigrations(fsys, dir)
	if err != nil {
		return migrated{}
	}
	return migrated{schema: read.Schema(unknownKeys)}
}

func (m migrated) integer(table, column string) (nullable, isInteger bool) {
	declared, presence := m.schema.Column(table, column)
	if presence != discovery.Present || declared.Type != discovery.ColumnInt && declared.Type != discovery.ColumnNonNegativeInt {
		return false, false
	}
	return declared.Nullable, true
}
