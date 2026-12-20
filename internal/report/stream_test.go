package report

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	streamHeadFile     = "stream_head.json"
	trickyPathsFile    = "tricky_paths.cases"
	documentTail       = "}}\n"
	entryFormat        = `"%s":{"sha256":"%s","lines":{%s},"functions":{}}`
	quotedFormat       = `"%s"`
	entrySeparator     = ","
	lineThreeHitOne    = `"3":[1]`
	lineThreeHitZero   = `"3":[0]`
	lineThreeHitSeven  = `"3":[7]`
	lineThreeHitNine   = `"3":[9]`
	pathA              = "app/a.php"
	pathB              = "app/b.php"
	pathC              = "app/c.php"
	absolutePath       = "/srv/app/b.php"
	emptyFiles         = `"files":{}`
	arrayFiles         = `"files":[]`
	closingWithReport  = "}}}\n"
	closingWithoutOne  = "}}\n"
	trailingGarbage    = " x"
	extraMember        = `},"extra":1}`
	extraName          = "extra"
	expectedOpenFiles  = "`{` opening the files"
	expectedCloseRep   = "`}` closing the report"
	expectedInputEnd   = "the end of the input"
	expectedString     = "a string"
	goodName           = "good.json"
	badName            = "bad.json"
	truncationTail     = 10
	headerTests        = 2
	beyondTest         = 2
	checkHeaderRead    = "the tests are read without the files"
	checkTruncatedRead = "the truncated files are rejected when read"
	checkEntryNamed    = "the invalid entry is named"
	checkRepeated      = "a repeated path is refused"
	checkTrailingName  = "the extra member is named"
	checkSyntax        = "a syntax error"
	checkStreamError   = "a stream merge error"
	checkPaths         = "every path is decoded"
)

func streamEntry(path, lines string) string {
	return fmt.Sprintf(entryFormat, path, emptyDigest, lines)
}

func streamDocument(tb testing.TB, files ...string) string {
	tb.Helper()
	return testdata(tb, streamHeadFile) + strings.Join(files, entrySeparator) + documentTail
}

func streamed(tb testing.TB, report Report) []byte {
	tb.Helper()
	var out bytes.Buffer
	writer, err := BeginReport(&out, report.Header())
	if err != nil {
		tb.Fatal(err)
	}
	for path, file := range report.Files() {
		if err := writer.Entry(path, file); err != nil {
			tb.Fatal(err)
		}
	}
	if err := writer.Finish(); err != nil {
		tb.Fatal(err)
	}
	return out.Bytes()
}

func pulled(tb testing.TB, document []byte) Report {
	tb.Helper()
	reader, err := OpenReport(bytes.NewReader(document))
	if err != nil {
		tb.Fatal(err)
	}
	files := make(map[SourcePath]FileCoverage)
	for {
		raw, more, err := reader.Next()
		if err != nil {
			tb.Fatal(err)
		}
		if !more {
			break
		}
		path, file, err := raw.Decode(reader.Header())
		if err != nil {
			tb.Fatal(err)
		}
		files[path] = file
	}
	report, err := NewReport(reader.Header(), files)
	if err != nil {
		tb.Fatal(err)
	}
	return report
}

func spaced(document []byte) []byte {
	out := make([]byte, 0, 2*len(document))
	inString, escaped := false, false
	for _, b := range document {
		out = append(out, b)
		if inString {
			switch {
			case escaped:
				escaped = false
			case b == byteBackslash:
				escaped = true
			case b == byteQuote:
				inString = false
			}
			continue
		}
		switch b {
		case byteQuote:
			inString = true
		case byteOpenObject, byteOpenArray, byteComma, byteColon:
			out = append(out, prettySeparator...)
		}
	}
	return out
}

func TestTheStreamingWriterWritesTheBytesOfTheInMemoryWriter(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		report := g.universe().report(t, g.run())
		sameBytes(t, checkStreamed, streamed(t, report), encoded(t, report))
	})
}

func TestThePullReaderReadsCanonicalAndPrettyDocuments(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		canonical := encoded(t, g.universe().report(t, g.run()))
		sameBytes(t, checkPulled, encoded(t, pulled(t, canonical)), canonical)
		sameBytes(t, checkPretty, encoded(t, mustRead(t, string(spaced(canonical)))), canonical)
	})
}

func TestEveryTruncationIsAnError(t *testing.T) {
	forSeeds(t, func(t *testing.T, g *generator) {
		canonical := encoded(t, g.universe().report(t, g.run()))
		at := g.random.IntN(len(canonical) - 1)
		if _, err := ReadReport(bytes.NewReader(canonical[:at])); err == nil {
			t.Errorf(errWrongValue, checkTruncated, at, err)
		}
	})
}

func TestPathsWithStructuralCharactersAreReadBack(t *testing.T) {
	type tricky struct {
		decoded string
		raw     string
	}
	var paths []tricky
	for _, raw := range casefile.Strings(t, trickyPathsFile) {
		var decoded string
		err := strictjson.Decode([]byte(fmt.Sprintf(quotedFormat, raw)), func(d *strictjson.Decoder) (err error) {
			decoded, err = d.String()
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, tricky{decoded: decoded, raw: raw})
	}
	slices.SortFunc(paths, func(a, b tricky) int { return strings.Compare(a.decoded, b.decoded) })
	var entries, want []string
	for _, path := range paths {
		entries = append(entries, streamEntry(path.raw, lineThreeHitOne))
		want = append(want, path.decoded)
	}
	report := mustRead(t, streamDocument(t, entries...))
	var got []string
	for path := range report.Files() {
		got = append(got, path.String())
	}
	if !slices.Equal(got, want) {
		t.Errorf(errWrongValue, checkPaths, got, want)
	}
}

func TestTheHeaderIsReadWithoutTheFiles(t *testing.T) {
	document := streamDocument(t, streamEntry(pathA, lineThreeHitOne))
	broken := document[:len(document)-truncationTail]
	reader, err := OpenReport(strings.NewReader(broken))
	if err != nil {
		t.Fatal(err)
	}
	if got := reader.Header().Tests.Len(); got != headerTests {
		t.Errorf(errWrongValue, checkHeaderRead, got, headerTests)
	}
	if _, err := readString(broken); err == nil {
		t.Error(checkTruncatedRead)
	}
}

func TestAnInvalidEntryNamesItsPath(t *testing.T) {
	_, err := readString(streamDocument(t, streamEntry(pathA, lineThreeHitOne), streamEntry(pathB, lineThreeHitSeven)))
	entry, ok := errors.AsType[*EntryError](err)
	if !ok || entry.Path.String() != pathB {
		t.Fatalf(errWrongError, checkEntryNamed, err, err)
	}
	if !strings.Contains(err.Error(), pathB) {
		t.Errorf(errMessageMissing, err, pathB)
	}
}

func TestStructuralErrorsNameWhatWasExpectedAndWhere(t *testing.T) {
	empty := streamDocument(t)
	cases := []struct {
		document string
		expected string
	}{
		{strings.Replace(empty, emptyFiles, arrayFiles, 1), expectedOpenFiles},
		{strings.Replace(streamDocument(t, streamEntry(pathA, lineThreeHitOne)), closingWithReport, closingWithoutOne, 1), expectedCloseRep},
		{strings.TrimRight(empty, string(byteNewline)) + trailingGarbage, expectedInputEnd},
		{streamDocument(t, streamEntry(pathA, lineThreeHitOne)+entrySeparator), expectedString},
	}
	for _, c := range cases {
		_, err := readString(c.document)
		if _, ok := errors.AsType[*SyntaxError](err); !ok {
			t.Fatalf(errWrongError, checkSyntax, err, err)
		}
		if !strings.Contains(err.Error(), c.expected) {
			t.Errorf(errMessageMissing, err, c.expected)
		}
	}
}

func TestAMemberAfterTheFilesIsRejected(t *testing.T) {
	document := strings.Replace(streamDocument(t), documentTail, extraMember, 1)
	_, err := readString(document)
	trailing, ok := errors.AsType[*TrailingMemberError](err)
	if !ok || trailing.Member != extraName {
		t.Errorf(errWrongError, checkTrailingName, err, err)
	}
}

func TestTheWriterRefusesUnorderedAndInvalidEntries(t *testing.T) {
	report := mustRead(t, streamDocument(t, streamEntry(pathA, lineThreeHitOne)))
	path := mustPath(t, pathA)
	file, _ := report.File(path)
	writer, err := BeginReport(io.Discard, report.Header())
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Entry(path, file); err != nil {
		t.Fatal(err)
	}
	err = writer.Entry(path, file)
	if _, ok := errors.AsType[ModelError](err); !ok {
		t.Errorf(errWrongError, checkRepeated, err, err)
	}
	if err := writer.Entry(mustPath(t, absolutePath), file); err == nil || !strings.Contains(err.Error(), absolutePath) {
		t.Errorf(errMessageMissing, err, absolutePath)
	}
	beyond := FileCoverage{Sha256: file.Sha256, Lines: maps.Clone(file.Lines), Functions: file.Functions}
	for line := range beyond.Lines {
		beyond.Lines[line] = HitSet{indexes: []TestIndex{beyondTest}}
	}
	if err := writer.Entry(mustPath(t, pathC), beyond); err == nil || !strings.Contains(err.Error(), pathC) {
		t.Errorf(errMessageMissing, err, pathC)
	}
}

func TestAFailingInputIsNamedByTheStreamingMerge(t *testing.T) {
	good := streamDocument(t, streamEntry(pathA, lineThreeHitOne))
	bad := streamDocument(t, streamEntry(pathA, lineThreeHitZero), streamEntry(pathB, lineThreeHitNine))
	err := MergeStreams([]string{good, bad}, openString, io.Discard)
	message := Describe(asStreamError(t, err), []string{goodName, badName})
	for _, named := range []string{badName, pathB} {
		if !strings.Contains(message, named) {
			t.Errorf(errMessageMissing, message, named)
		}
	}
}

func openString(document string) (io.Reader, error) {
	return strings.NewReader(document), nil
}

func asStreamError(tb testing.TB, err error) StreamMergeError {
	tb.Helper()
	failure, ok := errors.AsType[StreamMergeError](err)
	if !ok {
		tb.Fatalf(errWrongError, checkStreamError, err, err)
	}
	return failure
}

func mustPath(tb testing.TB, raw string) SourcePath {
	tb.Helper()
	path, err := NewSourcePath(raw)
	if err != nil {
		tb.Fatal(err)
	}
	return path
}
