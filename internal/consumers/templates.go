package consumers

import (
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/blade"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
	"github.com/stubbedev/opcov/internal/views"
)

const (
	classAttributeBag     = `Illuminate\View\ComponentAttributeBag`
	typeString            = "string"
	variableAttribute     = "attributes"
	variableComponent     = "componentName"
	methodDispatch        = "dispatch"
	propertyPathSeparator = "."
	nestedSeparator       = "_"
)

var (
	dispatchers     = []string{"$dispatch", "$dispatchSelf", "$dispatchTo"}
	setters         = []string{"$set", "$toggle"}
	mounting        = []string{"boot", "mount", "booted", "rendering", "render", "rendered", "dehydrate", "exception"}
	requesting      = []string{"boot", "hydrate", "booted", "rendering", "render", "rendered", "dehydrate", "exception"}
	traitMounting   = []string{"boot", "initialize", "mount", "booted", "rendering", "rendered", "dehydrate", "exception"}
	traitRequesting = []string{"boot", "initialize", "hydrate", "booted", "rendering", "rendered", "dehydrate", "exception", "call"}
	updatingHooks   = []string{"updating", "updated"}
	perMounted      = []string{"dehydrate"}
	perRequested    = []string{"hydrate", "dehydrate"}
)

func lateMethod(member, class string, names []string) MethodUse {
	return MethodUse{Member: member, Receivers: knownClasses(class), Query: knownClasses(class), Dispatch: Late, Argument: argument{names: names}}
}

func lateProperty(member, class string) PropertyUse {
	return PropertyUse{Member: member, Receivers: knownClasses(class), Dispatch: Late}
}

type publicProperty struct {
	name      string
	typ       types.Type
	declared  string
	class     string
	declaring string
}

func docblockType(t types.Type) (string, bool) {
	if t.IsNil() {
		return "", false
	}
	parts := make([]string, 0, t.NumAtoms())
	for atom := range t.Atoms() {
		switch {
		case atom.Kind() == types.KindNamed && atom.Late() == types.Exact:
			parts = append(parts, token.TextNamespaceSeparator+atom.String())
		case atom.Kind() == types.KindNull:
			parts = append(parts, token.TextNull)
		default:
			return "", false
		}
	}
	return strings.Join(parts, "|"), len(parts) > 0
}

func soleClass(t types.Type) (string, bool) {
	if t.IsNil() || t.NumAtoms() != 1 {
		return "", false
	}
	atom := t.Atom(0)
	return atom.Class(), atom.Kind() == types.KindNamed
}

func publicPropertyLookups(h *index.Hierarchy, class string) []codex.Lookup {
	k, ok := h.Class(class)
	if !ok {
		return nil
	}
	var found []codex.Lookup
	for look := range k.Members() {
		if m := look.Member(); m.Kind() == symbols.Property && look.Visibility() == symbols.Public && m.Flags()&symbols.Static == 0 {
			found = append(found, look)
		}
	}
	return found
}

func publicProperties(h *index.Hierarchy, dst *types.Arena, class string) []publicProperty {
	var found []publicProperty
	for _, look := range publicPropertyLookups(h, class) {
		p := publicProperty{name: strings.TrimPrefix(look.Name(), token.TextVariablePrefix), typ: look.Type(dst), declaring: look.Declaring().Name()}
		p.declared, _ = docblockType(p.typ)
		p.class, _ = soleClass(p.typ)
		found = append(found, p)
	}
	slices.SortFunc(found, func(a, b publicProperty) int { return strings.Compare(a.name, b.name) })
	return found
}

func traitBasenames(h *index.Hierarchy, class string) []string {
	k, ok := h.Class(class)
	if !ok {
		return nil
	}
	var found []string
	for ancestor := range k.Ancestors() {
		if ancestor.Kind() == symbols.Trait {
			found = append(found, ancestor.Name())
		}
	}
	slices.Sort(found)
	found = slices.Compact(found)
	for i, used := range found {
		found[i] = index.ShortName(used)
	}
	return found
}

func declaresMethod(h *index.Hierarchy, class, member string) bool {
	_, ok := h.Declaring(target.Method, class, member)
	return ok
}

func declaresProperty(h *index.Hierarchy, class, member string) bool {
	_, ok := h.Declaring(target.Property, class, member)
	return ok
}

func quotedArguments(value, callee string) []string {
	var found []string
	rest := value
	for {
		at := strings.Index(rest, callee)
		if at < 0 {
			return found
		}
		rest = rest[at+len(callee):]
		inside, ok := strings.CutPrefix(strings.TrimLeftFunc(rest, unicode.IsSpace), "(")
		if !ok {
			continue
		}
		inside = strings.TrimLeftFunc(inside, unicode.IsSpace)
		if inside == "" || inside[0] != '\'' && inside[0] != '"' {
			continue
		}
		if end := strings.IndexByte(inside[1:], inside[0]); end >= 0 {
			found = append(found, inside[1:1+end])
		}
	}
}

type lifecycleHooks struct {
	hooks, traitHooks, perProperty []string
}

var (
	mountedHooks   = lifecycleHooks{hooks: mounting, traitHooks: traitMounting, perProperty: perMounted}
	requestedHooks = lifecycleHooks{hooks: requesting, traitHooks: traitRequesting, perProperty: perRequested}
)

type implying struct {
	h   *index.Hierarchy
	dst *types.Arena
}

func (i implying) lifecycle(class string, l lifecycleHooks) []Reference {
	found := make([]Reference, 0, len(l.hooks))
	for _, hook := range l.hooks {
		found = append(found, lateMethod(hook, class, nil))
	}
	for _, basename := range traitBasenames(i.h, class) {
		for _, hook := range l.traitHooks {
			found = append(found, lateMethod(hook+basename, class, nil))
		}
	}
	for _, p := range publicProperties(i.h, i.dst, class) {
		for _, hook := range l.perProperty {
			found = append(found, lateMethod(hook+blade.Studly(p.name), class, nil))
		}
	}
	return found
}

func (i implying) updates(class string, path []string) []Reference {
	if len(path) == 0 {
		return nil
	}
	suffixes := []string{""}
	suffixes = append(suffixes, traitBasenames(i.h, class)...)
	suffixes = append(suffixes, blade.Studly(path[0]))
	if len(path) > 1 {
		suffixes = append(suffixes, blade.Studly(strings.Join(path, nestedSeparator)))
	}
	var found []Reference
	for _, suffix := range suffixes {
		for _, hook := range updatingHooks {
			found = append(found, lateMethod(hook+suffix, class, nil))
		}
	}
	if !declaresProperty(i.h, class, path[0]) {
		return found
	}
	found = append(found, lateProperty(path[0], class))
	if len(path) < 2 {
		return found
	}
	for _, p := range publicProperties(i.h, i.dst, class) {
		if p.name == path[0] && p.class != "" && declaresProperty(i.h, p.class, path[1]) {
			found = append(found, lateProperty(path[1], p.class))
		}
	}
	return found
}

func (i implying) wired(class string, directive blade.WireDirective) []Reference {
	var found []Reference
	if directive.Kind == blade.WireAction || directive.Kind == blade.WireModel {
		found = append(found, i.lifecycle(class, requestedHooks)...)
	}
	if directive.Kind == blade.WireModel {
		for _, reference := range directive.References {
			found = append(found, i.updates(class, reference.Path)...)
		}
		return found
	}
	value := ""
	if directive.Value != nil {
		value = *directive.Value
	}
	for _, reference := range directive.References {
		if len(reference.Path) == 0 {
			continue
		}
		first := reference.Path[0]
		switch {
		case slices.Contains(dispatchers, first):
			if names := quotedArguments(value, first); len(names) > 0 {
				found = append(found, lateMethod(methodDispatch, class, names))
			}
		case slices.Contains(setters, first):
			for _, set := range quotedArguments(value, first) {
				found = append(found, i.updates(class, strings.Split(set, propertyPathSeparator))...)
			}
		case declaresMethod(i.h, class, first) && (reference.Invocation == blade.InvocationCall || directive.Kind == blade.WireAction):
			found = append(found, lateMethod(first, class, nil))
		case declaresProperty(i.h, class, first):
			found = append(found, lateProperty(first, class))
		case declaresMethod(i.h, class, first):
			found = append(found, lateMethod(first, class, nil))
		}
	}
	return found
}

type prepared struct {
	src      string
	template *views.Template
	inserted int
	shift    int
	livewire []string
	blade    []string
}

func owned(h *index.Hierarchy, owners []string, base string) []string {
	var found []string
	for _, owner := range owners {
		if h.Exists(owner) && h.Exists(base) && h.Is(owner, base) {
			found = append(found, owner)
		}
	}
	return found
}

func classProperties(h *index.Hierarchy, dst *types.Arena, class string) []views.Declared {
	var declared []views.Declared
	for _, p := range publicProperties(h, dst, class) {
		if p.declared != "" {
			declared = append(declared, views.Declared{Type: p.declared, Variable: p.name})
		}
	}
	return declared
}

func isClassName(class string) bool {
	return strings.IndexFunc(class, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '\\' && r < 0x80
	}) < 0
}

func (p *prepared) declared(h *index.Hierarchy, dst *types.Arena, data viewData) []views.Declared {
	switch {
	case len(p.livewire) == 1 && len(p.blade) == 0:
		class := p.livewire[0]
		var declared []views.Declared
		if isClassName(class) {
			declared = append(declared, views.Declared{Type: token.TextNamespaceSeparator + class, Variable: token.TextThis})
		}
		return append(declared, classProperties(h, dst, class)...)
	case len(p.livewire) == 0 && len(p.blade) == 1:
		return append(classProperties(h, dst, p.blade[0]),
			views.Declared{Type: token.TextNamespaceSeparator + classAttributeBag, Variable: variableAttribute},
			views.Declared{Type: typeString, Variable: variableComponent})
	case len(p.livewire) == 0 && len(p.blade) == 0:
		return data.declared(p.template.Names)
	}
	return nil
}

func prepare(h *index.Hierarchy, template *views.Template, stored string, data viewData) *prepared {
	dst := types.NewArena()
	p := &prepared{
		template: template,
		livewire: owned(h, template.Owners, views.ClassLivewireComponent),
		blade:    owned(h, template.Owners, views.ClassBladeComponent),
	}
	prologue := views.Prologue(p.declared(h, dst, data))
	p.shift = len(prologue)
	if template.ClassPortion != nil {
		p.inserted = min(template.ClassPortion.Length, len(stored))
	}
	p.src = stored[:p.inserted] + prologue + stored[p.inserted:]
	return p
}

func (p *prepared) line(offset uint32) uint32 {
	at := int(offset)
	segments := p.template.Segments
	if at < p.inserted {
		if p.template.ClassPortion == nil || len(segments) == 0 {
			return 1
		}
		return segments[0].Compiled.TemplateLocation(p.template.ClassPortion.TemplateOffset + offset).Line
	}
	within := at - p.shift
	if within < p.inserted {
		return 1
	}
	i := sort.Search(len(segments), func(i int) bool { return segments[i].Start > within }) - 1
	if i < 0 {
		return 1
	}
	location, ok := segments[i].Compiled.Locate(within - segments[i].Start)
	if !ok {
		return 1
	}
	return location.Line
}

func (p *prepared) this() (string, bool) {
	if len(p.livewire) != 1 {
		return "", false
	}
	return p.livewire[0], true
}

type implied struct {
	line      uint32
	reference Reference
}

func (p *prepared) implied(h *index.Hierarchy, tree *ast.File) []implied {
	i := implying{h: h, dst: types.NewArena()}
	var found []implied
	add := func(line uint32, references []Reference) {
		for _, r := range references {
			found = append(found, implied{line: line, reference: r})
		}
	}
	for _, segment := range p.template.Segments {
		references := segment.Compiled.References()
		for _, component := range references.Components {
			if component.Target.Kind == blade.ComponentView {
				add(component.Location.Line, []Reference{lateMethod(methodMake, views.ClassFactory, []string{component.Target.Name})})
			}
		}
		for _, directive := range references.Wire {
			for _, class := range p.livewire {
				add(directive.Location.Line, i.wired(class, directive))
			}
		}
	}
	for _, mount := range p.template.Mounts {
		if mount.Dynamic {
			add(mount.Line, []Reference{AnyUse{Kind: target.Method, Receivers: knownClasses(views.ClassLivewireComponent), Dispatch: Late}})
			continue
		}
		add(mount.Line, i.lifecycle(mount.Class, mountedHooks))
	}
	return append(found, p.variables(i, tree)...)
}

type ownProperties struct {
	class string
	names map[string]bool
}

func (i implying) properties(classes []string) []ownProperties {
	found := make([]ownProperties, len(classes))
	for at, class := range classes {
		names := map[string]bool{}
		for _, p := range publicProperties(i.h, i.dst, class) {
			names[p.name] = true
		}
		found[at] = ownProperties{class: class, names: names}
	}
	return found
}

func (p *prepared) variables(i implying, tree *ast.File) []implied {
	if len(p.livewire) == 0 && len(p.blade) == 0 {
		return nil
	}
	bladeOwners, livewireOwners := i.properties(p.blade), i.properties(p.livewire)
	var found []implied
	ast.Walk(tree.Program().Node(), func(n ast.Node) bool {
		v, ok := ast.As[ast.Variable](n)
		if !ok {
			return true
		}
		name := ast.VariableName(p.src, v)
		if name == token.TextThis || name == "" {
			return true
		}
		line := p.line(n.Span().Start)
		for _, owner := range bladeOwners {
			declaring, declared := i.h.Declaring(target.Method, owner.class, name)
			base := declared && strings.EqualFold(declaring, views.ClassBladeComponent)
			switch {
			case !base && publicMethod(i.h, owner.class, name):
				found = append(found, implied{line: line, reference: lateMethod(name, owner.class, nil)})
			case owner.names[name]:
				found = append(found, implied{line: line, reference: lateProperty(name, owner.class)})
			}
		}
		for _, owner := range livewireOwners {
			if owner.names[name] {
				found = append(found, implied{line: line, reference: lateProperty(name, owner.class)})
			}
		}
		return true
	})
	return found
}
