package report

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/cfg"
)

const (
	locateCases      = "locate.cases"
	outsideCases     = "outside_root.cases"
	buildRoot        = "/srv/app"
	relativeFile     = "rel/a.php"
	wantOutside      = "measured file %s lies outside the report root /srv/app"
	nameA            = "a"
	nameB            = "b"
	nameC            = "c"
	classA           = "A"
	classB           = "B"
	emptyDigest      = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	errLocated       = "%s: located %s, want %s"
	errSubjects      = "sorted subjects: got %v, want %v"
	errTests         = "tests: got %v, want %v"
	errIndexes       = "indexes: got %v, want %v"
	errDuplicates    = "duplicates are accepted"
	errLineHits      = "line %d: got %v, want %v"
	errLineCount     = "got %d lines, want %d"
	errDigest        = "digest of nothing: got %s, want %s"
	checkModeRefused = "absolute mode refuses a relative path"
	checkNonExec     = "a hit on a line without a probe site"
)

func TestCompiledPathsAreLocatedRelativeToTheRoot(t *testing.T) {
	for _, c := range casefile.Fixed(t, locateCases, 3) {
		base := AbsolutePaths()
		if len(c[0]) > 0 {
			root, err := NewRoot(c[0])
			if err != nil {
				t.Fatalf(errUnexpected, c[0], err)
			}
			base = RelativeTo(root)
		}
		path, err := base.Locate(c[1])
		if err != nil {
			t.Fatalf(errUnexpected, c[1], err)
		}
		if path.String() != c[2] {
			t.Errorf(errLocated, c[1], path, c[2])
		}
	}
}

func TestPathsOutsideTheRootAreRefusedNamingTheFile(t *testing.T) {
	root, err := NewRoot(buildRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, compiled := range casefile.Strings(t, outsideCases) {
		_, err := RelativeTo(root).Locate(compiled)
		outside, ok := errors.AsType[*OutsideRootError](err)
		if !ok || outside.Path != compiled {
			t.Fatalf(errWrongError, compiled, err, err)
		}
		if want := fmt.Sprintf(wantOutside, compiled); err.Error() != want {
			t.Errorf(errWrongValue, compiled, err, want)
		}
	}
	_, err = AbsolutePaths().Locate(relativeFile)
	if _, ok := errors.AsType[*PathModeMismatchError](err); !ok {
		t.Errorf(errWrongError, checkModeRefused, err, err)
	}
}

func TestUnorderedTestNamesAreSortedAndMapped(t *testing.T) {
	names := []Subject{Providers(classB), TestName(nameB), Bootstrap(), TestName(nameC), Providers(classA), TestName(nameA)}
	table, indexes, err := TestTableFromUnordered(names)
	if err != nil {
		t.Fatal(err)
	}
	want := []Subject{TestName(nameA), TestName(nameB), TestName(nameC), Bootstrap(), Providers(classA), Providers(classB)}
	if !slices.Equal(table.Subjects(), want) {
		t.Errorf(errSubjects, table.Subjects(), want)
	}
	if tests := table.Tests(); !slices.Equal(tests, []string{nameA, nameB, nameC}) {
		t.Errorf(errTests, tests, []string{nameA, nameB, nameC})
	}
	if wantIndexes := []TestIndex{5, 1, 3, 2, 4, 0}; !slices.Equal(indexes, wantIndexes) {
		t.Errorf(errIndexes, indexes, wantIndexes)
	}
	if _, _, err := TestTableFromUnordered([]Subject{TestName(nameA), TestName(nameA)}); err == nil {
		t.Error(errDuplicates)
	}
}

func TestLineHitsCoverEveryExecutableLineWithSortedUniqueTests(t *testing.T) {
	line := func(number uint32) cfg.Line {
		value, _ := cfg.NewLine(number)
		return value
	}
	hits := []LineHit{{line(3), 2}, {line(3), 0}, {line(3), 2}, {line(5), 1}}
	lines, err := LineHits([]cfg.Line{line(3), line(4), line(5)}, hits)
	if err != nil {
		t.Fatal(err)
	}
	want := map[uint32][]TestIndex{3: {0, 2}, 4: nil, 5: {1}}
	if len(lines) != len(want) {
		t.Fatalf(errLineCount, len(lines), len(want))
	}
	for number, indexes := range want {
		if got := lines[line(number)].Indexes(); !slices.Equal(got, indexes) {
			t.Errorf(errLineHits, number, got, indexes)
		}
	}
	_, err = LineHits([]cfg.Line{line(3)}, []LineHit{{line(9), 0}})
	if _, ok := errors.AsType[*HitOnNonExecutableLineError](err); !ok {
		t.Errorf(errWrongError, checkNonExec, err, err)
	}
}

func TestSha256DigestsBytes(t *testing.T) {
	if got := Digest(nil).String(); got != emptyDigest {
		t.Errorf(errDigest, got, emptyDigest)
	}
}
