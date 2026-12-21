package cfg_test

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	canonicalKeyCases   = "canonical_keys.txt"
	malformedKeyCases   = "malformed_keys.txt"
	movedKeyCases       = "moved_keys.txt"
	memberKeyCases      = "member_keys.txt"
	invalidNameCases    = "invalid_names.txt"
	shapeMain           = "main"
	shapeFunction       = "function"
	shapeMethod         = "method"
	shapeHook           = "hook"
	shapeClosure        = "closure"
	classNamed          = "named"
	hookGet             = "get"
	nameKindFile        = "file"
	movedTarget         = "src/a.php"
	reasonNames         = "EmptyFilePath NulInFilePath InvalidIdentifier InvalidQualifiedName MissingLineSpan InvalidLineNumber InvertedLineSpan InvalidOrdinal NotCanonical"
	spanText            = "2-3"
	spanStart           = 2
	spanEnd             = 3
	pieceSeparator      = "|"
	identifierFirst     = "A|z|_|é|\xe9|\xff|\xc3"
	identifierRest      = "A|z|_|9|é|\xe9|\x80"
	pathPieces          = "a|0|:|@|$|#|_|.|-| |%|%E9|é|\xe9|\xc3|/"
	pathPrefix          = "/"
	namespaceSeparator  = `\`
	memberSeparator     = "::"
	propertySigil       = "$"
	hookKinds           = "get set"
	keyAlphabet         = `%0123456789ABCDEFabcdef:@#$\{}-`
	printableSamples    = "aZ09 _-:@#$%{}\\/.é中ü€"
	propertySeed        = 236
	propertyCases       = 256
	maxIdentifierRest   = 8
	maxSegments         = 3
	maxPathPieces       = 12
	maxLine             = 100_000
	maxOrdinal          = 4
	maxRandomText       = 40
	maxKeyAlphabetText  = 30
	keyShapes           = 5
	errBuildName        = "build %s from %q: %v"
	errUnknownShape     = "unknown key shape %q"
	errDisplay          = "display of %q is %q"
	errParseKey         = "parse of %q: %v"
	errParsedKey        = "parse of %q gives %q"
	errKeyJSON          = "JSON of %q is %s, want %s"
	errKeyDecode        = "decode of %s: %v"
	errDecodedKey       = "decode of %s gives %q"
	errAccepted         = "%q is accepted as %q"
	errNotKeyError      = "%q is rejected with %v, not a key error"
	errReason           = "%q is rejected for %s, want %s"
	errInput            = "%q names input %q"
	errMoved            = "%q moved to %s is %q, want %q"
	errMovedFile        = "%q moved to %s changes whether it names a file"
	errMember           = "member %q of %s: %v"
	errMemberKey        = "member %q of %s is %q, want %q"
	errMemberMismatch   = "member key %q differs from parsed %q"
	errNameAccepted     = "%s %q is accepted"
	errUnknownReason    = "unknown reason %s"
	errNameBytes        = "%q gives back %q"
	errInvertedSpan     = "an inverted span is accepted"
	errSpanDisplay      = "span displays as %q, want %q"
	errNonCanonicalTest = "%q parses to %q, which is not the same text"
)

func reasonNamed(t *testing.T, name string) cfg.KeyErrorReason {
	t.Helper()
	reasons := []cfg.KeyErrorReason{
		cfg.EmptyFilePath, cfg.NulInFilePath, cfg.InvalidIdentifier, cfg.InvalidQualifiedName, cfg.MissingLineSpan,
		cfg.InvalidLineNumber, cfg.InvertedLineSpan, cfg.InvalidOrdinal, cfg.NotCanonical,
	}
	for index, candidate := range strings.Fields(reasonNames) {
		if candidate == name {
			return reasons[index]
		}
	}
	t.Fatalf(errUnknownReason, name)
	return 0
}

func must[T any](t *testing.T, what, raw string, build func(string) (T, error)) T {
	t.Helper()
	value, err := build(raw)
	if err != nil {
		t.Fatalf(errBuildName, what, raw, err)
	}
	return value
}

func classField(t *testing.T, fields []string) (cfg.ClassRef, []string) {
	t.Helper()
	if fields[0] == classNamed {
		return cfg.NamedClass{Name: must(t, classNamed, fields[1], cfg.QualifiedNameFromBytes)}, fields[2:]
	}
	return cfg.AnonymousClass{
		File:    must(t, nameKindFile, fields[1], cfg.FilePathFromBytes),
		Lines:   span(t, number(t, fields[2]), number(t, fields[3])),
		Ordinal: number(t, fields[4]),
	}, fields[5:]
}

func hookField(field string) cfg.HookKind {
	if field == hookGet {
		return cfg.HookGet
	}
	return cfg.HookSet
}

func keyShape(t *testing.T, fields []string) cfg.FunctionKey {
	t.Helper()
	switch fields[0] {
	case shapeMain:
		return cfg.MainKey{File: must(t, shapeMain, fields[1], cfg.FilePathFromBytes)}
	case shapeFunction:
		return cfg.NamedFunctionKey{Name: must(t, shapeFunction, fields[1], cfg.QualifiedNameFromBytes)}
	case shapeMethod:
		class, rest := classField(t, fields[1:])
		return cfg.MethodKey{Class: class, Method: must(t, shapeMethod, rest[0], cfg.IdentifierFromBytes)}
	case shapeHook:
		class, rest := classField(t, fields[1:])
		return cfg.PropertyHookKey{Class: class, Property: must(t, shapeHook, rest[0], cfg.IdentifierFromBytes), Hook: hookField(rest[1])}
	case shapeClosure:
		return cfg.ClosureKey{
			File:    must(t, shapeClosure, fields[1], cfg.FilePathFromBytes),
			Lines:   span(t, number(t, fields[2]), number(t, fields[3])),
			Ordinal: number(t, fields[4]),
		}
	}
	t.Fatalf(errUnknownShape, fields[0])
	return nil
}

func assertRoundTrip(t *testing.T, key cfg.FunctionKey, text string) {
	t.Helper()
	if got := key.String(); got != text {
		t.Errorf(errDisplay, text, got)
	}
	parsed, err := cfg.ParseFunctionKey(text)
	if err != nil {
		t.Errorf(errParseKey, text, err)
		return
	}
	if cfg.CompareFunctionKeys(parsed, key) != 0 {
		t.Errorf(errParsedKey, text, parsed)
	}
	data := encodeWith(t, func(e *strictjson.Encoder) { cfg.EncodeFunctionKey(e, key) })
	want := encodeWith(t, func(e *strictjson.Encoder) { e.String(text) })
	if string(data) != string(want) {
		t.Errorf(errKeyJSON, text, data, want)
	}
	decoded, err := decode(t, data, cfg.DecodeFunctionKey)
	if err != nil {
		t.Errorf(errKeyDecode, data, err)
		return
	}
	if cfg.CompareFunctionKeys(decoded, key) != 0 {
		t.Errorf(errDecodedKey, data, decoded)
	}
}

func TestCanonicalStringsRoundTrip(t *testing.T) {
	for _, row := range casefile.Read(t, canonicalKeyCases) {
		assertRoundTrip(t, keyShape(t, row[1:]), row[0])
	}
}

func TestMalformedKeysAreRejectedWithTheReason(t *testing.T) {
	for _, row := range casefile.Fixed(t, malformedKeyCases, 2) {
		text, want := row[0], reasonNamed(t, row[1])
		key, err := cfg.ParseFunctionKey(text)
		if err == nil {
			t.Errorf(errAccepted, text, key)
			continue
		}
		keyErr, isKeyError := errors.AsType[*cfg.KeyError](err)
		if !isKeyError {
			t.Errorf(errNotKeyError, text, err)
			continue
		}
		if keyErr.Reason != want {
			t.Errorf(errReason, text, keyErr.Reason, want)
		}
		if keyErr.Input != text {
			t.Errorf(errInput, text, keyErr.Input)
		}
	}
}

func TestKeysAreMovedToAnotherFileWithTheirOrdinal(t *testing.T) {
	target := must(t, nameKindFile, movedTarget, cfg.ParseFilePath)
	for _, row := range casefile.Fixed(t, movedKeyCases, 2) {
		text, want := row[0], row[1]
		key := must(t, shapeMain, text, cfg.ParseFunctionKey)
		moved := key.InFile(target)
		if got := moved.String(); got != want {
			t.Errorf(errMoved, text, target, got, want)
		}
		_, before := key.NamedFile()
		_, after := moved.NamedFile()
		if before != after {
			t.Errorf(errMovedFile, text, target)
		}
	}
}

func TestMemberKeysAreBuiltFromBytes(t *testing.T) {
	for _, row := range casefile.Fixed(t, memberKeyCases, 3) {
		class := cfg.NamedClass{Name: must(t, classNamed, row[0], cfg.QualifiedNameFromBytes)}
		key, err := cfg.MemberKey(class, row[1])
		if err != nil {
			t.Errorf(errMember, row[1], class, err)
			continue
		}
		if got := key.String(); got != row[2] {
			t.Errorf(errMemberKey, row[1], class, got, row[2])
		}
	}
}

func TestInvalidNamesNameTheirEncodedInput(t *testing.T) {
	for _, row := range casefile.Fixed(t, invalidNameCases, 4) {
		_, err := cfg.IdentifierFromBytes(row[1])
		if row[0] == nameKindFile {
			_, err = cfg.FilePathFromBytes(row[1])
		}
		keyErr, isKeyError := errors.AsType[*cfg.KeyError](err)
		if !isKeyError {
			t.Errorf(errNameAccepted, row[0], row[1])
			continue
		}
		if want := reasonNamed(t, row[2]); keyErr.Reason != want {
			t.Errorf(errReason, row[1], keyErr.Reason, want)
		}
		if keyErr.Input != row[3] {
			t.Errorf(errInput, row[1], keyErr.Input)
		}
	}
}

func TestFilePathsGiveTheirBytesBack(t *testing.T) {
	for _, row := range casefile.Read(t, canonicalKeyCases) {
		if row[1] != shapeMain && row[1] != shapeClosure {
			continue
		}
		file := must(t, nameKindFile, row[2], cfg.FilePathFromBytes)
		if file.Bytes() != row[2] {
			t.Errorf(errNameBytes, row[2], file.Bytes())
		}
	}
}

func TestLineSpanRequiresOrderedLines(t *testing.T) {
	if _, ok := cfg.NewLineSpan(line(t, spanEnd), line(t, spanStart)); ok {
		t.Error(errInvertedSpan)
	}
	if got := span(t, spanStart, spanEnd).String(); got != spanText {
		t.Errorf(errSpanDisplay, got, spanText)
	}
}

type generator struct {
	t      *testing.T
	random *rand.Rand
}

func newGenerator(t *testing.T) generator {
	return generator{t: t, random: rand.New(rand.NewPCG(propertySeed, propertySeed))}
}

func (g generator) pieces(choices string, low, high int) string {
	options := strings.Split(choices, pieceSeparator)
	var out strings.Builder
	for range low + g.random.IntN(high-low) {
		out.WriteString(options[g.random.IntN(len(options))])
	}
	return out.String()
}

func (g generator) identifierBytes() string {
	return g.pieces(identifierFirst, 1, 2) + g.pieces(identifierRest, 0, maxIdentifierRest)
}

func (g generator) identifier() cfg.Identifier {
	return must(g.t, shapeMethod, g.identifierBytes(), cfg.IdentifierFromBytes)
}

func (g generator) qualifiedName() cfg.QualifiedName {
	segments := make([]string, 1+g.random.IntN(maxSegments))
	for index := range segments {
		segments[index] = g.identifierBytes()
	}
	return must(g.t, shapeFunction, strings.Join(segments, namespaceSeparator), cfg.QualifiedNameFromBytes)
}

func (g generator) path() cfg.FilePath {
	return must(g.t, nameKindFile, pathPrefix+g.pieces(pathPieces, 0, maxPathPieces)+scripts.Extension, cfg.FilePathFromBytes)
}

func (g generator) lines() cfg.LineSpan {
	a, b := 1+g.random.Uint32N(maxLine-1), 1+g.random.Uint32N(maxLine-1)
	return span(g.t, min(a, b), max(a, b))
}

func (g generator) ordinal() uint32 {
	switch g.random.IntN(3) {
	case 0:
		return 0
	case 1:
		return 1 + g.random.Uint32N(maxOrdinal-1)
	}
	return ^uint32(0)
}

func (g generator) class() cfg.ClassRef {
	if g.random.IntN(2) == 0 {
		return cfg.NamedClass{Name: g.qualifiedName()}
	}
	return cfg.AnonymousClass{File: g.path(), Lines: g.lines(), Ordinal: g.ordinal()}
}

func (g generator) hook() cfg.HookKind {
	if g.random.IntN(2) == 0 {
		return cfg.HookGet
	}
	return cfg.HookSet
}

func (g generator) key() cfg.FunctionKey {
	switch g.random.IntN(keyShapes) {
	case 0:
		return cfg.MainKey{File: g.path()}
	case 1:
		return cfg.NamedFunctionKey{Name: g.qualifiedName()}
	case 2:
		return cfg.MethodKey{Class: g.class(), Method: g.identifier()}
	case 3:
		return cfg.PropertyHookKey{Class: g.class(), Property: g.identifier(), Hook: g.hook()}
	}
	return cfg.ClosureKey{File: g.path(), Lines: g.lines(), Ordinal: g.ordinal()}
}

func (g generator) text(alphabet []rune, maxLength int) string {
	runes := make([]rune, g.random.IntN(maxLength+1))
	for index := range runes {
		runes[index] = alphabet[g.random.IntN(len(alphabet))]
	}
	return string(runes)
}

func TestCanonicalFormRoundTrips(t *testing.T) {
	g := newGenerator(t)
	for range propertyCases {
		key := g.key()
		assertRoundTrip(t, key, key.String())
	}
}

func TestParsingNeverAcceptsANonCanonicalString(t *testing.T) {
	g := newGenerator(t)
	printable, keyChars := []rune(printableSamples), []rune(keyAlphabet)
	for index := range propertyCases {
		text := g.text(printable, maxRandomText)
		if index%2 == 0 {
			text = g.text(keyChars, maxKeyAlphabetText)
		}
		if key, err := cfg.ParseFunctionKey(text); err == nil && key.String() != text {
			t.Errorf(errNonCanonicalTest, text, key)
		}
	}
}

func TestAMemberKeyEqualsTheParsedMemberText(t *testing.T) {
	g := newGenerator(t)
	kinds := strings.Fields(hookKinds)
	for range propertyCases {
		class, member := g.qualifiedName(), g.identifier()
		raw, name := member.Bytes(), member.String()
		if g.random.IntN(2) == 0 {
			kind := kinds[g.random.IntN(len(kinds))]
			raw = propertySigil + member.Bytes() + memberSeparator + kind
			name = propertySigil + member.String() + memberSeparator + kind
		}
		built, err := cfg.MemberKey(cfg.NamedClass{Name: class}, raw)
		if err != nil {
			t.Errorf(errMember, raw, class, err)
			continue
		}
		text := class.String() + memberSeparator + name
		parsed := must(t, shapeMethod, text, cfg.ParseFunctionKey)
		if cfg.CompareFunctionKeys(built, parsed) != 0 {
			t.Errorf(errMemberMismatch, built, parsed)
		}
	}
}
