package laravel

import (
	"github.com/stubbedev/phpkit/plugins"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
)

const name = "laravel"

func Plugin(options ...Option) plugins.Plugin {
	return plugins.Plugin{Name: name, Packages: []string{discovery.FrameworkPackage}, Discover: func(p plugins.Project) (plugins.Facts, error) {
		app, err := Discover(p, options...)
		if err != nil {
			return plugins.Facts{}, err
		}
		aliases, err := app.installed.Aliases()
		if err != nil {
			return plugins.Facts{}, err
		}
		return plugins.Facts{Declared: []plugins.Source{{Path: discovery.Path, Src: aliases.Source()}}, Extend: app.Extend}, nil
	}, Reads: Reads}
}
