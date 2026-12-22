package scripts

import (
	"iter"
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	maxDepth        = 8
	maxValues       = 256
	migrationsGlob  = "*_*.php"
	formatVerb      = '%'
	formatString    = 's'
	wildcardAny     = '*'
	wildcardOne     = '?'
	hiddenPrefix    = '.'
	migrationsChild = "migrations"
)

type Files interface {
	Root() string
	Read(abs string) ([]byte, error)
	ClassFile(class string) (string, bool)
	Children(dir string) []string
	IsFile(abs string) bool
	IsDir(abs string) bool
	Env(name string) (string, bool)
}

type enclosing struct {
	name, parent string
	abstract     bool
}

type argumentValue struct {
	name   string
	values []string
	known  bool
}

type frame struct {
	directory string
	own       *enclosing
	late      string
	arguments []argumentValue
	depth     int
}

func frameOf(file string, own *enclosing, lateClass string) frame {
	f := frame{directory: path.Dir(file), own: own, late: lateClass}
	if f.late == token.TextNone && own != nil {
		f.late = own.name
	}
	return f
}

func (f frame) start(class Owner) (string, bool) {
	started := class.class
	switch {
	case class.relation == late:
		started = f.late
	case f.own == nil && class.relation != named:
		return token.TextNone, false
	case class.relation == own:
		started = f.own.name
	case class.relation == parent:
		started = f.own.parent
	}
	return started, started != token.TextNone
}

func (f frame) argument(position int, name string) ([]string, bool) {
	for _, a := range f.arguments {
		if a.name == name {
			return a.values, a.known
		}
	}
	at := 0
	for _, a := range f.arguments {
		if a.name != token.TextNone {
			continue
		}
		if at == position {
			return a.values, a.known
		}
		at++
	}
	return nil, false
}

type memberKind uint8

const (
	constantMember memberKind = iota
	methodMember
	propertyMember
)

type member struct {
	kind memberKind
	name string
}

type declaredState uint8

const (
	declaredHere declaredState = iota
	declaredInherited
	declaredOpaque
)

type found struct {
	state     declaredState
	location  Location
	enclosing enclosing
	parent    string
}

type shape struct {
	path       string
	name       string
	parent     string
	methods    map[string]bool
	forwarding map[string]bool
}

func (s shape) overrides(method string) bool { return s.methods[method] && !s.forwarding[method] }

type parsedClass struct {
	path  string
	src   string
	names *names.Table
	decl  symbols.ClassDecl
}

type resolver struct {
	files       Files
	application Application
	classes     map[string]*parsedClass
}

func newResolver(files Files, app Application) *resolver {
	return &resolver{files: files, application: app, classes: map[string]*parsedClass{}}
}

func normalized(p string) string {
	if p == token.TextNone {
		return p
	}
	return path.Clean(p)
}

func dirname(p string, levels int) string {
	current := normalized(p)
	for range levels {
		current = path.Dir(current)
	}
	return current
}

func joinedPath(base, relative string) string {
	if relative == token.TextNone {
		return base
	}
	return base + separator + strings.TrimLeft(relative, separator)
}

func format(pattern string, arguments []string) (string, bool) {
	var b strings.Builder
	remaining := arguments
	for i := 0; i < len(pattern); i++ {
		if pattern[i] != formatVerb {
			b.WriteByte(pattern[i])
			continue
		}
		i++
		if i == len(pattern) {
			return token.TextNone, false
		}
		switch pattern[i] {
		case formatVerb:
			b.WriteByte(formatVerb)
		case formatString:
			if len(remaining) == 0 {
				return token.TextNone, false
			}
			b.WriteString(remaining[0])
			remaining = remaining[1:]
		default:
			return token.TextNone, false
		}
	}
	return b.String(), true
}

func wildcard(pattern, name string) bool {
	if strings.HasPrefix(name, string(hiddenPrefix)) && !strings.HasPrefix(pattern, string(hiddenPrefix)) {
		return false
	}
	atPattern, atName, starPattern, starName := 0, 0, -1, 0
	for atName < len(name) {
		switch {
		case atPattern < len(pattern) && pattern[atPattern] == wildcardAny:
			starPattern, starName = atPattern, atName
			atPattern++
		case atPattern < len(pattern) && (pattern[atPattern] == wildcardOne || pattern[atPattern] == name[atName]):
			atPattern++
			atName++
		case starPattern >= 0:
			starName++
			atPattern, atName = starPattern+1, starName
		default:
			return false
		}
	}
	return strings.Trim(pattern[atPattern:], string(wildcardAny)) == token.TextNone
}

func (r *resolver) values(l Location, f frame) ([]string, bool) {
	var found []string
	switch l := l.(type) {
	case text:
		found = []string{string(l)}
	case directory:
		found = []string{f.directory}
	case under:
		found = []string{r.application.directory(Root(l))}
	case joined:
		return r.combined(l, f, func(left, right string) string { return left + right })
	case paths:
		return r.combined(l, f, joinedPath)
	case parentOf:
		of, ok := r.values(l.of, f)
		if !ok {
			return nil, false
		}
		for _, p := range of {
			found = append(found, dirname(p, l.levels))
		}
	case formatted:
		return r.formatted(l, f)
	case glob:
		patterns, ok := r.values(l.pattern, f)
		if !ok {
			return nil, false
		}
		for _, pattern := range patterns {
			found = append(found, r.glob(pattern)...)
		}
	case listing:
		return r.listed(l, f)
	case migrations:
		of, ok := r.values(l.paths, f)
		if !ok {
			return nil, false
		}
		for _, p := range of {
			if IsPHP(p) {
				found = append(found, p)
				continue
			}
			found = append(found, r.glob(joinedPath(p, migrationsGlob))...)
		}
	case each:
		for _, item := range l {
			values, ok := r.values(item, f)
			if !ok {
				return nil, false
			}
			found = append(found, values...)
		}
	case constant:
		return r.member(l.class, member{kind: constantMember, name: l.name}, f)
	case called:
		return r.member(l.class, member{kind: methodMember, name: l.method}, f)
	case property:
		return r.member(Owner{relation: late}, member{kind: propertyMember, name: string(l)}, f)
	case classOf:
		class, ok := f.start(l.class)
		if !ok {
			return nil, false
		}
		found = []string{class}
	case parameter:
		values, ok := f.argument(l.position, l.name)
		if !ok {
			return nil, false
		}
		found = values
	case environment:
		value, ok := r.variable(string(l))
		if !ok {
			return nil, false
		}
		found = []string{value}
	case coalesce:
		if variable, ok := l.first.(environment); ok {
			if _, set := r.variable(string(variable)); !set {
				return r.values(l.second, f)
			}
		}
		return r.values(l.first, f)
	case unknown:
		return nil, false
	}
	return found, len(found) <= maxValues
}

func (r *resolver) argumentValues(arguments []callArgument, f frame) []argumentValue {
	evaluated := make([]argumentValue, len(arguments))
	for i, arg := range arguments {
		values, known := r.values(arg.location, f)
		evaluated[i] = argumentValue{name: arg.name, values: values, known: known}
	}
	return evaluated
}

func (r *resolver) variable(name string) (string, bool) {
	if name != appBasePath {
		return token.TextNone, false
	}
	return r.files.Env(name)
}

func (r *resolver) combined(parts []Location, f frame, join func(left, right string) string) ([]string, bool) {
	if len(parts) == 0 {
		return nil, false
	}
	values, ok := r.values(parts[0], f)
	if !ok {
		return nil, false
	}
	for _, part := range parts[1:] {
		right, ok := r.values(part, f)
		if !ok {
			return nil, false
		}
		next := make([]string, 0, len(values)*len(right))
		for _, left := range values {
			for _, value := range right {
				next = append(next, join(left, value))
			}
		}
		if values = next; len(values) > maxValues {
			return nil, false
		}
	}
	return values, true
}

func (r *resolver) formatted(parts []Location, f frame) ([]string, bool) {
	if len(parts) == 0 {
		return nil, false
	}
	combinations := [][]string{nil}
	for _, argument := range parts[1:] {
		values, ok := r.values(argument, f)
		if !ok {
			return nil, false
		}
		next := make([][]string, 0, len(combinations)*len(values))
		for _, combination := range combinations {
			for _, value := range values {
				next = append(next, append(slices.Clip(combination), value))
			}
		}
		if combinations = next; len(combinations) > maxValues {
			return nil, false
		}
	}
	formats, ok := r.values(parts[0], f)
	if !ok {
		return nil, false
	}
	var found []string
	for _, pattern := range formats {
		for _, combination := range combinations {
			value, ok := format(pattern, combination)
			if !ok {
				return nil, false
			}
			found = append(found, value)
		}
	}
	return found, true
}

func (r *resolver) member(class Owner, m member, f frame) ([]string, bool) {
	if f.depth >= maxDepth {
		return nil, false
	}
	current, ok := f.start(class)
	if !ok {
		return nil, false
	}
	lateClass := f.late
	if class.relation == named {
		lateClass = current
	}
	for range maxDepth {
		declared, at, ok := r.declared(current, m)
		if !ok {
			return nil, false
		}
		switch declared.state {
		case declaredHere:
			inner := frame{directory: path.Dir(at), own: &declared.enclosing, late: lateClass, depth: f.depth + 1}
			return r.values(declared.location, inner)
		case declaredInherited:
			current = declared.parent
		case declaredOpaque:
			return nil, false
		}
	}
	return nil, false
}

func (r *resolver) class(name string) (*parsedClass, bool) {
	key := classKey(name)
	if parsed, ok := r.classes[key]; ok {
		return parsed, parsed != nil
	}
	r.classes[key] = nil
	file, ok := r.files.ClassFile(name)
	if !ok {
		return nil, false
	}
	data, err := r.files.Read(file)
	if err != nil {
		return nil, false
	}
	src := string(data)
	tree, err := parser.Parse(src, parserVersion)
	if err != nil {
		return nil, false
	}
	table := names.Resolve(tree, src)
	var decl symbols.ClassDecl
	ast.Walk(tree.Program(), func(n ast.Node) bool {
		if c, ok := symbols.ClassDeclOf(n); ok && !c.Name.IsNil() && strings.EqualFold(names.NameOf(table, c.Name, src), key) {
			decl = c
		}
		return decl.Name.IsNil()
	})
	if decl.Name.IsNil() {
		return nil, false
	}
	parsed := &parsedClass{path: file, src: src, names: table, decl: decl}
	r.classes[key] = parsed
	return parsed, true
}

func (c *parsedClass) reader() reader { return reader{src: c.src, names: c.names} }

func (c *parsedClass) parent() string {
	if !c.decl.Parent.IsNil() {
		return c.reader().resolved(c.decl.Parent)
	}
	return token.TextNone
}

func (c *parsedClass) name() string { return names.NameOf(c.names, c.decl.Name, c.src) }

func (r *resolver) declared(class string, m member) (found, string, bool) {
	parsed, ok := r.class(class)
	if !ok {
		return found{}, token.TextNone, false
	}
	located, ok := r.declaredIn(parsed, m)
	switch {
	case !ok && parsed.parent() == token.TextNone:
		return found{state: declaredOpaque}, parsed.path, true
	case !ok:
		return found{state: declaredInherited, parent: parsed.parent()}, parsed.path, true
	case located == nil:
		return found{state: declaredOpaque}, parsed.path, true
	}
	return found{state: declaredHere, location: located, enclosing: enclosing{name: parsed.name(), parent: parsed.parent()}}, parsed.path, true
}

func (r *resolver) declaredIn(class *parsedClass, m member) (Location, bool) {
	for in := range r.sources(class) {
		if located, ok := in.member(m); ok {
			return located, true
		}
	}
	return nil, false
}

func (r *resolver) sources(class *parsedClass) iter.Seq[*parsedClass] {
	return func(yield func(*parsedClass) bool) {
		seen := map[*parsedClass]bool{}
		pending := []*parsedClass{class}
		for len(pending) > 0 {
			next := pending[0]
			pending = pending[1:]
			if seen[next] {
				continue
			}
			seen[next] = true
			if !yield(next) {
				return
			}
			for _, trait := range next.traits() {
				if used, ok := r.class(trait); ok {
					pending = append(pending, used)
				}
			}
		}
	}
}

func (c *parsedClass) traits() []string {
	var used []string
	for _, declared := range c.decl.Members.All() {
		if use, ok := ast.As[ast.TraitUse](declared); ok {
			for _, name := range use.Traits().All() {
				used = append(used, c.reader().resolved(name))
			}
		}
	}
	return used
}

type declaredMethod struct {
	in     *parsedClass
	method ast.Method
}

func (r *resolver) methodOf(class, name string) (*parsedClass, declaredMethod, bool) {
	for current, depth := class, 0; current != token.TextNone && depth < maxDepth; depth++ {
		owner, ok := r.class(current)
		if !ok {
			break
		}
		for in := range r.sources(owner) {
			if method, ok := in.method(name); ok {
				return owner, declaredMethod{in: in, method: method}, true
			}
		}
		current = owner.parent()
	}
	return nil, declaredMethod{}, false
}

func (c *parsedClass) method(name string) (ast.Method, bool) {
	for _, declared := range c.decl.Members.All() {
		if method, ok := ast.As[ast.Method](declared); ok && strings.EqualFold(c.reader().text(method.Name().Node()), name) {
			return method, true
		}
	}
	return ast.Method{}, false
}

func (c *parsedClass) member(m member) (Location, bool) {
	if m.kind == methodMember {
		method, ok := c.method(m.name)
		if !ok {
			return nil, false
		}
		return c.returned(method), true
	}
	for _, declared := range c.decl.Members.All() {
		switch m.kind {
		case constantMember:
			constants, ok := ast.As[ast.ClassConst](declared)
			if !ok {
				continue
			}
			for _, item := range constants.Items().All() {
				if c.reader().text(item.Name().Node()) == m.name {
					return c.reader().location(item.Value()), true
				}
			}
		case propertyMember:
			properties, ok := ast.As[ast.Property](declared)
			if !ok {
				continue
			}
			for _, item := range properties.Items().All() {
				if ast.VariableName(c.src, item.Var()) != m.name {
					continue
				}
				if item.Default().IsNil() {
					return nil, true
				}
				return c.reader().location(item.Default()), true
			}
		}
	}
	return nil, false
}

func (c *parsedClass) returned(method ast.Method) Location {
	body := method.Body()
	if body.IsNil() || body.Stmts().Len() != 1 {
		return nil
	}
	ret, ok := ast.As[ast.Return](body.Stmts().At(0))
	if !ok || ret.Value().IsNil() {
		return nil
	}
	return c.reader().location(ret.Value())
}

func (r *resolver) shape(class string) (shape, bool) {
	parsed, ok := r.class(class)
	if !ok {
		return shape{}, false
	}
	s := shape{path: parsed.path, name: parsed.name(), parent: parsed.parent(), methods: map[string]bool{}, forwarding: map[string]bool{}}
	for _, declared := range parsed.decl.Members.All() {
		method, ok := ast.As[ast.Method](declared)
		if !ok {
			continue
		}
		name := lower(parsed.reader().text(method.Name().Node()))
		s.methods[name] = true
		if parsed.callsParent(method, name) {
			s.forwarding[name] = true
		}
	}
	return s, true
}

func (c *parsedClass) callsParent(method ast.Method, name string) bool {
	calls := false
	ast.Walk(method.Node(), func(n ast.Node) bool {
		call, ok := ast.As[ast.StaticCall](n)
		if !ok {
			return !calls
		}
		owner, isClass := c.reader().owner(call.Class())
		called, isNamed := c.reader().identifier(call.Name())
		calls = calls || isClass && isNamed && owner.relation == parent && lower(called) == name
		return !calls
	})
	return calls
}

func (r *resolver) lineage(class string) []shape {
	var found []shape
	for current := class; current != token.TextNone && len(found) < maxDepth; {
		s, ok := r.shape(current)
		if !ok {
			break
		}
		found = append(found, s)
		current = s.parent
	}
	return found
}

func (r *resolver) inherited(class string) iter.Seq[*parsedClass] {
	return func(yield func(*parsedClass) bool) {
		for _, s := range r.lineage(class) {
			declared, ok := r.class(s.name)
			if !ok {
				continue
			}
			for source := range r.sources(declared) {
				if !yield(source) {
					return
				}
			}
		}
	}
}

func (r *resolver) glob(pattern string) []string {
	current := []string{token.TextNone}
	cleaned := normalized(pattern)
	absolute := strings.HasPrefix(cleaned, separator)
	if absolute {
		current = []string{separator}
	}
	for segment := range strings.SplitSeq(strings.TrimPrefix(cleaned, separator), separator) {
		if !strings.ContainsAny(segment, string([]byte{wildcardAny, wildcardOne})) {
			for i, p := range current {
				current[i] = path.Join(p, segment)
			}
			continue
		}
		var next []string
		for _, dir := range current {
			for _, child := range r.files.Children(dir) {
				if wildcard(segment, path.Base(child)) {
					next = append(next, child)
				}
			}
		}
		current = next
	}
	current = slices.DeleteFunc(current, func(p string) bool { return !r.files.IsFile(p) })
	slices.Sort(current)
	return slices.Compact(current)
}

func (r *resolver) listed(l listing, f frame) ([]string, bool) {
	directories, ok := r.values(l.directory, f)
	if !ok {
		return nil, false
	}
	var found []string
	for _, dir := range directories {
		pending := []string{normalized(dir)}
		for len(pending) > 0 {
			current := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			for _, child := range r.files.Children(current) {
				name := path.Base(child)
				switch {
				case r.files.IsFile(child):
					if len(l.patterns) > 0 && !wildcard(l.patterns[0], name) {
						continue
					}
					if l.entries == entryNames {
						found = append(found, name)
					} else {
						found = append(found, child)
					}
				case l.depth == recursive:
					pending = append(pending, child)
				}
			}
		}
	}
	slices.Sort(found)
	return found, len(found) <= maxValues
}

func (r *resolver) oneOf(l Location, f frame) (string, bool) {
	values, ok := r.values(l, f)
	if !ok || len(values) != 1 {
		return token.TextNone, false
	}
	return values[0], true
}

func (r *resolver) single(l Location, dir string) (string, bool) {
	value, ok := r.oneOf(l, frame{directory: dir})
	return normalized(value), ok
}
