package index

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/phpfile"
	application "github.com/stubbedev/phpkit/plugins/laravel"
)

const (
	facadeAccessor = "getFacadeAccessor"
	errAccessor    = "cannot read the container key of %s: %w"
)

func bindings(p *Project, app *application.App) (map[string]string, error) {
	bound := map[string]string{}
	if app == nil {
		return bound, nil
	}
	for _, facade := range app.Facades() {
		key, ok, err := containerKey(p, facade)
		if err != nil {
			return nil, fmt.Errorf(errAccessor, facade, err)
		}
		if ok {
			bound[key] = facade
		}
	}
	return bound, nil
}

func containerKey(p *Project, facade string) (string, bool, error) {
	f, err := phpfile.OpenClass(p.FS(), p.Autoload(), facade)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	key, ok := returnedText(f)
	return key, ok, f.Close()
}

func returnedText(f *phpfile.File) (string, bool) {
	accessor, ok := f.Method(facadeAccessor)
	if !ok || accessor.Body().IsNil() || accessor.Body().Stmts().Len() != 1 {
		return "", false
	}
	returned, ok := ast.As[ast.Return](accessor.Body().Stmts().At(0))
	if !ok || returned.Value().IsNil() {
		return "", false
	}
	return f.Text(returned.Value())
}
