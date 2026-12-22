package report

import (
	"bytes"
	"fmt"
	"maps"
	"math/bits"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/kind"
)

const (
	testdataDir         = "testdata"
	propertyCases       = 64
	seedStream          = 0x6f70636f76
	maxColumn           = 80
	maxExtraLines       = 3
	maxWidth            = 20
	maxLine             = 300
	maxOutcomeID        = 20
	maxOutcomes         = 5
	maxLoopID           = 5
	maxLoops            = 3
	maxArm              = 4
	maxLines            = 6
	maxFunctionNumber   = 6
	maxFunctions        = 4
	maxSubject          = 17
	maxTestsDrawn       = 8
	maxDirNumber        = 10
	maxFiles            = 5
	maxPattern          = 16
	loopSiteOffset      = 1000
	kindBranches        = 3
	bucketBootstrapAt   = 12
	bucketProvidersAt   = 13
	bucketClassSetupAt  = 14
	bucketProviders2At  = 15
	bucketBetweenAt     = 16
	functionKeyFormat   = "App\\%s%d::run"
	sourcePathFormat    = "src/%s/F%d.php"
	testClassFormat     = "Tests\\Case%02dTest"
	testMethodFormat    = "%s::test_it"
	classPlain          = "C"
	classEscaped        = "C%E9"
	classUnicode        = "\u00e9"
	dirZero             = "d0"
	dirOne              = "d1"
	dirEscaped          = "d%E9"
	dirPercent          = "d%25"
	fixtureOpcov        = "1.0.0"
	fixturePHP          = "8.5.12"
	fixtureCollect      = "src"
	fixtureExclude      = "src/generated"
	fixturePattern      = "~Stub\\.php$~"
	fixtureRoot         = "/srv/app"
	errFixture          = "building the fixture: %v"
	errReadTestdata     = "reading %s: %v"
	errWriteReport      = "writing the report: %v"
	errNotRejected      = "%s: the parser accepted the document"
	errUnexpected       = "%s: %v"
	errBytesDiffer      = "%s:\n got %s\nwant %s"
	errMissingFragment  = "the document does not contain %q"
	errMessageMissing   = "%q does not contain %q"
	errWrongError       = "%s: got %v (%T)"
	errWrongValue       = "%s: got %v, want %v"
	errRefusal          = "%s: IsRefusal() = %v"
	checkRoundTrip      = "the round trip is byte-identical"
	checkStreamed       = "the streaming writer writes the in-memory bytes"
	checkPulled         = "the pull reader reads the report"
	checkPretty         = "the pull reader reads a pretty document"
	checkTruncated      = "a truncated document is rejected"
	checkDeterministic  = "writing twice gives the same bytes"
	checkMerged         = "the merged bytes"
	checkStitched       = "the stitched bytes"
	checkStale          = "a changed file run by a test that is not rerun is refused"
	prettySeparator     = "\n\t "
	unitOutcomeKindList = 21
	maxDecisions        = 3
)

var (
	unitOutcomeKinds = [unitOutcomeKindList]kind.EdgeKind{
		kind.IfTrue, kind.IfFalse, kind.ShortCircuit, kind.Evaluate, kind.CoalesceValue,
		kind.CoalesceFallback, kind.TernaryValue, kind.TernaryFallback, kind.NullsafeNull,
		kind.NullsafeValue, kind.MatchNoArm, kind.SwitchDefault, kind.LoopEnter, kind.LoopSkip,
		kind.LoopBack, kind.LoopExit, kind.Catch, kind.Finally, kind.FinallyException, kind.Engine, kind.Jump,
	}
	measuredShapes = []cfg.LoopShape{cfg.Foreach, cfg.PreTest, cfg.PostTest}
	functionClass  = []string{classPlain, classEscaped, classUnicode}
	sourceDirs     = []string{dirZero, dirOne, dirEscaped, dirPercent}
)

type outcomeModel struct {
	kind OutcomeKind
	line cfg.Line
	span *Span
}

type loopModel struct {
	shape        MeasuredShape
	line         cfg.Line
	zeroPossible bool
}

type pathModel struct {
	decisions int
	taken     int
	gaps      []PathGap
}

type functionModel struct {
	paths    *pathModel
	span     *Span
	outcomes map[uint32]outcomeModel
	loops    map[uint32]loopModel
}

type fileModel struct {
	sha256    Sha256
	lines     []uint32
	functions map[string]functionModel
}

type universe struct {
	tests []Subject
	files map[string]fileModel
}

type run struct {
	tests   uint8
	files   uint8
	pattern []uint8
}

type generator struct {
	tb     testing.TB
	random *rand.Rand
}

func newGenerator(tb testing.TB, seed uint64) *generator {
	return &generator{tb: tb, random: rand.New(rand.NewPCG(seed, seedStream))}
}

func (g *generator) between(low, high int) int {
	return low + g.random.IntN(high-low)
}

func (g *generator) coin() bool {
	return g.random.IntN(2) == 0
}

func (g *generator) byte() uint8 {
	return uint8(g.random.Uint32())
}

func (g *generator) must(err error) {
	g.tb.Helper()
	if err != nil {
		g.tb.Fatalf(errFixture, err)
	}
}

func (g *generator) line(low, high int) cfg.Line {
	line, _ := cfg.NewLine(uint32(g.between(low, high)))
	return line
}

func (g *generator) outcomeKind() OutcomeKind {
	var edge kind.EdgeKind
	switch g.random.IntN(kindBranches) {
	case 0:
		edge = unitOutcomeKinds[g.random.IntN(len(unitOutcomeKinds))]
	case 1:
		edge = kind.MatchArm(uint32(g.random.IntN(maxArm)))
	default:
		edge = kind.SwitchCase(uint32(g.random.IntN(maxArm)))
	}
	outcome, err := NewOutcomeKind(edge)
	g.must(err)
	return outcome
}

func (g *generator) spanAt(line uint32) Span {
	column := uint32(g.between(1, maxColumn))
	extra := uint32(g.random.IntN(maxExtraLines))
	width := uint32(g.between(1, maxWidth))
	end := width
	if extra == 0 {
		end = column + width
	}
	span, err := NewSpan([spanParts]uint32{line, column, line + extra, end})
	g.must(err)
	return span
}

func (g *generator) optionalSpanAt(line uint32) *Span {
	if g.coin() {
		return nil
	}
	span := g.spanAt(line)
	return &span
}

func (g *generator) pathModel() *pathModel {
	if !g.coin() {
		return nil
	}
	model := pathModel{decisions: g.between(1, maxDecisions)}
	model.taken = g.random.IntN(1<<model.decisions + 1)
	if g.coin() {
		model.gaps = []PathGap{GapTooManyPaths}
	}
	return &model
}

func (m *pathModel) build(tb testing.TB, hits *hitDraw) *Paths {
	tb.Helper()
	if m == nil {
		return nil
	}
	nodes := make([]PathNode, m.decisions+1)
	for index := range m.decisions {
		next := NodeID(index + 1)
		nodes[index].Next = map[OutcomeID]NodeID{OutcomeID(2 * index): next, OutcomeID(2*index + 1): next}
	}
	nodes[m.decisions].Ends = true
	graph, err := NewPathGraph(nodes, []NodeID{0})
	if err != nil {
		tb.Fatalf(errFixture, err)
	}
	var taken []TakenPath
	for number := range m.taken {
		key := PathKey{Outcomes: make([]OutcomeID, m.decisions)}
		for index := range key.Outcomes {
			key.Outcomes[index] = OutcomeID(2*index + number>>(m.decisions-1-index)&1)
		}
		if drawn := hits.draw(); !drawn.IsEmpty() {
			taken = append(taken, TakenPath{Key: key, Hits: drawn})
		}
	}
	paths, err := NewPaths(graph, taken, m.gaps)
	if err != nil {
		tb.Fatalf(errFixture, err)
	}
	return paths
}

func (g *generator) functionModel() functionModel {
	model := functionModel{
		span:     g.optionalSpanAt(uint32(g.between(1, maxLine))),
		outcomes: make(map[uint32]outcomeModel),
		loops:    make(map[uint32]loopModel),
	}
	for range g.random.IntN(maxOutcomes) {
		line := g.line(1, maxLine)
		model.outcomes[uint32(g.random.IntN(maxOutcomeID))] = outcomeModel{kind: g.outcomeKind(), line: line, span: g.optionalSpanAt(line.Get())}
	}
	for range g.random.IntN(maxLoops) {
		shape, err := NewMeasuredShape(measuredShapes[g.random.IntN(len(measuredShapes))])
		g.must(err)
		model.loops[uint32(g.random.IntN(maxLoopID))] = loopModel{shape: shape, line: g.line(1, maxLine), zeroPossible: g.coin()}
	}
	model.paths = g.pathModel()
	return model
}

func (g *generator) fileModel() fileModel {
	var model fileModel
	for index := range model.sha256 {
		model.sha256[index] = g.byte()
	}
	lines := make(map[uint32]bool)
	for range g.random.IntN(maxLines) {
		lines[uint32(g.between(1, maxLine))] = true
	}
	model.lines = slices.Sorted(maps.Keys(lines))
	model.functions = make(map[string]functionModel)
	for range g.random.IntN(maxFunctions) {
		key := fmt.Sprintf(functionKeyFormat, functionClass[g.random.IntN(len(functionClass))], g.random.IntN(maxFunctionNumber))
		model.functions[key] = g.functionModel()
	}
	return model
}

func subjectNumbered(number int) Subject {
	class := func(number int) string { return fmt.Sprintf(testClassFormat, number) }
	switch number {
	case bucketBootstrapAt:
		return Bootstrap()
	case bucketProvidersAt:
		return Providers(class(0))
	case bucketClassSetupAt:
		return ClassSetup(class(1))
	case bucketProviders2At:
		return Providers(class(2))
	case bucketBetweenAt:
		return BetweenTests()
	}
	return TestName(fmt.Sprintf(testMethodFormat, class(number)))
}

func (g *generator) universe() universe {
	numbers := make(map[int]bool)
	for range g.random.IntN(maxTestsDrawn + 1) {
		numbers[g.random.IntN(maxSubject)] = true
	}
	var tests []Subject
	for number := range numbers {
		tests = append(tests, subjectNumbered(number))
	}
	slices.SortFunc(tests, CompareSubjects)
	files := make(map[string]fileModel)
	for range g.random.IntN(maxFiles + 1) {
		path := fmt.Sprintf(sourcePathFormat, sourceDirs[g.random.IntN(len(sourceDirs))], g.random.IntN(maxDirNumber))
		files[path] = g.fileModel()
	}
	return universe{tests: tests, files: files}
}

func (g *generator) pattern() []uint8 {
	pattern := make([]uint8, g.between(1, maxPattern))
	for index := range pattern {
		pattern[index] = g.byte()
	}
	return pattern
}

func (g *generator) run() run {
	return run{tests: g.byte(), files: g.byte(), pattern: g.pattern()}
}

func bit(mask uint8, position int) bool {
	return position < 8 && mask&(1<<position) != 0
}

type hitDraw struct {
	pattern  []uint8
	next     int
	rotation int
	selected uint8
	local    []mappedIndex
}

func (h *hitDraw) draw() HitSet {
	mask := bits.RotateLeft8(h.pattern[h.next%len(h.pattern)], h.rotation) & h.selected
	h.next++
	h.rotation++
	var indexes []TestIndex
	for position, local := range h.local {
		if bit(mask, position) && local.kept {
			indexes = append(indexes, local.index)
		}
	}
	return HitSet{indexes: indexes}
}

func fixtureHeader(tb testing.TB, tests []Subject) Header {
	tb.Helper()
	table, err := NewTestTable(tests)
	if err != nil {
		tb.Fatalf(errFixture, err)
	}
	root, err := NewRoot(fixtureRoot)
	if err != nil {
		tb.Fatalf(errFixture, err)
	}
	pattern := fixturePattern
	return Header{
		Generator: Generator{Opcov: fixtureOpcov, PHP: fixturePHP, ZTS: true, VM: VMHybrid},
		Settings:  Settings{CollectPaths: NewPathSet(fixtureCollect), ExcludePaths: NewPathSet(fixtureExclude), ExcludePattern: &pattern},
		Paths:     RelativeTo(root),
		Tests:     table,
	}
}

func (u universe) report(tb testing.TB, r run) Report {
	tb.Helper()
	var tests []Subject
	local := make([]mappedIndex, len(u.tests))
	for position, name := range u.tests {
		if bit(r.tests, position) {
			local[position] = mappedIndex{index: TestIndex(len(tests)), kept: true}
			tests = append(tests, name)
		}
	}
	hits := &hitDraw{pattern: r.pattern, selected: r.tests, local: local}
	files := make(map[SourcePath]FileCoverage)
	for position, path := range slices.Sorted(maps.Keys(u.files)) {
		model := u.files[path]
		file := FileCoverage{Sha256: model.sha256, Lines: make(map[cfg.Line]HitSet), Functions: make(map[cfg.FunctionKey]Function)}
		for _, number := range model.lines {
			line, _ := cfg.NewLine(number)
			file.Lines[line] = hits.draw()
		}
		for _, raw := range slices.Sorted(maps.Keys(model.functions)) {
			key, err := cfg.ParseFunctionKey(raw)
			if err != nil {
				tb.Fatalf(errFixture, err)
			}
			file.Functions[key] = u.function(tb, model.functions[raw], hits)
		}
		if bit(r.files, position) {
			source, err := NewSourcePath(path)
			if err != nil {
				tb.Fatalf(errFixture, err)
			}
			files[source] = file
		}
	}
	report, err := NewReport(fixtureHeader(tb, tests), files)
	if err != nil {
		tb.Fatalf(errFixture, err)
	}
	return report
}

func (universe) function(tb testing.TB, model functionModel, hits *hitDraw) Function {
	tb.Helper()
	var outcomes []Outcome
	for _, id := range slices.Sorted(maps.Keys(model.outcomes)) {
		spec := model.outcomes[id]
		probe := OutcomeProbe{ID: OutcomeID(id), Site: cfg.OpIndex(id), Kind: spec.kind, Line: spec.line, Span: spec.span}
		outcome, err := NewOutcome(probe, hits.draw())
		if err != nil {
			tb.Fatalf(errFixture, err)
		}
		outcomes = append(outcomes, outcome)
	}
	var loops []Loop
	for _, id := range slices.Sorted(maps.Keys(model.loops)) {
		spec := model.loops[id]
		zero := hits.draw()
		var possible *HitSet
		if spec.zeroPossible {
			possible = &zero
		}
		probe := LoopProbe{ID: LoopID(id), Site: cfg.OpIndex(id + loopSiteOffset), Kind: spec.shape, Line: spec.line}
		loops = append(loops, NewLoop(probe, possible, hits.draw()))
	}
	sortedOutcomes, err := NewIDSorted(outcomes)
	if err != nil {
		tb.Fatalf(errFixture, err)
	}
	sortedLoops, err := NewIDSorted(loops)
	if err != nil {
		tb.Fatalf(errFixture, err)
	}
	return Function{Span: model.span, Outcomes: sortedOutcomes, Loops: sortedLoops, Paths: model.paths.build(tb, hits)}
}

func encoded(tb testing.TB, report Report) []byte {
	tb.Helper()
	var out bytes.Buffer
	if err := report.Write(&out); err != nil {
		tb.Fatalf(errWriteReport, err)
	}
	return out.Bytes()
}

func testdata(tb testing.TB, name string) string {
	tb.Helper()
	content, err := os.ReadFile(filepath.Join(testdataDir, name))
	if err != nil {
		tb.Fatalf(errReadTestdata, name, err)
	}
	return string(content)
}

func readString(document string) (Report, error) {
	return ReadReport(bytes.NewReader([]byte(document)))
}

func mustRead(tb testing.TB, document string) Report {
	tb.Helper()
	report, err := readString(document)
	if err != nil {
		tb.Fatalf(errUnexpected, document, err)
	}
	return report
}

func sameBytes(tb testing.TB, check string, got, want []byte) {
	tb.Helper()
	if !bytes.Equal(got, want) {
		tb.Fatalf(errBytesDiffer, check, got, want)
	}
}

func forSeeds(t *testing.T, property func(t *testing.T, g *generator)) {
	t.Helper()
	for seed := range uint64(propertyCases) {
		t.Run(strconv.FormatUint(seed, decimalBase), func(t *testing.T) {
			property(t, newGenerator(t, seed))
		})
	}
}
