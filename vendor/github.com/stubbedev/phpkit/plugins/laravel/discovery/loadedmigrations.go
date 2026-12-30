package discovery

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// LoadMigrationsMethod is the service provider method that registers further
// migrations.
const LoadMigrationsMethod = "loadMigrationsFrom"

const (
	loadedPathsParam     = "paths"
	runsMigrationsMethod = "runsMigrations"
	migratorPathMethod   = "path"
	migratorPathParam    = "path"
	migratorKey          = "migrator"
	migratorName         = "Migrator"
	migratorClass        = `Illuminate\Database\Migrations\` + migratorName
	supportProvider      = `Illuminate\Support\ServiceProvider`
	packageTools         = `Spatie\LaravelPackageTools\`
)

var migrationNeedles = [...][]byte{[]byte(LoadMigrationsMethod), []byte(runsMigrationsMethod), []byte(migratorKey), []byte(migratorName), []byte(pathOption)}

// MentionsMigrations reports whether src may register migrations, which
// LoadedMigrations tells from its calls.
func MentionsMigrations(src []byte) bool {
	return slices.ContainsFunc(migrationNeedles[:], func(needle []byte) bool { return bytes.Contains(src, needle) })
}

// LoadsOnlyWhatItIsTold reports whether class is what service providers build
// on: its own source registers the migrations they name, and no others.
func LoadsOnlyWhatItIsTold(class string) bool {
	return strings.EqualFold(class, supportProvider) || token.HasPrefixFold(class, packageTools)
}

// LoadedMigrations gives the paths call registers, when it is a service
// provider's loadMigrationsFrom(), the migrator's path(), runsMigrations() of a
// package or an Artisan call of a command that migrates with --path. known is
// false when the source does not tell every path.
func (e Environment) LoadedMigrations(f *phpfile.File, call ast.Node) (paths []string, known bool) {
	r := registrationOf(f, call)
	switch r.kind {
	case notRegistering:
		return nil, true
	case registersUnread:
		return nil, false
	case registersPaths:
		return e.registered(f, r)
	}
	return e.migrated(f, r)
}

// RegistersMigrations reports whether LoadedMigrations has something to tell
// of call.
func RegistersMigrations(f *phpfile.File, call ast.Node) bool {
	return registrationOf(f, call).kind != notRegistering
}

type registrationKind uint8

const (
	notRegistering registrationKind = iota
	registersUnread
	registersPaths
	runsCommand
)

type registration struct {
	kind     registrationKind
	args     ast.ArgList
	param    string
	input    commandInput
	position int
	command  string
}

func registrationOf(f *phpfile.File, n ast.Node) registration {
	switch n.Kind() {
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		switch {
		case f.Is(call.Name(), runsMigrationsMethod):
			return registration{kind: registersUnread}
		case f.Is(call.Name(), LoadMigrationsMethod) && f.IsThis(call.Object()):
			return registration{kind: registersPaths, args: call.Args(), param: loadedPathsParam}
		case f.Is(call.Name(), migratorPathMethod) && isMigrator(f, call.Object()):
			return registration{kind: registersPaths, args: call.Args(), param: migratorPathParam}
		case f.IsThis(call.Object()):
			return commandRegistration(f, call.Name(), call.Args(), thisCallers[:])
		}
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](n)
		if isArtisan(f.ClassName(call.Class())) {
			return commandRegistration(f, call.Name(), call.Args(), artisanCallers[:])
		}
	}
	return registration{}
}

// isMigrator tells the migrator by how it is taken from the container. A
// variable may hold it in every file that mentions it.
func isMigrator(f *phpfile.File, x ast.Expr) bool {
	switch x.Kind() {
	case ast.KindVariable:
		return !f.IsThis(x) && strings.Contains(strings.ToLower(f.Src), migratorKey)
	case ast.KindArrayDimFetch:
		access, _ := ast.As[ast.ArrayDimFetch](x)
		return namesMigrator(f, access.Dim())
	case ast.KindCall:
		call, _ := ast.As[ast.Call](x)
		return takesMigrator(f, call.Args())
	case ast.KindMethodCall:
		call, _ := ast.As[ast.MethodCall](x)
		return takesMigrator(f, call.Args())
	case ast.KindStaticCall:
		call, _ := ast.As[ast.StaticCall](x)
		return takesMigrator(f, call.Args())
	}
	return false
}

func takesMigrator(f *phpfile.File, args ast.ArgList) bool {
	given := args.Args()
	return given.Len() > 0 && namesMigrator(f, given.At(0).Value())
}

func namesMigrator(f *phpfile.File, x ast.Expr) bool {
	name, ok := f.Text(x)
	return ok && (name == migratorKey || strings.EqualFold(strings.TrimPrefix(name, token.TextNamespaceSeparator), migratorClass))
}

func (e Environment) registered(f *phpfile.File, r registration) (paths []string, known bool) {
	x, ok := r.args.Find(r.position, r.param, f.Src)
	if !ok {
		return nil, false
	}
	in := consteval.New(f.Src, f.Names, e.Options(f.Name))
	v := in.Eval(x)
	if path, ok := v.Text(); ok {
		return []string{e.absolute(path)}, true
	}
	if v.Kind() != consteval.Array {
		return nil, false
	}
	paths = texts(v)
	for i, path := range paths {
		paths[i] = e.absolute(path)
	}
	return paths, v.Complete() && len(paths) == v.Items().Len()
}

func (e Environment) absolute(path string) string {
	if symbols.PathBaseOf(path) == symbols.Absolute {
		return hostfs.OnVolumeOf(path, e.Root)
	}
	return filepath.Join(e.Root, path)
}
