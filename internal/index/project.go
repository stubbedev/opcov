package index

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing/fstest"

	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/hostfs"

	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	RootManifest = "composer.json"
	noManifest   = "{}"
	opOpen       = "open"
	opRead       = "read"
	opStat       = "stat"

	errNotComposer = "%w: %s does not exist"
	errManifest    = "cannot read %s: %w"
	errAutoload    = "cannot read the autoload maps of %s: %w"
	errNotDumped   = "cannot read the autoload maps of %s: they are not generated; run composer install or composer dump-autoload"
)

var ErrNotComposer = errors.New("not a composer project")

type Overlaid struct {
	contents []byte
	present  bool
}

func Absent() Overlaid { return Overlaid{} }

func IsInput(path string) bool { return path == RootManifest || scripts.IsPHP(path) }

func Contents(contents []byte) Overlaid { return Overlaid{contents: contents, present: true} }

func (o Overlaid) Read() ([]byte, bool) { return o.contents, o.present }

type Project struct {
	root        string
	autoload    *composer.Autoload
	scope       []string
	development []string
	psr4        map[string]json.RawMessage
	developed   bool
	overlay     map[string]Overlaid
	disk        disk
	fsys        fs.FS
	env         composer.Environment
}

type autoloadRules struct {
	PSR4     map[string]json.RawMessage `json:"psr-4"`
	PSR0     map[string]json.RawMessage `json:"psr-0"`
	ClassMap []string                   `json:"classmap"`
	Files    []string                   `json:"files"`
}

type manifest struct {
	Autoload autoloadRules `json:"autoload"`
	Develop  autoloadRules `json:"autoload-dev"`
}

func Open(root string) (*Project, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf(errManifest, root, err)
	}
	p := &Project{root: root, disk: liveDisk{hostfs.OS()}, fsys: hostfs.OS(), env: composer.OSHost().Environ}
	if err := p.load(p.fsys); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Project) load(fsys fs.FS) error {
	sections, err := readManifest(fsys, filepath.Join(p.root, RootManifest))
	if err != nil {
		return err
	}
	host := composer.OSHost()
	host.FS = fsys
	autoload, err := composer.Load(host, p.root)
	if err != nil {
		return fmt.Errorf(errAutoload, p.root, err)
	}
	if autoload.Source() != composer.Generated {
		return fmt.Errorf(errNotDumped, p.root)
	}
	p.autoload, p.scope, p.development = autoload, sections.Autoload.scope(p.root), sections.Develop.scope(p.root)
	p.psr4 = sections.Autoload.PSR4
	if p.developed {
		p.scope = p.withDevelopment()
	}
	return nil
}

func readManifest(fsys fs.FS, path string) (manifest, error) {
	var sections manifest
	data, err := hostfs.ReadFile(fsys, path)
	if errors.Is(err, fs.ErrNotExist) {
		return sections, fmt.Errorf(errNotComposer, ErrNotComposer, path)
	}
	if err != nil {
		return sections, fmt.Errorf(errManifest, path, err)
	}
	if err := json.Unmarshal(data, &sections); err != nil {
		return sections, fmt.Errorf(errManifest, path, err)
	}
	return sections, nil
}

func directoriesOf(directories json.RawMessage) []string {
	var one string
	if json.Unmarshal(directories, &one) == nil {
		return []string{one}
	}
	var several []string
	if json.Unmarshal(directories, &several) == nil {
		return several
	}
	return nil
}

func (r autoloadRules) scope(root string) []string {
	var entries []string
	for _, prefixes := range []map[string]json.RawMessage{r.PSR4, r.PSR0} {
		for _, directories := range prefixes {
			entries = append(entries, directoriesOf(directories)...)
		}
	}
	entries = slices.Concat(entries, r.ClassMap, r.Files)
	scope := make([]string, len(entries))
	for i, entry := range entries {
		scope[i] = filepath.Join(root, entry)
	}
	slices.Sort(scope)
	return slices.Compact(scope)
}

func (p *Project) AppNamespace(base, app string) (string, bool) {
	for _, namespace := range slices.Sorted(maps.Keys(p.psr4)) {
		for _, directory := range directoriesOf(p.psr4[namespace]) {
			if filepath.Join(base, directory) == filepath.Clean(app) {
				return namespace, true
			}
		}
	}
	return "", false
}

func (p *Project) WithDevelopment() *Project {
	developed := *p
	developed.developed = true
	developed.scope = p.withDevelopment()
	return &developed
}

func (p *Project) withDevelopment() []string {
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(p.scope, p.development))))
}

func (p *Project) Overlaid(overlay map[string]Overlaid) (*Project, error) {
	overlaid := *p
	overlaid.overlay = make(map[string]Overlaid, len(overlay))
	files := fstest.MapFS{}
	for path, entry := range overlay {
		abs := filepath.Join(p.root, path)
		overlaid.overlay[abs] = entry
		if entry.present {
			files[hostfs.Name(abs)] = &fstest.MapFile{Data: entry.contents}
		}
	}
	fsys := overlayFS{base: hostfs.OS(), overlay: overlaid.overlay, files: files}
	overlaid.fsys = fsys
	manifest := filepath.Join(p.root, RootManifest)
	if slices.ContainsFunc(append(p.autoload.Layout().Inputs(), manifest), func(input string) bool {
		_, changed := overlaid.overlay[input]
		return changed
	}) {
		if err := overlaid.load(fsys.withManifest(manifest)); err != nil {
			return nil, err
		}
	}
	return &overlaid, nil
}

func (p *Project) on(s *snapshot) *Project {
	fixed := *p
	fixed.disk, fixed.fsys = s, s
	if overlay, ok := p.fsys.(overlayFS); ok {
		overlay.base = s
		fixed.fsys = overlay
	}
	return &fixed
}

func (p *Project) WithEnv(env composer.Environment) *Project {
	given := *p
	given.env = env
	return &given
}

func (p *Project) Root() string { return p.root }

func (p *Project) FS() fs.FS { return p.fsys }

func (p *Project) Autoload() *composer.Autoload { return p.autoload }

func (p *Project) Env(name string) (string, bool) { return p.env.Lookup(name) }

func (p *Project) Relative(abs string) string {
	relative, err := filepath.Rel(p.root, abs)
	if err != nil {
		return filepath.ToSlash(abs)
	}
	return filepath.ToSlash(relative)
}

func (p *Project) Absolute(relative string) string {
	return filepath.Join(p.root, filepath.FromSlash(relative))
}

func (p *Project) Read(abs string) ([]byte, error) { return hostfs.ReadFile(p.fsys, abs) }

func (p *Project) IsFile(abs string) bool {
	info, err := fs.Stat(p.fsys, hostfs.Name(abs))
	return err == nil && !info.IsDir()
}

func (p *Project) IsDir(abs string) bool {
	if info, err := fs.Stat(p.fsys, hostfs.Name(abs)); err == nil && info.IsDir() {
		return true
	}
	for path, entry := range p.overlay {
		if _, inside := hostfs.Within(abs, path); inside && entry.present {
			return true
		}
	}
	return false
}

func (p *Project) Children(dir string) []string {
	entries, _ := fs.ReadDir(p.fsys, hostfs.Name(dir))
	children := make([]string, 0, len(entries))
	for _, entry := range entries {
		children = append(children, filepath.Join(dir, entry.Name()))
	}
	for path, entry := range p.overlay {
		rest, inside := hostfs.Within(dir, path)
		if !inside || !entry.present {
			continue
		}
		first, _, _ := strings.Cut(filepath.ToSlash(rest), "/")
		children = append(children, filepath.Join(dir, first))
	}
	slices.Sort(children)
	return slices.Compact(children)
}

func (p *Project) ClassFile(class string) (string, bool) {
	for candidate := range p.autoload.Candidates(class) {
		if p.IsFile(candidate) {
			return candidate, true
		}
	}
	return "", false
}

func (p *Project) PlacesInSources(class string) bool {
	for candidate := range p.autoload.Candidates(class) {
		if p.Covers(candidate) {
			return true
		}
	}
	return false
}

func (p *Project) SourceFiles() []string { return p.filesUnder(p.scope) }

func (p *Project) Entries() []string { return slices.Clone(p.scope) }

func (p *Project) Covers(abs string) bool {
	return slices.ContainsFunc(p.scope, func(entry string) bool { return within(entry, abs) })
}

func (p *Project) AllFiles() []string { return p.filesUnder(slices.Concat(p.scope, p.development)) }

func (p *Project) filesUnder(entries []string) []string {
	var files []string
	for _, entry := range entries {
		files = append(files, p.disk.phpFiles(entry)...)
	}
	if len(p.overlay) > 0 {
		files = slices.DeleteFunc(files, func(file string) bool {
			entry, ok := p.overlay[file]
			return ok && !entry.present
		})
		for _, path := range slices.Sorted(maps.Keys(p.overlay)) {
			if p.overlay[path].present && scripts.IsPHP(path) && slices.ContainsFunc(entries, func(entry string) bool { return within(entry, path) }) {
				files = append(files, path)
			}
		}
	}
	slices.Sort(files)
	return slices.Compact(files)
}

func within(entry, path string) bool {
	_, inside := hostfs.Within(entry, path)
	return inside || hostfs.Same(entry, path)
}

func (p *Project) Vendored(abs string) bool { return within(p.autoload.VendorDir(), abs) }

type overlayFS struct {
	base    fs.FS
	overlay map[string]Overlaid
	files   fstest.MapFS
}

func (o overlayFS) withManifest(abs string) overlayFS {
	if entry, overlaid := o.overlay[abs]; !overlaid || entry.present {
		return o
	}
	o.overlay, o.files = maps.Clone(o.overlay), maps.Clone(o.files)
	o.overlay[abs] = Contents([]byte(noManifest))
	o.files[hostfs.Name(abs)] = &fstest.MapFile{Data: []byte(noManifest)}
	return o
}

func (o overlayFS) entry(name string) (Overlaid, bool) {
	entry, ok := o.overlay[hostfs.Abs(name)]
	return entry, ok
}

func (o overlayFS) Open(name string) (fs.File, error) {
	if entry, ok := o.entry(name); ok {
		if !entry.present {
			return nil, &fs.PathError{Op: opOpen, Path: name, Err: fs.ErrNotExist}
		}
		return o.files.Open(name)
	}
	return o.base.Open(name)
}

func (o overlayFS) ReadFile(name string) ([]byte, error) {
	if entry, ok := o.entry(name); ok {
		if !entry.present {
			return nil, &fs.PathError{Op: opRead, Path: name, Err: fs.ErrNotExist}
		}
		return slices.Clone(entry.contents), nil
	}
	return fs.ReadFile(o.base, name)
}

func (o overlayFS) Stat(name string) (fs.FileInfo, error) {
	if entry, ok := o.entry(name); ok {
		if !entry.present {
			return nil, &fs.PathError{Op: opStat, Path: name, Err: fs.ErrNotExist}
		}
		return o.files.Stat(name)
	}
	return fs.Stat(o.base, name)
}

func (o overlayFS) ReadDir(name string) ([]fs.DirEntry, error) { return fs.ReadDir(o.base, name) }
