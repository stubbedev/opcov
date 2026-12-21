package consumers

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

type Use struct {
	Path       string
	Line       uint32
	Target     string
	Resolution target.Resolution
	Key        EntryKey
	calls      []dispatchedCall
}

type Untyped struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

func Unfollowed(unfollowed []scripts.Unfollowed) []Untyped {
	found := make([]Untyped, len(unfollowed))
	for i, u := range unfollowed {
		found[i] = Untyped{Path: u.Path, Error: u.Error()}
	}
	return found
}

type Search struct {
	Uses     []Use
	Analysed int
	Untyped  []Untyped
}

type copyOf struct {
	user   string
	parent string
}

type resolved struct {
	line      uint32
	scope     index.Scope
	copies    []copyOf
	reference Reference
	floor     target.Resolution
	routed    *routes.Action
}

type facts struct {
	resolved   []resolved
	words      map[string]bool
	dynamic    bool
	untyped    string
	registered registered
	wired      wired
}

func (f *facts) mentions(needles map[string]bool, namesMembers bool) bool {
	if namesMembers && f.dynamic {
		return true
	}
	for word := range needles {
		if f.words[word] {
			return true
		}
	}
	return false
}

type memo struct {
	once  sync.Once
	facts atomic.Pointer[facts]
}

type Searcher struct {
	x         *index.Index
	memos     []*memo
	lowered   []string
	dynamic   []func() bool
	hooks     []*hooks
	wirings   []*wiring
	listed    *routes.Routes
	pest      func() *pestCases
	framework func() *framework
	plugins   []analyzer.Plugin
	analyzers *sync.Pool
}

func New(x *index.Index, plugins []analyzer.Plugin) *Searcher {
	sources := x.Sources()
	s := &Searcher{
		x: x, memos: make([]*memo, len(sources)), lowered: make([]string, len(sources)), dynamic: make([]func() bool, len(sources)),
		hooks: make([]*hooks, len(sources)), wirings: make([]*wiring, len(sources)), plugins: plugins,
	}
	for i, source := range sources {
		s.reset(i, source)
	}
	s.analyzers = s.analyzersWith()
	return s
}

func (s *Searcher) analyzersWith(plugins ...analyzer.Plugin) *sync.Pool {
	cfg := analyzer.Configure(analyzer.DefaultLevel)
	cfg.Plugins = slices.Concat(s.plugins, plugins)
	return &sync.Pool{New: func() any { return analyzer.New(s.x.Codebase(), cfg) }}
}

func (s *Searcher) reset(i int, source *index.Source) {
	s.memos[i] = &memo{}
	s.lowered[i] = strings.ToLower(source.Src)
	s.dynamic[i] = sync.OnceValue(func() bool { return namesDynamically(source) })
	s.hooks[i] = nil
	s.wirings[i] = nil
	s.pest = sync.OnceValue(s.newPestCases)
	s.framework = sync.OnceValue(s.newFramework)
}

func (s *Searcher) newPestCases() *pestCases {
	parallel.For(len(s.hooks), func(i int) {
		if s.hooks[i] == nil {
			s.hooks[i] = scanHooks(s.x.Sources()[i])
		}
	})
	return newPestCases(s.x, s.hooks)
}

func (s *Searcher) newFramework() *framework {
	pest := s.pest()
	f := newFramework(s.x.Hierarchy(), s.hooks)
	configuration := middlewareConfiguration(s.x)
	declared := declaredRoutes(s.x, s.hooks, configuration.Names)
	if s.listed != nil {
		declared = s.listed.Declared
	}
	f.routes = routes.DeclaredTable(declared, f.h, s.x.Project(), Gate{h: f.h, g: &f.gate})
	f.global = routes.Global(configuration.Global, f.h)
	f.pest = pest
	f.supply = sync.OnceValue(s.newSupply)
	f.providers = f.reachProviders(s.x.Providers(), s.hooks)
	settings := s.x.Configuration()
	chosen := selecting{h: f.h, configuration: settings, methods: declaredManagers(s.hooks)}
	f.configured(chosen)
	registering := s.registering()
	parallel.For(len(registering), func(i int) { s.facts(registering[i]) })
	for _, i := range registering {
		f.registry.merge(s.x.Sources()[i], s.facts(i).registered, chosen)
	}
	f.narrowed = s.narrowed(registering, f.registry.mixed)
	return f
}

func (s *Searcher) registering() []int {
	h := s.x.Hierarchy()
	var found []int
	for i, scanned := range s.hooks {
		if scanned.registers || scanned.handles && handlesExceptions(h, s.x.Sources()[i]) {
			found = append(found, i)
		}
	}
	return found
}

func handlesExceptions(h *index.Hierarchy, source *index.Source) bool {
	if listed(source.References, classExceptions) || listed(source.References, classExceptionHandler) {
		return true
	}
	for class := range source.Scan.Classes() {
		if h.Exists(classExceptionHandler) && h.Is(class.Name(), classExceptionHandler) {
			return true
		}
	}
	return false
}

func (s *Searcher) Edit(path string, contents []byte) (index.Rebuild, error) {
	edited, err := s.x.Edit(path, contents)
	if err != nil || edited.Rebuild != index.InPlace {
		return edited.Rebuild, err
	}
	i, _ := s.x.Position(path)
	s.reset(i, s.x.Sources()[i])
	parallel.For(len(s.memos), func(i int) {
		if edited.Names.MentionedIn(s.x.Sources()[i].Src) {
			s.memos[i] = &memo{}
		}
	})
	s.facts(i)
	return edited.Rebuild, nil
}

func (s *Searcher) ShareUnaffected(donor *Searcher, changed []string) []string {
	affected, ok := s.x.Affected(donor.x, changed, implicitMethods)
	if !ok || !s.pest().same(donor.pest()) {
		return nil
	}
	shared := make([]bool, len(s.memos))
	parallel.For(len(s.memos), func(i int) {
		source := s.x.Sources()[i]
		from, ok := donor.x.Position(source.Path)
		if !ok || donor.x.Sources()[from].Src != source.Src || affected.Sources[source.Path] || affected.Names.MentionedIn(source.Src) {
			return
		}
		s.memos[i] = donor.memos[from]
		shared[i] = true
	})
	var paths []string
	for i, source := range s.x.Sources() {
		if shared[i] {
			paths = append(paths, source.Path)
		}
	}
	return paths
}

func (s *Searcher) Warm() {
	s.framework()
	parallel.For(len(s.memos), func(i int) { s.facts(i) })
}

func (s *Searcher) facts(i int) *facts {
	m := s.memos[i]
	m.once.Do(func() { m.facts.Store(s.analyse(s.x.Sources()[i], s.analyzers, nil)) })
	return m.facts.Load()
}

func (s *Searcher) settled(f *framework, i int) *facts {
	if narrowed, ok := f.narrowed[i]; ok {
		return narrowed
	}
	return s.facts(i)
}

func (s *Searcher) inspect(source *index.Source, analyzers *sync.Pool) (*types.Arena, *analyzer.Result) {
	dst := types.NewArena()
	if len(source.Tree.Errors) > 0 {
		return dst, nil
	}
	a := analyzers.Get().(*analyzer.Analyzer)
	defer analyzers.Put(a)
	result := a.Inspect(analyzer.Input{Tree: source.Tree, Src: source.Src, Names: source.Names, Scan: source.Scan}, dst)
	return dst, &result
}

func (s *Searcher) analyse(source *index.Source, analyzers *sync.Pool, mixed mixedMethods) *facts {
	f := &facts{words: map[string]bool{}}
	if len(source.Tree.Errors) > 0 {
		f.untyped = source.Tree.Errors[0].Message
	}
	dst, result := s.inspect(source, analyzers)
	sites := collectSites(s.x.Hierarchy(), dst, source, result, surroundings{pest: s.pest(), mixed: mixed})
	lines := index.NewLines(source.Src)
	h := s.x.Hierarchy()
	users := map[string][]copyOf{}
	f.registered, f.wired = sites.registered, sites.wired
	for _, site := range sites.found {
		entry := resolved{line: lines.Line(site.offset), scope: site.scope, reference: site.reference, floor: site.floor, routed: site.routed}
		if site.inTrait {
			copies, ok := users[site.scope.Class]
			if !ok {
				copies = s.copies(h, site.scope.Class)
				users[site.scope.Class] = copies
			}
			entry.copies = copies
			if len(copies) == 0 {
				entry.reference = site.reference.forCopy(site.scope.Class, "")
			}
		}
		for _, word := range site.reference.words() {
			f.words[word] = true
			f.dynamic = f.dynamic || word == ""
		}
		f.resolved = append(f.resolved, entry)
	}
	return f
}

func (s *Searcher) copies(h *index.Hierarchy, trait string) []copyOf {
	var copies []copyOf
	for _, user := range h.TraitUsers(trait) {
		parent := ""
		if class, ok := h.Class(user); ok {
			if parentClass, ok := h.Class(class.Decl().Parent()); ok && class.Decl().Parent() != "" {
				parent = parentClass.Name()
			}
		}
		copies = append(copies, copyOf{user: user, parent: parent})
	}
	return copies
}

func (s *Searcher) wanted(request target.Request, m *matcher) []int {
	needles := m.needles()
	namesMembers := m.namesMembers()
	everywhere := m.implied()
	var wanted []int
	for i, source := range s.x.Sources() {
		if !request.Searches(source.Path) {
			continue
		}
		if f := s.memos[i].facts.Load(); f != nil {
			if f.mentions(needles, namesMembers) {
				wanted = append(wanted, i)
			}
			continue
		}
		if everywhere || mentions(s.lowered[i], needles) || namesMembers && s.dynamic[i]() {
			wanted = append(wanted, i)
		}
	}
	return wanted
}

func (s *Searcher) Uses(request target.Request) Search { return s.ChangedUses(request, nil) }

func (s *Searcher) ChangedUses(request target.Request, changed ChangedLines) Search {
	f := s.framework()
	m := newMatcher(f, request.Targets, changed)
	wanted := s.wanted(request, m)
	parallel.For(len(wanted), func(i int) { s.facts(wanted[i]) })
	needles := m.needles()
	var found []Use
	untyped := slices.Clone(f.registry.untyped)
	for _, i := range wanted {
		source, known := s.x.Sources()[i], s.settled(f, i)
		if known.untyped != "" {
			untyped = append(untyped, Untyped{Path: source.Path, Error: known.untyped})
		}
		for _, entry := range known.resolved {
			if !m.wants(entry.reference, needles) {
				continue
			}
			found = append(found, s.matched(m, source.Path, entry)...)
		}
	}
	slices.SortFunc(found, func(a, b Use) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Target, b.Target), cmp.Compare(a.Resolution, b.Resolution))
	})
	found = merged(found)
	slices.SortFunc(untyped, func(a, b Untyped) int { return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Error, b.Error)) })
	return Search{Uses: found, Analysed: len(wanted), Untyped: slices.Compact(untyped)}
}

func merged(found []Use) []Use {
	kept := found[:0]
	for _, use := range found {
		if last := len(kept) - 1; last >= 0 && kept[last].Path == use.Path && kept[last].Line == use.Line && kept[last].Target == use.Target {
			kept[last].calls = append(kept[last].calls, use.calls...)
			continue
		}
		kept = append(kept, use)
	}
	return kept
}

func (s *Searcher) matched(m *matcher, path string, entry resolved) []Use {
	if len(entry.copies) == 0 {
		return uses(m, path, entry, "")
	}
	var found []Use
	for _, c := range entry.copies {
		copied := entry
		copied.reference, copied.scope = entry.reference.forCopy(c.user, c.parent), index.ScopeOf(c.user)
		found = append(found, uses(m, path, copied, c.user)...)
	}
	return found
}

func uses(m *matcher, path string, entry resolved, using string) []Use {
	reference := entry.reference
	if call, ok := reference.(MethodUse); ok {
		reference = m.f.narrow(call)
	}
	floor := entry.floor
	if entry.routed != nil {
		entered := m.entered(*entry.routed, using)
		if entered == target.ByName && receiversUnknown(reference) {
			return nil
		}
		floor = floor.Max(entered)
	}
	matches := m.matches(reference, entry.scope)
	if len(matches) == 0 {
		return nil
	}
	var key EntryKey
	call := dispatchedCall{receivers: unknownClasses()}
	switch r := reference.(type) {
	case PropertyUse:
		key = r.Key
	case MethodUse:
		call = dispatchedCall{receivers: r.Receivers, throughThis: r.ThroughThis, state: r.State.kept(m.f)}
		if r.Held.kept(m.h) {
			call.held = &heldUse{slot: r.Held.read.slot, reference: r, scope: entry.scope, floor: floor}
		}
	}
	found := make([]Use, len(matches))
	for i, hit := range matches {
		call.resolution = hit.resolution.Max(floor)
		found[i] = Use{Path: path, Line: entry.line, Target: m.attributed(hit.target, using), Resolution: call.resolution, Key: key, calls: []dispatchedCall{call}}
	}
	return found
}

func (s *Searcher) Analysed() int {
	count := 0
	for i := range s.memos {
		if s.memos[i].facts.Load() != nil {
			count++
		}
	}
	return count
}
