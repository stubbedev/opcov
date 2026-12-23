package blade

import (
	"cmp"
	"math"
	"sort"
	"unicode/utf8"
)

type EchoFormat uint8

const (
	EchoEscaped EchoFormat = iota
	EchoDoubleEncoded
	EchoNotDoubleEncoded
)

type Stringables uint8

const (
	StringablesAbsent Stringables = iota
	StringablesRegistered
)

type Markers uint8

const (
	MarkersInjected Markers = iota
	MarkersOmitted
)

type SmartKeys uint8

const (
	SmartKeysEnabled SmartKeys = iota
	SmartKeysDisabled
)

type Livewire struct {
	Finder  *LivewireFinder
	Markers Markers
	Keys    SmartKeys
	Cache   string
}

type Environment struct {
	BasePath     string
	Views        *Views
	Components   *Components
	Directives   Directives
	Echo         EchoFormat
	Stringables  Stringables
	ShortOpenTag ShortOpenTag
	Livewire     *Livewire
}

type Location struct {
	Offset uint32
	Line   uint32
	Column uint32
}

func compareLocations(left, right Location) int {
	return cmp.Or(cmp.Compare(left.Offset, right.Offset), cmp.Compare(left.Line, right.Line), cmp.Compare(left.Column, right.Column))
}

type Inclusion uint8

const (
	InclusionInclude Inclusion = iota
	InclusionIncludeIf
	InclusionIncludeWhen
	InclusionIncludeUnless
	InclusionIncludeFirst
	InclusionIncludeIsolated
	InclusionIncludeAlias
	InclusionEach
	InclusionExtends
	InclusionExtendsFirst
	InclusionComponent
	InclusionComponentAlias
	InclusionComponentFirst
)

type ViewReference struct {
	Inclusion  Inclusion
	Names      []string
	Expression string
	Location   Location
}

type AttributeValueKind uint8

const (
	AttributeExpression AttributeValueKind = iota
	AttributeLiteral
	AttributeFlag
)

type AttributeValue struct {
	Kind AttributeValueKind
	Text string
}

type Attribute struct {
	Name  string
	Value AttributeValue
}

type ComponentReference struct {
	Name       string
	Namespace  *string
	Segments   []string
	Target     ComponentTarget
	Attributes []Attribute
	Location   Location
}

type LivewireNameKind uint8

const (
	LivewireLiteral LivewireNameKind = iota
	LivewireDynamic
)

type LivewireName struct {
	Kind LivewireNameKind
	Name string
}

type LivewireArguments interface{ livewireArguments() }

type AttributeArguments []Attribute

type ExpressionArguments string

func (AttributeArguments) livewireArguments() {}

func (ExpressionArguments) livewireArguments() {}

type LivewireReference struct {
	Component LivewireName
	Arguments LivewireArguments
	Key       *string
	Location  Location
}

type WireKind uint8

const (
	WireAction WireKind = iota
	WireReactive
	WireModel
	WireTarget
	WireOther
)

type Invocation uint8

const (
	InvocationCall Invocation = iota
	InvocationRead
)

type WireReference struct {
	Path       []string
	Invocation Invocation
}

type WireDirective struct {
	Name       string
	Modifiers  []string
	Value      *string
	Kind       WireKind
	References []WireReference
	Location   Location
}

type Injection struct {
	Variable string
	Service  string
	Class    *string
	Location Location
}

type Authorization uint8

const (
	AuthorizationCan Authorization = iota
	AuthorizationCannot
	AuthorizationCanany
	AuthorizationElsecan
	AuthorizationElsecannot
	AuthorizationElsecanany
)

type Ability struct {
	Authorization Authorization
	Abilities     []string
	Arguments     []string
	Location      Location
}

type Recognition uint8

const (
	RecognitionUnknown Recognition = iota
	RecognitionOpaque
)

type DirectiveReference struct {
	Name        string
	Arguments   *string
	Recognition Recognition
	Location    Location
}

type References struct {
	Views      []ViewReference
	Components []ComponentReference
	Livewire   []LivewireReference
	Wire       []WireDirective
	Injections []Injection
	Abilities  []Ability
	Directives []DirectiveReference
}

type step uint8

const (
	stepCopied step = iota
	stepGenerated
)

type originSpan struct {
	php      uint32
	template uint32
	step     step
}

func (s originSpan) at(position uint32) uint32 {
	if s.step == stepCopied {
		return s.template + position - s.php
	}
	return s.template
}

type Island struct {
	Token    string
	Source   string
	Compiled *Compiled
}

type Compiled struct {
	php        string
	spans      []originSpan
	lines      []uint32
	references References
	islands    []Island
}

func (c *Compiled) PHP() string { return c.php }

func (c *Compiled) References() References { return c.references }

func (c *Compiled) Islands() []Island { return c.islands }

func (c *Compiled) LineCount() uint32 { return uint32(min(len(c.lines), math.MaxUint32)) }

func (c *Compiled) TemplateLocation(templateOffset uint32) Location {
	return location(c.lines, templateOffset)
}

func (c *Compiled) Locate(phpOffset int) (Location, bool) {
	if phpOffset < 0 || phpOffset >= len(c.php) || phpOffset > math.MaxUint32 {
		return Location{}, false
	}
	offset := uint32(phpOffset)
	index := sort.Search(len(c.spans), func(at int) bool { return c.spans[at].php > offset })
	if index == 0 {
		return Location{}, false
	}
	return location(c.lines, c.spans[index-1].at(offset)), true
}

func lineStarts(template []byte) []uint32 {
	lines := []uint32{0}
	for offset, character := range template {
		if character == '\n' {
			lines = append(lines, uint32(offset+1))
		}
	}
	return lines
}

func location(lines []uint32, offset uint32) Location {
	index := max(sort.Search(len(lines), func(at int) bool { return lines[at] > offset })-1, 0)
	return Location{Offset: offset, Line: uint32(index + 1), Column: offset - lines[index] + 1}
}

const settledAfter = 3

func spans(t text) []originSpan {
	found := make([]originSpan, 0, len(t.runs))
	for index, run := range t.runs {
		end := t.base + uint32(t.len())
		if index+1 < len(t.runs) {
			end = t.runs[index+1].php
		}
		start := max(run.php, t.base)
		for position := start; position < min(end, start+settledAfter); position++ {
			found = extendSpans(found, position-t.base, run.at(position))
		}
	}
	return found
}

func extendSpans(found []originSpan, position, origin uint32) []originSpan {
	if len(found) > 0 {
		last := &found[len(found)-1]
		if origin == last.at(position) {
			return found
		}
		if position-last.php == 1 && origin == last.template {
			last.step = stepGenerated
			return found
		}
	}
	return append(found, originSpan{php: position, template: origin, step: stepCopied})
}

func Compile(template, path string, environment *Environment, lookup Lookup) (*Compiled, error) {
	content := []byte(template)
	source, ok := sourceText(content)
	if !ok {
		return nil, ErrTooLarge
	}
	return compileText(content, source, path, environment, lookup)
}

func compileText(template []byte, source text, path string, environment *Environment, lookup Lookup) (*Compiled, error) {
	lines := lineStarts(template)
	compiler := newCompiler(environment, lookup, path, template, lines)
	output, err := compiler.compileString(source)
	if err != nil {
		return nil, err
	}
	references, pending := compiler.finish()
	islands := make([]Island, 0, len(pending))
	for _, island := range pending {
		compiled, err := compileText(template, island.source, island.path, environment, lookup)
		if err != nil {
			return nil, err
		}
		islands = append(islands, Island{Token: island.token, Source: island.source.String(), Compiled: compiled})
	}
	if !utf8.Valid(output.bytes) {
		return nil, ErrEncoding
	}
	return &Compiled{
		php:        string(output.bytes),
		spans:      spans(output),
		lines:      lines,
		references: references,
		islands:    islands,
	}, nil
}
