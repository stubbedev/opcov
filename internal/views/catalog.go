package views

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/blade"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	ClassFactory           = `Illuminate\View\Factory`
	ClassBladeComponent    = `Illuminate\View\Component`
	ClassLivewireComponent = `Livewire\Component`

	Extension     = ".blade.php"
	phpOpen       = "<?php"
	phpClose      = "?>"
	maxDepth      = 32
	classSuffix   = ".php"
	indexName     = "index"
	viewSeparator = "."

	notUTF8      = "the template is not valid UTF-8, so it is not compiled"
	notCompiled  = "the template does not compile: %v"
	errReadView  = "cannot read %s: %w"
	errParseView = "cannot parse %s: %w"
)

type Files interface {
	scripts.Files
	Vendored(abs string) bool
}

type ClassPortion struct {
	Length         int
	TemplateOffset uint32
}

type Segment struct {
	Start    int
	Compiled *blade.Compiled
}

type Mount struct {
	Line    uint32
	Class   string
	Dynamic bool
}

type Template struct {
	ClassPortion *ClassPortion
	Segments     []Segment
	Names        []string
	Owners       []string
	Mounts       []Mount
}

func (t *Template) PrimaryName() (string, bool) {
	for _, name := range t.Names {
		if !strings.Contains(name, blade.HintSeparator) {
			return name, true
		}
	}
	if len(t.Names) == 0 {
		return "", false
	}
	return t.Names[0], true
}

func (t *Template) Lines() uint32 {
	if len(t.Segments) == 0 {
		return 1
	}
	return t.Segments[0].Compiled.LineCount()
}

func (t *Template) ClassLines() (uint32, bool) {
	if t.ClassPortion == nil || len(t.Segments) == 0 {
		return 0, false
	}
	return t.Segments[0].Compiled.TemplateLocation(t.ClassPortion.TemplateOffset + uint32(t.ClassPortion.Length)).Line, true
}

type Passed struct {
	Variable string
	Items    bool
	Known    bool
}

type Given struct {
	Key    string
	Passed Passed
}

type Flow struct {
	From     []string
	To       []string
	Inherits bool
	Passed   []Given
}

type Catalog struct {
	templates   map[string]*Template
	edges       map[string]map[string]bool
	composers   []Composer
	directories []string
	flows       []Flow
	renderers   map[string]map[string]bool
}

type File struct {
	Path     string
	Abs      string
	Contents string
}

type Compilation struct {
	Files   []File
	Catalog *Catalog
	Untyped []Untyped
	Kept    map[string]blade.Kept
}

func (c *Catalog) Template(path string) (*Template, bool) {
	t, ok := c.templates[path]
	return t, ok
}

func (c *Catalog) Templates() int { return len(c.templates) }

func (c *Catalog) Composers() []Composer { return c.composers }

func (c *Catalog) Flows() []Flow { return c.flows }

func (c *Catalog) Directories() []string { return c.directories }

func (c *Catalog) Holds(abs string) bool {
	return strings.HasSuffix(path.Base(abs), Extension) && slices.ContainsFunc(c.directories, func(directory string) bool {
		return within(directory, abs)
	})
}

func within(directory, abs string) bool {
	relative, err := filepath.Rel(directory, abs)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, "../")
}

func (c *Catalog) Aliases(name string) []string {
	aliases := map[string]bool{name: true}
	for _, t := range c.templates {
		if slices.Contains(t.Names, name) {
			for _, alias := range t.Names {
				aliases[alias] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(aliases))
}

func (c *Catalog) Renderers(name string) []string {
	return slices.Sorted(maps.Keys(c.renderers[name]))
}

func (c *Catalog) closure(name string) map[string]bool {
	seen := map[string]bool{}
	pending := []string{name}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for next := range c.edges[current] {
			if !seen[next] {
				seen[next] = true
				pending = append(pending, next)
			}
		}
	}
	return seen
}

func (c *Catalog) Rendering(matches func(rendered string) bool) []string {
	var found []string
	for _, name := range slices.Sorted(maps.Keys(c.edges)) {
		for rendered := range c.closure(name) {
			if matches(rendered) {
				found = append(found, name)
				break
			}
		}
	}
	return found
}

func templatesUnder(files Files, directory string, depth int, found map[string]bool) {
	if depth > maxDepth {
		return
	}
	for _, child := range files.Children(directory) {
		switch {
		case strings.HasSuffix(path.Base(child), Extension) && files.IsFile(child):
			found[child] = true
		case files.IsDir(child):
			templatesUnder(files, child, depth+1, found)
		}
	}
}

func classPortion(template string) (int, int, bool) {
	open := strings.Index(template, phpOpen)
	if open < 0 {
		return 0, 0, false
	}
	closing := strings.Index(template[open:], phpClose)
	if closing < 0 {
		return 0, 0, false
	}
	return open, open + closing + len(phpClose), true
}

func blanked(template string, start, end int) string {
	var b strings.Builder
	b.Grow(len(template))
	for at, r := range template {
		if at >= start && at < end && r != '\n' {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

type built struct {
	abs      string
	compiled *blade.Compiled
	class    string
	classed  bool
}

type compiling struct {
	built built
	kept  blade.Kept
	err   string
}

func compileOne(files Files, abs string, keeper *blade.Keeper, environment *blade.Environment, inputs *Inputs) (compiling, error) {
	data, err := files.Read(abs)
	if err != nil {
		return compiling{}, fmt.Errorf(errReadView, abs, err)
	}
	if !utf8.Valid(data) {
		return compiling{err: notUTF8}, nil
	}
	template := string(data)
	source := template
	b := built{abs: abs}
	if environment.Livewire != nil && blade.IsSingleFileComponent(template) {
		if start, end, ok := classPortion(template); ok {
			source = blanked(template, start, end)
			b.class, b.classed = blanked(template[:end], 0, start), true
		}
	}
	compiled, kept, err := keeper.Compile(inputs.Kept[abs], source, abs, inputs.Lookup)
	if err != nil {
		return compiling{kept: kept, err: fmt.Sprintf(notCompiled, err)}, nil
	}
	b.compiled = compiled
	return compiling{built: b, kept: kept}, nil
}

func contents(compiled *blade.Compiled, class string) (string, []Segment) {
	var b strings.Builder
	b.WriteString(class)
	b.WriteString(factoryPrologue)
	segments := []Segment{{Start: b.Len(), Compiled: compiled}}
	b.WriteString(compiled.PHP())
	for _, island := range compiled.Islands() {
		b.WriteString(phpClose)
		segments = append(segments, Segment{Start: b.Len(), Compiled: island.Compiled})
		b.WriteString(island.Compiled.PHP())
	}
	return b.String(), segments
}

type classViews struct {
	class string
	views map[string]bool
}

type linking struct {
	environment *blade.Environment
	lookup      blade.Lookup
	names       map[string][]string
	classViews  map[string]*classViews
	anonymous   map[string]string
}

func (l *linking) viewsOf(class string) []string {
	if found, ok := l.classViews[strings.ToLower(class)]; ok {
		return slices.Sorted(maps.Keys(found.views))
	}
	return nil
}

func (l *linking) livewire(name string) (blade.LivewireTarget, bool) {
	if l.environment.Livewire == nil {
		return blade.LivewireTarget{}, false
	}
	return l.environment.Livewire.Finder.Resolve(name, l.lookup)
}

func (l *linking) mountAnonymous(abs string, line uint32, mounts *[]Mount) {
	if class, ok := l.anonymous[abs]; ok {
		*mounts = append(*mounts, Mount{Line: line, Class: class})
	}
}

func (l *linking) rendered(compiled *blade.Compiled, mounts *[]Mount) map[string]bool {
	rendered := map[string]bool{}
	references := compiled.References()
	for _, view := range references.Views {
		for _, name := range view.Names {
			rendered[name] = true
		}
	}
	for _, component := range references.Components {
		switch component.Target.Kind {
		case blade.ComponentView:
			rendered[component.Target.Name] = true
		case blade.ComponentClass:
			for _, view := range l.viewsOf(component.Target.Name) {
				rendered[view] = true
			}
		case blade.ComponentMail:
		}
	}
	for _, mounted := range references.Livewire {
		if mounted.Component.Kind == blade.LivewireDynamic {
			*mounts = append(*mounts, Mount{Line: mounted.Location.Line, Dynamic: true})
			continue
		}
		target, ok := l.livewire(mounted.Component.Name)
		if !ok {
			continue
		}
		switch target.Kind {
		case blade.LivewireClass:
			for _, view := range l.viewsOf(target.Name) {
				rendered[view] = true
			}
			*mounts = append(*mounts, Mount{Line: mounted.Location.Line, Class: target.Name})
		case blade.LivewireSingleFile:
			for _, name := range l.names[target.Name] {
				rendered[name] = true
			}
			l.mountAnonymous(target.Name, mounted.Location.Line, mounts)
		case blade.LivewireMultiFile:
			view, _ := multiFile(target.Name)
			for _, name := range l.names[view] {
				rendered[name] = true
			}
			l.mountAnonymous(target.Name, mounted.Location.Line, mounts)
		}
	}
	return rendered
}

func directories(files Files, environment *blade.Environment) []string {
	found := environment.Views.Directories()
	if environment.Livewire != nil {
		found = append(found, environment.Livewire.Finder.ViewDirectories()...)
	}
	root := files.Root()
	found = slices.DeleteFunc(found, func(directory string) bool { return !within(root, directory) || files.Vendored(directory) })
	slices.Sort(found)
	return slices.Compact(found)
}

type inclusionFlow struct {
	inherits bool
	position int
	each     bool
}

func flowOf(inclusion blade.Inclusion) (inclusionFlow, bool) {
	switch inclusion {
	case blade.InclusionInclude, blade.InclusionIncludeIf, blade.InclusionIncludeAlias, blade.InclusionIncludeFirst, blade.InclusionExtends, blade.InclusionExtendsFirst:
		return inclusionFlow{inherits: true, position: 1}, true
	case blade.InclusionIncludeWhen, blade.InclusionIncludeUnless:
		return inclusionFlow{inherits: true, position: 2}, true
	case blade.InclusionIncludeIsolated, blade.InclusionComponent, blade.InclusionComponentFirst:
		return inclusionFlow{position: 1}, true
	case blade.InclusionEach:
		return inclusionFlow{each: true}, true
	case blade.InclusionComponentAlias:
	}
	return inclusionFlow{}, false
}

func isVariableName(name string) bool {
	return name != "" && strings.IndexFunc(name, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_'
	}) < 0
}

func flows(own []string, compiled *blade.Compiled) ([]Flow, error) {
	references := compiled.References()
	var found []Flow
	for _, view := range references.Views {
		f, ok := flowOf(view.Inclusion)
		if !ok {
			continue
		}
		passed, err := passedAt(view.Expression, f.position)
		if f.each {
			passed, err = each(view.Expression)
		}
		if err != nil {
			return nil, err
		}
		found = append(found, Flow{From: own, To: view.Names, Inherits: f.inherits, Passed: passed})
	}
	for _, component := range references.Components {
		if component.Target.Kind != blade.ComponentView {
			continue
		}
		passed := make([]Given, 0, len(component.Attributes))
		for _, attribute := range component.Attributes {
			given := Passed{}
			if attribute.Value.Kind == blade.AttributeExpression {
				if name, ok := strings.CutPrefix(strings.TrimSpace(attribute.Value.Text), token.TextVariablePrefix); ok && isVariableName(name) {
					given = Passed{Variable: name, Known: true}
				}
			}
			passed = append(passed, Given{Key: blade.Camel(attribute.Name), Passed: given})
		}
		found = append(found, Flow{From: own, To: []string{component.Target.Name}, Passed: passed})
	}
	return found, nil
}

func discovered(files Files, directories []string) []string {
	found := map[string]bool{}
	for _, directory := range directories {
		templatesUnder(files, directory, 0, found)
	}
	return slices.DeleteFunc(slices.Sorted(maps.Keys(found)), files.Vendored)
}

type compiledViews struct {
	built   []built
	untyped []Untyped
	kept    map[string]blade.Kept
}

func compiledAll(files Files, environment *blade.Environment, directories []string, inputs *Inputs) (compiledViews, error) {
	keeper, err := blade.NewKeeper(environment)
	if err != nil {
		return compiledViews{}, err
	}
	found := discovered(files, directories)
	results := make([]compiling, len(found))
	errs := make([]error, len(found))
	parallel.For(len(found), func(i int) { results[i], errs[i] = compileOne(files, found[i], keeper, environment, inputs) })
	if err := errors.Join(errs...); err != nil {
		return compiledViews{}, err
	}
	compiled := compiledViews{built: make([]built, 0, len(found)), kept: make(map[string]blade.Kept, len(found))}
	for i, result := range results {
		if result.kept.Stored != nil {
			compiled.kept[found[i]] = result.kept
		}
		if result.err != "" {
			compiled.untyped = append(compiled.untyped, Untyped{Path: relative(files.Root(), found[i]), Error: result.err})
			continue
		}
		compiled.built = append(compiled.built, result.built)
	}
	return compiled, nil
}

func relative(root, abs string) string {
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return filepath.ToSlash(abs)
	}
	return filepath.ToSlash(rel)
}

func newClassViews(hooks Hooks, environment *blade.Environment, livewireViews string, names map[string][]string, lookup blade.Lookup) map[string]*classViews {
	found := map[string]*classViews{}
	add := func(class string, views []string) {
		key := strings.ToLower(class)
		entry, ok := found[key]
		if !ok {
			entry = &classViews{class: class, views: map[string]bool{}}
			found[key] = entry
		}
		for _, view := range views {
			entry.views[view] = true
		}
	}
	for _, render := range hooks.renders {
		add(render.Class, render.Views)
	}
	if environment.Livewire == nil || livewireViews == "" {
		return found
	}
	rendering := maps.Clone(found)
	for _, abs := range slices.Sorted(maps.Keys(names)) {
		rel, err := filepath.Rel(livewireViews, abs)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		stem, ok := strings.CutSuffix(filepath.ToSlash(rel), Extension)
		if !ok {
			continue
		}
		target, ok := environment.Livewire.Finder.Resolve(strings.ReplaceAll(stem, "/", viewSeparator), lookup)
		if !ok || target.Kind != blade.LivewireClass {
			continue
		}
		if _, renders := rendering[strings.ToLower(target.Name)]; renders {
			continue
		}
		add(target.Name, names[abs])
	}
	return found
}

func multiFile(directory string) (string, string) {
	stem := blade.StripZaps(path.Base(directory))
	return path.Join(directory, stem+Extension), path.Join(directory, stem+classSuffix)
}

func firstAnonymous(abs, src string) (string, bool, error) {
	var start uint32
	found := false
	err := parser.Inspect(src, token.Latest, func(tree *ast.File) {
		ast.Walk(tree.Program(), func(n ast.Node) bool {
			if found {
				return false
			}
			if created, ok := ast.As[ast.New](n); ok && !created.Anonymous().IsNil() {
				start, found = created.Anonymous().Span().Start, true
				return false
			}
			return true
		})
	})
	if err != nil {
		return "", false, fmt.Errorf(errParseView, abs, err)
	}
	return codex.AnonymousClassName(abs, start), found, nil
}

type stored struct {
	built
	file     File
	portion  *ClassPortion
	segments []Segment
}

func storedAll(root string, compiled []built) []stored {
	found := make([]stored, len(compiled))
	for i, b := range compiled {
		text, segments := contents(b.compiled, b.class)
		found[i] = stored{built: b, file: File{Path: relative(root, b.abs), Abs: b.abs, Contents: text}, segments: segments}
		if b.classed {
			found[i].portion = &ClassPortion{Length: len(b.class)}
		}
	}
	return found
}

func anonymousOwners(files Files, all []stored) (map[string]string, []File, error) {
	owners := map[string]string{}
	var classes []File
	for _, t := range all {
		if t.portion != nil {
			class, ok, err := firstAnonymous(t.abs, t.file.Contents)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				owners[t.abs] = class
				continue
			}
		}
		directory := path.Dir(t.abs)
		view, classPath := multiFile(directory)
		if view != t.abs || !files.IsFile(classPath) {
			continue
		}
		data, err := files.Read(classPath)
		if err != nil {
			return nil, nil, fmt.Errorf(errReadView, classPath, err)
		}
		class, ok, err := firstAnonymous(classPath, string(data))
		if err != nil {
			return nil, nil, err
		}
		if ok {
			owners[directory] = class
			owners[t.abs] = class
			classes = append(classes, File{Path: relative(files.Root(), classPath), Abs: classPath, Contents: string(data)})
		}
	}
	return owners, classes, nil
}

func catalogued(l *linking, hooks Hooks, all []stored) (*Catalog, []File, error) {
	c := &Catalog{templates: map[string]*Template{}, edges: map[string]map[string]bool{}, composers: hooks.composers, renderers: map[string]map[string]bool{}}
	for _, entry := range l.classViews {
		for view := range entry.views {
			if c.renderers[view] == nil {
				c.renderers[view] = map[string]bool{}
			}
			c.renderers[view][entry.class] = true
		}
	}
	files := make([]File, 0, len(all))
	for _, t := range all {
		var mounts []Mount
		rendered := l.rendered(t.compiled, &mounts)
		for _, island := range islandsOf(t.compiled) {
			maps.Copy(rendered, l.rendered(island, &mounts))
		}
		own := l.names[t.abs]
		for _, compiled := range append([]*blade.Compiled{t.compiled}, islandsOf(t.compiled)...) {
			found, err := flows(own, compiled)
			if err != nil {
				return nil, nil, err
			}
			c.flows = append(c.flows, found...)
		}
		for _, name := range own {
			if c.edges[name] == nil {
				c.edges[name] = map[string]bool{}
			}
			maps.Copy(c.edges[name], rendered)
		}
		var owners []string
		for _, key := range slices.Sorted(maps.Keys(l.classViews)) {
			entry := l.classViews[key]
			if slices.ContainsFunc(own, func(name string) bool { return entry.views[name] }) {
				owners = append(owners, entry.class)
			}
		}
		if class, ok := l.anonymous[t.abs]; ok {
			owners = append(owners, class)
		}
		c.templates[t.file.Path] = &Template{ClassPortion: t.portion, Segments: t.segments, Names: own, Owners: owners, Mounts: mounts}
		files = append(files, t.file)
	}
	return c, files, nil
}

func islandsOf(compiled *blade.Compiled) []*blade.Compiled {
	islands := compiled.Islands()
	found := make([]*blade.Compiled, len(islands))
	for i, island := range islands {
		found[i] = island.Compiled
	}
	return found
}

func Rejected(path string, hooks Hooks) []Untyped {
	_, invalid := hooks.directives()
	found := make([]Untyped, len(invalid))
	for i, err := range invalid {
		found[i] = Untyped{Path: path, Error: fmt.Sprintf(rejectedDirective, err)}
	}
	return found
}

func Compile(inputs *Inputs, files Files) (Compilation, error) {
	w, err := wire(inputs)
	if err != nil {
		return Compilation{}, err
	}
	untyped := w.unevaluated
	dirs := directories(files, w.environment)
	compiled, err := compiledAll(files, w.environment, dirs, inputs)
	if err != nil {
		return Compilation{}, err
	}
	untyped = append(untyped, compiled.untyped...)
	names := make(map[string][]string, len(compiled.built))
	for _, b := range compiled.built {
		names[b.abs] = w.environment.Views.NamesOf(b.abs)
	}
	all := storedAll(files.Root(), compiled.built)
	anonymous, classes, err := anonymousOwners(files, all)
	if err != nil {
		return Compilation{}, err
	}
	l := &linking{
		environment: w.environment,
		lookup:      inputs.Lookup,
		names:       names,
		classViews:  newClassViews(inputs.Hooks, w.environment, w.livewireViews, names, inputs.Lookup),
		anonymous:   anonymous,
	}
	catalog, sources, err := catalogued(l, inputs.Hooks, all)
	if err != nil {
		return Compilation{}, err
	}
	catalog.directories = dirs
	return Compilation{Files: append(sources, classes...), Catalog: catalog, Untyped: untyped, Kept: compiled.kept}, nil
}
