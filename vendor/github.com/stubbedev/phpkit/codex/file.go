package codex

import (
	"iter"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type DocFlags uint16

const (
	Deprecated DocFlags = 1 << iota
	Internal
	Final
	Immutable
	Readonly
	Pure
	ConsistentConstructor
	Impure
	NoDiscard
	AllowPrivateMutation
	AllMethodsPure
	AllMethodsImpure
	MutationFree
	Commented
	ReadsStateOnly
	ReturnTypeWillChange
)

type ParamDocFlags uint16

const (
	ImmediatelyInvoked ParamDocFlags = 1 << iota
	LaterInvoked
	PureUnlessCallableIsImpure
	PureUnlessParameterPassed
	TypedByProperty
	KeptByReference
	KeptUntyped
)

type BodyFlags uint32

const (
	ReadsArguments BodyFlags = 1 << iota
	WritesThis
	WritesAnyProperty
	RunsOutside
	ImpureGetHook
	ThrowingGetHook
	ThrowingSetHook
	LetsThisOut
	VoidThrowsGetHook
	VoidThrowsSetHook
	WritesUnnamed
	HookedProperty
	ReturnsThis
	HandsThisOut
	CallsNamedClass
	LendsToCalls
	GetHook
	SetHook
	FinalGetHook
	FinalSetHook
	RefGetHook
	WeaklyPure
	MalformedDoc
	AbstractGetHook
	AbstractSetHook
	OnlyReads
	StatesWritingThis
	Throws
)

const statedEffects = WeaklyPure | StatesWritingThis

const writesUnnamed = WritesAnyProperty | WritesUnnamed

type Origin uint8

const (
	Declared Origin = iota
	PseudoProperty
	PseudoPropertyRead
	PseudoPropertyWrite
	PseudoMethod
)

type AssertKind uint8

const (
	Asserts AssertKind = iota
	AssertsIfTrue
	AssertsIfFalse
)

type InheritKind uint8

const (
	InheritExtends InheritKind = iota
	InheritImplements
	InheritUse
	InheritRequireExtends
	InheritRequireImplements
	InheritSealed
)

type text struct {
	at     uint32
	length uint32
}

type list struct {
	first uint32
	count uint32
}

type classRecord struct {
	name        text
	parent      text
	interfaces  list
	traits      list
	templates   list
	inherits    list
	mixins      list
	aliases     list
	adaptations list
	attributes  list
	members     list
	backing     types.ID
	span        ast.Span
	nameSpan    ast.Span
	docFlags    DocFlags
	flags       symbols.Flags
	allows      Capabilities
	kind        symbols.ClassKind
	templating  Templating
}

type memberRecord struct {
	name          text
	params        list
	attributes    list
	signature     uint32
	native        types.ID
	docType       types.ID
	value         types.ID
	span          ast.Span
	nameSpan      ast.Span
	kind          symbols.MemberKind
	visibility    symbols.Visibility
	setVisibility symbols.Visibility
	origin        Origin
	flags         symbols.Flags
	docFlags      DocFlags
	body          uint32
	bodyFlags     BodyFlags
}

type bodyRecord struct {
	writes       list
	replaces     list
	calls        list
	lambdaWrites list
	lambdaCalls  list
	parentCalls  list
	lent         list
	chained      list
	handed       list
}

var noBody bodyRecord

type signatureRecord struct {
	templates list
	throws    list
	asserts   list
	selfOut   types.ID
	ifThisIs  types.ID
	allows    Capabilities
	_         [2]uint8
}

type paramRecord struct {
	name        text
	native      types.ID
	docType     types.ID
	out         types.ID
	closureThis types.ID
	def         types.ID
	span        ast.Span
	flags       symbols.Flags
	docFlags    ParamDocFlags
}

type templateRecord struct {
	name     text
	bound    types.ID
	lower    types.ID
	def      types.ID
	variance types.Variance
	circular CircularParts
	_        [2]uint8
}

type inheritRecord struct {
	name text
	args list
	kind InheritKind
	_    [3]uint8
}

type aliasRecord struct {
	name      text
	typ       types.ID
	templates list
	imported  bool
	_         [3]uint8
}

type functionAliasRecord struct {
	owner uint32
	name  text
	typ   types.ID
}

type attributeRecord struct {
	name text
	args types.ID
}

type adaptationRecord struct {
	trait      text
	method     text
	alias      text
	insteadOf  list
	visibility symbols.Visibility
	changes    bool
	final      bool
	_          uint8
}

type assertRecord struct {
	target   text
	member   text
	typ      types.ID
	kind     AssertKind
	negated  bool
	equality bool
	call     bool
}

type constantRecord struct {
	name     text
	value    types.ID
	docType  types.ID
	span     ast.Span
	nameSpan ast.Span
	docFlags DocFlags
	_        [2]uint8
}

type issueRecord struct {
	message text
	span    ast.Span
}

type records struct {
	classes     []classRecord
	members     []memberRecord
	params      []paramRecord
	templates   []templateRecord
	inherits    []inheritRecord
	aliases     []aliasRecord
	adaptations []adaptationRecord
	attributes  []attributeRecord
	handed      []handedRecord
	asserts     []assertRecord
	functions   []memberRecord
	constants   []constantRecord
	issues      []issueRecord
	names       []text
	ids         []types.ID
	signatures  []signatureRecord
	bodies      []bodyRecord
	fnAliases   []functionAliasRecord
	strictTypes bool
}

type section[T any] list

func sectionAt[T any](at *uint32, count uint32) section[T] {
	s := section[T]{first: *at, count: count}
	*at += uint32(packed.Size[T](count))
	return s
}

func (s section[T]) of(body []byte) []T { return packed.At[T](body, s.first, s.count) }

type sections struct {
	templates   section[templateRecord]
	inherits    section[inheritRecord]
	aliases     section[aliasRecord]
	adaptations section[adaptationRecord]
	attributes  section[attributeRecord]
	asserts     section[assertRecord]
	constants   section[constantRecord]
	issues      section[issueRecord]
	names       section[text]
	handed      section[handedRecord]
	ids         section[types.ID]
	fnAliases   section[functionAliasRecord]
}

type File struct {
	classes    []classRecord
	members    []memberRecord
	params     []paramRecord
	functions  []memberRecord
	signatures []signatureRecord
	bodies     []bodyRecord
	sections
	arena       types.Arena
	body        []byte
	path        string
	text        string
	version     token.Version
	mode        lexer.Mode
	strictTypes bool
}

func (f *File) templates() []templateRecord { return f.sections.templates.of(f.body) }

func (f *File) inherits() []inheritRecord { return f.sections.inherits.of(f.body) }

func (f *File) aliases() []aliasRecord { return f.sections.aliases.of(f.body) }

func (f *File) adaptations() []adaptationRecord { return f.sections.adaptations.of(f.body) }

func (f *File) attributes() []attributeRecord { return f.sections.attributes.of(f.body) }

func (f *File) asserts() []assertRecord { return f.sections.asserts.of(f.body) }

func (f *File) constants() []constantRecord { return f.sections.constants.of(f.body) }

func (f *File) issues() []issueRecord { return f.sections.issues.of(f.body) }

func (f *File) names() []text { return f.sections.names.of(f.body) }

func (f *File) handed() []handedRecord { return f.sections.handed.of(f.body) }

func (f *File) ids() []types.ID { return f.sections.ids.of(f.body) }

func (f *File) fnAliases() []functionAliasRecord { return f.sections.fnAliases.of(f.body) }

func (f *File) records() records {
	return records{
		classes:     f.classes,
		members:     f.members,
		params:      f.params,
		templates:   f.templates(),
		inherits:    f.inherits(),
		aliases:     f.aliases(),
		adaptations: f.adaptations(),
		attributes:  f.attributes(),
		asserts:     f.asserts(),
		functions:   f.functions,
		constants:   f.constants(),
		issues:      f.issues(),
		names:       f.names(),
		handed:      f.handed(),
		ids:         f.ids(),
		signatures:  f.signatures,
		bodies:      f.bodies,
		fnAliases:   f.fnAliases(),
		strictTypes: f.strictTypes,
	}
}

func (f *File) str(t text) string { return f.text[t.at : t.at+t.length] }

func (f *File) typ(id types.ID) types.Type {
	if id == 0 {
		return types.Type{}
	}
	return f.arena.Type(id)
}

func span[V any](l list, view func(i uint32) V) iter.Seq[V] {
	return func(yield func(V) bool) {
		for i := l.first; i < l.first+l.count; i++ {
			if !yield(view(i)) {
				return
			}
		}
	}
}

func all[V any](n int, view func(i uint32) V) iter.Seq[V] {
	return span(list{count: uint32(n)}, view)
}

func (f *File) nameList(l list) iter.Seq[string] {
	return span(l, func(i uint32) string { return f.str(f.names()[i]) })
}

func (f *File) nameLists(yield func(string) bool, lists ...list) {
	for _, l := range lists {
		for _, name := range cut(f.names(), l) {
			if !yield(f.str(name)) {
				return
			}
		}
	}
}

func (f *File) typeList(l list) iter.Seq[types.Type] {
	return span(l, func(i uint32) types.Type { return f.typ(f.ids()[i]) })
}

func (f *File) Arena() *types.Arena { return &f.arena }

func (f *File) Path() string { return f.path }

func (f *File) StrictTypes() bool { return f.strictTypes }

func (f *File) Classes() iter.Seq[ClassLike] {
	return func(yield func(ClassLike) bool) {
		for i := range f.classes {
			if !yield(ClassLike{f, uint32(i)}) {
				return
			}
		}
	}
}

func (f *File) Functions() iter.Seq[Member] {
	return all(len(f.functions), func(i uint32) Member { return Member{f, i, fileFunctions} })
}

func (f *File) Constants() iter.Seq[Constant] {
	return all(int(f.sections.constants.count), func(i uint32) Constant { return Constant{f, i} })
}

func (f *File) Issues() iter.Seq[Issue] {
	return all(int(f.sections.issues.count), func(i uint32) Issue { return Issue{f, i} })
}

type ClassLike struct {
	f *File
	i uint32
}

func (c ClassLike) r() *classRecord { return &c.f.classes[c.i] }

func (c ClassLike) File() *File                  { return c.f }
func (c ClassLike) Name() string                 { return c.f.str(c.r().name) }
func (c ClassLike) Kind() symbols.ClassKind      { return c.r().kind }
func (c ClassLike) Flags() symbols.Flags         { return c.r().flags }
func (c ClassLike) Doc() DocFlags                { return c.r().docFlags }
func (c ClassLike) Capabilities() Capabilities   { return c.r().allows }
func (c ClassLike) Templating() Templating       { return c.r().templating }
func (c ClassLike) Span() ast.Span               { return c.r().span }
func (c ClassLike) NameSpan() ast.Span           { return c.r().nameSpan }
func (c ClassLike) Parent() string               { return c.f.str(c.r().parent) }
func (c ClassLike) Interfaces() iter.Seq[string] { return c.f.nameList(c.r().interfaces) }
func (c ClassLike) NumTraits() int               { return int(c.r().traits.count) }
func (c ClassLike) NumAdaptations() int          { return int(c.r().adaptations.count) }
func (c ClassLike) Traits() iter.Seq[string]     { return c.f.nameList(c.r().traits) }
func (c ClassLike) Mixins() iter.Seq[types.Type] { return c.f.typeList(c.r().mixins) }
func (c ClassLike) Backing() types.Type          { return c.f.typ(c.r().backing) }

func (c ClassLike) Templates() iter.Seq[Template] {
	return span(c.r().templates, func(i uint32) Template { return Template{c.f, i} })
}

func (c ClassLike) Inherits() iter.Seq[Inherit] {
	return span(c.r().inherits, func(i uint32) Inherit { return Inherit{c.f, i} })
}

func (c ClassLike) Aliases() iter.Seq[Alias] {
	return span(c.r().aliases, func(i uint32) Alias { return Alias{c.f, i} })
}

func (c ClassLike) Adaptations() iter.Seq[Adaptation] {
	return span(c.r().adaptations, func(i uint32) Adaptation { return Adaptation{c.f, i} })
}

func (c ClassLike) Attributes() iter.Seq[Attribute] {
	return span(c.r().attributes, func(i uint32) Attribute { return Attribute{c.f, i} })
}

func (c ClassLike) Members() iter.Seq[Member] {
	return span(c.r().members, func(i uint32) Member { return Member{c.f, i, classMembers} })
}

type memberList uint8

const (
	classMembers memberList = iota
	fileFunctions
)

type Member struct {
	f    *File
	i    uint32
	from memberList
}

func (m Member) r() *memberRecord {
	if m.from == fileFunctions {
		return &m.f.functions[m.i]
	}
	return &m.f.members[m.i]
}

func (m Member) File() *File                       { return m.f }
func (m Member) Name() string                      { return m.f.str(m.r().name) }
func (m Member) Kind() symbols.MemberKind          { return m.r().kind }
func (m Member) Visibility() symbols.Visibility    { return m.r().visibility }
func (m Member) SetVisibility() symbols.Visibility { return m.r().setVisibility }
func (m Member) Origin() Origin                    { return m.r().origin }
func (m Member) Flags() symbols.Flags              { return m.r().flags }
func (m Member) Doc() DocFlags                     { return m.r().docFlags }
func (m Member) Body() BodyFlags                   { return m.r().bodyFlags }

func (m Member) Writes() iter.Seq[string] {
	return func(yield func(string) bool) { m.f.nameLists(yield, m.body().writes) }
}

func (m Member) Replaces() iter.Seq[string] {
	return func(yield func(string) bool) { m.f.nameLists(yield, m.body().replaces) }
}

func (m Member) Calls() iter.Seq[string] {
	return func(yield func(string) bool) { m.f.nameLists(yield, m.body().calls) }
}

func (m Member) LambdaWrites() iter.Seq[string] {
	return func(yield func(string) bool) { m.f.nameLists(yield, m.body().lambdaWrites) }
}

func (m Member) LambdaCalls() iter.Seq[string] {
	return func(yield func(string) bool) { m.f.nameLists(yield, m.body().lambdaCalls) }
}

func (m Member) ParentCalls() iter.Seq[string] {
	return func(yield func(string) bool) { m.f.nameLists(yield, m.body().parentCalls) }
}

func (m Member) Lends() iter.Seq[string] {
	return func(yield func(string) bool) { m.f.nameLists(yield, m.body().lent) }
}

func (m Member) LendsProperties() bool { return m.body().lent.count > 0 || m.Body()&LendsToCalls != 0 }

func (m Member) ReturnedChain() iter.Seq[string] {
	return func(yield func(string) bool) { m.f.nameLists(yield, m.body().chained) }
}

func (m Member) CallsAnywhere() iter.Seq[string] {
	return func(yield func(string) bool) { m.f.nameLists(yield, m.body().calls, m.body().lambdaCalls) }
}

func (m Member) WritesAnywhere() iter.Seq[string] {
	return func(yield func(string) bool) { m.f.nameLists(yield, m.body().writes, m.body().lambdaWrites) }
}

func (m Member) Span() ast.Span             { return m.r().span }
func (m Member) NameSpan() ast.Span         { return m.r().nameSpan }
func (m Member) Native() types.Type         { return m.f.typ(m.r().native) }
func (m Member) DocType() types.Type        { return m.f.typ(m.r().docType) }
func (m Member) Value() types.Type          { return m.f.typ(m.r().value) }
func (m Member) Capabilities() Capabilities { return m.signature().allows }
func (m Member) IfThisIs() types.Type       { return m.f.typ(m.signature().ifThisIs) }
func (m Member) SelfOut() types.Type        { return m.f.typ(m.signature().selfOut) }

func (m Member) Throws() iter.Seq[types.Type] {
	return func(yield func(types.Type) bool) { m.f.typeList(m.signature().throws)(yield) }
}

func (m Member) body() *bodyRecord {
	if i := m.r().body; i > 0 {
		return &m.f.bodies[i-1]
	}
	return &noBody
}

func (m Member) signature() signatureRecord {
	if i := m.r().signature; i > 0 {
		return m.f.signatures[i-1]
	}
	return signatureRecord{}
}

func (m Member) Type() types.Type {
	if doc := m.DocType(); !doc.IsNil() {
		return doc
	}
	return m.Native()
}

func (m Member) Attributes() iter.Seq[Attribute] {
	return span(m.r().attributes, func(i uint32) Attribute { return Attribute{m.f, i} })
}

func (m Member) Params() iter.Seq[Param] {
	return span(m.r().params, func(i uint32) Param { return Param{m.f, i} })
}

func (m Member) Templates() iter.Seq[Template] {
	return func(yield func(Template) bool) {
		span(m.signature().templates, func(i uint32) Template { return Template{m.f, i} })(yield)
	}
}

func (m Member) Assertions() iter.Seq[Assertion] {
	return func(yield func(Assertion) bool) {
		span(m.signature().asserts, func(i uint32) Assertion { return Assertion{m.f, i} })(yield)
	}
}

type Param struct {
	f *File
	i uint32
}

func (p Param) r() *paramRecord { return &p.f.params[p.i] }

func (p Param) Name() string            { return p.f.str(p.r().name) }
func (p Param) Flags() symbols.Flags    { return p.r().flags }
func (p Param) Doc() ParamDocFlags      { return p.r().docFlags }
func (p Param) Span() ast.Span          { return p.r().span }
func (p Param) Native() types.Type      { return p.f.typ(p.r().native) }
func (p Param) DocType() types.Type     { return p.f.typ(p.r().docType) }
func (p Param) Out() types.Type         { return p.f.typ(p.r().out) }
func (p Param) ClosureThis() types.Type { return p.f.typ(p.r().closureThis) }
func (p Param) Default() types.Type     { return p.f.typ(p.r().def) }

func (p Param) Type() types.Type {
	if doc := p.Documented(); !doc.IsNil() {
		return doc
	}
	return p.Native()
}

func (p Param) Documented() types.Type {
	doc := p.DocType()
	if !doc.IsNil() && unresolvable(doc) {
		return types.Type{}
	}
	return doc
}

type Template struct {
	f *File
	i uint32
}

func (t Template) r() *templateRecord { return &t.f.templates()[t.i] }

func (t Template) Name() string             { return t.f.str(t.r().name) }
func (t Template) Bound() types.Type        { return t.f.typ(t.r().bound) }
func (t Template) Lower() types.Type        { return t.f.typ(t.r().lower) }
func (t Template) Default() types.Type      { return t.f.typ(t.r().def) }
func (t Template) Variance() types.Variance { return t.r().variance }
func (t Template) Circular() CircularParts  { return t.r().circular }

type Inherit struct {
	f *File
	i uint32
}

func (h Inherit) r() *inheritRecord { return &h.f.inherits()[h.i] }

func (h Inherit) Name() string               { return h.f.str(h.r().name) }
func (h Inherit) Kind() InheritKind          { return h.r().kind }
func (h Inherit) Args() iter.Seq[types.Type] { return h.f.typeList(h.r().args) }
func (h Inherit) NumArgs() int               { return int(h.r().args.count) }
func (h Inherit) Arg(i int) types.Type       { return h.f.typ(h.f.ids()[h.r().args.first+uint32(i)]) }

type Alias struct {
	f *File
	i uint32
}

func (a Alias) r() *aliasRecord { return &a.f.aliases()[a.i] }

func (a Alias) Name() string     { return a.f.str(a.r().name) }
func (a Alias) Type() types.Type { return a.f.typ(a.r().typ) }

func (a Alias) Templates() iter.Seq[Template] {
	return span(a.r().templates, func(i uint32) Template { return Template{a.f, i} })
}

func (a Alias) Imported() bool { return a.r().imported }

func (c ClassLike) Alias(name string) (Alias, bool) {
	for a := range c.Aliases() {
		if a.Name() == name && !a.Type().IsNil() {
			return a, true
		}
	}
	return Alias{}, false
}

func (m Member) Alias(name string) (types.Type, bool) {
	aliases := m.f.fnAliases()
	for i := range aliases {
		if r := &aliases[i]; r.owner == m.NameSpan().Start && m.f.str(r.name) == name {
			return m.f.typ(r.typ), true
		}
	}
	return types.Type{}, false
}

type Attribute struct {
	f *File
	i uint32
}

func (a Attribute) r() *attributeRecord { return &a.f.attributes()[a.i] }

func (a Attribute) Name() string     { return a.f.str(a.r().name) }
func (a Attribute) Args() types.Type { return a.f.typ(a.r().args) }

type Adaptation struct {
	f *File
	i uint32
}

func (a Adaptation) r() *adaptationRecord { return &a.f.adaptations()[a.i] }

func (a Adaptation) Trait() string                          { return a.f.str(a.r().trait) }
func (a Adaptation) Method() string                         { return a.f.str(a.r().method) }
func (a Adaptation) Alias() string                          { return a.f.str(a.r().alias) }
func (a Adaptation) InsteadOf() iter.Seq[string]            { return a.f.nameList(a.r().insteadOf) }
func (a Adaptation) Visibility() (symbols.Visibility, bool) { return a.r().visibility, a.r().changes }

func (a Adaptation) Final() bool { return a.r().final }

// Applies reports whether the rule renames the method of the trait or changes
// its visibility.
func (a Adaptation) Applies(trait, method string) bool {
	return strings.EqualFold(a.Method(), method) && (a.Trait() == token.TextNone || strings.EqualFold(a.Trait(), trait))
}

// Excludes reports whether the rule prefers the method of another trait.
func (a Adaptation) Excludes(trait, method string) bool {
	if !strings.EqualFold(a.Method(), method) {
		return false
	}
	for other := range a.InsteadOf() {
		if strings.EqualFold(other, trait) {
			return true
		}
	}
	return false
}

// Excluded reports whether the class uses the trait without its method.
func (c ClassLike) Excluded(trait, method string) bool {
	for a := range c.Adaptations() {
		if a.Excludes(trait, method) {
			return true
		}
	}
	return false
}

type Assertion struct {
	f *File
	i uint32
}

func (a Assertion) r() *assertRecord { return &a.f.asserts()[a.i] }

func (a Assertion) Target() string   { return a.f.str(a.r().target) }
func (a Assertion) Member() string   { return a.f.str(a.r().member) }
func (a Assertion) Call() bool       { return a.r().call }
func (a Assertion) Type() types.Type { return a.f.typ(a.r().typ) }
func (a Assertion) Kind() AssertKind { return a.r().kind }
func (a Assertion) Negated() bool    { return a.r().negated }
func (a Assertion) Equality() bool   { return a.r().equality }

type Constant struct {
	f *File
	i uint32
}

func (c Constant) r() *constantRecord { return &c.f.constants()[c.i] }

func (c Constant) File() *File         { return c.f }
func (c Constant) Name() string        { return c.f.str(c.r().name) }
func (c Constant) Value() types.Type   { return c.f.typ(c.r().value) }
func (c Constant) DocType() types.Type { return c.f.typ(c.r().docType) }
func (c Constant) Span() ast.Span      { return c.r().span }
func (c Constant) NameSpan() ast.Span  { return c.r().nameSpan }
func (c Constant) Doc() DocFlags       { return c.r().docFlags }

func (c Constant) Type() types.Type {
	if doc := c.DocType(); !doc.IsNil() {
		return doc
	}
	return c.Value()
}

type Issue struct {
	f *File
	i uint32
}

func (s Issue) Message() string { return s.f.str(s.f.issues()[s.i].message) }
func (s Issue) Span() ast.Span  { return s.f.issues()[s.i].span }
