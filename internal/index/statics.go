package index

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/target"
)

const (
	methodSetStaticPropertyValue = "setStaticPropertyValue"
	ReflectionProperty           = "ReflectionProperty"
	MethodSetValue               = "setvalue"
	staticAccess                 = token.TextDoubleColon + variableSigil
)

type StaticProperty struct {
	Class codex.ClassRef
	Name  string
}

type staticWrite struct {
	property StaticProperty
	text     string
	literal  bool
}

func (w staticWrite) reaches(h *Hierarchy, declaring, property string) bool {
	if w.property.Name != "" && w.property.Name != property {
		return false
	}
	class := w.property.Class.Name
	if class == "" || h.Is(declaring, class) || h.UsesTrait(declaring, class) {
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
	src := codex.Source{Text: r.source.Src, Names: r.source.Names, In: r.scope.in}
	var w staticWrite
	w.property, _ = ReadStaticProperty(fetch.Expr(), src)
	if !value.IsNil() {
		w.text, w.literal = WrittenClass(src, value)
		w.text = strings.Clone(w.text)
	}
	r.found.statics = append(r.found.statics, w)
}

func (r *writeReader) reflectedStatic(n ast.Node) {
	if n.Kind() != ast.KindMethodCall {
		return
	}
	call := ast.Narrow[ast.MethodCall](n)
	switch method := ast.MethodName(r.source.Src, call.Expr()); {
	case strings.EqualFold(method, methodSetStaticPropertyValue):
		var name string
		if call.Args().Args().Len() > 0 {
			name, _ = ast.StringValue(call.Args().Args().At(0).Value(), r.source.Src)
		}
		r.found.statics = append(r.found.statics, staticWrite{property: StaticProperty{Name: strings.Clone(name)}})
	case strings.EqualFold(method, MethodSetValue) && strings.Contains(r.source.Src, ReflectionProperty):
		r.found.statics = append(r.found.statics, staticWrite{})
	}
}

func (s *Source) mayWriteStatics() bool {
	return slices.ContainsFunc([]string{staticAccess, methodSetStaticPropertyValue, ReflectionProperty}, func(word string) bool { return strings.Contains(s.Src, word) })
}

func (x *Index) StaticTexts(p StaticProperty) (initial types.Type, written []string, ok bool) {
	h := x.hierarchy
	found, ok := h.Lookup(target.Property, p.Class.Name, p.Name)
	if !ok || found.Member().Flags()&symbols.Static == 0 {
		return types.Type{}, nil, false
	}
	declaring := found.Declaring().Name()
	if p.Class.Late != types.Exact && slices.ContainsFunc(h.Descendants(p.Class.Name), func(class string) bool {
		redeclared, ok := h.Lookup(target.Property, class, p.Name)
		return !ok || redeclared.Declaring().Name() != declaring
	}) {
		return types.Type{}, nil, false
	}
	for _, source := range x.parsedSources() {
		if !source.mayWriteStatics() {
			continue
		}
		for _, w := range x.propertyWrites(source).statics {
			if !w.reaches(h, declaring, p.Name) {
				continue
			}
			if !w.literal {
				return types.Type{}, nil, false
			}
			if !slices.Contains(written, w.text) {
				written = append(written, w.text)
			}
		}
	}
	return found.Member().Value(), written, true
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
			if source, ok := x.Source(path); ok {
				written[i] = x.propertyWrites(source).statics
			}
		}
		return r.head.rekeys(written[0], written[1])
	})
}
