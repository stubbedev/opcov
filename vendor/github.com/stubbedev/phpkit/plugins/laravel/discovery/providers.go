package discovery

import (
	"errors"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/token"
)

const (
	providersKey          = "providers"
	ClassDefaultProviders = `Illuminate\Support\DefaultProviders`
	providersProperty     = "providers"
)

// DefaultProviders gives what ServiceProvider::defaultProviders() returns.
func (r Installation) DefaultProviders() ([]string, error) {
	f, err := phpfile.OpenClass(r.FS, r.Autoload, ClassDefaultProviders)
	if err != nil {
		return nil, err
	}
	providers, err := defaultProvidersIn(f)
	return providers, errors.Join(err, f.Close())
}

func defaultProvidersIn(f *phpfile.File) ([]string, error) {
	ctor, ok := f.Method(token.TextConstructor)
	if !ok || ctor.Body().IsNil() {
		return nil, phpfile.MissingMethod(f.Name, ClassDefaultProviders, token.TextConstructor)
	}
	var list ast.Expr
	ast.Walk(ctor.Body().Node(), func(n ast.Node) bool {
		if assign, ok := ast.As[ast.Assign](n); ok && assignsProviders(f, assign) {
			list = assign.Value()
		}
		return list.IsNil()
	})
	if t, ok := ast.As[ast.Ternary](list); ok && t.Then().IsNil() {
		list = t.Else()
	}
	if list.IsNil() {
		return nil, f.NotStatic(ctor.Body().Node())
	}
	v, ok := f.Eval(list)
	if !ok || v.Kind() != consteval.Array {
		return nil, f.NotStatic(list.Node())
	}
	providers := make([]string, 0, v.Items().Len())
	for _, item := range v.Items().All() {
		class, ok := item.Value.Text()
		if !ok {
			return nil, f.NotStatic(list.Node())
		}
		providers = append(providers, class)
	}
	return providers, nil
}

func assignsProviders(f *phpfile.File, assign ast.Assign) bool {
	fetch, ok := ast.As[ast.PropertyFetch](assign.Target())
	return ok && f.IsThis(fetch.Object()) && f.Is(fetch.Name(), providersProperty)
}
