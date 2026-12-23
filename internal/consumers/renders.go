package consumers

import (
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/views"
)

const (
	classViewFacade   = `Illuminate\Support\Facades\View`
	classRouteFacade  = `Illuminate\Support\Facades\Route`
	classContent      = `Illuminate\Mail\Mailables\Content`
	classMailMessage  = `Illuminate\Notifications\Messages\MailMessage`
	classTraversable  = "Traversable"
	functionView      = "view"
	functionResponse  = "response"
	methodView        = "view"
	methodWith        = "with"
	parameterView     = "view"
	parameterKey      = "key"
	viewPathSeparator = "/"
	viewNameSeparator = "."
	flowRounds        = 16
)

var (
	mailed        = []string{"view", "markdown", "text"}
	mailers       = []string{classMailable, classMailMessage}
	renderNeedles = []string{"view(", "view::make(", "content(", "markdown(", "text("}
	contentViews  = []string{"view", "html", "text", "markdown"}
	contentWith   = "with"
)

type viewTypes struct {
	classes map[string]bool
	unknown bool
}

func typesOf(declared string, ok bool) viewTypes {
	if !ok {
		return viewTypes{unknown: true}
	}
	return viewTypes{classes: map[string]bool{declared: true}}
}

func (t viewTypes) joined(other viewTypes) viewTypes {
	if t.unknown || other.unknown {
		return viewTypes{unknown: true}
	}
	classes := maps.Clone(t.classes)
	if classes == nil {
		classes = map[string]bool{}
	}
	maps.Copy(classes, other.classes)
	return viewTypes{classes: classes}
}

func (t viewTypes) equal(other viewTypes) bool {
	return t.unknown == other.unknown && maps.Equal(t.classes, other.classes)
}

type typing struct{ value, items viewTypes }

var unknownTyping = typing{value: viewTypes{unknown: true}, items: viewTypes{unknown: true}}

type viewVariables map[string]typing

func (into viewVariables) merge(from viewVariables) bool {
	changed := false
	for variable, t := range from {
		known, ok := into[variable]
		if !ok {
			into[variable] = t
			changed = true
			continue
		}
		joined := typing{value: known.value.joined(t.value), items: known.items.joined(t.items)}
		if !joined.value.equal(known.value) || !joined.items.equal(known.items) {
			into[variable] = joined
			changed = true
		}
	}
	return changed
}

type viewData map[string]viewVariables

func (d viewData) typings(names []string) viewVariables {
	merged := viewVariables{}
	for _, name := range names {
		merged.merge(d[name])
	}
	return merged
}

func (d viewData) declared(names []string) []views.Declared {
	typings := d.typings(names)
	var declared []views.Declared
	for _, variable := range slices.Sorted(maps.Keys(typings)) {
		value := typings[variable].value
		if value.unknown {
			continue
		}
		declared = append(declared, views.Declared{Type: strings.Join(slices.Sorted(maps.Keys(value.classes)), "|"), Variable: variable})
	}
	return declared
}

func (d viewData) entry(name string) viewVariables {
	if d[name] == nil {
		d[name] = viewVariables{}
	}
	return d[name]
}

func givenTyping(g views.Given, source viewVariables) typing {
	switch {
	case !g.Passed.Known:
		return unknownTyping
	case g.Passed.Items:
		t, ok := source[g.Passed.Variable]
		if !ok {
			return unknownTyping
		}
		return typing{value: t.items, items: viewTypes{unknown: true}}
	}
	t, ok := source[g.Passed.Variable]
	if !ok {
		return unknownTyping
	}
	return t
}

func (d viewData) flow(flows []views.Flow) {
	for range flowRounds {
		changed := false
		for _, f := range flows {
			source := d.typings(f.From)
			passed := viewVariables{}
			if f.Inherits {
				passed.merge(source)
			}
			for _, g := range f.Passed {
				passed.merge(viewVariables{g.Key: givenTyping(g, source)})
			}
			for _, name := range f.To {
				changed = d.entry(name).merge(passed) || changed
			}
		}
		if !changed {
			return
		}
	}
}

func collectViewData(renders []viewData, flows []views.Flow) viewData {
	data := viewData{}
	for _, rendered := range renders {
		for view, variables := range rendered {
			data.entry(view).merge(variables)
		}
	}
	data.flow(flows)
	return data
}

func rendersNeeded(lowered string, needles map[string]bool) bool {
	return needles[strings.ToLower(methodMake)] && rendersViews(lowered)
}

func rendersViews(lowered string) bool {
	return slices.ContainsFunc(renderNeedles, func(needle string) bool { return strings.Contains(lowered, needle) })
}

type requirement uint8

const (
	always requirement = iota
	mailingOwner
	mailingReceiver
)

type renderSite struct {
	views       []string
	key         string
	keyed       bool
	data        ast.Expr
	owner       string
	requirement requirement
	receiver    ast.Expr
	properties  bool
}

type rendering struct {
	views       []string
	data        ast.Expr
	requirement requirement
	receiver    ast.Expr
	properties  bool
}

type renderWalker struct {
	scripts.Reader
	scanned map[uint32]string
	classes []string
	found   []renderSite
}

func (w *renderWalker) argument(list ast.ArgList, position int, name string) ast.Expr {
	e, _ := w.Argument(list, position, name)
	return e
}

func (w *renderWalker) viewName(e ast.Expr) []string {
	if e.IsNil() {
		return nil
	}
	name, ok := w.StringLiteral(e)
	if !ok {
		return nil
	}
	return []string{strings.ReplaceAll(name, viewPathSeparator, viewNameSeparator)}
}

func (w *renderWalker) calls(call ast.Call, function string) bool {
	name, ok := w.FunctionName(call.Callee())
	return ok && name == function
}

func (w *renderWalker) rendered(e ast.Expr) (rendering, bool) {
	switch e.Kind() {
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		if !w.calls(call, functionView) {
			return rendering{}, false
		}
		return rendering{views: w.viewName(w.argument(call.Args(), 0, parameterView)), data: w.argument(call.Args(), 1, parameterData)}, true
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		method, ok := w.Identifier(call.Name())
		class, named := w.NamedClass(call.Class())
		if !ok || !named {
			return rendering{}, false
		}
		switch {
		case strings.EqualFold(class, classViewFacade) && strings.EqualFold(method, methodMake):
			return rendering{views: w.viewName(w.argument(call.Args(), 0, parameterView)), data: w.argument(call.Args(), 1, parameterData)}, true
		case strings.EqualFold(class, classRouteFacade) && strings.EqualFold(method, methodView):
			return rendering{views: w.viewName(w.argument(call.Args(), 1, parameterView)), data: w.argument(call.Args(), 2, parameterData)}, true
		}
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		method, ok := w.Identifier(call.Name())
		if !ok {
			return rendering{}, false
		}
		r := rendering{views: w.viewName(w.argument(call.Args(), 0, parameterView)), data: w.argument(call.Args(), 1, parameterData)}
		object := call.Object()
		if response, isCall := ast.As[ast.Call](object); isCall && w.calls(response, functionResponse) && strings.EqualFold(method, methodView) {
			return r, true
		}
		if !listed(mailed, method) {
			return rendering{}, false
		}
		if w.IsThis(object) {
			r.requirement, r.properties = mailingOwner, true
			return r, true
		}
		r.requirement, r.receiver = mailingReceiver, object
		return r, true
	case ast.KindNew:
		created := ast.Narrow[ast.New](e)
		class, ok := w.NamedClass(created.Class())
		if !ok || !strings.EqualFold(class, classContent) || created.Args().IsNil() {
			return rendering{}, false
		}
		r := rendering{data: w.argument(created.Args(), len(contentViews), contentWith), properties: true}
		for position, name := range contentViews {
			r.views = append(r.views, w.viewName(w.argument(created.Args(), position, name))...)
		}
		return r, true
	}
	return rendering{}, false
}

func (w *renderWalker) chained(e ast.Expr) ([]string, bool) {
	if r, ok := w.rendered(e); ok {
		return r.views, true
	}
	call, ok := ast.As[ast.MethodCall](e)
	if !ok {
		return nil, false
	}
	return w.chained(call.Object())
}

func (w *renderWalker) owner() string {
	if len(w.classes) == 0 {
		return ""
	}
	return w.classes[len(w.classes)-1]
}

func (w *renderWalker) record(e ast.Expr) {
	r, ok := w.rendered(e)
	if !ok || len(r.views) == 0 || r.data.IsNil() && !r.properties {
		return
	}
	w.found = append(w.found, renderSite{views: r.views, data: r.data, owner: w.owner(), requirement: r.requirement, receiver: r.receiver, properties: r.properties})
}

func (w *renderWalker) with(call ast.MethodCall) {
	views, ok := w.chained(call.Object())
	if !ok || len(views) == 0 {
		return
	}
	first, ok := w.Argument(call.Args(), 0, parameterKey)
	if !ok {
		return
	}
	value, entry := w.Argument(call.Args(), 1, parameterValue)
	if !entry {
		w.found = append(w.found, renderSite{views: views, data: first})
		return
	}
	key, ok := w.ClassOrString(first)
	if !ok {
		return
	}
	w.found = append(w.found, renderSite{views: views, key: key, keyed: true, data: value})
}

func (w *renderWalker) walk(root ast.Node) {
	ast.Walk(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClassDecl:
			class := ""
			if declared, ok := w.scanned[n.Span().Start]; ok && !ast.Narrow[ast.ClassDecl](n).Name().IsNil() {
				class = declared
			}
			w.classes = append(w.classes, class)
			ast.Children(n, w.walk)
			w.classes = w.classes[:len(w.classes)-1]
			return false
		case ast.KindCall:
			w.record(ast.Narrow[ast.Call](n).Expr())
		case ast.KindStaticCall:
			w.record(ast.Narrow[ast.StaticCall](n).Expr())
		case ast.KindNew:
			w.record(ast.Narrow[ast.New](n).Expr())
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			if method, ok := w.Identifier(call.Name()); ok && strings.EqualFold(method, methodWith) {
				w.with(call)
			} else {
				w.record(call.Expr())
			}
		}
		return true
	})
}

func mailing(h *index.Hierarchy, class string) bool {
	return slices.ContainsFunc(mailers, func(mailer string) bool { return h.Exists(class) && h.Exists(mailer) && h.Is(class, mailer) })
}

type renderTyping struct {
	h      *index.Hierarchy
	dst    *types.Arena
	typeOf func(ast.NodeID) types.Type
}

func (site renderSite) mayApply(h *index.Hierarchy) bool {
	return site.requirement != mailingOwner || site.owner != "" && mailing(h, site.owner)
}

func (r renderTyping) applies(site renderSite) bool {
	if site.requirement != mailingReceiver {
		return site.mayApply(r.h)
	}
	t := r.typeOf(site.receiver.ID())
	if t.IsNil() {
		return false
	}
	for atom := range t.Atoms() {
		if atom.Kind() == types.KindNamed && mailing(r.h, atom.Class()) {
			return true
		}
	}
	return false
}

func typingOf(h *index.Hierarchy, t types.Type) typing {
	declared, ok := docblockType(t)
	return typing{value: typesOf(declared, ok), items: itemsOf(h, t)}
}

func itemsOf(h *index.Hierarchy, t types.Type) viewTypes {
	if t.IsNil() {
		return viewTypes{unknown: true}
	}
	var elements []types.Type
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case types.KindList, types.KindArray, types.KindShape:
			elements = append(elements, arrayItemValues(atom)...)
		case types.KindNamed:
			class := atom.Class()
			if !h.Exists(class) || !h.Is(class, classTraversable) || atom.Len() == 0 {
				return viewTypes{unknown: true}
			}
			elements = append(elements, atom.At(atom.Len()-1))
		case types.KindNull:
		default:
			return viewTypes{unknown: true}
		}
	}
	if len(elements) == 0 {
		return viewTypes{unknown: true}
	}
	found := viewTypes{classes: map[string]bool{}}
	for _, element := range elements {
		found = found.joined(typesOf(docblockType(element)))
	}
	return found
}

func arrayItemValues(t types.Type) []types.Type {
	var values []types.Type
	for _, value := range arrayItems(t) {
		values = append(values, value)
	}
	return values
}

func ownerProperties(h *index.Hierarchy, dst *types.Arena, owner string) viewVariables {
	found := viewVariables{}
	if !mailing(h, owner) {
		return found
	}
	for _, p := range publicProperties(h, dst, owner) {
		if listed(mailers, p.declaring) {
			continue
		}
		found[p.name] = typingOf(h, p.typ)
	}
	return found
}

func (r renderTyping) of(sites []renderSite) viewData {
	if len(sites) == 0 {
		return nil
	}
	found := viewData{}
	for _, site := range sites {
		if !r.applies(site) {
			continue
		}
		variables := viewVariables{}
		if site.owner != "" && site.properties {
			variables = ownerProperties(r.h, r.dst, site.owner)
		}
		switch {
		case site.data.IsNil():
		case site.keyed:
			variables.merge(viewVariables{site.key: typingOf(r.h, r.typeOf(site.data.ID()))})
		default:
			t := r.typeOf(site.data.ID())
			if t.IsNil() {
				break
			}
			for atom := range t.Atoms() {
				for key, value := range shapeItems(atom) {
					if name, ok := key.StringValue(); ok && key.Kind() == types.KindStringLit {
						variables.merge(viewVariables{name: typingOf(r.h, value)})
					}
				}
			}
		}
		for _, view := range site.views {
			found.entry(view).merge(variables)
		}
	}
	return found
}

func renderSites(source *index.Source) []renderSite {
	if !rendersViews(source.Lowered()) {
		return nil
	}
	w := &renderWalker{Reader: scripts.NewReader(source.Src, source.Names), scanned: map[uint32]string{}}
	for class := range source.Scan.Classes() {
		w.scanned[class.Span().Start] = class.Name()
	}
	w.walk(source.Tree.Program().Node())
	return w.found
}
