package analyzer

import (
	"fmt"
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var (
	iterableClasses       = [...]string{token.TextTraversable, token.TextIterator, token.TextIteratorAggregate, token.TextGenerator}
	skippedGenericClasses = [...]string{
		token.TextDOMNamedNodeMap, token.TextParentIterator, token.TextRecursiveCachingIterator,
		token.TextRecursiveFilterIterator, token.TextRecursiveRegexIterator, token.TextReflectionObject,
	}
)

var templateTagCodes = codes(RequiredTemplateAfterOptional, UnsupportedTemplateBound, InvalidTemplateDeclaration, CircularTemplate, TemplateDefaultOutOfBound, TemplateVarianceViolation)

const (
	msgClassTemplate       = "@template %s of %s has the name of the class %s"
	msgCircularBound       = "the bound of template %s of %s refers back to it"
	msgCircularDefault     = "the default of template %s of %s refers back to it"
	msgDefaultOutOfBound   = "the default %s of template %s of %s is not accepted by its bound %s"
	msgVarianceConflict    = "%s in %s conflicts with the %s template %s of %s"
	msgVarianceRedundant   = "%s in %s is redundant: template %s of %s has the same variance"
	msgVarianceNotAllowed  = "%s in %s has a call-site variance, which @%s does not allow"
	msgConflictingArgument = "%s gives template %s of %s as %s through %s and as %s through %s"
)

func generic(c codex.ClassLike) bool {
	for t := range c.Templates() {
		if t.Default().IsNil() {
			return true
		}
	}
	return false
}

func (a *Analyzer) classTemplateTags(decl codex.ClassLike, contexts []codex.Class) {
	if !a.enabled.intersects(templateTagCodes) {
		return
	}
	a.templateTags(decl.Templates(), subject{name: decl.Name()}, headOf(decl))
	if len(contexts) == 0 {
		return
	}
	for m := range decl.Members(a) {
		if m.Kind() != symbols.Method {
			continue
		}
		at := memberHead(m)
		if m.Origin() != codex.Declared {
			at = headOf(decl)
		}
		a.templateTags(m.Templates(), subject{class: decl.Name(), name: m.Name()}, at)
		a.variantTemplates(m, subject{class: decl.Name(), name: m.Name()}, at)
	}
}

func (a *Analyzer) templateTags(templates iter.Seq[codex.Template], owner subject, at ast.Span) {
	optional := token.TextNone
	for t := range templates {
		if a.enabled.has(UnsupportedTemplateBound) && a.unsupportedBound(t.Bound()) {
			a.reportFormatted(UnsupportedTemplateBound, at, []any{t.Name(), owner.String(), t.Bound().String()})
		}
		a.templateTag(t, owner, at)
		switch {
		case !t.Default().IsNil():
			optional = t.Name()
		case optional != token.TextNone:
			a.reportFormatted(RequiredTemplateAfterOptional, at, []any{t.Name(), owner.String(), optional})
		}
	}
}

func (a *Analyzer) templateTag(t codex.Template, owner subject, at ast.Span) {
	if a.enabled.has(InvalidTemplateDeclaration) {
		if k, ok := a.classNamed(t.Name()); ok {
			a.breach(InvalidTemplateDeclaration, at, msgClassTemplate, t.Name(), owner, k.Name())
		}
	}
	if t.Circular() != 0 && a.enabled.has(CircularTemplate) {
		if t.Circular()&codex.CircularBound != 0 {
			a.breach(CircularTemplate, at, msgCircularBound, t.Name(), owner)
		}
		if t.Circular()&codex.CircularDefault != 0 {
			a.breach(CircularTemplate, at, msgCircularDefault, t.Name(), owner)
		}
	}
	a.docClasses(owner, t.Bound(), InvalidDocblockTag, at)
	a.docClasses(owner, t.Default(), InvalidDocblockTag, at)
	if bound, def := t.Bound(), t.Default(); a.enabled.has(TemplateDefaultOutOfBound) && !bound.IsNil() && !def.IsNil() && !a.anyOf(def, isUnknown) &&
		a.accepts(a.arena.Import(bound), a.templateBounds(a.arena.Import(def))) == acceptsNone {
		a.breach(TemplateDefaultOutOfBound, at, msgDefaultOutOfBound, def, t.Name(), owner, bound)
	}
}

func (a *Analyzer) variantTemplates(m codex.Member, owner subject, at ast.Span) {
	if !a.enabled.has(TemplateVarianceViolation) {
		return
	}
	for t := range m.Templates() {
		if t.Variance() != types.Invariant {
			a.reportFormatted(TemplateVarianceViolation, at, []any{t.Name(), varianceNames[t.Variance()], varianceNames[types.Invariant], fmt.Sprintf(inDeclaration, owner)})
		}
	}
}

func (a *Analyzer) unsupportedBound(bound types.Type) bool {
	switch bound = a.expand(a.arena.Import(bound)); bound.Kind() {
	case types.KindNever, types.KindVoid, types.KindTrue, types.KindFalse, types.KindClassString, types.KindResource, types.KindEnumCase:
		return true
	case types.KindCallable:
		return bound.Form() != types.Closure || bound.HasSignature()
	case types.KindNamed:
		return bound.Late() != types.Exact
	}
	return false
}

func (a *Analyzer) inheritedGenerics(k codex.Class, head ast.Span) {
	if !a.enabled.has(MissingTemplateParameter) || anonymousClass(k) {
		return
	}
	decl := k.Decl()
	if parent := decl.Parent(); parent != token.TextNone {
		a.inheritsGeneric(decl, parent, head)
	}
	for name := range decl.Interfaces() {
		a.inheritsGeneric(decl, name, head)
	}
}

func anonymousClass(k codex.Class) bool {
	_, _, anonymous := codex.ParseAnonymousClassName(k.Name())
	return anonymous
}

func (a *Analyzer) inheritsGeneric(decl codex.ClassLike, name string, head ast.Span) {
	g, ok := a.classNamed(name)
	if !ok || !generic(g.Decl()) {
		return
	}
	for h := range decl.Inherits() {
		if h.NumArgs() > 0 && strings.EqualFold(h.Name(), g.Name()) {
			return
		}
	}
	a.report(named(MissingTemplateParameter, head, g.Name()))
}

func (a *Analyzer) memberGenerics(in codex.Class, m codex.Member, at ast.Span) {
	if !a.enabled.has(MissingTypeArguments) {
		return
	}
	switch {
	case m.Origin() != codex.Declared:
		pseudoTypes(subject{name: in.Name()}, m, at, a.typeGenerics)
	case m.Kind() == symbols.Method:
		where := subject{class: in.Name(), name: m.Name()}
		look, ok := in.Method(m.Name())
		if !ok || look.Member() != m {
			a.signatureGenerics(m, where, at)
			return
		}
		for i := range m.NumParams() {
			a.typeGenerics(a.memberParamType(look, i), missingType{where, place{tag: whereParameter, name: m.Param(i).Name()}, at})
		}
		a.typeGenerics(look.Type(a.arena), missingType{where, place{tag: whereReturn}, at})
		a.taggedGenerics(m, where, at)
	case m.Kind() == symbols.Constant:
		a.typeGenerics(m.DocType(), missingType{subject{class: in.Name(), name: m.Name()}, place{tag: whereType}, at})
	case m.Kind() == symbols.Property:
		typ := m.Type()
		if look, ok := in.Property(m.Name()); ok && look.Member() == m {
			typ = look.Type(a.arena)
		}
		a.typeGenerics(typ, missingType{subject{class: in.Name(), name: a.arena.Text(token.TextVariablePrefix, m.Name())}, place{tag: whereType}, at})
	}
}

func (a *Analyzer) functionGenerics(fn codex.Member) {
	if a.enabled.has(MissingTypeArguments) {
		a.signatureGenerics(fn, subject{name: fn.Name()}, memberHead(fn))
	}
	a.knownClasses(fn, memberHead(fn))
}

func (a *Analyzer) signatureGenerics(m codex.Member, where subject, at ast.Span) {
	for p := range m.Params() {
		a.typeGenerics(p.Type(), missingType{where, place{tag: whereParameter, name: p.Name()}, at})
	}
	a.typeGenerics(m.Type(), missingType{where, place{tag: whereReturn}, at})
	a.taggedGenerics(m, where, at)
}

func (a *Analyzer) taggedGenerics(m codex.Member, where subject, at ast.Span) {
	for what, t := range taggedTypes(m) {
		a.typeGenerics(t, missingType{where, what, at})
	}
}

func objectsOnly(t types.Type) bool {
	for atom := range t.Atoms() {
		if !isObject(atom) {
			return false
		}
	}
	return !t.IsNil()
}

func taggedTypes(m codex.Member) iter.Seq2[place, types.Type] {
	return func(yield func(place, types.Type) bool) {
		for p := range m.Params() {
			if !yield(place{tag: whereParamOut, name: p.Name()}, p.Out()) {
				return
			}
			if this := p.ClosureThis(); objectsOnly(this) && !yield(place{tag: whereClosureThis, name: p.Name()}, this) {
				return
			}
		}
		for assertion := range m.Assertions() {
			if assertedParameter(m, assertion.Target()) && !yield(place{tag: whereAssert, name: assertion.Target()}, assertion.Type()) {
				return
			}
		}
		if m.Kind() == symbols.Method {
			yield(place{tag: whereSelfOut}, m.SelfOut())
		}
	}
}

func (a *Analyzer) typeGenerics(t types.Type, m missingType) {
	if t.IsNil() {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.bareGenerics(t, a.typeBuf)
	for i, g := range a.typeBuf[mark:] {
		if !seenClass(a.typeBuf[mark:mark+i], g.Class()) {
			a.report(Issue{Code: MissingTypeArguments, Span: m.at, subject: m.where, name: m.what.in(a.arena), types: [2]types.Type{g}})
		}
	}
}

func seenClass(ts []types.Type, class string) bool {
	for _, t := range ts {
		if strings.EqualFold(t.Class(), class) {
			return true
		}
	}
	return false
}

func (a *Analyzer) bareGenerics(t types.Type, out []types.Type) []types.Type {
	switch t.Kind() {
	case types.KindNamed:
		if (t.Len() == 0 || a.readsAsIterable(t)) && t.Late() == types.Exact && a.genericsChecked(t.Class()) {
			if g, ok := a.classNamed(t.Class()); ok && generic(g.Decl()) {
				out = append(out, t)
			}
		}
		for i := range t.Len() {
			out = a.bareGenerics(t.At(i), out)
		}
	case types.KindUnion:
		for i := range t.NumAtoms() {
			if atom := t.Atom(i); !a.subsumed(t, atom) {
				out = a.bareGenerics(atom, out)
			}
		}
	case types.KindIntersection:
		for i := range t.Len() {
			out = a.bareGenerics(t.At(i), out)
		}
	case types.KindArray, types.KindIterable:
		out = a.bareGenerics(t.Key(), out)
		out = a.bareGenerics(t.Value(), out)
	case types.KindList:
		out = a.bareGenerics(t.Value(), out)
	case types.KindClassString:
		if of := t.Of(); !of.IsNil() {
			out = a.bareGenerics(of, out)
		}
	case types.KindShape, types.KindObjectShape:
		for i := range t.Len() {
			out = a.bareGenerics(t.At(i).Value(), out)
		}
	case types.KindCallable:
		for i := range t.Len() {
			out = a.bareGenerics(t.At(i).ParamType(), out)
		}
		if t.HasSignature() {
			out = a.bareGenerics(t.Return(), out)
		}
	case types.KindConditional:
		out = a.bareGenerics(t.Target(), out)
		out = a.bareGenerics(t.Then(), out)
		out = a.bareGenerics(t.Else(), out)
	}
	return out
}

func (a *Analyzer) subsumed(union, atom types.Type) bool {
	for i := range union.NumAtoms() {
		if a.subclassOf(atom, union.Atom(i)) {
			return true
		}
	}
	return false
}

func (a *Analyzer) subclassOf(atom, other types.Type) bool {
	return atom.Kind() == types.KindNamed && other.Kind() == types.KindNamed && !strings.EqualFold(other.Class(), atom.Class()) &&
		a.cb.Extends(atom.Class(), other.Class())
}

func (a *Analyzer) genericsChecked(class string) bool {
	if strings.EqualFold(class, token.TextTraversable) {
		return false
	}
	if a.features&FeatureCheckGenericIterableClasses == 0 && namedIn(iterableClasses[:], class) {
		return false
	}
	return a.features&FeatureCheckSkippedGenericClasses != 0 || !namedIn(skippedGenericClasses[:], class)
}

func namedIn(classes []string, name string) bool {
	return slices.ContainsFunc(classes, func(c string) bool { return strings.EqualFold(c, name) })
}

func (a *Analyzer) templateArguments(outOfBound Code, t types.Type, at ast.Span) {
	if t.IsNil() || !a.enabled.has(outOfBound) && !a.enabled.has(TemplateArgumentBelowLowerBound) {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	t.Walk(func(atom types.Type) bool {
		if atom.IsUnion() {
			a.typeBuf = a.appendCovered(a.typeBuf, atom)
			return true
		}
		if atom.Kind() != types.KindNamed || atom.Len() == 0 || a.readsAsIterable(atom) {
			return true
		}
		if slices.Contains(a.typeBuf[mark:], atom) {
			return false
		}
		g, ok := a.classNamed(atom.Class())
		if !ok {
			return true
		}
		for i := range min(atom.Len(), g.Decl().NumTemplates()) {
			tpl := g.Decl().Template(i)
			bound, arg := a.arena.Import(tpl.Bound()), atom.At(i)
			if _, inner, ok := arg.Projection(); ok {
				arg = inner
			}
			if arg.IsNil() || isUnknown(arg) && !arg.Explicit() {
				continue
			}
			given := a.conditionalsOf(arg, conditionSubjects{})
			if checkedBound(bound) && !a.check.Contains(a.expand(bound), a.expand(a.templateBounds(given))) {
				a.reportFormatted(outOfBound, at, []any{arg, atom, bound, tpl.Name(), g.Name()})
			}
			if lower := a.arena.Import(tpl.Lower()); checkedBound(lower) && !types.HasTemplate(given) && !a.check.Contains(a.expand(given), a.expand(lower)) {
				a.reportFormatted(TemplateArgumentBelowLowerBound, at, []any{arg, atom, lower, tpl.Name(), g.Name()})
			}
		}
		return true
	})
}

func (a *Analyzer) appendCovered(dst []types.Type, union types.Type) []types.Type {
	for i := range union.NumAtoms() {
		atom := union.Atom(i)
		for j := range union.NumAtoms() {
			if other := union.Atom(j); i != j && atom.Kind() == types.KindNamed && other.Kind() == types.KindNamed && a.check.Contains(other, atom) && (j < i || !a.check.Contains(atom, other)) {
				dst = append(dst, atom)
				break
			}
		}
	}
	return dst
}

func checkedBound(bound types.Type) bool {
	return !isUnknown(bound) && !types.HasTemplate(bound)
}

func (a *Analyzer) memberTemplateBounds(m codex.Member, in codex.Class, at ast.Span) {
	var look codex.Lookup
	declares := false
	if in != (codex.Class{}) && m.Kind() == symbols.Method && m.Origin() == codex.Declared {
		look, declares = in.Method(m.Name())
		declares = declares && look.Member() == m
	}
	bounded := func(doc types.Type) {
		if declares {
			doc = look.InClass(a.arena, doc)
		} else {
			doc = a.arena.Import(doc)
		}
		a.templateArguments(TemplateArgumentOutOfBound, doc, at)
	}
	for p := range m.Params() {
		bounded(p.DocType())
	}
	bounded(m.DocType())
	for _, t := range taggedTypes(m) {
		bounded(t)
	}
}

func (a *Analyzer) memberTemplateArguments(m codex.Member, at ast.Span) {
	for p := range m.Params() {
		a.typeArguments(p.DocType(), at)
	}
	a.typeArguments(m.DocType(), at)
	a.templateTypeArguments(m.Templates(), at)
	for _, t := range taggedTypes(m) {
		a.typeArguments(t, at)
	}
}

func (a *Analyzer) templateTypeArguments(templates iter.Seq[codex.Template], at ast.Span) {
	for t := range templates {
		for _, part := range [...]types.Type{t.Bound(), t.Default()} {
			a.typeArguments(part, at)
			a.templateArguments(TemplateArgumentOutOfBound, part, at)
		}
	}
}

func assertedParameter(m codex.Member, target string) bool {
	if target == token.TextThis {
		return m.Kind() == symbols.Method && m.Flags()&symbols.Static == 0
	}
	for p := range m.Params() {
		if p.Name() == target {
			return true
		}
	}
	return false
}

func (a *Analyzer) typeArguments(t types.Type, at ast.Span) {
	a.excessTypeArguments(ExcessTypeArguments, t, at)
	a.callSiteVariances(t, at)
	a.lessTypeArguments(IncompleteTypeArguments, t, at)
}

func (a *Analyzer) callSiteVariances(t types.Type, at ast.Span) {
	if t.IsNil() || !a.enabled.has(InvalidCallSiteVariance) {
		return
	}
	t.Walk(func(atom types.Type) bool {
		if atom.Kind() != types.KindNamed {
			return true
		}
		for i := range atom.Len() {
			a.callSiteVariance(atom, i, at)
		}
		return true
	})
}

func (a *Analyzer) callSiteVariance(named types.Type, i int, at ast.Span) {
	given, inner, projected := named.At(i).Projection()
	if !projected || inner.IsNil() {
		return
	}
	g, ok := a.classNamed(named.Class())
	if !ok || i >= g.Decl().NumTemplates() {
		return
	}
	switch declared := g.Decl().Template(i); declared.Variance() {
	case types.Invariant:
	case given:
		if i > 0 || !strings.EqualFold(g.Name(), token.TextReflectionClass) {
			a.breach(InvalidCallSiteVariance, at, msgVarianceRedundant, named.At(i), named, declared.Name(), g.Name())
		}
	default:
		a.breach(InvalidCallSiteVariance, at, msgVarianceConflict, named.At(i), named, varianceNames[declared.Variance()], declared.Name(), g.Name())
	}
}

func (a *Analyzer) ancestorVariance(named types.Type, tag string, at ast.Span) {
	if !a.enabled.has(InvalidCallSiteVariance) {
		return
	}
	for i := range named.Len() {
		if _, _, projected := named.At(i).Projection(); projected {
			a.breach(InvalidCallSiteVariance, at, msgVarianceNotAllowed, named.At(i), named, tag)
		}
	}
}

func (a *Analyzer) conflictingArguments(decl codex.ClassLike, at ast.Span) {
	if !a.enabled.has(ConflictingTemplateArguments) {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for h := range decl.Inherits() {
		if h.NumArgs() > 0 && a.directAncestor(decl, h) {
			a.typeBuf = append(a.typeBuf, a.ancestor(h))
		}
	}
	routes := a.typeBuf[mark:]
	for i, route := range routes {
		for _, other := range routes[:i] {
			a.conflictingRoutes(decl, other, route, at)
		}
	}
}

func (a *Analyzer) directAncestor(decl codex.ClassLike, h codex.Inherit) bool {
	if h.Kind() == codex.InheritExtends && decl.Kind() != symbols.Interface {
		return strings.EqualFold(decl.Parent(), h.Name())
	}
	if parent, ok := a.classNamed(decl.Parent()); ok && parent.Extends(h.Name()) {
		return false
	}
	declared := false
	for name := range decl.Interfaces() {
		if strings.EqualFold(name, h.Name()) {
			declared = true
			continue
		}
		if other, ok := a.classNamed(name); ok && other.Extends(h.Name()) {
			return false
		}
	}
	return declared
}

func (a *Analyzer) ancestor(h codex.Inherit) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range h.NumArgs() {
		a.typeBuf = append(a.typeBuf, h.Arg(i))
	}
	return a.arena.Named(h.Name(), types.Exact, a.typeBuf[mark:]...)
}

func inherits(decl codex.ClassLike, h codex.Inherit) bool {
	if h.Kind() == codex.InheritUse {
		for name := range decl.Traits() {
			if strings.EqualFold(name, h.Name()) {
				return true
			}
		}
		return false
	}
	switch extends := h.Kind() == codex.InheritExtends; {
	case extends == (decl.Kind() == symbols.Interface):
		for name := range decl.Interfaces() {
			if strings.EqualFold(name, h.Name()) {
				return true
			}
		}
	case extends:
		return strings.EqualFold(decl.Parent(), h.Name())
	}
	return false
}

func (a *Analyzer) conflictingRoutes(decl codex.ClassLike, first, second types.Type, at ast.Span) {
	k, ok := a.classNamed(first.Class())
	if !ok {
		return
	}
	for ancestor := range k.Ancestors() {
		if ancestor.Kind() != symbols.Interface || ancestor.NumTemplates() == 0 || !a.cb.Extends(second.Class(), ancestor.Name()) {
			continue
		}
		x, _ := a.cb.Lift(a.arena, first, ancestor.Name())
		y, _ := a.cb.Lift(a.arena, second, ancestor.Name())
		for i := range min(x.Len(), y.Len(), ancestor.NumTemplates()) {
			if l, r := a.expand(x.At(i)), a.expand(y.At(i)); !types.Equal(l, r) {
				a.breach(ConflictingTemplateArguments, at, msgConflictingArgument, decl.Name(), ancestor.Template(i).Name(), ancestor.Name(), l, first, r, second)
			}
		}
	}
}

func (a *Analyzer) excessTypeArguments(excess Code, t types.Type, at ast.Span) {
	if t.IsNil() || !a.enabled.has(excess) {
		return
	}
	t.Walk(func(atom types.Type) bool {
		if atom.Kind() != types.KindNamed || atom.Len() == 0 {
			return true
		}
		g, ok := a.classNamed(atom.Class())
		if !ok {
			return true
		}
		templates := a.takesArguments(g)
		if atom.Len() > templates && (templates > 0 || atom.Len() > iterableArguments || !g.Extends(token.TextTraversable)) {
			a.reportFormatted(excess, at, []any{atom, atom.Len(), g.Name(), templates})
		}
		return true
	})
}

func (a *Analyzer) takesArguments(k codex.Class) int {
	templates := k.Decl().NumTemplates()
	a.showsTwin(k.Name())
	for _, e := range a.hooks.generics {
		templates = max(templates, e.TypeArguments(k))
	}
	return templates
}

func (a *Analyzer) classTemplateArguments(decl codex.ClassLike, contexts []codex.Class) {
	head := headOf(decl)
	for h := range decl.Inherits() {
		if h.NumArgs() > 0 {
			named, tag := a.ancestor(h), h.Kind().Tag().String()
			if a.readsAsIterable(named) {
				if a.enabled.has(InvalidAncestorType) {
					a.reportFormatted(InvalidAncestorType, head, []any{named, tag})
				}
				continue
			}
			if !inherits(decl, h) {
				continue
			}
			a.templateArguments(TemplateArgumentOutOfBound, named, head)
			a.typeArguments(named, head)
			a.ancestorVariance(named, tag, head)
			for arg := range h.Args() {
				a.docClasses(subject{class: decl.Name()}, arg, InvalidDocblockTag, head)
			}
		}
	}
	a.conflictingArguments(decl, head)
	a.templateTypeArguments(decl.Templates(), head)
	if decl.Kind() != symbols.Trait {
		for mixin := range decl.Mixins() {
			a.typeArguments(mixin, head)
			a.templateArguments(TemplateArgumentOutOfBound, mixin, head)
			if a.enabled.has(MissingTypeArguments) && objectsOnly(mixin) {
				a.typeGenerics(mixin, missingType{subject{name: decl.Name()}, place{tag: whereMixin}, head})
			}
			a.docClasses(subject{class: decl.Name()}, mixin, InvalidDocblockTag, head)
		}
	}
	for m := range decl.Members(a) {
		at := memberHead(m)
		if m.Origin() != codex.Declared {
			at = head
		}
		a.memberTemplateArguments(m, at)
		for _, in := range contexts {
			a.memberTemplateBounds(m, in, at)
		}
	}
}

func (a *Analyzer) aliasTemplateArguments(decl codex.ClassLike, contexts []codex.Class) {
	if len(contexts) == 0 {
		return
	}
	head := headOf(decl)
	for alias := range decl.Aliases() {
		if t := a.expand(alias.Type()); !alias.Imported() && !a.unexpandedAlias(t) {
			a.templateArguments(AliasTypeArgumentOutOfBound, t, head)
			a.excessTypeArguments(ExcessAliasTypeArguments, t, head)
			a.lessTypeArguments(IncompleteAliasTypeArguments, t, head)
			at := missingType{subject{name: decl.Name()}, place{tag: whereTypeAlias, name: alias.Name()}, head}
			a.iterableValues(t, at)
			if a.enabled.has(MissingTypeArguments) {
				a.typeGenerics(t, at)
			}
		}
	}
}

const iterableArguments = 2

func (a *Analyzer) readsAsIterable(named types.Type) bool {
	g, ok := a.classNamed(named.Class())
	if !ok || named.Len() > iterableArguments || !g.Extends(token.TextTraversable) {
		return false
	}
	templates := g.Decl().NumTemplates()
	return templates == 0 || named.Len() == 1 && templates > 1
}

func (a *Analyzer) lessTypeArguments(incomplete Code, t types.Type, at ast.Span) {
	if t.IsNil() || !a.enabled.has(incomplete) {
		return
	}
	t.Walk(func(atom types.Type) bool {
		if atom.Kind() == types.KindNamed && atom.Len() > 0 && !a.readsAsIterable(atom) {
			a.incompleteArguments(incomplete, atom, at)
		}
		return true
	})
}

func (a *Analyzer) incompleteArguments(incomplete Code, named types.Type, at ast.Span) {
	g, ok := a.classNamed(named.Class())
	if !ok {
		return
	}
	decl := g.Decl()
	required, given := 0, named.Len()
	for i := range decl.NumTemplates() {
		switch {
		case decl.Template(i).Default().IsNil():
			required++
		case i >= named.Len():
			given++
		}
	}
	if given >= required {
		return
	}
	names := make([]string, decl.NumTemplates())
	for i := range names {
		names[i] = decl.Template(i).Name()
	}
	a.reportFormatted(incomplete, at, []any{named, g.Name(), strings.Join(names, phpdoc.TextListSeparator)})
}
