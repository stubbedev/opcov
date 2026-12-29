package analyzer

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	varianceInvariant     = "invariant"
	varianceCovariant     = "covariant"
	varianceContravariant = "contravariant"
	inParameter           = "in parameter $%s of %s"
	inReturn              = "in the return type of %[2]s"
	inProperty            = "in property %[2]s"
	inDeclaration         = "in the declaration of %s"
	inAncestor            = "in the ancestor type %s of %s"
)

var varianceNames = [...]string{types.Invariant: varianceInvariant, types.Covariant: varianceCovariant, types.Contravariant: varianceContravariant}

func compose(position, inner types.Variance) types.Variance {
	switch {
	case position == types.Invariant || inner == types.Invariant:
		return types.Invariant
	case position == types.Covariant:
		return inner
	case inner == types.Contravariant:
		return types.Covariant
	}
	return types.Contravariant
}

type varianceSite struct {
	class  codex.Class
	format string
	name   string
	owner  subject
	at     ast.Span
}

func (a *Analyzer) classVariance(k codex.Class, contexts []codex.Class) {
	if !a.enabled.has(TemplateVarianceViolation) {
		return
	}
	decl := k.Decl()
	if decl.Kind() != symbols.Trait && hasVariantTemplate(decl) {
		head := headOf(decl)
		for h := range decl.Inherits() {
			for i := range h.NumArgs() {
				a.variance(h.Arg(i), compose(types.Covariant, a.cb.Variance(h.Name(), i)), varianceSite{k, inAncestor, h.Name(), subject{name: k.Name()}, head})
			}
		}
	}
	for _, in := range contexts {
		if hasVariantTemplate(in.Decl()) {
			a.memberVariance(decl, in)
		}
	}
}

func (a *Analyzer) memberVariance(decl codex.ClassLike, in codex.Class) {
	for m := range decl.Members(a) {
		if m.Origin() != codex.Declared || m.Visibility() == symbols.Private {
			continue
		}
		switch m.Kind() {
		case symbols.Method:
			look, ok := in.Method(m.Name())
			if !ok || look.Member() != m || strings.EqualFold(m.Name(), token.TextConstructor) {
				continue
			}
			where := subject{class: in.Name(), name: m.Name()}
			for i := range m.NumParams() {
				a.variance(a.memberParamType(look, i), types.Contravariant, varianceSite{in, inParameter, m.Param(i).Name(), where, memberHead(m)})
			}
			a.variance(look.Type(a.arena), types.Covariant, varianceSite{in, inReturn, token.TextNone, where, memberHead(m)})
		case symbols.Property:
			position := types.Invariant
			if m.Flags()&symbols.Readonly != 0 || m.Doc()&codex.Readonly != 0 || m.SetVisibility() == symbols.Private {
				position = types.Covariant
			}
			where := subject{class: in.Name(), name: a.arena.Text(token.TextVariablePrefix, m.Name())}
			a.variance(m.Type(), position, varianceSite{in, inProperty, token.TextNone, where, memberHead(m)})
		}
	}
}

func hasVariantTemplate(decl codex.ClassLike) bool {
	for t := range decl.Templates() {
		if t.Variance() != types.Invariant {
			return true
		}
	}
	return false
}

func (a *Analyzer) variance(t types.Type, position types.Variance, site varianceSite) {
	switch t.Kind() {
	case types.KindTemplate:
		declared, ok := a.declaredVariance(site.class, t)
		if ok && declared != types.Invariant && declared != position {
			location := fmt.Sprintf(site.format, site.name, site.owner)
			a.reportFormatted(TemplateVarianceViolation, site.at, []any{t.Name(), varianceNames[declared], varianceNames[position], location})
		}
	case types.KindUnion:
		for i := range t.Len() {
			if !a.absorbedMember(t, i) {
				a.variance(t.At(i), position, site)
			}
		}
	case types.KindIntersection:
		for part := range t.Elems() {
			a.variance(part, position, site)
		}
	case types.KindArray, types.KindIterable:
		a.variance(t.Key(), position, site)
		a.variance(t.Value(), position, site)
	case types.KindList:
		a.variance(t.Value(), position, site)
	case types.KindShape:
		for item := range t.Elems() {
			a.variance(item.Value(), position, site)
		}
	case types.KindNamed:
		for i := range t.Len() {
			arg, declared := t.At(i), a.cb.Variance(t.Class(), i)
			if projected, inner, ok := arg.Projection(); ok {
				arg, declared = inner, projected
			}
			a.variance(arg, compose(position, declared), site)
		}
	case types.KindCallable:
		for p := range t.Elems() {
			a.variance(p.ParamType(), compose(position, types.Contravariant), site)
		}
		a.variance(t.Return(), position, site)
	case types.KindConditional:
		a.variance(t.Then(), position, site)
		a.variance(t.Else(), position, site)
	}
}

func (a *Analyzer) declaredVariance(k codex.Class, t types.Type) (types.Variance, bool) {
	if !strings.EqualFold(t.Owner(), k.Name()) {
		return types.Invariant, false
	}
	for tpl := range k.Decl().Templates() {
		if tpl.Name() == t.Name() {
			return tpl.Variance(), true
		}
	}
	return types.Invariant, false
}

func (a *Analyzer) absorbedMember(union types.Type, i int) bool {
	member := union.At(i)
	for j := range union.Len() {
		if j == i {
			continue
		}
		other := union.At(j)
		if a.check.Contains(other, member) && (j < i || !a.check.Contains(member, other)) {
			return true
		}
	}
	return false
}
