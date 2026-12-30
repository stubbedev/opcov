package codex

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	errNotAClass = "%s does not name a class"
	AnyName      = token.TextNone
)

var docFlagOf = [...]DocFlags{
	phpdoc.TagDeprecated: Deprecated, phpdoc.TagInternal: Internal, phpdoc.TagFinal: Final,
	phpdoc.TagImmutable: Immutable, phpdoc.TagReadonly: Readonly, phpdoc.TagPure: Pure,
	phpdoc.TagConsistentConstructor: ConsistentConstructor, phpdoc.TagImpure: Impure,
	phpdoc.TagAllowPrivateMutation: AllowPrivateMutation, phpdoc.TagReadonlyAllowPrivateMutation: Readonly | AllowPrivateMutation,
	phpdoc.TagAllMethodsPure: AllMethodsPure, phpdoc.TagAllMethodsImpure: AllMethodsImpure,
	phpdoc.TagMutationFree: MutationFree,
}

var paramDocFlagOf = [...]struct {
	tag  phpdoc.TagKind
	flag ParamDocFlags
}{
	{phpdoc.TagParamImmediatelyInvokedCallable, ImmediatelyInvoked},
	{phpdoc.TagParamLaterInvokedCallable, LaterInvoked},
	{phpdoc.TagPureUnlessCallableIsImpure, PureUnlessCallableIsImpure},
	{phpdoc.TagPureUnlessParameterPassed, PureUnlessParameterPassed},
}

var prefixRank = [...]uint8{phpdoc.NoPrefix: 0, phpdoc.Phan: 1, phpdoc.Psalm: 2, phpdoc.PHPStan: 3}

var assertKinds = [...]struct {
	tag  phpdoc.TagKind
	kind AssertKind
}{{phpdoc.TagAssert, Asserts}, {phpdoc.TagAssertIfTrue, AssertsIfTrue}, {phpdoc.TagAssertIfFalse, AssertsIfFalse}}

type inheritTag struct {
	tag  phpdoc.TagKind
	kind InheritKind
}

var (
	useTag       = inheritTag{phpdoc.TagUse, InheritUse}
	inheritKinds = [...]inheritTag{
		{phpdoc.TagExtends, InheritExtends},
		{phpdoc.TagImplements, InheritImplements},
		useTag,
		{phpdoc.TagRequireExtends, InheritRequireExtends},
		{phpdoc.TagRequireImplements, InheritRequireImplements},
	}
)

func (k InheritKind) Tag() phpdoc.TagKind {
	for _, it := range inheritKinds {
		if it.kind == k {
			return it.tag
		}
	}
	return phpdoc.TagSealed
}

var pseudoProperties = [...]struct {
	tag    phpdoc.TagKind
	origin Origin
}{{phpdoc.TagProperty, PseudoProperty}, {phpdoc.TagPropertyRead, PseudoPropertyRead}, {phpdoc.TagPropertyWrite, PseudoPropertyWrite}}

func (s *scanner) parse(doc *phpdoc.Doc, at ast.Span) (*phpdoc.Doc, bool) {
	if at.End == at.Start {
		return nil, false
	}
	doc.Parse(s.src, at)
	return doc, true
}

func (s *scanner) statementDoc(doc *phpdoc.Doc, at ast.Span) (*phpdoc.Doc, bool) {
	doc, ok := s.parse(doc, at)
	if ok {
		for _, e := range doc.Errors {
			s.issue(e.Span, e.Message)
		}
	}
	return doc, ok
}

func docFlags(doc *phpdoc.Doc) DocFlags {
	var flags DocFlags
	for i := range doc.Tags {
		if k := doc.Tags[i].Kind; int(k) < len(docFlagOf) {
			flags |= docFlagOf[k]
		}
	}
	return flags
}

func positional(doc *phpdoc.Doc) symbols.Flags {
	for range doc.TagsOf(phpdoc.TagNoNamedArguments) {
		return symbols.Positional
	}
	return 0
}

func (s *scanner) paramDocFlags(doc *phpdoc.Doc, name string) ParamDocFlags {
	var flags ParamDocFlags
	for _, f := range paramDocFlagOf {
		for t := range doc.TagsOf(f.tag) {
			if t.VariableName(s.src) == name {
				flags |= f.flag
			}
		}
	}
	return flags
}

// BestTag gives the tag of a kind that says most: one with a prefix such as psalm- wins over one
// without. Pass AnyName for a tag of any variable.
func BestTag(doc *phpdoc.Doc, kind phpdoc.TagKind, src, variable string) (*phpdoc.Tag, bool) {
	var best *phpdoc.Tag
	for t := range doc.TagsOf(kind) {
		if t.Type.IsNil() || variable != AnyName && t.VariableName(src) != variable {
			continue
		}
		if best == nil || prefixRank[t.Prefix] > prefixRank[best.Prefix] {
			best = t
		}
	}
	return best, best != nil
}

func (s *scanner) docType(t phpdoc.Type) types.ID {
	out, err := s.arena.FromDoc(t, s)
	if err != nil {
		s.issue(t.Span(), err.Error())
		return 0
	}
	return out.ID()
}

func (s *scanner) typeOrMixed(t phpdoc.Type) types.Type {
	if t.IsNil() {
		return types.Type{}
	}
	if id := s.docType(t); id != 0 {
		return s.arena.Type(id)
	}
	return types.Type{}
}

type templateOwner struct {
	class  string
	member string
}

func (s *scanner) ownerText(o templateOwner) string {
	s.owner = append(s.owner[:0], o.class...)
	if o.class != token.TextNone && o.member != token.TextNone {
		s.owner = append(s.owner, token.TextDoubleColon...)
	}
	s.owner = append(s.owner, o.member...)
	return packed.Text(s.owner)
}

func ownedBy(owner string, o templateOwner) bool {
	if len(owner) < len(o.class) || !strings.EqualFold(owner[:len(o.class)], o.class) {
		return false
	}
	rest, ok := strings.CutPrefix(owner[len(o.class):], token.TextDoubleColon)
	return ok && rest == o.member
}

type templateDecl struct {
	name              string
	bound, lower, def phpdoc.Type
	variance          phpdoc.Variance
}

type CircularParts uint8

const (
	CircularBound CircularParts = 1 << iota
	CircularDefault
)

func (d templateDecl) boundType() phpdoc.Type   { return d.bound }
func (d templateDecl) defaultType() phpdoc.Type { return d.def }

type declaredTemplates struct {
	owner templateOwner
	decls []templateDecl
}

func (d declaredTemplates) circular(i int) CircularParts {
	var parts CircularParts
	if d.returnsTo(d.decls[i].name, d.decls[i].bound, templateDecl.boundType, len(d.decls)) {
		parts |= CircularBound
	}
	if d.returnsTo(d.decls[i].name, d.decls[i].def, templateDecl.defaultType, len(d.decls)) {
		parts |= CircularDefault
	}
	return parts
}

func (d declaredTemplates) returnsTo(name string, from phpdoc.Type, part func(templateDecl) phpdoc.Type, steps int) bool {
	switch from.Kind() {
	case phpdoc.KindName:
		if from.Text() == name {
			return true
		}
		i := d.index(from.Text())
		return i >= 0 && steps > 1 && d.returnsTo(name, part(d.decls[i]), part, steps-1)
	case phpdoc.KindNullable:
		return d.returnsTo(name, from.Inner(), part, steps)
	case phpdoc.KindUnion, phpdoc.KindIntersection:
		for e := range from.Elems() {
			if d.returnsTo(name, e, part, steps) {
				return true
			}
		}
	}
	return false
}

func (d declaredTemplates) index(name string) int {
	return slices.IndexFunc(d.decls, func(t templateDecl) bool { return t.name == name })
}

func (s *scanner) templates(doc *phpdoc.Doc, o templateOwner, into *[]named) list {
	for t := range doc.TagsOf(phpdoc.TagTemplate) {
		s.declaring.decls = append(s.declaring.decls, templateDecl{t.Ident.Text(s.src), t.Bound, t.Lower, t.Default, t.Variance})
	}
	return s.declareTemplates(o, into)
}

func (s *scanner) declareTemplates(o templateOwner, into *[]named) list {
	first := len(s.f.templates)
	s.declaring.owner = o
	for i, d := range s.declaring.decls {
		s.template(d, s.declaring.circular(i), o, into)
	}
	s.declaring.decls = s.declaring.decls[:0]
	return s.since(first, len(s.f.templates))
}

func (s *scanner) declaredTemplates(decls phpdoc.Type, o templateOwner, into *[]named) list {
	for d := range decls.Elems() {
		s.declaring.decls = append(s.declaring.decls, templateDecl{d.Text(), d.Bound(), d.Lower(), d.Default(), phpdoc.Invariant})
	}
	return s.declareTemplates(o, into)
}

func (s *scanner) template(d templateDecl, circular CircularParts, o templateOwner, into *[]named) {
	bound := s.typeOrMixed(d.bound)
	*into = append(*into, named{d.name, s.arena.Template(d.name, s.ownerText(o), bound)})
	s.f.templates = append(s.f.templates, templateRecord{
		name: s.intern(d.name), bound: bound.ID(), lower: s.typeOrMixed(d.lower).ID(), def: s.typeOrMixed(d.def).ID(),
		variance: types.Variance(d.variance), circular: circular,
	})
}

func (s *scanner) aliases(doc *phpdoc.Doc) list {
	for t := range doc.TypeAliases() {
		name := t.Ident.Text(s.src)
		s.scope.aliases = append(s.scope.aliases, named{name, s.arena.Alias(s.scope.self, name)})
	}
	imported := len(s.scope.aliases)
	s.scope.aliases = s.importedAliases(doc, s.scope.aliases)
	first := len(s.f.aliases)
	defer func() { s.scope.fnTemplates = s.scope.fnTemplates[:0] }()
	for t := range doc.TypeAliases() {
		name := t.Ident.Text(s.src)
		s.scope.fnTemplates = s.scope.fnTemplates[:0]
		templates := s.declaredTemplates(t.Templates, templateOwner{class: s.scope.self, member: name}, &s.scope.fnTemplates)
		s.f.aliases = append(s.f.aliases, aliasRecord{name: s.intern(name), typ: s.aliased(t).ID(), templates: templates})
	}
	for _, a := range s.scope.aliases[imported:] {
		s.f.aliases = append(s.f.aliases, aliasRecord{name: s.intern(a.name), typ: a.typ.ID(), imported: true})
	}
	return s.since(first, len(s.f.aliases))
}

func (s *scanner) aliased(t *phpdoc.Tag) types.Type {
	if t.Flags&phpdoc.TagInvalid != 0 {
		return s.arena.Mixed(types.MixedAny)
	}
	return s.typeOrMixed(t.Type)
}

func (s *scanner) importedAliases(doc *phpdoc.Doc, into []named) []named {
	for t := range doc.TagsOf(phpdoc.TagImportType) {
		from := s.typeOrMixed(t.From)
		if from.Kind() != types.KindNamed {
			s.issue(t.From.Span(), fmt.Sprintf(errNotAClass, t.From.Text()))
			continue
		}
		name, local := t.Ident.Text(s.src), t.Ident.Text(s.src)
		if t.Alias.End > t.Alias.Start {
			local = t.Alias.Text(s.src)
		}
		into = append(into, named{local, s.arena.Alias(from.Class(), name)})
	}
	return into
}

func (s *scanner) functionAliases(doc *phpdoc.Doc, owner uint32) {
	s.scope.fnAliases = s.importedAliases(doc, s.scope.fnAliases)
	imported, declared := len(s.scope.fnAliases), 0
	for t := range doc.TypeAliases() {
		s.scope.fnAliases = append(s.scope.fnAliases, named{name: t.Ident.Text(s.src)})
		declared++
	}
	for pass := range declared {
		i := imported
		for t := range doc.TypeAliases() {
			if pass == declared-1 {
				s.scope.fnAliases[i].typ = s.aliased(t)
			} else if resolved, err := s.arena.FromDoc(t.Type, s); err == nil {
				s.scope.fnAliases[i].typ = resolved
			}
			i++
		}
	}
	for _, a := range s.scope.fnAliases {
		s.f.fnAliases = append(s.f.fnAliases, functionAliasRecord{owner: owner, name: s.intern(a.name), typ: a.typ.ID()})
	}
}

func (s *scanner) inherit(doc *phpdoc.Doc, k inheritTag) {
	for t := range doc.TagsOf(k.tag) {
		named := s.typeOrMixed(t.Type)
		if named.Kind() != types.KindNamed {
			s.issue(t.Type.Span(), fmt.Sprintf(errNotAClass, t.Type.Text()))
			continue
		}
		args := len(s.f.ids)
		for arg := range named.Elems() {
			s.f.ids = append(s.f.ids, arg.ID())
		}
		s.f.inherits = append(s.f.inherits, inheritRecord{name: s.intern(named.Class()), args: s.since(args, len(s.f.ids)), kind: k.kind})
	}
}

func (s *scanner) sealed(doc *phpdoc.Doc) {
	for t := range doc.TagsOf(phpdoc.TagSealed) {
		for atom := range s.typeOrMixed(t.Type).Atoms() {
			if atom.Kind() != types.KindNamed {
				s.issue(t.Type.Span(), fmt.Sprintf(errNotAClass, atom))
				continue
			}
			s.f.inherits = append(s.f.inherits, inheritRecord{name: s.intern(atom.Class()), kind: InheritSealed})
		}
	}
}

func (s *scanner) typeTags(doc *phpdoc.Doc, kind phpdoc.TagKind) list {
	first := len(s.f.ids)
	for t := range doc.TagsOf(kind) {
		if id := s.docType(t.Type); id != 0 {
			s.f.ids = append(s.f.ids, id)
		}
	}
	return s.since(first, len(s.f.ids))
}

func (s *scanner) assertions(doc *phpdoc.Doc) list {
	first := len(s.f.asserts)
	for _, k := range assertKinds {
		for t := range doc.TagsOf(k.tag) {
			id := s.docType(t.Type)
			if id == 0 {
				continue
			}
			s.f.asserts = append(s.f.asserts, assertRecord{
				target: s.intern(t.VariableName(s.src)), member: s.intern(t.Member.Text(s.src)), typ: id, kind: k.kind,
				negated: t.Flags&phpdoc.TagNegated != 0, equality: t.Flags&phpdoc.TagEquality != 0, call: t.Flags&phpdoc.TagMethodCall != 0,
			})
		}
	}
	return s.since(first, len(s.f.asserts))
}

func (s *scanner) pseudoMembers(doc *phpdoc.Doc) {
	for _, p := range pseudoProperties {
		for t := range doc.TagsOf(p.tag) {
			s.f.members = append(s.f.members, memberRecord{
				kind: symbols.Property, name: s.intern(t.VariableName(s.src)), span: t.Span, nameSpan: t.Variable,
				docType: s.docType(t.Type), origin: p.origin,
			})
		}
	}
	for t := range doc.TagsOf(phpdoc.TagMethod) {
		s.pseudoMethod(t)
	}
}

func (s *scanner) pseudoMethod(t *phpdoc.Tag) {
	name := t.Ident.Text(s.src)
	r := memberRecord{kind: symbols.Method, name: s.intern(name), span: t.Span, nameSpan: t.Ident, origin: PseudoMethod}
	if t.Flags&phpdoc.TagStatic != 0 {
		r.flags |= symbols.Static
	}
	s.scope.fnTemplates = s.scope.fnTemplates[:0]
	defer func() { s.scope.fnTemplates = s.scope.fnTemplates[:0] }()
	if !t.Templates.IsNil() {
		templates := s.declaredTemplates(t.Templates, templateOwner{class: s.scope.self, member: name}, &s.scope.fnTemplates)
		r.signature = s.signed(signatureRecord{templates: templates})
	}
	first := len(s.f.params)
	for p := range t.Type.Elems() {
		param := paramRecord{name: s.intern(p.Name().VariableName()), span: p.Span()}
		if inner := p.Inner(); !inner.IsNil() {
			param.docType = s.docType(inner)
		}
		if p.DefaultsToNull() && param.docType != 0 {
			param.docType = s.arena.Union(s.arena.Type(param.docType), s.arena.Null()).ID()
		}
		for _, f := range [...]struct {
			set  bool
			flag symbols.Flags
		}{{p.ByRef(), symbols.ByRef}, {p.Variadic(), symbols.Variadic | symbols.Optional}, {p.Optional(), symbols.Optional}} {
			if f.set {
				param.flags |= f.flag
			}
		}
		s.f.params = append(s.f.params, param)
	}
	r.params = s.since(first, len(s.f.params))
	if ret := t.Type.Return(); !ret.IsNil() {
		r.docType = s.docType(ret)
	}
	s.f.members = append(s.f.members, r)
}

func (s *scanner) Class(name string, at uint32) string { return s.names.Class(name, at) }

func (s *scanner) Imported(name string, at uint32) (string, bool) {
	return s.names.Imported(names.Class, name, at)
}

func (s *scanner) Self() string { return s.scope.self }

func (s *scanner) Parent(a *types.Arena) (types.Type, bool) {
	return s.source().In.ParentType(a)
}

func (s *scanner) Template(name string) (types.Type, bool) {
	for _, group := range [...][]named{s.scope.fnTemplates, s.scope.templates} {
		if t, ok := find(group, name); ok {
			return t, true
		}
	}
	if s.declaring.index(name) >= 0 {
		return s.arena.Template(name, s.ownerText(s.declaring.owner), types.Type{}), true
	}
	return types.Type{}, false
}

func (s *scanner) Alias(name string) (types.Type, bool) {
	for _, group := range [...][]named{s.scope.fnAliases, s.scope.aliases} {
		if t, ok := find(group, name); ok && !t.IsNil() {
			return t, true
		}
	}
	return types.Type{}, false
}

func find(group []named, name string) (types.Type, bool) {
	for _, n := range slices.Backward(group) {
		if n.name == name {
			return n.typ, true
		}
	}
	return types.Type{}, false
}
