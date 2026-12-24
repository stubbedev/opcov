package index

import (
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	methodSetStaticPropertyValue = "setStaticPropertyValue"
	ReflectionProperty           = "ReflectionProperty"
	MethodSetValue               = "setvalue"
	staticAccess                 = token.TextDoubleColon + variableSigil

	reflectionPrefix       = "reflection"
	reflectedNameParameter = "name"
)

type StaticProperty struct {
	Class codex.ClassRef
	Name  string
}

type staticWrite struct {
	property  StaticProperty
	text      string
	literal   bool
	suspected bool
}

func (w staticWrite) reaches(h *Hierarchy, declaring, property string) bool {
	if w.property.Name != "" && w.property.Name != property {
		return false
	}
	class := w.property.Class.Name
	if class == "" || !h.Exists(class) || h.Is(declaring, class) || h.UsesTrait(declaring, class) {
		return true
	}
	found, ok := h.Lookup(target.Property, class, property)
	return ok && found.Declaring().Name() == declaring
}

func ReadStaticProperty(e ast.Expr, src codex.Source) (StaticProperty, bool) {
	fetch, ok := ast.As[ast.StaticPropertyFetch](e)
	if !ok {
		return StaticProperty{}, false
	}
	var read StaticProperty
	class, classed := codex.ClassOf(fetch.Class(), src)
	if classed {
		read.Class = codex.ClassRef{Name: strings.Clone(class.Name), Late: class.Late}
	}
	if v, ok := ast.As[ast.Variable](fetch.Name()); ok {
		read.Name = strings.Clone(ast.VariableName(src.Text, v))
	}
	return read, classed && read.Name != ""
}

func ClassFetched(src codex.Source, e ast.Expr) (codex.ClassRef, bool) {
	fetch, ok := ast.As[ast.ClassConstFetch](e)
	if !ok {
		return codex.ClassRef{}, false
	}
	if name, literal := codex.MemberName(fetch.Name(), src.Text); !literal || !strings.EqualFold(name, token.TextClass) {
		return codex.ClassRef{}, false
	}
	ref, ok := codex.ClassOf(fetch.Class(), src)
	return ref, ok && ref.Name != ""
}

func WrittenClass(src codex.Source, e ast.Expr) (string, bool) {
	if text, ok := ast.StringValue(e, src.Text); ok {
		return strings.TrimPrefix(text, token.TextNamespaceSeparator), true
	}
	ref, ok := ClassFetched(src, e)
	return ref.Name, ok && ref.Late == types.Exact
}

func (r *writeReader) static(fetch ast.StaticPropertyFetch, value ast.Expr) {
	w := staticWrite{property: r.staticTarget(fetch)}
	if !value.IsNil() {
		w.text, w.literal = WrittenClass(r.src(), value)
		w.text = strings.Clone(w.text)
	}
	r.found.statics = append(r.found.statics, w)
}

func (r *writeReader) staticTarget(fetch ast.StaticPropertyFetch) StaticProperty {
	src := r.src()
	written, _ := ReadStaticProperty(fetch.Expr(), src)
	if r.scope.nested && codex.ClassKeyword(fetch.Class(), src.Text) {
		written.Class = codex.ClassRef{}
	}
	return written
}

func (r *writeReader) suspectedStatic(target ast.Expr) {
	if fetch, ok := ast.As[ast.StaticPropertyFetch](target); ok {
		r.found.statics = append(r.found.statics, staticWrite{property: r.staticTarget(fetch), suspected: true})
	}
}

func (r *writeReader) reflectedStatic(n ast.Node) {
	method, reflects := r.source.reflectedWriter(n)
	if !reflects {
		return
	}
	var w staticWrite
	if call, ok := ast.As[ast.MethodCall](n); ok && strings.EqualFold(method, methodSetStaticPropertyValue) {
		if named, ok := call.Args().Find(0, reflectedNameParameter, r.source.Src); ok {
			name, _ := ast.StringValue(named, r.source.Src)
			w.property.Name = strings.Clone(name)
		}
	}
	w.suspected = strings.EqualFold(method, MethodSetValue) && !strings.Contains(r.source.Lowered(), reflectionPrefix)
	r.found.statics = append(r.found.statics, w)
}

func (s *Source) reflectedWriter(n ast.Node) (string, bool) {
	var method string
	switch n.Kind() {
	case ast.KindMethodCall:
		method = ast.MethodName(s.Src, ast.Narrow[ast.Expr](n))
	case ast.KindLiteral:
		method, _ = ast.StringValue(ast.Narrow[ast.Expr](n), s.Src)
	}
	return method, strings.EqualFold(method, methodSetStaticPropertyValue) || strings.EqualFold(method, MethodSetValue)
}

func (s *Source) mayWriteStatics() bool {
	for id := range s.Tree().NumNodes() {
		n := s.Tree().Node(ast.NodeID(id))
		if _, reflects := s.reflectedWriter(n); reflects || n.Kind() == ast.KindStaticPropertyFetch {
			return true
		}
	}
	return false
}

type staticState struct {
	writes   func() []staticWrite
	defaults sync.Map
}

func (x *Index) newStaticState() *staticState {
	return &staticState{writes: sync.OnceValue(x.readStaticWrites)}
}

func (x *Index) readStaticWrites() []staticWrite {
	sources := x.parsedSources()
	found := make([][]staticWrite, len(sources))
	parallel.For(len(sources), func(i int) {
		if sources[i].writesStatics() {
			found[i] = x.propertyWrites(sources[i]).statics
		}
	})
	return slices.Concat(found...)
}

func (h *Hierarchy) redeclaredBelow(class, property, declaring string) bool {
	return slices.ContainsFunc(h.Descendants(class), func(below string) bool {
		found, ok := h.Lookup(target.Property, below, property)
		return !ok || found.Declaring().Name() != declaring
	})
}

func (x *Index) StaticTexts(p StaticProperty) (initial types.Type, written []string, ok bool) {
	h := x.hierarchy
	found, ok := h.Lookup(target.Property, p.Class.Name, p.Name)
	if !ok || found.Member().Flags()&symbols.Static == 0 {
		return types.Type{}, nil, false
	}
	declaring := found.Declaring().Name()
	if p.Class.Late != types.Exact && h.redeclaredBelow(p.Class.Name, p.Name, declaring) {
		return types.Type{}, nil, false
	}
	for _, w := range x.statics.writes() {
		if w.suspected || !w.reaches(h, declaring, p.Name) {
			continue
		}
		if !w.literal {
			return types.Type{}, nil, false
		}
		if !slices.Contains(written, w.text) {
			written = append(written, w.text)
		}
	}
	return found.Member().Value(), written, true
}

func (x *Index) StaticDefault(dst *types.Arena, class, property string) (types.Type, bool) {
	found, ok := x.hierarchy.Lookup(target.Property, class, property)
	if !ok || !mayKeepDefault(found.Member()) {
		return types.Type{}, false
	}
	declaring := found.Declaring()
	kept, _ := x.statics.defaults.LoadOrStore(memberOf(declaring.Name(), property), sync.OnceValue(func() bool { return x.keepsDefault(declaring, property) }))
	if !kept.(func() bool)() {
		return types.Type{}, false
	}
	return dst.Import(found.Member().Value()), true
}

func mayKeepDefault(m codex.Member) bool {
	if m.Origin() != codex.Declared || m.Flags()&symbols.Static == 0 || m.Visibility() != symbols.Private || m.Value().IsNil() {
		return false
	}
	_, text := m.Value().StringValue()
	return text
}

func (x *Index) keepsDefault(declaring codex.ClassLike, property string) bool {
	h, class := x.hierarchy, declaring.Name()
	if declaring.Kind() != symbols.Class || h.redeclaredBelow(class, property, class) {
		return false
	}
	scopes, ok := h.withTraits(nil, class)
	if !ok || slices.ContainsFunc(scopes, func(scope string) bool {
		_, named := x.scopeWrites(scope)
		return !named
	}) {
		return false
	}
	return !slices.ContainsFunc(x.statics.writes(), func(w staticWrite) bool { return w.reaches(h, class, property) })
}

func (x *Index) rekeys(before, after []staticWrite) bool {
	if slices.Equal(before, after) {
		return false
	}
	return slices.ContainsFunc(slices.Concat(before, after), func(w staticWrite) bool {
		access := staticAccess + w.property.Name
		return slices.ContainsFunc(x.parsedSources(), func(source *Source) bool {
			return strings.Contains(source.Src, access) && slices.ContainsFunc(source.registrations(), func(call string) bool { return strings.Contains(call, access) })
		})
	})
}

func (r revisions) rekeyed(changed []string) bool {
	return slices.ContainsFunc(changed, func(path string) bool {
		var written [2][]staticWrite
		for i, x := range []*Index{r.base, r.head} {
			if source, ok := x.Source(path); ok && source.writesStatics() {
				written[i] = x.propertyWrites(source).statics
			}
		}
		return r.head.rekeys(written[0], written[1])
	})
}
