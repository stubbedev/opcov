package report

import (
	"fmt"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/quote"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	memberSchema         = "schema"
	memberGenerator      = "generator"
	memberSettings       = "settings"
	memberPaths          = "paths"
	memberTests          = "tests"
	memberFiles          = "files"
	fieldOpcov           = "opcov"
	fieldPHP             = "php"
	fieldZTS             = "zts"
	fieldVM              = "vm"
	fieldCollectPaths    = "collect_paths"
	fieldExcludePaths    = "exclude_paths"
	fieldExcludePattern  = "exclude_pattern"
	fieldMode            = "mode"
	fieldRoot            = "root"
	fieldBucket          = "bucket"
	fieldClass           = "class"
	fieldSha256          = "sha256"
	fieldLines           = "lines"
	fieldFunctions       = "functions"
	fieldSpan            = "span"
	fieldOutcomes        = "outcomes"
	fieldLoops           = "loops"
	fieldID              = "id"
	fieldSite            = "site"
	fieldKind            = "kind"
	fieldLine            = "line"
	fieldHits            = "hits"
	fieldZero            = "zero"
	fieldSecond          = "second"
	structGenerator      = "Generator"
	structSettings       = "Settings"
	structPaths          = "RawPaths"
	structBucket         = "RawBucket"
	structFile           = "FileCoverage"
	structFunction       = "Function"
	structOutcome        = "OutcomeRecord"
	structLoop           = "Loop"
	expectSubject        = "a test name or a bucket object"
	expectSpan           = "an array of length 4"
	expectUniqueKeysForm = "an object of %s with unique keys"
)

var (
	generatorSpec = strictjson.Struct{Name: structGenerator, Fields: strictjson.Fields(fieldOpcov, fieldPHP, fieldZTS, fieldVM), DenyUnknown: true}
	settingsSpec  = strictjson.Struct{Name: structSettings, Fields: strictjson.Fields(fieldCollectPaths, fieldExcludePaths, fieldExcludePattern), DenyUnknown: true}
	pathsSpec     = strictjson.Struct{Name: structPaths, Fields: []strictjson.Field{{Name: fieldMode}, {Name: fieldRoot, Optional: true}}, DenyUnknown: true}
	bucketSpec    = strictjson.Struct{Name: structBucket, Fields: []strictjson.Field{{Name: fieldBucket}, {Name: fieldClass, Optional: true}}, DenyUnknown: true}
	fileSpec      = strictjson.Struct{Name: structFile, Fields: strictjson.Fields(fieldSha256, fieldLines, fieldFunctions), DenyUnknown: true}
	functionSpec  = strictjson.Struct{Name: structFunction, Fields: append(strictjson.Fields(fieldSpan, fieldOutcomes, fieldLoops), strictjson.Field{Name: fieldPaths, Optional: true}), DenyUnknown: true}
	outcomeSpec   = strictjson.Struct{Name: structOutcome, Fields: strictjson.Fields(fieldID, fieldSite, fieldKind, fieldLine, fieldSpan, fieldHits), DenyUnknown: true}
	loopSpec      = strictjson.Struct{Name: structLoop, Fields: strictjson.Fields(fieldID, fieldSite, fieldKind, fieldLine, fieldZero, fieldSecond), DenyUnknown: true}
	linesExpected = fmt.Sprintf(expectUniqueKeysForm, CollectionLines)
	keysExpected  = fmt.Sprintf(expectUniqueKeysForm, CollectionFunctions)
)

func custom[T any](d *strictjson.Decoder, value T, err error) (T, error) {
	if err != nil {
		return value, d.Custom(err)
	}
	return value, nil
}

func decodeOptional[T any](d *strictjson.Decoder, decode func(*strictjson.Decoder) (T, error)) (*T, error) {
	null, err := d.Null()
	if err != nil || null {
		return nil, err
	}
	value, err := decode(d)
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func encodeOptional[T any](e *strictjson.Encoder, value *T, encode func(*strictjson.Encoder, T)) {
	if value == nil {
		e.Null()
		return
	}
	encode(e, *value)
}

func encodeString(e *strictjson.Encoder, text string) {
	e.String(text)
}

func decodeString(d *strictjson.Decoder) (string, error) {
	return d.String()
}

func encodeGenerator(e *strictjson.Encoder, g Generator) {
	e.BeginObject()
	e.Key(fieldOpcov)
	e.String(g.Opcov)
	e.Key(fieldPHP)
	e.String(g.PHP)
	e.Key(fieldZTS)
	e.Bool(g.ZTS)
	e.Key(fieldVM)
	e.String(g.VM.String())
	e.EndObject()
}

func decodeGenerator(d *strictjson.Decoder) (Generator, error) {
	var g Generator
	err := d.Struct(generatorSpec, func(index int) (err error) {
		switch index {
		case 0:
			g.Opcov, err = d.String()
		case 1:
			g.PHP, err = d.String()
		case 2:
			g.ZTS, err = d.Bool()
		default:
			var vm int
			vm, err = d.Variant(vmKindEnum, vmKindNames)
			g.VM = VMKind(vm)
		}
		return err
	})
	return g, err
}

func encodePathSet(e *strictjson.Encoder, set PathSet) {
	strictjson.EncodeSlice(e, set.items, encodeString)
}

func decodePathSet(d *strictjson.Decoder) (PathSet, error) {
	items, err := strictjson.Slice(d, decodeString)
	if err != nil {
		return PathSet{}, err
	}
	return custom(d, PathSet{items: items}, ensureAscending(items, CollectionPathList, strings.Compare, quote.Debug))
}

func encodeSettings(e *strictjson.Encoder, s Settings) {
	e.BeginObject()
	e.Key(fieldCollectPaths)
	encodePathSet(e, s.CollectPaths)
	e.Key(fieldExcludePaths)
	encodePathSet(e, s.ExcludePaths)
	e.Key(fieldExcludePattern)
	encodeOptional(e, s.ExcludePattern, encodeString)
	e.EndObject()
}

func decodeSettings(d *strictjson.Decoder) (Settings, error) {
	var s Settings
	err := d.Struct(settingsSpec, func(index int) (err error) {
		switch index {
		case 0:
			s.CollectPaths, err = decodePathSet(d)
		case 1:
			s.ExcludePaths, err = decodePathSet(d)
		default:
			s.ExcludePattern, err = decodeOptional(d, decodeString)
		}
		return err
	})
	return s, err
}

func encodePaths(e *strictjson.Encoder, paths PathBase) {
	e.BeginObject()
	e.Key(fieldMode)
	e.String(paths.mode.String())
	if root, relative := paths.Root(); relative {
		e.Key(fieldRoot)
		e.String(root.text)
	}
	e.EndObject()
}

func decodePaths(d *strictjson.Decoder) (PathBase, error) {
	var mode PathMode
	var root *string
	err := d.Struct(pathsSpec, func(index int) (err error) {
		if index == 0 {
			var variant int
			variant, err = d.Variant(pathModeEnum, pathModeNames)
			mode = PathMode(variant)
			return err
		}
		root, err = decodeOptional(d, decodeString)
		return err
	})
	if err != nil {
		return PathBase{}, err
	}
	paths, err := pathBase(mode, root)
	return custom(d, paths, err)
}

func pathBase(mode PathMode, root *string) (PathBase, error) {
	switch {
	case mode == PathModeAbsolute && root != nil:
		return PathBase{}, &UnexpectedRootError{Root: *root}
	case mode == PathModeAbsolute:
		return AbsolutePaths(), nil
	case root == nil:
		return PathBase{}, &MissingRootError{}
	}
	parsed, err := NewRoot(*root)
	if err != nil {
		return PathBase{}, err
	}
	return RelativeTo(parsed), nil
}

func EncodeSubject(e *strictjson.Encoder, subject Subject) {
	bucket, isBucket := subject.(Bucket)
	if !isBucket {
		e.String(subject.String())
		return
	}
	e.BeginObject()
	e.Key(fieldBucket)
	e.String(bucket.kind.String())
	if class, hasClass := bucket.Class(); hasClass {
		e.Key(fieldClass)
		e.String(class)
	}
	e.EndObject()
}

func decodeSubject(d *strictjson.Decoder) (Subject, error) {
	found, err := d.Peek()
	if err != nil {
		return nil, err
	}
	if found != strictjson.KindObject {
		name, err := d.StringAs(expectSubject)
		return TestName(name), err
	}
	var name string
	var class *string
	err = d.Struct(bucketSpec, func(index int) (err error) {
		if index == 0 {
			name, err = d.String()
			return err
		}
		class, err = decodeOptional(d, decodeString)
		return err
	})
	if err != nil {
		return nil, err
	}
	bucket, err := NewBucket(name, class)
	return custom[Subject](d, bucket, err)
}

func encodeTests(e *strictjson.Encoder, tests TestTable) {
	strictjson.EncodeSlice(e, tests.subjects, EncodeSubject)
}

func decodeTests(d *strictjson.Decoder) (TestTable, error) {
	subjects, err := strictjson.Slice(d, decodeSubject)
	if err != nil {
		return TestTable{}, err
	}
	table, err := NewTestTable(subjects)
	return custom(d, table, err)
}

func EncodeSpan(e *strictjson.Encoder, span Span) {
	raw := span.raw()
	e.BeginArray()
	for _, part := range raw {
		e.Uint(uint64(part))
	}
	e.EndArray()
}

func decodeSpan(d *strictjson.Decoder) (Span, error) {
	var raw [spanParts]uint32
	count := 0
	err := d.Array(expectSpan, func() error {
		if count == spanParts {
			return d.InvalidLength(count+1, expectSpan)
		}
		part, err := d.Uint32()
		raw[count] = part
		count++
		return err
	})
	if err != nil {
		return Span{}, err
	}
	if count != spanParts {
		return Span{}, d.InvalidLength(count, expectSpan)
	}
	span, err := NewSpan(raw)
	return custom(d, span, err)
}

func encodeHits(e *strictjson.Encoder, hits HitSet) {
	e.BeginArray()
	for _, index := range hits.indexes {
		e.Uint(uint64(index))
	}
	e.EndArray()
}

func decodeTestIndex(d *strictjson.Decoder) (TestIndex, error) {
	index, err := d.Uint32()
	return TestIndex(index), err
}

func decodeHits(d *strictjson.Decoder) (HitSet, error) {
	indexes, err := strictjson.Slice(d, decodeTestIndex)
	if err != nil {
		return HitSet{}, err
	}
	hits, err := NewHitSet(indexes)
	return custom(d, hits, err)
}

func decodeOutcomeKind(d *strictjson.Decoder) (OutcomeKind, error) {
	edge, err := kind.DecodeEdgeKind(d)
	if err != nil {
		return OutcomeKind{}, err
	}
	outcome, err := NewOutcomeKind(edge)
	return custom(d, outcome, err)
}

func decodeMeasuredShape(d *strictjson.Decoder) (MeasuredShape, error) {
	shape, err := cfg.DecodeLoopShape(d)
	if err != nil {
		return MeasuredShape{}, err
	}
	measured, err := NewMeasuredShape(shape)
	return custom(d, measured, err)
}

func encodeOutcome(e *strictjson.Encoder, outcome Outcome) {
	probe := outcome.probe
	e.BeginObject()
	e.Key(fieldID)
	probe.ID.EncodeJSON(e)
	e.Key(fieldSite)
	probe.Site.EncodeJSON(e)
	e.Key(fieldKind)
	probe.Kind.kind.EncodeJSON(e)
	e.Key(fieldLine)
	probe.Line.EncodeJSON(e)
	e.Key(fieldSpan)
	encodeOptional(e, probe.Span, EncodeSpan)
	e.Key(fieldHits)
	encodeHits(e, outcome.hits)
	e.EndObject()
}

func decodeOutcome(d *strictjson.Decoder) (Outcome, error) {
	var probe OutcomeProbe
	var hits HitSet
	err := d.Struct(outcomeSpec, func(index int) (err error) {
		switch index {
		case 0:
			probe.ID, err = decodeOutcomeID(d)
		case 1:
			probe.Site, err = cfg.DecodeOpIndex(d)
		case 2:
			probe.Kind, err = decodeOutcomeKind(d)
		case 3:
			probe.Line, err = cfg.DecodeLine(d)
		case 4:
			probe.Span, err = decodeOptional(d, decodeSpan)
		default:
			hits, err = decodeHits(d)
		}
		return err
	})
	if err != nil {
		return Outcome{}, err
	}
	outcome, err := NewOutcome(probe, hits)
	return custom(d, outcome, err)
}

func encodeLoop(e *strictjson.Encoder, looped Loop) {
	probe := looped.probe
	e.BeginObject()
	e.Key(fieldID)
	probe.ID.EncodeJSON(e)
	e.Key(fieldSite)
	probe.Site.EncodeJSON(e)
	e.Key(fieldKind)
	probe.Kind.shape.EncodeJSON(e)
	e.Key(fieldLine)
	probe.Line.EncodeJSON(e)
	e.Key(fieldZero)
	encodeOptional(e, looped.zero, encodeHits)
	e.Key(fieldSecond)
	encodeHits(e, looped.second)
	e.EndObject()
}

func decodeLoop(d *strictjson.Decoder) (Loop, error) {
	var looped Loop
	err := d.Struct(loopSpec, func(index int) (err error) {
		switch index {
		case 0:
			looped.probe.ID, err = decodeLoopID(d)
		case 1:
			looped.probe.Site, err = cfg.DecodeOpIndex(d)
		case 2:
			looped.probe.Kind, err = decodeMeasuredShape(d)
		case 3:
			looped.probe.Line, err = cfg.DecodeLine(d)
		case 4:
			looped.zero, err = decodeOptional(d, decodeHits)
		default:
			looped.second, err = decodeHits(d)
		}
		return err
	})
	return looped, err
}

func decodeIDSorted[T identified](d *strictjson.Decoder, item func(*strictjson.Decoder) (T, error)) (IDSorted[T], error) {
	items, err := strictjson.Slice(d, item)
	if err != nil {
		return IDSorted[T]{}, err
	}
	sorted, err := NewIDSorted(items)
	return custom(d, sorted, err)
}

func encodeFunction(e *strictjson.Encoder, function Function) {
	e.BeginObject()
	e.Key(fieldSpan)
	encodeOptional(e, function.Span, EncodeSpan)
	e.Key(fieldOutcomes)
	strictjson.EncodeSlice(e, function.Outcomes.items, encodeOutcome)
	e.Key(fieldLoops)
	strictjson.EncodeSlice(e, function.Loops.items, encodeLoop)
	if function.Paths != nil {
		e.Key(fieldPaths)
		encodeFunctionPaths(e, function.Paths)
	}
	e.EndObject()
}

func decodeFunction(d *strictjson.Decoder) (Function, error) {
	var function Function
	err := d.Struct(functionSpec, func(index int) (err error) {
		switch index {
		case 0:
			function.Span, err = decodeOptional(d, decodeSpan)
		case 1:
			function.Outcomes, err = decodeIDSorted(d, decodeOutcome)
		case 2:
			function.Loops, err = decodeIDSorted(d, decodeLoop)
		default:
			function.Paths, err = decodeFunctionPaths(d)
		}
		return err
	})
	return function, err
}

func decodeLines(d *strictjson.Decoder) (map[cfg.Line]HitSet, error) {
	lines := make(map[cfg.Line]HitSet)
	var previous *cfg.Line
	err := d.Object(linesExpected, func(raw string) error {
		number, canonical := parseCanonicalU32(raw)
		line, positive := cfg.NewLine(number)
		if !canonical || !positive {
			return d.Custom(&InvalidLineKeyError{Key: raw})
		}
		if previous != nil && cfg.CompareLines(*previous, line) >= 0 {
			return d.Custom(&NotAscendingError{Collection: CollectionLines, Previous: previous.String(), Next: line.String()})
		}
		hits, err := decodeHits(d)
		if err != nil {
			return err
		}
		lines[line] = hits
		previous = &line
		return nil
	})
	return lines, err
}

func decodeFunctions(d *strictjson.Decoder) (map[cfg.FunctionKey]Function, error) {
	functions := make(map[cfg.FunctionKey]Function)
	err := d.Object(keysExpected, func(raw string) error {
		key, err := cfg.ParseFunctionKey(raw)
		if err != nil {
			return d.Custom(&FunctionKeyError{Err: err})
		}
		if _, duplicate := functions[key]; duplicate {
			return d.Custom(&DuplicateKeyError{Collection: CollectionFunctions, Key: key.String()})
		}
		function, err := decodeFunction(d)
		if err != nil {
			return err
		}
		functions[key] = function
		return nil
	})
	return functions, err
}

func encodeFile(e *strictjson.Encoder, file FileCoverage) {
	e.BeginObject()
	e.Key(fieldSha256)
	e.String(file.Sha256.String())
	e.Key(fieldLines)
	e.BeginObject()
	for _, line := range sortedLines(file.Lines) {
		e.Key(line.String())
		encodeHits(e, file.Lines[line])
	}
	e.EndObject()
	e.Key(fieldFunctions)
	e.BeginObject()
	for _, key := range sortedKeys(file.Functions) {
		e.Key(key.String())
		encodeFunction(e, file.Functions[key])
	}
	e.EndObject()
	e.EndObject()
}

func decodeSha256(d *strictjson.Decoder) (Sha256, error) {
	return decodeParsed(d, ParseSha256)
}

func decodeFile(d *strictjson.Decoder) (FileCoverage, error) {
	var file FileCoverage
	err := d.Struct(fileSpec, func(index int) (err error) {
		switch index {
		case 0:
			file.Sha256, err = decodeSha256(d)
		case 1:
			file.Lines, err = decodeLines(d)
		default:
			file.Functions, err = decodeFunctions(d)
		}
		return err
	})
	return file, err
}

func encodeHeader(e *strictjson.Encoder, header Header) {
	e.Key(memberSchema)
	e.String(SchemaID)
	e.Key(memberGenerator)
	encodeGenerator(e, header.Generator)
	e.Key(memberSettings)
	encodeSettings(e, header.Settings)
	e.Key(memberPaths)
	encodePaths(e, header.Paths)
	e.Key(memberTests)
	encodeTests(e, header.Tests)
}

func render[T any](value T, encode func(*strictjson.Encoder, T)) string {
	var e strictjson.Encoder
	encode(&e, value)
	rendered, err := e.Bytes()
	if err != nil {
		return fmt.Sprintf(errUnrenderable, err)
	}
	return string(rendered)
}
