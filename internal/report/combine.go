package report

import (
	"fmt"
	"maps"
	"slices"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	inputFormat              = "input #%d"
	errUnrenderable          = "<unrenderable: %s>"
	headerOpcovName          = "generator.opcov"
	headerPHPName            = "generator.php"
	headerZTSName            = "generator.zts"
	headerVMName             = "generator.vm"
	headerCollectPathsName   = "settings.collect_paths"
	headerExcludePathsName   = "settings.exclude_paths"
	headerExcludePatternName = "settings.exclude_pattern"
	headerPathsName          = "paths"
	fieldSiteName            = "site"
	fieldKindName            = "kind"
	fieldLineName            = "line"
	fieldSpanName            = "span"
	fieldZeroName            = "zero"
	conflictSha256           = "sha256"
	conflictSpanFormat       = "span of function `%s`"
	conflictOutcomeFormat    = "%s of outcome %s in function `%s`"
	conflictLoopFormat       = "%s of loop %s in function `%s`"
	errNoInputs              = "no reports to merge"
	errHeaderMismatch        = "refusing to merge: %s differs: %s in %s but %s in %s"
	errConflict              = "refusing to merge %s: %s differs: %s in %s but %s in %s"
	errStale                 = "refusing to stitch %s: it changed, but %s ran it in %s and is not rerun in %s"
	errMergedTests           = "merged test table: %s"
	errNamedInput            = "%s: %s"
)

type InputID int

func (id InputID) String() string {
	return fmt.Sprintf(inputFormat, int(id))
}

type HeaderField uint8

const (
	HeaderGeneratorOpcov HeaderField = iota
	HeaderGeneratorPHP
	HeaderGeneratorZTS
	HeaderGeneratorVM
	HeaderSettingsCollectPaths
	HeaderSettingsExcludePaths
	HeaderSettingsExcludePattern
	HeaderPaths
)

type headerFieldInfo struct {
	name   string
	render func(Header) string
}

var headerFields = [...]headerFieldInfo{
	HeaderGeneratorOpcov:         {headerOpcovName, func(h Header) string { return render(h.Generator.Opcov, encodeString) }},
	HeaderGeneratorPHP:           {headerPHPName, func(h Header) string { return render(h.Generator.PHP, encodeString) }},
	HeaderGeneratorZTS:           {headerZTSName, func(h Header) string { return render(h.Generator.ZTS, encodeBool) }},
	HeaderGeneratorVM:            {headerVMName, func(h Header) string { return render(h.Generator.VM.String(), encodeString) }},
	HeaderSettingsCollectPaths:   {headerCollectPathsName, func(h Header) string { return render(h.Settings.CollectPaths, encodePathSet) }},
	HeaderSettingsExcludePaths:   {headerExcludePathsName, func(h Header) string { return render(h.Settings.ExcludePaths, encodePathSet) }},
	HeaderSettingsExcludePattern: {headerExcludePatternName, func(h Header) string { return render(h.Settings.ExcludePattern, encodeOptionalString) }},
	HeaderPaths:                  {headerPathsName, func(h Header) string { return render(h.Paths, encodePaths) }},
}

func encodeOptionalString(e *strictjson.Encoder, text *string) {
	encodeOptional(e, text, encodeString)
}

func (f HeaderField) String() string {
	return headerFields[f].name
}

type OutcomeField uint8

const (
	OutcomeFieldSite OutcomeField = iota
	OutcomeFieldKind
	OutcomeFieldLine
	OutcomeFieldSpan
)

var outcomeFieldNames = [...]string{fieldSiteName, fieldKindName, fieldLineName, fieldSpanName}

func (f OutcomeField) String() string {
	return outcomeFieldNames[f]
}

type LoopField uint8

const (
	LoopFieldSite LoopField = iota
	LoopFieldKind
	LoopFieldLine
	LoopFieldZero
)

var loopFieldNames = [...]string{fieldSiteName, fieldKindName, fieldLineName, fieldZeroName}

func (f LoopField) String() string {
	return loopFieldNames[f]
}

type ConflictSite interface {
	fmt.Stringer
	conflictSite()
}

type Sha256Conflict struct{}

type SpanConflict struct {
	Function cfg.FunctionKey
}

type OutcomeConflict struct {
	Function cfg.FunctionKey
	ID       OutcomeID
	Field    OutcomeField
}

type LoopConflict struct {
	Function cfg.FunctionKey
	ID       LoopID
	Field    LoopField
}

func (Sha256Conflict) conflictSite()  {}
func (SpanConflict) conflictSite()    {}
func (OutcomeConflict) conflictSite() {}
func (LoopConflict) conflictSite()    {}

func (Sha256Conflict) String() string {
	return conflictSha256
}

func (c SpanConflict) String() string {
	return fmt.Sprintf(conflictSpanFormat, c.Function)
}

func (c OutcomeConflict) String() string {
	return fmt.Sprintf(conflictOutcomeFormat, c.Field, c.ID, c.Function)
}

func (c LoopConflict) String() string {
	return fmt.Sprintf(conflictLoopFormat, c.Field, c.ID, c.Function)
}

type inputNamer func(InputID) string

type StreamMergeError interface {
	error
	IsRefusal() bool
	render(name inputNamer) string
}

type MergeError interface {
	StreamMergeError
	mergeError()
}

func Describe(err StreamMergeError, names []string) string {
	return err.render(func(input InputID) string {
		if int(input) < len(names) {
			return names[input]
		}
		return input.String()
	})
}

type NoInputsError struct{}

type HeaderMismatch struct {
	Field  HeaderField
	First  InputID
	Second InputID
	Left   string
	Right  string
}

type EntryConflict struct {
	Path   SourcePath
	Site   ConflictSite
	First  InputID
	Second InputID
	Left   string
	Right  string
}

type StaleEntry struct {
	Path SourcePath
	Test string
}

type MergedTestsError struct {
	Err ModelError
}

type InvalidInputError struct {
	Input InputID
	Err   ModelError
}

func (*NoInputsError) mergeError()     {}
func (*HeaderMismatch) mergeError()    {}
func (*EntryConflict) mergeError()     {}
func (*StaleEntry) mergeError()        {}
func (*MergedTestsError) mergeError()  {}
func (*InvalidInputError) mergeError() {}

func (*NoInputsError) IsRefusal() bool     { return false }
func (*HeaderMismatch) IsRefusal() bool    { return true }
func (*EntryConflict) IsRefusal() bool     { return true }
func (*StaleEntry) IsRefusal() bool        { return true }
func (*MergedTestsError) IsRefusal() bool  { return false }
func (*InvalidInputError) IsRefusal() bool { return false }

func (*NoInputsError) render(inputNamer) string {
	return errNoInputs
}

func (e *HeaderMismatch) render(name inputNamer) string {
	return fmt.Sprintf(errHeaderMismatch, e.Field, e.Left, name(e.First), e.Right, name(e.Second))
}

func (e *EntryConflict) render(name inputNamer) string {
	return fmt.Sprintf(errConflict, e.Path, e.Site, e.Left, name(e.First), e.Right, name(e.Second))
}

func (e *StaleEntry) render(name inputNamer) string {
	return fmt.Sprintf(errStale, e.Path, e.Test, name(baselineInput), name(partialInput))
}

func (e *MergedTestsError) render(inputNamer) string {
	return fmt.Sprintf(errMergedTests, e.Err)
}

func (e *InvalidInputError) render(name inputNamer) string {
	return fmt.Sprintf(errNamedInput, name(e.Input), e.Err)
}

func (e *NoInputsError) Error() string     { return e.render(InputID.String) }
func (e *HeaderMismatch) Error() string    { return e.render(InputID.String) }
func (e *EntryConflict) Error() string     { return e.render(InputID.String) }
func (e *StaleEntry) Error() string        { return e.render(InputID.String) }
func (e *MergedTestsError) Error() string  { return e.render(InputID.String) }
func (e *InvalidInputError) Error() string { return e.render(InputID.String) }

func (e *MergedTestsError) Unwrap() error  { return e.Err }
func (e *InvalidInputError) Unwrap() error { return e.Err }

func firstDifference(left, right Header) (HeaderField, string, string, bool) {
	for index, field := range headerFields {
		leftValue, rightValue := field.render(left), field.render(right)
		if leftValue != rightValue {
			return HeaderField(index), leftValue, rightValue, true
		}
	}
	var none string
	return 0, none, none, false
}

func (h Header) Equal(other Header) bool {
	_, _, _, differs := firstDifference(h, other)
	return !differs && slices.Equal(h.Tests.subjects, other.Tests.subjects)
}

type mergePlan struct {
	header Header
	remaps []remap
}

func nextIndex(count int) (TestIndex, error) {
	if count > maxTests {
		return 0, &MergedTestsError{Err: &TooManyTestsError{Count: count}}
	}
	return TestIndex(count), nil
}

func planMerge(headers []Header) (mergePlan, error) {
	if len(headers) == 0 {
		return mergePlan{}, &NoInputsError{}
	}
	first := headers[0]
	for position, other := range headers[1:] {
		if field, left, right, differs := firstDifference(first, other); differs {
			return mergePlan{}, &HeaderMismatch{Field: field, First: 0, Second: InputID(position + 1), Left: left, Right: right}
		}
	}
	cursors := make([][]Subject, len(headers))
	remaps := make([]remap, len(headers))
	for position, header := range headers {
		cursors[position] = header.Tests.subjects
		remaps[position] = make(remap, 0, header.Tests.Len())
	}
	var names []Subject
	for {
		var next Subject
		for _, cursor := range cursors {
			if len(cursor) > 0 && (next == nil || CompareSubjects(cursor[0], next) < 0) {
				next = cursor[0]
			}
		}
		if next == nil {
			break
		}
		global, err := nextIndex(len(names))
		if err != nil {
			return mergePlan{}, err
		}
		for position, cursor := range cursors {
			if len(cursor) > 0 && cursor[0] == next {
				remaps[position] = append(remaps[position], mappedIndex{index: global, kept: true})
				cursors[position] = cursor[1:]
			}
		}
		names = append(names, next)
	}
	return mergePlan{
		header: Header{Generator: first.Generator, Settings: first.Settings, Paths: first.Paths, Tests: TestTable{subjects: names}},
		remaps: remaps,
	}, nil
}

type clash struct {
	site  ConflictSite
	left  string
	right string
}

func (c *clash) conflict(path SourcePath, first, second InputID) *EntryConflict {
	return &EntryConflict{Path: path, Site: c.site, First: first, Second: second, Left: c.left, Right: c.right}
}

func clashIf[T comparable](left, right T, encode func(*strictjson.Encoder, T), site func() ConflictSite) *clash {
	if left == right {
		return nil
	}
	return &clash{site: site(), left: render(left, encode), right: render(right, encode)}
}

type optionalSpan struct {
	span    Span
	present bool
}

func spanOption(span *Span) optionalSpan {
	if span == nil {
		return optionalSpan{}
	}
	return optionalSpan{span: *span, present: true}
}

func encodeSpanOption(e *strictjson.Encoder, option optionalSpan) {
	if !option.present {
		e.Null()
		return
	}
	EncodeSpan(e, option.span)
}

func encodeBool(e *strictjson.Encoder, flag bool) {
	e.Bool(flag)
}

func encodeOpIndex(e *strictjson.Encoder, site cfg.OpIndex) {
	site.EncodeJSON(e)
}

func encodeLine(e *strictjson.Encoder, line cfg.Line) {
	line.EncodeJSON(e)
}

func encodeOutcomeKind(e *strictjson.Encoder, outcome OutcomeKind) {
	outcome.kind.EncodeJSON(e)
}

func encodeMeasuredShape(e *strictjson.Encoder, shape MeasuredShape) {
	shape.shape.EncodeJSON(e)
}

func encodeSha256(e *strictjson.Encoder, sum Sha256) {
	e.String(sum.String())
}

func mergeSorted[T any](left, right []T, compare func(a, b T) int, both func(a, b T) (T, *clash)) ([]T, *clash) {
	merged := make([]T, 0, len(left)+len(right))
	for len(left) > 0 && len(right) > 0 {
		switch order := compare(left[0], right[0]); {
		case order < 0:
			merged, left = append(merged, left[0]), left[1:]
		case order > 0:
			merged, right = append(merged, right[0]), right[1:]
		default:
			union, conflict := both(left[0], right[0])
			if conflict != nil {
				return nil, conflict
			}
			merged, left, right = append(merged, union), left[1:], right[1:]
		}
	}
	merged = append(merged, left...)
	return append(merged, right...), nil
}

func unionOutcomes(function cfg.FunctionKey, left, right Outcome) (Outcome, *clash) {
	site := func(field OutcomeField) func() ConflictSite {
		return func() ConflictSite { return OutcomeConflict{Function: function, ID: left.probe.ID, Field: field} }
	}
	a, b := left.probe, right.probe
	conflict := firstClash(
		func() *clash { return clashIf(a.Site, b.Site, encodeOpIndex, site(OutcomeFieldSite)) },
		func() *clash { return clashIf(a.Kind, b.Kind, encodeOutcomeKind, site(OutcomeFieldKind)) },
		func() *clash { return clashIf(a.Line, b.Line, encodeLine, site(OutcomeFieldLine)) },
		func() *clash {
			return clashIf(spanOption(a.Span), spanOption(b.Span), encodeSpanOption, site(OutcomeFieldSpan))
		},
	)
	if conflict != nil {
		return Outcome{}, conflict
	}
	return Outcome{probe: left.probe, hits: unionHits(left.hits, right.hits)}, nil
}

func unionLoops(function cfg.FunctionKey, left, right Loop) (Loop, *clash) {
	site := func(field LoopField) func() ConflictSite {
		return func() ConflictSite { return LoopConflict{Function: function, ID: left.probe.ID, Field: field} }
	}
	a, b := left.probe, right.probe
	conflict := firstClash(
		func() *clash { return clashIf(a.Site, b.Site, encodeOpIndex, site(LoopFieldSite)) },
		func() *clash { return clashIf(a.Kind, b.Kind, encodeMeasuredShape, site(LoopFieldKind)) },
		func() *clash { return clashIf(a.Line, b.Line, encodeLine, site(LoopFieldLine)) },
		func() *clash {
			return clashIf(left.zero != nil, right.zero != nil, encodeBool, site(LoopFieldZero))
		},
	)
	if conflict != nil {
		return Loop{}, conflict
	}
	union := Loop{probe: left.probe, second: unionHits(left.second, right.second)}
	if left.zero != nil {
		zero := unionHits(*left.zero, *right.zero)
		union.zero = &zero
	}
	return union, nil
}

func firstClash(checks ...func() *clash) *clash {
	for _, check := range checks {
		if conflict := check(); conflict != nil {
			return conflict
		}
	}
	return nil
}

func unionFunctions(key cfg.FunctionKey, left, right Function) (Function, *clash) {
	spanSite := func() ConflictSite { return SpanConflict{Function: key} }
	if conflict := clashIf(spanOption(left.Span), spanOption(right.Span), encodeSpanOption, spanSite); conflict != nil {
		return Function{}, conflict
	}
	outcomes, conflict := mergeSorted(left.Outcomes.items, right.Outcomes.items, compareIdentities[Outcome], func(a, b Outcome) (Outcome, *clash) {
		return unionOutcomes(key, a, b)
	})
	if conflict != nil {
		return Function{}, conflict
	}
	loops, conflict := mergeSorted(left.Loops.items, right.Loops.items, compareIdentities[Loop], func(a, b Loop) (Loop, *clash) {
		return unionLoops(key, a, b)
	})
	if conflict != nil {
		return Function{}, conflict
	}
	paths, conflict := unionPaths(key, left.Paths, right.Paths)
	if conflict != nil {
		return Function{}, conflict
	}
	return Function{Span: left.Span, Outcomes: IDSorted[Outcome]{items: outcomes}, Loops: IDSorted[Loop]{items: loops}, Paths: paths}, nil
}

func unionFiles(left, right FileCoverage) (FileCoverage, *clash) {
	if conflict := clashIf(left.Sha256, right.Sha256, encodeSha256, func() ConflictSite { return Sha256Conflict{} }); conflict != nil {
		return FileCoverage{}, conflict
	}
	lines := maps.Clone(left.Lines)
	for line, hits := range right.Lines {
		if kept, found := lines[line]; found {
			hits = unionHits(kept, hits)
		}
		lines[line] = hits
	}
	functions := maps.Clone(left.Functions)
	for _, key := range sortedKeys(right.Functions) {
		function := right.Functions[key]
		if kept, found := functions[key]; found {
			union, conflict := unionFunctions(key, kept, function)
			if conflict != nil {
				return FileCoverage{}, conflict
			}
			function = union
		}
		functions[key] = function
	}
	return FileCoverage{Sha256: left.Sha256, Lines: lines, Functions: functions}, nil
}

type entrySource interface {
	input() InputID
	head() (SourcePath, bool)
	take() (FileCoverage, bool, error)
}

func mergeEntries[S entrySource](sources []S, emit func(SourcePath, FileCoverage) error) error {
	for {
		path, found := minimumHead(sources)
		if !found {
			return nil
		}
		var merged FileCoverage
		var first InputID
		taken := false
		for _, source := range sources {
			if head, present := source.head(); !present || head != path {
				continue
			}
			input := source.input()
			file, present, err := source.take()
			if err != nil {
				return err
			}
			if !present {
				continue
			}
			if !taken {
				merged, first, taken = file, input, true
				continue
			}
			union, conflict := unionFiles(merged, file)
			if conflict != nil {
				return conflict.conflict(path, first, input)
			}
			merged = union
		}
		if taken {
			if err := emit(path, merged); err != nil {
				return err
			}
		}
	}
}

func minimumHead[S entrySource](sources []S) (SourcePath, bool) {
	var lowest SourcePath
	found := false
	for _, source := range sources {
		head, present := source.head()
		if present && (!found || CompareSourcePaths(head, lowest) < 0) {
			lowest, found = head, true
		}
	}
	return lowest, found
}

type memorySource struct {
	id    InputID
	remap remap
	paths []SourcePath
	files map[SourcePath]FileCoverage
}

func (m *memorySource) input() InputID {
	return m.id
}

func (m *memorySource) head() (SourcePath, bool) {
	if len(m.paths) == 0 {
		return SourcePath{}, false
	}
	return m.paths[0], true
}

func (m *memorySource) take() (FileCoverage, bool, error) {
	path, present := m.head()
	if !present {
		return FileCoverage{}, false, nil
	}
	m.paths = m.paths[1:]
	resolved, bad := m.files[path].resolveTests(m.remap)
	if bad != nil {
		return FileCoverage{}, false, &InvalidInputError{Input: m.id, Err: bad.toError(path, m.remap.count())}
	}
	return resolved, true, nil
}

func Merge(reports []Report) (Report, error) {
	headers := make([]Header, len(reports))
	for position, report := range reports {
		headers[position] = report.header
	}
	plan, err := planMerge(headers)
	if err != nil {
		return Report{}, err
	}
	sources := make([]*memorySource, len(reports))
	for position, report := range reports {
		sources[position] = &memorySource{id: InputID(position), remap: plan.remaps[position], paths: sortedPaths(report.files), files: report.files}
	}
	files := make(map[SourcePath]FileCoverage)
	err = mergeEntries(sources, func(path SourcePath, file FileCoverage) error {
		files[path] = file
		return nil
	})
	if err != nil {
		return Report{}, err
	}
	return Report{header: plan.header, files: files}, nil
}
