package discovery

import (
	"io/fs"
	"maps"
	"slices"

	"github.com/stubbedev/phpkit/composer"
)

// Project is what this package reads of a project. Packages are those Composer
// installed.
type Project struct {
	FS       fs.FS
	Autoload *composer.Autoload
	Env      func(name string) (string, bool)
	Packages []composer.Package
}

// Installation is the laravel/framework a project installed, in Dir.
type Installation struct {
	Project
	Dir string
}

// Installation finds laravel/framework among the packages. The error is
// ErrNotLaravel when it is not one of them.
func (p Project) Installation() (Installation, error) {
	i := slices.IndexFunc(p.Packages, func(installed composer.Package) bool { return installed.Name == FrameworkPackage })
	if i < 0 {
		return Installation{}, ErrNotLaravel
	}
	return Installation{Project: p, Dir: p.Packages[i].Dir}, nil
}

// Aliases gives the configured aliases with those of the discovered packages.
func (r Installation) Aliases() (Aliases, error) {
	aliases, err := r.ConfiguredAliases()
	if err != nil {
		return nil, err
	}
	manifest, err := r.manifest()
	if err != nil {
		return nil, err
	}
	discovered, err := manifest.aliases()
	if err != nil {
		return nil, err
	}
	maps.Copy(aliases, discovered)
	return aliases, nil
}

// Providers gives the service providers package discovery registers,
// whether or not the project installed laravel/framework.
func (p Project) Providers() ([]string, error) {
	manifest, err := p.manifest()
	if err != nil {
		return nil, err
	}
	return manifest.providers()
}
