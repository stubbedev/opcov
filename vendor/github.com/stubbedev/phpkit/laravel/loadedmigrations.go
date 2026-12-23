package laravel

import (
	"path/filepath"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/phpfile"
)

// LoadMigrationsMethod is the service provider method that registers further
// migrations.
const LoadMigrationsMethod = "loadMigrationsFrom"

const loadedPathsParam = "paths"

// LoadedMigrations gives the paths call registers, when it is a service
// provider's loadMigrationsFrom(). known is false when the source does not tell
// every path.
func (e Environment) LoadedMigrations(f *phpfile.File, call ast.MethodCall) (paths []string, known bool) {
	if !f.IsThis(call.Object()) || !f.Is(call.Name(), LoadMigrationsMethod) {
		return nil, true
	}
	x, ok := call.Args().Find(0, loadedPathsParam, f.Src)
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
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(e.Root, path)
}
