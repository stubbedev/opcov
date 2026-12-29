package symbols

import (
	"fmt"
	"iter"
	"strings"
	"unsafe"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

type ClassKind uint8

const (
	Class ClassKind = iota
	Interface
	Trait
	Enum
	numClassKinds
)

var classKindNames = [numClassKinds]string{Class: token.TextClass, Interface: token.TextInterface, Trait: token.TextTrait, Enum: token.TextEnum}

func (k ClassKind) String() string { return classKindNames[k] }

type MemberKind uint8

const (
	Method MemberKind = iota
	Property
	Constant
	Case
	numMemberKinds
)

const (
	nameMethod   = "method"
	nameProperty = "property"
	nameConstant = "constant"
)

var memberKindNames = [numMemberKinds]string{Method: nameMethod, Property: nameProperty, Constant: nameConstant, Case: token.TextCase}

func (k MemberKind) String() string { return memberKindNames[k] }

// CompareName compares the names of two members of a kind: those of methods without regard
// to case.
func (k MemberKind) CompareName(x, y string) int {
	if k == Method {
		return token.CompareFoldASCII(x, y)
	}
	return strings.Compare(x, y)
}

type Visibility uint8

const (
	Public Visibility = iota
	Protected
	Private
	numVisibilities
)

var visibilityNames = [numVisibilities]string{Public: token.TextPublic, Protected: token.TextProtected, Private: token.TextPrivate}

func (v Visibility) String() string { return visibilityNames[v] }

// PathBase tells what the path of an include is relative to.
type PathBase uint8

const (
	Dynamic PathBase = iota
	FromFile
	FromWorkingDir
	FromIncludePath
	Absolute
	Composite
	numPathBases
)

const (
	nameDynamic         = "dynamic"
	nameFromFile        = "from file"
	nameFromWorkingDir  = "from working dir"
	nameFromIncludePath = "from include path"
	nameAbsolute        = "absolute"
	nameComposite       = "composite"
)

var pathBaseNames = [numPathBases]string{
	Dynamic: nameDynamic, FromFile: nameFromFile, FromWorkingDir: nameFromWorkingDir, FromIncludePath: nameFromIncludePath, Absolute: nameAbsolute, Composite: nameComposite,
}

func (b PathBase) String() string { return pathBaseNames[b] }

// Flags are the modifiers of a declaration, and what else is a yes or no of it.
type Flags uint16

const (
	Abstract Flags = 1 << iota
	Final
	Readonly
	Static
	ByRef
	Variadic
	Promoted
	Optional
	Guarded
	ExplicitSet
	Unreadable
	Unwritable
	Positional
	// Asked is of a constant that is defined after code that runs only where it is there.
	Asked
	numFlags = iota
)

const (
	nameByRef       = "byref"
	nameVariadic    = "variadic"
	namePromoted    = "promoted"
	nameOptional    = "optional"
	nameGuarded     = "guarded"
	nameExplicitSet = "explicit-set"
	nameUnreadable  = "unreadable"
	nameUnwritable  = "unwritable"
	namePositional  = "positional"
	nameAsked       = "asked"
	flagSeparator   = ","
)

var flagNames = [numFlags]string{
	token.TextAbstract, token.TextFinal, token.TextReadonly, token.TextStatic, nameByRef, nameVariadic, namePromoted, nameOptional,
	nameGuarded, nameExplicitSet, nameUnreadable, nameUnwritable, namePositional, nameAsked,
}

func (f Flags) String() string {
	var set []string
	for i, name := range flagNames {
		if f&(1<<i) != 0 {
			set = append(set, name)
		}
	}
	return strings.Join(set, flagSeparator)
}

type text struct {
	at     uint32
	length uint32
}

type list struct {
	first uint32
	count uint32
}

type classRecord struct {
	name       text
	extends    list
	implements list
	traits     list
	members    list
	backing    text
	span       ast.Span
	nameSpan   ast.Span
	doc        ast.Span
	kind       ClassKind
	_          uint8
	flags      Flags
}

type memberRecord struct {
	name          text
	typ           text
	params        list
	span          ast.Span
	nameSpan      ast.Span
	doc           ast.Span
	value         ast.Span
	kind          MemberKind
	visibility    Visibility
	setVisibility Visibility
	_             uint8
	flags         Flags
	_             uint16
}

type paramRecord struct {
	name       text
	typ        text
	span       ast.Span
	value      ast.Span
	visibility Visibility
	_          uint8
	flags      Flags
}

type functionRecord struct {
	name     text
	typ      text
	params   list
	span     ast.Span
	nameSpan ast.Span
	doc      ast.Span
	flags    Flags
	_        uint16
}

type partRecord struct {
	text text
	kind consteval.PartKind
	_    [3]uint8
}

type constantRecord struct {
	parts    list
	name     text
	span     ast.Span
	nameSpan ast.Span
	doc      ast.Span
	value    ast.Span
	flags    Flags
	_        uint16
}

type includeRecord struct {
	parts list
	path  text
	span  ast.Span
	kind  token.Kind
	base  PathBase
	local bool
	_     uint8
}

type aliasRecord struct {
	name     text
	original text
	span     ast.Span
}

type records struct {
	classes   []classRecord
	members   []memberRecord
	params    []paramRecord
	functions []functionRecord
	constants []constantRecord
	includes  []includeRecord
	aliases   []aliasRecord
	parts     []partRecord
	names     []text
}

type recordMarks struct {
	classes, members, params, functions, constants, includes, aliases, parts, names, guards int
}

func (r *records) mark(guards int) recordMarks {
	return recordMarks{
		classes: len(r.classes), members: len(r.members), params: len(r.params), functions: len(r.functions), constants: len(r.constants),
		includes: len(r.includes), aliases: len(r.aliases), parts: len(r.parts), names: len(r.names), guards: guards,
	}
}

func (r *records) rollback(m recordMarks) {
	r.classes, r.members, r.params, r.functions = r.classes[:m.classes], r.members[:m.members], r.params[:m.params], r.functions[:m.functions]
	r.constants, r.includes, r.aliases = r.constants[:m.constants], r.includes[:m.includes], r.aliases[:m.aliases]
	r.parts, r.names = r.parts[:m.parts], r.names[:m.names]
}

// Table has the declarations of a file, packed.
type Table struct {
	block   unsafe.Pointer
	text    string
	layout  layout
	version token.Version
	mode    lexer.Mode
}

func section[T any](t *Table, at int, n uint32) []T {
	if n == 0 {
		return nil
	}
	return unsafe.Slice((*T)(unsafe.Add(t.block, at)), n) //nolint:gosec // the block holds n records of T at this offset, as the layout cut it
}

func (t *Table) classes() []classRecord { return section[classRecord](t, 0, t.layout.classes) }

func (t *Table) members() []memberRecord {
	return section[memberRecord](t, t.layout.membersAt(), t.layout.members)
}

func (t *Table) params() []paramRecord {
	return section[paramRecord](t, t.layout.paramsAt(), t.layout.params)
}

func (t *Table) functions() []functionRecord {
	return section[functionRecord](t, t.layout.functionsAt(), t.layout.functions)
}

func (t *Table) constants() []constantRecord {
	return section[constantRecord](t, t.layout.constantsAt(), t.layout.constants)
}

func (t *Table) includes() []includeRecord {
	return section[includeRecord](t, t.layout.includesAt(), t.layout.includes)
}

func (t *Table) aliases() []aliasRecord {
	return section[aliasRecord](t, t.layout.aliasesAt(), t.layout.aliases)
}

func (t *Table) parts() []partRecord {
	return section[partRecord](t, t.layout.partsAt(), t.layout.parts)
}

func (t *Table) names() []text { return section[text](t, t.layout.namesAt(), t.layout.names) }

func (t *Table) records() records {
	return records{
		classes: t.classes(), members: t.members(), params: t.params(), functions: t.functions(), constants: t.constants(),
		includes: t.includes(), aliases: t.aliases(), parts: t.parts(), names: t.names(),
	}
}

func (t *Table) str(s text) string { return t.text[s.at : s.at+s.length] }

func (l list) at(i uint32) uint32 {
	if i >= l.count {
		panic(fmt.Sprintf(errOutOfRange, i, l.count))
	}
	return l.first + i
}

func (t *Table) nameAt(l list, i uint32) string { return t.str(t.names()[l.at(i)]) }

func nameOf(t *Table, i uint32) string { return t.str(t.names()[i]) }

func (t *Table) partsOf(l list) []consteval.Part {
	if l.count == 0 {
		return nil
	}
	out := make([]consteval.Part, l.count)
	for i, p := range t.parts()[l.first : l.first+l.count] {
		out[i] = consteval.Part{Kind: p.kind, Text: t.str(p.text)}
	}
	return out
}

func each[V any](t *Table, l list, view func(*Table, uint32) V, yield func(V) bool) {
	for i := range l.count {
		if !yield(view(t, l.first+i)) {
			return
		}
	}
}

func all(n uint32) list { return list{count: n} }

func classOf(t *Table, i uint32) ClassSymbol       { return ClassSymbol{t, i} }
func memberOf(t *Table, i uint32) MemberSymbol     { return MemberSymbol{t, i} }
func paramOf(t *Table, i uint32) ParamSymbol       { return ParamSymbol{t, i} }
func functionOf(t *Table, i uint32) FunctionSymbol { return FunctionSymbol{t, i} }
func constantOf(t *Table, i uint32) ConstantSymbol { return ConstantSymbol{t, i} }
func includeOf(t *Table, i uint32) IncludeSymbol   { return IncludeSymbol{t, i} }
func aliasOf(t *Table, i uint32) AliasSymbol       { return AliasSymbol{t, i} }

// Classes gives the classes, interfaces, traits and enums, also those declared within a
// function or a condition.
func (t *Table) Classes() iter.Seq[ClassSymbol] {
	return func(yield func(ClassSymbol) bool) {
		for i := range t.layout.classes {
			if !yield(classOf(t, i)) {
				return
			}
		}
	}
}

func (t *Table) Functions() iter.Seq[FunctionSymbol] {
	return func(yield func(FunctionSymbol) bool) {
		for i := range t.layout.functions {
			if !yield(functionOf(t, i)) {
				return
			}
		}
	}
}

// Constants gives those of const and of define() with a name that is known.
func (t *Table) Constants() iter.Seq[ConstantSymbol] {
	return func(yield func(ConstantSymbol) bool) { each(t, all(t.layout.constants), constantOf, yield) }
}

// Includes gives every include and require, also those whose path is not known.
func (t *Table) Includes() iter.Seq[IncludeSymbol] {
	return func(yield func(IncludeSymbol) bool) { each(t, all(t.layout.includes), includeOf, yield) }
}

// Aliases gives the calls of class_alias() with names that are known.
func (t *Table) Aliases() iter.Seq[AliasSymbol] {
	return func(yield func(AliasSymbol) bool) { each(t, all(t.layout.aliases), aliasOf, yield) }
}

func (t *Table) NumClasses() uint32   { return t.layout.classes }
func (t *Table) NumMembers() uint32   { return t.layout.members }
func (t *Table) NumParams() uint32    { return t.layout.params }
func (t *Table) NumFunctions() uint32 { return t.layout.functions }
func (t *Table) NumConstants() uint32 { return t.layout.constants }
func (t *Table) NumIncludes() uint32  { return t.layout.includes }
func (t *Table) NumAliases() uint32   { return t.layout.aliases }

func (t *Table) ClassAt(i uint32) ClassSymbol { return classOf(t, all(t.layout.classes).at(i)) }

func (t *Table) FunctionAt(i uint32) FunctionSymbol {
	return functionOf(t, all(t.layout.functions).at(i))
}

func (t *Table) ConstantAt(i uint32) ConstantSymbol {
	return constantOf(t, all(t.layout.constants).at(i))
}

func (t *Table) IncludeAt(i uint32) IncludeSymbol { return includeOf(t, all(t.layout.includes).at(i)) }

func (t *Table) AliasAt(i uint32) AliasSymbol { return aliasOf(t, all(t.layout.aliases).at(i)) }

// Class finds a class by its full name, without regard to case.
func (t *Table) Class(name string) (ClassSymbol, bool) {
	for i := range t.layout.classes {
		if c := classOf(t, i); strings.EqualFold(c.Name(), name) {
			return c, true
		}
	}
	return ClassSymbol{}, false
}

type ClassSymbol struct {
	t *Table
	i uint32
}

func (c ClassSymbol) r() *classRecord { return &c.t.classes()[c.i] }

func (c ClassSymbol) Name() string       { return c.t.str(c.r().name) }
func (c ClassSymbol) Kind() ClassKind    { return c.r().kind }
func (c ClassSymbol) Flags() Flags       { return c.r().flags }
func (c ClassSymbol) Span() ast.Span     { return c.r().span }
func (c ClassSymbol) NameSpan() ast.Span { return c.r().nameSpan }
func (c ClassSymbol) Doc() ast.Span      { return c.r().doc }

// BackingType is the type of the cases of a backed enum.
func (c ClassSymbol) BackingType() string { return c.t.str(c.r().backing) }

// Extends gives the parent of a class, or all of those of an interface.
func (c ClassSymbol) Extends() iter.Seq[string] {
	return func(yield func(string) bool) { each(c.t, c.r().extends, nameOf, yield) }
}

func (c ClassSymbol) Implements() iter.Seq[string] {
	return func(yield func(string) bool) { each(c.t, c.r().implements, nameOf, yield) }
}

func (c ClassSymbol) Traits() iter.Seq[string] {
	return func(yield func(string) bool) { each(c.t, c.r().traits, nameOf, yield) }
}

func (c ClassSymbol) NumExtends() uint32           { return c.r().extends.count }
func (c ClassSymbol) NumImplements() uint32        { return c.r().implements.count }
func (c ClassSymbol) NumTraits() uint32            { return c.r().traits.count }
func (c ClassSymbol) ExtendsAt(i uint32) string    { return c.t.nameAt(c.r().extends, i) }
func (c ClassSymbol) ImplementsAt(i uint32) string { return c.t.nameAt(c.r().implements, i) }
func (c ClassSymbol) TraitAt(i uint32) string      { return c.t.nameAt(c.r().traits, i) }
func (c ClassSymbol) Members() iter.Seq[MemberSymbol] {
	return func(yield func(MemberSymbol) bool) {
		l := c.r().members
		for i := range l.count {
			if !yield(memberOf(c.t, l.first+i)) {
				return
			}
		}
	}
}

func (c ClassSymbol) NumMembers() uint32             { return c.r().members.count }
func (c ClassSymbol) MemberAt(i uint32) MemberSymbol { return memberOf(c.t, c.r().members.at(i)) }

type MemberSymbol struct {
	t *Table
	i uint32
}

func (m MemberSymbol) r() *memberRecord { return &m.t.members()[m.i] }

func (m MemberSymbol) Name() string           { return m.t.str(m.r().name) }
func (m MemberSymbol) Kind() MemberKind       { return m.r().kind }
func (m MemberSymbol) Visibility() Visibility { return m.r().visibility }

// SetVisibility is that for writing a property. Where the flags have no ExplicitSet it is
// Visibility, or Protected for a public readonly property.
func (m MemberSymbol) SetVisibility() Visibility { return m.r().setVisibility }
func (m MemberSymbol) Flags() Flags              { return m.r().flags }

// Type is the native type of a property or a constant, or that which a method returns.
func (m MemberSymbol) Type() string       { return m.t.str(m.r().typ) }
func (m MemberSymbol) Span() ast.Span     { return m.r().span }
func (m MemberSymbol) NameSpan() ast.Span { return m.r().nameSpan }
func (m MemberSymbol) Doc() ast.Span      { return m.r().doc }

// Value is where the default of a property or the value of a constant or a case stands.
func (m MemberSymbol) Value() ast.Span { return m.r().value }

func (m MemberSymbol) Params() iter.Seq[ParamSymbol] {
	return func(yield func(ParamSymbol) bool) { each(m.t, m.r().params, paramOf, yield) }
}

func (m MemberSymbol) NumParams() uint32            { return m.r().params.count }
func (m MemberSymbol) ParamAt(i uint32) ParamSymbol { return paramOf(m.t, m.r().params.at(i)) }

type ParamSymbol struct {
	t *Table
	i uint32
}

func (p ParamSymbol) r() *paramRecord { return &p.t.params()[p.i] }

func (p ParamSymbol) Name() string { return p.t.str(p.r().name) }
func (p ParamSymbol) Type() string { return p.t.str(p.r().typ) }
func (p ParamSymbol) Flags() Flags { return p.r().flags }

// Visibility is that of the property which a promoted parameter declares.
func (p ParamSymbol) Visibility() Visibility { return p.r().visibility }
func (p ParamSymbol) Span() ast.Span         { return p.r().span }
func (p ParamSymbol) Default() ast.Span      { return p.r().value }

type FunctionSymbol struct {
	t *Table
	i uint32
}

func (f FunctionSymbol) r() *functionRecord { return &f.t.functions()[f.i] }

func (f FunctionSymbol) Name() string       { return f.t.str(f.r().name) }
func (f FunctionSymbol) ReturnType() string { return f.t.str(f.r().typ) }
func (f FunctionSymbol) Flags() Flags       { return f.r().flags }
func (f FunctionSymbol) Span() ast.Span     { return f.r().span }
func (f FunctionSymbol) NameSpan() ast.Span { return f.r().nameSpan }
func (f FunctionSymbol) Doc() ast.Span      { return f.r().doc }

func (f FunctionSymbol) Params() iter.Seq[ParamSymbol] {
	return func(yield func(ParamSymbol) bool) { each(f.t, f.r().params, paramOf, yield) }
}

func (f FunctionSymbol) NumParams() uint32            { return f.r().params.count }
func (f FunctionSymbol) ParamAt(i uint32) ParamSymbol { return paramOf(f.t, f.r().params.at(i)) }

type ConstantSymbol struct {
	t *Table
	i uint32
}

func (c ConstantSymbol) r() *constantRecord { return &c.t.constants()[c.i] }

func (c ConstantSymbol) Name() string       { return c.t.str(c.r().name) }
func (c ConstantSymbol) Span() ast.Span     { return c.r().span }
func (c ConstantSymbol) NameSpan() ast.Span { return c.r().nameSpan }
func (c ConstantSymbol) Doc() ast.Span      { return c.r().doc }
func (c ConstantSymbol) Value() ast.Span    { return c.r().value }
func (c ConstantSymbol) Flags() Flags       { return c.r().flags }

// Parts gives the pieces that the value is joined from, and none when it is not known.
func (c ConstantSymbol) Parts() []consteval.Part { return c.t.partsOf(c.r().parts) }

// IncludeSymbol is an include of a file.
type IncludeSymbol struct {
	t *Table
	i uint32
}

func (s IncludeSymbol) r() *includeRecord { return &s.t.includes()[s.i] }

// Kind is the keyword, such as token.RequireOnce.
func (s IncludeSymbol) Kind() token.Kind { return s.r().kind }

// Base tells what Path is relative to. That of a path which is not known is Dynamic.
func (s IncludeSymbol) Base() PathBase { return s.r().base }

// Path is empty where Base is Dynamic or Composite.
func (s IncludeSymbol) Path() string   { return s.t.str(s.r().path) }
func (s IncludeSymbol) Span() ast.Span { return s.r().span }

// Local tells that a function includes the file, and not the code outside of all of them.
func (s IncludeSymbol) Local() bool { return s.r().local }

// Parts gives the pieces that the path is joined from, for one that is Composite.
func (s IncludeSymbol) Parts() []consteval.Part { return s.t.partsOf(s.r().parts) }

// AliasSymbol is a call of class_alias().
type AliasSymbol struct {
	t *Table
	i uint32
}

func (a AliasSymbol) r() *aliasRecord { return &a.t.aliases()[a.i] }

func (a AliasSymbol) Name() string { return a.t.str(a.r().name) }

// Original is the class that Name is another name of.
func (a AliasSymbol) Original() string { return a.t.str(a.r().original) }
func (a AliasSymbol) Span() ast.Span   { return a.r().span }
