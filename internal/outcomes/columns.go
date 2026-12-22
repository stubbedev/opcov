package outcomes

import (
	"io/fs"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/laravel"

	"github.com/stubbedev/opcov/internal/index"
)

var migrationLoaders = []string{"loadmigrationsfrom", "migrator"}

type migrated struct{ schema laravel.Schema }

func unknownKeys(string) (laravel.ModelKey, laravel.Presence) {
	return laravel.ModelKey{}, laravel.Unknown
}

func readMigrated(x *index.Index) migrated {
	for _, source := range slices.Concat(x.Sources(), x.ProviderSources()) {
		text := strings.ToLower(source.Src)
		if slices.ContainsFunc(migrationLoaders, func(loader string) bool { return strings.Contains(text, loader) }) {
			return migrated{}
		}
	}
	return migratedFrom(x.Project().FS(), laravel.MigrationsDir(x.Project().Autoload().Dir()))
}

func migratedFrom(fsys fs.FS, dir string) migrated {
	read, err := laravel.ReadMigrations(fsys, dir)
	if err != nil {
		return migrated{}
	}
	return migrated{schema: read.Schema(unknownKeys)}
}

func (m migrated) integer(table, column string) (nullable, isInteger bool) {
	declared, presence := m.schema.Column(table, column)
	if presence != laravel.Present || declared.Type != laravel.ColumnInt && declared.Type != laravel.ColumnNonNegativeInt {
		return false, false
	}
	return declared.Nullable, true
}
