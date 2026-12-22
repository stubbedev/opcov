package report

import (
	"fmt"
	"math"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/quote"
)

const (
	collectionTestsName     = "tests"
	collectionHitsName      = "hit list"
	collectionPathListName  = "path list"
	collectionFilesName     = "files"
	collectionLinesName     = "lines"
	collectionFunctionsName = "functions"
	collectionOutcomesName  = "outcomes"
	collectionLoopsName     = "loops"
	collectionTakenName     = "taken paths"
	collectionGapsName      = "path gaps"

	siteLineFormat       = "line %s"
	siteOutcomeFormat    = "outcome %s of `%s`"
	siteLoopZeroFormat   = "zero list of loop %s of `%s`"
	siteLoopSecondFormat = "second list of loop %s of `%s`"
	sitePathFormat       = "path %s of `%s`"

	errNotAscending          = "%s must be strictly ascending and unique, but %s follows %s"
	errDuplicateKey          = "%s has the key %s more than once"
	errInvalidLineKey        = "line key %s is not a canonical decimal line number starting at 1"
	errInvalidSpan           = "span [%d, %d, %d, %d] must be [line_start, col_start, line_end, col_end], 1-based, with the start before the end"
	errLineOutsideSpan       = "line %s lies outside its span %s"
	errInvalidSha256         = "sha256 %s is not 64 lowercase hexadecimal digits"
	errInvalidID             = "id %s is not `%s` followed by a canonical decimal number"
	errNotAnOutcome          = "edge kind %s is not an outcome"
	errUnstructuredLoop      = "an unstructured loop has no zero or second iteration to report; loops are Foreach, PreTest or PostTest"
	errEmptyTestName         = "test names must not be empty"
	errEmptyBucketClass      = "bucket classes must not be empty"
	errUnknownBucket         = "unknown bucket %s; buckets are %s"
	errMissingBucketClass    = "the bucket %s requires a class"
	errUnexpectedBucketClass = "the bucket %s takes no class"
	errFunctionKey           = "invalid function key: %s"
	errTooManyTests          = "%d tests exceed the %d that test indexes can address"
	errEncoding              = "path %s"
	errInvalidPath           = "path %s is not normalized: it is empty or has an empty, `.` or `..` segment"
	errInvalidRoot           = "root %s is not a normalized absolute path"
	errMissingRoot           = "paths in mode `relative` require a `root`"
	errUnexpectedRoot        = "paths in mode `absolute` must not have a root, found %s"
	errPathModeMismatch      = "path %s does not match path mode `%s`"
	errTestIndexOutOfRange   = "%s: %s references test %s, but the report has %d tests"
	errOutsideRoot           = "measured file %s lies outside the report root %s"
	errKeyFileMismatch       = "%s: function key `%s` names a different file than its entry"
	errHitOnNonExecutable    = "test %s hit line %s, which is not an executable line of its file"
	errUnsupportedSchema     = "unsupported report schema version %s: this opcov reads %s"
	errInvalidSchema         = "invalid report schema id %s: expected %s"
	errSyntax                = "expected %s at byte %d, found %s"
	errMemberName            = "invalid member name before byte %d: %s"
	errUnexpectedMember      = "expected member `%s`, found `%s`"
	errMissingMember         = "missing member `%s`"
	errTrailingMember        = "unexpected member `%s` after `files`"
	errMemberValue           = "member `%s`: %s"
	errFiles                 = "files: %s"
	errEntry                 = "files entry %s: %s"
	bucketListSeparator      = ", "
)

type Collection uint8

const (
	CollectionTests Collection = iota
	CollectionHits
	CollectionPathList
	CollectionFiles
	CollectionLines
	CollectionFunctions
	CollectionOutcomes
	CollectionLoops
	CollectionTakenPaths
	CollectionPathGaps
)

var collectionNames = [...]string{
	CollectionTests:      collectionTestsName,
	CollectionHits:       collectionHitsName,
	CollectionPathList:   collectionPathListName,
	CollectionFiles:      collectionFilesName,
	CollectionLines:      collectionLinesName,
	CollectionFunctions:  collectionFunctionsName,
	CollectionOutcomes:   collectionOutcomesName,
	CollectionLoops:      collectionLoopsName,
	CollectionTakenPaths: collectionTakenName,
	CollectionPathGaps:   collectionGapsName,
}

func (c Collection) String() string {
	return collectionNames[c]
}

type HitSite interface {
	fmt.Stringer
	hitSite()
}

type LineSite struct {
	Line cfg.Line
}

type OutcomeSite struct {
	Function cfg.FunctionKey
	ID       OutcomeID
}

type LoopZeroSite struct {
	Function cfg.FunctionKey
	ID       LoopID
}

type LoopSecondSite struct {
	Function cfg.FunctionKey
	ID       LoopID
}

func (LineSite) hitSite()       {}
func (OutcomeSite) hitSite()    {}
func (LoopZeroSite) hitSite()   {}
func (LoopSecondSite) hitSite() {}

func (s LineSite) String() string {
	return fmt.Sprintf(siteLineFormat, s.Line)
}

func (s OutcomeSite) String() string {
	return fmt.Sprintf(siteOutcomeFormat, s.ID, s.Function)
}

func (s LoopZeroSite) String() string {
	return fmt.Sprintf(siteLoopZeroFormat, s.ID, s.Function)
}

func (s LoopSecondSite) String() string {
	return fmt.Sprintf(siteLoopSecondFormat, s.ID, s.Function)
}

type ModelError interface {
	error
	modelError()
}

type NotAscendingError struct {
	Collection Collection
	Previous   string
	Next       string
}

type DuplicateKeyError struct {
	Collection Collection
	Key        string
}

type InvalidLineKeyError struct {
	Key string
}

type InvalidSpanError struct {
	Span [spanParts]uint32
}

type LineOutsideSpanError struct {
	Line cfg.Line
	Span Span
}

type InvalidSha256Error struct {
	Value string
}

type InvalidIDError struct {
	Value  string
	Prefix string
}

type NotAnOutcomeError struct {
	Kind kind.EdgeKind
}

type UnstructuredLoopError struct{}

type EmptyTestNameError struct{}

type EmptyBucketClassError struct{}

type UnknownBucketError struct {
	Kind string
}

type MissingBucketClassError struct {
	Bucket BucketKind
}

type UnexpectedBucketClassError struct {
	Bucket BucketKind
}

type FunctionKeyError struct {
	Err error
}

type TooManyTestsError struct {
	Count int
}

type EncodingError struct {
	Err error
}

type InvalidPathError struct {
	Path string
}

type InvalidRootError struct {
	Root string
}

type MissingRootError struct{}

type UnexpectedRootError struct {
	Root string
}

type PathModeMismatchError struct {
	Path SourcePath
	Mode PathMode
}

type TestIndexOutOfRangeError struct {
	Path  SourcePath
	Site  HitSite
	Index TestIndex
	Tests int
}

type OutsideRootError struct {
	Path string
	Root Root
}

type KeyFileMismatchError struct {
	Path SourcePath
	Key  cfg.FunctionKey
}

type HitOnNonExecutableLineError struct {
	Line cfg.Line
	Test TestIndex
}

func (*NotAscendingError) modelError()           {}
func (*DuplicateKeyError) modelError()           {}
func (*InvalidLineKeyError) modelError()         {}
func (*InvalidSpanError) modelError()            {}
func (*LineOutsideSpanError) modelError()        {}
func (*InvalidSha256Error) modelError()          {}
func (*InvalidIDError) modelError()              {}
func (*NotAnOutcomeError) modelError()           {}
func (*UnstructuredLoopError) modelError()       {}
func (*EmptyTestNameError) modelError()          {}
func (*EmptyBucketClassError) modelError()       {}
func (*UnknownBucketError) modelError()          {}
func (*MissingBucketClassError) modelError()     {}
func (*UnexpectedBucketClassError) modelError()  {}
func (*FunctionKeyError) modelError()            {}
func (*TooManyTestsError) modelError()           {}
func (*EncodingError) modelError()               {}
func (*InvalidPathError) modelError()            {}
func (*InvalidRootError) modelError()            {}
func (*MissingRootError) modelError()            {}
func (*UnexpectedRootError) modelError()         {}
func (*PathModeMismatchError) modelError()       {}
func (*TestIndexOutOfRangeError) modelError()    {}
func (*OutsideRootError) modelError()            {}
func (*KeyFileMismatchError) modelError()        {}
func (*HitOnNonExecutableLineError) modelError() {}

func (e *NotAscendingError) Error() string {
	return fmt.Sprintf(errNotAscending, e.Collection, e.Next, e.Previous)
}

func (e *DuplicateKeyError) Error() string {
	return fmt.Sprintf(errDuplicateKey, e.Collection, quote.Debug(e.Key))
}

func (e *InvalidLineKeyError) Error() string {
	return fmt.Sprintf(errInvalidLineKey, quote.Debug(e.Key))
}

func (e *InvalidSpanError) Error() string {
	return fmt.Sprintf(errInvalidSpan, e.Span[0], e.Span[1], e.Span[2], e.Span[3])
}

func (e *LineOutsideSpanError) Error() string {
	return fmt.Sprintf(errLineOutsideSpan, e.Line, e.Span)
}

func (e *InvalidSha256Error) Error() string {
	return fmt.Sprintf(errInvalidSha256, quote.Debug(e.Value))
}

func (e *InvalidIDError) Error() string {
	return fmt.Sprintf(errInvalidID, quote.Debug(e.Value), e.Prefix)
}

func (e *NotAnOutcomeError) Error() string {
	return fmt.Sprintf(errNotAnOutcome, e.Kind)
}

func (*UnstructuredLoopError) Error() string {
	return errUnstructuredLoop
}

func (*EmptyTestNameError) Error() string {
	return errEmptyTestName
}

func (*EmptyBucketClassError) Error() string {
	return errEmptyBucketClass
}

func (e *UnknownBucketError) Error() string {
	names := make([]string, len(bucketKinds))
	for index, info := range bucketKinds {
		names[index] = info.name
	}
	return fmt.Sprintf(errUnknownBucket, quote.Debug(e.Kind), strings.Join(names, bucketListSeparator))
}

func (e *MissingBucketClassError) Error() string {
	return fmt.Sprintf(errMissingBucketClass, e.Bucket)
}

func (e *UnexpectedBucketClassError) Error() string {
	return fmt.Sprintf(errUnexpectedBucketClass, e.Bucket)
}

func (e *FunctionKeyError) Error() string {
	return fmt.Sprintf(errFunctionKey, e.Err)
}

func (e *FunctionKeyError) Unwrap() error {
	return e.Err
}

func (e *TooManyTestsError) Error() string {
	return fmt.Sprintf(errTooManyTests, e.Count, uint64(math.MaxUint32))
}

func (e *EncodingError) Error() string {
	return fmt.Sprintf(errEncoding, e.Err)
}

func (e *EncodingError) Unwrap() error {
	return e.Err
}

func (e *InvalidPathError) Error() string {
	return fmt.Sprintf(errInvalidPath, quote.Debug(e.Path))
}

func (e *InvalidRootError) Error() string {
	return fmt.Sprintf(errInvalidRoot, quote.Debug(e.Root))
}

func (*MissingRootError) Error() string {
	return errMissingRoot
}

func (e *UnexpectedRootError) Error() string {
	return fmt.Sprintf(errUnexpectedRoot, quote.Debug(e.Root))
}

func (e *PathModeMismatchError) Error() string {
	return fmt.Sprintf(errPathModeMismatch, e.Path.debug(), e.Mode)
}

func (e *TestIndexOutOfRangeError) Error() string {
	return fmt.Sprintf(errTestIndexOutOfRange, e.Path, e.Site, e.Index, e.Tests)
}

func (e *OutsideRootError) Error() string {
	return fmt.Sprintf(errOutsideRoot, e.Path, e.Root)
}

func (e *KeyFileMismatchError) Error() string {
	return fmt.Sprintf(errKeyFileMismatch, e.Path, e.Key)
}

func (e *HitOnNonExecutableLineError) Error() string {
	return fmt.Sprintf(errHitOnNonExecutable, e.Test, e.Line)
}

type ReadError interface {
	error
	readError()
}

type IOError struct {
	Err error
}

type SyntaxError struct {
	Offset   uint64
	Expected string
	Found    Found
}

type MemberNameError struct {
	Offset uint64
	Err    error
}

type UnexpectedMemberError struct {
	Expected string
	Found    string
}

type MissingMemberError struct {
	Expected string
}

type TrailingMemberError struct {
	Member string
}

type MemberValueError struct {
	Member string
	Err    error
}

type UnsupportedSchemaError struct {
	Found string
}

type InvalidSchemaError struct {
	Found string
}

type FilesError struct {
	Err error
}

type EntryError struct {
	Path SourcePath
	Err  error
}

func (*IOError) readError()                {}
func (*SyntaxError) readError()            {}
func (*MemberNameError) readError()        {}
func (*UnexpectedMemberError) readError()  {}
func (*MissingMemberError) readError()     {}
func (*TrailingMemberError) readError()    {}
func (*MemberValueError) readError()       {}
func (*UnsupportedSchemaError) readError() {}
func (*InvalidSchemaError) readError()     {}
func (*FilesError) readError()             {}
func (*EntryError) readError()             {}

func (e *IOError) Error() string {
	return e.Err.Error()
}

func (e *IOError) Unwrap() error {
	return e.Err
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf(errSyntax, e.Expected, e.Offset, e.Found)
}

func (e *MemberNameError) Error() string {
	return fmt.Sprintf(errMemberName, e.Offset, e.Err)
}

func (e *MemberNameError) Unwrap() error {
	return e.Err
}

func (e *UnexpectedMemberError) Error() string {
	return fmt.Sprintf(errUnexpectedMember, e.Expected, e.Found)
}

func (e *MissingMemberError) Error() string {
	return fmt.Sprintf(errMissingMember, e.Expected)
}

func (e *TrailingMemberError) Error() string {
	return fmt.Sprintf(errTrailingMember, e.Member)
}

func (e *MemberValueError) Error() string {
	return fmt.Sprintf(errMemberValue, e.Member, e.Err)
}

func (e *MemberValueError) Unwrap() error {
	return e.Err
}

func (e *UnsupportedSchemaError) Error() string {
	return fmt.Sprintf(errUnsupportedSchema, quote.Debug(e.Found), quote.Debug(SchemaID))
}

func (e *InvalidSchemaError) Error() string {
	return fmt.Sprintf(errInvalidSchema, quote.Debug(e.Found), quote.Debug(SchemaID))
}

func (e *FilesError) Error() string {
	return fmt.Sprintf(errFiles, e.Err)
}

func (e *FilesError) Unwrap() error {
	return e.Err
}

func (e *EntryError) Error() string {
	return fmt.Sprintf(errEntry, e.Path.debug(), e.Err)
}

func (e *EntryError) Unwrap() error {
	return e.Err
}
