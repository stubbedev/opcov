package cfg

import (
	"cmp"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/encoding"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	mainPrefix           = "{main}@"
	closurePrefix        = "{closure}@"
	anonymousClassPrefix = "class@anonymous@"
	ordinalSeparator     = "#"
	memberSeparator      = "::"
	locationSeparator    = ":"
	lineSeparator        = "-"
	namespaceSeparator   = "\\"
	propertySigil        = "$"
	hookGetName          = "get"
	hookSetName          = "set"
	underscore           = '_'
	nul                  = 0
	asciiLimit           = 0x80
	digitZero            = '0'
	digitNine            = '9'
	lowerA               = 'a'
	lowerZ               = 'z'
	upperA               = 'A'
	upperZ               = 'Z'
	decimalBase          = 10
	ordinalBits          = 32
	errKey               = "cannot parse `%s`: %s"
	reasonEmptyFilePath  = "the file path is empty"
	reasonNulInFilePath  = "the file path contains a NUL byte"
	reasonIdentifier     = "a name is not a valid PHP identifier"
	reasonQualifiedName  = "a name is not a valid namespaced PHP name"
	reasonMissingLines   = "the `:<start>-<end>` line span is missing"
	reasonLineNumber     = "a line number is not a canonical positive integer"
	reasonInvertedLines  = "the line span ends before it starts"
	reasonOrdinal        = "the `#<n>` ordinal is not a canonical integer of at least 1"
	reasonNotCanonical   = "a `%` is neither `%25` nor the uppercase `%XX` escape of a byte that is not valid UTF-8"
)

type KeyErrorReason uint8

const (
	EmptyFilePath KeyErrorReason = iota
	NulInFilePath
	InvalidIdentifier
	InvalidQualifiedName
	MissingLineSpan
	InvalidLineNumber
	InvertedLineSpan
	InvalidOrdinal
	NotCanonical
)

var keyErrorReasonTexts = [...]string{
	EmptyFilePath:        reasonEmptyFilePath,
	NulInFilePath:        reasonNulInFilePath,
	InvalidIdentifier:    reasonIdentifier,
	InvalidQualifiedName: reasonQualifiedName,
	MissingLineSpan:      reasonMissingLines,
	InvalidLineNumber:    reasonLineNumber,
	InvertedLineSpan:     reasonInvertedLines,
	InvalidOrdinal:       reasonOrdinal,
	NotCanonical:         reasonNotCanonical,
}

func (r KeyErrorReason) String() string {
	return keyErrorReasonTexts[r]
}

type KeyError struct {
	Input  string
	Reason KeyErrorReason
}

func (e *KeyError) Error() string {
	return fmt.Sprintf(errKey, e.Input, e.Reason)
}

func keyError(input string, reason KeyErrorReason) *KeyError {
	return &KeyError{Input: input, Reason: reason}
}

type nameRule interface {
	violation(raw string) (KeyErrorReason, bool)
}

type Name[R nameRule] struct {
	text string
}

type (
	filePathRule      struct{}
	identifierRule    struct{}
	qualifiedNameRule struct{}
)

type (
	FilePath      = Name[filePathRule]
	Identifier    = Name[identifierRule]
	QualifiedName = Name[qualifiedNameRule]
)

var (
	FilePathFromBytes      = nameFromBytes[filePathRule]
	IdentifierFromBytes    = nameFromBytes[identifierRule]
	QualifiedNameFromBytes = nameFromBytes[qualifiedNameRule]
	ParseFilePath          = parseName[filePathRule]
	ParseIdentifier        = parseName[identifierRule]
	ParseQualifiedName     = parseName[qualifiedNameRule]
	DecodeFilePath         = decodeName[filePathRule]
)

func (filePathRule) violation(raw string) (KeyErrorReason, bool) {
	if len(raw) == 0 {
		return EmptyFilePath, true
	}
	if strings.IndexByte(raw, nul) >= 0 {
		return NulInFilePath, true
	}
	return 0, false
}

func (identifierRule) violation(raw string) (KeyErrorReason, bool) {
	return InvalidIdentifier, !isIdentifier(raw)
}

func (qualifiedNameRule) violation(raw string) (KeyErrorReason, bool) {
	for segment := range strings.SplitSeq(raw, namespaceSeparator) {
		if !isIdentifier(segment) {
			return InvalidQualifiedName, true
		}
	}
	return 0, false
}

func isIdentifier(name string) bool {
	if len(name) == 0 {
		return false
	}
	if first := name[0]; first != underscore && !isAlpha(first) && first < asciiLimit {
		return false
	}
	for i := 1; i < len(name); i++ {
		if c := name[i]; c != underscore && !isAlpha(c) && !isDigit(c) && c < asciiLimit {
			return false
		}
	}
	return true
}

func isAlpha(c byte) bool {
	return (c >= lowerA && c <= lowerZ) || (c >= upperA && c <= upperZ)
}

func isDigit(c byte) bool {
	return c >= digitZero && c <= digitNine
}

func nameFromBytes[R nameRule](raw string) (Name[R], error) {
	text := encoding.Encode(raw)
	var rule R
	if reason, violated := rule.violation(raw); violated {
		return Name[R]{}, keyError(text, reason)
	}
	return Name[R]{text: text}, nil
}

func parseName[R nameRule](text string) (Name[R], error) {
	raw, err := encoding.Decode(text)
	if err != nil {
		return Name[R]{}, keyError(text, NotCanonical)
	}
	var rule R
	if reason, violated := rule.violation(raw); violated {
		return Name[R]{}, keyError(text, reason)
	}
	return Name[R]{text: text}, nil
}

func decodeName[R nameRule](d *strictjson.Decoder) (Name[R], error) {
	text, err := d.String()
	if err != nil {
		return Name[R]{}, err
	}
	name, err := parseName[R](text)
	if err != nil {
		return Name[R]{}, d.Custom(err)
	}
	return name, nil
}

func (n Name[R]) String() string {
	return n.text
}

func (n Name[R]) Bytes() string {
	return encoding.Unescape(n.text)
}

func (n Name[R]) EncodeJSON(e *strictjson.Encoder) {
	e.String(n.text)
}

type LineSpan struct {
	start Line
	end   Line
}

func NewLineSpan(start, end Line) (LineSpan, bool) {
	return LineSpan{start: start, end: end}, start.number <= end.number
}

func (s LineSpan) Start() Line {
	return s.start
}

func (s LineSpan) End() Line {
	return s.end
}

func (s LineSpan) String() string {
	return s.start.String() + lineSeparator + s.end.String()
}

func compareLineSpans(a, b LineSpan) int {
	return cmp.Or(cmp.Compare(a.start.number, b.start.number), cmp.Compare(a.end.number, b.end.number))
}

func parsePositive(text string) (uint32, bool) {
	if len(text) == 0 || text[0] == digitZero {
		return 0, false
	}
	for i := range len(text) {
		if !isDigit(text[i]) {
			return 0, false
		}
	}
	number, err := strconv.ParseUint(text, decimalBase, ordinalBits)
	return uint32(number), err == nil
}

func parseLine(text string) (Line, error) {
	number, ok := parsePositive(text)
	if !ok {
		return Line{}, keyError(text, InvalidLineNumber)
	}
	return Line{number: number}, nil
}

func ParseLineSpan(text string) (LineSpan, error) {
	start, end, found := strings.Cut(text, lineSeparator)
	if !found {
		return LineSpan{}, keyError(text, MissingLineSpan)
	}
	first, err := parseLine(start)
	if err != nil {
		return LineSpan{}, err
	}
	last, err := parseLine(end)
	if err != nil {
		return LineSpan{}, err
	}
	span, ok := NewLineSpan(first, last)
	if !ok {
		return LineSpan{}, keyError(text, InvertedLineSpan)
	}
	return span, nil
}

type location struct {
	file    FilePath
	lines   LineSpan
	ordinal uint32
}

func parseLocation(text string) (location, error) {
	file, rest, located := strings.CutLast(text, locationSeparator)
	if !located {
		return location{}, keyError(text, MissingLineSpan)
	}
	lines, ordinalText, numbered := strings.Cut(rest, ordinalSeparator)
	var ordinal uint32
	if numbered {
		number, ok := parsePositive(ordinalText)
		if !ok {
			return location{}, keyError(ordinalText, InvalidOrdinal)
		}
		ordinal = number
	}
	path, err := ParseFilePath(file)
	if err != nil {
		return location{}, err
	}
	span, err := ParseLineSpan(lines)
	if err != nil {
		return location{}, err
	}
	return location{file: path, lines: span, ordinal: ordinal}, nil
}

func (l location) format(prefix string) string {
	text := prefix + l.file.text + locationSeparator + l.lines.String()
	if l.ordinal == 0 {
		return text
	}
	return text + ordinalSeparator + strconv.FormatUint(uint64(l.ordinal), decimalBase)
}

func compareLocations(a, b location) int {
	return cmp.Or(cmp.Compare(a.file.text, b.file.text), compareLineSpans(a.lines, b.lines), cmp.Compare(a.ordinal, b.ordinal))
}

type HookKind uint8

const (
	HookGet HookKind = iota
	HookSet
)

var hookNames = [...]string{HookGet: hookGetName, HookSet: hookSetName}

func (h HookKind) String() string {
	return hookNames[h]
}

func parseHook(text string) (HookKind, bool) {
	for hook, name := range hookNames {
		if name == text {
			return HookKind(hook), true
		}
	}
	return 0, false
}

type ClassRef interface {
	fmt.Stringer
	NamedFile() (FilePath, bool)
	InFile(file FilePath) ClassRef
	classRank() int
}

type NamedClass struct {
	Name QualifiedName
}

type AnonymousClass struct {
	File    FilePath
	Lines   LineSpan
	Ordinal uint32
}

func (c NamedClass) String() string {
	return c.Name.text
}

func (NamedClass) NamedFile() (FilePath, bool) {
	return FilePath{}, false
}

func (c NamedClass) InFile(FilePath) ClassRef {
	return c
}

func (NamedClass) classRank() int {
	return 0
}

func (c AnonymousClass) location() location {
	return location{file: c.File, lines: c.Lines, ordinal: c.Ordinal}
}

func (c AnonymousClass) String() string {
	return c.location().format(anonymousClassPrefix)
}

func (c AnonymousClass) NamedFile() (FilePath, bool) {
	return c.File, true
}

func (c AnonymousClass) InFile(file FilePath) ClassRef {
	c.File = file
	return c
}

func (AnonymousClass) classRank() int {
	return 1
}

func CompareClasses(a, b ClassRef) int {
	if order := cmp.Compare(a.classRank(), b.classRank()); order != 0 {
		return order
	}
	if named, isNamed := a.(NamedClass); isNamed {
		return cmp.Compare(named.Name.text, b.(NamedClass).Name.text)
	}
	return compareLocations(a.(AnonymousClass).location(), b.(AnonymousClass).location())
}

func ParseClassRef(text string) (ClassRef, error) {
	if located, anonymous := strings.CutPrefix(text, anonymousClassPrefix); anonymous {
		place, err := parseLocation(located)
		if err != nil {
			return nil, err
		}
		return AnonymousClass{File: place.file, Lines: place.lines, Ordinal: place.ordinal}, nil
	}
	name, err := ParseQualifiedName(text)
	if err != nil {
		return nil, err
	}
	return NamedClass{Name: name}, nil
}

type FunctionKey interface {
	fmt.Stringer
	NamedFile() (FilePath, bool)
	InFile(file FilePath) FunctionKey
	keyRank() int
}

type MainKey struct {
	File FilePath
}

type NamedFunctionKey struct {
	Name QualifiedName
}

type MethodKey struct {
	Class  ClassRef
	Method Identifier
}

type PropertyHookKey struct {
	Class    ClassRef
	Property Identifier
	Hook     HookKind
}

type ClosureKey struct {
	File    FilePath
	Lines   LineSpan
	Ordinal uint32
}

func (k MainKey) String() string {
	return mainPrefix + k.File.text
}

func (k MainKey) NamedFile() (FilePath, bool) {
	return k.File, true
}

func (MainKey) InFile(file FilePath) FunctionKey {
	return MainKey{File: file}
}

func (MainKey) keyRank() int {
	return 0
}

func (k NamedFunctionKey) String() string {
	return k.Name.text
}

func (NamedFunctionKey) NamedFile() (FilePath, bool) {
	return FilePath{}, false
}

func (k NamedFunctionKey) InFile(FilePath) FunctionKey {
	return k
}

func (NamedFunctionKey) keyRank() int {
	return 1
}

func (k MethodKey) String() string {
	return k.Class.String() + memberSeparator + k.Method.text
}

func (k MethodKey) NamedFile() (FilePath, bool) {
	return k.Class.NamedFile()
}

func (k MethodKey) InFile(file FilePath) FunctionKey {
	return MethodKey{Class: k.Class.InFile(file), Method: k.Method}
}

func (MethodKey) keyRank() int {
	return 2
}

func (k PropertyHookKey) String() string {
	return k.Class.String() + memberSeparator + k.Member()
}

func (k PropertyHookKey) Member() string {
	return propertySigil + k.Property.text + memberSeparator + k.Hook.String()
}

func (k PropertyHookKey) NamedFile() (FilePath, bool) {
	return k.Class.NamedFile()
}

func (k PropertyHookKey) InFile(file FilePath) FunctionKey {
	return PropertyHookKey{Class: k.Class.InFile(file), Property: k.Property, Hook: k.Hook}
}

func (PropertyHookKey) keyRank() int {
	return 3
}

func (k ClosureKey) location() location {
	return location{file: k.File, lines: k.Lines, ordinal: k.Ordinal}
}

func (k ClosureKey) String() string {
	return k.location().format(closurePrefix)
}

func (k ClosureKey) NamedFile() (FilePath, bool) {
	return k.File, true
}

func (k ClosureKey) InFile(file FilePath) FunctionKey {
	k.File = file
	return k
}

func (ClosureKey) keyRank() int {
	return 4
}

func CompareFunctionKeys(a, b FunctionKey) int {
	if order := cmp.Compare(a.keyRank(), b.keyRank()); order != 0 {
		return order
	}
	switch left := a.(type) {
	case MainKey:
		return cmp.Compare(left.File.text, b.(MainKey).File.text)
	case NamedFunctionKey:
		return cmp.Compare(left.Name.text, b.(NamedFunctionKey).Name.text)
	case MethodKey:
		right := b.(MethodKey)
		return cmp.Or(CompareClasses(left.Class, right.Class), cmp.Compare(left.Method.text, right.Method.text))
	case PropertyHookKey:
		right := b.(PropertyHookKey)
		return cmp.Or(CompareClasses(left.Class, right.Class), cmp.Compare(left.Property.text, right.Property.text), cmp.Compare(left.Hook, right.Hook))
	}
	return compareLocations(a.(ClosureKey).location(), b.(ClosureKey).location())
}

func MemberKey(class ClassRef, raw string) (FunctionKey, error) {
	name := encoding.Encode(raw)
	if owner, member, found := strings.CutLast(name, memberSeparator); found {
		if property, hook, ok := hookMember(owner, member); ok {
			return PropertyHookKey{Class: class, Property: property, Hook: hook}, nil
		}
	}
	method, err := ParseIdentifier(name)
	if err != nil {
		return nil, err
	}
	return MethodKey{Class: class, Method: method}, nil
}

func hookMember(property, hook string) (Identifier, HookKind, bool) {
	kind, isHook := parseHook(hook)
	if !isHook {
		return Identifier{}, 0, false
	}
	name, sigiled := strings.CutPrefix(property, propertySigil)
	if !sigiled {
		return Identifier{}, 0, false
	}
	identifier, err := ParseIdentifier(name)
	if err != nil {
		return Identifier{}, 0, false
	}
	return identifier, kind, true
}

func ParseFunctionKey(text string) (FunctionKey, error) {
	key, err := parseKey(text)
	if invalid, ok := errors.AsType[*KeyError](err); ok {
		return nil, keyError(text, invalid.Reason)
	}
	return key, err
}

func parseKey(text string) (FunctionKey, error) {
	if file, isMain := strings.CutPrefix(text, mainPrefix); isMain {
		path, err := ParseFilePath(file)
		if err != nil {
			return nil, err
		}
		return MainKey{File: path}, nil
	}
	if located, isClosure := strings.CutPrefix(text, closurePrefix); isClosure {
		place, err := parseLocation(located)
		if err != nil {
			return nil, err
		}
		return ClosureKey{File: place.file, Lines: place.lines, Ordinal: place.ordinal}, nil
	}
	owner, member, isMember := strings.CutLast(text, memberSeparator)
	if !isMember {
		name, err := ParseQualifiedName(text)
		if err != nil {
			return nil, err
		}
		return NamedFunctionKey{Name: name}, nil
	}
	if key, isHook, err := parsePropertyHook(owner, member); isHook {
		return key, err
	}
	class, err := ParseClassRef(owner)
	if err != nil {
		return nil, err
	}
	method, err := ParseIdentifier(member)
	if err != nil {
		return nil, err
	}
	return MethodKey{Class: class, Method: method}, nil
}

func parsePropertyHook(owner, member string) (FunctionKey, bool, error) {
	class, property, found := strings.CutLast(owner, memberSeparator)
	if !found {
		return nil, false, nil
	}
	name, hook, isHook := hookMember(property, member)
	if !isHook {
		return nil, false, nil
	}
	ref, err := ParseClassRef(class)
	if err != nil {
		return nil, true, err
	}
	return PropertyHookKey{Class: ref, Property: name, Hook: hook}, true, nil
}

func EncodeFunctionKey(e *strictjson.Encoder, key FunctionKey) {
	e.String(key.String())
}

func DecodeFunctionKey(d *strictjson.Decoder) (FunctionKey, error) {
	text, err := d.String()
	if err != nil {
		return nil, err
	}
	key, err := ParseFunctionKey(text)
	if err != nil {
		return nil, d.Custom(err)
	}
	return key, nil
}
