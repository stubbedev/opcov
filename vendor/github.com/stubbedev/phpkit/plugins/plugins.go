// Package plugins says what a plugin is: something that reads what a framework
// or library adds to a project and extends the analyzer with it.
package plugins

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/project"
	"github.com/stubbedev/phpkit/token"
)

const (
	errPackages = "reading the installed packages of %s: %w"
	errPlugin   = "%s: %w"
)

// Project is what a plugin reads. Packages is empty when Composer has installed
// nothing. Every file is read through Host.FS, so a caller that holds the text of
// a source serves it from there.
type Project struct {
	Host     composer.Host
	Autoload *composer.Autoload
	Packages []composer.Package
	Sources  []string
	Version  token.Version
}

// Read loads the project at root for plugins to discover.
func Read(root project.Root) (Project, error) {
	autoload, sources, err := root.Sources()
	if err != nil {
		return Project{}, err
	}
	packages, err := composer.Installed(root.Host.FS, autoload.VendorDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Project{}, fmt.Errorf(errPackages, root.Dir, err)
	}
	for i := range packages {
		packages[i].Dir = autoload.Physical(packages[i].Dir)
	}
	return Project{Host: root.Host, Autoload: autoload, Packages: packages, Sources: sources, Version: root.Version}, nil
}

// Installs reports whether Composer installed one of the named packages.
func (p Project) Installs(names ...string) bool {
	return slices.ContainsFunc(p.Packages, func(installed composer.Package) bool { return slices.Contains(names, installed.Name) })
}

type Source struct {
	Path, Src string
}

// Facts is what a plugin adds to a project. Every field is optional.
type Facts struct {
	// Declared are sources no file on disk holds, such as facade aliases.
	Declared []Source
	// Sources are further files to index.
	Sources []string
	// Excludes are files and directories to leave out.
	Excludes []string
	// LoadOrder lists the scripts project.Index.SetLoadOrder takes.
	LoadOrder []string
	// Classes serves the classes project.Index.SupplyClasses takes.
	Classes func(*project.Index) project.ClassSource
	// Extend is asked for the analyzer's extensions again after every update,
	// and must not change the codebase.
	Extend Extend
}

type Extend func(*codex.Codebase) analyzer.Extender

// Plugin discovers a project once, before it is indexed. It applies to projects
// that install one of its Packages, and to every project when it names none.
type Plugin struct {
	Name     string
	Packages []string
	Discover func(Project) (Facts, error)
	// Reads reports whether Discover reads a source with this text. A caller
	// that keeps the answers can leave the other files out of Project.Sources.
	// It is nil when Discover does not choose its sources by their text.
	Reads func(src []byte) bool
}

// Reading sets the sources the plugin reads.
func (p Plugin) Reading(reads func(src []byte) bool) Plugin {
	p.Reads = reads
	return p
}

// Always applies the plugin whatever Composer installed.
func (p Plugin) Always() Plugin {
	p.Packages = nil
	return p
}

func (p Plugin) applies(to Project) bool { return len(p.Packages) == 0 || to.Installs(p.Packages...) }

// Library is a plugin that extends the analyzer and reads nothing itself.
func Library(name string, extend Extend, packages ...string) Plugin {
	return Plugin{Name: name, Packages: packages, Discover: func(Project) (Facts, error) { return Facts{Extend: extend}, nil }}
}

// App is what a framework plugin discovered in a project.
type App interface {
	Extend(*codex.Codebase) analyzer.Extender
}

// Framework is a plugin whose discovery gives an App and nothing else.
func Framework[A App](name string, discover func(Project) (A, error), packages ...string) Plugin {
	return Plugin{Name: name, Packages: packages, Discover: func(p Project) (Facts, error) {
		app, err := discover(p)
		if err != nil {
			return Facts{}, err
		}
		return Facts{Extend: app.Extend}, nil
	}}
}

type Set []Plugin

// With adds plugins, in place of those of the same name.
func (s Set) With(plugins ...Plugin) Set { return append(s.Without(plugins...), plugins...) }

// Without leaves plugins out.
func (s Set) Without(plugins ...Plugin) Set {
	return slices.DeleteFunc(slices.Clone(s), func(p Plugin) bool {
		return slices.ContainsFunc(plugins, func(left Plugin) bool { return left.Name == p.Name })
	})
}

// Discover asks the plugins that apply to the project, in order.
func (s Set) Discover(p Project) ([]Facts, error) {
	var out []Facts
	for _, plugin := range s {
		if !plugin.applies(p) {
			continue
		}
		facts, err := plugin.Discover(p)
		if err != nil {
			return nil, fmt.Errorf(errPlugin, plugin.Name, err)
		}
		out = append(out, facts)
	}
	return out, nil
}
