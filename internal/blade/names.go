package blade

import (
	"bytes"
	"hash/crc32"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	HintSeparator      = "::"
	namespaceSeparator = `\`
	anonymousClass     = `Illuminate\View\AnonymousComponent`
	dynamicClass       = `Illuminate\View\DynamicComponent`
	dynamicAlias       = "dynamic-component"
	componentNamespace = `\View\Components\`
	mailPrefix         = "mail::"
	defaultDirectory   = "components"
	indexName          = "index"
	bladeExtension     = ".blade.php"
	phpExtension       = ".php"
	classComponentName = "lw"
	zap                = "\u26A1"
	textZap            = "\u26A1\uFE0E"
	emojiZap           = "\u26A1\uFE0F"
)

var zaps = [...]string{zap, textZap, emojiZap}

type ClassShape struct{ Parameters []string }

type Entry uint8

const (
	File Entry = iota
	Directory
)

type Lookup interface {
	Class(name string) (ClassShape, bool)
	Entry(path string) (Entry, bool)
	Contents(path string) (string, bool)
}

type entry struct{ key, value string }

type entries []entry

func (e entries) get(key string) (string, bool) {
	for _, known := range e {
		if known.key == key {
			return known.value, true
		}
	}
	return "", false
}

func (e entries) set(key, value string) entries {
	for index := range e {
		if e[index].key == key {
			e[index].value = value
			return e
		}
	}
	return append(e, entry{key: key, value: value})
}

type hint struct {
	namespace string
	paths     []string
}

type Views struct {
	paths      []string
	hints      []hint
	extensions []string
}

func NewViews(paths []string) *Views {
	return &Views{
		paths:      slices.Clone(paths),
		extensions: []string{"blade.php", "php", "css", "html"},
	}
}

func (v *Views) AddLocation(path string) { v.paths = append(v.paths, path) }

func (v *Views) AddNamespace(namespace, path string) {
	for index := range v.hints {
		if v.hints[index].namespace == namespace {
			v.hints[index].paths = append(v.hints[index].paths, path)
			return
		}
	}
	v.hints = append(v.hints, hint{namespace: namespace, paths: []string{path}})
}

func (v *Views) AddExtension(extension string) {
	v.extensions = slices.Insert(slices.DeleteFunc(v.extensions, func(known string) bool { return known == extension }), 0, extension)
}

func (v *Views) hintPaths(namespace string) ([]string, bool) {
	for _, known := range v.hints {
		if known.namespace == namespace {
			return known.paths, true
		}
	}
	return nil, false
}

func (v *Views) Candidates(name string) ([]string, error) {
	name = strings.Trim(name, whitespace)
	paths, view := v.paths, name
	if strings.Index(name, HintSeparator) > 0 {
		segments := strings.Split(name, HintSeparator)
		if len(segments) != 2 {
			return nil, &InvalidViewNameError{Name: name}
		}
		hinted, ok := v.hintPaths(segments[0])
		if !ok {
			return nil, &UnknownHintError{Hint: segments[0]}
		}
		paths, view = hinted, segments[1]
	}
	relative := strings.ReplaceAll(view, ".", "/")
	candidates := make([]string, 0, len(paths)*len(v.extensions))
	for _, path := range paths {
		for _, extension := range v.extensions {
			candidates = append(candidates, filepath.Join(path, relative+"."+extension))
		}
	}
	return candidates, nil
}

func (v *Views) Find(name string, lookup Lookup) (string, error) {
	candidates, err := v.Candidates(name)
	if err != nil {
		return "", err
	}
	for _, candidate := range candidates {
		if _, ok := lookup.Entry(candidate); ok {
			return candidate, nil
		}
	}
	return "", &ViewNotFoundError{Name: name}
}

func (v *Views) Exists(name string, lookup Lookup) bool {
	_, err := v.Find(name, lookup)
	return err == nil
}

func (v *Views) Directories() []string {
	directories := slices.Clone(v.paths)
	for _, known := range v.hints {
		directories = append(directories, known.paths...)
	}
	return directories
}

func (v *Views) viewName(base, file string) (string, bool) {
	relative, err := filepath.Rel(base, file)
	if err != nil || relative == ".." || strings.HasPrefix(relative, "../") {
		return "", false
	}
	for _, extension := range v.extensions {
		stem, found := strings.CutSuffix(relative, "."+extension)
		if !found {
			continue
		}
		if strings.Contains(stem, ".") {
			return "", false
		}
		return strings.ReplaceAll(stem, "/", "."), true
	}
	return "", false
}

func (v *Views) NamesOf(file string) []string {
	var names []string
	for _, base := range v.paths {
		if name, ok := v.viewName(base, file); ok {
			names = append(names, name)
		}
	}
	for _, known := range v.hints {
		for _, base := range known.paths {
			if name, ok := v.viewName(base, file); ok {
				names = append(names, known.namespace+HintSeparator+name)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

type ComponentKind uint8

const (
	ComponentClass ComponentKind = iota
	ComponentView
	ComponentMail
)

type ComponentTarget struct {
	Kind ComponentKind
	Name string
}

type anonymousPath struct {
	path   string
	prefix string
	hash   string
}

type Components struct {
	appNamespace        string
	aliases             entries
	namespaces          entries
	anonymousPaths      []anonymousPath
	anonymousNamespaces entries
}

func formatClassName(component string) string {
	pieces := strings.Split(component, ".")
	for index, piece := range pieces {
		pieces[index] = ucfirst(Camel(piece))
	}
	return strings.Join(pieces, namespaceSeparator)
}

func guessViewName(name, prefix string) string {
	if !strings.HasSuffix(prefix, ".") {
		prefix += "."
	}
	if strings.Contains(name, HintSeparator) {
		return strings.Replace(name, HintSeparator, HintSeparator+prefix, 1)
	}
	return prefix + name
}

func NewComponents(appNamespace string) *Components {
	components := &Components{appNamespace: appNamespace}
	components.Component(dynamicAlias, dynamicClass, "")
	return components
}

func (c *Components) Component(class, alias, prefix string) {
	if strings.Contains(alias, namespaceSeparator) {
		class, alias = alias, class
	}
	if alias == "" {
		alias = derivedAlias(class)
	}
	if prefix != "" {
		alias = prefix + "-" + alias
	}
	c.aliases = c.aliases.set(alias, class)
}

func derivedAlias(class string) string {
	_, rest, found := strings.Cut(class, componentNamespace)
	if !found {
		return kebab(afterLast(class, namespaceSeparator))
	}
	segments := strings.Split(rest, namespaceSeparator)
	for index, segment := range segments {
		segments[index] = kebab(segment)
	}
	return strings.Join(segments, ":")
}

func (c *Components) ComponentNamespace(namespace, prefix string) {
	c.namespaces = c.namespaces.set(prefix, namespace)
}

func (c *Components) AnonymousComponentPath(views *Views, path, prefix string) {
	key := prefix
	if key == "" {
		key = path
	}
	hash := xxh128([]byte(key))
	views.AddNamespace(hash, path)
	c.anonymousPaths = append(c.anonymousPaths, anonymousPath{path: path, prefix: prefix, hash: hash})
}

func (c *Components) AnonymousComponentNamespace(directory, prefix string) {
	if prefix == "" {
		prefix = directory
	}
	c.anonymousNamespaces = c.anonymousNamespaces.set(prefix, strings.Trim(strings.ReplaceAll(directory, "/", "."), ". "))
}

func (c *Components) Resolve(component string, views *Views, lookup Lookup) (ComponentTarget, error) {
	if alias, ok := c.aliases.get(component); ok {
		if _, isClass := lookup.Class(alias); isClass {
			return ComponentTarget{Kind: ComponentClass, Name: alias}, nil
		}
		if views.Exists(alias, lookup) {
			return ComponentTarget{Kind: ComponentView, Name: alias}, nil
		}
		return ComponentTarget{}, &MissingAliasError{Alias: alias, Component: component}
	}
	if class, ok := c.classByNamespace(component, lookup); ok {
		return ComponentTarget{Kind: ComponentClass, Name: class}, nil
	}
	if class, ok := classOrNested(c.appNamespace+`View\Components\`+formatClassName(component), lookup); ok {
		return ComponentTarget{Kind: ComponentClass, Name: class}, nil
	}
	if view, ok := c.anonymousByNamespace(component, views, lookup); ok {
		return ComponentTarget{Kind: ComponentView, Name: view}, nil
	}
	if view, ok := c.anonymousByPath(component, views, lookup); ok {
		return ComponentTarget{Kind: ComponentView, Name: view}, nil
	}
	if strings.HasPrefix(component, mailPrefix) {
		return ComponentTarget{Kind: ComponentMail, Name: component}, nil
	}
	return ComponentTarget{}, &MissingComponentError{Component: component}
}

func classOrNested(class string, lookup Lookup) (string, bool) {
	if _, ok := lookup.Class(class); ok {
		return class, true
	}
	nested := class + namespaceSeparator + afterLast(class, namespaceSeparator)
	_, ok := lookup.Class(nested)
	return nested, ok
}

func (c *Components) classByNamespace(component string, lookup Lookup) (string, bool) {
	segments := strings.Split(component, HintSeparator)
	if len(segments) < 2 {
		return "", false
	}
	namespace, ok := c.namespaces.get(segments[0])
	if !ok {
		return "", false
	}
	return classOrNested(namespace+namespaceSeparator+formatClassName(segments[1]), lookup)
}

func firstExisting(views *Views, lookup Lookup, candidates ...string) (string, bool) {
	for _, candidate := range candidates {
		if views.Exists(candidate, lookup) {
			return candidate, true
		}
	}
	return "", false
}

func (c *Components) anonymousByNamespace(component string, views *Views, lookup Lookup) (string, bool) {
	candidates := entries{{key: component, value: defaultDirectory}}
	for _, known := range c.anonymousNamespaces {
		if strings.HasPrefix(component, known.key+HintSeparator) && known.key != component {
			candidates = append(candidates, known)
		}
	}
	for _, candidate := range candidates {
		name := after(component, candidate.key+HintSeparator)
		base := guessViewName(name, candidate.value)
		last := afterLast(afterLast(name, "."), ":")
		if view, ok := firstExisting(views, lookup, base, base+"."+indexName, base+"."+last); ok {
			return view, true
		}
	}
	return "", false
}

func (c *Components) anonymousByPath(component string, views *Views, lookup Lookup) (string, bool) {
	for _, path := range c.anonymousPaths {
		prefixed := path.prefix + HintSeparator
		if strings.Contains(component, HintSeparator) && !strings.HasPrefix(component, prefixed) {
			continue
		}
		formatted := component
		if strings.HasPrefix(component, prefixed) {
			formatted = after(component, HintSeparator)
		}
		base := path.hash + HintSeparator + formatted
		if view, ok := firstExisting(views, lookup, base, base+"."+indexName, base+"."+afterLast(formatted, ".")); ok {
			return view, true
		}
	}
	return "", false
}

type LivewireKind uint8

const (
	LivewireClass LivewireKind = iota
	LivewireMultiFile
	LivewireSingleFile
)

type LivewireTarget struct {
	Kind LivewireKind
	Name string
}

type LivewireFinder struct {
	classLocations  []string
	viewLocations   []string
	classNamespaces entries
	viewNamespaces  entries
	classComponents entries
	viewComponents  entries
}

func normalizeClass(class string) string { return strings.Trim(class, namespaceSeparator) }

func StripZaps(name string) string {
	for index := len(zaps) - 1; index >= 0; index-- {
		name = strings.ReplaceAll(name, zaps[index], "")
	}
	return name
}

func NewLivewireFinder(classNamespace string) *LivewireFinder {
	finder := &LivewireFinder{}
	finder.AddLocation("", classNamespace)
	return finder
}

func (f *LivewireFinder) AddLocation(viewPath, classNamespace string) {
	if classNamespace != "" {
		f.classLocations = append(f.classLocations, normalizeClass(classNamespace))
	}
	if viewPath != "" {
		f.viewLocations = append(f.viewLocations, viewPath)
	}
}

func (f *LivewireFinder) AddNamespace(namespace, viewPath, classNamespace string) {
	if classNamespace != "" {
		f.classNamespaces = f.classNamespaces.set(namespace, normalizeClass(classNamespace))
	}
	if viewPath != "" {
		f.viewNamespaces = f.viewNamespaces.set(namespace, viewPath)
	}
}

func (f *LivewireFinder) AddClassComponent(name, class string) {
	class = normalizeClass(class)
	if name == "" {
		name = classComponentName + strconv.FormatUint(uint64(crc32.ChecksumIEEE([]byte(class))), 10)
	}
	f.classComponents = f.classComponents.set(name, class)
}

func (f *LivewireFinder) AddViewComponent(name, path string) {
	f.viewComponents = f.viewComponents.set(name, path)
}

func (f *LivewireFinder) ViewDirectories() []string {
	directories := slices.Clone(f.viewLocations)
	for _, known := range f.viewNamespaces {
		directories = append(directories, known.value)
	}
	return directories
}

func NormalizeName(name string) string { return strings.ReplaceAll(StripZaps(name), "/", ".") }

func (f *LivewireFinder) Resolve(name string, lookup Lookup) (LivewireTarget, bool) {
	name = NormalizeName(name)
	if name == "" {
		return LivewireTarget{}, false
	}
	if class, ok := f.classComponent(name, lookup); ok {
		return LivewireTarget{Kind: LivewireClass, Name: class}, true
	}
	if path, ok := f.multiFile(name, lookup); ok {
		return LivewireTarget{Kind: LivewireMultiFile, Name: path}, true
	}
	if path, ok := f.singleFile(name, lookup); ok {
		return LivewireTarget{Kind: LivewireSingleFile, Name: path}, true
	}
	return LivewireTarget{}, false
}

func splitHint(name string) (string, string, bool) {
	namespace, component, found := strings.Cut(name, HintSeparator)
	if !found {
		return "", name, false
	}
	return namespace, component, true
}

func (f *LivewireFinder) classComponent(name string, lookup Lookup) (string, bool) {
	if namespace, component, hinted := splitHint(name); hinted {
		classNamespace, ok := f.classNamespaces.get(namespace)
		if !ok {
			return "", false
		}
		class := classFromName(component, []string{classNamespace}, lookup)
		_, ok = lookup.Class(class)
		return class, ok
	}
	if class, ok := f.classComponents.get(name); ok {
		return class, true
	}
	class := classFromName(name, f.classLocations, lookup)
	_, ok := lookup.Class(class)
	return class, ok
}

func classFromName(name string, namespaces []string, lookup Lookup) string {
	segments := strings.Split(name, ".")
	for index, segment := range segments {
		segments[index] = Studly(segment)
	}
	base := strings.Join(segments, namespaceSeparator)
	last := Studly(afterLast(name, "."))
	for _, namespace := range namespaces {
		prefix := namespaceSeparator + namespace + namespaceSeparator + base
		for _, candidate := range []string{prefix, prefix + `\Index`, prefix + namespaceSeparator + last} {
			normalized := normalizeClass(candidate)
			if _, ok := lookup.Class(normalized); ok {
				return normalized
			}
		}
	}
	return normalizeClass(base)
}

func (f *LivewireFinder) locations(name string) ([]string, string, bool) {
	namespace, component, hinted := splitHint(name)
	if !hinted {
		return f.viewLocations, name, true
	}
	location, ok := f.viewNamespaces.get(namespace)
	return []string{location}, component, ok
}

func livewireLayout(location, component string) (string, string) {
	location = strings.TrimRight(location, "/")
	leading, trailing := "", component
	if before, last, found := strings.CutLast(component, "."); found {
		leading, trailing = before, last
	}
	if leading == "" {
		return location, trailing
	}
	return filepath.Join(location, strings.ReplaceAll(leading, ".", "/")), trailing
}

func (f *LivewireFinder) registered(name string) (string, bool) {
	if _, _, hinted := splitHint(name); hinted {
		return "", false
	}
	return f.viewComponents.get(name)
}

func livewireCandidates(directory, trailing, extension string) []string {
	nested := filepath.Join(directory, trailing)
	candidates := make([]string, 0, 3*len(zaps)+3)
	for _, prefix := range zaps {
		candidates = append(candidates, filepath.Join(directory, prefix+trailing+extension))
	}
	for _, prefix := range zaps {
		candidates = append(candidates, filepath.Join(nested, prefix+indexName+extension))
	}
	for _, prefix := range zaps {
		candidates = append(candidates, filepath.Join(nested, prefix+trailing+extension))
	}
	return append(candidates,
		filepath.Join(directory, trailing+extension),
		filepath.Join(nested, indexName+extension),
		filepath.Join(nested, trailing+extension),
	)
}

type livewireSearch struct {
	extension       string
	registeredValid func(string) bool
	candidateValid  func(string) bool
}

func (f *LivewireFinder) search(name string, search livewireSearch) (string, bool) {
	registered, isRegistered := f.registered(name)
	if isRegistered && search.registeredValid(registered) {
		return registered, true
	}
	locations, component, ok := f.locations(name)
	if !ok {
		return "", false
	}
	for _, location := range locations {
		directory, trailing := livewireLayout(location, component)
		for _, candidate := range livewireCandidates(directory, trailing, search.extension) {
			if search.candidateValid(candidate) {
				return candidate, true
			}
		}
	}
	return registered, isRegistered
}

func isEntry(lookup Lookup, path string, kind Entry) bool {
	found, ok := lookup.Entry(path)
	return ok && found == kind
}

func (f *LivewireFinder) singleFile(name string, lookup Lookup) (string, bool) {
	valid := func(path string) bool {
		if !isEntry(lookup, path, File) {
			return false
		}
		contents, ok := lookup.Contents(path)
		return ok && IsSingleFileComponent(contents)
	}
	return f.search(name, livewireSearch{extension: bladeExtension, registeredValid: valid, candidateValid: valid})
}

func (f *LivewireFinder) multiFile(name string, lookup Lookup) (string, bool) {
	isDirectory := func(path string) bool { return isEntry(lookup, path, Directory) }
	return f.search(name, livewireSearch{
		registeredValid: isDirectory,
		candidateValid: func(candidate string) bool {
			base := filepath.Base(candidate)
			file := StripZaps(base)
			if strings.Contains(base, indexName) {
				file = indexName
			}
			_, hasClass := lookup.Entry(filepath.Join(candidate, file+phpExtension))
			_, hasView := lookup.Entry(filepath.Join(candidate, file+bladeExtension))
			return isDirectory(candidate) && hasClass && hasView
		},
	})
}

func skipQuoted(contents []byte, at int) (int, bool) {
	quote := contents[at]
	for position := at + 1; position < len(contents); position++ {
		switch contents[position] {
		case '\\':
			position++
		case quote:
			return position + 1, true
		}
	}
	return 0, false
}

func attributeGroup(contents []byte, at int) (int, bool) {
	if at >= len(contents) || contents[at] != '[' {
		return 0, false
	}
	position := at + 1
	for position < len(contents) {
		var ok bool
		switch contents[position] {
		case ']':
			return position + 1, true
		case '[':
			position, ok = attributeGroup(contents, position)
		case '\'', '"':
			position, ok = skipQuoted(contents, position)
		default:
			position, ok = position+1, true
		}
		if !ok {
			return 0, false
		}
	}
	return 0, false
}

func skipSpace(contents []byte, at int) int {
	for at < len(contents) && strings.IndexByte(asciiWhitespace, contents[at]) >= 0 {
		at++
	}
	return at
}

func newClassAt(contents []byte, at int) bool {
	const newKeyword = "new"
	if !bytes.HasPrefix(contents[at:], []byte(newKeyword)) || (at > 0 && isWordByte(contents[at-1])) {
		return false
	}
	afterNew := at + len(newKeyword)
	position := skipSpace(contents, afterNew)
	if position == afterNew {
		return false
	}
	for position < len(contents) && contents[position] == '#' {
		end, ok := attributeGroup(contents, position+1)
		if !ok {
			return false
		}
		position = skipSpace(contents, end)
	}
	end := position + len(classKeyword)
	return end <= len(contents) && string(contents[position:end]) == classKeyword && (end == len(contents) || !isWordByte(contents[end]))
}

func IsSingleFileComponent(contents string) bool {
	source := []byte(contents)
	open, ok := find(source, []byte(openTagPHP), 0)
	if !ok {
		return false
	}
	for at := open + len(openTagPHP); at < len(source); at++ {
		if newClassAt(source, at) {
			return true
		}
	}
	return false
}
