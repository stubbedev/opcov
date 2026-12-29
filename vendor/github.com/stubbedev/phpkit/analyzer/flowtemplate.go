package analyzer

import (
	"strconv"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type templateSite struct {
	template      types.Type
	def           types.Type
	initial       types.Type
	solved        types.Type
	at            uint32
	merged        int32
	unconstrained bool
	solving       bool
}

type templateFact struct {
	typ      types.Type
	site     int32
	variance types.Variance
	lower    bool
}

type templateFrame struct {
	sites     []templateSite
	facts     []templateFact
	unread    unreadBody
	observing bool
}

// unreadBody is a body that is not read for template arguments yet, with what it starts
// from. Without a start it is read.
type unreadBody struct {
	start  *scope
	fn     function
	in     codex.Enclosing
	around surroundings
}

// templatesOf gives the template arguments that the uses of new objects in a body tell.
// The body is only read for them once an object lacks some.
func (a *Analyzer) templatesOf(body ast.Block, s *scope) *templateFrame {
	if a.features&FeatureUnresolvedTemplateArguments == 0 || a.quiet > 0 || body.IsNil() || !instantiates(body.Node()) {
		return nil
	}
	frame := a.spareFrame()
	frame.unread = unreadBody{start: a.clone(s), fn: a.fn, in: a.src.In, around: a.surroundings.apart()}
	return frame
}

func (a *Analyzer) spareFrame() *templateFrame {
	n := len(a.spareTemplates)
	if n == 0 {
		return &templateFrame{}
	}
	frame := a.spareTemplates[n-1]
	a.spareTemplates = a.spareTemplates[:n-1]
	return frame
}

func (a *Analyzer) leaveTemplates(frame *templateFrame) {
	if frame == nil {
		return
	}
	if start := frame.unread.start; start != nil {
		a.release(start)
	}
	*frame = templateFrame{sites: frame.sites[:0], facts: frame.facts[:0]}
	a.spareTemplates = append(a.spareTemplates, frame)
}

func instantiates(body ast.Node) bool {
	found := false
	ast.Walk(body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindNew, ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
			found = true
		}
		return !found && !isDeclaration(n)
	})
	return found
}

// readTemplates reads the body for template arguments, from its start and with what was
// around it there, as this may be asked for anywhere in the body.
func (a *Analyzer) readTemplates(frame *templateFrame) {
	unread := frame.unread
	if unread.start == nil {
		return
	}
	frame.unread = unreadBody{}
	fn, in, around, names, flowing, reread := a.fn, a.src.In, a.surroundings, a.names, a.flow, a.rereads
	a.fn, a.src.In, a.surroundings, a.names, a.flow, a.rereads = unread.fn, unread.in, unread.around, unread.start.vars.names, a.innerFlow(), rereads{}
	a.fn.exits, a.fn.yieldedFrom, a.fn.references = len(a.exits), len(a.flow.yielded), a.fn.references.unassigned()
	seen := a.observing()
	frame.observing = true
	a.walkBody(a.fn.body, unread.start)
	a.release(unread.start)
	a.solveTemplates(frame)
	frame.observing = false
	seen()
	a.fn, a.src.In, a.surroundings, a.names, a.flow, a.rereads = fn, in, around, names, flowing, reread
}

func (a *Analyzer) observingTemplates() bool { return a.templates != nil && a.templates.observing }

func (f *templateFrame) siteOf(at ast.Span, template types.Type) int {
	for i := range f.sites {
		if site := &f.sites[i]; site.at == at.End && sameTemplate(site.template, template) {
			return i
		}
	}
	return -1
}

func (f *templateFrame) add(at ast.Span, template, def types.Type) int {
	if i := f.siteOf(at, template); i >= 0 {
		if f.sites[i].def.IsNil() {
			f.sites[i].def = def
		}
		return i
	}
	f.sites = append(f.sites, templateSite{at: at.End, template: template, def: def, merged: int32(len(f.sites))})
	return len(f.sites) - 1
}

func isMarker(t types.Type) bool {
	if t.Kind() != types.KindTemplate {
		return false
	}
	owner := t.Owner()
	return owner != token.TextNone && token.IsDigit(owner[0])
}

func markedSite(marker types.Type) int32 {
	i, err := strconv.ParseInt(marker.Owner(), 10, 32)
	if err != nil {
		panic(err)
	}
	return int32(i)
}

func containsMarker(t types.Type) bool {
	if t.IsNil() || !types.HasTemplate(t) {
		return false
	}
	found := false
	t.Walk(func(atom types.Type) bool {
		found = found || isMarker(atom)
		return !found && !isTemplate(atom)
	})
	return found
}

func (a *Analyzer) marker(i int, initial types.Type) types.Type {
	site := &a.templates.sites[i]
	delegate := a.unmarked(initial)
	if delegate.IsNil() {
		delegate = a.unconstrainedSite(site, a.unmarked)
	}
	return a.arena.Template(site.template.Name(), strconv.Itoa(i), delegate)
}

func (a *Analyzer) unconstrainedSite(site *templateSite, resolve func(types.Type) types.Type) types.Type {
	switch {
	case !site.def.IsNil():
		return a.arena.Import(site.def)
	case !isUnknown(site.template.Bound()):
		return resolve(a.resolvedBound(site.template.Bound(), nil))
	}
	return a.arena.ExplicitMixed()
}

func (a *Analyzer) unmarked(t types.Type) types.Type {
	if !containsMarker(t) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if isMarker(atom) {
			return atom.Bound(), true
		}
		return types.Type{}, false
	})
}

func (a *Analyzer) unwrapped(t types.Type) types.Type {
	if !a.observingTemplates() || !containsMarker(t) {
		return t
	}
	return a.unwrappedBy(t, func(marker types.Type) types.Type {
		if initial := a.templates.sites[markedSite(marker)].initial; containsMarker(initial) {
			return a.unwrappedBy(initial, types.Type.Bound)
		}
		return marker.Bound()
	})
}

func (a *Analyzer) unwrappedBy(t types.Type, read func(marker types.Type) types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if isMarker(atom) {
			return read(atom), true
		}
		return atom, atom.Kind() == types.KindNamed || atom.Kind() == types.KindCallable
	})
}

func (a *Analyzer) templateArgument(at ast.Span, template, def, inferred, fallback types.Type, covariant bool) types.Type {
	frame := a.templates
	switch {
	case frame == nil || isMarker(inferred):
		return fallback
	case covariant && !inferred.IsNil() && inferred.Kind() != types.KindNever:
		return inferred
	case !frame.observing:
		a.readTemplates(frame)
		i := frame.siteOf(at, template)
		if i < 0 || frame.sites[i].initial.IsNil() && !inferred.IsNil() {
			return fallback
		}
		return frame.sites[i].solved
	}
	i := frame.add(at, template, def)
	site := &frame.sites[i]
	switch {
	case inferred.IsNil():
	case site.initial.IsNil():
		site.initial = inferred
	default:
		site.initial = a.arena.Union(site.initial, inferred)
	}
	return a.marker(i, inferred)
}

func (a *Analyzer) markReturn(c callee, returns types.Type, binds []bound, at ast.Span) []bound {
	if a.templates == nil || returns.IsNil() || !types.HasTemplate(returns) {
		return binds
	}
	inferred := len(binds)
	returns.Walk(func(atom types.Type) bool {
		if !isTemplate(atom) {
			return true
		}
		if !isStandIn(atom) && c.owns(atom) && !a.receiverBinds(c, atom) && indexBound(binds, atom) < 0 {
			binds = append(binds, bound{template: atom, raw: a.bind(atom, binds[:inferred], c)})
		}
		return false
	})
	for i := range binds {
		b := &binds[i]
		raw := b.raw
		if i >= inferred {
			raw = types.Type{}
			b.value = b.raw
		}
		if b.absorbed() || isStandIn(b.template) || !types.HasTemplateNamed(returns, b.template) {
			continue
		}
		b.value = a.templateArgument(at, b.template, c.defaultOf(b.template), raw, b.value, a.occursOnly(returns, b.template, types.Covariant, types.Covariant))
	}
	return binds
}

func (a *Analyzer) observeCall(c callee, matched []pairing, at ast.Span) {
	if !a.observingTemplates() {
		return
	}
	marked := false
	for _, m := range matched {
		marked = marked || containsMarker(m.arg.typ)
	}
	if !marked && !containsMarker(c.receiver) {
		return
	}
	for _, m := range matched {
		param := a.arena.Map(m.param.typ, func(atom types.Type) (types.Type, bool) {
			if !isTemplate(atom) {
				return types.Type{}, false
			}
			if v, ok := a.classArg(c, atom); ok {
				return v, true
			}
			if !marked || !c.owns(atom) {
				return atom, true
			}
			return a.marker(a.templates.add(at, atom, c.defaultOf(atom)), types.Type{}), true
		})
		a.observeArgument(param, m.arg.typ, at)
	}
}

func (a *Analyzer) observeOffsetWrite(container, key, value types.Type) {
	if !a.observingTemplates() || !containsMarker(container) && !containsMarker(value) {
		return
	}
	for atom := range container.Atoms() {
		if atom.Kind() != types.KindNamed {
			continue
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			continue
		}
		look, ok := k.Method(methodOffsetSet)
		if !ok {
			continue
		}
		c := callee{receiver: atom, class: k}
		written, i := [...]types.Type{key, value}, 0
		for p := range look.Member().Params() {
			if i < len(written) && !written[i].IsNil() {
				a.observeArgument(a.bind(p.Type(), nil, c), written[i], ast.Span{})
			}
			i++
		}
	}
}

func (a *Analyzer) observeArgument(param, arg types.Type, call ast.Span) {
	a.observeSend(param, arg, &call)
	a.observeLower(param, arg)
}

func (a *Analyzer) sentTo(declared, actual types.Type) {
	if a.observingTemplates() {
		a.observeSend(declared, actual, nil)
	}
	if !declared.IsNil() && a.observesClosures() {
		a.sendClosures(declared, actual)
	}
}

func (a *Analyzer) observeSend(declared, actual types.Type, call *ast.Span) {
	if declared.IsNil() || !containsMarker(actual) {
		return
	}
	if declared.Kind() == types.KindMixed {
		if call != nil {
			a.unconstrain(actual)
		}
		return
	}
	for i := range actual.NumAtoms() {
		given := actual.Atom(i)
		if isTemplate(given) || !containsMarker(given) {
			continue
		}
		for j := range declared.NumAtoms() {
			a.observeSendAtom(declared.Atom(j), given, call)
		}
	}
}

func (a *Analyzer) unconstrain(t types.Type) {
	t.Walk(func(atom types.Type) bool {
		if !isMarker(atom) {
			return !isTemplate(atom)
		}
		site := &a.templates.sites[markedSite(atom)]
		if !site.unconstrained {
			site.unconstrained = true
			if containsMarker(site.initial) {
				a.unconstrain(site.initial)
			}
		}
		return false
	})
}

func (a *Analyzer) observeSendAtom(declared, given types.Type, call *ast.Span) {
	switch {
	case isTemplate(declared):
	case given.Kind() == types.KindNamed:
		if declared.Kind() != types.KindNamed || declared.Len() == 0 {
			return
		}
		lifted, ok := a.cb.Lift(a.arena, given, declared.Class())
		if !ok {
			return
		}
		for i := range min(declared.Len(), lifted.Len()) {
			want, variance := declared.At(i), a.cb.Variance(declared.Class(), i)
			if projected, inner, ok := want.Projection(); ok {
				want, variance = inner, projected
			}
			a.observeArgumentSend(want, lifted.At(i), variance, call)
		}
	case a.iterable(given) && a.iterable(declared):
		wantKey, want := a.keyValue(declared)
		key, value := a.keyValue(given)
		a.observeSend(wantKey, key, call)
		a.observeSend(want, value, call)
	}
}

func (a *Analyzer) observeArgumentSend(declared, given types.Type, variance types.Variance, call *ast.Span) {
	if declared.IsNil() || given.IsNil() {
		return
	}
	if isMarker(given) {
		a.observeMarkerSend(declared, markedSite(given), variance, call)
		return
	}
	if !given.IsUnion() {
		a.observeSend(declared, given, call)
		return
	}
	for i := range given.NumAtoms() {
		member := given.Atom(i)
		switch {
		case !isMarker(member):
			a.observeSend(declared, member, call)
		case variance == types.Invariant || variance == types.Covariant:
			a.observeMarkerSend(declared, markedSite(member), types.Covariant, call)
		}
	}
}

func (a *Analyzer) observeMarkerSend(declared types.Type, i int32, variance types.Variance, call *ast.Span) {
	site := &a.templates.sites[i]
	initial := site.initial
	if declared.Kind() == types.KindMixed {
		site.unconstrained = true
		return
	}
	if call != nil && a.awaitsCall(declared, *call) {
		site.unconstrained = true
		if initial.IsNil() || initial.Kind() == types.KindNever {
			if fixed := a.unmarked(declared); fixed.Kind() != types.KindMixed && !types.HasTemplate(fixed) {
				a.observeFact(templateFact{site: i, typ: fixed, variance: variance})
			}
		}
	}
	if hasPlainTemplate(declared) {
		return
	}
	if fact := (templateFact{site: i, typ: declared, variance: variance}); !a.observeFact(fact) {
		return
	}
	if containsMarker(initial) {
		a.observeArgumentSend(declared, initial, variance, call)
	}
}

func (a *Analyzer) observeFact(fact templateFact) bool {
	for _, known := range a.templates.facts {
		if known.site == fact.site && known.lower == fact.lower && known.variance == fact.variance && types.Equal(known.typ, fact.typ) {
			return false
		}
	}
	a.templates.facts = append(a.templates.facts, fact)
	return true
}

func (a *Analyzer) awaitsCall(declared types.Type, call ast.Span) bool {
	found := false
	declared.Walk(func(atom types.Type) bool {
		found = found || isMarker(atom) && a.templates.sites[markedSite(atom)].at == call.End
		return !found && !isTemplate(atom)
	})
	return found
}

func hasPlainTemplate(t types.Type) bool {
	found := false
	t.Walk(func(atom types.Type) bool {
		found = found || atom.Kind() == types.KindConditional || isTemplate(atom) && !isMarker(atom)
		return !found && !isTemplate(atom)
	})
	return found
}

func (a *Analyzer) observeLower(param, given types.Type) {
	if given.IsNil() || !containsMarker(param) {
		return
	}
	switch {
	case isMarker(param):
		a.observeFact(templateFact{site: markedSite(param), typ: given, lower: true})
	case isMarker(given):
		a.observeLower(param, given.Bound())
	case param.IsUnion():
		for i := range given.NumAtoms() {
			a.observeLowerUnion(param, given.Atom(i))
		}
	default:
		for i := range given.NumAtoms() {
			a.observeLowerAtom(param, given.Atom(i))
		}
	}
}

func (a *Analyzer) observeLowerUnion(param, given types.Type) {
	taken := false
	for i := range param.NumAtoms() {
		member := param.Atom(i)
		switch {
		case isMarker(member):
		case !containsMarker(member):
			taken = taken || a.check.Contains(member, given)
		default:
			before := len(a.templates.facts)
			a.observeLower(member, given)
			taken = taken || len(a.templates.facts) > before || a.sharesShape(member, given)
		}
	}
	if taken {
		return
	}
	for i := range param.NumAtoms() {
		if member := param.Atom(i); isMarker(member) {
			a.observeLower(member, given)
		}
	}
}

func (a *Analyzer) sharesShape(member, given types.Type) bool {
	if member.Kind() != types.KindNamed {
		return a.iterable(member) && isArray(given)
	}
	if given.Kind() != types.KindNamed {
		return false
	}
	_, ok := a.cb.Lift(a.arena, given, member.Class())
	return ok
}

func (a *Analyzer) observeLowerAtom(param, given types.Type) {
	switch {
	case isTemplate(param) || param.Kind() == types.KindCallable:
	case param.Kind() == types.KindNamed:
		lifted, ok := a.cb.Lift(a.arena, given, param.Class())
		if given.Kind() != types.KindNamed || !ok {
			return
		}
		for i := range min(param.Len(), lifted.Len()) {
			want, variance := param.At(i), a.cb.Variance(param.Class(), i)
			if projected, inner, ok := want.Projection(); ok {
				want, variance = inner, projected
			}
			if !isMarker(want) || variance == types.Covariant {
				a.observeLower(want, lifted.At(i))
				continue
			}
			if variance == types.Contravariant {
				variance = types.Covariant
			}
			a.observeFact(templateFact{site: markedSite(want), typ: lifted.At(i), variance: variance})
		}
	case a.iterable(param) && a.iterable(given):
		wantKey, want := a.keyValue(param)
		key, value := a.keyValue(given)
		a.observeLower(wantKey, key)
		a.observeLower(want, value)
	}
}

func (f *templateFrame) representative(i int32) int32 {
	for f.sites[i].merged != i {
		i = f.sites[i].merged
	}
	return i
}

func (a *Analyzer) solveTemplates(f *templateFrame) {
	for _, fact := range f.facts {
		if fact.lower || fact.variance != types.Invariant || !isMarker(fact.typ) {
			continue
		}
		left, right := f.representative(fact.site), f.representative(markedSite(fact.typ))
		if left != right {
			f.sites[right].merged = left
		}
	}
	for i := range f.sites {
		root := f.representative(int32(i))
		if root == int32(i) {
			continue
		}
		site, target := &f.sites[i], &f.sites[root]
		target.unconstrained = target.unconstrained || site.unconstrained
		switch {
		case target.initial.IsNil():
			target.initial = site.initial
		case !site.initial.IsNil():
			target.initial = a.arena.Union(target.initial, site.initial)
		}
	}
	for i := range f.sites {
		f.sites[i].solved = a.solveSite(f, int32(i))
	}
}

func (a *Analyzer) solveSite(f *templateFrame, i int32) types.Type {
	i = f.representative(i)
	site := &f.sites[i]
	switch {
	case !site.solved.IsNil():
		return site.solved
	case site.solving:
		if initial := a.unmarked(site.initial); !initial.IsNil() {
			return initial
		}
		return a.unconstrainedSite(site, a.unmarked)
	}
	site.solving = true
	solved := a.solution(f, i)
	site.solving, site.solved = false, solved
	return solved
}

func (a *Analyzer) solvedMarkers(f *templateFrame, t types.Type) types.Type {
	if !containsMarker(t) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if isMarker(atom) {
			return a.solveSite(f, markedSite(atom)), true
		}
		return types.Type{}, false
	})
}

func (a *Analyzer) solution(f *templateFrame, i int32) types.Type {
	site := &f.sites[i]
	initial := a.solvedMarkers(f, a.withoutSelf(f, site.initial, i))
	open := initial.IsNil() || initial.Kind() == types.KindNever
	var lower, upper, linked types.Type
	for _, fact := range f.facts {
		if f.representative(fact.site) != i || !fact.lower {
			continue
		}
		if given := a.fitting(site.template, a.solvedMarkers(f, a.withoutSelf(f, fact.typ, i)), nil); !given.IsNil() {
			lower = a.joined(lower, given)
		}
	}
	if open || !a.covariantTemplate(site.template) {
		for _, fact := range f.facts {
			if fact.lower || f.representative(fact.site) != i {
				continue
			}
			marker := isMarker(fact.typ)
			if marker && f.representative(markedSite(fact.typ)) == i {
				continue
			}
			switch {
			case fact.variance == types.Covariant && !open:
			case fact.variance == types.Covariant && marker:
				if linked.IsNil() {
					linked = fact.typ
				}
			case fact.variance == types.Covariant:
				upper = a.met(upper, a.solvedMarkers(f, fact.typ))
			case fact.variance == types.Contravariant:
				lower = a.joined(lower, a.solvedMarkers(f, fact.typ))
			case fact.variance == types.Invariant:
				if sent := a.solvedMarkers(f, fact.typ); open || a.check.Contains(sent, initial) {
					return sent
				}
			}
		}
		switch {
		case !lower.IsNil():
		case !upper.IsNil():
			return upper
		case !linked.IsNil():
			return a.solvedMarkers(f, linked)
		}
	}
	switch {
	case !open:
		return a.joined(lower, initial)
	case !lower.IsNil():
		return lower
	case !initial.IsNil() && !site.unconstrained:
		return initial
	}
	return a.unconstrainedSite(site, func(t types.Type) types.Type { return a.solvedMarkers(f, t) })
}

func (a *Analyzer) withoutSelf(f *templateFrame, t types.Type, i int32) types.Type {
	if !containsMarker(t) {
		return t
	}
	return a.filter(t, func(atom types.Type) bool {
		return !isMarker(atom) || f.representative(markedSite(atom)) != i
	})
}

func (a *Analyzer) joined(x, y types.Type) types.Type {
	if x.IsNil() {
		return y
	}
	return a.arena.Union(x, y)
}

func (a *Analyzer) templateAtom(t codex.Template, owner string) types.Type {
	return a.arena.Template(t.Name(), owner, a.arena.Import(t.Bound()))
}
