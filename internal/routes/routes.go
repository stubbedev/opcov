package routes

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/target"
)

const ActionSeparator = "@"

const (
	closureAction      = "Closure"
	methodSeparator    = "|"
	parameterSeparator = ":"
	parametersJoiner   = ","
	classSeparator     = `\`
	handle             = "handle"
	terminate          = "terminate"
	authorize          = `Illuminate\Auth\Middleware\Authorize`

	errRoutes  = "cannot read the routes %s: %w"
	errJSON    = "the routes are not the JSON array `php artisan route:list --json` writes: %w"
	errNoClass = "the route %s runs the middleware %q, which names no class: `php artisan route:list` leaves a middleware group unexpanded unless it is given `-vv`, and an alias the application does not define stays a bare name"
)

type Route struct {
	Methods []string
	URI     string
	Name    *string
	Domain  *string
}

func (r Route) String() string { return strings.Join(r.Methods, methodSeparator) + " " + r.URI }

func compareOptional(a, b *string) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return cmp.Compare(*a, *b)
}

func (r Route) Compare(other Route) int {
	return cmp.Or(
		slices.Compare(r.Methods, other.Methods),
		cmp.Compare(r.URI, other.URI),
		compareOptional(r.Name, other.Name),
		compareOptional(r.Domain, other.Domain),
	)
}

type RunsKind uint8

const (
	RunsAction RunsKind = iota
	RunsController
	RunsMiddleware
	RunsAbility
)

var runsNames = [...]string{RunsAction: "action", RunsController: "controller", RunsMiddleware: "middleware", RunsAbility: "ability"}

func (k RunsKind) String() string { return runsNames[k] }

type Runs struct {
	Kind       RunsKind
	Parameters []string
	Ability    string
}

func (r Runs) String() string {
	switch r.Kind {
	case RunsController:
		return "controller token.TextConstructor"
	case RunsMiddleware:
		if len(r.Parameters) == 0 {
			return r.Kind.String()
		}
		return r.Kind.String() + " with " + strings.Join(r.Parameters, parametersJoiner)
	case RunsAbility:
		return r.Kind.String() + " " + r.Ability
	}
	return r.Kind.String()
}

func (r Runs) compare(other Runs) int {
	return cmp.Or(cmp.Compare(r.Kind, other.Kind), slices.Compare(r.Parameters, other.Parameters), cmp.Compare(r.Ability, other.Ability))
}

type Entry struct {
	Route Route
	Runs  Runs
}

func (e Entry) Compare(other Entry) int {
	return cmp.Or(e.Route.Compare(other.Route), e.Runs.compare(other.Runs))
}

type EntryJSON struct {
	Methods    []string  `json:"methods"`
	URI        string    `json:"uri"`
	Name       *string   `json:"name"`
	Domain     *string   `json:"domain"`
	As         string    `json:"as"`
	Parameters *[]string `json:"parameters,omitempty"`
	Ability    *string   `json:"ability,omitempty"`
}

func (e Entry) JSON() EntryJSON {
	out := EntryJSON{Methods: e.Route.Methods, URI: e.Route.URI, Name: e.Route.Name, Domain: e.Route.Domain, As: e.Runs.Kind.String()}
	switch e.Runs.Kind {
	case RunsMiddleware:
		parameters := append([]string{}, e.Runs.Parameters...)
		out.Parameters = &parameters
	case RunsAbility:
		out.Ability = &e.Runs.Ability
	}
	return out
}

func (e Entry) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	encoder := json.NewEncoder(&b)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(e.JSON()); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

type Action struct {
	Class  string
	Method string
}

type Middleware struct {
	Class      string
	Parameters []string
}

type Precedence struct {
	File     int
	Context  int
	Position int
}

type Declared struct {
	Route      Route
	Action     *Action
	Middleware []Middleware
	Precedence *Precedence
}

type Routes struct {
	Source   string
	Declared []Declared
}

type listed struct {
	Domain     *string  `json:"domain"`
	Method     string   `json:"method"`
	URI        string   `json:"uri"`
	Name       *string  `json:"name"`
	Action     string   `json:"action"`
	Middleware []string `json:"middleware"`
}

func className(written string) string { return strings.TrimLeft(written, classSeparator) }

func CalledAction(written string) Action {
	class, method, ok := strings.Cut(written, ActionSeparator)
	if !ok {
		method = token.TextInvoke
	}
	return Action{Class: className(class), Method: method}
}

func parseAction(written string) *Action {
	if written == closureAction {
		return nil
	}
	action := CalledAction(written)
	return &action
}

func parseMiddleware(written string) (Middleware, bool) {
	if written == closureAction {
		return Middleware{}, false
	}
	class, parameters, ok := strings.Cut(written, parameterSeparator)
	if !ok {
		return Middleware{Class: className(written)}, true
	}
	return Middleware{Class: className(class), Parameters: strings.Split(parameters, parametersJoiner)}, true
}

func Parse(source string, data []byte) (Routes, error) {
	var all []listed
	if err := json.Unmarshal(data, &all); err != nil {
		return Routes{}, fmt.Errorf(errRoutes, source, fmt.Errorf(errJSON, err))
	}
	declared := make([]Declared, len(all))
	for i, l := range all {
		d := Declared{
			Route:  Route{Methods: strings.Split(l.Method, methodSeparator), URI: l.URI, Name: l.Name, Domain: l.Domain},
			Action: parseAction(l.Action),
		}
		for _, written := range l.Middleware {
			if m, ok := parseMiddleware(written); ok {
				d.Middleware = append(d.Middleware, m)
			}
		}
		declared[i] = d
	}
	return Routes{Source: source, Declared: declared}, nil
}

type Classes interface {
	Exists(class string) bool
	Declaring(kind target.Kind, class, member string) (string, bool)
}

type Places interface {
	PlacesInSources(class string) bool
	ClassFile(class string) (string, bool)
}

type Gate interface {
	Checked(ability, subject string) []target.Target
	Bound(class, method, parameter string) (string, bool)
}

type methodKey struct {
	class  string
	method string
}

type Table struct {
	byMethod map[methodKey][]Entry
	declared []Declared
	names    map[string][]int
}

type builder struct {
	classes Classes
	gate    Gate
	table   Table
}

func (b *builder) enter(declaring, method string, route Route, runs Runs) {
	key := methodKey{strings.ToLower(declaring), strings.ToLower(method)}
	b.table.byMethod[key] = append(b.table.byMethod[key], Entry{Route: route, Runs: runs})
}

func (b *builder) enterDeclared(class, method string, route Route, runs Runs) {
	if declaring, ok := b.classes.Declaring(target.Method, class, method); ok {
		b.enter(declaring, method, route, runs)
	}
}

func (b *builder) action(route Route, action Action) {
	b.enterDeclared(action.Class, action.Method, route, Runs{Kind: RunsAction})
	b.enterDeclared(action.Class, token.TextConstructor, route, Runs{Kind: RunsController})
}

type declaredMethod struct{ declaring, method string }

func middlewareMethods(classes Classes, class string) []declaredMethod {
	var methods []declaredMethod
	for _, method := range []string{handle, token.TextInvoke} {
		if declaring, ok := classes.Declaring(target.Method, class, method); ok {
			methods = append(methods, declaredMethod{declaring, method})
			break
		}
	}
	for _, method := range []string{token.TextConstructor, terminate} {
		if declaring, ok := classes.Declaring(target.Method, class, method); ok {
			methods = append(methods, declaredMethod{declaring, method})
		}
	}
	return methods
}

func (b *builder) middleware(route Route, m Middleware) {
	runs := Runs{Kind: RunsMiddleware, Parameters: m.Parameters}
	for _, found := range middlewareMethods(b.classes, m.Class) {
		b.enter(found.declaring, found.method, route, runs)
	}
}

func (b *builder) subject(action *Action, models []string) string {
	if len(models) == 0 {
		return ""
	}
	model := strings.TrimSpace(models[0])
	if strings.Contains(model, classSeparator) {
		return className(model)
	}
	if action == nil {
		return ""
	}
	bound, _ := b.gate.Bound(action.Class, action.Method, model)
	return bound
}

func (b *builder) abilities(route Route, action *Action, m Middleware) {
	if !strings.EqualFold(m.Class, authorize) || len(m.Parameters) == 0 {
		return
	}
	ability := m.Parameters[0]
	runs := Runs{Kind: RunsAbility, Ability: ability}
	for _, reached := range b.gate.Checked(ability, b.subject(action, m.Parameters[1:])) {
		b.enterDeclared(reached.Class, reached.Member, route, runs)
	}
}

func Check(routes Routes, classes Classes, places Places) error {
	for _, d := range routes.Declared {
		for _, m := range d.Middleware {
			if classes.Exists(m.Class) || places.PlacesInSources(m.Class) {
				continue
			}
			if _, ok := places.ClassFile(m.Class); ok {
				continue
			}
			return fmt.Errorf(errRoutes, routes.Source, fmt.Errorf(errNoClass, d.Route, m.Class))
		}
	}
	return nil
}

func DeclaredTable(declared []Declared, classes Classes, gate Gate) Table {
	b := builder{classes: classes, gate: gate, table: Table{byMethod: map[methodKey][]Entry{}, declared: declared, names: map[string][]int{}}}
	for position, d := range declared {
		if d.Action != nil {
			b.action(d.Route, *d.Action)
		}
		for _, m := range d.Middleware {
			b.middleware(d.Route, m)
			b.abilities(d.Route, d.Action, m)
		}
		if d.Route.Name != nil {
			b.table.names[*d.Route.Name] = append(b.table.names[*d.Route.Name], position)
		}
	}
	for key, entries := range b.table.byMethod {
		slices.SortFunc(entries, Entry.Compare)
		b.table.byMethod[key] = slices.CompactFunc(entries, func(a, b Entry) bool { return a.Compare(b) == 0 })
	}
	return b.table
}

func (t Table) Declared() []Declared { return t.declared }

func (t Table) Named(name string) []Declared {
	positions := t.names[name]
	found := make([]Declared, len(positions))
	for i, position := range positions {
		found[i] = t.declared[position]
	}
	return found
}

func (t Table) Entering(member target.Target) []Entry {
	if member.Kind != target.Method || member.Class == "" {
		return nil
	}
	return t.byMethod[methodKey{strings.ToLower(member.Class), strings.ToLower(member.Member)}]
}

type Entered struct {
	Member string  `json:"member"`
	Routes []Entry `json:"routes"`
}

func (t Table) Entered(members []target.Target) []Entered {
	byMember := map[string][]Entry{}
	for _, member := range members {
		if entries := t.Entering(member); len(entries) > 0 {
			byMember[member.String()] = entries
		}
	}
	entered := make([]Entered, 0, len(byMember))
	for _, member := range slices.Sorted(maps.Keys(byMember)) {
		entered = append(entered, Entered{Member: member, Routes: byMember[member]})
	}
	return entered
}

type Canonical interface {
	Classes
	Canonical(class string) string
}

type EveryRequest struct {
	Middleware string
	Resolution target.Resolution
}

type GlobalMiddleware struct {
	entered map[methodKey]map[string]target.Resolution
}

func Global(items []Item, classes Canonical) GlobalMiddleware {
	g := GlobalMiddleware{entered: map[methodKey]map[string]target.Resolution{}}
	for _, item := range items {
		class := classes.Canonical(item.Class)
		for _, found := range middlewareMethods(classes, class) {
			key := methodKey{strings.ToLower(found.declaring), strings.ToLower(found.method)}
			if g.entered[key] == nil {
				g.entered[key] = map[string]target.Resolution{}
			}
			if kept, ok := g.entered[key][class]; !ok || item.Resolution < kept {
				g.entered[key][class] = item.Resolution
			}
		}
	}
	return g
}

func (g GlobalMiddleware) Entering(member target.Target) []EveryRequest {
	if member.Kind != target.Method || member.Class == "" {
		return nil
	}
	entered := g.entered[methodKey{strings.ToLower(member.Class), strings.ToLower(member.Member)}]
	found := make([]EveryRequest, 0, len(entered))
	for _, class := range slices.Sorted(maps.Keys(entered)) {
		found = append(found, EveryRequest{Middleware: class, Resolution: entered[class]})
	}
	return found
}
