package consumers

import (
	"cmp"
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

type documentedMembers struct {
	h          *index.Hierarchy
	properties map[propertySlot]codex.Member
	methods    []documentedMethod
}

type documentedMethod struct {
	h      *index.Hierarchy
	class  codex.Class
	member codex.Member
}

func readDocumentedMembers(h *index.Hierarchy) documentedMembers {
	found := documentedMembers{h: h, properties: map[propertySlot]codex.Member{}}
	for _, name := range h.Classes() {
		class, ok := h.Class(name)
		if !ok {
			continue
		}
		for member := range class.Decl().Members() {
			switch member.Origin() {
			case codex.PseudoMethod:
				if inherits(class.Method, class, member) && !dependsOnArguments(member.Type()) {
					found.methods = append(found.methods, documentedMethod{h: h, class: class, member: member})
				}
			case codex.PseudoProperty, codex.PseudoPropertyRead:
				if inherits(class.Property, class, member) {
					found.properties[propertySlot{strings.ToLower(class.Name()), member.Name()}] = member
				}
			}
		}
	}
	slices.SortStableFunc(found.methods, func(a, b documentedMethod) int { return cmp.Compare(ancestors(b.class), ancestors(a.class)) })
	return found
}

func inherits(lookup func(string) (codex.Lookup, bool), class codex.Class, documented codex.Member) bool {
	real, ok := lookup(documented.Name())
	return ok && !isPseudo(real.Member().Origin()) && !strings.EqualFold(real.Declaring().Name(), class.Name())
}

func dependsOnArguments(t types.Type) bool {
	depends := false
	t.Walk(func(part types.Type) bool {
		depends = depends || part.Kind() == types.KindConditional
		return !depends
	})
	return depends
}

func isPseudo(origin codex.Origin) bool {
	return origin >= codex.PseudoProperty && origin <= codex.PseudoMethod
}

func ancestors(class codex.Class) int {
	count := 0
	for range class.Ancestors() {
		count++
	}
	return count
}

func (d documentedMembers) plugin() analyzer.Extensions {
	returns := make([]extension.Return, len(d.methods))
	for i, m := range d.methods {
		returns[i] = extension.Return{On: []analyzer.Callee{{Class: m.class.Name(), Name: m.member.Name()}}, Of: m.returned}
	}
	return analyzer.Extensions{ReturnTypes: extension.ReturnTypes(returns), PropertyTypes: []analyzer.PropertyTypeExtension{d}}
}

func (d documentedMembers) PropertyType(dst *types.Arena, access analyzer.MemberAccess, declared types.Type) (types.Type, bool) {
	declaring, _ := d.h.Declaring(target.Property, access.Class.Name(), access.Name)
	for class := range lineage(access.Class) {
		if member, ok := d.properties[propertySlot{strings.ToLower(class.Name()), access.Name}]; ok {
			return documentedType(d.h, dst, member, access.Receiver), true
		}
		if strings.EqualFold(class.Name(), declaring) && declared.Kind() != types.KindMixed {
			break
		}
	}
	return types.Type{}, false
}

func lineage(class codex.Class) iter.Seq[codex.ClassLike] {
	return func(yield func(codex.ClassLike) bool) {
		if yield(class.Decl()) {
			class.Ancestors()(yield)
		}
	}
}

func (m documentedMethod) returned(call analyzer.Call) (types.Type, bool) {
	declaring, _ := m.h.Declaring(target.Method, call.Callee.Class, call.Callee.Name)
	if m.h.Is(declaring, m.class.Name()) {
		return types.Type{}, false
	}
	receiver := call.Receiver
	if receiver.IsNil() {
		receiver = call.Arena.Named(call.Callee.Class, types.Exact)
	}
	return documentedType(m.h, call.Arena, m.member, receiver), true
}

func documentedType(h *index.Hierarchy, dst *types.Arena, member codex.Member, receiver types.Type) types.Type {
	return dst.Map(h.Codebase().Expand(dst, member.Type()), func(atom types.Type) (types.Type, bool) {
		return receiver, atom.Kind() == types.KindNamed && atom.Late() != types.Exact
	})
}
