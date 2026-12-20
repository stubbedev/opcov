package changes_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stubbedev/opcov/internal/changes"
)

const (
	source    = "change.diff"
	gitStrip  = 1
	fileLine  = "%s lines %v deletions %v"
	rangeText = "%d-%d"
)

func describe(files []changes.File) []string {
	var lines []string
	for _, file := range files {
		ranges := make([]string, len(file.Ranges))
		for i, r := range file.Ranges {
			ranges[i] = fmt.Sprintf(rangeText, r.First, r.Last)
		}
		lines = append(lines, fmt.Sprintf(fileLine, file.Path, ranges, file.Deletions))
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
