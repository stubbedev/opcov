package consumers

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
	"github.com/stubbedev/opcov/internal/views"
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

func Unresolved(x *index.Index) []Untyped {
	unfollowed, untyped := x.Unfollowed(), x.ViewsUntyped()
	found := make([]Untyped, 0, len(unfollowed)+len(untyped))
	for _, u := range unfollowed {
		found = append(found, Untyped{Path: u.Path, Error: u.Error()})
	}
	for _, u := range untyped {
		found = append(found, Untyped(u))
	}
	return found
}

type Search struct {
	Uses    []Use
	Untyped []Untyped
}

type copyOf struct {
	user   string
	parent string
}

type resolved struct {
	line      uint32
	floor     target.Resolution
	scope     index.Scope
	copies    []copyOf
	reference Reference
	routed    *routes.Action
}

type facts struct {
	resolved   []resolved
	untyped    string
	registered registered
	wired      wired
	renders    viewData
}

type memo struct {
	once       sync.Once
	facts      atomic.Pointer[facts]
	stored     string
	heard      string
	untyped    string
	unstorable bool
}

const heardSeparator = "\x00"

func (f *facts) heard() string {
	var words []string
	for _, entry := range f.resolved {
		words = entry.reference.appendWords(words)
	}
	if len(words) == 0 {
		return heardSeparator
	}
	slices.Sort(words)
	return heardSeparator + strings.Join(slices.Compact(words), heardSeparator) + heardSeparator
}

type hearing []string

func hearingOf(needles map[string]bool) hearing {
	h := hearing{heardSeparator + heardSeparator}
	for needle := range needles {
		h = append(h, heardSeparator+needle+heardSeparator)
	}
	return h
}

func (h hearing) in(heard string) bool {
	return slices.ContainsFunc(h, func(pattern string) bool { return strings.Contains(heard, pattern) })
}

func (s *Searcher) unheard(f *framework, i int, h hearing) bool {
	if _, narrowed := f.narrowed[i]; narrowed {
		return false
	}
	m := s.memos[i]
	return m.heard != "" && m.facts.Load() == nil && !h.in(m.heard)
}

func (m *memo) known() bool { return m.stored != "" || m.facts.Load() != nil }

func (m *memo) analysed() bool { return m.stored == "" && m.facts.Load() != nil }

type survey struct {
	source *index.Source
	hooks  func() *hooks
	stored string
}

func newSurvey(source *index.Source) *survey {
	return &survey{
		source: source,
		hooks:  sync.OnceValue(func() *hooks { return scanHooks(source) }),
	}
}

type Searcher struct {
	x             *index.Index
	memos         []*memo
	surveys       []*survey
	hooks         []*hooks
	wirings       []*wiring
	wiringData    []string
	wired         func() []*wiring
	provided      func() []*wiring
	bindings      func() []bindings
	container     func() *container
	guards        func() guardedUsers
	attributes    func() (map[string]Classes, []Untyped)
	listed        *routes.Routes
	pest          func() *pestCases
	takers        func() *nameTakers
	framework     func() *framework
	viewData      func() viewData
	returned      func() *inferredReturns
	listened      *storedListeners
	plugins       []analyzer.Extender
	heldListeners string
	analyzers     *sync.Pool
}

func New(x *index.Index, plugins []analyzer.Extender) *Searcher {
	sources := x.Sources()
	s := &Searcher{
		x: x, memos: make([]*memo, len(sources)), surveys: make([]*survey, len(sources)),
		hooks: make([]*hooks, len(sources)), wirings: make([]*wiring, len(sources)), wiringData: make([]string, len(sources)), plugins: plugins,
		takers: sync.OnceValue(func() *nameTakers { return readNameTakers(x.Hierarchy()) }),
	}
	for i, source := range sources {
		s.reset(i, source)
	}
	s.provided = sync.OnceValue(s.scanProvided)
	s.returned = sync.OnceValue(s.inferReturns)
	s.analyzers = s.analyzersWith()
	return s
}

func (s *Searcher) analyzersWith(plugins ...analyzer.Extender) *sync.Pool {
	return s.pool(slices.Concat(s.extenders(s.returnedTypes), plugins))
}

func (s *Searcher) extenders(returned analyzer.Extender) []analyzer.Extender {
	return slices.Concat([]analyzer.Extender{s.containerTypes, s.guardTypes, keptDefaults{x: s.x}.plugin}, s.plugins, []analyzer.Extender{returned})
}

func (s *Searcher) plainAnalyzers() *sync.Pool { return s.pool(s.plugins) }

func (s *Searcher) pool(extenders []analyzer.Extender) *sync.Pool {
	return &sync.Pool{New: func() any { return s.analyzerWith(extenders) }}
}

func (s *Searcher) analyzerWith(extenders []analyzer.Extender) *analyzer.Analyzer {
	return analyzer.New(s.x.Codebase(), analyzer.Config{Extenders: extenders})
}

func (s *Searcher) reset(i int, source *index.Source) {
	s.memos[i] = &memo{}
	s.surveys[i] = newSurvey(source)
	s.wirings[i], s.wiringData[i] = nil, ""
	s.pest = sync.OnceValue(s.newPestCases)
	s.wired = sync.OnceValue(s.scanWirings)
	s.bindings = sync.OnceValue(s.readBindings)
	s.container = sync.OnceValue(s.newContainer)
	s.guards = sync.OnceValue(s.readGuards)
	s.attributes = sync.OnceValues(s.readAttributes)
	s.framework = sync.OnceValue(s.newFramework)
	s.viewData = sync.OnceValue(s.newViewData)
	s.listened, s.heldListeners = nil, ""
}

func (s *Searcher) newViewData() viewData {
	catalog, h := s.x.Views(), s.x.Hierarchy()
	rendering := s.where(func(i int) bool {
		source := s.x.Sources()[i]
		if _, template := catalog.Template(source.Path); template {
			return false
		}
		return slices.ContainsFunc(renderSites(source), func(site renderSite) bool { return site.mayApply(h) })
	})
	parallel.For(len(rendering), func(i int) { s.facts(rendering[i]) })
	renders := make([]viewData, len(rendering))
	for at, i := range rendering {
		renders[at] = s.facts(i).renders
	}
	return collectViewData(renders, catalog.Flows())
}

func (s *Searcher) where(holds func(i int) bool) []int {
	held := make([]bool, len(s.surveys))
	parallel.For(len(held), func(i int) { held[i] = holds(i) })
	var found []int
	for i, holds := range held {
		if holds {
			found = append(found, i)
		}
	}
	return found
}

func (s *Searcher) newPestCases() *pestCases {
	parallel.For(len(s.hooks), func(i int) { s.hooks[i] = s.surveys[i].hooks() })
	return newPestCases(s.x, s.hooks)
}

func (s *Searcher) newFramework() *framework {
	pest := s.pest()
	f := newFramework(s.x.Hierarchy(), s.x.Views(), s.hooks)
	f.analysedClass = s.x.AnalysedClass
	listened := s.listenersOf(f)
	f.listeners = listened.found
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
	f.configuration = s.x.Configuration()
	chosen := selecting{h: f.h, configuration: f.configuration, methods: declaredManagers(s.hooks)}
	f.configured(chosen)
	registering := s.registering()
	parallel.For(len(registering), func(i int) { s.facts(registering[i]) })
	for _, i := range registering {
		f.registry.merge(s.x.Sources()[i], s.facts(i).registered, chosen)
	}
	f.narrowed = s.narrowed(registering, f.registry.mixed, s.givenParameters(f.supply()))
	_, unread := s.attributes()
	f.registry.untyped = slices.Concat(f.registry.untyped, unread, listened.untyped, s.unnamedBindings())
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
	guards, named := s.guards, s.namesDriver(i)
	s.reset(i, s.x.Sources()[i])
	if !named && !s.mayMoveGuards(i, edited.Names) {
		s.guards = guards
	}
	touched := func(source *index.Source) bool {
		return source.Path == path || edited.Names.MentionedIn(source.Src)
	}
	s.reinferReturns(touched, edited.Names)
	parallel.For(len(s.memos), func(i int) {
		if edited.Names.MentionedIn(s.x.Sources()[i].Src) {
			s.memos[i] = &memo{}
		}
	})
	s.facts(i)
	return edited.Rebuild, nil
}

func (s *Searcher) shareSurveys(donor *Searcher) {
	for i, source := range s.x.Sources() {
		if from, ok := donor.x.Position(source.Path); ok && donor.surveys[from].source == source {
			s.surveys[i] = donor.surveys[from]
		}
	}
}

func (s *Searcher) ShareUnaffected(donor *Searcher, changed []string) []string {
	s.shareSurveys(donor)
	affected, ok := s.x.Affected(donor.x, changed, implicitMethods)
	if !ok || !s.pest().same(donor.pest()) {
		return nil
	}
	for _, class := range affected.OneSided {
		for name := range namesTaken(class) {
			affected.Names.Add(name)
		}
	}
	touched := func(source *index.Source) bool {
		sources := [2]string{}
		for i, x := range []*index.Index{s.x, donor.x} {
			held, ok := x.Source(source.Path)
			if !ok {
				return true
			}
			sources[i] = held.Src
		}
		return sources[0] != sources[1] || affected.Sources[source.Path] || affected.Names.MentionedIn(source.Src)
	}
	s.shareReturns(donor, touched, affected.Names)
	sameDeclarations := s.x.SameDeclarations(donor.x)
	shared := make([]bool, len(s.memos))
	parallel.For(len(s.memos), func(i int) {
		source := s.x.Sources()[i]
		if touched(source) {
			return
		}
		from, _ := donor.x.Position(source.Path)
		s.memos[i] = donor.memos[from]
		if sameDeclarations {
			s.wirings[i], s.wiringData[i] = donor.wirings[from], donor.wiringData[from]
		}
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
	m.once.Do(func() {
		if m.stored != "" {
			m.facts.Store(factsCodec().Thaw(m.stored))
			return
		}
		m.facts.Store(s.analyse(s.x.Sources()[i], s.analyzers, surroundings{}))
	})
	return m.facts.Load()
}

func (s *Searcher) settled(f *framework, i int) *facts {
	if narrowed, ok := f.narrowed[i]; ok {
		return narrowed
	}
	return s.facts(i)
}

func (s *Searcher) inspect(source *index.Source, analyzers *sync.Pool) (*types.Arena, *analyzer.Result) {
	a := analyzers.Get().(*analyzer.Analyzer)
	defer analyzers.Put(a)
	return inspectWith(source, a)
}

func inspectWith(source *index.Source, a *analyzer.Analyzer) (*types.Arena, *analyzer.Result) {
	dst := types.NewArena()
	if len(source.Tree().Errors) > 0 {
		return dst, nil
	}
	result := a.Inspect(analyzer.Input{Tree: source.Tree(), Src: source.Src, Names: source.Names(), Scan: source.Scan}, dst)
	return dst, &result
}

func (s *Searcher) analyse(source *index.Source, analyzers *sync.Pool, around surroundings) *facts {
	around.pest, around.takers = s.pest(), s.takers()
	template, ok := s.x.Views().Template(source.Path)
	if !ok {
		lines := index.NewLines(source.Src)
		return s.analysed(source, analyzers, around, lines.Line, nil)
	}
	h := s.x.Hierarchy()
	return s.templateFacts(source, template, s.viewData(), func(p *prepared, reparsed *index.Source) *facts {
		if class, ok := p.this(); ok {
			if k, found := h.Class(class); found {
				around.lexical = declaredFrame(k.Decl())
			}
		}
		return s.analysed(reparsed, analyzers, around, p.line, func(f *facts) { f.imply(h, p, reparsed.Tree()) })
	})
}

func (s *Searcher) templateFacts(source *index.Source, template *views.Template, data viewData, analyse func(*prepared, *index.Source) *facts) *facts {
	p := prepare(s.x.Hierarchy(), template, source.Src, data)
	return reparsedFacts(source, p.src, func(reparsed *index.Source) *facts { return analyse(p, reparsed) })
}

func reparsedFacts(source *index.Source, src string, analyse func(*index.Source) *facts) *facts {
	reparsed, err := index.Reparse(source, src)
	if err != nil {
		return &facts{untyped: err.Error()}
	}
	f := analyse(reparsed)
	if err := reparsed.Tree().Close(); err != nil {
		f.untyped = err.Error()
	}
	return f
}

func (f *facts) imply(h *index.Hierarchy, p *prepared, tree *ast.File) {
	for _, i := range p.implied(h, tree) {
		f.resolved = append(f.resolved, resolved{line: i.line, reference: i.reference, floor: target.Typed})
	}
}

func (s *Searcher) analysed(source *index.Source, analyzers *sync.Pool, around surroundings, line func(uint32) uint32, imply func(*facts)) *facts {
	f := &facts{}
	if len(source.Tree().Errors) > 0 {
		f.untyped = source.Tree().Errors[0].Message
	}
	dst, result := s.inspect(source, analyzers)
	if len(around.macros) > 0 {
		_, around.alone = s.inspect(source, s.analyzers)
	}
	sites := collectSites(s.x.Hierarchy(), dst, source, result, around)
	h := s.x.Hierarchy()
	users := map[string][]copyOf{}
	f.registered, f.wired = sites.registered, sites.wired
	f.resolved = make([]resolved, 0, len(sites.found))
	for _, site := range sites.found {
		entry := resolved{line: line(site.offset), scope: site.scope, reference: site.reference, floor: site.floor, routed: site.routed}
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
		f.resolved = append(f.resolved, entry)
	}
	if imply != nil {
		imply(f)
		return f
	}
	if result != nil {
		f.renders = renderTyping{h: h, dst: dst, typeOf: result.TypeOf}.of(renderSites(source))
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

func (s *Searcher) wanted(request target.Request) []int {
	var wanted []int
	for i, source := range s.x.Sources() {
		if request.Searches(source.Path) {
			wanted = append(wanted, i)
		}
	}
	return wanted
}

func (s *Searcher) Uses(request target.Request) Search { return s.ChangedUses(request, nil) }

func (s *Searcher) ChangedUses(request target.Request, changed ChangedLines) Search {
	f := s.framework()
	untyped := append(slices.Clone(f.registry.untyped), s.consult(request.Targets)...)
	m := newMatcher(f, request.Targets, changed)
	wanted, needles := s.wanted(request), m.needles()
	h, unheard := hearingOf(needles), make([]bool, len(wanted))
	parallel.For(len(wanted), func(at int) {
		if unheard[at] = s.unheard(f, wanted[at], h); !unheard[at] {
			s.facts(wanted[at])
		}
	})
	var found []Use
	for at, i := range wanted {
		if unheard[at] {
			if failure := s.memos[i].untyped; failure != "" {
				untyped = append(untyped, Untyped{Path: s.x.Sources()[i].Path, Error: failure})
			}
			continue
		}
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
	untyped = append(untyped, s.returned().failures()...)
	slices.SortFunc(untyped, func(a, b Untyped) int { return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Error, b.Error)) })
	return Search{Uses: found, Untyped: slices.Compact(untyped)}
}

func (s *Searcher) consult(targets []target.Target) []Untyped {
	var unread []Untyped
	for _, t := range targets {
		if t.Kind.Global() {
			continue
		}
		if err := s.x.Consult(t.Class); err != nil {
			unread = append(unread, Untyped{Path: t.Class, Error: err.Error()})
		}
	}
	return unread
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
		track := r.track()
		call = dispatchedCall{receivers: r.Receivers, throughThis: r.ThroughThis, state: track.state.kept(m.f)}
		if track.held.kept(m.h) {
			call.held = &heldUse{slot: track.held.read.slot, reference: r, scope: entry.scope, floor: floor}
		}
	}
	found := make([]Use, len(matches))
	for i, hit := range matches {
		hitting := call
		hitting.resolution = hit.resolution.Max(floor)
		if hit.triggered {
			hitting.receivers, hitting.throughThis = unknownClasses(), false
		}
		found[i] = Use{Path: path, Line: entry.line, Target: m.attributed(hit.target, using), Resolution: hitting.resolution, Key: key, calls: []dispatchedCall{hitting}}
	}
	return found
}

func (s *Searcher) Analysed() int {
	count := 0
	for i := range s.memos {
		if s.memos[i].known() {
			count++
		}
	}
	return count
}
