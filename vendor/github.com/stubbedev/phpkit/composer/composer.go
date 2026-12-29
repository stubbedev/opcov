package composer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

// Host is what is read of the machine: its files, its environment and the home directory of the
// user.
type Host struct {
	FS         fs.FS
	Environ    Environment
	PasswdHome func() (string, error)
}

// OSHost is the machine that the program runs on. Tests give Load a Host of their own.
func OSHost() Host {
	return Host{FS: hostfs.OS(), Environ: Environ(os.Environ()), PasswdHome: passwdHome}
}

func passwdHome() (string, error) {
	u, err := user.Current()
	if err != nil {
		return token.TextNone, err
	}
	return u.HomeDir, nil
}

// Source tells whether an Autoload is from the files that Composer generated or from
// composer.json.
type Source uint8

const (
	Generated Source = iota
	Manifest
	numSources
)

var sourceNames = [numSources]string{Generated: generatedName, Manifest: manifestName}

func (s Source) String() string { return sourceNames[s] }

const (
	generatedName = "generated"
	manifestName  = "manifest"
	generatedDir  = "composer"
)

type rule struct {
	prefix string
	dirs   []string
}

// Autoload finds the files of classes as the autoloader of Composer does.
type Autoload struct {
	source        Source
	layout        Layout
	authoritative bool
	loader        string
	psr4          []rule
	psr4At        map[string]int
	psr4Fallback  []string
	psr0          []rule
	psr0Fallback  []string
	classMap      map[string]string
	classTable    classTable
	classesByFile map[string][]string
	indexFiles    sync.Once
	classPaths    []string
	files         []string
	includePaths  []string
	extra         json.RawMessage
	links         links
	root          RootRules
}

func isAbsolute(p string) bool {
	return strings.HasPrefix(p, token.TextPathSeparator) || strings.HasPrefix(p, hostfs.UNCPrefix) || (len(p) > 1 && p[1] == token.CharColon)
}

func resolve(base, p string) string {
	if !isAbsolute(p) {
		return filepath.Join(base, p)
	}
	return hostfs.OnVolumeOf(p, base)
}

// Load reads how Composer finds the classes of the project at dir, an absolute path: from
// the maps in its vendor directory, or from its composer.json when there are none.
func Load(host Host, dir string) (*Autoload, error) {
	layout, m, paths, err := locate(host, dir)
	if err != nil {
		return nil, err
	}
	a := &Autoload{layout: layout, extra: m.Extra, root: m.root(layout.Dir), psr4At: map[string]int{}, classMap: map[string]string{}}
	switch err := a.readGenerated(host.FS, mapsDir(layout.VendorDir)); {
	case errors.Is(err, errNotGenerated):
		a.source = Manifest
		a.addManifest(m)
	case err != nil:
		return nil, err
	}
	if err := a.followLinks(paths); err != nil {
		return nil, err
	}
	return a, nil
}

// Source tells whether the rules are from the maps that Composer generated or from
// composer.json, which knows nothing of the dependencies.
func (a *Autoload) Source() Source    { return a.source }
func (a *Autoload) Layout() Layout    { return a.layout }
func (a *Autoload) Dir() string       { return a.layout.Dir }
func (a *Autoload) VendorDir() string { return a.layout.VendorDir }

// Authoritative tells that a class which is not in the class map is not looked for.
func (a *Autoload) Authoritative() bool    { return a.authoritative }
func (a *Autoload) IncludePaths() []string { return append([]string(nil), a.includePaths...) }

// Extra is the extra section of composer.json.
func (a *Autoload) Extra() json.RawMessage { return slices.Clone(a.extra) }

// AddPSR4 adds a rule, for which prefix ends in a backslash or is empty and the directories
// are absolute.
func (a *Autoload) AddPSR4(prefix string, dirs ...string) error {
	if prefix != token.TextNone && !strings.HasSuffix(prefix, token.TextNamespaceSeparator) {
		return fmt.Errorf(errPrefix, prefix, ErrRule)
	}
	clean := make([]string, len(dirs))
	for i, dir := range dirs {
		if !filepath.IsAbs(dir) {
			return fmt.Errorf(errRelativeDir, dir, prefix, ErrRule)
		}
		clean[i] = a.Physical(dir)
	}
	a.addPSR4(prefix, clean)
	return nil
}

// AddClassMap sets the file of a class, an absolute path, before any that the class had.
func (a *Autoload) AddClassMap(class, file string) error {
	if !filepath.IsAbs(file) {
		return fmt.Errorf(errRelativeFile, file, class, ErrRule)
	}
	a.mapClass(lexer.TrimLeadingSeparator(class), a.Physical(file))
	return nil
}

func (a *Autoload) mapClass(class, file string) {
	if a.classesByFile != nil {
		if old, ok := a.classFile(class); ok {
			key := hostfs.Key(old)
			a.classesByFile[key] = slices.DeleteFunc(a.classesByFile[key], func(c string) bool { return c == class })
		}
		key := hostfs.Key(file)
		a.classesByFile[key] = append(a.classesByFile[key], class)
	}
	a.classTable.replace(class)
	a.classMap[class] = file
}

func (a *Autoload) classFile(class string) (string, bool) {
	if file, ok := a.classMap[class]; ok {
		return file, true
	}
	return a.classTable.lookup(class)
}

func (a *Autoload) classesIn(file string) []string {
	a.indexFiles.Do(func() {
		byFile := make(map[string][]string, len(a.classTable.entries)+len(a.classMap))
		add := func(class, file string) {
			key := hostfs.Key(file)
			byFile[key] = append(byFile[key], class)
		}
		for e := range a.classTable.live() {
			add(a.classTable.class(e), a.classTable.file(e))
		}
		for class, file := range a.classMap {
			add(class, file)
		}
		a.classesByFile = byFile
	})
	return a.classesByFile[hostfs.Key(file)]
}

func (a *Autoload) addPSR4(prefix string, dirs []string) {
	if prefix == token.TextNone {
		a.psr4Fallback = append(a.psr4Fallback, dirs...)
		return
	}
	if i, ok := a.psr4At[prefix]; ok {
		a.psr4[i].dirs = append(a.psr4[i].dirs, dirs...)
		return
	}
	a.psr4At[prefix] = len(a.psr4)
	a.psr4 = append(a.psr4, rule{prefix, dirs})
}

func (a *Autoload) addPSR0(prefix string, dirs []string) {
	if prefix == token.TextNone {
		a.psr0Fallback = append(a.psr0Fallback, dirs...)
		return
	}
	a.psr0 = append(a.psr0, rule{prefix, dirs})
}
