package routes

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	verbGet     = "GET"
	verbHead    = "HEAD"
	verbPost    = "POST"
	verbPut     = "PUT"
	verbPatch   = "PATCH"
	verbDelete  = "DELETE"
	verbOptions = "OPTIONS"
	verbQuery   = "QUERY"

	actionIndex   = "index"
	actionCreate  = "create"
	actionStore   = "store"
	actionShow    = "show"
	actionEdit    = "edit"
	actionUpdate  = "update"
	actionDestroy = "destroy"

	nameSeparator = "."
	wildcardOpen  = "{"
	wildcardClose = "}"
	unknownValue  = ""
	maxLoadDepth  = 16
)

var (
	resourceActions    = []string{actionIndex, actionCreate, actionStore, actionShow, actionEdit, actionUpdate, actionDestroy}
	singletonActions   = []string{actionShow, actionEdit, actionUpdate}
	creatableActions   = []string{actionCreate, actionStore, actionDestroy}
	destroyableActions = []string{actionDestroy}
)

type resourceKind uint8

const (
	manyRoutes resourceKind = iota
	singletonRoutes
)

func (k resourceKind) apiActions() []string {
	if k == singletonRoutes {
		return apiSingletonActions
	}
	return apiResourceActions
}

type resourceForm struct {
	kind resourceKind
	api  bool
	many bool
}

var resourceForms = map[string]resourceForm{
	"resource":      {kind: manyRoutes},
	"apiresource":   {kind: manyRoutes, api: true},
	"resources":     {kind: manyRoutes, many: true},
	"apiresources":  {kind: manyRoutes, api: true, many: true},
	"singleton":     {kind: singletonRoutes},
	"apisingleton":  {kind: singletonRoutes, api: true},
	"singletons":    {kind: singletonRoutes, many: true},
	"apisingletons": {kind: singletonRoutes, api: true, many: true},
}

type listing struct {
	texts []text
	set   bool
}

func (l listing) known() ([]string, bool) {
	if !l.set {
		return nil, false
	}
	values := make([]string, len(l.texts))
	for i, t := range l.texts {
		if t.unknown {
			return nil, false
		}
		values[i] = t.value
	}
	return values, true
}

type namesKind uint8

const (
	namesDefault namesKind = iota
	namesAll
	namesEach
	namesUnknown
)

type namedAction struct{ action, name text }

type resourceNames struct {
	kind namesKind
	all  text
	each []namedAction
}

type resource struct {
	kind        resourceKind
	name        text
	controller  text
	only        listing
	except      listing
	names       resourceNames
	prefix      setting
	middleware  []text
	excluded    []text
	shallow     bool
	creatable   bool
	destroyable bool
}

func (r resource) actions() []string {
	var defaults []string
	switch {
	case r.kind == manyRoutes:
		defaults = resourceActions
	case r.creatable:
		defaults = slices.Concat(singletonActions, creatableActions)
	case r.destroyable:
		defaults = slices.Concat(singletonActions, destroyableActions)
	default:
		defaults = singletonActions
	}
	only, limited := r.only.known()
	except, _ := r.except.known()
	return slices.DeleteFunc(slices.Clone(defaults), func(action string) bool {
		return limited && !slices.Contains(only, action) || slices.Contains(except, action)
	})
}

func (r resource) routeName(resource, action string) text {
	name := known(resource)
	switch r.names.kind {
	case namesAll:
		name = r.names.all
	case namesEach:
		for _, each := range slices.Backward(r.names.each) {
			if !each.action.unknown && each.action.value == action {
				return each.name
			}
		}
		if slices.ContainsFunc(r.names.each, func(each namedAction) bool { return each.action.unknown }) {
			return unknownText
		}
	case namesUnknown:
		return unknownText
	}
	prefix := token.TextNone
	if r.prefix.set {
		if r.prefix.unknown {
			return unknownText
		}
		prefix = r.prefix.value + nameSeparator
	}
	if name.unknown {
		return unknownText
	}
	return known(strings.Trim(prefix+name.value+nameSeparator+action, nameSeparator))
}

func lastSegment(name string) string { return name[strings.LastIndex(name, nameSeparator)+1:] }

func wildcard(segment string) string {
	return wildcardOpen + strings.ReplaceAll(segment, "-", "_") + wildcardClose
}

func resourceURI(resource string) string {
	if !strings.Contains(resource, nameSeparator) {
		return resource
	}
	segments := strings.Split(resource, nameSeparator)
	nested := make([]string, len(segments))
	for i, segment := range segments {
		nested[i] = segment + pathSeparator + wildcard(segment)
	}
	return strings.ReplaceAll(strings.Join(nested, pathSeparator), pathSeparator+wildcard(segments[len(segments)-1]), token.TextNone)
}

func (r resource) defined(name, action string) defined {
	shallow := name
	if r.shallow {
		shallow = lastSegment(name)
	}
	base := wildcard(lastSegment(name))
	resourceName, uri, methods := shallow, resourceURI(shallow)+pathSeparator+base, []string{verbDelete}
	switch {
	case r.kind == manyRoutes && action == actionIndex, r.kind == singletonRoutes && action == actionShow:
		resourceName, uri, methods = name, resourceURI(name), []string{verbGet}
	case action == actionCreate:
		resourceName, uri, methods = name, resourceURI(name)+pathSeparator+actionCreate, []string{verbGet}
	case action == actionStore:
		resourceName, uri, methods = name, resourceURI(name), []string{verbPost}
	case r.kind == manyRoutes && action == actionShow:
		methods = []string{verbGet}
	case r.kind == manyRoutes && action == actionEdit:
		uri, methods = resourceURI(shallow)+pathSeparator+base+pathSeparator+actionEdit, []string{verbGet}
	case r.kind == manyRoutes && action == actionUpdate:
		methods = []string{verbPut, verbPatch}
	case r.kind == singletonRoutes && action == actionEdit:
		uri, methods = resourceURI(shallow)+pathSeparator+actionEdit, []string{verbGet}
	case r.kind == singletonRoutes && action == actionUpdate:
		uri, methods = resourceURI(shallow), []string{verbPut, verbPatch}
	case r.kind == singletonRoutes:
		uri = resourceURI(shallow)
	}
	h := handler{kind: handlerUnknown}
	if !r.controller.unknown {
		h = handler{kind: handlerText, named: known(r.controller.value + ActionSeparator + action)}
	}
	return defined{
		methods: methods,
		uri:     known(uri),
		handler: h,
		attributes: group{
			name:       setTo(r.routeName(resourceName, action)),
			middleware: slices.Clone(r.middleware),
			excluded:   slices.Clone(r.excluded),
		},
	}
}

func (r resource) expanded() ([]group, []defined, bool) {
	if r.name.unknown {
		return nil, nil, false
	}
	name := r.name.value
	var extra []group
	if at := strings.LastIndex(name, pathSeparator); at >= 0 {
		extra = []group{{prefix: setTo(known(name[:at]))}}
		name = name[at+1:]
	}
	actions := r.actions()
	routes := make([]defined, len(actions))
	for i, action := range actions {
		routes[i] = r.defined(name, action)
	}
	return extra, routes, true
}

func joinedText(left setting, right text, join func(left, right string) string) text {
	if left.set && left.unknown || right.unknown {
		return unknownText
	}
	return known(join(left.value, right.value))
}

func namedAfter(old, next setting) setting {
	if !old.set {
		return next
	}
	return setTo(joinedText(old, next.text, func(old, next string) string { return old + next }))
}

func (g group) within(old group) group {
	namespace := old.namespace
	switch {
	case g.namespace.set && g.namespace.unknown:
		namespace = setTo(unknownText)
	case g.namespace.set && (strings.HasPrefix(g.namespace.value, classSeparator) || !old.namespace.set):
		namespace = setTo(known(strings.Trim(g.namespace.value, classSeparator)))
	case g.namespace.set && old.namespace.unknown:
		namespace = setTo(unknownText)
	case g.namespace.set:
		namespace = setTo(known(strings.Trim(old.namespace.value, classSeparator) + classSeparator + strings.Trim(g.namespace.value, classSeparator)))
	}
	prefix := old.prefix
	if g.prefix.set {
		prefix = setTo(joinedText(old.prefix, g.prefix.text, func(old, next string) string {
			return strings.Trim(old, pathSeparator) + pathSeparator + strings.Trim(next, pathSeparator)
		}))
	}
	controller, domain := old.controller, old.domain
	if g.controller.set {
		controller = g.controller
	}
	if g.domain.set {
		domain = g.domain
	}
	return group{
		prefix:     prefix,
		name:       namedAfter(old.name, g.name),
		namespace:  namespace,
		controller: controller,
		domain:     domain,
		middleware: slices.Concat(old.middleware, g.middleware),
		excluded:   slices.Concat(old.excluded, g.excluded),
	}
}

func routerPrefix(prefix, uri string) string {
	joined := strings.Trim(strings.Trim(prefix, pathSeparator)+pathSeparator+strings.Trim(uri, pathSeparator), pathSeparator)
	if joined == token.TextNone {
		return pathSeparator
	}
	return joined
}

func routePrefix(prefix, uri string) string {
	joined := strings.TrimRight(prefix, pathSeparator) + pathSeparator + strings.TrimLeft(uri, pathSeparator)
	if joined == pathSeparator {
		return joined
	}
	return strings.Trim(joined, pathSeparator)
}

type Hierarchy interface {
	Exists(class string) bool
	Is(class, ancestor string) bool
}

type Scope interface {
	Covers(abs string) bool
}

type ScriptSource struct {
	Path   string
	Script Script
}

type Declaring struct {
	Sources []ScriptSource
	Loaded  []scripts.Loaded
	Names   MiddlewareNames
	Classes Hierarchy
	Scope   Scope
}

type building struct {
	Declaring
	byPath   map[string]Script
	loaders  map[string][]scripts.Loaded
	contexts map[string][][]group
}

func Declare(d Declaring) []Declared {
	b := building{Declaring: d, byPath: map[string]Script{}, loaders: map[string][]scripts.Loaded{}, contexts: map[string][][]group{}}
	for _, s := range d.Sources {
		b.byPath[s.Path] = s.Script
	}
	for _, loaded := range d.Loaded {
		for _, file := range loaded.Files {
			b.loaders[file] = append(b.loaders[file], loaded)
		}
	}
	var declared []Declared
	for file, s := range d.Sources {
		if len(s.Script.registered) == 0 {
			continue
		}
		contexts := b.contextsOf(s.Path, 0)
		positions := make([]int, len(contexts))
		for _, r := range s.Script.registered {
			if !b.registers(s.Path, r) {
				continue
			}
			for at, context := range contexts {
				extra, routes, ok := r.registration.expanded()
				if !ok {
					continue
				}
				var merged group
				for _, g := range slices.Concat(context, r.groups, extra) {
					merged = g.within(merged)
				}
				for _, route := range routes {
					declared = append(declared, b.declared(merged, route, Precedence{File: file, Context: at, Position: positions[at]}))
					positions[at]++
				}
			}
		}
	}
	return declared
}

func (b *building) registers(path string, r registered) bool {
	if r.class == token.TextNone {
		return !b.Scope.Covers(path)
	}
	return b.Classes.Is(r.class, scripts.ServiceProvider)
}

func appendUnique(contexts [][]group, context []group) [][]group {
	if slices.ContainsFunc(contexts, func(known []group) bool { return sameGroups(known, context) }) {
		return contexts
	}
	return append(contexts, context)
}

func (b *building) lineContexts(includer string, line int, file string) [][]group {
	script, ok := b.byPath[includer]
	if !ok {
		return [][]group{nil}
	}
	var atLine, hinted []context
	name := filepath.Base(file)
	for _, c := range script.contexts {
		if c.line != line {
			continue
		}
		atLine = append(atLine, c)
		if c.file != token.TextNone && c.file == name {
			hinted = append(hinted, c)
		}
	}
	if len(hinted) > 0 {
		atLine = hinted
	}
	var found [][]group
	for _, c := range atLine {
		found = appendUnique(found, c.groups)
	}
	if len(found) == 0 {
		return [][]group{nil}
	}
	return found
}

func (b *building) contextsOf(file string, depth int) [][]group {
	if known, ok := b.contexts[file]; ok {
		return known
	}
	loaders := b.loaders[file]
	if len(loaders) == 0 {
		return [][]group{nil}
	}
	if depth >= maxLoadDepth {
		return nil
	}
	var contexts [][]group
	for _, loaded := range loaders {
		for _, outer := range b.contextsOf(loaded.Includer, depth+1) {
			for _, inner := range b.lineContexts(loaded.Includer, loaded.Line, file) {
				contexts = appendUnique(contexts, slices.Concat(outer, inner))
			}
		}
	}
	b.contexts[file] = contexts
	return contexts
}

func (b *building) action(h handler, g group) (Action, bool) {
	var written string
	switch h.kind {
	case handlerPair:
		if h.named.unknown {
			return Action{}, false
		}
		return Action{Class: className(h.class), Method: h.named.value}, true
	case handlerText:
		if h.named.unknown {
			return Action{}, false
		}
		written = h.named.value
	default:
		return Action{}, false
	}
	if g.controller.set && !b.Classes.Exists(className(written)) && !strings.Contains(written, ActionSeparator) {
		if g.controller.unknown {
			return Action{}, false
		}
		written = g.controller.value + ActionSeparator + written
	}
	if g.namespace.set {
		if g.namespace.unknown {
			return Action{}, false
		}
		if !strings.HasPrefix(written, classSeparator) && !strings.HasPrefix(written, g.namespace.value) {
			written = g.namespace.value + classSeparator + written
		}
	}
	class, method, ok := strings.Cut(written, ActionSeparator)
	if !ok {
		method = token.TextInvoke
	}
	return Action{Class: className(class), Method: method}, true
}

func (b *building) resolved(listed []text) []string {
	var found []string
	for _, t := range listed {
		if !t.unknown {
			found = append(found, b.Names.Resolve(t.value)...)
		}
	}
	return found
}

func (b *building) middleware(g, attributes group) []Middleware {
	excluded := map[string]bool{}
	for _, listed := range b.resolved(slices.Concat(g.excluded, attributes.excluded)) {
		class, _, _ := strings.Cut(listed, parameterSeparator)
		excluded[strings.ToLower(className(class))] = true
	}
	var found []Middleware
	for _, listed := range b.resolved(slices.Concat(g.middleware, attributes.middleware)) {
		class, parameters, _ := strings.Cut(listed, parameterSeparator)
		class = className(class)
		if !b.Classes.Exists(class) || excluded[strings.ToLower(class)] {
			continue
		}
		m := Middleware{Class: class}
		if parameters != token.TextNone {
			m.Parameters = strings.Split(parameters, parametersJoiner)
		}
		found = append(found, m)
	}
	return slices.CompactFunc(found, func(a, b Middleware) bool {
		return a.Class == b.Class && slices.Equal(a.Parameters, b.Parameters)
	})
}

func (b *building) declared(g group, d defined, precedence Precedence) Declared {
	uri, knownURI := token.TextNone, (!g.prefix.set || !g.prefix.unknown) && !d.uri.unknown
	if knownURI {
		uri = routerPrefix(g.prefix.value, d.uri.value)
	}
	var prefixes []text
	if d.attributes.prefix.set {
		prefixes = append(prefixes, d.attributes.prefix.text)
	}
	for _, prefix := range slices.Concat(prefixes, d.prefixes) {
		if prefix.unknown {
			knownURI = false
			continue
		}
		uri = routePrefix(prefix.value, uri)
	}
	if !knownURI {
		uri = unknownValue
	}
	name := namedAfter(g.name, d.attributes.name)
	for _, chained := range d.names {
		name = namedAfter(name, setTo(chained))
	}
	methods := slices.Clone(d.methods)
	if slices.Contains(methods, verbGet) && !slices.Contains(methods, verbHead) {
		methods = append(methods, verbHead)
	}
	route := Route{Methods: methods, URI: uri}
	if name.set && !name.unknown {
		route.Name = &name.value
	}
	domain := g.domain
	if d.attributes.domain.set {
		domain = d.attributes.domain
	}
	if domain.set {
		value := domain.value
		if domain.unknown {
			value = unknownValue
		}
		route.Domain = &value
	}
	declared := Declared{Route: route, Middleware: b.middleware(g, d.attributes), Precedence: &precedence}
	if action, ok := b.action(d.handler, g); ok {
		declared.Action = &action
	}
	return declared
}
