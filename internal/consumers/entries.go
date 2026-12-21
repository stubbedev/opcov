package consumers

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"

	"github.com/stubbedev/opcov/internal/markdown"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	classTestCase    = `PHPUnit\Framework\TestCase`
	attributeTest    = `PHPUnit\Framework\Attributes\Test`
	prefixTestMethod = "test"
)

var pestTestFunctions = []string{pestTest, pestIt, pestDescribe}

type entryKind uint8

const (
	entryRoute entryKind = iota
	entryCommand
	entryJob
	entryListener
	entryModelHook
	entryPHPUnitTest
	entryPestTest
	entryEveryRequest
	entryProvider
	entryMacro
	entryDriver
	entryConfigured
	entryMCPServer
	entryException
	entryKindCount
)

var entryKindNames = [entryKindCount]string{
	entryRoute:        "route",
	entryCommand:      "command",
	entryJob:          "job",
	entryListener:     "listener",
	entryModelHook:    "model_hook",
	entryPHPUnitTest:  "phpunit_test",
	entryPestTest:     "pest_test",
	entryEveryRequest: "every_request",
	entryProvider:     "provider",
	entryMacro:        "macro",
	entryDriver:       "driver",
	entryConfigured:   "configured",
	entryMCPServer:    "mcp_server",
	entryException:    "exception_handler",
}

type EntryPoint interface {
	kind() entryKind
	compareSame(other EntryPoint) int
	Describe() string
}

const (
	possiblePrefix   = "possible "
	unresolvedEvents = "events opcov cannot resolve"
)

func possibly(r target.Resolution, kind string) string {
	if r == target.Typed {
		return kind
	}
	return possiblePrefix + kind
}

func compareEntryPoints(a, b EntryPoint) int {
	if c := cmp.Compare(a.kind(), b.kind()); c != 0 {
		return c
	}
	return a.compareSame(b)
}

type kinded struct {
	Kind string `json:"kind"`
}

func kindOf(k entryKind) kinded { return kinded{Kind: entryKindNames[k]} }

type routeEntry struct {
	kinded
	routes.EntryJSON
	entry routes.Entry
}

func (routeEntry) kind() entryKind { return entryRoute }

func (e routeEntry) compareSame(other EntryPoint) int {
	return e.entry.Compare(other.(routeEntry).entry)
}

func (e routeEntry) Describe() string {
	return "route " + markdown.List(e.entry.Route.Methods) + " " + markdown.Code(e.entry.Route.URI) + " (" + e.entry.Runs.String() + ")"
}

type commandEntry struct {
	kinded
	Name string `json:"name"`
}

func (commandEntry) kind() entryKind { return entryCommand }

func (e commandEntry) compareSame(other EntryPoint) int {
	return cmp.Compare(e.Name, other.(commandEntry).Name)
}

func (e commandEntry) Describe() string { return "command " + markdown.Code(e.Name) }

type jobEntry struct{ kinded }

func (jobEntry) kind() entryKind            { return entryJob }
func (jobEntry) compareSame(EntryPoint) int { return 0 }
func (jobEntry) Describe() string           { return "queued job" }

type listenerEntry struct {
	kinded
	Events     []string          `json:"events"`
	Resolution target.Resolution `json:"resolution,omitempty"`
}

func (listenerEntry) kind() entryKind { return entryListener }

func (e listenerEntry) compareSame(other EntryPoint) int {
	o := other.(listenerEntry)
	return cmp.Or(slices.Compare(e.Events, o.Events), cmp.Compare(e.Resolution, o.Resolution))
}

func (e listenerEntry) Describe() string {
	heard := unresolvedEvents
	if len(e.Events) > 0 {
		heard = markdown.Codes(e.Events)
	}
	return possibly(e.Resolution, "listener") + " of " + heard
}

type modelHookEntry struct {
	kinded
	Model      string            `json:"model"`
	Instance   []string          `json:"instance"`
	Query      []string          `json:"query"`
	Resolution target.Resolution `json:"resolution,omitempty"`
}

func (modelHookEntry) kind() entryKind { return entryModelHook }

func (e modelHookEntry) compareSame(other EntryPoint) int {
	o := other.(modelHookEntry)
	return cmp.Or(cmp.Compare(e.Model, o.Model), slices.Compare(e.Instance, o.Instance), slices.Compare(e.Query, o.Query),
		cmp.Compare(e.Resolution, o.Resolution))
}

func (e modelHookEntry) Describe() string {
	return possibly(e.Resolution, "model hook") + " of " + markdown.Code(e.Model)
}

type phpunitEntry struct {
	kinded
	Classes []string `json:"classes"`
}

func (phpunitEntry) kind() entryKind { return entryPHPUnitTest }

func (e phpunitEntry) compareSame(other EntryPoint) int {
	return slices.Compare(e.Classes, other.(phpunitEntry).Classes)
}

func (e phpunitEntry) Describe() string { return "PHPUnit test in " + markdown.Codes(e.Classes) }

type pestTestEntry struct{ kinded }

func (pestTestEntry) kind() entryKind            { return entryPestTest }
func (pestTestEntry) compareSame(EntryPoint) int { return 0 }
func (pestTestEntry) Describe() string           { return "Pest test file" }

type everyRequestEntry struct {
	kinded
	Middleware string            `json:"middleware"`
	Resolution target.Resolution `json:"resolution,omitempty"`
}

func (everyRequestEntry) kind() entryKind { return entryEveryRequest }

func (e everyRequestEntry) compareSame(other EntryPoint) int {
	o := other.(everyRequestEntry)
	return cmp.Or(cmp.Compare(e.Middleware, o.Middleware), cmp.Compare(e.Resolution, o.Resolution))
}

func (e everyRequestEntry) Describe() string {
	return "every request, as " + possibly(e.Resolution, "global middleware") + " " + markdown.Code(e.Middleware)
}

func sortedEntries(entries []EntryPoint) []EntryPoint {
	slices.SortFunc(entries, compareEntryPoints)
	return slices.CompactFunc(entries, func(a, b EntryPoint) bool { return compareEntryPoints(a, b) == 0 })
}

func (s *Searcher) MemberEntries(member target.Target, listed routes.Table) []EntryPoint {
	if member.Kind != target.Method && member.Kind != target.Function {
		return []EntryPoint{}
	}
	f := s.framework()
	entries := []EntryPoint{}
	for _, entry := range listed.Entering(member) {
		entries = append(entries, routeEntry{kinded: kindOf(entryRoute), EntryJSON: entry.JSON(), entry: entry})
	}
	for _, every := range f.global.Entering(member) {
		entries = append(entries, everyRequestEntry{kinded: kindOf(entryEveryRequest), Middleware: every.Middleware, Resolution: every.Resolution})
	}
	triggers := f.triggers(member, nil)
	listeners := map[target.Resolution]*listenerEntry{}
	for _, t := range triggers {
		switch c := t.cause.(type) {
		case jobCause:
			entries = append(entries, jobEntry{kindOf(entryJob)})
		case commandCause:
			entries = append(entries, commandEntry{kinded: kindOf(entryCommand), Name: c.name})
		case modelHookCause:
			entries = append(entries, modelHookEntry{
				kinded: kindOf(entryModelHook), Model: c.model, Instance: nonNil(t.members(instanceSide)), Query: nonNil(t.members(querySide)), Resolution: t.resolution,
			})
		case listenerCause:
			if t.resolution != target.Typed && t.resolution != target.ByName {
				continue
			}
			heard, ok := listeners[t.resolution]
			if !ok {
				heard = &listenerEntry{kinded: kindOf(entryListener), Events: []string{}, Resolution: t.resolution}
				listeners[t.resolution] = heard
			}
			if c.event.kind != eventAny {
				heard.Events = append(heard.Events, c.event.name)
			}
		}
	}
	for _, heard := range listeners {
		heard.Events = sortedSet(heard.Events)
		entries = append(entries, *heard)
	}
	for _, r := range f.registry.members[refOf(member.Class, member.Member)] {
		entries = append(entries, r.entry)
	}
	if member.Kind == target.Method && member.Class != "" {
		entries = append(entries, f.mcpEntries(member)...)
		entries = append(entries, f.providerEntries(member)...)
		if classes := s.testClasses(member.Class, member.Member); len(classes) > 0 {
			entries = append(entries, phpunitEntry{kinded: kindOf(entryPHPUnitTest), Classes: classes})
		}
	}
	return sortedEntries(entries)
}

func nonNil(members []string) []string {
	if members == nil {
		return []string{}
	}
	return members
}

func (s *Searcher) ScriptEntries(path string) []EntryPoint {
	if s.pestFile(path) {
		return []EntryPoint{pestTestEntry{kindOf(entryPestTest)}}
	}
	return sortedEntries(append([]EntryPoint{}, s.framework().registry.scripts[path]...))
}

func (s *Searcher) testClasses(class, method string) []string {
	h := s.x.Hierarchy()
	if !h.Exists(classTestCase) || !h.Is(class, classTestCase) {
		return nil
	}
	lookup, ok := h.Lookup(target.Method, class, method)
	if !ok || lookup.Visibility() != symbols.Public {
		return nil
	}
	if !strings.HasPrefix(method, prefixTestMethod) && !s.markedTest(lookup.Declaring().Name(), lookup.Member().NameSpan()) {
		return nil
	}
	var classes []string
	for _, candidate := range append([]string{class}, h.Descendants(class)...) {
		k, ok := h.Class(candidate)
		if !ok || k.Decl().Flags()&symbols.Abstract != 0 {
			continue
		}
		if declaring, ok := h.Declaring(target.Method, candidate, method); ok && strings.EqualFold(declaring, class) {
			classes = append(classes, k.Name())
		}
	}
	return sortedSet(classes)
}

func (s *Searcher) markedTest(class string, name ast.Span) bool {
	k, ok := s.x.Hierarchy().Class(class)
	if !ok {
		return false
	}
	source, ok := s.x.Source(s.x.Project().Relative(k.Decl().File().Path()))
	if !ok {
		return false
	}
	marked := false
	ast.Walk(source.Tree.Program().Node(), func(n ast.Node) bool {
		if marked {
			return false
		}
		method, ok := ast.As[ast.Method](n)
		if !ok || method.Name().Span() != name {
			return true
		}
		for _, group := range method.Attrs().All() {
			for _, attribute := range group.Attrs().All() {
				if resolved, ok := source.Names.Lookup(attribute.Name().ID()); ok && strings.EqualFold(resolved.Name, attributeTest) {
					marked = true
				}
			}
		}
		return false
	})
	return marked
}

func (s *Searcher) pestFile(path string) bool {
	source, ok := s.x.Source(path)
	if !ok {
		return false
	}
	f := s.framework()
	for _, statement := range source.Tree.Program().Stmts().All() {
		expression, ok := ast.As[ast.ExprStmt](statement)
		if !ok {
			continue
		}
		fetch, ok := innermostFunction(expression.Expr())
		if !ok {
			continue
		}
		written, resolved := pestFunction(source.Names, fetch, source.Src)
		for _, name := range []string{resolved, written} {
			if slices.ContainsFunc(pestTestFunctions, func(test string) bool { return strings.EqualFold(test, name) }) && f.pest.declares(name) {
				return true
			}
		}
	}
	return false
}

func innermostFunction(e ast.Expr) (ast.ConstFetch, bool) {
	for {
		if call, ok := ast.As[ast.MethodCall](e); ok {
			e = call.Object()
			continue
		}
		call, ok := ast.As[ast.Call](e)
		if !ok {
			return ast.ConstFetch{}, false
		}
		return ast.As[ast.ConstFetch](call.Callee())
	}
}
