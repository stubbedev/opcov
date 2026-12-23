package syntax

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/encoding"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	errTooLarge           = "cannot map `%s`: %d bytes exceed the 4 GiB limit"
	errParse              = "cannot parse `%s` at %s: %s"
	errInvalidName        = "cannot map `%s`: %s"
	errUnknownHook        = "cannot map `%s`: line %s declares the property hook `%s`, which is neither `get` nor `set`"
	errMemberOutsideClass = "cannot map `%s`: line %s declares a member outside a class"
	errNotFound           = "the source declares no function `%s`"
	errAmbiguous          = "the source declares %d functions with the key `%s`"
	errFreeTree           = "cannot free the syntax tree of `%s`: %w"
	errParser             = "cannot parse `%s`: %w"
	errGrammar            = "phpkit has no grammar for PHP %s: %v"
	hookGet               = "get"
	hookSet               = "set"
	fieldKey              = "key"
	fieldConstructs       = "constructs"
	sourceLimit           = math.MaxUint32
)

var grammars = parser.GrammarsBetween(grammar(cfg.PHPVersions()[0]), grammar(cfg.NewestPHPVersion))

func grammar(version cfg.PHPVersion) token.Version {
	parsed, err := token.ParseVersion(version.String())
	if err != nil || parsed.String() != version.String() {
		panic(fmt.Sprintf(errGrammar, version, err))
	}
	return parsed
}

type SyntaxErrorKind interface {
	message(path cfg.FilePath) string
}

type TooLarge struct {
	Bytes int
}

type ParseFailure struct {
	Position Position
	Message  string
}

type InvalidName struct {
	Err error
}

type UnknownPropertyHook struct {
	Name string
	Line cfg.Line
}

type MemberOutsideClass struct {
	Line cfg.Line
}

func (k TooLarge) message(path cfg.FilePath) string {
	return fmt.Sprintf(errTooLarge, path, k.Bytes)
}

func (k ParseFailure) message(path cfg.FilePath) string {
	return fmt.Sprintf(errParse, path, k.Position, k.Message)
}

func (k InvalidName) message(path cfg.FilePath) string {
	return fmt.Sprintf(errInvalidName, path, k.Err)
}

func (k UnknownPropertyHook) message(path cfg.FilePath) string {
	return fmt.Sprintf(errUnknownHook, path, k.Line, k.Name)
}

func (k MemberOutsideClass) message(path cfg.FilePath) string {
	return fmt.Sprintf(errMemberOutsideClass, path, k.Line)
}

type SyntaxError struct {
	Path cfg.FilePath
	Kind SyntaxErrorKind
}

func (e *SyntaxError) Error() string {
	return e.Kind.message(e.Path)
}

func (e *SyntaxError) Unwrap() error {
	if invalid, isInvalid := e.Kind.(InvalidName); isInvalid {
		return invalid.Err
	}
	return nil
}

type NotFoundError struct {
	Key cfg.FunctionKey
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf(errNotFound, e.Key)
}

type AmbiguousError struct {
	Key   cfg.FunctionKey
	Count int
}

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf(errAmbiguous, e.Count, e.Key)
}

type FunctionSource struct {
	key           cfg.FunctionKey
	span          Span
	declaration   cfg.Line
	bytes         ast.Span
	braced        bool
	constructs    []Construct
	sites         []site
	closingMarker *string
}

func (f *FunctionSource) Key() cfg.FunctionKey {
	return f.key
}

func (f *FunctionSource) Span() Span {
	return f.span
}

func (f *FunctionSource) Declaration() cfg.Line {
	return f.declaration
}

func (f *FunctionSource) EndOffset() uint32 {
	return f.bytes.End
}

func (f *FunctionSource) ClosingBrace() (uint32, bool) {
	return f.bytes.End, f.braced
}

func (f *FunctionSource) ClosingMarker() (string, bool) {
	if f.closingMarker == nil {
		return "", false
	}
	return *f.closingMarker, true
}

func (f *FunctionSource) Constructs() []Construct {
	return f.constructs
}

func (f *FunctionSource) Construct(location Location) (*Construct, bool) {
	return find(f.constructs, constructID{span: location.Span, kind: location.Construct})
}

func (f *FunctionSource) MatchOutcomes(outcomes []OutcomeRef) Matching {
	return newMatching(f.constructs, f.sites, outcomes)
}

func (f *FunctionSource) EncodeJSON(e *strictjson.Encoder) {
	e.BeginObject()
	e.Key(fieldKey)
	cfg.EncodeFunctionKey(e, f.key)
	e.Key(fieldSpan)
	f.span.EncodeJSON(e)
	e.Key(fieldConstructs)
	e.BeginArray()
	for index := range f.constructs {
		f.constructs[index].EncodeJSON(e)
	}
	e.EndArray()
	e.EndObject()
}

type SourceFile struct {
	path         cfg.FilePath
	functions    []FunctionSource
	strayMarkers []StrayMarker
}

func (f *SourceFile) Path() cfg.FilePath {
	return f.path
}

func (f *SourceFile) Functions() []FunctionSource {
	return f.functions
}

func (f *SourceFile) StrayMarkers() []StrayMarker {
	return f.strayMarkers
}

func (f *SourceFile) Function(key cfg.FunctionKey) (*FunctionSource, error) {
	var found *FunctionSource
	count := 0
	for index := range f.functions {
		if f.functions[index].key != key {
			continue
		}
		if found == nil {
			found = &f.functions[index]
		}
		count++
	}
	switch {
	case count == 0:
		return nil, &NotFoundError{Key: key}
	case count > 1:
		return nil, &AmbiguousError{Key: key, Count: count}
	}
	return found, nil
}

type builder struct {
	path      cfg.FilePath
	index     lineIndex
	anonymous []anonymousPlace
}

type anonymousPlace struct {
	lines cfg.LineSpan
	start uint32
}

func compareAnonymousPlaces(a, b anonymousPlace) int {
	if order := compareLineSpans(a.lines, b.lines); order != 0 {
		return order
	}
	return cmp.Compare(a.start, b.start)
}

func compareLineSpans(a, b cfg.LineSpan) int {
	if order := cfg.CompareLines(a.Start(), b.Start()); order != 0 {
		return order
	}
	return cfg.CompareLines(a.End(), b.End())
}

func (b *builder) fail(kind SyntaxErrorKind) *SyntaxError {
	return &SyntaxError{Path: b.path, Kind: kind}
}

func (b *builder) qualifiedName(raw string) (cfg.QualifiedName, error) {
	name, err := cfg.QualifiedNameFromBytes(raw)
	if err != nil {
		return name, b.fail(InvalidName{Err: err})
	}
	return name, nil
}

func (b *builder) identifier(raw string) (cfg.Identifier, error) {
	name, err := cfg.IdentifierFromBytes(raw)
	if err != nil {
		return name, b.fail(InvalidName{Err: err})
	}
	return name, nil
}

func (class namedRawClass) classRef(b *builder) (cfg.ClassRef, error) {
	name, err := b.qualifiedName(class.name)
	return cfg.NamedClass{Name: name}, err
}

func (class anonymousRawClass) classRef(b *builder) (cfg.ClassRef, error) {
	place := anonymousPlace{lines: b.index.lineSpan(class.span), start: class.span.Start}
	first, _ := slices.BinarySearchFunc(b.anonymous, anonymousPlace{lines: place.lines}, compareAnonymousPlaces)
	at, _ := slices.BinarySearchFunc(b.anonymous, place, compareAnonymousPlaces)
	return cfg.AnonymousClass{File: b.path, Lines: place.lines, Ordinal: uint32(at - first)}, nil
}

func (b *builder) hook(name string, at uint32) (cfg.HookKind, error) {
	switch {
	case strings.EqualFold(name, hookGet):
		return cfg.HookGet, nil
	case strings.EqualFold(name, hookSet):
		return cfg.HookSet, nil
	}
	return 0, b.fail(UnknownPropertyHook{Name: encoding.Encode(name), Line: b.index.line(at)})
}

func (mainRawKey) functionKey(b *builder) (cfg.FunctionKey, error) {
	return cfg.MainKey{File: b.path}, nil
}

func (key functionRawKey) functionKey(b *builder) (cfg.FunctionKey, error) {
	name, err := b.qualifiedName(key.name)
	return cfg.NamedFunctionKey{Name: name}, err
}

func (key methodRawKey) functionKey(b *builder) (cfg.FunctionKey, error) {
	class, err := key.class.classRef(b)
	if err != nil {
		return nil, err
	}
	method, err := b.identifier(key.method)
	return cfg.MethodKey{Class: class, Method: method}, err
}

func (key hookRawKey) functionKey(b *builder) (cfg.FunctionKey, error) {
	if key.class == nil {
		return nil, b.fail(MemberOutsideClass{Line: b.index.line(key.at)})
	}
	class, err := key.class.classRef(b)
	if err != nil {
		return nil, err
	}
	property, err := b.identifier(key.property)
	if err != nil {
		return nil, err
	}
	hook, err := b.hook(key.hook, key.at)
	return cfg.PropertyHookKey{Class: class, Property: property, Hook: hook}, err
}

type keyed struct {
	key cfg.FunctionKey
	raw rawFunction
}

type rankedClosure struct {
	lines    cfg.LineSpan
	deferred bool
	root     cfg.FunctionKey
	order    uint32
	raw      rawFunction
}

func compareBools(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

func compareRankedClosures(a, b rankedClosure) int {
	if order := compareLineSpans(a.lines, b.lines); order != 0 {
		return order
	}
	if order := compareBools(a.deferred, b.deferred); order != 0 {
		return order
	}
	if order := cfg.CompareFunctionKeys(a.root, b.root); order != 0 {
		return order
	}
	return cmp.Compare(a.order, b.order)
}

func (b *builder) rankClosures(closures []enclosed) ([]keyed, error) {
	ranked := make([]rankedClosure, len(closures))
	for index, closure := range closures {
		root, err := closure.key.root.functionKey(b)
		if err != nil {
			return nil, err
		}
		key := closure.key
		ranked[index] = rankedClosure{lines: b.index.lineSpan(key.span), deferred: key.deferred, root: root, order: key.order, raw: closure.function}
	}
	slices.SortFunc(ranked, compareRankedClosures)
	keys := make([]keyed, len(ranked))
	ordinal := uint32(0)
	for index, closure := range ranked {
		ordinal++
		if index == 0 || ranked[index-1].lines != closure.lines {
			ordinal = 0
		}
		keys[index] = keyed{key: cfg.ClosureKey{File: b.path, Lines: closure.lines, Ordinal: ordinal}, raw: closure.raw}
	}
	return keys, nil
}

func compareKeyed(a, b keyed) int {
	if order := cmp.Compare(a.raw.span.Start, b.raw.span.Start); order != 0 {
		return order
	}
	if order := cmp.Compare(b.raw.span.End, a.raw.span.End); order != 0 {
		return order
	}
	return cfg.CompareFunctionKeys(a.key, b.key)
}

func (b *builder) function(function keyed) FunctionSource {
	constructs := function.raw.constructs
	slices.SortStableFunc(constructs, func(left, right Construct) int {
		return compareConstructIDs(left.id(), right.id())
	})
	return FunctionSource{
		key:         function.key,
		span:        b.index.span(function.raw.span),
		declaration: b.index.line(function.raw.declaration),
		bytes:       function.raw.span,
		braced:      function.raw.braced,
		constructs:  constructs,
		sites:       function.raw.sites,
	}
}

func (b *builder) build(found collected) ([]FunctionSource, error) {
	b.anonymous = make([]anonymousPlace, len(found.anonymous))
	for index, span := range found.anonymous {
		b.anonymous[index] = anonymousPlace{lines: b.index.lineSpan(span), start: span.Start}
	}
	slices.SortFunc(b.anonymous, compareAnonymousPlaces)
	keys := make([]keyed, 0, len(found.declared)+len(found.closures))
	for _, declaration := range found.declared {
		key, err := declaration.key.functionKey(b)
		if err != nil {
			return nil, err
		}
		keys = append(keys, keyed{key: key, raw: declaration.function})
	}
	ranked, err := b.rankClosures(found.closures)
	if err != nil {
		return nil, err
	}
	keys = append(keys, ranked...)
	slices.SortFunc(keys, compareKeyed)
	functions := make([]FunctionSource, len(keys))
	for index, function := range keys {
		functions[index] = b.function(function)
	}
	return functions, nil
}

func startingOn(functions []FunctionSource, line cfg.Line, fits func(*Construct) bool) []*Construct {
	var found []*Construct
	for index := range functions {
		constructs := functions[index].constructs
		for at := range constructs {
			if constructs[at].span.Start.Line == line && fits(&constructs[at]) {
				found = append(found, &constructs[at])
			}
		}
	}
	return found
}

func markOne(candidates []*Construct, marker Marker, none MarkerProblem, several func(int) MarkerProblem) MarkerProblem {
	switch len(candidates) {
	case 1:
		candidates[0].marker = &marker
		return nil
	case 0:
		return none
	}
	return several(len(candidates))
}

func closingOn(functions []FunctionSource, line cfg.Line) (*FunctionSource, bool) {
	var closing *FunctionSource
	for index := range functions {
		function := &functions[index]
		if function.span.End.Line != line {
			continue
		}
		if closing == nil || closesLater(function, closing) {
			closing = function
		}
	}
	return closing, closing != nil
}

func closesLater(candidate, best *FunctionSource) bool {
	if order := comparePositions(candidate.span.Start, best.span.Start); order != 0 {
		return order > 0
	}
	return comparePositions(candidate.span.End, best.span.End) <= 0
}

func (nonEmptyRequest) attach(functions []FunctionSource, line cfg.Line, reason string) MarkerProblem {
	return markOne(
		startingOn(functions, line, (*Construct).isLoop),
		Marker{Claim: NonEmpty{}, Reason: reason},
		NoLoop{},
		func(count int) MarkerProblem { return SeveralLoops{Count: count} },
	)
}

func (wanted outcomeRequest) attach(functions []FunctionSource, line cfg.Line, reason string) MarkerProblem {
	fits := func(construct *Construct) bool { return !construct.isLoop() && construct.hasOutcome(wanted.kind) }
	return markOne(
		startingOn(functions, line, fits),
		Marker{Claim: Impossible{Kind: wanted.kind}, Reason: reason},
		NoOutcome{Kind: wanted.kind},
		func(count int) MarkerProblem { return SeveralOutcomes{Kind: wanted.kind, Constructs: count} },
	)
}

func (closingLineRequest) attach(functions []FunctionSource, line cfg.Line, reason string) MarkerProblem {
	closing, found := closingOn(functions, line)
	if !found {
		return Unnamed{}
	}
	closing.closingMarker = &reason
	return nil
}

func (b *builder) attachMarkers(functions []FunctionSource, found []rawMarker) []StrayMarker {
	var stray []StrayMarker
	for _, marker := range found {
		line := b.index.line(marker.offset)
		problem := marker.problem
		if problem == nil {
			problem = marker.request.attach(functions, line, marker.reason)
		}
		if problem != nil {
			stray = append(stray, StrayMarker{Line: line, Problem: problem})
		}
	}
	return stray
}

type parsed struct {
	file    *SourceFile
	builder *builder
	version token.Version
}

func Parse(path cfg.FilePath, src string) (*SourceFile, error) {
	result, err := parse(path, src)
	return result.file, err
}

func ParseOutlined(path cfg.FilePath, src string) (*SourceFile, Outline, error) {
	result, err := parse(path, src)
	if err != nil {
		return nil, Outline{}, err
	}
	return result.file, outline(src, result.version, result.file.functions, result.builder.index), nil
}

func parse(path cfg.FilePath, src string) (result parsed, err error) {
	if len(src) >= sourceLimit {
		return parsed{}, &SyntaxError{Path: path, Kind: TooLarge{Bytes: len(src)}}
	}
	tree, err := grammars.Parse(src)
	if err != nil {
		return parsed{}, fmt.Errorf(errParser, path, err)
	}
	defer func() {
		if closeErr := tree.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf(errFreeTree, path, closeErr))
		}
	}()
	b := &builder{path: path, index: lineIndex{lines: ast.NewLines(src)}}
	if len(tree.Errors) > 0 {
		first := tree.Errors[0]
		return parsed{}, b.fail(ParseFailure{Position: b.index.position(first.Start), Message: first.Message})
	}
	functions, err := b.build(collect(tree, src, b.index))
	if err != nil {
		return parsed{}, err
	}
	stray := b.attachMarkers(functions, markers(src, tree.Version))
	file := &SourceFile{path: path, functions: functions, strayMarkers: stray}
	return parsed{file: file, builder: b, version: tree.Version}, nil
}
