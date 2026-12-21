package changes_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stubbedev/opcov/internal/changes"
)

const (
	source        = "change.diff"
	listSource    = "changed.txt"
	gitStrip      = 1
	fileLine      = "%s lines %v deletions %v"
	wholeLine     = "%s whole"
	rangeText     = "%d-%d"
	deletionText  = "%d"
	attributeText = "%d attributes"
)

func describe(files []changes.File) []string {
	var lines []string
	for _, file := range files {
		if file.Whole {
			lines = append(lines, fmt.Sprintf(wholeLine, file.Path))
			continue
		}
		ranges := make([]string, len(file.Ranges))
		for i, r := range file.Ranges {
			ranges[i] = fmt.Sprintf(rangeText, r.First, r.Last)
		}
		deletions := make([]string, len(file.Deletions))
		for i, d := range file.Deletions {
			format := deletionText
			if d.AttributeOnly {
				format = attributeText
			}
			deletions[i] = fmt.Sprintf(format, d.Before)
		}
		lines = append(lines, fmt.Sprintf(fileLine, file.Path, ranges, deletions))
	}
	return lines
}

func TestAPatchNamesTheChangedLinesOfEachNewFile(t *testing.T) {
	for _, c := range []struct {
		name  string
		diff  string
		strip int
		want  []string
	}{
		{
			name:  "a replaced line and an added one",
			diff:  "diff --git a/app/A.php b/app/A.php\n--- a/app/A.php\n+++ b/app/A.php\n@@ -3 +3,2 @@\n-old\n+new\n+more\n",
			strip: gitStrip,
			want:  []string{"app/A.php lines [3-3 4-4] deletions []"},
		},
		{
			name:  "deleted lines name the line after them",
			diff:  "--- a/app/A.php\n+++ b/app/A.php\n@@ -4,2 +3,0 @@\n-gone\n-gone\n",
			strip: gitStrip,
			want:  []string{"app/A.php lines [] deletions [4]"},
		},
		{
			name:  "context closes a deletion",
			diff:  "--- a/app/A.php\n+++ b/app/A.php\n@@ -1,3 +1,2 @@\n keep\n-gone\n keep\n",
			strip: gitStrip,
			want:  []string{"app/A.php lines [] deletions [2]"},
		},
		{
			name:  "files are sorted and merged by path",
			diff:  "--- a/b.php\n+++ b/b.php\n@@ -1 +1 @@\n-x\n+y\n--- a/a.php\n+++ b/a.php\n@@ -0,0 +1 @@\n+z\n--- a/b.php\n+++ b/b.php\n@@ -9 +9 @@\n-x\n+y\n",
			strip: gitStrip,
			want:  []string{"a.php lines [1-1] deletions []", "b.php lines [1-1 9-9] deletions []"},
		},
		{
			name:  "a removed attribute line is attribute-only",
			diff:  "--- a/A.php\n+++ b/A.php\n@@ -8 +7,0 @@\n-    #[Response]\n",
			strip: gitStrip,
			want:  []string{"A.php lines [] deletions [8 attributes]"},
		},
		{
			name:  "a removed multi-line attribute is attribute-only",
			diff:  "--- a/A.php\n+++ b/A.php\n@@ -8,3 +7,0 @@\n-    #[Route(\n-        path: '/a',\n-    )]\n",
			strip: gitStrip,
			want:  []string{"A.php lines [] deletions [8 attributes]"},
		},
		{
			name:  "removed code is not attribute-only",
			diff:  "--- a/A.php\n+++ b/A.php\n@@ -8 +7,0 @@\n-    private function m(): void\n",
			strip: gitStrip,
			want:  []string{"A.php lines [] deletions [8]"},
		},
		{
			name:  "an attribute followed by removed code is not attribute-only",
			diff:  "--- a/A.php\n+++ b/A.php\n@@ -8,2 +7,0 @@\n-    #[Response]\n-    private int $count = 0;\n",
			strip: gitStrip,
			want:  []string{"A.php lines [] deletions [8]"},
		},
		{
			name:  "a continuation line seen alone is not attribute-only",
			diff:  "--- a/A.php\n+++ b/A.php\n@@ -8 +7,0 @@\n-        path: '/a',\n",
			strip: gitStrip,
			want:  []string{"A.php lines [] deletions [8]"},
		},
		{
			name:  "a deleted file and a binary file change no lines",
			diff:  "diff --git a/gone.php b/gone.php\ndeleted file mode 100644\n--- a/gone.php\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\ndiff --git a/img.png b/img.png\nBinary files a/img.png and b/img.png differ\n",
			strip: gitStrip,
		},
		{
			name:  "a renamed file is changed under its new name",
			diff:  "diff --git a/old.php b/new.php\nrename from old.php\nrename to new.php\n--- a/old.php\n+++ b/new.php\n@@ -2 +2 @@\n-x\n+y\n",
			strip: gitStrip,
			want:  []string{"new.php lines [2-2] deletions []"},
		},
		{
			name:  "quoted paths are unescaped",
			diff:  "--- \"a/sp ace\\303\\251.php\"\n+++ \"b/sp ace\\303\\251.php\"\n@@ -1 +1 @@\n-x\n+y\n",
			strip: gitStrip,
			want:  []string{"sp aceé.php lines [1-1] deletions []"},
		},
		{
			name:  "strip 0 keeps the whole path",
			diff:  "--- app/A.php\n+++ app/A.php\n@@ -1 +1 @@\n-x\n+y\n",
			strip: 0,
			want:  []string{"app/A.php lines [1-1] deletions []"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			patch, err := changes.Parse(source, []byte(c.diff), c.strip)
			if err != nil {
				t.Fatal(err)
			}
			if got := describe(changes.OfPatch(patch)); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestAMalformedDiffNamesItsLine(t *testing.T) {
	for _, c := range []struct {
		diff string
		want string
	}{
		{"@@ -1 +1 @@\n", "change.diff line 1: hunk before a `+++` file header"},
		{"--- a/x\n+++ b/x\n@@ -1,2 +1,2 @@\n-x\n", "change.diff line 4: the diff ends inside a hunk"},
		{"--- a/x\n+++ b/x\n@@ -1 +1 @@\n+x\n+y\n", "change.diff line 5: line does not fit the hunk's line counts"},
		{"--- a/x\n+++ b/x\n@@ -1 +a @@\n", "change.diff line 3: malformed hunk header"},
		{"--- x\n", "change.diff line 1: stripping 1 leading components leaves no path in \"x\""},
		{"--- a/x\n+++ b/x\n@@ -0 +1 @@\n", "change.diff line 3: hunk refers to line 0"},
	} {
		_, err := changes.Parse(source, []byte(c.diff), gitStrip)
		if err == nil || err.Error() != c.want {
			t.Errorf("Parse(%q) = %v, want %s", c.diff, err, c.want)
		}
	}
}

func TestAListNamesWholeFilesAndLineRanges(t *testing.T) {
	for _, c := range []struct {
		name string
		list string
		want []string
	}{
		{"a bare path is the whole file", "app/A.php\n", []string{"app/A.php whole"}},
		{"ranges and single lines", "app/A.php:10-20,31\n", []string{"app/A.php lines [10-20 31-31] deletions []"}},
		{"blank lines and trailing space are skipped", "\napp/A.php:3 \r\n\n", []string{"app/A.php lines [3-3] deletions []"}},
		{"a whole file absorbs its ranges", "app/A.php:3\napp/A.php\n", []string{"app/A.php whole"}},
		{"entries of one path are united", "b.php:9\na.php:1\nb.php:2-3\n", []string{"a.php lines [1-1] deletions []", "b.php lines [2-3 9-9] deletions []"}},
		{"a colon not followed by ranges is part of the path", "app/A.php:x\n", []string{"app/A.php:x whole"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			files, err := changes.ParseList(listSource, c.list)
			if err != nil {
				t.Fatal(err)
			}
			if got := describe(files); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestAMalformedListEntryNamesItsLine(t *testing.T) {
	for _, c := range []struct {
		list string
		want string
	}{
		{"app/A.php:5-3", "changed.txt line 1: \"5-3\" is not a line range: expected `start-end` or `line`, with 1 <= start <= end"},
		{"a.php\n\nb.php:0", "changed.txt line 3: \"0\" is not a line range: expected `start-end` or `line`, with 1 <= start <= end"},
		{"b.php:07", "changed.txt line 1: \"07\" is not a line range: expected `start-end` or `line`, with 1 <= start <= end"},
		{":3", "changed.txt line 1: \":3\" names no path before the line ranges"},
	} {
		_, err := changes.ParseList(listSource, c.list)
		if err == nil || err.Error() != c.want {
			t.Errorf("ParseList(%q) = %v, want %s", c.list, err, c.want)
		}
	}
}

func TestTheBaseSideNamesTheRemovedLinesAndWhereAddedOnesWent(t *testing.T) {
	for _, c := range []struct {
		name string
		diff string
		want []string
	}{
		{
			name: "the added attribute lines are attribute-only",
			diff: "--- a/A.php\n+++ b/A.php\n@@ -7,0 +8 @@\n+    #[Response]\n",
			want: []string{"A.php lines [] deletions [8 attributes]"},
		},
		{
			name: "added code is not attribute-only",
			diff: "--- a/A.php\n+++ b/A.php\n@@ -7,0 +8 @@\n+    private function m(): void\n",
			want: []string{"A.php lines [] deletions [8]"},
		},
		{
			name: "a replaced line is a changed base line, and the lines replacing it no deletion",
			diff: "--- a/A.php\n+++ b/A.php\n@@ -3,2 +3 @@\n-old\n-older\n+new\n",
			want: []string{"A.php lines [3-3 4-4] deletions []"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			patch, err := changes.Parse(source, []byte(c.diff), gitStrip)
			if err != nil {
				t.Fatal(err)
			}
			got := describe([]changes.File{changes.BaseChange(patch[0].Old, patch[0].Hunks)})
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestTheOriginalIsRebuiltFromTheCurrentFileAndTheDiff(t *testing.T) {
	for _, c := range []struct {
		name    string
		current string
		diff    string
		want    string
		err     string
	}{
		{
			name:    "removed lines come back and added ones go",
			current: "a\nB\nc\n",
			diff:    "--- a/A.php\n+++ b/A.php\n@@ -2 +2 @@\n-b\n+B\n",
			want:    "a\nb\nc\n",
		},
		{
			name:    "a line without a final newline keeps its missing newline",
			current: "a\nc",
			diff:    "--- a/A.php\n+++ b/A.php\n@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+c\n\\ No newline at end of file\n",
			want:    "a\nb",
		},
		{
			name:    "a context line that differs from the file is refused",
			current: "a\nX\nc\n",
			diff:    "--- a/A.php\n+++ b/A.php\n@@ -1,2 +1,2 @@\n a\n-b\n+B\n",
			err:     "line 2 differs from the diff's context or added line",
		},
		{
			name:    "a hunk past the end is refused",
			current: "a\n",
			diff:    "--- a/A.php\n+++ b/A.php\n@@ -5 +5 @@\n-b\n+B\n",
			err:     "the hunk at line 5 lies past the end of the file",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			patch, err := changes.Parse(source, []byte(c.diff), gitStrip)
			if err != nil {
				t.Fatal(err)
			}
			got, err := changes.Original([]byte(c.current), patch[0].Hunks)
			if c.err != "" {
				if err == nil || err.Error() != c.err {
					t.Fatalf("got %q, %v, want error %q", got, err, c.err)
				}
				return
			}
			if err != nil || string(got) != c.want {
				t.Errorf("got %q, %v, want %q", got, err, c.want)
			}
		})
	}
}
