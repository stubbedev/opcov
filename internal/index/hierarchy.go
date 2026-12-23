package index

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/laravel"
	application "github.com/stubbedev/phpkit/plugins/laravel"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/target"
)

const (
	EloquentModel      = `Illuminate\Database\Eloquent\Model`
	EloquentBuilder    = `Illuminate\Database\Eloquent\Builder`
	EloquentCollection = `Illuminate\Database\Eloquent\Collection`
	EloquentRelation   = `Illuminate\Database\Eloquent\Relations\Relation`
	ClassFacade        = `Illuminate\Support\Facades\Facade`

	realTimeFacades = `Facades\`
)

type ScopeKind uint8

const (
	Outside ScopeKind = iota
	InClass
	Derived
	Unbound
)

type Scope struct {
	Kind  ScopeKind
	Class string
}

func ScopeOf(class string) Scope {
	if class == "" {
		return Scope{Kind: Outside}
	}
	return Scope{Kind: InClass, Class: class}
}

type AudienceKind uint8

const (
	Everyone AudienceKind = iota
	Family
	Own
)

type Audience struct {
	Kind    AudienceKind
	Classes []string
}

type Hierarchy struct {
	cb          *codex.Codebase
	app         *application.App
	bodies      modelBodies
	classes     []string
	declaredIn  map[string]string
	owned       map[string]bool
	descendants func() map[string][]string
	apart       sync.Map
	consults    atomic.Bool

	lendingMethods        func() map[string]bool
	builtinLendingMethods func() map[string]bool
}

func newHierarchy(cb *codex.Codebase, files []scanned, app *application.App) *Hierarchy {
	h := &Hierarchy{cb: cb, app: app, bodies: mergedModelBodies(files), declaredIn: map[string]string{}, owned: map[string]bool{}}
	for _, f := range files {
		h.owned[f.source.Abs] = f.reach == everything
		for class := range f.source.Scan.Classes() {
			h.classes = append(h.classes, class.Name())
			if f.reach == everything {
				h.declaredIn[strings.ToLower(class.Name())] = f.source.Path
			}
		}
	}
	slices.Sort(h.classes)
	h.classes = slices.Compact(h.classes)
	h.descendants = sync.OnceValue(h.readDescendants)
	h.lendingMethods = sync.OnceValue(func() map[string]bool { return h.readLendingMethods(h.classes) })
	h.builtinLendingMethods = sync.OnceValue(func() map[string]bool { return h.readLendingMethods(builtinClasses()) })
	return h
}

func (h *Hierarchy) Codebase() *codex.Codebase { return h.cb }

func (h *Hierarchy) Class(name string) (codex.Class, bool) {
	if k, ok := h.cb.Class(name); ok {
		return k, true
	}
	if apart, ok := h.consulted(name); ok {
		return apart.Class(name)
	}
	return codex.Class{}, false
}

func (h *Hierarchy) consulted(class string) (*codex.Codebase, bool) {
	if !h.consults.Load() {
		return nil, false
	}
	apart, ok := h.apart.Load(strings.ToLower(strings.TrimLeft(class, token.TextNamespaceSeparator)))
	if !ok {
		return nil, false
	}
	return apart.(*codex.Codebase), true
}

func (h *Hierarchy) consult(apart *codex.Codebase, unscanned []string) {
	for _, name := range unscanned {
		if _, scanned := h.cb.Class(name); !scanned {
			h.apart.LoadOrStore(strings.ToLower(name), apart)
		}
	}
	h.consults.Store(true)
}

func (h *Hierarchy) declaring(class string) *codex.Codebase {
	if apart, ok := h.consulted(class); ok {
		return apart
	}
	return h.cb
}

func (h *Hierarchy) Classes() []string { return h.classes }

func (h *Hierarchy) Declares(class string) bool {
	_, declared := h.declaredIn[strings.ToLower(h.Canonical(class))]
	return declared
}

func (h *Hierarchy) Owns(m codex.Member) bool { return h.owned[m.File().Path()] }

func (h *Hierarchy) Canonical(class string) string {
	trimmed := strings.TrimLeft(class, token.TextNamespaceSeparator)
	if k, ok := h.Class(trimmed); ok {
		return k.Name()
	}
	return trimmed
}

func (h *Hierarchy) Exists(class string) bool {
	_, ok := h.Class(class)
	return ok
}

func (h *Hierarchy) Interface(class string) bool {
	kind, ok := h.kind(class)
	return ok && kind == symbols.Interface
}

func (h *Hierarchy) kind(class string) (symbols.ClassKind, bool) {
	k, ok := h.Class(class)
	if !ok {
		return 0, false
	}
	return k.Decl().Kind(), true
}

func (h *Hierarchy) IsTrait(class string) bool {
	kind, ok := h.kind(class)
	return ok && kind == symbols.Trait
}

func (h *Hierarchy) Is(child, parent string) bool {
	return strings.EqualFold(child, parent) || (!h.IsTrait(parent) && h.declaring(child).Extends(child, parent))
}

func (h *Hierarchy) UsesTrait(class, trait string) bool {
	return h.IsTrait(trait) && !strings.EqualFold(class, trait) && h.declaring(class).Extends(class, trait)
}

func (h *Hierarchy) Instantiable(class string) bool {
	k, ok := h.Class(class)
	if !ok {
		return false
	}
	switch k.Decl().Kind() {
	case symbols.Enum:
		return true
	case symbols.Class:
		return k.Decl().Flags()&symbols.Abstract == 0
	}
	return false
}

func (h *Hierarchy) Descendants(class string) []string {
	return h.descendants()[strings.ToLower(class)]
}

func (h *Hierarchy) readDescendants() map[string][]string {
	descendants := map[string][]string{}
	for _, name := range h.classes {
		class, ok := h.cb.Class(name)
		if !ok {
			continue
		}
		for ancestor := range class.Ancestors() {
			at := strings.ToLower(ancestor.Name())
			descendants[at] = append(descendants[at], name)
		}
	}
	return descendants
}

func (h *Hierarchy) Runtimes(class string) []string {
	return append([]string{class}, h.Descendants(class)...)
}

func (h *Hierarchy) Implementations(class, method string) ([]codex.Lookup, bool) {
	var found []codex.Lookup
	for _, runtime := range h.Runtimes(class) {
		run, ok := h.Lookup(target.Method, runtime, method)
		if !ok {
			return nil, false
		}
		declaring := run.Declaring()
		if run.Member().Flags()&symbols.Abstract != 0 || declaring.Kind() == symbols.Interface ||
			slices.ContainsFunc(found, func(known codex.Lookup) bool { return known.Declaring().Name() == declaring.Name() }) {
			continue
		}
		found = append(found, run)
	}
	return found, true
}

func (h *Hierarchy) TraitUsers(trait string) []string {
	var users []string
	for _, user := range h.cb.TraitUsers(trait) {
		users = append(users, user.Class.Name())
	}
	slices.Sort(users)
	return slices.Compact(users)
}

func (h *Hierarchy) Lookup(kind target.Kind, class, member string) (codex.Lookup, bool) {
	k, ok := h.Class(class)
	if !ok {
		return codex.Lookup{}, false
	}
	switch kind {
	case target.Method:
		return k.Method(member)
	case target.Property:
		return k.Property(member)
	case target.Constant:
		if found, ok := k.Constant(member); ok {
			return found, true
		}
		return k.Case(member)
	}
	return codex.Lookup{}, false
}

func (h *Hierarchy) Declaring(kind target.Kind, class, member string) (string, bool) {
	found, ok := h.Lookup(kind, class, member)
	if !ok {
		return "", false
	}
	return found.Declaring().Name(), true
}

func (h *Hierarchy) Runs(runtime, class, method string) bool {
	if h.IsTrait(class) {
		return true
	}
	declaring, ok := h.Declaring(target.Method, class, method)
	if !ok {
		return true
	}
	runs, ok := h.Declaring(target.Method, runtime, method)
	return ok && strings.EqualFold(runs, declaring)
}

func (h *Hierarchy) declared(kind target.Kind, class, member string) (symbols.Visibility, string, bool) {
	found, ok := h.Lookup(kind, class, member)
	if !ok {
		return 0, "", false
	}
	if kind == target.Constant {
		k, _ := h.Class(class)
		return found.Visibility(), k.Name(), true
	}
	return found.Visibility(), found.Declaring().Name(), true
}

func (h *Hierarchy) Private(kind target.Kind, class, member string) (string, bool) {
	visibility, declaring, ok := h.declared(kind, class, member)
	return declaring, ok && visibility == symbols.Private
}

func (h *Hierarchy) Audience(kind target.Kind, class, member string) Audience {
	visibility, declaring, ok := h.declared(kind, class, member)
	if !ok {
		return Audience{Kind: Everyone}
	}
	return h.audience(kind, class, member, visibility, declaring)
}

type Access uint8

const (
	Reading Access = iota
	Writing
)

func (h *Hierarchy) Serves(kind target.Kind, class, member string, access Access, scope Scope) bool {
	found, ok := h.Lookup(kind, class, member)
	if !ok || found.Member().Origin() != codex.Declared {
		return false
	}
	visibility := found.Visibility()
	if access == Writing {
		visibility = found.Member().SetVisibility()
	}
	return h.Sees(scope, h.audience(kind, class, member, visibility, found.Declaring().Name()))
}

func (h *Hierarchy) audience(kind target.Kind, class, member string, visibility symbols.Visibility, declaring string) Audience {
	switch visibility {
	case symbols.Private:
		return Audience{Kind: Own, Classes: []string{declaring}}
	case symbols.Protected:
		return Audience{Kind: Family, Classes: h.family(kind, class, member, declaring)}
	}
	return Audience{Kind: Everyone}
}

func (h *Hierarchy) family(kind target.Kind, class, member, declaring string) []string {
	root := declaring
	if kind != target.Constant {
		root = h.root(kind, class, member)
	}
	if !h.IsTrait(root) {
		return []string{root}
	}
	family := []string{root}
	for _, user := range h.TraitUsers(root) {
		if kind == target.Constant {
			family = append(family, user)
			continue
		}
		family = append(family, h.root(kind, user, member))
	}
	slices.Sort(family)
	return slices.Compact(family)
}

func (h *Hierarchy) root(kind target.Kind, class, member string) string {
	k, ok := h.Class(class)
	if !ok {
		return class
	}
	root, depth := k.Name(), -1
	for ancestor := range k.Ancestors() {
		if ancestor.Kind() != symbols.Class {
			continue
		}
		visibility, _, declares := h.declared(kind, ancestor.Name(), member)
		if !declares || visibility == symbols.Private {
			continue
		}
		if d := h.depth(ancestor.Name()); depth < 0 || d < depth {
			root, depth = ancestor.Name(), d
		}
	}
	return root
}

func (h *Hierarchy) depth(class string) int {
	depth := 0
	for k, ok := h.Class(class); ok && k.Decl().Parent() != ""; k, ok = h.Class(k.Decl().Parent()) {
		depth++
	}
	return depth
}

func (h *Hierarchy) Sees(scope Scope, audience Audience) bool {
	if audience.Kind == Everyone || scope.Kind == Unbound {
		return true
	}
	switch scope.Kind {
	case Outside:
		return false
	case Derived:
		if audience.Kind == Own {
			return false
		}
		return slices.ContainsFunc(audience.Classes, func(root string) bool {
			return h.Is(scope.Class, root) || h.UsesTrait(scope.Class, root)
		})
	}
	if audience.Kind == Own {
		declaring := audience.Classes[0]
		return strings.EqualFold(scope.Class, declaring) || h.UsesTrait(scope.Class, declaring)
	}
	return slices.ContainsFunc(audience.Classes, func(root string) bool {
		return h.Is(scope.Class, root) || h.Is(root, scope.Class) || h.UsesTrait(scope.Class, root)
	})
}

func (h *Hierarchy) migrations() laravel.Migrations {
	if h.app == nil {
		return laravel.Migrations{}
	}
	return h.app.Migrations()
}

func (h *Hierarchy) Facades() []string {
	if h.app == nil {
		return nil
	}
	return slices.DeleteFunc(h.app.Facades(), func(facade string) bool {
		_, rooted := h.FacadeRoot(facade)
		return !rooted
	})
}

func (h *Hierarchy) FacadeRoot(class string) (string, bool) {
	k, ok := h.Class(class)
	if !ok {
		root, realTime := strings.CutPrefix(strings.TrimPrefix(class, token.TextNamespaceSeparator), realTimeFacades)
		return h.Canonical(root), realTime && h.Exists(root)
	}
	if h.app == nil {
		return "", false
	}
	root, ok := h.app.FacadeRoot(k)
	return root, ok && h.Exists(root)
}

func (h *Hierarchy) Bound(abstract string) (string, bool) {
	if h.app != nil {
		if concrete, ok := h.app.Concrete(abstract); ok {
			return h.Canonical(concrete), h.Exists(concrete)
		}
	}
	return h.Canonical(abstract), h.Exists(abstract)
}

func (h *Hierarchy) Builder(model string) (string, bool) {
	builder, ok := application.BuilderOf(h.cb, model)
	return builder, ok && h.Exists(builder)
}
