package analyzer

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgAliasNamesClass       = "type alias %s of %s has the name of the %s %s"
	msgAliasRepeatsImport    = "type alias %s of %s has the name of an alias it imports"
	msgAliasName             = "%s cannot be the name of a type alias"
	msgAliasShadowsTemplate  = "type alias %s of %s shadows @template %s"
	msgAliasTemplateShadows  = "template %s of type alias %s shadows @template %s of %s"
	msgAliasOfClassTemplate  = "type alias %s, imported from %s, uses its @template %s, which means only its bound here"
	msgInvalidAlias          = "type alias %s of %s has no valid type"
	msgUnresolvableAliasType = "type alias %s of %s has a type no value can have"
)

type aliasTags struct {
	a         *Analyzer
	doc       ast.Span
	owner     subject
	at        ast.Span
	fn        *function
	templates []codex.Template
	function  bool
	used      bool
	imported  []string
}

func (a *Analyzer) classAliasTags(k codex.Class, doc ast.Span, used bool) {
	if !a.reports(codes(InvalidTypeAlias)) || !a.definesAliases(doc) {
		return
	}
	t := aliasTags{a: a, doc: doc, owner: subject{name: k.Name()}, at: headOf(k.Decl()), fn: &function{class: k, inClass: true}, templates: slices.Collect(k.Decl().Templates()), used: used}
	t.check()
}

func (a *Analyzer) definesAliases(doc ast.Span) bool {
	return strings.Contains(doc.Text(a.src.Text), phpdoc.TextTypeAliasEnd)
}

func (a *Analyzer) functionAliasTags(m codex.Member, class codex.Class, doc ast.Span) {
	if !a.reports(codes(InvalidTypeAlias, UndefinedTypeAlias, NonExistentClass)) || !a.definesAliases(doc) {
		return
	}
	fn := &function{member: m, class: class, inClass: class != (codex.Class{})}
	t := aliasTags{a: a, doc: doc, owner: subject{name: m.Name()}, at: memberHead(m), fn: fn, templates: slices.Collect(m.Templates()), function: true, used: true}
	if fn.inClass {
		t.owner.class = class.Name()
		t.templates = slices.AppendSeq(t.templates, class.Decl().Templates())
	}
	t.check()
}

func (t *aliasTags) check() {
	t.a.doc.Parse(t.a.src.Text, t.doc)
	for tag := range t.a.doc.TagsOf(phpdoc.TagImportType) {
		t.importing(tag)
	}
	for tag := range t.a.doc.TagsOf(phpdoc.TagTypeAlias) {
		t.declaring(tag)
	}
}

func (t *aliasTags) resolve(doc phpdoc.Type) (types.Type, bool) {
	out, err := t.a.arena.FromDoc(doc, docScope{t.a.src.Names, t.a.src.In, t.fn, t.a.arena, nil})
	return out, err == nil
}

func (t *aliasTags) importing(tag *phpdoc.Tag) {
	a := t.a
	named, ok := t.resolve(tag.From)
	if !ok || named.Kind() != types.KindNamed {
		return
	}
	from, known := a.classNamed(named.Class())
	if !known {
		if t.function {
			a.missingImport(named.Class(), t.at)
		}
		return
	}
	name := tag.Ident.Text(a.src.Text)
	alias, declared := from.Decl().Alias(name)
	if !declared {
		if t.function {
			a.breach(UndefinedTypeAlias, t.at, msgUndefinedTypeAlias, from.Name(), name)
		}
		return
	}
	at := tag.Ident
	if tag.Alias.End > tag.Alias.Start {
		at = tag.Alias
	}
	local := at.Text(a.src.Text)
	if t.namesClass(local, at) || at == tag.Alias && t.invalidName(local) {
		return
	}
	t.imported = append(t.imported, local)
	t.shadows(local)
	if a.features&FeatureReportImportedTemplates == 0 || t.function && t.fn.inClass && from == t.fn.class {
		return
	}
	for template := range from.Decl().Templates() {
		if _, renamed := from.Decl().Alias(template.Name()); !renamed && usesTemplate(alias.Type(), template.Name(), from.Name()) {
			a.breach(InvalidTypeAlias, t.at, msgAliasOfClassTemplate, local, from.Name(), template.Name())
		}
	}
}

func usesTemplate(t types.Type, template, owner string) bool {
	found := false
	t.Walk(func(atom types.Type) bool {
		found = found || isTemplate(atom) && atom.Name() == template && atom.Owner() == owner
		return !found
	})
	return found
}

func (t *aliasTags) declaring(tag *phpdoc.Tag) {
	a := t.a
	name := tag.Ident.Text(a.src.Text)
	if slices.Contains(t.imported, name) {
		a.breach(InvalidTypeAlias, t.at, msgAliasRepeatsImport, name, t.owner)
		return
	}
	if t.namesClass(name, tag.Ident) || t.invalidName(name) {
		return
	}
	t.shadows(name)
	for own := range tag.Templates.Elems() {
		if t.template(own.Text()) {
			a.breach(InvalidTypeAlias, t.at, msgAliasTemplateShadows, own.Text(), name, own.Text(), t.owner)
		}
	}
	if tag.Templates.Len() > 0 {
		return
	}
	typ, ok := t.resolve(tag.Type)
	if !ok || a.misappliedOperator(typ) {
		a.breach(InvalidTypeAlias, t.at, msgInvalidAlias, name, t.owner)
		return
	}
	if t.used && a.contradicts(typ) {
		a.breach(InvalidTypeAlias, t.at, msgUnresolvableAliasType, name, t.owner)
	}
	if t.function && a.enabled.has(NonExistentClass) {
		a.typeClasses(t.owner, t.at, types.Type{}, typ, InvalidDocblockTag)
	}
}

func (t *aliasTags) template(name string) bool {
	return slices.ContainsFunc(t.templates, func(template codex.Template) bool { return template.Name() == name })
}

func (t *aliasTags) shadows(alias string) {
	if t.function && t.template(alias) {
		t.a.breach(InvalidTypeAlias, t.at, msgAliasShadowsTemplate, alias, t.owner, alias)
	}
}

func (t *aliasTags) namesClass(alias string, at ast.Span) bool {
	k, ok := t.a.classNamed(t.a.src.Names.Class(alias, at.Start))
	if ok {
		t.a.breach(InvalidTypeAlias, t.at, msgAliasNamesClass, alias, t.owner, k.Decl().Kind(), k.Name())
	}
	return ok
}

func (t *aliasTags) invalidName(alias string) bool {
	invalid := phpdoc.NamesNonObject(alias)
	if invalid {
		t.a.breach(InvalidTypeAlias, t.at, msgAliasName, alias)
	}
	return invalid
}

func (a *Analyzer) misappliedOperator(t types.Type) bool {
	found := false
	t.Walk(func(atom types.Type) bool {
		if found || atom.Kind() != types.KindOperator || atom.Len() == 0 {
			return !found
		}
		switch operand := a.expand(a.arena.Import(atom.At(0))); atom.Operator() {
		case types.KeyOf, types.ValueOf:
			found = a.allOf(operand, isScalar)
		case types.IntMask, types.IntMaskOf:
			for bits := range atom.Elems() {
				found = found || !a.allOf(a.expand(a.arena.Import(bits)), isIntLit)
			}
		case types.OffsetOf:
			key := a.expand(a.arena.Import(atom.At(1)))
			found = operand.Kind() == types.KindShape && literalKey(key) && a.offsetPresence(operand, key) == absent
		}
		return !found
	})
	return found
}

func (a *Analyzer) contradicts(t types.Type) bool {
	found := false
	t.Walk(func(atom types.Type) bool {
		switch atom.Kind() {
		case types.KindInt:
			r := atom.Range()
			found = found || r.HasMin && r.HasMax && r.Min > r.Max
		case types.KindIntersection:
			found = found || !a.mergesShapes(atom) && a.disjoint(atom.Elems())
		case types.KindClassString:
			of := atom.Of()
			found = found || !of.IsNil() && !a.namesObjects(of)
		}
		return !found
	})
	return found
}

func (a *Analyzer) namesObjects(t types.Type) bool {
	t = a.expand(a.templateBounds(a.arena.Import(t)))
	return isUnknown(t) || a.allOf(t, func(atom types.Type) bool {
		return isObject(atom) || onlyClosure(atom) || unresolved(atom)
	})
}

func (a *Analyzer) disjoint(parts iter.Seq[types.Type]) bool {
	var met types.Type
	for part := range parts {
		part = a.expand(a.arena.Import(part))
		switch {
		case !met.IsNil():
			met = a.check.Intersect(a.arena, met, part)
		default:
			met = part
		}
		if met.Kind() == types.KindNever {
			return true
		}
	}
	return false
}
