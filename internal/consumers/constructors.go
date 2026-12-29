package consumers

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
	"github.com/stubbedev/opcov/internal/views"
)

const variableDoc = "/** @var %s " + token.TextVariablePrefix + "%s */;"

type givenParameter struct {
	constructor ast.Span
	declared    views.Declared
}

func (s *Searcher) givenParameters(given *supply) map[int][]givenParameter {
	h := s.x.Hierarchy()
	found := map[int][]givenParameter{}
	for at, use := range given.uses {
		if !use.read {
			continue
		}
		k, ok := h.Class(at.class)
		if !ok || h.IsTrait(at.class) {
			continue
		}
		constructor, ok := k.Decl().DeclaredMethod(codex.Unnoted{}, token.TextConstructor)
		if !ok {
			continue
		}
		i, ok := s.holding(k.Decl().File().Path())
		if !ok {
			continue
		}
		if _, template := s.x.Views().Template(s.x.Sources()[i].Path); template {
			continue
		}
		if written, ok := given.passes(k.Name(), constructor, at.parameter); ok {
			found[i] = append(found[i], givenParameter{constructor: constructor.Span(), declared: views.Declared{Type: written, Variable: at.parameter}})
		}
	}
	for _, parameters := range found {
		slices.SortFunc(parameters, func(a, b givenParameter) int {
			return cmp.Or(cmp.Compare(a.constructor.Start, b.constructor.Start), cmp.Compare(a.declared.Variable, b.declared.Variable))
		})
	}
	return found
}

func (s *supply) passes(class string, constructor codex.Member, parameter string) (string, bool) {
	at := positionOf(constructor, parameter)
	if at < 0 {
		return "", false
	}
	declared := constructor.Param(at).Type()
	var passed resolution
	for _, runtime := range s.runtimes(class) {
		built, ok := s.h.Lookup(target.Method, runtime, token.TextConstructor)
		if !ok {
			return "", false
		}
		if !strings.EqualFold(built.Declaring().Name(), class) {
			if s.delegates(built.Declaring(), class) {
				return "", false
			}
			continue
		}
		found, _ := s.decided(runtime, built, at)
		if len(found.classes) == 0 || !s.fitsDeclared(found, declared) {
			return "", false
		}
		passed = passed.or(found)
	}
	if len(passed.classes) == 0 {
		return "", false
	}
	return passed.written(), true
}

func (s *supply) delegates(from codex.ClassLike, class string) bool {
	for !strings.EqualFold(from.Name(), class) {
		if writes, scanned := s.writes[strings.ToLower(from.Name())]; !scanned || writes.any {
			return true
		}
		parent, _, calls := s.parentConstructor(from)
		if !calls {
			return false
		}
		from = parent.Declaring()
	}
	return true
}

func (s *supply) fitsDeclared(found resolution, declared types.Type) bool {
	if declared.IsNil() {
		return true
	}
	if found.listed {
		return slices.Contains([]types.Kind{types.KindIterable, types.KindArray, types.KindList}, declared.Kind())
	}
	return declared.Kind() == types.KindNamed && s.container.within(found.classes, declared.Class())
}

func (r resolution) written() string {
	named := make([]string, len(r.classes))
	for i, class := range r.classes {
		named[i] = token.TextNamespaceSeparator + class
	}
	union := strings.Join(named, "|")
	if r.listed {
		return "iterable<" + union + ">"
	}
	return union
}

func declaring(source *index.Source, given []givenParameter) string {
	var b strings.Builder
	from := uint32(0)
	bodies := map[ast.Span]uint32{}
	ast.Walk(source.Tree().Program().Node(), func(n ast.Node) bool {
		if m, ok := ast.As[ast.Method](n); ok && !m.Body().IsNil() {
			bodies[m.Span()] = m.Body().Span().Start + 1
		}
		return true
	})
	for _, parameter := range given {
		at := bodies[parameter.constructor]
		b.WriteString(source.Src[from:at])
		fmt.Fprintf(&b, variableDoc, parameter.declared.Type, parameter.declared.Variable)
		from = at
	}
	b.WriteString(source.Src[from:])
	return b.String()
}
