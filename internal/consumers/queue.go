package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/target"
)

const (
	classPendingDispatch = `Illuminate\Foundation\Bus\PendingDispatch`
	classQueueable       = `Illuminate\Bus\Queueable`
	classTelescope       = `Laravel\Telescope\TelescopeApplicationServiceProvider`
	methodMiddleware     = "middleware"
	methodTags           = "tags"
	methodScheduleJob    = "job"
)

var (
	throughCalls   = []string{"through"}
	throughHolders = []string{classPendingDispatch, classQueueable}
	uniqueLock     = hooked{requires: []string{classShouldBeUnique}, members: []string{"uniqueId", "uniqueFor", "uniqueVia"}}
	tagged         = hooked{requires: []string{classShouldQueue}, members: []string{methodTags}}
)

type made uint8

const (
	madeCalled made = iota + 1
	madeDeclaring
)

type listedClass struct{ class, method string }

type listing struct {
	holder string
	listed listedClass
}

type factory struct {
	class, method string
	made          made
}

type queued struct {
	listings  []listing
	scheduled []string
	through   []listedClass
	factories []factory
}

type queue struct {
	listings  []listing
	scheduled map[string]bool
	through   []listedClass
	factories map[memberRef]made
}

func mergeQueues(all []*hooks) queue {
	q := queue{scheduled: map[string]bool{}, factories: map[memberRef]made{}}
	for _, found := range all {
		q.listings = append(q.listings, found.queued.listings...)
		q.through = append(q.through, found.queued.through...)
		for _, class := range found.queued.scheduled {
			q.scheduled[strings.ToLower(class)] = true
		}
		for _, f := range found.queued.factories {
			q.factories[refOf(f.class, f.method)] = f.made
		}
	}
	return q
}

func queueElements(e ast.Expr) []ast.Expr {
	list, ok := ast.As[ast.Array](e)
	if !ok {
		return []ast.Expr{e}
	}
	var found []ast.Expr
	for _, item := range list.Items().All() {
		if !item.IsNil() && !item.Value().IsNil() && !item.Unpack() {
			found = append(found, item.Value())
		}
	}
	return found
}

func (s *hookScan) listedClass(e ast.Expr) (listedClass, bool) {
	for {
		call, ok := ast.As[ast.MethodCall](e)
		if !ok {
			break
		}
		e = call.Object()
	}
	switch e.Kind() {
	case ast.KindNew:
		class := ast.Narrow[ast.New](e).Class()
		if ref, ok := codex.ClassOf(class, s.src()); ok && ref.Name != "" && !codex.ClassKeyword(class, s.source.Src) {
			return listedClass{class: ref.Name}, true
		}
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		method, named := memberName(call.Name(), s.source.Src)
		ref, ok := codex.ClassOf(call.Class(), s.src())
		if named && ok && ref.Name != "" && !codex.ClassKeyword(call.Class(), s.source.Src) {
			return listedClass{class: ref.Name, method: method}, true
		}
	case ast.KindClassConstFetch:
		if classes := s.classes(e); len(classes) == 1 {
			return listedClass{class: classes[0]}, true
		}
	}
	return listedClass{}, false
}

func (s *hookScan) listedClasses(e ast.Expr) []listedClass {
	var found []listedClass
	for _, element := range queueElements(e) {
		if l, ok := s.listedClass(element); ok {
			found = append(found, l)
		}
	}
	return found
}

func (s *hookScan) queueCall(call ast.MethodCall) {
	name, ok := memberName(call.Name(), s.source.Src)
	args := call.Args().Args()
	if !ok || args.Len() == 0 {
		return
	}
	first := args.At(0).Value()
	if strings.EqualFold(name, methodScheduleJob) {
		if l, ok := s.listedClass(first); ok && l.method == "" {
			s.found.queued.scheduled = append(s.found.queued.scheduled, l.class)
		}
	}
	if listed(throughCalls, name) {
		s.found.queued.through = append(s.found.queued.through, s.listedClasses(first)...)
	}
}

func (s *hookScan) queueMethod(m ast.Method) {
	lists := strings.EqualFold(s.method, methodMiddleware)
	static := staticMethod(m)
	if s.class == "" || !lists && !static || m.Body().IsNil() {
		return
	}
	var own made
	ast.Children(m.Body().Node(), func(n ast.Node) { s.returns(n, lists, &own) })
	if static && own != 0 {
		s.found.queued.factories = append(s.found.queued.factories, factory{class: s.class, method: s.method, made: own})
	}
}

func (s *hookScan) returns(n ast.Node, lists bool, own *made) {
	switch n.Kind() {
	case ast.KindClosure, ast.KindArrowFunction, ast.KindClassDecl:
		return
	case ast.KindReturn:
		s.returned(ast.Narrow[ast.Return](n).Value(), lists, own)
	}
	ast.Children(n, func(child ast.Node) { s.returns(child, lists, own) })
}

func (s *hookScan) returned(value ast.Expr, lists bool, own *made) {
	if value.IsNil() {
		return
	}
	if created, ok := ast.As[ast.New](value); ok && codex.ClassKeyword(created.Class(), s.source.Src) {
		switch strings.ToLower(created.Class().Span().Text(s.source.Src)) {
		case token.TextStatic:
			*own = madeCalled
		case token.TextSelf:
			*own = madeDeclaring
		}
	}
	if !lists || value.Kind() != ast.KindArray {
		return
	}
	for _, l := range s.listedClasses(value) {
		s.found.queued.listings = append(s.found.queued.listings, listing{holder: s.class, listed: l})
	}
}

func (f *framework) queueHooked(hooks []hooked, class, method string) bool {
	all := append(slices.Clone(hooks), uniqueLock)
	if strings.EqualFold(method, methodTags) && f.h.Exists(classTelescope) {
		all = append(all, tagged)
	}
	return f.hooked(all, class, method)
}

func (f *framework) middlewareClasses(l listedClass) []string {
	if l.method == "" {
		return []string{l.class}
	}
	if lookup, ok := f.h.Lookup(target.Method, l.class, l.method); ok {
		member := lookup.Member()
		declared := member.DocType()
		if declared.IsNil() {
			declared = member.Native()
		}
		var found []string
		for atom := range declared.Atoms() {
			if atom.Kind() != types.KindNamed {
				continue
			}
			if atom.Late() != types.Exact {
				found = append(found, l.class)
				continue
			}
			found = append(found, atom.Class())
		}
		if len(found) > 0 {
			return found
		}
	}
	declaring, ok := f.h.Declaring(target.Method, l.class, l.method)
	if !ok {
		return nil
	}
	switch f.queue.factories[refOf(declaring, l.method)] {
	case madeCalled:
		return []string{l.class}
	case madeDeclaring:
		return []string{declaring}
	}
	return nil
}

func (f *framework) runsListed(l listedClass, r runs) bool {
	return slices.ContainsFunc(f.middlewareClasses(l), func(class string) bool { return f.h.Exists(class) && r.creates(f.h, class) })
}

func (f *framework) middleware(class, method string) []trigger {
	if !strings.EqualFold(method, methodHandle) {
		return nil
	}
	r := runs{class: class, method: methodHandle}
	var found []trigger
	for _, l := range f.queue.listings {
		if f.runsListed(l.listed, r) {
			found = append(found, f.triggers(target.Target{Kind: target.Method, Class: l.holder, Member: methodMiddleware}, nil)...)
		}
	}
	return found
}

func (f *framework) passedThrough(class, method string) []trigger {
	if !strings.EqualFold(method, methodHandle) {
		return nil
	}
	r := runs{class: class, method: methodHandle}
	if !slices.ContainsFunc(f.queue.through, func(l listedClass) bool { return f.runsListed(l, r) }) {
		return nil
	}
	return []trigger{{cause: jobCause{}, occasions: []occasion{throughPassed{class: class}}, resolution: target.Typed}}
}

type throughPassed struct{ class string }

func (t throughPassed) reached(f *framework, o occurrence) (target.Resolution, bool) {
	p, ok := o.(passes)
	if !ok || p.calling != onObject || !listed(throughCalls, p.member) || len(p.arguments) == 0 {
		return 0, false
	}
	best, found := target.Resolution(0), false
	for _, holder := range throughHolders {
		called, ok := anyIs(f.h, p.receivers, holder)
		if !ok {
			continue
		}
		_, calledUnknown := called.Unknown()
		for _, classes := range []Classes{p.arguments[0].classes, p.arguments[0].each} {
			reached, ok := anyIs(f.h, classes, t.class)
			if !ok {
				continue
			}
			if _, unknown := reached.Unknown(); unknown && calledUnknown {
				continue
			}
			if r := reached.Max(called); !found || r < best {
				best, found = r, true
			}
		}
	}
	return best, found
}

func (throughPassed) needles(*framework) []string { return slices.Clone(throughCalls) }
