package project

import (
	"fmt"

	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/token"
)

// Root says where a project is and how to read it. Dir is absolute. Every file
// is read through Host.FS.
type Root struct {
	Host    composer.Host
	Dir     string
	Version token.Version
}

// Sources loads Composer's autoload rules and lists the PHP files of the
// project and its packages.
func (r Root) Sources() (*composer.Autoload, []string, error) {
	autoload, err := composer.Load(r.Host, r.Dir)
	if err != nil {
		return nil, nil, fmt.Errorf(errAutoload, r.Dir, err)
	}
	sources, err := Workspace{FS: r.Host.FS, Dir: r.Dir, Autoload: autoload}.Sources()
	if err != nil {
		return nil, nil, fmt.Errorf(errSources, r.Dir, err)
	}
	return autoload, sources, nil
}

// Index maps every declaration of the project to its file.
func (r Root) Index() (*Index, error) {
	autoload, sources, err := r.Sources()
	if err != nil {
		return nil, err
	}
	index := New(autoload, r.Version)
	if err := index.Parse(r.Host.FS, sources); err != nil {
		return nil, fmt.Errorf(errIndexing, r.Dir, err)
	}
	return index, nil
}
