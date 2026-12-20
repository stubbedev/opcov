package report

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/quote"
)

const (
	bucketBootstrapName     = "bootstrap"
	bucketProvidersName     = "providers"
	bucketClassSetupName    = "class_setup"
	bucketBetweenTestsName  = "between_tests"
	bucketBootstrapVariant  = "Bootstrap"
	bucketProvidersVariant  = "Providers"
	bucketClassSetupVariant = "ClassSetup"
	bucketBetweenVariant    = "BetweenTests"
	bucketBootstrapDisplay  = "bootstrap"
	bucketProvidersDisplay  = "data providers of "
	bucketClassSetupDisplay = "class setup of "
	bucketBetweenDisplay    = "between tests"
	bucketDebugFormat       = "Bucket(%s)"
	bucketClassDebugFormat  = "%s { class: %s }"
	testDebugFormat         = "Test(%s)"
	subjectRankTest         = 0
	subjectRankBucket       = 1
	maxTests                = math.MaxUint32
)

type BucketKind uint8

const (
	BucketBootstrap BucketKind = iota
	BucketProviders
	BucketClassSetup
	BucketBetweenTests
)

type bucketInfo struct {
	name    string
	variant string
	display string
	class   bool
}

var bucketKinds = [...]bucketInfo{
	BucketBootstrap:    {name: bucketBootstrapName, variant: bucketBootstrapVariant, display: bucketBootstrapDisplay},
	BucketProviders:    {name: bucketProvidersName, variant: bucketProvidersVariant, display: bucketProvidersDisplay, class: true},
	BucketClassSetup:   {name: bucketClassSetupName, variant: bucketClassSetupVariant, display: bucketClassSetupDisplay, class: true},
	BucketBetweenTests: {name: bucketBetweenTestsName, variant: bucketBetweenVariant, display: bucketBetweenDisplay},
}

func (k BucketKind) String() string {
	return bucketKinds[k].name
}

func ParseBucketKind(name string) (BucketKind, error) {
	for index, info := range bucketKinds {
		if info.name == name {
			return BucketKind(index), nil
		}
	}
	return 0, &UnknownBucketError{Kind: name}
}

type Subject interface {
	fmt.Stringer
	debug() string
	rank() int
	check() error
}

type TestName string

type Bucket struct {
	kind  BucketKind
	class string
}

func Bootstrap() Bucket {
	return Bucket{kind: BucketBootstrap}
}

func BetweenTests() Bucket {
	return Bucket{kind: BucketBetweenTests}
}

func Providers(class string) Bucket {
	return Bucket{kind: BucketProviders, class: class}
}

func ClassSetup(class string) Bucket {
	return Bucket{kind: BucketClassSetup, class: class}
}

func NewBucket(name string, class *string) (Bucket, error) {
	kind, err := ParseBucketKind(name)
	if err != nil {
		return Bucket{}, err
	}
	if class != nil && len(*class) == 0 {
		return Bucket{}, &EmptyBucketClassError{}
	}
	takesClass := bucketKinds[kind].class
	switch {
	case takesClass && class == nil:
		return Bucket{}, &MissingBucketClassError{Bucket: kind}
	case !takesClass && class != nil:
		return Bucket{}, &UnexpectedBucketClassError{Bucket: kind}
	case class == nil:
		return Bucket{kind: kind}, nil
	}
	return Bucket{kind: kind, class: *class}, nil
}

func (b Bucket) Kind() BucketKind {
	return b.kind
}

func (b Bucket) Class() (string, bool) {
	return b.class, bucketKinds[b.kind].class
}

func (b Bucket) String() string {
	info := bucketKinds[b.kind]
	if info.class {
		return info.display + b.class
	}
	return info.display
}

func (b Bucket) variantDebug() string {
	info := bucketKinds[b.kind]
	if info.class {
		return fmt.Sprintf(bucketClassDebugFormat, info.variant, quote.Debug(b.class))
	}
	return info.variant
}

func (b Bucket) debug() string {
	return fmt.Sprintf(bucketDebugFormat, b.variantDebug())
}

func (Bucket) rank() int {
	return subjectRankBucket
}

func (b Bucket) check() error {
	if bucketKinds[b.kind].class && len(b.class) == 0 {
		return &EmptyBucketClassError{}
	}
	return nil
}

func (n TestName) String() string {
	return string(n)
}

func (n TestName) debug() string {
	return fmt.Sprintf(testDebugFormat, quote.Debug(string(n)))
}

func (TestName) rank() int {
	return subjectRankTest
}

func (n TestName) check() error {
	if len(n) == 0 {
		return &EmptyTestNameError{}
	}
	return nil
}

func CompareSubjects(a, b Subject) int {
	if order := cmp.Compare(a.rank(), b.rank()); order != 0 {
		return order
	}
	if left, isTest := a.(TestName); isTest {
		return strings.Compare(string(left), string(b.(TestName)))
	}
	left, right := a.(Bucket), b.(Bucket)
	return cmp.Or(cmp.Compare(left.kind, right.kind), strings.Compare(left.class, right.class))
}

type TestIndex uint32

func (i TestIndex) String() string {
	return strconv.FormatUint(uint64(i), decimalBase)
}

type TestTable struct {
	subjects []Subject
}

func NewTestTable(subjects []Subject) (TestTable, error) {
	for _, subject := range subjects {
		if err := subject.check(); err != nil {
			return TestTable{}, err
		}
	}
	if len(subjects) > maxTests {
		return TestTable{}, &TooManyTestsError{Count: len(subjects)}
	}
	if err := ensureAscending(subjects, CollectionTests, CompareSubjects, Subject.debug); err != nil {
		return TestTable{}, err
	}
	return TestTable{subjects: subjects}, nil
}

func TestTableFromUnordered(subjects []Subject) (TestTable, []TestIndex, error) {
	if len(subjects) > maxTests {
		return TestTable{}, nil, &TooManyTestsError{Count: len(subjects)}
	}
	order := make([]int, len(subjects))
	for position := range order {
		order[position] = position
	}
	slices.SortFunc(order, func(a, b int) int {
		return CompareSubjects(subjects[a], subjects[b])
	})
	indexes := make([]TestIndex, len(subjects))
	sorted := make([]Subject, len(subjects))
	for index, position := range order {
		indexes[position] = TestIndex(index)
		sorted[index] = subjects[position]
	}
	table, err := NewTestTable(sorted)
	if err != nil {
		return TestTable{}, nil, err
	}
	return table, indexes, nil
}

func (t TestTable) Subjects() []Subject {
	return slices.Clone(t.subjects)
}

func (t TestTable) Tests() []string {
	var names []string
	for _, subject := range t.subjects {
		name, isTest := subject.(TestName)
		if !isTest {
			break
		}
		names = append(names, string(name))
	}
	return names
}

func (t TestTable) Len() int {
	return len(t.subjects)
}

func (t TestTable) Subject(index TestIndex) (Subject, bool) {
	if int(index) >= len(t.subjects) {
		return nil, false
	}
	return t.subjects[index], true
}

func (t TestTable) Test(index TestIndex) (string, bool) {
	subject, _ := t.Subject(index)
	name, isTest := subject.(TestName)
	return string(name), isTest
}

type resolution uint8

const (
	resolvedTo resolution = iota
	resolvedDropped
	resolvedUnknown
)

type testRefs interface {
	resolve(index TestIndex) (TestIndex, resolution)
	count() int
}

type localTests int

func (l localTests) resolve(index TestIndex) (TestIndex, resolution) {
	if int(index) < int(l) {
		return index, resolvedTo
	}
	return index, resolvedUnknown
}

func (l localTests) count() int {
	return int(l)
}

type mappedIndex struct {
	index TestIndex
	kept  bool
}

type remap []mappedIndex

func (r remap) resolve(index TestIndex) (TestIndex, resolution) {
	if int(index) >= len(r) {
		return index, resolvedUnknown
	}
	if !r[index].kept {
		return index, resolvedDropped
	}
	return r[index].index, resolvedTo
}

func (r remap) count() int {
	return len(r)
}

type badTestRef struct {
	site  HitSite
	index TestIndex
}

func (b *badTestRef) toError(path SourcePath, tests int) ModelError {
	return &TestIndexOutOfRangeError{Path: path, Site: b.site, Index: b.index, Tests: tests}
}

type HitSet struct {
	indexes []TestIndex
}

func NewHitSet(indexes []TestIndex) (HitSet, error) {
	if err := ensureAscending(indexes, CollectionHits, cmp.Compare[TestIndex], TestIndex.String); err != nil {
		return HitSet{}, err
	}
	return HitSet{indexes: indexes}, nil
}

func (h HitSet) Indexes() []TestIndex {
	return slices.Clone(h.indexes)
}

func (h HitSet) IsEmpty() bool {
	return len(h.indexes) == 0
}

func (h HitSet) resolve(refs testRefs, site func() HitSite) (HitSet, *badTestRef) {
	resolved := make([]TestIndex, 0, len(h.indexes))
	for _, index := range h.indexes {
		target, outcome := refs.resolve(index)
		switch outcome {
		case resolvedTo:
			resolved = append(resolved, target)
		case resolvedUnknown:
			return HitSet{}, &badTestRef{site: site(), index: index}
		case resolvedDropped:
		}
	}
	return HitSet{indexes: resolved}, nil
}

func (h HitSet) check(tests int, site func() HitSite) *badTestRef {
	if len(h.indexes) == 0 || int(h.indexes[len(h.indexes)-1]) < tests {
		return nil
	}
	beyond, _ := slices.BinarySearch(h.indexes, TestIndex(tests))
	return &badTestRef{site: site(), index: h.indexes[beyond]}
}

func unionHits(left, right HitSet) HitSet {
	merged := make([]TestIndex, 0, len(left.indexes)+len(right.indexes))
	a, b := left.indexes, right.indexes
	for len(a) > 0 && len(b) > 0 {
		switch {
		case a[0] < b[0]:
			merged, a = append(merged, a[0]), a[1:]
		case a[0] > b[0]:
			merged, b = append(merged, b[0]), b[1:]
		default:
			merged, a, b = append(merged, a[0]), a[1:], b[1:]
		}
	}
	merged = append(merged, a...)
	return HitSet{indexes: append(merged, b...)}
}

type LineHit struct {
	Line cfg.Line
	Test TestIndex
}

func LineHits(executable []cfg.Line, hits []LineHit) (map[cfg.Line]HitSet, error) {
	collected := make(map[cfg.Line][]TestIndex, len(executable))
	for _, line := range executable {
		collected[line] = nil
	}
	for _, hit := range hits {
		tests, executableLine := collected[hit.Line]
		if !executableLine {
			return nil, &HitOnNonExecutableLineError{Line: hit.Line, Test: hit.Test}
		}
		collected[hit.Line] = append(tests, hit.Test)
	}
	lines := make(map[cfg.Line]HitSet, len(collected))
	for line, tests := range collected {
		slices.Sort(tests)
		lines[line] = HitSet{indexes: slices.Compact(tests)}
	}
	return lines, nil
}
